package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TargetFiles derives a confirmation target from the exact text and local media
// files. Each file contributes its absolute path, size and modification time, so
// an approved ticket cannot silently post a different set of attachments.
func TargetFiles(text string, files []string) int64 {
	parts := make([]string, 0, len(files)+1)
	parts = append(parts, text)
	for _, file := range files {
		abs, err := filepath.Abs(file)
		if err != nil {
			abs = file
		}
		info, err := os.Stat(file)
		if err == nil {
			parts = append(parts, fmt.Sprintf("%s:%d:%d", abs, info.Size(), info.ModTime().UnixNano()))
		} else {
			parts = append(parts, abs)
		}
	}
	return TargetText(strings.Join(parts, "\x00"))
}
