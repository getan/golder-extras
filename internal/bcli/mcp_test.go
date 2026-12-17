package bcli

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestMCPRegistersPlaybackTools pins the tool surface an MCP client actually
// sees. The daemon has served play/pause/stop all along; what was missing was
// the registration, so an agent could resolve a video but never start one, and
// a protocol-level gap is invisible from the daemon's own tests.
func TestMCPRegistersPlaybackTools(t *testing.T) {
	ctx := context.Background()
	srvT, cliT := mcp.NewInMemoryTransports()
	srv := NewMCPServer(State{})
	go func() { _ = srv.Raw().Run(ctx, srvT) }()

	cli := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := cli.Connect(ctx, cliT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cs.Close()

	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	got := make(map[string]*mcp.Tool, len(res.Tools))
	for _, tool := range res.Tools {
		got[tool.Name] = tool
	}
	for _, want := range []string{
		"bili_status", "bili_popular", "bili_search", "bili_info",
		"bili_post",
		"bili_play", "bili_pause", "bili_resume", "bili_stop",
		"bili_seek", "bili_set_volume",
	} {
		if got[want] == nil {
			t.Errorf("tool %q is not registered", want)
		}
	}
	// A play must not be advertised as read-only: a client that sees
	// ReadOnlyHint may retry or pre-fetch it freely, and starting playback twice
	// is a different thing from reading status twice.
	if tool := got["bili_play"]; tool != nil && tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
		t.Errorf("bili_play is advertised read-only")
	}
	if tool := got["bili_post"]; tool != nil && tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
		t.Errorf("bili_post is advertised read-only")
	}
}
