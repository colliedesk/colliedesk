package mcpserver_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A client on revision 2026-07-28 may open a subscriptions/listen stream, the one answer that is an event stream.
// The server says nothing on it, so a proxy drops it when idle: kept alive, one listening client would hold up
// every graceful stop until its time limit, and the work a stop does after that would be skipped.
func TestAListenStreamIsNotKeptAlive(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	w := e.newWorkspace("Listen Stream", "admin@listen-stream.example.com")
	// Past the 30 seconds after which the SDK would send its first keep-alive.
	ctx, cancel := context.WithTimeout(context.Background(), 33*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.mcpURL(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"subscriptions/listen","params":{
		"notifications":{"toolsListChanged":true},"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",
		"io.modelcontextprotocol/clientInfo":{"name":"listener","version":"1.0"},"io.modelcontextprotocol/clientCapabilities":{}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"Authorization": "Bearer " + w.read, "Content-Type": "application/json", "Accept": "application/json, text/event-stream",
		"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "subscriptions/listen"} {
		request.Header.Set(name, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	heard, err := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || ctx.Err() == nil || !strings.Contains(string(heard), "data:") {
		t.Fatalf("the stream did not open and stay open: status=%d err=%v heard=%q", response.StatusCode, err, heard)
	}
	for _, line := range strings.Split(string(heard), "\n") {
		if strings.HasPrefix(line, ":") {
			t.Fatalf("the server kept a silent stream alive: %q", heard)
		}
	}
}
