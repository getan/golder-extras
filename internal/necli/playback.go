package necli

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// RepeatMode is how the queue advances when a track ends on its own.
type RepeatMode string

const (
	RepeatLoop    RepeatMode = "loop"    // whole list, wrapping (default)
	RepeatOne     RepeatMode = "one"     // the same track again
	RepeatShuffle RepeatMode = "shuffle" // random other entry
)

var repeatOrder = []RepeatMode{RepeatLoop, RepeatOne, RepeatShuffle}

func (r RepeatMode) valid() bool {
	for _, m := range repeatOrder {
		if m == r {
			return true
		}
	}
	return false
}

func (r RepeatMode) next() RepeatMode {
	for i, m := range repeatOrder {
		if m == r {
			return repeatOrder[(i+1)%len(repeatOrder)]
		}
	}
	return RepeatLoop
}

func (r RepeatMode) label() string {
	switch r {
	case RepeatOne:
		return "单曲循环"
	case RepeatShuffle:
		return "随机"
	default:
		return "列表循环"
	}
}

// playbackPrefs is the small JSON file beside the cookies. Only preferences a
// person changed live here, so deleting it restores the defaults.
type playbackPrefs struct {
	Repeat RepeatMode `json:"repeat"`
}

func prefsPath(dir string) string { return filepath.Join(dir, "playback.json") }

// loadRepeat reads the saved mode; a missing or unreadable file is the default.
func loadRepeat(dir string) RepeatMode {
	b, err := os.ReadFile(prefsPath(dir))
	if err != nil {
		return RepeatLoop
	}
	var p playbackPrefs
	if json.Unmarshal(b, &p) != nil || !p.Repeat.valid() {
		return RepeatLoop
	}
	return p.Repeat
}

func saveRepeat(dir string, mode RepeatMode) error {
	b, err := json.Marshal(playbackPrefs{Repeat: mode})
	if err != nil {
		return err
	}
	return os.WriteFile(prefsPath(dir), b, 0o600)
}
