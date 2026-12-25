package mcpsrv

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCallHelpersOutsideMCP(t *testing.T) {
	ctx := context.Background()
	if SupportsElicitation(ctx) {
		t.Fatal("an empty context must not claim elicitation support")
	}
	if RequestState(ctx) != "" || ElicitResponse(ctx, "confirm") != nil {
		t.Fatal("an empty context must carry no state or response")
	}
	res := ConfirmRequest("t1", "confirm", "Approve?")
	if res.RequestState != "t1" || len(res.InputRequests) != 1 {
		t.Fatalf("ConfirmRequest = %+v", res)
	}
	params, ok := res.InputRequests["confirm"].(*mcp.ElicitParams)
	if !ok || params.Message != "Approve?" || params.Mode != "form" {
		t.Fatalf("InputRequests[confirm] = %#v", res.InputRequests["confirm"])
	}
	if len(res.Content) != 0 || res.StructuredContent != nil {
		t.Fatal("an input-required result must carry no content")
	}
}

func connectTestServer(t *testing.T, withElicitation bool, seenMessage *string) *mcp.ClientSession {
	t.Helper()
	srv := New("test", "1")
	srv.Add(Tool{
		Name:     "confirm",
		Schema:   json.RawMessage(EmptySchema),
		ReadOnly: true,
		Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			if res := ElicitResponse(ctx, "confirm"); res != nil {
				return Text("action:"+res.Action+";state:"+RequestState(ctx), nil), nil
			}
			return ConfirmRequest("t1", "confirm", "Approve?"), nil
		},
	}, Tool{
		Name:     "cap",
		Schema:   json.RawMessage(EmptySchema),
		ReadOnly: true,
		Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			return Text(fmt.Sprint(SupportsElicitation(ctx)), nil), nil
		},
	})
	clientSide, serverSide := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	ss, err := srv.Raw().Connect(ctx, serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	opts := &mcp.ClientOptions{}
	if withElicitation {
		opts.ElicitationHandler = func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			if seenMessage != nil {
				*seenMessage = req.Params.Message
			}
			return &mcp.ElicitResult{Action: "accept"}, nil
		}
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, opts)
	cs, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func callTestTool(t *testing.T, cs *mcp.ClientSession, name string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("tool result = %+v", res)
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content is %T, want *mcp.TextContent", res.Content[0])
	}
	return text.Text
}

func TestConfirmRequestRoundTripThroughMCP(t *testing.T) {
	var seen string
	cs := connectTestServer(t, true, &seen)
	if got := callTestTool(t, cs, "confirm"); got != "action:accept;state:t1" {
		t.Fatalf("result = %q, want action:accept;state:t1", got)
	}
	if seen != "Approve?" {
		t.Fatalf("elicitation message = %q, want Approve?", seen)
	}
}

func TestSupportsElicitationReflectsClientCapability(t *testing.T) {
	with := connectTestServer(t, true, nil)
	if got := callTestTool(t, with, "cap"); got != "true" {
		t.Fatalf("cap with elicitation handler = %q, want true", got)
	}
	without := connectTestServer(t, false, nil)
	if got := callTestTool(t, without, "cap"); got != "false" {
		t.Fatalf("cap without elicitation handler = %q, want false", got)
	}
}

func TestErrorResultCarriesText(t *testing.T) {
	res := Error(fmt.Errorf("something broke"))
	if !res.IsError || len(res.Content) == 0 || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "something broke") {
		t.Fatalf("Error result = %+v", res)
	}
}
