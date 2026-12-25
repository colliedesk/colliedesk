package lookup_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/lookup"
	"github.com/colliedesk/colliedesk/server/internal/lookup/lookuptest"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// client dials the stand-in, which is on loopback, through the guard.
func client(s *lookuptest.Server) (*lookup.Client, lookup.Server) {
	return lookup.NewClient(lookup.Options{Guarded: true, AllowDial: map[string]bool{s.Address(): true}}),
		lookup.Server{URL: s.URL(), AuthKind: "none"}
}

func code(err error) lookup.Code {
	var failed *lookup.Error
	if !errors.As(err, &failed) {
		return ""
	}
	return failed.Code
}

func TestListAndCallReadATool(t *testing.T) {
	s := lookuptest.New(t, nil)
	s.Add(lookuptest.Tool{Name: "get_subscription", ReadOnly: true, Answer: func(args map[string]any) (*mcp.CallToolResult, error) {
		return lookuptest.Text("renewed on 3 March for " + args["email"].(string))
	}})
	c, server := client(s)
	tools, err := c.List(context.Background(), server)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Name != "get_subscription" || tools[0].Title != "Title of get_subscription" || !tools[0].ReadOnly ||
		tools[0].Description != "Does get_subscription" || tools[0].InputSchema["type"] != "object" {
		t.Fatalf("tools = %+v", tools)
	}
	result, err := c.Call(context.Background(), server, "get_subscription", map[string]any{"email": "a@b.example"})
	if err != nil || result.Text != "renewed on 3 March for a@b.example" || result.Cut {
		t.Fatalf("result = %+v %v", result, err)
	}
}

func TestStructuredContentAndCutResults(t *testing.T) {
	s := lookuptest.New(t, nil)
	s.Add(lookuptest.Tool{Name: "structured", ReadOnly: true, Answer: func(map[string]any) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ignored"}}, StructuredContent: map[string]any{"plan": "pro"}}, nil
	}})
	s.Add(lookuptest.Tool{Name: "long", ReadOnly: true, Answer: func(map[string]any) (*mcp.CallToolResult, error) { return lookuptest.Text(strings.Repeat("é", 5000)) }})
	s.Add(lookuptest.Tool{Name: "fails", ReadOnly: true, Answer: func(map[string]any) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "secret-marker"}}}, nil
	}})
	s.Add(lookuptest.Tool{Name: "picture", ReadOnly: true, Answer: func(map[string]any) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "see"}, &mcp.ImageContent{MIMEType: "image/png", Data: []byte{1}}}}, nil
	}})
	c, server := client(s)
	call := func(name string) (lookup.Result, error) {
		return c.Call(context.Background(), server, name, map[string]any{"email": "a@b.example"})
	}
	if result, err := call("structured"); err != nil || result.Text != `{"plan":"pro"}` {
		t.Fatalf("structured = %+v %v", result, err)
	}
	if result, err := call("long"); err != nil || !result.Cut || len([]rune(result.Text)) != lookup.MaxResultChars {
		t.Fatalf("long: cut %v, %d characters, %v", result.Cut, len([]rune(result.Text)), err)
	}
	if _, err := call("fails"); code(err) != lookup.ToolError || strings.Contains(err.Error(), "secret-marker") {
		t.Fatalf("fails = %v", err)
	}
	if result, err := call("picture"); err != nil || !strings.HasPrefix(result.Text, "see\n") || !strings.Contains(result.Text, "not included") {
		t.Fatalf("picture = %+v %v", result, err)
	}
}

func TestListReadsEveryPageUpToTheLimit(t *testing.T) {
	s := lookuptest.New(t, &mcp.ServerOptions{PageSize: 30})
	for i := range 75 {
		s.Add(lookuptest.Tool{Name: "tool_" + strconv.Itoa(i), ReadOnly: true, Answer: func(map[string]any) (*mcp.CallToolResult, error) { return lookuptest.Text("x") }})
	}
	c, server := client(s)
	tools, err := c.List(context.Background(), server)
	if err != nil || len(tools) != 75 {
		t.Fatalf("%d tools, %v", len(tools), err)
	}
	for i := range lookup.MaxTools {
		s.Add(lookuptest.Tool{Name: "more_" + strconv.Itoa(i), ReadOnly: true, Answer: func(map[string]any) (*mcp.CallToolResult, error) { return lookuptest.Text("x") }})
	}
	if tools, err = c.List(context.Background(), server); err != nil || len(tools) != lookup.MaxTools {
		t.Fatalf("%d tools, %v", len(tools), err)
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	target := lookuptest.New(t, nil)
	target.Add(lookuptest.Tool{Name: "x", ReadOnly: true, Answer: func(map[string]any) (*mcp.CallToolResult, error) { return lookuptest.Text("x") }})
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL(), http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirect.Close)
	c := lookup.NewClient(lookup.Options{Guarded: true, AllowDial: map[string]bool{
		strings.TrimPrefix(redirect.URL, "http://"): true, target.Address(): true}})
	_, err := c.List(context.Background(), lookup.Server{URL: redirect.URL + "/mcp", AuthKind: "bearer", Credential: "k-secret"})
	if code(err) != lookup.InvalidResponse {
		t.Fatalf("err = %v", err)
	}
	if seen, _ := target.Requests(); len(seen) != 0 {
		t.Fatalf("the redirect was followed: %d requests", len(seen))
	}
}

