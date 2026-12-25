// Package mcpsrv holds the MCP plumbing both programs share: tool registration
// with the annotations each tool must carry, and the two result shapes (text
// plus structured data, or a plain error result).
//
// What it deliberately does not do is decide what a tool means. Each program
// registers its own tools and its own schemas; this package only makes the
// ceremony identical.
package mcpsrv

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Tool is one registered tool.
type Tool struct {
	Name        string
	Description string
	// Schema is the JSON Schema for the arguments.
	Schema json.RawMessage
	// ReadOnly marks a tool that only reads provider state. Every other tool is
	// annotated destructive and non-idempotent, so a caller does not retry a
	// write whose outcome it could not observe.
	ReadOnly bool
	Handle   func(context.Context, json.RawMessage) (any, error)
}

// Server wraps a mcp.Server with the registration helpers.
type Server struct {
	mcp *mcp.Server
}

// New returns a server for one program.
func New(name, version string) *Server {
	return &Server{mcp: mcp.NewServer(&mcp.Implementation{Name: name, Version: version}, nil)}
}

// Raw exposes the underlying server for Run.
func (s *Server) Raw() *mcp.Server { return s.mcp }

// Run serves on the given transport.
func (s *Server) Run(ctx context.Context, t mcp.Transport) error {
	return s.mcp.Run(ctx, t)
}

// Add registers tools in order.
func (s *Server) Add(tools ...Tool) {
	for _, t := range tools {
		tool := t
		destructive := !tool.ReadOnly
		openWorld := false
		s.mcp.AddTool(&mcp.Tool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: tool.Schema,
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint:    tool.ReadOnly,
				DestructiveHint: &destructive,
				IdempotentHint:  tool.ReadOnly,
				OpenWorldHint:   &openWorld,
			},
		}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			out, err := tool.Handle(withCall(ctx, req), req.Params.Arguments)
			if err != nil {
				return Error(err), nil
			}
			if res, ok := out.(*mcp.CallToolResult); ok {
				return res, nil
			}
			return Result(out), nil
		})
	}
}

// callKey carries the raw MCP request (session, InputResponses, RequestState)
// to the helpers below without changing every tool handler's signature.
type callKey struct{}

func withCall(ctx context.Context, req *mcp.CallToolRequest) context.Context {
	return context.WithValue(ctx, callKey{}, req)
}

func callFrom(ctx context.Context) *mcp.CallToolRequest {
	req, _ := ctx.Value(callKey{}).(*mcp.CallToolRequest)
	return req
}

// SupportsElicitation reports whether the client for this call advertised MCP
// elicitation. A server must not return an elicitation request to a client
// that cannot answer it; callers keep their own fallback result instead.
func SupportsElicitation(ctx context.Context) bool {
	req := callFrom(ctx)
	if req == nil || req.Session == nil {
		return false
	}
	init := req.Session.InitializeParams()
	if init == nil || init.Capabilities == nil || init.Capabilities.Elicitation == nil {
		return false
	}
	caps := init.Capabilities.Elicitation
	// Both Form and URL nil is the pre-2025-11-25 spelling of form support; a
	// URL-only capability cannot answer a form confirmation.
	return caps.Form != nil || caps.URL == nil
}

// RequestState returns the opaque state echoed back by the client on a
// multi-round-trip retry, or "" on the first round.
func RequestState(ctx context.Context) string {
	if req := callFrom(ctx); req != nil {
		return req.Params.RequestState
	}
	return ""
}

// ElicitResponse returns the client's answer to the elicitation named key from
// a previous round, or nil when the client has not answered yet.
func ElicitResponse(ctx context.Context, key string) *mcp.ElicitResult {
	req := callFrom(ctx)
	if req == nil {
		return nil
	}
	res, _ := req.Params.InputResponses[key].(*mcp.ElicitResult)
	return res
}

// InputRequired builds a multi-round-trip tool result (SEP-2322): the client
// answers every request in InputRequests and retries the tool call with the
// answers in InputResponses and state in RequestState. Content and
// StructuredContent must stay empty on this result.
func InputRequired(state string, requests mcp.InputRequestMap) *mcp.CallToolResult {
	return &mcp.CallToolResult{InputRequests: requests, RequestState: state}
}

// ConfirmRequest asks the client's user to approve message as a form-mode
// confirmation. Read the answer on the retried call with ElicitResponse.
func ConfirmRequest(state, key, message string) *mcp.CallToolResult {
	return InputRequired(state, mcp.InputRequestMap{
		key: &mcp.ElicitParams{Mode: "form", Message: message},
	})
}

// Result renders a value as text plus structured content.
func Result(v any) *mcp.CallToolResult {
	b, err := json.Marshal(v)
	if err != nil {
		return Error(err)
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(b)}},
		StructuredContent: v,
	}
}

// Text renders a human-readable text body beside structured data.
func Text(text string, structured any) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: text}},
		StructuredContent: structured,
	}
}

// Error renders a failure as a tool result (not a transport error), which is
// what an MCP client expects to see.
func Error(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
	}
}

// RawJSON passes a provider answer through unchanged, pretty-printed so a
// reader can follow it. Methods with more than one result shape use this.
func RawJSON(raw json.RawMessage) *mcp.CallToolResult {
	var pretty any
	if err := json.Unmarshal(raw, &pretty); err != nil {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}
	}
	b, _ := json.MarshalIndent(pretty, "", "  ")
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(b)}},
		StructuredContent: pretty,
	}
}

// Decode unmarshals tool arguments, tolerating an empty object.
func Decode(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, v)
}

// RequireInt refuses a missing required integer, naming the field.
func RequireInt(name string, v int64) error {
	if v == 0 {
		return fmt.Errorf("%s is required", name)
	}
	return nil
}

// RequireString refuses a missing required string, naming the field.
func RequireString(name, v string) error {
	if v == "" {
		return fmt.Errorf("%s is required", name)
	}
	return nil
}

// EmptySchema is the schema for a tool that takes no arguments.
const EmptySchema = `{"type":"object","properties":{},"additionalProperties":false}`
