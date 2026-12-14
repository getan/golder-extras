package bapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// navTransport answers nav with a body shaped like the real API's.
type navTransport struct{ body string }

func (t navTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": {"application/json; charset=utf-8"}},
		Body:       io.NopCloser(strings.NewReader(t.body)),
		Request:    r,
	}, nil
}

// TestReadNavDecodesLevelInfoObject is the regression for "logged in, but every
// command says visitor". nav sends level_info as an object, not a number; the
// old struct declared it as int, so json.Unmarshal failed on every signed-in
// answer and the failure was reported as "not logged in".
func TestReadNavDecodesLevelInfoObject(t *testing.T) {
	body := `{"code":0,"message":"OK","ttl":1,"data":{"isLogin":true,"mid":5862805,` +
		`"uname":"tester","level_info":{"current_level":5,"current_min":1080,` +
		`"current_exp":0,"next_exp":0}}}`
	c := New(t.TempDir())
	c.SetTransportForTest(navTransport{body: body})
	a, diag, known := c.ReadNav(context.Background())
	if !known {
		t.Fatalf("known = false with a valid answer: %s", diag)
	}
	if !a.LoggedIn {
		t.Fatalf("nav says isLogin=true but ReadNav reports a visitor: %s", diag)
	}
	if a.Name != "tester" || a.UserID != 5862805 || a.Level != 5 {
		t.Fatalf("account = %+v, want tester/5862805/level 5", a)
	}
}

// TestReadNavKeepsAVisitorAVisitor: the same shape with isLogin=false must stay
// a definite visitor, not an unknown.
func TestReadNavKeepsAVisitorAVisitor(t *testing.T) {
	body := `{"code":-101,"message":"账号未登录","data":{"isLogin":false,"level_info":{"current_level":0}}}`
	c := New(t.TempDir())
	c.SetTransportForTest(navTransport{body: body})
	a, diag, known := c.ReadNav(context.Background())
	if a.LoggedIn {
		t.Fatal("a visitor must not read as signed in")
	}
	if !known {
		t.Fatalf("a well-formed visitor answer is known, got unknown: %s", diag)
	}
}
