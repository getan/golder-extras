package tgcli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// searchChats is the terminal form of a global search.
func searchChats(ctx context.Context, state State, out io.Writer, query string) {
	if query == "" {
		fmt.Fprintln(out, "usage: /search <query>")
		return
	}
	var hits []SearchHit
	if err := CallOnce(ctx, state, "search", searchParams{Query: query}, &hits); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	printHits(out, searchParams{Query: query}, hits)
}

// searchOneChat searches inside one chat.
func searchOneChat(ctx context.Context, state State, out io.Writer, rest string) {
	fields := strings.SplitN(rest, " ", 2)
	if len(fields) != 2 || strings.TrimSpace(fields[1]) == "" {
		fmt.Fprintln(out, "usage: /find <chat-id> <query>")
		return
	}
	chatID, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		fmt.Fprintln(out, "invalid chat id:", fields[0])
		return
	}
	p := searchParams{Query: fields[1], ChatID: chatID}
	var hits []SearchHit
	if err := CallOnce(ctx, state, "search", p, &hits); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	printHits(out, p, hits)
}

func printHits(out io.Writer, p searchParams, hits []SearchHit) {
	fmt.Fprint(out, formatHits(p, hits))
	fmt.Fprintln(out)
}

// markReadCmd clears the unread badge of one chat, optionally up to a message.
func markReadCmd(ctx context.Context, state State, out io.Writer, rest string) {
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		fmt.Fprintln(out, "usage: /markread <chat-id> [message-id]")
		return
	}
	chatID, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		fmt.Fprintln(out, "invalid chat id:", fields[0])
		return
	}
	p := markReadParams{ChatID: chatID}
	if len(fields) > 1 {
		if n, err := strconv.Atoi(fields[1]); err == nil && n > 0 {
			p.MaxID = n
		}
	}
	var res markReadResult
	if err := CallOnce(ctx, state, "mark_read", p, &res); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	fmt.Fprintf(out, "chat %d marked read up to %d\n", res.ChatID, res.MaxID)
}

// listPending shows sends that are waiting for this terminal's approval. This is
// the other half of the send gate: an agent can register a request, but only a
// person at this prompt can turn it into a send.
func listPending(ctx context.Context, state State, out io.Writer) {
	var pending []Confirmation
	if err := CallOnce(ctx, state, "confirmations", nil, &pending); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	if len(pending) == 0 {
		fmt.Fprintln(out, "no sends awaiting approval")
		return
	}
	for _, c := range pending {
		fmt.Fprintf(out, "%s  %s → chat %d  (expires %s)\n    %s\n",
			c.ID, c.Kind, c.ChatID, c.Expires.Format("15:04:05"), oneLine(c.Summary))
	}
}

// answerConfirm approves or refuses one pending send.
func answerConfirm(ctx context.Context, state State, out io.Writer, id string, approve bool) {
	if id == "" {
		fmt.Fprintln(out, "usage: /approve <id> | /deny <id>")
		return
	}
	var res map[string]bool
	if err := CallOnce(ctx, state, "confirm", confirmParams{ID: id, Approve: approve}, &res); err != nil {
		fmt.Fprintln(out, "error:", err)
		return
	}
	if approve {
		fmt.Fprintln(out, "approved and sent")
	} else {
		fmt.Fprintln(out, "denied")
	}
}
