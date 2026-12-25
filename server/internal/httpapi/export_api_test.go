package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/jackc/pgx/v5/pgxpool"
)

// helloSHA256 is the SHA-256 of the bytes "hello" (FIPS 180-4 test vector).
const helloSHA256 = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"

type exportFixture struct {
	api                        http.Handler
	pool                       *pgxpool.Pool
	storage                    attachments.Storage
	adminToken, agentToken     string
	workspaceID, attachmentID  string
	otherToken, otherWorkspace string
	inboundSecret              string
}

// newExportFixture seeds workspace A with 2 contacts, 3 conversations, 5 messages, 1 tag,
// 1 attachment holding "hello" and 1 time entry, and workspace B with data of its own.
func newExportFixture(t *testing.T) exportFixture {
	t.Helper()
	api, service, pool, storage := testAPIWithStorage(t)
	admin := createSession(t, api, service, "Export Acme", "admin@export-acme.example.com")
	inviteURL := func() string {
		_, url := createContractInvite(t, api, admin, "agent@export-acme.example.com", "agent")
		return url
	}()
	redeem := request(t, api, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, inviteURL)}, "", nil)
	var agent struct {
		Token string `json:"token"`
	}
	decode(t, redeem, &agent)

	contactA := create(t, api, admin, "/api/v1/contacts", map[string]any{"name": "Ann Export", "email": "ann@customer-a.example.com"})
	contactB := create(t, api, admin, "/api/v1/contacts", map[string]any{"name": "Bob Export", "email": "bob@customer-a.example.com"})
	var conversations []string
	for index, subject := range []string{"First", "Second", "Third"} {
		contact := contactA
		if index == 2 {
			contact = contactB
		}
		conversations = append(conversations, create(t, api, admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject}))
	}
	var firstMessage string
	for index, conversation := range []string{conversations[0], conversations[0], conversations[1], conversations[2], conversations[2]} {
		id := create(t, api, admin, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "note", "body": "note " + string(rune('A'+index))})
		if index == 0 {
			firstMessage = id
		}
	}
	tag := create(t, api, admin, "/api/v1/tags", map[string]any{"name": "vip"})
	if response := request(t, api, http.MethodPut, "/api/v1/conversations/"+conversations[0]+"/tags/"+tag, nil, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("tag conversation status=%d", response.Code)
	}
	create(t, api, admin, "/api/v1/saved-replies", map[string]any{"title": "Refund steps", "body": "Hi {{customer.name}}, we refunded you."})
	closing := create(t, api, admin, "/api/v1/saved-replies", map[string]any{"title": "Closing", "body": "Thanks."})
	if response := patchReply(t, api, admin, closing, map[string]any{"body": "Thanks a lot."}); response.Code != http.StatusOK {
		t.Fatalf("edit saved reply status=%d", response.Code)
	}
	trashed := create(t, api, admin, "/api/v1/saved-replies", map[string]any{"title": "Old macro", "body": "Retired text."})
	if response := request(t, api, http.MethodDelete, deletePath(t, api, admin, trashed), nil, admin, nil); response.Code != http.StatusNoContent {
		t.Fatalf("trash saved reply status=%d", response.Code)
	}
	// A request a token filed before agent requests were removed stays in the export, with the reply it
	// acted on and its snapshot.
	issueToken(t, api, admin, "Export drafter", "draft")
	if _, err := pool.Exec(context.Background(), `INSERT INTO agent_requests(workspace_id,token_id,token_label,token_scope,kind,method,route,path,summary,status,decided_at,reason,expires_at,saved_reply_id,saved_reply_before)
		SELECT s.workspace_id,s.id,s.label,'draft','action','DELETE','/api/v1/saved-replies/{id}','/api/v1/saved-replies/'||$1,'Delete the saved reply Closing','expired',now(),'removed',now(),
			$1::uuid,'{"title":"Closing","body":"Thanks a lot."}'::jsonb FROM sessions s WHERE s.label='Export drafter'`, closing); err != nil {
		t.Fatalf("seed an old request: %v", err)
	}
	workspace := workspaceID(t, api, admin)
	attachmentID := seedAttachment(t, pool, storage, admin, api, firstMessage, "hello.txt", "hello")
	seedImportDetails(t, pool, workspace, conversations[0], firstMessage)
	secret := connectEmail(t, api, admin, "support@export-acme.example.com")

	other := createSession(t, api, service, "Export Rival", "admin@export-rival.example.com")
	otherContact := create(t, api, other, "/api/v1/contacts", map[string]any{"name": "Bea Only", "email": "b-only@example.com"})
	otherConversation := create(t, api, other, "/api/v1/conversations", map[string]any{"contact_id": otherContact, "subject": "Rival secret plans"})
	otherMessage := create(t, api, other, "/api/v1/conversations/"+otherConversation+"/messages", map[string]any{"kind": "note", "body": "rival-only body"})
	seedAttachment(t, pool, storage, other, api, otherMessage, "rival.txt", "rival bytes")
	create(t, api, other, "/api/v1/saved-replies", map[string]any{"title": "Rival template", "body": "rival-only reply text"})
	create(t, api, other, "/api/v1/saved-views", map[string]any{"name": "rival-only view", "scope": "shared", "filters": map[string]any{}})
	create(t, api, agent.Token, "/api/v1/saved-views", map[string]any{"name": "Agent urgent", "scope": "personal", "filters": map[string]any{"priority": []string{"urgent"}}})
	retired := create(t, api, admin, "/api/v1/saved-views", map[string]any{"name": "Retired view", "scope": "shared", "filters": map[string]any{}})
	request(t, api, http.MethodDelete, "/api/v1/saved-views/"+retired, nil, admin, nil)
	create(t, api, admin, "/api/v1/saved-views", map[string]any{"name": "Draft articles", "area": "kb", "scope": "shared", "filters": map[string]any{"status": "draft"}})
	return exportFixture{api: api, pool: pool, storage: storage, adminToken: admin, agentToken: agent.Token,
		workspaceID: workspace, attachmentID: attachmentID, otherToken: other, otherWorkspace: workspaceID(t, api, other), inboundSecret: secret}
}

