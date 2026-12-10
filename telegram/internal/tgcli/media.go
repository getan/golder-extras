package tgcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
)

// Media kinds as the terminal shows them. Video is deliberately absent: the
// terminal client treats video as an opaque file and never plays it itself.
const (
	MediaNone    = ""
	MediaPhoto   = "photo"
	MediaVoice   = "voice"
	MediaAudio   = "audio"
	MediaFile    = "file"
	MediaSticker = "sticker"
)

// MediaRef locates one downloadable object. It is stored in the message so a
// later `/open` can fetch without re-reading history.
type MediaRef struct {
	Kind       string `json:"kind"`
	Name       string `json:"name,omitempty"`
	Size       int64  `json:"size,omitempty"`
	MIME       string `json:"mime,omitempty"`
	Duration   int    `json:"duration,omitempty"`
	FileID     int64  `json:"file_id,omitempty"`
	AccessHash int64  `json:"access_hash,omitempty"`
	DCID       int    `json:"dc_id,omitempty"`
	photo      tg.PhotoClass
	document   tg.DocumentClass
}

// mediaRefOf describes the media of one message without downloading it.
func mediaRefOf(m *tg.Message) MediaRef {
	media, ok := m.Media.(*tg.MessageMediaPhoto)
	if ok {
		photo, ok := media.Photo.(*tg.Photo)
		if !ok {
			return MediaRef{}
		}
		return MediaRef{Kind: MediaPhoto, MIME: "image/jpeg", photo: photo}
	}
	docMedia, ok := m.Media.(*tg.MessageMediaDocument)
	if !ok {
		return MediaRef{}
	}
	doc, ok := docMedia.Document.(*tg.Document)
	if !ok {
		return MediaRef{}
	}
	ref := MediaRef{Kind: MediaFile, Name: fileName(doc), Size: doc.Size,
		MIME: doc.MimeType, FileID: doc.ID, AccessHash: doc.AccessHash,
		DCID: doc.DCID, document: doc}
	attrs := doc.Attributes
	for _, a := range attrs {
		switch v := a.(type) {
		case *tg.DocumentAttributeAudio:
			if v.Voice {
				ref.Kind = MediaVoice
			} else {
				ref.Kind = MediaAudio
			}
			ref.Duration = v.Duration
		case *tg.DocumentAttributeFilename:
			ref.Name = v.FileName
		case *tg.DocumentAttributeSticker:
			ref.Kind = MediaSticker
		}
	}
	return ref
}

func fileName(doc *tg.Document) string {
	for _, a := range doc.Attributes {
		if f, ok := a.(*tg.DocumentAttributeFilename); ok && f.FileName != "" {
			return f.FileName
		}
	}
	return ""
}

// mediaCacheDir is owner-only and lives beside the session. A download never
// lands anywhere the person did not already trust with the session.
func (s State) mediaCache() (string, error) {
	dir := filepath.Join(s.Dir, "media")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// downloadMedia fetches one media object into the cache and returns its path.
// It never overwrites: the file name carries the object id, so a repeat call
// reuses the cached copy instead of re-downloading.
func downloadMedia(ctx context.Context, api *tg.Client, state State, ref MediaRef) (string, error) {
	dir, err := state.mediaCache()
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("%s-%d-%d", ref.Kind, ref.FileID, ref.AccessHash)
	if key == "photo-0-0" {
		key = "photo-" + photoKey(ref)
	}
	path := filepath.Join(dir, safeName(key))
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		return path, nil
	}
	tmp := path + ".part"
	var loc tg.InputFileLocationClass
	switch ref.Kind {
	case MediaPhoto, MediaSticker:
		photo, ok := ref.photo.(*tg.Photo)
		if !ok {
			return "", errors.New("photo location is missing; re-read the chat")
		}
		loc = &tg.InputPhotoFileLocation{ID: photo.ID, AccessHash: photo.AccessHash,
			FileReference: photo.FileReference, ThumbSize: largestPhotoSize(photo)}
	default:
		doc, ok := ref.document.(*tg.Document)
		if !ok {
			return "", errors.New("document location is missing; re-read the chat")
		}
		loc = doc.AsInputDocumentFileLocation("")
	}
	if _, err := downloader.NewDownloader().Download(api, loc).ToPath(ctx, tmp); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("download %s: %w", ref.Kind, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return path, nil
}

func photoKey(ref MediaRef) string {
	photo, ok := ref.photo.(*tg.Photo)
	if !ok {
		return "0"
	}
	return fmt.Sprintf("%d-%d", photo.ID, photo.AccessHash)
}

func largestPhotoSize(photo *tg.Photo) string {
	best, bestArea := "", 0
	for _, s := range photo.Sizes {
		if sz, ok := s.(*tg.PhotoSize); ok && sz.W*sz.H > bestArea {
			best, bestArea = sz.Type, sz.W*sz.H
		}
	}
	return best
}

// safeName keeps a cache file name to a conservative alphabet. Telegram file
// names are remote input and must not become paths, so every dot except the one
// before a short extension becomes an underscore: no "..", no hidden files, no
// extension the shell or a viewer would associate with an executable.
func safeName(s string) string {
	limit := len(s)
	ext := ""
	if i := strings.LastIndexByte(s, '.'); i > 0 && i < limit {
		candidate := s[i:]
		if len(candidate) <= 9 && isAlnumExt(candidate[1:]) {
			ext, limit = candidate, i
		}
	}
	var b strings.Builder
	for _, r := range s[:limit] {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String() + ext
	if out == "" || strings.HasPrefix(out, ".") || onlyDotsAndUnderscores(strings.TrimSuffix(out, ext)) {
		return "media"
	}
	return out
}

// onlyDotsAndUnderscores rejects names whose stem has no letter or digit, so
// "." and ".." become "media" rather than an underscore run.
func onlyDotsAndUnderscores(s string) bool {
	for _, r := range s {
		if !(r == '.' || r == '_') {
			return false
		}
	}
	return true
}

func isAlnumExt(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
