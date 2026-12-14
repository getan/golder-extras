package api

import (
	"strings"
	"testing"
)

// TestStateOfCoversTheProviderCodes pins the mapping that broke a real login:
// 803 is the SUCCESS code, and the old loop treated every unrecognized code as
// "the server returned an error", so a scan that worked reported failure.
func TestStateOfCoversTheProviderCodes(t *testing.T) {
	cases := map[int]qrState{
		803:  qrConfirmed,
		802:  qrScanned,
		801:  qrWaiting,
		800:  qrExpired,
		8821: qrRisky,
		// -462 is the same risk control arriving from the key request; a poll
		// can see it too, and it must not read as an unknown error.
		-462: qrRisky,
		0:    qrRejected,
		500:  qrRejected,
		-1:   qrRejected,
	}
	for code, want := range cases {
		if got := stateOf(code); got != want {
			t.Errorf("stateOf(%d) = %v, want %v", code, got, want)
		}
	}
}

// TestLoginErrorExplainsRiskControl: the person saw only "server returned
// -462", which says nothing actionable. The message must name the cause and
// the fallback.
func TestLoginErrorExplainsRiskControl(t *testing.T) {
	body := []byte(`{"code":-462,"data":{"blockText":"检测到您的网络环境存在风险，请稍后再试"}}`)
	err := loginError(-462, body)
	if err == nil {
		t.Fatal("no error for -462")
	}
	for _, want := range []string{"-462", "风险", "login -cookie"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message %q is missing %q", err, want)
		}
	}
}

// TestLoginErrorKeepsOtherCodesShort: a non-risk refusal still reports the
// code rather than pretending to know a cause.
func TestLoginErrorKeepsOtherCodesShort(t *testing.T) {
	err := loginError(500, nil)
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("message = %v, want the code", err)
	}
}

// TestConfirmedIsNotAnError is the regression itself: the loop must treat 803 as
// a success path rather than falling into the error branch.
func TestConfirmedIsNotAnError(t *testing.T) {
	if stateOf(803) != qrConfirmed {
		t.Fatal("803 must be the confirmed state, not an error")
	}
	// The states that end the wait with an error must be distinct from success.
	for _, code := range []int{800, 8821} {
		if st := stateOf(code); st == qrConfirmed {
			t.Errorf("%d must not be treated as success", code)
		}
	}
}

// TestWaitingStatesKeepPolling documents which codes continue the loop: a
// scanner that is waiting or scanned-but-unconfirmed must not end the login.
func TestWaitingStatesKeepPolling(t *testing.T) {
	for _, code := range []int{801, 802} {
		if st := stateOf(code); st != qrWaiting && st != qrScanned {
			t.Errorf("%d should keep polling, got %v", code, st)
		}
	}
}