func unzip(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("response is not a valid zip: %v", err)
	}
	entries := map[string][]byte{}
	for _, file := range reader.File {
		handle, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(handle)
		handle.Close()
		if err != nil {
			t.Fatalf("read %s: %v", file.Name, err)
		}
		entries[file.Name] = content
	}
	return entries
}

func ndjsonLines(t *testing.T, content []byte) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(content), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatalf("bad NDJSON line %q: %v", line, err)
		}
		lines = append(lines, record)
	}
	return lines
}

func TestExportStreamsTheWholeWorkspaceAsZip(t *testing.T) {
	f := newExportFixture(t)
	response := request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.adminToken, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); got != "application/zip" {
		t.Fatalf("Content-Type=%q", got)
	}
	if got := response.Header().Get("Content-Disposition"); !regexp.MustCompile(`^attachment; filename="colliedesk-export-acme-\d{8}T\d{6}Z\.zip"$`).MatchString(got) {
		t.Fatalf("Content-Disposition=%q", got)
	}
	entries := unzip(t, response.Body.Bytes())
	defer func() {
		// Saved views come along, every person's and the trash too; an admin downloads the whole record.
		views := ndjsonLines(t, entries["saved-views.ndjson"])
		if len(views) != 3 {
			t.Fatalf("saved-views.ndjson has %d lines, want the personal, the trashed shared and the knowledge base view", len(views))
		}
		for _, line := range views {
			if line["name"] == "Draft articles" {
				if line["area"] != "kb" || fmt.Sprint(line["filters"]) != "map[status:draft]" {
					t.Errorf("knowledge base view record = %v", line)
				}
				continue
			}
			if line["area"] != "inbox" {
				t.Errorf("inbox view record = %v, want area inbox", line)
			}
			if line["scope"] == "personal" && (line["owner_agent_id"] == nil || fmt.Sprint(line["filters"]) != "map[priority:[urgent]]" || line["deleted_at"] != nil) {
				t.Errorf("personal view record = %v", line)
			}
			if line["scope"] == "shared" && (line["owner_agent_id"] != nil || line["deleted_at"] == nil) {
				t.Errorf("trashed shared view record = %v", line)
			}
		}
		for _, conversation := range ndjsonLines(t, entries["conversations.ndjson"]) {
			if conversation["channel"] != "agent" {
				t.Errorf("conversation channel = %v, want agent", conversation["channel"])
			}
		}
	}()

	var manifest struct {
		Format    string         `json:"format"`
		Version   int            `json:"version"`
		Workspace map[string]any `json:"workspace"`
		Counts    map[string]int `json:"counts"`
		Files     []struct {
			Path   string `json:"path"`
			Size   int64  `json:"size"`
			SHA256 string `json:"sha256"`
		} `json:"files"`
	}
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil {
		t.Fatalf("manifest.json: %v", err)
	}
	if manifest.Format != "colliedesk-export" || manifest.Version != 1 || manifest.Workspace["slug"] != "export-acme" {
		t.Fatalf("manifest header = %+v", manifest)
	}
	for key, want := range map[string]int{"contacts": 2, "conversations": 3, "messages": 5, "tags": 1, "saved_replies": 3, "saved_reply_versions": 5, "attachments": 1, "agents": 2, "time_entries": 1} {
		if manifest.Counts[key] != want {
			t.Errorf("counts[%s]=%d, want %d", key, manifest.Counts[key], want)
		}
	}
	path := "attachments/" + f.attachmentID + "/hello.txt"
	if len(manifest.Files) != 1 || manifest.Files[0].Path != path || manifest.Files[0].SHA256 != helloSHA256 || manifest.Files[0].Size != 5 {
		t.Fatalf("manifest files = %+v", manifest.Files)
	}
	if string(entries[path]) != "hello" {
		t.Fatalf("attachment bytes = %q", entries[path])
	}

	if got := len(ndjsonLines(t, entries["contacts.ndjson"])); got != 2 {
		t.Errorf("contacts.ndjson has %d lines", got)
	}
	if got := len(ndjsonLines(t, entries["tags.ndjson"])); got != 1 {
		t.Errorf("tags.ndjson has %d lines", got)
	}
	replies := ndjsonLines(t, entries["saved-replies.ndjson"])
	if len(replies) != 3 {
		t.Fatalf("saved-replies.ndjson has %d lines, want the 2 replies and the one in the trash", len(replies))
	}
	for _, line := range replies {
		if line["title"] == "Refund steps" && (line["body"] != "Hi {{customer.name}}, we refunded you." || line["created_at"] == nil || line["updated_at"] == nil || line["id"] == nil || line["deleted_at"] != nil || len(line) != 9 || line["actions"] == nil) {
			t.Errorf("saved reply record = %v", line)
		}
		if line["title"] == "Old macro" && (line["deleted_at"] == nil || line["deleted_by_agent_id"] == nil || line["body"] != "Retired text.") {
			t.Errorf("trashed saved reply record = %v, want deleted_at and who deleted it", line)
		}
	}
	versions := ndjsonLines(t, entries["saved-reply-versions.ndjson"])
	kinds := map[string]int{}
	for _, line := range versions {
		kinds[line["kind"].(string)]++
		if line["saved_reply_id"] == nil || line["version"] == nil || line["title"] == nil || line["body"] == nil || line["created_at"] == nil {
			t.Errorf("saved reply version record = %v", line)
		}
		if strings.Contains(line["body"].(string), "rival-only") {
			t.Errorf("another workspace's saved reply history leaked: %v", line)
		}
	}
	proposals := 0
	for _, line := range ndjsonLines(t, entries["agent-requests.ndjson"]) {
		if line["route"] != "/api/v1/saved-replies/{id}" {
			continue
		}
		proposals++
		before, _ := line["saved_reply_before"].(map[string]any)
		if line["saved_reply_id"] == nil || before == nil || before["title"] != "Closing" || before["body"] != "Thanks a lot." {
			t.Errorf("saved reply request record = %v, want the reply it acts on and its snapshot", line)
		}
	}
	if proposals != 1 {
		t.Errorf("agent-requests.ndjson has %d saved reply requests, want 1", proposals)
	}
	if len(versions) != 5 || kinds["create"] != 3 || kinds["edit"] != 1 || kinds["delete"] != 1 {
		t.Fatalf("saved-reply-versions.ndjson = %d lines %v, want 3 create, 1 edit, 1 delete", len(versions), kinds)
	}
	if got := len(ndjsonLines(t, entries["agents.ndjson"])); got != 2 {
		t.Errorf("agents.ndjson has %d lines", got)
	}
	conversations := ndjsonLines(t, entries["conversations.ndjson"])
	if len(conversations) != 3 {
		t.Fatalf("conversations.ndjson has %d lines", len(conversations))
	}
	messages, tagged, timeEntries, withAttachment := 0, 0, 0, 0
	for _, conversation := range conversations {
		list := conversation["messages"].([]any)
		messages += len(list)
		if ids := conversation["tag_ids"].([]any); len(ids) == 1 {
			tagged++
		}
		timeEntries += len(conversation["time_entries"].([]any))
		for _, item := range list {
			if files := item.(map[string]any)["attachments"].([]any); len(files) == 1 {
				withAttachment++
				if files[0].(map[string]any)["path"] != path {
					t.Errorf("attachment metadata path = %v", files[0])
				}
			}
		}
	}
	if messages != 5 || tagged != 1 || timeEntries != 1 || withAttachment != 1 {
		t.Fatalf("messages=%d tagged=%d timeEntries=%d withAttachment=%d", messages, tagged, timeEntries, withAttachment)
	}
}

