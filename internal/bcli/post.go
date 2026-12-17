package bcli

import (
	"context"
	"fmt"
	"strings"

	"github.com/getan/golder-extras/internal/bapi"
	"github.com/getan/golder-extras/internal/daemon"
)

// Post publishes a Bilibili dynamic through the signed-in session, with
// optional image files.
func (s *Service) Post(ctx context.Context, text string, media []string) (bapi.DynamicPost, error) {
	return s.api.PublishDynamic(ctx, text, media)
}

// postAction applies the shared confirmation gate to a dynamic post. The
// caller gets a ticket first; posting requires returning the approved ticket
// with the exact same text.
func postAction(ctx context.Context, c *Confirmer, post func(context.Context, string, []string) (bapi.DynamicPost, error), text string, media []string, confirmID string) (any, error) {
	text = strings.TrimSpace(text)
	if text == "" && len(media) == 0 {
		return nil, fmt.Errorf("text or media is required")
	}
	target := daemon.TargetFiles(text, media)
	if confirmID == "" {
		return c.Request("bili_post", target, postSummary(text, media))
	}
	approved, ok := c.Consume(confirmID)
	if !ok {
		return nil, fmt.Errorf("confirmation %s is unknown or expired", confirmID)
	}
	if approved.Kind != "bili_post" || approved.Target != target {
		return nil, fmt.Errorf("confirmation %s was for a different post", confirmID)
	}
	return post(ctx, text, media)
}

type postParams struct {
	Text      string   `json:"text"`
	Media     []string `json:"media,omitempty"`
	ConfirmID string   `json:"confirm_id,omitempty"`
}

type confirmParams struct {
	ID      string `json:"id"`
	Approve bool   `json:"approve"`
}

func postSummary(text string, media []string) string {
	summary := "post to Bilibili:\n" + text
	if len(media) > 0 {
		summary += "\nmedia:\n" + strings.Join(media, "\n")
	}
	return summary
}
