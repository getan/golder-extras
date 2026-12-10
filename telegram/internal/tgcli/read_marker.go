package tgcli

import (
	"context"
	"fmt"

	"github.com/gotd/td/tg"
)

// markRead clears the unread badge of one chat up to maxID (0 means "the whole
// chat"). It is its own tool rather than a side effect of read: reading history
// for an agent must not silently tell the other side the person saw it.
//
// maxID is the inclusive upper bound Telegram expects; when the caller does not
// name one, the newest message id is resolved first so the request means the
// whole conversation rather than "everything with id <= 0", which is a no-op.
func markRead(ctx context.Context, api *tg.Client, chatID int64, maxID int) (int, error) {
	target, err := resolveChat(ctx, api, chatID)
	if err != nil {
		return 0, err
	}
	if maxID <= 0 {
		newest, err := newestMessageID(ctx, api, target)
		if err != nil {
			return 0, err
		}
		maxID = newest
	}
	if maxID <= 0 {
		return 0, nil // nothing to mark: the chat has no messages
	}
	if _, err := api.MessagesReadHistory(ctx, &tg.MessagesReadHistoryRequest{
		Peer: target.peer, MaxID: maxID,
	}); err != nil {
		return 0, fmt.Errorf("mark read: %w", err)
	}
	return maxID, nil
}

// newestMessageID returns the id of the newest message in a chat, or 0 when the
// chat is empty. One-message history is enough: the first entry is the newest.
func newestMessageID(ctx context.Context, api *tg.Client, target Chat) (int, error) {
	res, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: target.peer, Limit: 1})
	if err != nil {
		return 0, fmt.Errorf("read history: %w", err)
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
		return 0, nil
	}
	for _, mc := range raw {
		if msg, ok := mc.(*tg.Message); ok {
			return msg.ID, nil
		}
	}
	return 0, nil
}
