package feishucli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/getan/golder-extras/internal/daemon"
)

func TestMCPSendDirectDoesNotRequestConfirmation(t *testing.T) {
	dir, err := os.MkdirTemp("", "gfs-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	state, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	gotCh := make(chan map[string]any, 1)
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- daemon.Serve(ctx, state, func(ctx context.Context, req daemon.Request) (any, error) {
			if req.Method != "send" {
				return nil, fmt.Errorf("unexpected method %q", req.Method)
			}
			var params map[string]any
			if err := json.Unmarshal(req.Params, &params); err != nil {
				return nil, err
			}
			gotCh <- params
			return Sent{ChatIndex: 2, Text: "hello"}, nil
		})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, statErr := os.Stat(state.Socket); statErr == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("daemon socket was not created")
		}
		time.Sleep(10 * time.Millisecond)
	}

	srvT, cliT := mcp.NewInMemoryTransports()
	srv := NewMCPServer(state)
	go func() { _ = srv.Raw().Run(ctx, srvT) }()
	cli := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := cli.Connect(ctx, cliT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cs.Close()

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	var sendTool *mcp.Tool
	for _, tool := range tools.Tools {
		if tool.Name == "feishu_send" {
			sendTool = tool
			break
		}
	}
	if sendTool == nil {
		t.Fatal("feishu_send is not registered")
	}
	if sendTool.Annotations != nil && sendTool.Annotations.ReadOnlyHint {
		t.Error("feishu_send must not be advertised read-only")
	}
	schema, err := json.Marshal(sendTool.InputSchema)
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	if strings.Contains(string(schema), "confirm_id") {
		t.Fatalf("feishu_send schema still exposes confirm_id: %s", schema)
	}
	for _, want := range []string{`"chat_id"`, `"name"`, `"chat_index"`, `"anyOf"`} {
		if !strings.Contains(string(schema), want) {
			t.Fatalf("feishu_send schema missing %s: %s", want, schema)
		}
	}
	if !strings.Contains(sendTool.Description, "immediately") {
		t.Errorf("feishu_send description = %q", sendTool.Description)
	}

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "feishu_send",
		Arguments: map[string]any{"chat_id": "chat-2", "text": "hello"},
	})
	if err != nil {
		t.Fatalf("call feishu_send: %v", err)
	}
	if res.IsError {
		t.Fatalf("feishu_send returned error: %+v", res.Content)
	}
	select {
	case params := <-gotCh:
		if params["direct"] != true {
			t.Fatalf("daemon send params direct = %v, want true: %+v", params["direct"], params)
		}
		if params["chat_id"] != "chat-2" || params["text"] != "hello" {
			t.Fatalf("daemon send params = %+v", params)
		}
		if _, has := params["chat_index"]; has {
			t.Fatalf("chat_index must not be sent when chat_id is provided: %+v", params)
		}
		if _, has := params["confirm_id"]; has {
			t.Fatalf("confirm_id must not be sent: %+v", params)
		}
	case <-time.After(time.Second):
		t.Fatal("daemon did not receive the send request")
	}

	cancel()
	select {
	case err := <-serveErr:
		if err != nil {
			t.Fatalf("daemon.Serve returned: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not stop")
	}
}

