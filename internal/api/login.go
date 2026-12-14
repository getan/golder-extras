package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/cookiejar"
	"strings"
	"time"

	"github.com/go-musicfox/netease-music/service"
	"github.com/go-musicfox/netease-music/util"
)

// QRLogin runs the QR flow to completion, printing the code each time it is
// refreshed. It returns when the person approves in the phone app, the code
// expires, or ctx is cancelled.
//
// The upstream library exposes both halves (GetKey, CheckQR) but no loop: the
// polling, the expiry, and the decision of what "801" means are this program's.
func (c *Client) QRLogin(ctx context.Context, out io.Writer, render func(string) error) error {
	// A new login must start from a clean jar. NetEase answers the unikey
	// request carried with a stale MUSIC_U with risk control (-462,
	// "检测到您的网络环境存在风险"), which is exactly why `login` failed on a
	// machine whose saved session had expired while a plain request succeeded.
	// The old jar is restored on every failure path, so an aborted login never
	// destroys a working session.
	prev := util.GetGlobalCookieJar()
	fresh, err := cookiejar.New(nil)
	if err != nil {
		return fmt.Errorf("qr login: cookie jar: %w", err)
	}
	util.SetGlobalCookieJar(fresh)
	keep := false
	defer func() {
		if !keep {
			util.SetGlobalCookieJar(prev)
		}
	}()

	qr := &service.LoginQRService{}
	code, body, loginURL, err := qr.GetKey()
	if err != nil {
		return fmt.Errorf("qr login: request key: %w", err)
	}
	if code != 200 || qr.UniKey == "" {
		return loginError(code, body)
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
		// The library returns the JSON `code` field, which is the same value the
		// state machine below decides on. It is not a second opinion: keeping it
		// around only invited the old bug, where a 803 success was later rejected
		// by an extra "must be 200" gate.
		_, body, err := qr.CheckQR()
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
		// 803 IS the success code, so a second "code must be 200" gate here
		// contradicts the state machine above and rejected every successful
		// scan. The provider is not consistent about this either: GetKey answers
		// 200, CheckQR answers 200/800/801/802/803 in the same `code` field, and
		// some endpoints use 200 for "success" as well. The status machine is
		// therefore the only authority on what happened; `code` is not
		// re-interpreted afterwards.
		//
		// What actually proves a usable login is the session cookie: the library
		// writes it into the global jar from the response's Set-Cookie. A 803
		// with no cookie would mean the scan was accepted but no session was
		// issued, which is a failure worth reporting precisely.
		if !c.HasCookies() {
			return fmt.Errorf("qr login: the scan was accepted (803) but no session cookie was issued; try again, or use `login -cookie`")
		}
		if err := c.Save(); err != nil {
			return fmt.Errorf("save login: %w", err)
		}
		keep = true
		fmt.Fprintln(out, "logged in")
		return nil
	}
}

// loginError turns the provider's refusal into a sentence. -462 is risk
// control, not a malformed request: the block text says the network
// environment looks risky, and the honest answer is "retry later or paste a
// browser cookie".
func loginError(code float64, body []byte) error {
	if code == -462 {
		msg := blockText(body)
		if msg == "" {
			msg = "检测到您的网络环境存在风险，请稍后再试"
		}
		return fmt.Errorf("qr login: the provider's risk control refused the request (-462): %s; retry later, or use `login -cookie`", msg)
	}
	return fmt.Errorf("qr login: server returned %v", code)
}

// blockText pulls data.blockText out of a risk-control body, if present.
func blockText(body []byte) string {
	var w struct {
		Data struct {
			BlockText string `json:"blockText"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &w) != nil {
		return ""
	}
	return strings.TrimSpace(w.Data.BlockText)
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
	case -462:
		// The key request normally catches this first; a poll can still hit
		// the same risk control mid-scan.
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
