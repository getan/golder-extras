package daemon

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

// Request and Response are the whole wire protocol between a daemon and its
// clients (the terminal UI and the MCP adapter). It is line-delimited JSON over
// a Unix socket in the private state directory; the token is the only
// credential and never appears in argv or a log.
type Request struct {
	Token  string          `json:"token"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// MaxRequestBytes bounds one frame.
const MaxRequestBytes = 1 << 20

func newToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// EnsureToken returns the daemon token, creating it 0600 on first use. The
// client reads the same file, so only an account that can read this private
// directory can talk to the daemon.
func EnsureToken(s State) (string, error) {
	if b, err := os.ReadFile(s.Token); err == nil && len(b) > 0 {
		return string(b), nil
	}
	token, err := newToken()
	if err != nil {
		return "", err
	}
	f, createErr := os.OpenFile(s.Token, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if createErr != nil {
		// Another process won the race. Its file can exist for a moment before
		// the token has been written, so wait for non-empty content instead of
		// failing daemon startup on the empty window.
		deadline := time.Now().Add(2 * time.Second)
		for {
			b, readErr := os.ReadFile(s.Token)
			if readErr == nil && len(b) > 0 {
				return string(b), nil
			}
			if !time.Now().Before(deadline) {
				if readErr != nil {
					return "", fmt.Errorf("read concurrent daemon token: %w", readErr)
				}
				return "", fmt.Errorf("create daemon token: %w", createErr)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if _, err := f.WriteString(token); err != nil {
		_ = f.Close()
		_ = os.Remove(s.Token)
		return "", err
	}
	return token, f.Close()
}

func tokenEqual(got, want string) bool {
	if len(got) != len(want) || len(want) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// Dial connects to a running daemon and authenticates.
func Dial(s State) (*Client, error) {
	token, err := EnsureToken(s)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialTimeout("unix", s.Socket, 2*time.Second)
	if err != nil {
		return nil, fmt.Errorf("no running daemon at %s (start one with `daemon`): %w", s.Socket, err)
	}
	return &Client{conn: conn, token: token, r: bufio.NewReader(conn)}, nil
}

// DialIfRunning connects only when a socket file exists, without creating a
// token as a side effect.
func DialIfRunning(s State) (*Client, error) {
	if _, err := os.Stat(s.Socket); err != nil {
		return nil, err
	}
	return Dial(s)
}

// Client is one authenticated daemon connection.
type Client struct {
	conn  net.Conn
	token string
	r     *bufio.Reader
}

func (c *Client) Close() error { return c.conn.Close() }

// Call sends one request and decodes the result into out.
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(3 * time.Minute)
	}
	_ = c.conn.SetDeadline(deadline)
	var raw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		raw = b
	}
	if err := json.NewEncoder(c.conn).Encode(Request{Token: c.token, Method: method, Params: raw}); err != nil {
		return fmt.Errorf("send request: %w", err)
	}
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	var resp Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	if !resp.OK {
		if resp.Error == "" {
			return errors.New("daemon refused the request")
		}
		return errors.New(resp.Error)
	}
	if out == nil || len(resp.Result) == 0 {
		return nil
	}
	return json.Unmarshal(resp.Result, out)
}

// CallOnce dials, performs one call, and closes. Clients use this instead of
// holding a long-lived connection, so a restarted daemon is picked up on the
// next call.
func CallOnce(ctx context.Context, s State, method string, params, out any) error {
	c, err := Dial(s)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Call(ctx, method, params, out)
}

// Handler answers one authenticated request.
type Handler func(context.Context, Request) (any, error)

// Serve accepts connections until ctx is cancelled.
func Serve(ctx context.Context, s State, handler Handler) error {
	WriteBuildStamp(s)
	token, err := EnsureToken(s)
	if err != nil {
		return err
	}
	_ = os.Remove(s.Socket)
	ln, err := net.Listen("unix", s.Socket)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(s.Socket)
	}()
	if err := os.Chmod(s.Socket, 0o600); err != nil {
		return fmt.Errorf("socket permissions: %w", err)
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go handleConn(ctx, conn, token, handler)
	}
}

func handleConn(ctx context.Context, conn net.Conn, token string, handler Handler) {
	defer conn.Close()
	r := bufio.NewReaderSize(conn, 64<<10)
	line, err := r.ReadBytes('\n')
	if err != nil || len(line) > MaxRequestBytes {
		return
	}
	var req Request
	if err := json.Unmarshal(line, &req); err != nil || !tokenEqual(req.Token, token) {
		_ = json.NewEncoder(conn).Encode(Response{Error: "unauthorized"})
		return
	}
	_ = conn.SetDeadline(time.Now().Add(3 * time.Minute))
	result, err := handler(ctx, req)
	if err != nil {
		_ = json.NewEncoder(conn).Encode(Response{Error: err.Error()})
		return
	}
	b, err := json.Marshal(result)
	if err != nil {
		_ = json.NewEncoder(conn).Encode(Response{Error: err.Error()})
		return
	}
	_ = json.NewEncoder(conn).Encode(Response{OK: true, Result: b})
}

// DecodeParams unmarshals a request's parameters, reporting which method needed
// them when the caller forgot.
func DecodeParams(req Request, v any) error {
	if len(req.Params) == 0 {
		return fmt.Errorf("%s needs parameters", req.Method)
	}
	return json.Unmarshal(req.Params, v)
}
