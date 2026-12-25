package httpapi_test

import (
	"net/http"
	"regexp"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// mailingConfig is a server that sends its own email (SMTP and MAIL_FROM_DOMAIN): the request form needs it.
func mailingConfig(config *httpapi.Config) { config.Email.MailFromDomain = "mail.requests.example" }

type requestFormSetting struct {
	ID          string `json:"id"`
	Primary     bool   `json:"primary"`
	RequestForm bool   `json:"request_form"`
}

type pendingRequests struct {
	Count    int `json:"count"`
	Requests []struct {
		Email     string `json:"email"`
		Subject   string `json:"subject"`
		FileCount int    `json:"file_count"`
	} `json:"requests"`
}

// The request form is turned on and off on a help center (PUT /help-center for the primary, PATCH
// /help-centers/{id} for any), as its request channel, which Settings → Channels shows and turns off too.
// It is a way for anyone to write in, so it needs channels:update besides help_center:update, and it needs
// a server that sends email: without, 409 request_form_needs_email and nothing changes.
func TestTheRequestFormIsTheHelpCentersRequestChannel(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, mailingConfig)
	admin := createSession(t, api, service, "Requests Alpha", "admin@requests-alpha.example.com")
	workspace := workspaceID(t, api, admin)
	enableHelpCenter(t, api, admin, "Alpha help", true)
	var primary requestFormSetting
	kbCall(t, api, http.MethodGet, "/api/v1/help-center", nil, admin, http.StatusOK, &primary)
	if primary.RequestForm {
		t.Fatal("a new help center takes requests")
	}
	var list struct {
		HelpCenters []requestFormSetting `json:"help_centers"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/help-centers", nil, admin, http.StatusOK, &list)
	primaryID := list.HelpCenters[0].ID
	version := queryString(t, pool, `SELECT content_version::text FROM help_centers WHERE workspace_id=$1 AND primary_help_center`, workspace)

	settings := issueCustomToken(t, api, admin, "Help center only", auth.PermHelpCenterRead, auth.PermHelpCenterUpdate).Token
	refused(t, api, http.MethodPatch, "/api/v1/help-centers/"+primaryID, map[string]any{"request_form": true}, settings, auth.PermChannelsUpdate)
	refused(t, api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Alpha help", "locale": "en", "request_form": true}, settings, auth.PermChannelsUpdate)

	var on requestFormSetting
	kbCall(t, api, http.MethodPatch, "/api/v1/help-centers/"+primaryID, map[string]any{"request_form": true}, admin, http.StatusOK, &on)
	if !on.RequestForm {
		t.Fatal("PATCH request_form true answers it off")
	}
	if got := queryString(t, pool, `SELECT content_version::text FROM help_centers WHERE workspace_id=$1 AND primary_help_center`, workspace); got == version {
		t.Fatal("turning requests on left content_version as it was: cached pages keep no Submit a request link")
	}
	channel := queryString(t, pool, `SELECT id::text FROM channels WHERE workspace_id=$1 AND type='help_center_request' AND help_center_id=$2 AND enabled`, workspace, primaryID)
	// A second save is idempotent: still one channel.
	kbCall(t, api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Alpha help", "locale": "en", "request_form": true}, admin, http.StatusOK, &primary)
	if !primary.RequestForm || queryString(t, pool, `SELECT count(*)::text FROM channels WHERE workspace_id=$1 AND type='help_center_request'`, workspace) != "1" {
		t.Fatalf("after saving it on twice: request_form=%v, channels %s; want on and one", primary.RequestForm,
			queryString(t, pool, `SELECT count(*)::text FROM channels WHERE workspace_id=$1 AND type='help_center_request'`, workspace))
	}

	// Settings → Channels turns the same switch off, and the help center says so.
	kbCall(t, api, http.MethodPatch, "/api/v1/channels/"+channel, map[string]any{"enabled": false}, admin, http.StatusOK, nil)
	kbCall(t, api, http.MethodGet, "/api/v1/help-centers/"+primaryID, nil, admin, http.StatusOK, &on)
	if on.RequestForm {
		t.Fatal("the request channel is off, yet the help center says it takes requests")
	}
	// It cannot be added another way, nor moved to another help center.
	if response := request(t, api, http.MethodPost, "/api/v1/channels", map[string]any{"type": "help_center_request"}, admin, nil); response.Code != http.StatusBadRequest &&
		response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("POST /channels help_center_request: %d %s, want refused", response.Code, response.Body.String())
	}
	var other requestFormSetting
	kbCall(t, api, http.MethodPost, "/api/v1/help-centers", map[string]any{"name": "Hardware", "handle": "hardware", "locale": "en", "enabled": true}, admin, http.StatusCreated, &other)
	if response := request(t, api, http.MethodPatch, "/api/v1/channels/"+channel, map[string]any{"help_center_id": other.ID}, admin, nil); response.Code < 400 {
		t.Fatalf("moving the request channel: %d %s, want refused", response.Code, response.Body.String())
	}
	// Another help center gets a channel of its own; deleting that help center removes it, never refused.
	kbCall(t, api, http.MethodPatch, "/api/v1/help-centers/"+other.ID, map[string]any{"request_form": true}, admin, http.StatusOK, &other)
	if !other.RequestForm {
		t.Fatal("the second help center does not take requests")
	}
	kbCall(t, api, http.MethodDelete, "/api/v1/help-centers/"+other.ID, nil, admin, http.StatusNoContent, nil)
	if got := queryString(t, pool, `SELECT count(*)::text FROM channels WHERE workspace_id=$1 AND type='help_center_request' AND deleted_at IS NULL`, workspace); got != "1" {
		t.Fatalf("live request channels after deleting the help center = %s, want 1 (the primary's)", got)
	}
}

func TestTheRequestFormNeedsAServerThatSendsEmail(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, nil)
	admin := createSession(t, api, service, "Requests Bravo", "admin@requests-bravo.example.com")
	enableHelpCenter(t, api, admin, "Bravo help", true)
	response := request(t, api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Bravo help", "locale": "en", "request_form": true}, admin, nil)
	if response.Code != http.StatusConflict || errorCode(t, response) != "request_form_needs_email" {
		t.Fatalf("turning requests on without email: %d %s, want 409 request_form_needs_email", response.Code, response.Body.String())
	}
	if got := queryString(t, pool, `SELECT count(*)::text FROM channels WHERE workspace_id=$1 AND type='help_center_request'`, workspaceID(t, api, admin)); got != "0" {
		t.Fatalf("request channels = %s, want none", got)
	}
	// Turning it off needs no email.
	kbCall(t, api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Bravo help", "locale": "en", "request_form": false}, admin, http.StatusOK, nil)
}

// The requests waiting for their confirmation are listed to the team of their own help center only: a
// help center of another workspace is 404, and the addresses need contacts:read.
func TestPendingRequestsStayInTheirHelpCenterAndWorkspace(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, mailingConfig)
	adminA := createSession(t, api, service, "Requests Charlie", "admin@requests-charlie.example.com")
	adminB := createSession(t, api, service, "Requests Delta", "admin@requests-delta.example.com")
	workspaceA := workspaceID(t, api, adminA)
	var listA, listB struct {
		HelpCenters []requestFormSetting `json:"help_centers"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/help-centers", nil, adminA, http.StatusOK, &listA)
	kbCall(t, api, http.MethodGet, "/api/v1/help-centers", nil, adminB, http.StatusOK, &listB)
	centerA, centerB := listA.HelpCenters[0].ID, listB.HelpCenters[0].ID
	kbCall(t, api, http.MethodPatch, "/api/v1/help-centers/"+centerA, map[string]any{"request_form": true}, adminA, http.StatusOK, nil)
	channel := queryString(t, pool, `SELECT id::text FROM channels WHERE workspace_id=$1 AND type='help_center_request'`, workspaceA)
	queryString(t, pool, `INSERT INTO help_center_requests(workspace_id,help_center_id,channel_id,email,subject,description,dedupe_hash,locale,page_address,site_title,expires_at)
		VALUES($1,$2,$3,'hana@kumo.example.com','Invoice is wrong','The total counts my seat twice.',sha256('a'),'en','https://example.com/help','Charlie help',now()+interval '7 days')
		RETURNING id::text`, workspaceA, centerA, channel)

	var pending pendingRequests
	kbCall(t, api, http.MethodGet, "/api/v1/help-centers/"+centerA+"/pending-requests", nil, adminA, http.StatusOK, &pending)
	if pending.Count != 1 || len(pending.Requests) != 1 || pending.Requests[0].Email != "hana@kumo.example.com" || pending.Requests[0].Subject != "Invoice is wrong" {
		t.Fatalf("pending = %+v, want hana's request", pending)
	}
	// Times are UTC (AGENTS.md): the web app formats them in the agent's timezone.
	raw := request(t, api, http.MethodGet, "/api/v1/help-centers/"+centerA+"/pending-requests", nil, adminA, nil).Body.String()
	if !regexp.MustCompile(`"created_at":"[^"]+Z","expires_at":"[^"]+Z"`).MatchString(raw) {
		t.Fatalf("pending times are not UTC: %s", raw)
	}
	if response := request(t, api, http.MethodGet, "/api/v1/help-centers/"+centerA+"/pending-requests", nil, adminB, nil); response.Code != http.StatusNotFound {
		t.Fatalf("another workspace's help center: %d %s, want 404", response.Code, response.Body.String())
	}
	kbCall(t, api, http.MethodGet, "/api/v1/help-centers/"+centerB+"/pending-requests", nil, adminB, http.StatusOK, &pending)
	if pending.Count != 0 || len(pending.Requests) != 0 {
		t.Fatalf("workspace B sees pending = %+v, want none", pending)
	}
	readOnly := issueCustomToken(t, api, adminA, "Help center read", auth.PermHelpCenterRead).Token
	refused(t, api, http.MethodGet, "/api/v1/help-centers/"+centerA+"/pending-requests", nil, readOnly, auth.PermContactsRead)
}