func TestMCPLeanQueriesAndMessageImages(t *testing.T) {
	dir, err := os.MkdirTemp("", "gfs-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	state, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const imageURL = "blob:https://feishu.cn/mcp-test-image"
	pngData := imageTinyPNG(t)
	pngB64 := base64.StdEncoding.EncodeToString(pngData)
	var mu sync.Mutex
	var methods []string
	record := func(m string) {
		mu.Lock()
		methods = append(methods, m)
		mu.Unlock()
	}
	countMethod := func(want string) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, m := range methods {
			if m == want {
				n++
			}
		}
		return n
	}
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- daemon.Serve(ctx, state, func(ctx context.Context, req daemon.Request) (any, error) {
			record(req.Method)
			switch req.Method {
			case "chats":
				return ChatListResult{Chats: []Chat{
					{ID: "chat-0", Index: 0, Name: "产品群", Preview: "上线讨论"},
					{ID: "chat-1", Index: 1, Name: "RAG产研群", Preview: "检索"},
				}}, nil
			case "messages":
				var p chatParams
				if err := json.Unmarshal(req.Params, &p); err != nil {
					return nil, err
				}
				if p.Name != "产品群" && p.ChatID != "chat-0" {
					return nil, fmt.Errorf("unexpected chat target: id=%q name=%q", p.ChatID, p.Name)
				}
				return MessagesResult{Chat: "产品群", ChatID: "chat-0", ChatIndex: 0, Messages: []Message{
					{Index: 0, Sender: "张三", Text: "看截图", Images: []string{imageURL}},
					{Index: 1, Sender: "李四", Text: "好的"},
				}}, nil
			case "image":
				var p imageParams
				if err := json.Unmarshal(req.Params, &p); err != nil {
					return nil, err
				}
				if p.URL != imageURL {
					return nil, fmt.Errorf("image url = %q", p.URL)
				}
				return ImageResult{MimeType: "image/png", Data: pngB64, Width: 10, Height: 5}, nil
			default:
				return nil, fmt.Errorf("unexpected method %q", req.Method)
			}
		})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(state.Socket); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("daemon socket was not created")
		}
		time.Sleep(10 * time.Millisecond)
	}

	srvT, cliT := mcp.NewInMemoryTransports()
	srv := NewMCPServer(state)
	go func() { _ = srv.Raw().Run(ctx, srvT) }()
	cli := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := cli.Connect(ctx, cliT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cs.Close()

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(tools.Tools) != 4 {
		t.Fatalf("registered tools = %d, want 4 orthogonal tools", len(tools.Tools))
	}

	chatsRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "feishu_chats",
		Arguments: map[string]any{"query": "rag"},
	})
	if err != nil {
		t.Fatalf("call feishu_chats: %v", err)
	}
	if chatsRes.IsError {
		t.Fatalf("feishu_chats error: %+v", chatsRes.Content)
	}
	var chats ChatListResult
	if err := json.Unmarshal([]byte(mcpTextResult(t, chatsRes)), &chats); err != nil {
		t.Fatalf("decode chats: %v", err)
	}
	if len(chats.Chats) != 1 || chats.Chats[0].ID != "chat-1" || chats.Chats[0].Index != 1 || chats.Chats[0].Name != "RAG产研群" {
		t.Fatalf("filtered chats = %+v", chats.Chats)
	}

	defRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "feishu_messages",
		Arguments: map[string]any{"name": "产品群", "query": "截图"},
	})
	if err != nil {
		t.Fatalf("call feishu_messages: %v", err)
	}
	if defRes.IsError {
		t.Fatalf("feishu_messages error: %+v", defRes.Content)
	}
	if len(defRes.Content) != 1 {
		t.Fatalf("default content blocks = %d, want 1 text block", len(defRes.Content))
	}
	var summary mcpMessagesResult
	if err := json.Unmarshal([]byte(mcpTextResult(t, defRes)), &summary); err != nil {
		t.Fatalf("decode message summary: %v", err)
	}
	if len(summary.Messages) != 1 || summary.Messages[0].Index != 0 || summary.Messages[0].ImageCount != 1 {
		t.Fatalf("filtered messages = %+v", summary.Messages)
	}
	if summary.ChatID != "chat-0" {
		t.Fatalf("message summary chat_id = %q, want chat-0", summary.ChatID)
	}
	if summary.ImagesIncluded != 0 {
		t.Fatalf("images_included = %d, want 0", summary.ImagesIncluded)
	}
	if got := countMethod("image"); got != 0 {
		t.Fatalf("image RPC called %d times without include_images", got)
	}

	imgRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "feishu_messages",
		Arguments: map[string]any{"chat_id": "chat-0", "include_images": true},
	})
	if err != nil {
		t.Fatalf("call feishu_messages with images: %v", err)
	}
	if imgRes.IsError {
		t.Fatalf("feishu_messages images error: %+v", imgRes.Content)
	}
	var imgSummary mcpMessagesResult
	if err := json.Unmarshal([]byte(mcpTextResult(t, imgRes)), &imgSummary); err != nil {
		t.Fatalf("decode image summary: %v", err)
	}
	if len(imgSummary.Messages) != 2 || imgSummary.ImagesIncluded != 1 || imgSummary.ImagesTruncated {
		t.Fatalf("image summary = %+v", imgSummary)
	}
	var gotImage *mcp.ImageContent
	for _, c := range imgRes.Content {
		if img, ok := c.(*mcp.ImageContent); ok {
			gotImage = img
		}
	}
	if gotImage == nil {
		t.Fatalf("no MCP image content in %+v", imgRes.Content)
	}
	if gotImage.MIMEType != "image/png" || string(gotImage.Data) != string(pngData) {
		t.Fatalf("image content = mime %q data %d bytes, want image/png %d bytes",
			gotImage.MIMEType, len(gotImage.Data), len(pngData))
	}
	if got := countMethod("image"); got != 1 {
		t.Fatalf("image RPC called %d times, want 1", got)
	}

	cancel()
	select {
	case err := <-serveErr:
		if err != nil {
			t.Fatalf("daemon.Serve returned: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not stop")
	}
}

func mcpTextResult(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if res == nil {
		t.Fatal("nil call tool result")
	}
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	t.Fatalf("result has no text content: %+v", res.Content)
	return ""
}