func TestPrivateAddressIsRefusedAfterDNS(t *testing.T) {
	s := lookuptest.New(t, nil)
	_, port, _ := net.SplitHostPort(s.Address())
	c := lookup.NewClient(lookup.Options{Guarded: true})
	// The name resolves to loopback: the guard reads the address after DNS.
	_, err := c.List(context.Background(), lookup.Server{URL: "http://localhost:" + port + "/mcp", AuthKind: "none"})
	if code(err) != lookup.BlockedAddress {
		t.Fatalf("err = %v", err)
	}
	if seen, _ := s.Requests(); len(seen) != 0 {
		t.Fatalf("%d requests reached a private address", len(seen))
	}
}

func TestSlowServerEndsAtTheLimit(t *testing.T) {
	s := lookuptest.New(t, nil)
	release := make(chan struct{})
	s.Add(lookuptest.Tool{Name: "slow", ReadOnly: true, Answer: func(map[string]any) (*mcp.CallToolResult, error) { <-release; return lookuptest.Text("late") }})
	t.Cleanup(func() { close(release) })
	c, server := client(s)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := c.Call(ctx, server, "slow", map[string]any{"email": "a@b.example"})
	if code(err) != lookup.Timeout || time.Since(started) > 2*time.Second {
		t.Fatalf("err = %v after %s", err, time.Since(started))
	}
	// A server that accepts and never answers, before any session, ends the same way.
	hang := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		// The server only notices a client that left once the body was read.
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { hang.CloseClientConnections(); hang.Close() })
	c = lookup.NewClient(lookup.Options{})
	ctx, cancel = context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	started = time.Now()
	if _, err := c.List(ctx, lookup.Server{URL: hang.URL, AuthKind: "none"}); code(err) != lookup.Timeout || time.Since(started) > 2*time.Second {
		t.Fatalf("hang: %v after %s", err, time.Since(started))
	}
}

func TestHugeAnswerIsRefused(t *testing.T) {
	s := lookuptest.New(t, nil)
	s.Add(lookuptest.Tool{Name: "huge", ReadOnly: true, Answer: func(map[string]any) (*mcp.CallToolResult, error) { return lookuptest.Text(strings.Repeat("x", 2<<20)) }})
	c, server := client(s)
	if _, err := c.Call(context.Background(), server, "huge", map[string]any{"email": "a@b.example"}); code(err) != lookup.TooLarge {
		t.Fatalf("err = %v", err)
	}
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(strings.Repeat("x", 2<<20)))
	}))
	t.Cleanup(plain.Close)
	if _, err := lookup.NewClient(lookup.Options{}).List(context.Background(), lookup.Server{URL: plain.URL, AuthKind: "none"}); code(err) != lookup.TooLarge {
		t.Fatalf("plain: %v", err)
	}
}

func TestCredentialGoesOnlyInItsHeader(t *testing.T) {
	for _, server := range []lookup.Server{
		{AuthKind: "bearer", Credential: "k-secret-marker"},
		{AuthKind: "header", HeaderName: "X-Api-Key", Credential: "k-secret-marker"},
	} {
		s := lookuptest.New(t, nil)
		s.Add(lookuptest.Tool{Name: "x", ReadOnly: true, Answer: func(map[string]any) (*mcp.CallToolResult, error) { return lookuptest.Text("x") }})
		c, plain := client(s)
		server.URL = plain.URL
		if _, err := c.Call(context.Background(), server, "x", map[string]any{"email": "a@b.example"}); err != nil {
			t.Fatal(err)
		}
		requests, bodies := s.Requests()
		if len(requests) == 0 {
			t.Fatal("nothing was sent")
		}
		for i, request := range requests {
			want, name := "Bearer k-secret-marker", "Authorization"
			if server.AuthKind == "header" {
				want, name = "k-secret-marker", "X-Api-Key"
			}
			if got := request.Header.Get(name); got != want {
				t.Fatalf("%s request %d: %s = %q", server.AuthKind, i, name, got)
			}
			for header, values := range request.Header {
				if header != http.CanonicalHeaderKey(name) && strings.Contains(strings.Join(values, " "), "k-secret-marker") {
					t.Fatalf("credential in header %s", header)
				}
			}
			if strings.Contains(bodies[i], "k-secret-marker") || strings.Contains(request.URL.String(), "k-secret-marker") {
				t.Fatalf("credential in the body or URL")
			}
		}
	}
}

