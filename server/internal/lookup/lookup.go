// Package lookup reads tools from, and calls them on, an MCP server a workspace connected, so a
// reply draft can use data from another system. It knows nothing of the database. Everything the
// other server says is untrusted: its errors become codes, its answers are bounded, and the
// credential goes only in its header to the host of the address that was saved.
package lookup

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/netguard"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Limits. MaxResponseBytes bounds one HTTP answer of the server, MaxResultChars what a result keeps.
const (
	MaxTools         = 200
	MaxSchemaBytes   = 16 << 10
	MaxResponseBytes = 1 << 20
	MaxResultChars   = 4000
	maxPages         = 50
	maxNameLength    = 200
	maxDescription   = 4000
	// CallTimeout is the most one call, connecting included, may take.
	CallTimeout  = 10 * time.Second
	closeTimeout = 2 * time.Second
)

// Code is why a list or a call failed. Codes are stored and shown, so values never change.
type Code string

const (
	Timeout         Code = "timeout"
	Unreachable     Code = "unreachable"
	BlockedAddress  Code = "blocked_address"
	Auth            Code = "auth"
	InvalidResponse Code = "invalid_response"
	TooLarge        Code = "too_large"
	// ToolError: the server ran the call and said it failed.
	ToolError Code = "tool_error"
)

// Error is a failed list or call. It never carries the server's text or address.
type Error struct{ Code Code }

func (e *Error) Error() string { return "lookup failed: " + string(e.Code) }

// Server is where and how to reach a lookup server. AuthKind is none, bearer or header.
type Server struct {
	URL        string
	AuthKind   string
	HeaderName string
	Credential string
}

// Tool is one tool the server offers. ReadOnly is the server's readOnlyHint, only its word.
type Tool struct {
	Name        string
	Title       string
	Description string
	InputSchema map[string]any
	ReadOnly    bool
}

// Result is what a call answered, as text. Cut says it was longer than MaxResultChars.
type Result struct {
	Text string
	Cut  bool
}

// Options builds a Client.
type Options struct {
	// Guarded dials only public addresses (netguard), checked after DNS on every connection.
	Guarded bool
	// AllowDial and RootCAs are test seams.
	AllowDial map[string]bool
	RootCAs   *x509.CertPool
}

// Client reaches lookup servers. Redirects are never followed. Safe for concurrent use.
type Client struct{ base *http.Client }

func NewClient(options Options) *Client {
	return &Client{base: aiprovider.NewHTTPClient(aiprovider.HTTPOptions{Guarded: options.Guarded, AllowDial: options.AllowDial, RootCAs: options.RootCAs})}
}

// List connects and reads every tool, at most MaxTools. The context bounds the whole exchange.
func (c *Client) List(ctx context.Context, server Server) ([]Tool, error) {
	var tools []Tool
	// A name offered twice is one tool: the first.
	named := map[string]bool{}
	err := c.session(ctx, server, func(ctx context.Context, session *mcp.ClientSession) error {
		params := &mcp.ListToolsParams{}
		for range maxPages {
			page, err := session.ListTools(ctx, params)
			if err != nil {
				return err
			}
			for _, offered := range page.Tools {
				if len(tools) >= MaxTools {
					return nil
				}
				if tool, ok := read(offered); ok && !named[tool.Name] {
					named[tool.Name] = true
					tools = append(tools, tool)
				}
			}
			if page.NextCursor == "" || len(tools) >= MaxTools {
				return nil
			}
			params = &mcp.ListToolsParams{Cursor: page.NextCursor}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return tools, nil
}

// Call connects and runs one tool.
func (c *Client) Call(ctx context.Context, server Server, name string, arguments map[string]any) (Result, error) {
	var answered *mcp.CallToolResult
	err := c.session(ctx, server, func(ctx context.Context, session *mcp.ClientSession) (err error) {
		answered, err = session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
		return err
	})
	if err != nil {
		return Result{}, err
	}
	if answered.IsError {
		return Result{}, &Error{Code: ToolError}
	}
	return result(answered), nil
}

// session connects, runs use and ends the session. It returns when ctx ends, whatever the client
// library still does; the transport's deadline ends that too.
func (c *Client) session(ctx context.Context, server Server, use func(context.Context, *mcp.ClientSession) error) error {
	address, err := url.Parse(server.URL)
	if err != nil || address.Host == "" {
		return &Error{Code: InvalidResponse}
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, CallTimeout)
		defer cancel()
	}
	deadline, _ := ctx.Deadline()
	transport := &guard{base: c.base.Transport, server: server, address: address, deadline: deadline}
	// The client library reads values from its context, and inside an MCP tool call ours holds that
	// caller's protocol version, which the lookup server would be sent: only the end of ctx passes on.
	bare, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	defer context.AfterFunc(ctx, cancel)()
	done := make(chan error, 1)
	go func() {
		done <- c.exchange(bare, transport, func(session *mcp.ClientSession) error { return use(bare, session) })
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return transport.failure(ctx, ctx.Err())
	}
}

func (c *Client) exchange(ctx context.Context, transport *guard, use func(*mcp.ClientSession) error) error {
	client := mcp.NewClient(&mcp.Implementation{Name: "colliedesk", Version: "1"}, &mcp.ClientOptions{
		// No roots, sampling or elicitation: the server asks nothing back.
		Capabilities:   &mcp.ClientCapabilities{},
		MultiRoundTrip: &mcp.MultiRoundTripOptions{Disabled: true},
	})
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             transport.server.URL,
		HTTPClient:           &http.Client{Transport: transport, CheckRedirect: c.base.CheckRedirect},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
		MaxEventSize:         MaxResponseBytes,
	}, nil)
	if err != nil {
		return transport.failure(ctx, err)
	}
	// Ending the session is best effort and must not hold up a draft.
	defer func() { go session.Close() }()
	if err := use(session); err != nil {
		return transport.failure(ctx, err)
	}
	return nil
}

