package email

import (
	"net"
	"testing"
)

// A DNS server that fails is not a name that does not exist: the host name may well be right.
func TestProbeReasonTellsAFailedLookupFromAMissingName(t *testing.T) {
	for want, err := range map[string]error{
		"":             &net.DNSError{Err: "server misbehaving", IsTemporary: true},
		"no such host": &net.DNSError{Err: "no such host", IsNotFound: true},
		"no answer":    &net.DNSError{Err: "i/o timeout", IsTimeout: true},
	} {
		if got := unanswered(err); got != want {
			t.Errorf("unanswered(%v) = %q, want %q", err, got, want)
		}
	}
}