func TestExportNeverContainsAnotherWorkspace(t *testing.T) {
	f := newExportFixture(t)
	response := request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.adminToken, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d", response.Code)
	}
	var all bytes.Buffer
	for name, content := range unzip(t, response.Body.Bytes()) {
		all.WriteString(name + "\n")
		all.Write(content)
	}
	for _, foreign := range []string{"b-only@example.com", "Bea Only", "Rival secret plans", "rival-only body", "rival.txt", "rival bytes", "Rival template", "rival-only reply text", "rival-only view", f.otherWorkspace, "export-rival", "admin@export-rival.example.com"} {
		if strings.Contains(all.String(), foreign) {
			t.Errorf("workspace A export contains %q of workspace B", foreign)
		}
	}
	reverse := request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.otherToken, nil)
	if reverse.Code != http.StatusOK {
		t.Fatalf("workspace B status=%d", reverse.Code)
	}
	entries := unzip(t, reverse.Body.Bytes())
	if got := len(ndjsonLines(t, entries["conversations.ndjson"])); got != 1 {
		t.Fatalf("workspace B export has %d conversations, want 1", got)
	}
	if bytes.Contains(entries["contacts.ndjson"], []byte("customer-a.example.com")) {
		t.Fatal("workspace B export contains a contact of workspace A")
	}
}

