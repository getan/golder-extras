package xcli

import "testing"

func TestMediaFinalizeResponseURL(t *testing.T) {
	const finalize = "https://upload.x.com/i/media/upload.json?command=FINALIZE&media_id=123"
	if !isMediaFinalizeResponse(finalize) {
		t.Fatalf("FINALIZE URL must match: %s", finalize)
	}
	if isMediaFinalizeResponse("https://upload.x.com/i/media/upload.json?command=APPEND&media_id=123") {
		t.Fatal("APPEND URL must not match FINALIZE")
	}
}
