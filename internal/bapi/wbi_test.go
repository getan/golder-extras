package bapi

import (
	"net/url"
	"strings"
	"testing"
)

// TestMixKeysUsesThePublishedPermutation pins the key derivation. The table is
// the protocol; a wrong entry yields a mixin that signs nothing, and every
// signed endpoint answers -403.
func TestMixKeysUsesThePublishedPermutation(t *testing.T) {
	raw := "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-_"
	if len(raw) != 64 {
		t.Fatalf("fixture must be 64 chars, got %d", len(raw))
	}
	got := mixKeys(raw)
	if len(got) != 32 {
		t.Fatalf("mixin length = %d, want 32", len(got))
	}
	// The first four indices are 46,47,18,2; that is enough to catch a shifted
	// or re-ordered table.
	want := string([]byte{raw[46], raw[47], raw[18], raw[2]})
	if !strings.HasPrefix(got, want) {
		t.Fatalf("mixin starts %q, want %q", got[:4], want)
	}
	if mixKeys("short") != "" {
		t.Fatal("a short key pair must not produce a mixin")
	}
}

// TestKeyFromURL takes the file stem, not the whole URL.
func TestKeyFromURL(t *testing.T) {
	if got := keyFromURL("https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png"); got != "7cd084941338484aae1ad9425b84077c" {
		t.Fatalf("keyFromURL = %q", got)
	}
	if got := keyFromURL("abc"); got != "abc" {
		t.Fatalf("plain name = %q", got)
	}
}

// TestSignIsDeterministicAndStripsFilteredChars: the signature must not depend
// on map order, and the characters Bilibili's own signer removes must be gone
// before hashing or the server disagrees.
func TestSignIsDeterministicAndStripsFilteredChars(t *testing.T) {
	const mixin = "ea1db124af3c7062474693fa704f4ff8"
	params := url.Values{
		"keyword": {"a!b(c)d*e'f"},
		"page":    {"1"},
		"wts":     {"1700000000"},
	}
	first := Sign(mixin, params)
	second := Sign(mixin, url.Values{
		"page":    {"1"},
		"wts":     {"1700000000"},
		"keyword": {"a!b(c)d*e'f"},
	})
	if first.Get("w_rid") != second.Get("w_rid") {
		t.Fatalf("signature depends on map order: %s vs %s", first.Get("w_rid"), second.Get("w_rid"))
	}
	if got := first.Get("keyword"); got != "abcdef" {
		t.Fatalf("filtered keyword = %q, want abcdef", got)
	}
	if len(first.Get("w_rid")) != 32 {
		t.Fatalf("w_rid = %q, not an md5 hex", first.Get("w_rid"))
	}
}

// TestSignAddsWts: a caller that omits wts gets one, because the endpoint
// rejects a signature without it.
func TestSignAddsWts(t *testing.T) {
	got := Sign("mixin", url.Values{"a": {"b"}})
	if got.Get("wts") == "" {
		t.Fatal("wts was not added")
	}
}
