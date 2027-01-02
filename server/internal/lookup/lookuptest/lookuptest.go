// Package lookuptest is a real MCP server over Streamable HTTP for the tests of lookups. It records
// what reaches it.
package lookuptest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Server is one stand-in lookup server.
type Server struct {
	mcp    *mcp.Server
	http   *httptest.Server
	mu     sync.Mutex
	seen   []*http.Request
	bodies []string
	calls  []Call
	before func(w http.ResponseWriter, r *http.Request, body string) bool
}

// Call is one tool call the server received.
type Call struct {
	Tool      string
	Arguments map[string]any
}

// Tool is one tool to offer. Without a Schema it takes one required string, email; without an Answer
// it answers "ok"; without a Description it says "Does <name>".
type Tool struct {
	Name, Description string
	ReadOnly          bool
	Schema            map[string]any
	Answer            func(args map[string]any) (*mcp.CallToolResult, error)
}

// Text is a result of one block of text.
func Text(value string) (*mcp.CallToolResult, error) {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: value}}}, nil
}

// Object is an input schema of these properties, each a string, all required.
func Object(names ...string) map[string]any {
	properties, required := map[string]any{}, []any{}
	for _, name := range names {
		properties[name] = map[string]any{"type": "string"}
		required = append(required, name)
	}
	return map[string]any{"type": "object", "properties": properties, "required": required}
}

// New starts a server that offers nothing yet.
func New(t testing.TB, options *mcp.ServerOptions) *Server {
	t.Helper()
	s := &Server{mcp: mcp.NewServer(&mcp.Implementation{Name: "billing", Version: "1"}, options)}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.mcp }, nil)
	s.http = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(data)))
		s.mu.Lock()
		s.seen = append(s.seen, r.Clone(context.Background()))
		s.bodies = append(s.bodies, string(data))
		before := s.before
		s.mu.Unlock()
		if before != nil && !before(w, r, string(data)) {
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(s.http.Close)
	return s
}

// URL is the address of the MCP endpoint.
func (s *Server) URL() string { return s.http.URL + "/mcp" }

// Address is the host and port the server listens on.
func (s *Server) Address() string { return strings.TrimPrefix(s.http.URL, "http://") }

// Intercept runs before every request; returning false means it answered. Nil removes it.
func (s *Server) Intercept(before func(w http.ResponseWriter, r *http.Request, body string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.before = before
}

// Fail makes every request answer with this HTTP status; 0 serves again.
func (s *Server) Fail(status int) {
	if status == 0 {
		s.Intercept(nil)
		return
	}
	s.Intercept(func(w http.ResponseWriter, _ *http.Request, _ string) bool {
		http.Error(w, "unavailable", status)
		return false
	})
}

// Requests are the requests received and their bodies.
func (s *Server) Requests() ([]*http.Request, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*http.Request(nil), s.seen...), append([]string(nil), s.bodies...)
}

// WaitClosed waits until every session opened so far has said goodbye: the client closes them in the background, so
// its DELETE may arrive after the work is done. A test that counts requests, or reads the last one, calls it first. A
// session the server refused never opened, so it is not waited for.
func (s *Server) WaitClosed(t testing.TB) {
	t.Helper()
	open := 0
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		requests, bodies := s.Requests()
		open = 0
		for i, request := range requests {
			switch {
			case request.Method == http.MethodDelete:
				open--
			case strings.Contains(bodies[i], `"method":"notifications/initialized"`):
				open++
			}
		}
		if open <= 0 {
			return
		}
	}
	t.Fatalf("%d sessions still open after 5 seconds", open)
}

// Calls are the tool calls received.
func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

// Add offers a tool, replacing one of the same name.
func (s *Server) Add(tool Tool) {
	if tool.Schema == nil {
		tool.Schema = Object("email")
	}
	if tool.Description == "" {
		tool.Description = "Does " + tool.Name
	}
	s.mcp.AddTool(&mcp.Tool{Name: tool.Name, Title: "Title of " + tool.Name, Description: tool.Description,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: tool.ReadOnly}, InputSchema: tool.Schema},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var args map[string]any
			_ = json.Unmarshal(request.Params.Arguments, &args)
			s.mu.Lock()
			s.calls = append(s.calls, Call{Tool: tool.Name, Arguments: args})
			s.mu.Unlock()
			if tool.Answer == nil {
				return Text("ok")
			}
			return tool.Answer(args)
		})
}

// Remove stops offering these tools.
func (s *Server) Remove(names ...string) { s.mcp.RemoveTools(names...) }
