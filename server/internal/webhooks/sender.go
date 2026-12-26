// Package webhooks sends the events of a workspace to the addresses its admins added: signed as
// Standard Webhooks, at least once, retried for about a day, and never to this server's own network
// unless its operator allows it (docs/internals/webhooks.md).
package webhooks

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/netguard"
	"github.com/colliedesk/colliedesk/server/internal/standardwebhooks"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

const (
	// sendTimeout is the most one try takes.
	sendTimeout = 10 * time.Second
	// discardLimit is how much of an answer is read, to keep the connection, before it is dropped. What
	// another server answers is never kept or shown.
	discardLimit = 64 << 10
)

// Sender makes the signed requests.
type Sender struct{ client *http.Client }

// NewSender returns a Sender that dials only public addresses, checked after DNS on every connection,
// unless the operator allows private ones. It uses no proxy and follows no redirect. allowDial and
// rootCAs are test seams.
func NewSender(allowPrivate bool, allowDial map[string]bool, rootCAs *x509.CertPool) Sender {
	return Sender{client: aiprovider.NewHTTPClient(aiprovider.HTTPOptions{Guarded: !allowPrivate, AllowDial: allowDial, RootCAs: rootCAs})}
}

// send makes one try at at and says how it ended, and how long the receiver asked to wait.
func (s Sender) send(ctx context.Context, send store.WebhookSend, at time.Time) (domain.WebhookAttempt, time.Duration) {
	attempt := domain.WebhookAttempt{At: at}
	fail := func(code string) (domain.WebhookAttempt, time.Duration) {
		attempt.Error = &code
		return attempt, 0
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, send.URL, bytes.NewReader(send.Body))
	if err != nil {
		return fail("internal")
	}
	timestamp, signature := standardwebhooks.Sign(send.Secrets, send.EventID, at, send.Body)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Colliedesk-Webhooks")
	request.Header.Set("webhook-id", send.EventID)
	request.Header.Set("webhook-timestamp", timestamp)
	request.Header.Set("webhook-signature", signature)
	started := time.Now()
	response, err := s.client.Do(request)
	// How long the try held its slot: until the answer is read, not until its status arrived.
	took := func() int { return int(time.Since(started).Milliseconds()) }
	if err != nil {
		attempt.MS = took()
		return fail(failure(err))
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, discardLimit))
	attempt.MS = took()
	attempt.Code = &response.StatusCode
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		redirect := "redirect"
		attempt.Error = &redirect
	}
	var wait time.Duration
	if response.StatusCode == http.StatusTooManyRequests || response.StatusCode == http.StatusServiceUnavailable {
		wait = aiprovider.RetryAfter(response.Header)
	}
	return attempt, wait
}

// failure names what went wrong without the error's own words, which carry the address and with it
// often a key.
func failure(err error) string {
	var certificate *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var alert tls.AlertError
	var network net.Error
	switch {
	case errors.Is(err, netguard.ErrBlockedAddress):
		return "blocked_address"
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) && network.Timeout():
		return "timeout"
	case errors.As(err, &certificate) || errors.As(err, &record) || errors.As(err, &alert):
		return "tls"
	}
	return "unreachable"
}
