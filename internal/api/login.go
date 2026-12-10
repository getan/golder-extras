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
		switch st.Code {
		case 800:
			return fmt.Errorf("qr login: the code expired")
		case 801:
			continue // waiting for the scan
		case 802:
			fmt.Fprintln(out, "scanned; confirm on the phone")
			continue
		}
		if code != 200 {
			return fmt.Errorf("qr login: server returned %v", code)
		}
		// Anything else is treated as success only if a jar resulted: the
		// library writes the session cookies into the global jar, which is the
		// real proof of login.
		if !c.HasCookies() {
			return fmt.Errorf("qr login: confirmed but no session cookie was issued")
		}
		if err := c.Save(); err != nil {
			return fmt.Errorf("save login: %w", err)
		}
		fmt.Fprintln(out, "logged in")
		return nil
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
