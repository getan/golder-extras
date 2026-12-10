package tgcli

import (
	"fmt"
	"strings"
	"time"
)

// formatTranscript renders messages the way a chat reads: one speaker per
// paragraph, the time on the right, attachments named in place. It is what a
// person sees from /read and what an agent sees as the text content of
// telegram_read; the structured JSON stays available beside it.
//
// The format is deliberately plain text (no Markdown): message bodies are
// remote input, so a body that starts with "#" or contains "**" must not be
// interpreted as formatting by the reader.
func formatTranscript(chatTitle string, msgs []Message) string {
	var b strings.Builder
	if chatTitle != "" {
		fmt.Fprintf(&b, "Chat: %s\n", chatTitle)
	}
	for i, m := range msgs {
		if i > 0 {
			b.WriteByte('\n')
		}
		who := speaker(m)
		stamp := ""
		if m.Date > 0 {
			stamp = formatUnix(m.Date)
		}
		fmt.Fprintf(&b, "%s  %s\n", who, stamp)
		if m.Text != "" {
			for _, ln := range strings.Split(m.Text, "\n") {
				fmt.Fprintf(&b, "    %s\n", ln)
			}
		}
		if m.Media != nil {
			fmt.Fprintf(&b, "    [%s]\n", mediaDescription(*m.Media))
		}
	}
	if len(msgs) == 0 {
		b.WriteString("(no messages)\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// speaker names the author of one message. Telegram's own label is the id form
// ("user:123"); a reply from the account is "you", which reads better than the
// raw id and still stays unambiguous inside one chat.
func speaker(m Message) string {
	if m.Out {
		return "you"
	}
	if m.Sender == "" {
		return "them"
	}
	return m.Sender
}

// mediaDescription names an attachment in one line, with size and duration when
// Telegram reported them.
func mediaDescription(m Media) string {
	switch m.Kind {
	case MediaPhoto:
		return "photo"
	case MediaSticker:
		return "sticker"
	case MediaVoice:
		return fmt.Sprintf("voice note, %ds", m.Duration)
	case MediaAudio:
		name := m.Name
		if name == "" {
			name = "audio"
		}
		return fmt.Sprintf("audio: %s, %ds", name, m.Duration)
	default:
		name := m.Name
		if name == "" {
			name = "file"
		}
		return fmt.Sprintf("file: %s, %s", name, humanSize(m.Size))
	}
}

// formatUnix renders a Telegram timestamp in the reader's local zone.
func formatUnix(sec int) string {
	return time.Unix(int64(sec), 0).Format("2006-01-02 15:04")
}
