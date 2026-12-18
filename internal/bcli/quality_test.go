package bcli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestParseQuality(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{"", 0},
		{"360p", 16},
		{"480p", 32},
		{"720p", 64},
		{" 1080P ", 80},
	} {
		got, err := ParseQuality(tc.raw)
		if err != nil || got != tc.want {
			t.Errorf("ParseQuality(%q) = %d, %v; want %d, nil", tc.raw, got, err, tc.want)
		}
	}
	if _, err := ParseQuality("ultra"); err == nil {
		t.Fatal("ParseQuality accepted an unknown quality")
	}
}

func TestMCPPlayExposesQualityAndPassesQN(t *testing.T) {
	ctx := context.Background()
	srvT, cliT := mcp.NewInMemoryTransports()
	var gotPlay map[string]any
	srv := newMCPServer(State{},
		func(context.Context, State) error { return nil },
		func(_ context.Context, _ State, method string, params, out any) error {
			if method == "play" {
				b, _ := json.Marshal(params)
				if err := json.Unmarshal(b, &gotPlay); err != nil {
					t.Fatalf("decode play params: %v", err)
				}
				if res, ok := out.(*Resolution); ok {
					res.Now.Bvid = "BV1xx411c7mD"
				}
				return nil
			}
			if method == "status" {
				if st, ok := out.(*Status); ok {
					*st = Status{}
				}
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

	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "bili_play" && tool.Name != "bili_info" {
			continue
		}
		b, _ := json.Marshal(tool.InputSchema)
		if !strings.Contains(string(b), `"quality"`) || !strings.Contains(string(b), `"720p"`) {
			t.Errorf("%s schema missing quality: %s", tool.Name, b)
		}
	}

	callRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "bili_play",
		Arguments: map[string]any{"bvid": "BV1xx411c7mD", "quality": "720p"},
	})
	if err != nil {
		t.Fatalf("call play: %v", err)
	}
	if callRes.IsError {
		t.Fatal("play returned an MCP error")
	}
	if gotPlay["quality"] != float64(64) {
		t.Fatalf("play quality = %v, want 64 (720p)", gotPlay["quality"])
	}
}
