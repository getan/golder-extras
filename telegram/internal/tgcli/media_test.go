package tgcli

import "testing"

func TestSafeName(t *testing.T) {
	cases := map[string]string{
		"photo-123-456":  "photo-123-456",
		"../../etc/pass": "______etc_pass",
		"file name.jpg":  "file_name.jpg",
		"":               "media",
		"..":             "media",
		".":              "media",
		"ok.tar.gz":      "ok_tar.gz",
	}
	for in, want := range cases {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSafeNameStaysInCache(t *testing.T) {
	for _, in := range []string{"../x", "/abs", "a/b", `\win`, "with space"} {
		got := safeName(in)
		if got == "" || got[0] == '/' || got == ".." || got == "." {
			t.Fatalf("safeName(%q) = %q", in, got)
		}
	}
}

func TestTokenEqual(t *testing.T) {
	if !tokenEqual("abc", "abc") {
		t.Fatal("equal tokens rejected")
	}
	for _, pair := range [][2]string{{"abc", "abd"}, {"abc", ""}, {"", ""}, {"abcd", "abc"}} {
		if tokenEqual(pair[0], pair[1]) {
			t.Fatalf("tokenEqual(%q,%q) accepted", pair[0], pair[1])
		}
	}
}

func TestHumanSize(t *testing.T) {
	if got := humanSize(512); got != "512 B" {
		t.Errorf("got %q", got)
	}
	if got := humanSize(2048); got != "2.0 KiB" {
		t.Errorf("got %q", got)
	}
}