func TestErrorsCarryNoServerText(t *testing.T) {
	for status, want := range map[int]lookup.Code{401: lookup.Auth, 403: lookup.Auth, 500: lookup.Unreachable, 404: lookup.InvalidResponse, 200: lookup.InvalidResponse} {
		broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"secret-marker"}`))
		}))
		address, _ := url.Parse(broken.URL)
		_, err := lookup.NewClient(lookup.Options{}).List(context.Background(), lookup.Server{URL: broken.URL + "/secret-path", AuthKind: "bearer", Credential: "k-secret"})
		if code(err) != want {
			t.Fatalf("HTTP %d: %v, want %s", status, err, want)
		}
		for _, leak := range []string{"secret-marker", "secret-path", address.Host, "k-secret"} {
			if strings.Contains(err.Error(), leak) {
				t.Fatalf("HTTP %d: %q leaks %q", status, err, leak)
			}
		}
		broken.Close()
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	if _, err := lookup.NewClient(lookup.Options{}).List(context.Background(), lookup.Server{URL: closed.URL, AuthKind: "none"}); code(err) != lookup.Unreachable {
		t.Fatalf("closed: %v", err)
	}
}

func TestSchemaIsCheckedAndTheCustomersFieldRemoved(t *testing.T) {
	schema := map[string]any{"type": "object", "properties": map[string]any{
		"email": map[string]any{"type": "string"}, "order_id": map[string]any{"type": "string"}, "limit": map[string]any{"type": "integer"}},
		"required": []any{"email", "order_id"}, "additionalProperties": false}
	if !lookup.Supported(schema) {
		t.Fatal("a plain object schema is supported")
	}
	for name, bad := range map[string]map[string]any{
		"not an object": {"type": "string"}, "no type": {"properties": map[string]any{}},
		"anyOf": {"type": "object", "anyOf": []any{}}, "oneOf": {"type": "object", "oneOf": []any{}}, "allOf": {"type": "object", "allOf": []any{}},
		"huge": {"type": "object", "description": strings.Repeat("x", 17<<10)},
	} {
		if lookup.Supported(bad) {
			t.Fatalf("%s schema accepted", name)
		}
	}
	if got := lookup.Arguments(schema); !reflect.DeepEqual(got, []lookup.Argument{{Name: "email", Type: "string", Required: true}, {Name: "limit", Type: "integer"}, {Name: "order_id", Type: "string", Required: true}}) {
		t.Fatalf("arguments = %+v", got)
	}
	without := lookup.Without(schema, "email")
	if _, ok := without["properties"].(map[string]any)["email"]; ok || !reflect.DeepEqual(without["required"], []any{"order_id"}) || without["additionalProperties"] != false {
		t.Fatalf("without = %v", without)
	}
	if _, ok := schema["properties"].(map[string]any)["email"]; !ok || len(schema["required"].([]any)) != 2 {
		t.Fatal("the stored schema was changed")
	}
}

func TestFingerprintIgnoresKeyOrderOnly(t *testing.T) {
	var a, b map[string]any
	_ = json.Unmarshal([]byte(`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string"}}}`), &a)
	_ = json.Unmarshal([]byte(`{"properties":{"b":{"type":"string"},"a":{"type":"string"}},"type":"object"}`), &b)
	base := lookup.Tool{Name: "n", Description: "d", InputSchema: a, ReadOnly: true}
	same := base
	same.InputSchema, same.Title = b, "A title is not part of it"
	if string(lookup.Fingerprint(base)) != string(lookup.Fingerprint(same)) {
		t.Fatal("key order changed the fingerprint")
	}
	for name, change := range map[string]func(*lookup.Tool){
		"name": func(tool *lookup.Tool) { tool.Name = "m" }, "description": func(tool *lookup.Tool) { tool.Description = "e" },
		"readOnly": func(tool *lookup.Tool) { tool.ReadOnly = false }, "schema": func(tool *lookup.Tool) { tool.InputSchema = map[string]any{"type": "object"} },
	} {
		other := base
		change(&other)
		if string(lookup.Fingerprint(base)) == string(lookup.Fingerprint(other)) {
			t.Fatalf("%s did not change the fingerprint", name)
		}
	}
}
