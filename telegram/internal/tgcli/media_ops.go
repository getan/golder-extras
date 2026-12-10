package tgcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/gotd/td/tg"
)

// history fetches raw messages, the form media lookup needs.
func history(ctx context.Context, api *tg.Client, chatID int64, limit int) ([]*tg.Message, error) {
	target, err := resolveChat(ctx, api, chatID)
	if err != nil {
		return nil, err
	}
	res, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: target.peer, Limit: limit})
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	var raw []tg.MessageClass
	switch m := res.(type) {
	case *tg.MessagesMessages:
		raw = m.Messages
	case *tg.MessagesMessagesSlice:
		raw = m.Messages
	case *tg.MessagesChannelMessages:
		raw = m.Messages
	default:
		return nil, fmt.Errorf("unexpected history type %T", res)
	}
	out := make([]*tg.Message, 0, len(raw))
	for _, m := range raw {
		if msg, ok := m.(*tg.Message); ok {
			out = append(out, msg)
		}
	}
	return out, nil
}

// mediaRef finds one message's attachment by reading that chat's newest
// history. Message ids are scoped to a chat, so both are required.
func mediaRef(ctx context.Context, api *tg.Client, chatID int64, messageID int) (MediaRef, error) {
	msgs, err := history(ctx, api, chatID, 100)
	if err != nil {
		return MediaRef{}, err
	}
	for _, m := range msgs {
		if m.ID != messageID {
			continue
		}
		if ref := mediaRefOf(m); ref.Kind != MediaNone {
			return ref, nil
		}
		return MediaRef{}, fmt.Errorf("message %d has no downloadable media", messageID)
	}
	return MediaRef{}, fmt.Errorf("message %d is not in the newest 100 messages of chat %d", messageID, chatID)
}

// maxDownloadBytes caps one attachment. Voice notes and photos sit well under
// it; a larger file needs a person's explicit action, not an agent's.
const maxDownloadBytes = 200 << 20

// FetchMedia downloads one message's attachment and returns the cached path.
// Nothing is downloaded until this exact message is asked for.
func FetchMedia(ctx context.Context, api *tg.Client, state State, chatID int64, messageID int) (string, MediaRef, error) {
	ref, err := mediaRef(ctx, api, chatID, messageID)
	if err != nil {
		return "", MediaRef{}, err
	}
	if ref.Size > maxDownloadBytes {
		return "", ref, fmt.Errorf("%s is %s, above the %s download limit", ref.Name, humanSize(ref.Size), humanSize(int64(maxDownloadBytes)))
	}
	path, err := downloadMedia(ctx, api, state, ref)
	return path, ref, err
}

// PlayAudio starts the platform player on a downloaded voice note or audio
// file and returns immediately; playback must not block the terminal.
func PlayAudio(path string) (*exec.Cmd, error) {
	player, err := lookPath("mpv", "afplay")
	if err != nil {
		return nil, err
	}
	var cmd *exec.Cmd
	if filepath.Base(player) == "mpv" {
		cmd = exec.Command(player, "--no-video", "--really-quiet", path)
	} else {
		cmd = exec.Command(player, path)
	}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

func lookPath(names ...string) (string, error) {
	for _, name := range names {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", errors.New("install mpv (or afplay on macOS)")
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n/div >= unit && exp < 4 {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
