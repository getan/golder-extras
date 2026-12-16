package xqapi

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"strings"
	"time"

	utls "github.com/refraction-networking/utls"
)

// newHTTPClient returns a client whose TLS ClientHello matches Chrome's.
//
// Xueqiu sits behind a WAF that answers Go's default handshake with an HTML
// "Security Verification" page. A Chrome-like handshake gets ordinary API
// JSON for the same cookies, and lets the homepage issue its acw_tc cookie.
func newHTTPClient(jar http.CookieJar) *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		// Dial direct: on macOS ProxyFromEnvironment returns the system proxy
		// (127.0.0.1:7897 on this machine), and that proxy's exit is what the
		// WAF answers with Security Verification. The same uTLS handshake
		// direct gets the normal page and API JSON.
		Proxy: nil,
		// Force HTTP/1.1: uTLS Chrome + HTTP/2 (Go's h2 stack) still trips the
		// WAF's Security Verification page, while the same uTLS handshake over
		// HTTP/1.1 gets the normal page and API JSON.
		ForceAttemptHTTP2:     false,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConns:          16,
		ExpectContinueTimeout: time.Second,
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			raw, err := dialer.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				host = addr
			}
			cfg := &utls.Config{
				ServerName: host,
				MinVersion: tls.VersionTLS12,
				NextProtos: []string{"http/1.1"},
			}
			conn := utls.UClient(raw, cfg, utls.HelloChrome_Auto)
			if err := conn.HandshakeContext(ctx); err != nil {
				_ = raw.Close()
				return nil, err
			}
			return conn, nil
		},
	}
	return &http.Client{Timeout: 20 * time.Second, Jar: jar, Transport: tr}
}

// mergeSetCookies folds a response's Set-Cookie values into the raw cookie
// string, replacing same-named cookies and keeping the rest.
func mergeSetCookies(raw string, resp *http.Response) string {
	added := resp.Cookies()
	if len(added) == 0 {
		return raw
	}
	vals := make(map[string]string)
	var order []string
	add := func(k, v string) {
		if _, ok := vals[k]; !ok {
			order = append(order, k)
		}
		vals[k] = v
	}
	for _, part := range strings.Split(raw, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		add(strings.TrimSpace(k), strings.TrimSpace(v))
	}
	for _, ck := range added {
		if ck.Name != "" {
			add(ck.Name, ck.Value)
		}
	}
	out := make([]string, 0, len(order))
	for _, k := range order {
		out = append(out, k+"="+vals[k])
	}
	return strings.Join(out, "; ")
}
