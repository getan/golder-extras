package bcli

import (
	"context"
	"fmt"
	"strings"

	"github.com/getan/golder-extras/internal/bapi"
	"github.com/getan/golder-extras/internal/daemon"
)

// Post publishes a plain-text Bilibili dynamic through the signed-in session.
func (s *Service) Post(ctx context.Context, text string) (bapi.DynamicPost, error) {
	return s.api.PublishDynamic(ctx, text)
}

// postAction applies the shared confirmation gate to a dynamic post. The
// caller gets a ticket first; posting requires returning the approved ticket
// with the exact same text.
func postAction(ctx context.Context, c *Confirmer, post func(context.Context, string) (bapi.DynamicPost, error), text, confirmID string) (any, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("text is required")
	}
	target := daemon.TargetText(text)
	if confirmID == "" {
		return c.Request("bili_post", target, "post to Bilibili:\n"+text)
	}
	approved, ok := c.Consume(confirmID)
	if !ok {
		return nil, fmt.Errorf("confirmation %s is unknown or expired", confirmID)
	}
	if approved.Kind != "bili_post" || approved.Target != target {
		return nil, fmt.Errorf("confirmation %s was for a different post", confirmID)
	}
	return post(ctx, text)
}

type postParams struct {
	Text      string `json:"text"`
	ConfirmID string `json:"confirm_id,omitempty"`
}

type confirmParams struct {
	ID      string `json:"id"`
	Approve bool   `json:"approve"`
}
