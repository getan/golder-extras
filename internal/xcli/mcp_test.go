package xcli

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeTicketDaemon struct {
	conf        Confirmation
	methods     []string
	confirmArgs []map[string]any
}

func newFakeTicketDaemon(conf Confirmation) *fakeTicketDaemon {
	return &fakeTicketDaemon{conf: conf}
}

func (f *fakeTicketDaemon) call(_ context.Context, method string, params, out any) error {
	f.methods = append(f.methods, method)
	switch method {
	case "post", "reply":
		dst, ok := out.(*Confirmation)
		if !ok {
			return fmt.Errorf("unexpected out %T for %s", out, method)
		}
		*dst = f.conf
		return nil
	case "confirm":
		args, _ := params.(map[string]any)
		f.confirmArgs = append(f.confirmArgs, args)
		return nil
	case "confirmations":
		dst, ok := out.(*[]Confirmation)
		if !ok {
			return fmt.Errorf("unexpected out %T", out)
		}
		*dst = []Confirmation{f.conf}
		return nil
	default:
		return fmt.Errorf("unexpected method %q", method)
	}
}

func resultText(t *testing.T, out any) string {
	t.Helper()
	res, ok := out.(*mcp.CallToolResult)
	if !ok {
		t.Fatalf("result is %T, want *mcp.CallToolResult", out)
	}
	if len(res.Content) == 0 {
		t.Fatal("result has no content")
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content is %T, want *mcp.TextContent", res.Content[0])
	}
	return text.Text
}

func TestConfirmAndPublishFallbackWithoutElicitation(t *testing.T) {
	d := newFakeTicketDaemon(Confirmation{ID: "t1", Kind: "x_post", Summary: "hello"})
	out, err := confirmAndPublishWith(context.Background(), d.call, "post", postParams{Text: "hello"}, "prompt",
		func(string) (any, error) { t.Fatal("finish must not run without approval"); return nil, nil },
		false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.methods) != 1 || d.methods[0] != "post" {
		t.Fatalf("methods = %v, want only the ticket request", d.methods)
	}
	if len(d.confirmArgs) != 0 {
		t.Fatalf("confirm was called without elicitation: %v", d.confirmArgs)
	}
	if text := resultText(t, out); !strings.Contains(text, "t1") {
		t.Fatalf("ticket output missing id: %s", text)
	}
}

func TestConfirmAndPublishAsksWithElicitation(t *testing.T) {
	d := newFakeTicketDaemon(Confirmation{ID: "t1", Kind: "x_post"})
	out, err := confirmAndPublishWith(context.Background(), d.call, "post", postParams{Text: "hello"}, "Approve this post?",
		func(string) (any, error) { t.Fatal("finish must not run on the first round"); return nil, nil },
		true, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, ok := out.(*mcp.CallToolResult)
	if !ok {
		t.Fatalf("result is %T, want *mcp.CallToolResult", out)
	}
	if res.RequestState != "t1" || len(res.InputRequests) != 1 {
		t.Fatalf("first round result = %+v", res)
	}
	params, ok := res.InputRequests["confirm"].(*mcp.ElicitParams)
	if !ok || params.Message != "Approve this post?" || params.Mode != "form" {
		t.Fatalf("InputRequests[confirm] = %#v", res.InputRequests["confirm"])
	}
	if len(d.methods) != 1 || d.methods[0] != "post" {
		t.Fatalf("methods = %v, want only the ticket request", d.methods)
	}
}

func TestConfirmAndPublishAcceptsThroughElicitation(t *testing.T) {
	d := newFakeTicketDaemon(Confirmation{ID: "t1"})
	finishedWith := ""
	out, err := confirmAndPublishWith(context.Background(), d.call, "post", postParams{Text: "hello"}, "prompt",
		func(id string) (any, error) { finishedWith = id; return "posted", nil },
		true, "t1", &mcp.ElicitResult{Action: "accept"})
	if err != nil {
		t.Fatal(err)
	}
	if out != "posted" || finishedWith != "t1" {
		t.Fatalf("out=%v finishedWith=%q", out, finishedWith)
	}
	if len(d.methods) != 1 || d.methods[0] != "confirm" {
		t.Fatalf("methods = %v, want confirm then finish", d.methods)
	}
	if len(d.confirmArgs) != 1 || d.confirmArgs[0]["id"] != "t1" || d.confirmArgs[0]["approve"] != true {
		t.Fatalf("confirm args = %v", d.confirmArgs)
	}
}

func TestConfirmAndPublishDeclineDropsTicket(t *testing.T) {
	d := newFakeTicketDaemon(Confirmation{ID: "t1"})
	out, err := confirmAndPublishWith(context.Background(), d.call, "post", postParams{Text: "hello"}, "prompt",
		func(string) (any, error) { t.Fatal("finish must not run on decline"); return nil, nil },
		true, "t1", &mcp.ElicitResult{Action: "decline"})
	if err != nil {
		t.Fatal(err)
	}
	if text := resultText(t, out); !strings.Contains(text, "declined") {
		t.Fatalf("decline output = %q", text)
	}
	if len(d.methods) != 1 || d.methods[0] != "confirm" {
		t.Fatalf("methods = %v, want confirm deny", d.methods)
	}
	if len(d.confirmArgs) != 1 || d.confirmArgs[0]["id"] != "t1" || d.confirmArgs[0]["approve"] != false {
		t.Fatalf("confirm args = %v", d.confirmArgs)
	}
}

func TestConfirmAndPublishCancelReturnsPendingTicket(t *testing.T) {
	d := newFakeTicketDaemon(Confirmation{ID: "t1", Kind: "x_post", Summary: "hello"})
	out, err := confirmAndPublishWith(context.Background(), d.call, "post", postParams{Text: "hello"}, "prompt",
		func(string) (any, error) { t.Fatal("finish must not run on cancel"); return nil, nil },
		true, "t1", &mcp.ElicitResult{Action: "cancel"})
	if err != nil {
		t.Fatal(err)
	}
	text := resultText(t, out)
	if !strings.Contains(text, "t1") || !strings.Contains(text, "x_post") {
		t.Fatalf("cancel output = %q", text)
	}
	if len(d.methods) != 1 || d.methods[0] != "confirmations" {
		t.Fatalf("methods = %v, want confirmations lookup", d.methods)
	}
}

func TestConfirmAndPublishRejectsMissingResponse(t *testing.T) {
	d := newFakeTicketDaemon(Confirmation{ID: "t1"})
	_, err := confirmAndPublishWith(context.Background(), d.call, "post", postParams{Text: "hello"}, "prompt",
		func(string) (any, error) { return nil, nil }, true, "t1", nil)
	if err == nil || !strings.Contains(err.Error(), "missing confirmation response") {
		t.Fatalf("err = %v, want missing confirmation response", err)
	}
}

func TestTicketPromptIncludesTextMediaAndTarget(t *testing.T) {
	got := ticketPrompt("post", "", "hello", []string{"/tmp/a/demo.mp4", "img.png"})
	for _, want := range []string{"Approve this X post?", "hello", "- demo.mp4", "- img.png"} {
		if !strings.Contains(got, want) {
			t.Errorf("post prompt missing %q:\n%s", want, got)
		}
	}
	got = replyPrompt("https://x.com/a/status/1", "", nil)
	if !strings.HasPrefix(got, "Approve this X reply to https://x.com/a/status/1?") {
		t.Fatalf("reply prompt = %q", got)
	}
}
