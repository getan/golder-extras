package bapi

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// mixinTable is the fixed permutation Bilibili's bundle uses to weave the two
// wbi keys together. It is part of the protocol, not a choice of ours.
var mixinTable = [64]int{
	46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35,
	27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13,
	37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4,
	22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52,
}

// WBI returns the current mixin key, fetching the nav keys when they are stale.
// The keys rotate daily, so a cached value is kept for at most an hour.
func (c *Client) WBI(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.mixin != "" && time.Since(c.mixAt) < time.Hour {
		m := c.mixin
		c.mu.Unlock()
		return m, nil
	}
	c.mu.Unlock()

	raw, err := c.raw(ctx, http.MethodGet, c.apiBase+"/x/web-interface/nav", nil)
	if err != nil {
		return "", fmt.Errorf("bilibili: fetch wbi keys: %w", err)
	}
	// nav answers code -101 for an anonymous visitor and still carries the
	// keys, so it is decoded directly instead of through the envelope gate.
	var nav struct {
		Data struct {
			WBI struct {
				ImgURL string `json:"img_url"`
				SubURL string `json:"sub_url"`
			} `json:"wbi_img"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &nav); err != nil {
		return "", fmt.Errorf("bilibili: decode nav: %w", err)
	}
	img := keyFromURL(nav.Data.WBI.ImgURL)
	sub := keyFromURL(nav.Data.WBI.SubURL)
	if len(img) < 32 || len(sub) < 32 {
		return "", fmt.Errorf("bilibili: nav did not return wbi keys")
	}
	mixin := mixKeys(img + sub)
	c.mu.Lock()
	c.mixin, c.mixAt = mixin, time.Now()
	c.mu.Unlock()
	return mixin, nil
}

// keyFromURL takes the file name of a wbi key URL and drops its extension.
func keyFromURL(u string) string {
	if i := strings.LastIndexByte(u, '/'); i >= 0 {
		u = u[i+1:]
	}
	if i := strings.IndexByte(u, '.'); i >= 0 {
		u = u[:i]
	}
	return u
}

// mixKeys applies the permutation and keeps the first 32 characters.
//
// The table has 64 entries, but the mixin key is 32: Bilibili's own signer
// slices the joined keys to 32 before permuting. Taking all 64 produced a
// mixin that signed nothing, and every signed endpoint answered with a refusal.
func mixKeys(raw string) string {
	if len(raw) < 64 {
		return ""
	}
	var b strings.Builder
	for _, i := range mixinTable {
		b.WriteByte(raw[i])
		if b.Len() == 32 {
			break
		}
	}
	return b.String()
}

// Sign returns params plus wts and w_rid, ready to send. Values containing the
// characters Bilibili filters are stripped first, exactly as the site's own JS
// does; otherwise the signature and the server disagree.
func Sign(mixin string, params url.Values) url.Values {
	out := url.Values{}
	for k, vs := range params {
		for _, v := range vs {
			out.Add(k, filterValue(v))
		}
	}
	if out.Get("wts") == "" {
		out.Set("wts", strconv.FormatInt(time.Now().Unix(), 10))
	}
	keys := make([]string, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var q strings.Builder
	for i, k := range keys {
		if i > 0 {
			q.WriteByte('&')
		}
		q.WriteString(url.QueryEscape(k))
		q.WriteByte('=')
		q.WriteString(url.QueryEscape(out.Get(k)))
	}
	sum := md5.Sum([]byte(q.String() + mixin))
	out.Set("w_rid", hex.EncodeToString(sum[:]))
	return out
}

// filterValue removes !'()* which Bilibili's signer drops from values.
func filterValue(v string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '!', '\'', '(', ')', '*':
			return -1
		}
		return r
	}, v)
}
