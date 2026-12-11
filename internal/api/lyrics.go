package api

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// LyricLine is one timed lyric line. Time is seconds from the start of the
// track, which is the same clock the player reports.
type LyricLine struct {
	Time float64 `json:"time"`
	Text string  `json:"text"`
}

// lyricTag matches an LRC timestamp: [mm:ss], [mm:ss.xx] or [mm:ss.xxx].
var lyricTag = regexp.MustCompile(`\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)

// parseLRC turns an LRC document into sorted timed lines. Metadata tags
// ([ti:], [ar:], [by:]) and empty lines are dropped; one line may carry
// several timestamps, which is how LRC represents a repeated chorus.
func parseLRC(doc string) []LyricLine {
	var out []LyricLine
	for _, raw := range strings.Split(doc, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" {
			continue
		}
		tags := lyricTag.FindAllStringSubmatchIndex(line, -1)
		if len(tags) == 0 {
			continue
		}
		text := strings.TrimSpace(lyricTag.ReplaceAllString(line, ""))
		if text == "" {
			continue
		}
		for _, tag := range tags {
			min, _ := strconv.Atoi(line[tag[2]:tag[3]])
			sec, _ := strconv.Atoi(line[tag[4]:tag[5]])
			frac := 0.0
			if tag[6] >= 0 {
				digits := line[tag[6]:tag[7]]
				v, _ := strconv.Atoi(digits)
				frac = float64(v) / pow10(len(digits))
			}
			out = append(out, LyricLine{
				Time: float64(min*60+sec) + frac,
				Text: text,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time < out[j].Time })
	return out
}

func pow10(n int) float64 {
	v := 1.0
	for i := 0; i < n; i++ {
		v *= 10
	}
	return v
}

// lineAt returns the index of the line playing at pos, or -1 before the first
// timestamp.
func lineAt(lines []LyricLine, pos float64) int {
	idx := -1
	for i, l := range lines {
		if l.Time <= pos {
			idx = i
		} else {
			break
		}
	}
	return idx
}
