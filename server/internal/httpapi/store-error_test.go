package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestStoreErrorTellsClientsToRetryAfterADeadlockOrSerializationFailure(t *testing.T) {
	for name, code := range map[string]string{"deadlock": "40P01", "serialization failure": "40001"} {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			writeStoreError(recorder, fmt.Errorf("bulk update conversations: %w", &pgconn.PgError{Code: code}))
			if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "try again") {
				t.Fatalf("status=%d body=%s, want 409 asking to try again", recorder.Code, recorder.Body.String())
			}
		})
	}
}

// #796: a request whose client left mid-read fails its store call with context.Canceled, which falls through
// to the generic 400. The access log says so (WithRequestID logs it as 499 client_closed); this pins the cause.
func TestAStoreCallTheClientAbandonedAnswersTheGeneric400(t *testing.T) {
	recorder := httptest.NewRecorder()
	writeKBError(recorder, fmt.Errorf("list knowledge gaps: %w", context.Canceled))
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), `"invalid_request"`) {
		t.Fatalf("status=%d body=%s, want the generic 400 invalid_request", recorder.Code, recorder.Body.String())
	}
}
