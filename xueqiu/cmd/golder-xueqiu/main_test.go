package main

import "testing"

// TestParsePostRef accepts the two shapes a person can copy: the page path and
// the browser URL.
func TestParsePostRef(t *testing.T) {
	for ref, want := range map[string][2]int64{
		"1566609429/420845489":                         {1566609429, 420845489},
		"https://xueqiu.com/1566609429/420845489":      {1566609429, 420845489},
		"https://www.xueqiu.com/1566609429/420845489/": {1566609429, 420845489},
	} {
		user, status, err := parsePostRef(ref)
		if err != nil {
			t.Fatalf("%q: %v", ref, err)
		}
		if user != want[0] || status != want[1] {
			t.Fatalf("%q = %d/%d, want %d/%d", ref, user, status, want[0], want[1])
		}
	}
	for _, bad := range []string{"", "420845489", "x/1", "1/y", "0/1"} {
		if _, _, err := parsePostRef(bad); err == nil {
			t.Fatalf("%q should be rejected", bad)
		}
	}
}
