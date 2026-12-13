package xqapi

import (
	"encoding/json"
	"testing"
)

// TestNormalizeSymbol pins the code forms a person types: a bare A-share
// number, a Hong Kong number, and a fully qualified symbol.
func TestNormalizeSymbol(t *testing.T) {
	tests := map[string]string{
		"600000":   "SH600000",
		"000001":   "SZ000001",
		"300750":   "SZ300750",
		"830799":   "BJ830799",
		"00700":    "00700",
		"HK00700":  "00700",
		"SH600000": "SH600000",
		"baba":     "BABA",
		"":         "",
	}
	for in, want := range tests {
		if got := NormalizeSymbol(in); got != want {
			t.Errorf("NormalizeSymbol(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestFlexFloat covers the provider's habit of returning numbers as strings,
// and its "—" placeholder for missing values.
func TestFlexFloat(t *testing.T) {
	var v struct {
		A FlexFloat `json:"a"`
		B FlexFloat `json:"b"`
		C FlexFloat `json:"c"`
	}
	if err := json.Unmarshal([]byte(`{"a":1.5,"b":"0.8994","c":"—"}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A.Float() != 1.5 || v.B.Float() != 0.8994 || v.C.Float() != 0 {
		t.Fatalf("decoded %+v", v)
	}
}
