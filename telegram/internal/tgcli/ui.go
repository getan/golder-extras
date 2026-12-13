package tgcli

import (
	"bufio"
	"context"
	"encoding/json"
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
	// The app name leads the header, matching golder-xueqiu's 雪球 and
	// golder-netease's 云音乐.
	fmt.Fprintf(out, "电报  golder-telegram %s\n", Version)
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
		case strings.HasPrefix(line, "/contacts"):
			printContacts(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/contacts")))
		case strings.HasPrefix(line, "/findcontact "):
			findContacts(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/findcontact ")))
		case strings.HasPrefix(line, "/user "):
			resolveUser(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/user ")))
		case strings.HasPrefix(line, "/info "):
			showChatInfo(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/info ")))
		case strings.HasPrefix(line, "/read "):
			readChat(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/read ")))
		case strings.HasPrefix(line, "/send "):
			send(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/send ")))
		case strings.HasPrefix(line, "/reply "):
			reply(ctx, state, out, strings.TrimSpace(strings.TrimPrefix(line, "/reply ")))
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
	fmt.Fprintln(out, "commands: /chats  /contacts [limit]  /findcontact <query>")
	fmt.Fprintln(out, "          /user <@username>          resolve a username to a chat")
	fmt.Fprintln(out, "          /info <chat-id>            title, about, members")
	fmt.Fprintln(out, "          /read <chat-id> [limit] [before-id]   page backwards")
	fmt.Fprintln(out, "          /send <chat-id|@user> <text>")
	fmt.Fprintln(out, "          /reply <chat-id> <msg-id> <text>")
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
		fmt.Fprintln(out, "usage: /read <chat-id> [limit] [before-id]")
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
	offsetID := 0
	if len(fields) > 2 {
		if n, err := strconv.Atoi(fields[2]); err == nil && n > 0 {
			offsetID = n
		}
	}
	var msgs []Message
	if err := CallOnce(ctx, state, "read", readParams{ChatID: chatID, Limit: limit, OffsetID: offsetID}, &msgs); err != nil {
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
		fmt.Fprintln(out, "usage: /send <chat-id|@username> <text>")
		return
	}
	p, ok := sendTarget(fields[0])
	if !ok {
		fmt.Fprintln(out, "chat must be a numeric id or @username:", fields[0])
		return
	}
	p.Text = fields[1]
	deliver(ctx, state, out, p)
}

func reply(ctx context.Context, state State, out io.Writer, rest string) {
	fields := strings.SplitN(rest, " ", 3)
	if len(fields) != 3 || strings.TrimSpace(fields[2]) == "" {
		fmt.Fprintln(out, "usage: /reply <chat-id> <msg-id> <text>")
		return
	}
	p, ok := sendTarget(fields[0])
	if !ok {
		fmt.Fprintln(out, "chat must be a numeric id:", fields[0])
		return
	}
	msgID, err := strconv.Atoi(fields[1])
	if err != nil || msgID <= 0 {
		fmt.Fprintln(out, "invalid message id:", fields[1])
		return
	}
	p.Text, p.ReplyTo = fields[2], msgID
	deliver(ctx, state, out, p)
}

// sendTarget parses a numeric chat id or an @username.
func sendTarget(token string) (sendParams, bool) {
	if strings.HasPrefix(token, "@") {
		if strings.TrimSpace(strings.TrimPrefix(token, "@")) == "" {
			return sendParams{}, false
		}
		return sendParams{Username: token}, true
	}
	id, err := strconv.ParseInt(token, 10, 64)
	if err != nil || id == 0 {
		return sendParams{}, false
	}
	return sendParams{ChatID: id}, true
}

// deliver performs one send on behalf of the person who typed it.
//
// The daemon's gate is two-phase: a request returns a ticket and transmits
// nothing, and only an approved ticket can be consumed. This terminal is where
// the person is, so typing the command *is* the approval: it approves the
// ticket and then consumes it. An MCP client can do the first and last steps
// but not the middle one, which is exactly what keeps the gate meaningful.
func deliver(ctx context.Context, state State, out io.Writer, p sendParams) {
	var first json.RawMessage
	if err := CallOnce(ctx, state, "send", p, &first); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	var conf struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(first, &conf); err != nil {
		fmt.Fprintln(out, "error: decode send response:", err)
		return
	}
	if conf.ID == "" {
		var res sendResult
		if err := json.Unmarshal(first, &res); err != nil {
			fmt.Fprintln(out, "error: decode send result:", err)
			return
		}
		fmt.Fprintf(out, "sent to %d\n", res.ChatID)
		return
	}
	var ok map[string]bool
	if err := CallOnce(ctx, state, "confirm", confirmParams{ID: conf.ID, Approve: true}, &ok); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	p.ConfirmID = conf.ID
	var res sendResult
	if err := CallOnce(ctx, state, "send", p, &res); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	fmt.Fprintf(out, "sent to %d\n", res.ChatID)
}

func printContacts(ctx context.Context, state State, out io.Writer, rest string) {
	limit := 200
	if n, err := strconv.Atoi(rest); err == nil && n > 0 {
		limit = n
	}
	var contacts []Contact
	if err := CallOnce(ctx, state, "contacts", contactsParams{Limit: limit}, &contacts); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	if len(contacts) == 0 {
		fmt.Fprintln(out, "no contacts")
		return
	}
	for _, c := range contacts {
		extra := ""
		if c.Username != "" {
			extra = " @" + c.Username
		}
		if c.Mutual {
			extra += " (mutual)"
		}
		fmt.Fprintf(out, "%-14d %-24s%s\n", c.ID, clip(c.Name, 24), extra)
	}
}

func findContacts(ctx context.Context, state State, out io.Writer, query string) {
	if query == "" {
		fmt.Fprintln(out, "usage: /findcontact <query>")
		return
	}
	var res contactSearchResult
	if err := CallOnce(ctx, state, "contact_search",
		contactSearchParams{Query: query, Limit: 30}, &res); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	for _, c := range res.Users {
		extra := ""
		if c.Username != "" {
			extra = " @" + c.Username
		}
		fmt.Fprintf(out, "user    %-14d %s%s\n", c.ID, c.Name, extra)
	}
	for _, c := range res.Chats {
		fmt.Fprintf(out, "%-7s %-14d %s\n", c.Kind, c.ID, c.Title)
	}
	if len(res.Users) == 0 && len(res.Chats) == 0 {
		fmt.Fprintln(out, "no matches")
	}
}

func resolveUser(ctx context.Context, state State, out io.Writer, username string) {
	if username == "" {
		fmt.Fprintln(out, "usage: /user <@username>")
		return
	}
	var chat Chat
	if err := CallOnce(ctx, state, "resolve_username", usernameParams{Username: username}, &chat); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	fmt.Fprintf(out, "%s %d %s\n", chat.Kind, chat.ID, chat.Title)
}

func showChatInfo(ctx context.Context, state State, out io.Writer, rest string) {
	chatID, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 64)
	if err != nil {
		fmt.Fprintln(out, "usage: /info <chat-id>")
		return
	}
	var info ChatInfo
	if err := CallOnce(ctx, state, "chat_info", chatInfoParams{ChatID: chatID}, &info); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	fmt.Fprintf(out, "%s %d %s\n", info.Kind, info.ID, info.Title)
	if info.Username != "" {
		fmt.Fprintf(out, "username: @%s\n", info.Username)
	}
	if info.About != "" {
		fmt.Fprintf(out, "about: %s\n", oneLine(info.About))
	}
	if info.Members > 0 {
		fmt.Fprintf(out, "members: %d\n", info.Members)
	}
	for i, m := range info.MemberList {
		if i >= 20 {
			fmt.Fprintf(out, "… %d more\n", len(info.MemberList)-i)
			break
		}
		extra := ""
		if m.Username != "" {
			extra = " @" + m.Username
		}
		fmt.Fprintf(out, "  %-14d %s%s\n", m.ID, m.Name, extra)
	}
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
