package bcli

import (
	"context"
	"errors"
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

// MCP calls must ensure the daemon is running the current executable before
// dispatching. Otherwise an upgraded binary keeps talking to an old daemon and
// repeats its player bugs forever.
func TestMCPCallEnsuresDaemonBeforeDispatch(t *testing.T) {
	ctx := context.Background()
	srvT, cliT := mcp.NewInMemoryTransports()
	var calls []string
	srv := newMCPServer(State{},
		func(context.Context, State) error {
			calls = append(calls, "ensure")
			return nil
		},
		func(_ context.Context, _ State, method string, _, out any) error {
			calls = append(calls, method)
			if st, ok := out.(*Status); ok {
				*st = Status{LoggedIn: true}
			}
			return nil
		},
	)
	go func() { _ = srv.Raw().Run(ctx, srvT) }()

	cli := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := cli.Connect(ctx, cliT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cs.Close()
	if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "bili_status", Arguments: map[string]any{}}); err != nil {
		t.Fatalf("call status: %v", err)
	}
	if len(calls) != 2 || calls[0] != "ensure" || calls[1] != "status" {
		t.Fatalf("call order = %v, want [ensure status]", calls)
	}
}

// A failed lifecycle check must not dispatch the tool against a stale daemon.
func TestMCPCallStopsWhenDaemonEnsureFails(t *testing.T) {
	ctx := context.Background()
	srvT, cliT := mcp.NewInMemoryTransports()
	dispatched := false
	srv := newMCPServer(State{},
		func(context.Context, State) error { return errors.New("daemon unavailable") },
		func(context.Context, State, string, any, any) error {
			dispatched = true
			return nil
		},
	)
	go func() { _ = srv.Raw().Run(ctx, srvT) }()

	cli := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := cli.Connect(ctx, cliT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "bili_status", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("call status: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected the daemon ensure failure to reach the MCP caller")
	}
	if dispatched {
		t.Fatal("tool dispatched after daemon ensure failed")
	}
}