// guard adds the credential to requests for the saved host, bounds every answer and notes why the
// transport failed, since the client's own errors can quote the address and the body.
type guard struct {
	base     http.RoundTripper
	server   Server
	address  *url.URL
	deadline time.Time

	mu      sync.Mutex
	blocked bool
	auth    bool
	tooBig  bool
	timeout bool
	down    bool
}

func (g *guard) RoundTrip(request *http.Request) (*http.Response, error) {
	// Every request of the exchange ends by its deadline, even one the library detached from it; the
	// request that ends a session gets its own short one.
	limit := g.deadline
	if request.Method == http.MethodDelete {
		limit = time.Now().Add(closeTimeout)
	}
	ctx, cancel := context.WithDeadline(request.Context(), limit)
	request = request.Clone(ctx)
	if request.URL.Scheme == g.address.Scheme && request.URL.Host == g.address.Host {
		switch g.server.AuthKind {
		case "bearer":
			request.Header.Set("Authorization", "Bearer "+g.server.Credential)
		case "header":
			request.Header.Set(g.server.HeaderName, g.server.Credential)
		}
	}
	response, err := g.base.RoundTrip(request)
	g.mu.Lock()
	defer g.mu.Unlock()
	if err != nil {
		defer cancel()
		var netErr interface{ Timeout() bool }
		switch {
		case errors.Is(err, netguard.ErrBlockedAddress):
			g.blocked = true
		case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
			g.timeout = true
		case request.Context().Err() == nil:
			g.down = true
		}
		return nil, err
	}
	switch {
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		g.auth = true
	case response.StatusCode >= 500:
		g.down = true
	}
	response.Body = &bounded{body: response.Body, left: MaxResponseBytes, guard: g, cancel: cancel}
	return response, nil
}

// failure says why an exchange failed, from what the transport noted.
func (g *guard) failure(ctx context.Context, err error) *Error {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case g.blocked || errors.Is(err, netguard.ErrBlockedAddress):
		return &Error{Code: BlockedAddress}
	case g.auth:
		return &Error{Code: Auth}
	case g.tooBig:
		return &Error{Code: TooLarge}
	case g.timeout || errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &Error{Code: Timeout}
	case g.down:
		return &Error{Code: Unreachable}
	}
	return &Error{Code: InvalidResponse}
}

var errTooLarge = errors.New("lookup: the answer is too large")

// bounded fails a body that passes MaxResponseBytes, which the client would otherwise read whole.
type bounded struct {
	body   io.ReadCloser
	left   int
	guard  *guard
	cancel context.CancelFunc
}

func (b *bounded) Read(p []byte) (int, error) {
	if b.left <= 0 {
		var one [1]byte
		if n, err := b.body.Read(one[:]); n == 0 {
			return 0, err
		}
		b.guard.mu.Lock()
		b.guard.tooBig = true
		b.guard.mu.Unlock()
		return 0, errTooLarge
	}
	if len(p) > b.left {
		p = p[:b.left]
	}
	n, err := b.body.Read(p)
	b.left -= n
	return n, err
}