func TestExportOmitsSecrets(t *testing.T) {
	f := newExportFixture(t)
	response := request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.adminToken, nil)
	var all bytes.Buffer
	for _, content := range unzip(t, response.Body.Bytes()) {
		all.Write(content)
	}
	for label, secret := range map[string]string{"session token": f.adminToken, "agent session token": f.agentToken, "inbound secret": f.inboundSecret} {
		if secret == "" || strings.Contains(all.String(), secret) {
			t.Errorf("export contains the %s (or it was empty)", label)
		}
	}
	for _, column := range []string{"token_hash", "secret_hash", "email_reply_token", "storage_key"} {
		if strings.Contains(all.String(), column) {
			t.Errorf("export mentions internal column %q", column)
		}
	}
}

func TestExportIsAdminOnly(t *testing.T) {
	f := newExportFixture(t)
	if got := request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.agentToken, nil).Code; got != http.StatusForbidden {
		t.Errorf("agent status=%d, want 403", got)
	}
	if got := request(t, f.api, http.MethodGet, "/api/v1/export", nil, "", nil).Code; got != http.StatusUnauthorized {
		t.Errorf("anonymous status=%d, want 401", got)
	}
	if slices.Contains(auth.AgentRolePermissions(), auth.PermWorkspaceExport) || httpapi.RouteAccessTable()["GET /api/v1/export"].Permission != auth.PermWorkspaceExport {
		t.Error("the export needs workspace:export, which the Agent role does not start with")
	}
}

