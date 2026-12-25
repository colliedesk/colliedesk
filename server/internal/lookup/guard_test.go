package lookup

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The credential is set only on requests to the saved scheme and host, wherever the client is led.
func TestTheCredentialNeverLeavesTheSavedHost(t *testing.T) {
	address, _ := url.Parse("https://billing.example.com/mcp")
	for target, want := range map[string]string{
		"https://billing.example.com/other": "Bearer secret",
		"http://billing.example.com/mcp":    "",
		"https://evil.example.com/mcp":      "",
		"https://billing.example.com:8443/": "",
	} {
		sent := "not sent"
		g := &guard{address: address, server: Server{AuthKind: "bearer", Credential: "secret"}, deadline: time.Now().Add(time.Second),
			base: transportFunc(func(r *http.Request) (*http.Response, error) {
				sent = r.Header.Get("Authorization")
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
			})}
		request, _ := http.NewRequest(http.MethodPost, target, nil)
		response, err := g.RoundTrip(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if sent != want {
			t.Errorf("%s: Authorization = %q, want %q", target, sent, want)
		}
	}
}
