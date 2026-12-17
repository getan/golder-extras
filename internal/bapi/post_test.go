package bapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestPublishDynamic(t *testing.T) {
	c := New(t.TempDir())
	c.vcBase = "https://api.vc.fake"
	if err := c.SetCookie("SESSDATA=abc; bili_jct=csrf-token"); err != nil {
		t.Fatal(err)
	}
	var form url.Values
	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.Host != "api.vc.fake" ||
			r.URL.Path != "/dynamic_svr/v1/dynamic_svr/create" {
			t.Fatalf("request = %s %s", r.Method, r.URL)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		form, err = url.ParseQuery(string(body))
		if err != nil {
			t.Fatal(err)
		}
		cookie := r.Header.Get("Cookie")
		if !strings.Contains(cookie, "bili_jct=csrf-token") ||
			!strings.Contains(cookie, "SESSDATA=abc") {
			t.Fatalf("cookie header = %q", cookie)
		}
		resp := `{"code":0,"data":{"result":0,"errmsg":"ok","dynamic_id":588320531406678918,"dynamic_id_str":"588320531406678918","create_result":1}}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(resp)),
		}, nil
	})

	got, err := c.PublishDynamic(context.Background(), "hello dynamic")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 588320531406678918 || got.IDStr != "588320531406678918" ||
		got.URL != "https://t.bilibili.com/588320531406678918" || got.Text != "hello dynamic" {
		t.Fatalf("got = %+v", got)
	}
	if form.Get("content") != "hello dynamic" || form.Get("type") != "4" ||
		form.Get("dynamic_id") != "0" || form.Get("csrf_token") != "csrf-token" ||
		form.Get("csrf") != "csrf-token" || form.Get("extension") == "" {
		t.Fatalf("form = %v", form)
	}
}

func TestPublishDynamicLoginRequired(t *testing.T) {
	c := New(t.TempDir())
	_, err := c.PublishDynamic(context.Background(), "hello")
	if !errors.Is(err, ErrLoginRequired) {
		t.Fatalf("err = %v, want ErrLoginRequired", err)
	}
}

func TestPublishDynamicMissingCSRF(t *testing.T) {
	c := New(t.TempDir())
	if err := c.SetCookie("SESSDATA=abc"); err != nil {
		t.Fatal(err)
	}
	_, err := c.PublishDynamic(context.Background(), "hello")
	if err == nil || !strings.Contains(err.Error(), "bili_jct") {
		t.Fatalf("err = %v", err)
	}
}

func TestPublishDynamicServerError(t *testing.T) {
	c := New(t.TempDir())
	c.vcBase = "https://api.vc.fake"
	if err := c.SetCookie("SESSDATA=abc; bili_jct=csrf-token"); err != nil {
		t.Fatal(err)
	}
	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"code":4100001,"message":"bad dynamic"}`)),
		}, nil
	})
	_, err := c.PublishDynamic(context.Background(), "hello")
	if err == nil || !strings.Contains(err.Error(), "4100001") ||
		!strings.Contains(err.Error(), "bad dynamic") {
		t.Fatalf("err = %v", err)
	}
}
