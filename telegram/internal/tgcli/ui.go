package tgcli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// RunUI is the interactive terminal client. It attaches to the daemon and never
// opens the session itself, so closing it leaves the session (and the daemon)
// running for the next start.
func RunUI(ctx context.Context, state State, in io.Reader, out io.Writer) error {
	var st Status
	if err := CallOnce(ctx, state, "status", nil, &st); err != nil {
		return err
	}
	fmt.Fprintln(out, "golder-telegram", Version)
	if !st.Authorized {
		fmt.Fprintln(out, "not signed in — run `golder-telegram login` in another terminal")
	}
	if st.Authorized {
		fmt.Fprintf(out, "signed in as %s", st.UserName)
		if st.Username != "" {
			fmt.Fprintf(out, " (@%s)", st.Username)
		}
		fmt.Fprintln(out)
	}
	printUIHelp(out)

	sc := bufio.NewScanner(in)
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		fmt.Fprint(out, "telegram> ")
		if !sc.Scan() {
			return sc.Err()
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		switch {
		case line == "/quit" || line == "/q" || line == "quit":
			return nil
		case line == "/help":
			printUIHelp(out)
		case line == "/status":
			if err := CallOnce(ctx, state, "status", nil, &st); err != nil {
				fmt.Fprintln(out, "error:", err)
				continue
			}
			fmt.Fprintf(out, "authorized=%t user=%s\n", st.Authorized, st.UserName)
		case line == "/chats":
			printChats(ctx, state, out, 20)
		case strings.HasPrefix(line, "/read "):
			readChat(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/read ")))
		case strings.HasPrefix(line, "/send "):
			send(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/send ")))
		case strings.HasPrefix(line, "/search "):
			searchChats(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/search ")))
		case strings.HasPrefix(line, "/find "):
			searchOneChat(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/find ")))
		case strings.HasPrefix(line, "/markread "):
			markReadCmd(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/markread ")))
		case line == "/pending":
			listPending(ctx, state, out)
		case strings.HasPrefix(line, "/approve "):
			answerConfirm(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/approve ")), true)
		case strings.HasPrefix(line, "/deny "):
			answerConfirm(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/deny ")), false)
		case strings.HasPrefix(line, "/open "):
			openMedia(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/open ")), false)
		case strings.HasPrefix(line, "/play "):
			openMedia(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/play ")), true)
		default:
			fmt.Fprintln(out, "unknown command; use /help")
		}
	}
}

func printUIHelp(out io.Writer) {
	fmt.Fprintln(out, "commands: /chats  /read <chat-id> [limit]  /send <chat-id> <text>")
	fmt.Fprintln(out, "          /open <chat-id> <msg-id>   show or save an attachment")
	fmt.Fprintln(out, "          /play <chat-id> <msg-id>   play a voice note or audio file")
	fmt.Fprintln(out, "          /search <query>            search every chat")
	fmt.Fprintln(out, "          /find <chat-id> <query>    search one chat")
	fmt.Fprintln(out, "          /markread <chat-id> [msg]  mark a chat read")
	fmt.Fprintln(out, "          /pending                   list sends waiting for approval")
	fmt.Fprintln(out, "          /approve <id> | /deny <id> approve or refuse a pending send")
	fmt.Fprintln(out, "          /read [chat-id]            read one chat, or refresh the list")
	fmt.Fprintln(out, "          /status  /quit")
}

func printChats(ctx context.Context, state State, out io.Writer, limit int) {
	var chats []Chat
	if err := CallOnce(ctx, state, "chats", chatsParams{Limit: limit}, &chats); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	for _, c := range chats {
		unread := ""
		if c.Unread > 0 {
			unread = fmt.Sprintf(" [%d unread]", c.Unread)
		}
		fmt.Fprintf(out, "%-8s %-14d %s%s  %s\n", c.Kind, c.ID, c.Title, unread, c.Preview)
	}
}

func readChat(ctx context.Context, state State, out io.Writer, rest string) {
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		fmt.Fprintln(out, "usage: /read <chat-id> [limit]")
		return
	}
	chatID, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		fmt.Fprintln(out, "invalid chat id:", fields[0])
		return
	}
	limit := 20
	if len(fields) > 1 {
		if n, err := strconv.Atoi(fields[1]); err == nil && n > 0 {
			limit = n
		}
	}
	var msgs []Message
	if err := CallOnce(ctx, state, "read", readParams{ChatID: chatID, Limit: limit}, &msgs); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	for _, m := range msgs {
		who := m.Sender
		if m.Out {
			who = "me"
		}
		switch {
		case m.Media == nil:
			fmt.Fprintf(out, "[%d] %s: %s\n", m.ID, who, m.Text)
		default:
			label := mediaLabel(*m.Media)
			if m.Text != "" {
				fmt.Fprintf(out, "[%d] %s: %s — %s\n", m.ID, who, label, m.Text)
			} else {
				fmt.Fprintf(out, "[%d] %s: %s\n", m.ID, who, label)
			}
		}
	}
}

func send(ctx context.Context, state State, out io.Writer, rest string) {
	fields := strings.SplitN(rest, " ", 2)
	if len(fields) != 2 || strings.TrimSpace(fields[1]) == "" {
		fmt.Fprintln(out, "usage: /send <chat-id> <text>")
		return
	}
	chatID, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		fmt.Fprintln(out, "invalid chat id:", fields[0])
		return
	}
	var res sendResult
	if err := CallOnce(ctx, state, "send", sendParams{ChatID: chatID, Text: fields[1]}, &res); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	fmt.Fprintf(out, "sent to %d\n", res.ChatID)
}

func mediaLabel(m Media) string {
	switch m.Kind {
	case MediaPhoto:
		return "[photo]"
	case MediaVoice:
		return fmt.Sprintf("[voice %ds]", m.Duration)
	case MediaAudio:
		return fmt.Sprintf("[audio %s %ds]", m.Name, m.Duration)
	case MediaSticker:
		return "[sticker]"
	default:
		return fmt.Sprintf("[file %s %s]", m.Name, humanSize(m.Size))
	}
}

// openMedia downloads one attachment on demand. Photos are shown in the
// terminal when the terminal supports inline images; everything else is
// reported as a path, and audio is handed to the player only for /play.
func openMedia(ctx context.Context, state State, out io.Writer, rest string, play bool) {
	fields := strings.Fields(rest)
	if len(fields) != 2 {
		fmt.Fprintln(out, "usage: /open|/play <chat-id> <message-id>")
		return
	}
	chatID, err1 := strconv.ParseInt(fields[0], 10, 64)
	msgID, err2 := strconv.Atoi(fields[1])
	if err1 != nil || err2 != nil {
		fmt.Fprintln(out, "chat and message ids must be numbers")
		return
	}
	var res mediaResult
	if err := CallOnce(ctx, state, "media", mediaParams{ChatID: chatID, MessageID: msgID}, &res); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	switch {
	case play && (res.Kind == MediaVoice || res.Kind == MediaAudio):
		cmd, err := PlayAudio(res.Path)
		if err != nil {
			fmt.Fprintln(out, "error:", err)
			return
		}
		fmt.Fprintf(out, "playing %s (pid %d): %s\n", res.Kind, cmd.Process.Pid, res.Path)
		return
	case res.Kind == MediaPhoto || res.Kind == MediaSticker:
		if showInline(out, res.Path) {
			return
		}
		fmt.Fprintln(out, res.Path)
	default:
		fmt.Fprintf(out, "%s (%s, %s): %s\n", res.Name, res.MIME, humanSize(res.Size), res.Path)
	}
}
