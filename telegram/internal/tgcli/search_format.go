package tgcli

import (
	"fmt"
	"strings"
)

// formatHits renders search results as readable text. Each hit names its chat
// and time, so a global search does not come back as a wall of anonymous ids.
func formatHits(p searchParams, hits []SearchHit) string {
	if len(hits) == 0 {
		return fmt.Sprintf("no matches for %q", p.Query)
	}
	var b strings.Builder
	if p.ChatID != 0 {
		fmt.Fprintf(&b, "%d match(es) in chat %d for %q\n", len(hits), p.ChatID, p.Query)
	} else {
		fmt.Fprintf(&b, "%d match(es) for %q\n", len(hits), p.Query)
	}
	for _, h := range hits {
		where := h.ChatName
		if where == "" {
			where = fmt.Sprintf("id %d", h.ChatID)
		}
		when := ""
		if h.Date > 0 {
			when = fmt.Sprintf(" %s", formatUnix(h.Date))
		}
		fmt.Fprintf(&b, "\n%s (chat %d)%s · message %d\n", where, h.ChatID, when, h.MessageID)
		if h.Text != "" {
			fmt.Fprintf(&b, "    %s\n", h.Text)
		}
		if h.Media != nil {
			fmt.Fprintf(&b, "    [%s]\n", mediaDescription(*h.Media))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
