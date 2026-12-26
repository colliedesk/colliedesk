package standardwebhooks_test

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/standardwebhooks"
)

func TestANewSecretIsThirtyTwoBytesBehindThePrefix(t *testing.T) {
	first, second := standardwebhooks.NewSecret(), standardwebhooks.NewSecret()
	if first == second {
		t.Fatal("two secrets are the same")
	}
	encoded, ok := strings.CutPrefix(first, "whsec_")
	key, err := base64.StdEncoding.DecodeString(encoded)
	if !ok || err != nil || len(key) != 32 {
		t.Fatalf("secret %q: prefix=%v decoded=%d bytes err=%v", first, ok, len(key), err)
	}
}

func TestWhatIsSignedVerifiesWithEitherSecretOfARotation(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	old, current := standardwebhooks.NewSecret(), standardwebhooks.NewSecret()
	body := []byte(`{"id":"e1"}`)
	timestamp, signatures := standardwebhooks.Sign([]string{current, old}, "e1", now, body)
	if timestamp != strconv.FormatInt(now.Unix(), 10) || len(strings.Fields(signatures)) != 2 {
		t.Fatalf("timestamp %q signatures %q", timestamp, signatures)
	}
	for _, secret := range []string{current, old} {
		if err := standardwebhooks.Verify(secret, "e1", timestamp, signatures, body, now); err != nil {
			t.Errorf("verify: %v", err)
		}
	}
	for name, err := range map[string]error{
		"another secret":  standardwebhooks.Verify(standardwebhooks.NewSecret(), "e1", timestamp, signatures, body, now),
		"one byte off":    standardwebhooks.Verify(current, "e1", timestamp, signatures, []byte(`{"id":"e2"}`), now),
		"another id":      standardwebhooks.Verify(current, "e2", timestamp, signatures, body, now),
		"six minutes old": standardwebhooks.Verify(current, "e1", timestamp, signatures, body, now.Add(6*time.Minute)),
	} {
		if err == nil {
			t.Errorf("%s verified", name)
		}
	}
}
