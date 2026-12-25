package helpcenter_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/netguard"
)

// A custom domain an admin points at the server's own network must not turn the check into a probe of
// it: the transport refuses loopback and private addresses before it connects, and the cause the
// workspace reads names no address.
func TestAddressCheckRefusesInternalAddresses(t *testing.T) {
	reached := false
	internal := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	t.Cleanup(internal.Close)
	err := helpcenter.CheckAddress(context.Background(), helpcenter.NewAddressTransport(), internal.URL, "workspace", "help.acme.example")
	if err == nil || !errors.Is(err, netguard.ErrBlockedAddress) || reached {
		t.Fatalf("check of a loopback address = %v (reached %t), want refused before connecting", err, reached)
	}
	if strings.Contains(err.Error(), "refusing") || !strings.Contains(err.Error(), "could not be reached") {
		t.Fatalf("the cause the workspace reads = %q", err.Error())
	}
}

// The marker is the workspace's and the host name's: another workspace's help center, or the same one on
// another name, does not answer for it.
func TestMarkerIsTheWorkspacesOnThatHostName(t *testing.T) {
	mine := helpcenter.Marker("workspace-a", "help.acme.example")
	if mine == "" || mine != helpcenter.Marker("workspace-a", "help.acme.example") {
		t.Fatal("the marker is not stable")
	}
	if mine == helpcenter.Marker("workspace-b", "help.acme.example") || mine == helpcenter.Marker("workspace-a", "help.other.example") {
		t.Fatal("the marker does not tell workspaces or host names apart")
	}
}

// failingTransport answers every request with err, after reporting a failed TLS handshake when
// handshakeFailed, as a proxy with no certificate for the name does.
type failingTransport struct {
	err             error
	handshakeFailed bool
}

func (f failingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if trace := httptrace.ContextClientTrace(request.Context()); f.handshakeFailed && trace != nil && trace.TLSHandshakeDone != nil {
		trace.TLSHandshakeDone(tls.ConnectionState{}, errors.New("remote error: tls: internal error"))
	}
	return nil, f.err
}

// The web app shows the first sentence of an address error, up to its first ": " or ". ", as what
// visitors see on the address (the help center domain's status), and the whole error as what to do.
// Every way the check fails keeps that shape: a cause that names the address, then a remedy; an
// address the server cannot even open is one sentence, shown whole.
func TestAddressErrorStartsWithWhatVisitorsSee(t *testing.T) {
	const host = "help.acme.example"
	const address = "https://" + host
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	t.Cleanup(other.Close)
	cases := []struct {
		name      string
		address   string
		transport http.RoundTripper
		cause     string
	}{
		{"not an address", "https://help acme.example", failingTransport{}, "https://help acme.example is not an address this server can open."},
		{"another server answers", other.URL, http.DefaultTransport, other.URL + " answers, but not with this help center"},
		{"no answer in time", address, failingTransport{err: context.DeadlineExceeded}, address + " did not answer in time"},
		{"certificate refused", address, failingTransport{err: x509.UnknownAuthorityError{}}, address + " has no valid certificate yet, so browsers refuse it"},
		{"handshake failed", address, failingTransport{err: errors.New("EOF"), handshakeFailed: true}, address + " has no valid certificate yet, so browsers refuse it"},
		{"not reachable", address, failingTransport{err: errors.New("connection refused")}, address + " could not be reached"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := helpcenter.CheckAddress(context.Background(), c.transport, c.address, "workspace", host)
			var addressErr *helpcenter.AddressError
			if !errors.As(err, &addressErr) {
				t.Fatalf("check = %v, want an AddressError", err)
			}
			message := err.Error()
			end := len(message)
			for _, separator := range []string{": ", ". "} {
				if i := strings.Index(message, separator); i >= 0 && i < end {
					end = i
				}
			}
			if cause := message[:end]; cause != c.cause {
				t.Fatalf("first sentence of %q = %q, want %q", message, cause, c.cause)
			}
			if end < len(message) && strings.TrimSpace(message[end+2:]) == "" {
				t.Fatalf("%q has a separator but says nothing after it", message)
			}
		})
	}
}
