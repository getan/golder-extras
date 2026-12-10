package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/go-musicfox/netease-music/service"
)

// QRLogin runs the QR flow to completion, printing the code each time it is
// refreshed. It returns when the person approves in the phone app, the code
// expires, or ctx is cancelled.
//
// The upstream library exposes both halves (GetKey, CheckQR) but no loop: the
// polling, the expiry, and the decision of what "801" means are this program's.
func (c *Client) QRLogin(ctx context.Context, out io.Writer, render func(string) error) error {
	qr := &service.LoginQRService{}
	code, _, loginURL, err := qr.GetKey()
	if err != nil {
		return fmt.Errorf("qr login: request key: %w", err)
	}
	if code != 200 || qr.UniKey == "" {
		return fmt.Errorf("qr login: server returned %v", code)
	}
	fmt.Fprintln(out, "Scan this URL in the NetEase app, then confirm on the phone:")
	fmt.Fprintln(out, "   ", loginURL)
	if render != nil {
		if err := render(loginURL); err != nil {
			return err
		}
	}

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	// The unikey is valid for a few minutes; this bounds the wait so an
	// unattended run cannot hang forever.
	deadline := time.NewTimer(3 * time.Minute)
	defer deadline.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("qr login: the code expired before it was confirmed")
		case <-ticker.C:
		}
		code, body, err := qr.CheckQR()
		if err != nil {
			return fmt.Errorf("qr login: check: %w", err)
		}
		var st struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if len(body) > 0 {
			_ = json.Unmarshal(body, &st)
		}
		switch stateOf(st.Code) {
		case qrWaiting:
			continue
		case qrScanned:
			fmt.Fprintln(out, "scanned; confirm on the phone")
			continue
		case qrExpired:
			return fmt.Errorf("qr login: the code expired; run `golder-netease login` again")
		case qrRisky:
			return fmt.Errorf("qr login: the provider flagged this login as risky (8821); try again later or use `login -cookie`")
		case qrRejected:
			// Any other code is genuinely unexpected, and the body usually says
			// why. Report both rather than just the number.
			msg := strings.TrimSpace(st.Message)
			if msg == "" {
				msg = strings.TrimSpace(string(body))
				if len(msg) > 200 {
					msg = msg[:200]
				}
			}
			return fmt.Errorf("qr login: unexpected status %d: %s", st.Code, msg)
		}
		if code != 200 {
			return fmt.Errorf("qr login: check returned %v", code)
		}
		// A 803 with no cookie is not a usable login: the library writes the
		// session cookies into the global jar, and that jar is the actual proof.
		if !c.HasCookies() {
			return fmt.Errorf("qr login: the scan was accepted but no session cookie was issued")
		}
		if err := c.Save(); err != nil {
			return fmt.Errorf("save login: %w", err)
		}
		fmt.Fprintln(out, "logged in")
		return nil
	}
}

// qrState is the meaning of the provider's poll status, named so the loop reads
// as a state machine and the mapping can be tested without a network.
type qrState int

const (
	// qrConfirmed is 803: the person approved on the phone.
	qrConfirmed qrState = iota
	// qrWaiting is 801: nobody has scanned the code yet.
	qrWaiting
	// qrScanned is 802: scanned, waiting for the person to confirm.
	qrScanned
	// qrExpired is 800: the code timed out.
	qrExpired
	// qrRisky is 8821: the provider thinks this login looks automated.
	qrRisky
	// qrRejected is any code this program does not recognize.
	qrRejected
)

// stateOf maps the provider's poll code to a state.
//
// These numbers are the provider's API, not a choice made here: the upstream
// library's own integration test documents the same set. The earlier version of
// this loop handled 800/801/802 and then treated everything else as "the server
// returned an error", so a successful scan failed with "server returned 803" —
// 803 is the success code.
func stateOf(code int) qrState {
	switch code {
	case 803:
		return qrConfirmed
	case 801:
		return qrWaiting
	case 802:
		return qrScanned
	case 800:
		return qrExpired
	case 8821:
		return qrRisky
	default:
		return qrRejected
	}
}

// LoginFromCookie accepts a cookie string copied from a browser
// (`MUSIC_U=...; __csrf=...;`). It is the fallback when QR approval is not
// possible, and it is deliberately the only other path: a phone/password login
// would store a password-shaped secret, which this program refuses to do.
func (c *Client) LoginFromCookie(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("cookie is empty")
	}
	if !strings.Contains(raw, "MUSIC_U=") {
		return fmt.Errorf("cookie must contain MUSIC_U")
	}
	// The library signs requests from its global jar; seeding it through the
	// same helper the rest of the code uses keeps one source of truth.
	if err := c.seedCookie(raw); err != nil {
		return err
	}
	if !c.HasCookies() {
		return fmt.Errorf("cookie was not accepted")
	}
	return c.Save()
}