func (b *bounded) Close() error {
	defer b.cancel()
	return b.body.Close()
}

// read turns an offered tool into ours, leaving out one that cannot be named. NUL bytes are dropped:
// the database stores none.
func read(offered *mcp.Tool) (Tool, bool) {
	name := clean(offered.Name)
	if name == "" || name != offered.Name || utf8.RuneCountInString(name) > maxNameLength {
		return Tool{}, false
	}
	tool := Tool{Name: name, Title: clean(offered.Title), Description: cut(clean(offered.Description), maxDescription)}
	if offered.Annotations != nil {
		tool.ReadOnly = offered.Annotations.ReadOnlyHint
		if tool.Title == "" {
			tool.Title = clean(offered.Annotations.Title)
		}
	}
	tool.Title = cut(tool.Title, maxNameLength)
	encoded, err := json.Marshal(offered.InputSchema)
	if err != nil {
		return Tool{}, false
	}
	// A string holding a NUL encodes as \u0000.
	encoded = []byte(strings.ReplaceAll(string(encoded), `\u0000`, ""))
	if json.Unmarshal(encoded, &tool.InputSchema) != nil || tool.InputSchema == nil {
		tool.InputSchema = map[string]any{}
	}
	return tool, true
}

func result(answered *mcp.CallToolResult) Result {
	var text string
	if answered.StructuredContent != nil {
		if encoded, err := json.Marshal(answered.StructuredContent); err == nil {
			text = string(encoded)
		}
	}
	if text == "" {
		var parts []string
		left := false
		for _, content := range answered.Content {
			if block, ok := content.(*mcp.TextContent); ok {
				parts = append(parts, block.Text)
				continue
			}
			left = true
		}
		if left {
			parts = append(parts, "[A picture or a file in the answer is not included.]")
		}
		text = strings.Join(parts, "\n")
	}
	text = clean(text)
	cutText := cut(text, MaxResultChars)
	return Result{Text: cutText, Cut: cutText != text}
}

func clean(value string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(value, ""), "\x00", "")
}

func cut(value string, runes int) string {
	count := 0
	for i := range value {
		if count == runes {
			return value[:i]
		}
		count++
	}
	return value
}

// Fingerprint is the SHA-256 of what a person allowed and what the model reads: name, description,
// input schema and readOnlyHint. Map keys are sorted, so a server that only reorders them changes
// nothing.
func Fingerprint(tool Tool) []byte {
	encoded, _ := json.Marshal(struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		InputSchema map[string]any `json:"input_schema"`
		ReadOnly    bool           `json:"read_only"`
	}{tool.Name, tool.Description, tool.InputSchema, tool.ReadOnly})
	sum := sha256.Sum256(encoded)
	return sum[:]
}

// Supported says whether a model can be offered a tool with this input schema: an object at the
// root, no alternatives there, at most MaxSchemaBytes.
func Supported(schema map[string]any) bool {
	if schema["type"] != "object" {
		return false
	}
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		if _, ok := schema[key]; ok {
			return false
		}
	}
	encoded, err := json.Marshal(schema)
	return err == nil && len(encoded) <= MaxSchemaBytes
}

// Argument is a top-level property of a tool's input. Type is "" when the schema names none.
type Argument struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

// Arguments lists the top-level properties, by name.
func Arguments(schema map[string]any) []Argument {
	properties, _ := schema["properties"].(map[string]any)
	required, _ := schema["required"].([]any)
	arguments := make([]Argument, 0, len(properties))
	for name, property := range properties {
		argument := Argument{Name: name, Required: slices.Contains(required, any(name))}
		if object, ok := property.(map[string]any); ok {
			argument.Type, _ = object["type"].(string)
		}
		arguments = append(arguments, argument)
	}
	slices.SortFunc(arguments, func(a, b Argument) int { return strings.Compare(a.Name, b.Name) })
	return arguments
}

// Without is a copy of the schema with one property gone, so the model never sees or sets it.
func Without(schema map[string]any, argument string) map[string]any {
	copied := map[string]any{}
	for key, value := range schema {
		copied[key] = value
	}
	if properties, ok := schema["properties"].(map[string]any); ok {
		kept := map[string]any{}
		for name, property := range properties {
			if name != argument {
				kept[name] = property
			}
		}
		copied["properties"] = kept
	}
	if required, ok := schema["required"].([]any); ok {
		kept := []any{}
		for _, name := range required {
			if name != argument {
				kept = append(kept, name)
			}
		}
		copied["required"] = kept
	}
	return copied
}