func TestExportWorksWhenBillingIsConfigured(t *testing.T) {
	fakePolar := newFakePolarAPI(t)
	api, service, _, _ := testAPIWithConfig(t, func(config *httpapi.Config) { config.Billing = fakePolar.config() })
	admin := createSession(t, api, service, "Export Billed", "admin@export-billed.example.com")
	response := request(t, api, http.MethodGet, "/api/v1/export", nil, admin, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if unzip(t, response.Body.Bytes())["manifest.json"] == nil {
		t.Fatal("no manifest in an empty workspace export")
	}
}

func TestSecondExportOfTheSameWorkspaceIsRefusedWhileOneRuns(t *testing.T) {
	f := newExportFixture(t)
	conn, err := f.pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(context.Background(), `SELECT pg_advisory_lock(hashtextextended($1,0))`, "export:"+f.workspaceID); err != nil {
		t.Fatal(err)
	}
	response := request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.adminToken, nil)
	if response.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s, want 409", response.Code, response.Body.String())
	}
	if got := request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.otherToken, nil).Code; got != http.StatusOK {
		t.Fatalf("another workspace's export status=%d, want 200", got)
	}
	if _, err := conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1,0))`, "export:"+f.workspaceID); err != nil {
		t.Fatal(err)
	}
	if got := request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.adminToken, nil).Code; got != http.StatusOK {
		t.Fatalf("export after release status=%d, want 200", got)
	}
}

func TestLostAttachmentFileAbortsTheStreamInsteadOfSucceeding(t *testing.T) {
	f := newExportFixture(t)
	var key string
	if err := f.pool.QueryRow(context.Background(), `SELECT storage_key FROM attachments WHERE id=$1`, f.attachmentID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if err := f.storage.Delete(context.Background(), key); err != nil {
		t.Fatal(err)
	}
	var aborted any
	func() {
		defer func() { aborted = recover() }()
		request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.adminToken, nil)
	}()
	if aborted != http.ErrAbortHandler {
		t.Fatalf("handler ended with %v, want the connection to be aborted", aborted)
	}
}

func TestLockedWorkspaceAdminCanStillExport(t *testing.T) {
	f := newLimitsFixture(t, true)
	f.conversationA(t)
	f.clock.set(trialEnd)
	read := request(t, f.api, http.MethodGet, "/api/v1/conversations", nil, f.adminA, nil)
	wantLocked(t, &responseView{Code: read.Code, Body: read.Body.String()}, "a normal read of the locked workspace")
	response := request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.adminA, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("export of a locked workspace: status=%d body=%s, want 200", response.Code, response.Body.String())
	}
	var manifest struct {
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal(unzip(t, response.Body.Bytes())["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Counts["conversations"] != 1 || manifest.Counts["messages"] != 1 {
		t.Fatalf("counts = %v, want the one received conversation with its message", manifest.Counts)
	}
}

// A reply draft a token wrote keeps, in the export, that it was written and not generated, and whom it
// copies: nothing of a draft is lost.
func TestExportKeepsWhetherADraftWasWrittenAndItsCopies(t *testing.T) {
	f := newExportFixture(t)
	ctx := context.Background()
	var conversationID string
	if err := f.pool.QueryRow(ctx, `SELECT id::text FROM conversations WHERE workspace_id=$1 ORDER BY created_at LIMIT 1`, f.workspaceID).Scan(&conversationID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO ai_drafts(workspace_id,conversation_id,status,source,text,cc,ready_at) VALUES($1,$2,'ready','written','Written by a token',ARRAY['copy@example.com'],now())`,
		f.workspaceID, conversationID); err != nil {
		t.Fatal(err)
	}
	response := request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.adminToken, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var found bool
	for _, line := range ndjsonLines(t, unzip(t, response.Body.Bytes())["ai-drafts.ndjson"]) {
		if line["text"] != "Written by a token" {
			continue
		}
		found = true
		if line["source"] != "written" || fmt.Sprint(line["cc"]) != "[copy@example.com]" {
			t.Fatalf("exported draft = %v, want source written and cc [copy@example.com]", line)
		}
	}
	if !found {
		t.Fatal("the written draft is not in ai-drafts.ndjson")
	}
}
