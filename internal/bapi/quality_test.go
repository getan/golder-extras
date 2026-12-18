package bapi

import "testing"

func TestPickDashVideoHonorsQualityCeiling(t *testing.T) {
	videos := []dashVideo{
		{ID: QN1080P, BaseURL: "1080p-avc", Width: 1920, Height: 1080, Codecs: "avc1.640033"},
		{ID: QN720P, BaseURL: "720p-hevc", Width: 1280, Height: 720, Codecs: "hev1.1.6"},
		{ID: QN720P, BaseURL: "720p-avc", Width: 1280, Height: 720, Codecs: "avc1.64001F"},
		{ID: QN480P, BaseURL: "480p-avc", Width: 854, Height: 480, Codecs: "avc1.64001F"},
		{ID: QN360P, BaseURL: "360p-avc", Width: 640, Height: 360, Codecs: "avc1.64001E"},
	}
	for _, tc := range []struct {
		name string
		qn   int
		want string
	}{
		{"1080p", QN1080P, "1080p-avc"},
		{"720p prefers avc within ceiling", QN720P, "720p-avc"},
		{"480p", QN480P, "480p-avc"},
		{"360p", QN360P, "360p-avc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := pickDashVideo(videos, tc.qn); got.BaseURL != tc.want {
				t.Fatalf("pickDashVideo(qn=%d) = %q, want %q", tc.qn, got.BaseURL, tc.want)
			}
		})
	}
	// If the provider omits every stream at or below the ceiling, use the
	// lowest it did return rather than silently upgrading to the best-first head.
	highOnly := []dashVideo{
		{ID: QN1080P, BaseURL: "1080p", Codecs: "avc1"},
		{ID: QN720P, BaseURL: "720p", Codecs: "avc1"},
	}
	if got := pickDashVideo(highOnly, QN480P); got.BaseURL != "720p" {
		t.Fatalf("fallback = %q, want lowest available", got.BaseURL)
	}
}
