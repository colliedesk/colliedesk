package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// maxRESTResponse bounds what one in-process call may buffer.
const maxRESTResponse = 16 << 20

// errTooLarge is an answer longer than maxRESTResponse.
var errTooLarge = errors.New("response too large")

// errEnough stops a download once the tool has the bytes it needs; the handler stops streaming.
var errEnough = errors.New("the MCP tool read enough of the body")

// restClient serves requests through the REST API handler without a network hop.
type restClient struct{ api http.Handler }

// restError is a non-2xx answer of the REST API.
type restError struct {
	Status     int
	Code       string
	Message    string
	RetryAfter string
	// Fields names what is wrong with each bad input of a 422, keyed by field.
	Fields map[string]string
	// MissingPermissions is what the caller lacks (permission_missing, role_exceeds_yours,
	// member_outranks_you); MissingFrom says whether the token or its person lacks it, and Ask names
	// who can change roles when the person lacks it.
	MissingPermissions []string
	MissingFrom        string
	Ask                []string
	// ImportID is the import that keeps a conversation in sync with Freshdesk (synced_from_freshdesk).
	ImportID string
	// Where is the place in the web app where a person does what a token may not (person_only).
	Where string
	// Body is the whole answer, for a tool that reads more of a refusal than its error (a backtest's
	// new estimate).
	Body json.RawMessage
}

func (e *restError) Error() string {
	return fmt.Sprintf("REST %d %s: %s", e.Status, e.Code, e.Message)
}

// do calls the REST API with the caller's bearer token and decodes a 2xx JSON answer into into
// (which may be nil). An operator call Colliedesk filed as an operator request (202 with a
// request_id) comes back as an *agentRequested; any other failure as a *restError.
func (r *restClient) do(ctx context.Context, token, method, path string, query url.Values, body, into any) error {
	target := path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request body: %w", err)
		}
		payload = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := &recorder{header: http.Header{}}
	r.api.ServeHTTP(recorder, request)
	if recorder.overflow {
		return errTooLarge
	}
	if recorder.status == http.StatusAccepted {
		var filed agentRequested
		if json.Unmarshal(recorder.body.Bytes(), &filed) == nil && filed.RequestID != "" {
			return &filed
		}
	}
	if recorder.status < 200 || recorder.status > 299 {
		return parseRESTError(recorder)
	}
	if into == nil || recorder.body.Len() == 0 {
		return nil
	}
	if err := json.Unmarshal(recorder.body.Bytes(), into); err != nil {
		return fmt.Errorf("decode %s %s answer: %w", method, path, err)
	}
	return nil
}

// upload posts raw bytes of contentType as the caller and decodes a 2xx JSON answer into into. A non-2xx
// answer comes back as a *restError.
func (r *restClient) upload(ctx context.Context, token, path, contentType string, data []byte, into any) error {
	return r.sendBytes(ctx, token, http.MethodPost, path, contentType, nil, data, into)
}

// sendBytes is upload with any method and extra headers, such as the Content-Range of a part.
func (r *restClient) sendBytes(ctx context.Context, token, method, path, contentType string, headers map[string]string, data []byte, into any) error {
	request, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", contentType)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := &recorder{header: http.Header{}}
	r.api.ServeHTTP(recorder, request)
	if recorder.status < 200 || recorder.status > 299 {
		return parseRESTError(recorder)
	}
	if err := json.Unmarshal(recorder.body.Bytes(), into); err != nil {
		return fmt.Errorf("decode %s %s answer: %w", method, path, err)
	}
	return nil
}

// download fetches path as the caller and returns the headers and at most limit bytes of a 2xx body,
// so a large file is never buffered whole. Any other status comes back as a *restError.
func (r *restClient) download(ctx context.Context, token, path string, limit int) (http.Header, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("build request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := &recorder{header: http.Header{}, limit: limit}
	if aborted := serveUntilAborted(r.api, recorder, request); aborted && !recorder.full {
		return nil, nil, &toolError{"Colliedesk stopped sending the file before its end, so it is incomplete and is not returned. Try again; if it keeps failing, tell a workspace admin."}
	}
	if recorder.status < 200 || recorder.status > 299 {
		return nil, nil, parseRESTError(recorder)
	}
	return recorder.header, recorder.body.Bytes(), nil
}

// serveUntilAborted serves request and reports whether the handler aborted its response
// (http.ErrAbortHandler), which a handler does when a file breaks off after it started.
func serveUntilAborted(api http.Handler, recorder *recorder, request *http.Request) (aborted bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if recovered != http.ErrAbortHandler {
				panic(recovered)
			}
			aborted = true
		}
	}()
	api.ServeHTTP(recorder, request)
	return false
}

// agentRequested is an operator call Colliedesk did not run: it was filed as an operator request an
// operator approves in the operator console. Nothing changed yet. Workspace calls are never filed.
type agentRequested struct {
	RequestID string `json:"request_id"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	Summary   string `json:"summary"`
	ExpiresAt string `json:"expires_at"`
}

func (e *agentRequested) Error() string { return "filed as agent request " + e.RequestID }

func parseRESTError(r *recorder) *restError {
	failure := &restError{Status: r.status, RetryAfter: r.header.Get("Retry-After"), Body: json.RawMessage(bytes.Clone(r.body.Bytes()))}
	var envelope struct {
		Error struct {
			Code               string            `json:"code"`
			Message            string            `json:"message"`
			Fields             map[string]string `json:"fields"`
			MissingPermissions []string          `json:"missing_permissions"`
			MissingFrom        string            `json:"missing_from"`
			Ask                []string          `json:"ask"`
			Where              string            `json:"where"`
			ImportID           string            `json:"import_id"`
		} `json:"error"`
	}
	if json.Unmarshal(r.body.Bytes(), &envelope) == nil {
		e := envelope.Error
		failure.Code, failure.Message, failure.Fields = e.Code, strings.TrimSpace(e.Message), e.Fields
		failure.MissingPermissions, failure.MissingFrom, failure.Ask, failure.Where = e.MissingPermissions, e.MissingFrom, e.Ask, e.Where
		failure.ImportID = e.ImportID
	}
	return failure
}

// recorder is the smallest http.ResponseWriter that keeps what a handler wrote.
type recorder struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	overflow bool
	// limit, when above zero, keeps only the first limit bytes and then stops the handler with errEnough;
	// full says it did.
	limit int
	full  bool
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *recorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if r.limit > 0 && r.body.Len()+len(data) > r.limit {
		room := r.limit - r.body.Len()
		r.body.Write(data[:room])
		r.full = true
		return room, errEnough
	}
	if r.body.Len()+len(data) > maxRESTResponse {
		r.overflow = true
		return 0, errTooLarge
	}
	return r.body.Write(data)
}
