package bapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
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

	got, err := c.PublishDynamic(context.Background(), "hello dynamic", nil)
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
	_, err := c.PublishDynamic(context.Background(), "hello", nil)
	if !errors.Is(err, ErrLoginRequired) {
		t.Fatalf("err = %v, want ErrLoginRequired", err)
	}
}

func TestPublishDynamicMissingCSRF(t *testing.T) {
	c := New(t.TempDir())
	if err := c.SetCookie("SESSDATA=abc"); err != nil {
		t.Fatal(err)
	}
	_, err := c.PublishDynamic(context.Background(), "hello", nil)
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
	_, err := c.PublishDynamic(context.Background(), "hello", nil)
	if err == nil || !strings.Contains(err.Error(), "4100001") ||
		!strings.Contains(err.Error(), "bad dynamic") {
		t.Fatalf("err = %v", err)
	}
}

func TestPublishDynamicWithImage(t *testing.T) {
	dir := t.TempDir()
	imagePath := filepath.Join(dir, "test.png")
	if err := os.WriteFile(imagePath, []byte("fake png"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := New(t.TempDir())
	c.apiBase = "https://api.fake"
	if err := c.SetCookie("SESSDATA=abc; bili_jct=csrf-token"); err != nil {
		t.Fatal(err)
	}
	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		switch r.URL.Path {
		case "/x/dynamic/feed/draw/upload_bfs":
			if !strings.Contains(string(body), `name="file_up"`) {
				t.Fatalf("multipart body has no file_up: %s", body)
			}
			resp := `{"code":0,"message":"success","data":{"image_url":"https://i0.hdslb.com/bfs/album/test.png","image_width":1225,"image_height":850,"img_size":12.5}}`
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(resp))}, nil
		case "/x/dynamic/feed/create/dyn":
			if r.URL.Query().Get("csrf") != "csrf-token" {
				t.Fatalf("csrf = %q", r.URL.Query().Get("csrf"))
			}
			var payload struct {
				DynReq struct {
					Scene int `json:"scene"`
					Pics  []struct {
						ImgSrc    string  `json:"img_src"`
						ImgWidth  int     `json:"img_width"`
						ImgHeight int     `json:"img_height"`
						ImgSize   float64 `json:"img_size"`
					} `json:"pics"`
					Content struct {
						Contents []struct {
							RawText string `json:"raw_text"`
							Type    int    `json:"type"`
						} `json:"contents"`
					} `json:"content"`
				} `json:"dyn_req"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatal(err)
			}
			d := payload.DynReq
			if d.Scene != 2 || len(d.Pics) != 1 ||
				d.Pics[0].ImgSrc != "https://i0.hdslb.com/bfs/album/test.png" ||
				d.Pics[0].ImgWidth != 1225 || d.Pics[0].ImgHeight != 850 ||
				len(d.Content.Contents) != 1 || d.Content.Contents[0].RawText != "hello image" {
				t.Fatalf("dyn_req = %+v", d)
			}
			resp := `{"code":0,"data":{"dynamic_id":123,"dynamic_id_str":"123","create_result":1}}`
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(resp))}, nil
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL)
			return nil, nil
		}
	})
	got, err := c.PublishDynamic(context.Background(), "hello image", []string{imagePath})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 123 || got.IDStr != "123" || got.URL != "https://t.bilibili.com/123" {
		t.Fatalf("got = %+v", got)
	}
}

func TestPublishDynamicRejectsVideo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.mp4")
	if err := os.WriteFile(path, []byte("fake mp4"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := New(t.TempDir())
	if err := c.SetCookie("SESSDATA=abc; bili_jct=csrf-token"); err != nil {
		t.Fatal(err)
	}
	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatal("a video attachment must not reach Bilibili's dynamic endpoint")
		return nil, nil
	})
	_, err := c.PublishDynamic(context.Background(), "clip", []string{path})
	if err == nil || !strings.Contains(err.Error(), "jpg/png/gif") ||
		!strings.Contains(err.Error(), "投稿") {
		t.Fatalf("err = %v", err)
	}
}
