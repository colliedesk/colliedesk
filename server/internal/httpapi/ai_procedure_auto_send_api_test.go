package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
)

// A draft written under a procedure is never sent by AI and never opens an article's gate (#825).

// procedure writes a procedure in workspace A.
func (d draftDesk) procedure(t *testing.T, name string) ai.Procedure {
	t.Helper()
	var procedure ai.Procedure
	decode(t, request(t, d.api, http.MethodPost, "/api/v1/ai/procedures", procedureBody(name), d.adminA, nil), &procedure)
	return procedure
}

// liveProcedure writes a procedure in workspace A and makes it live.
func (d draftDesk) liveProcedure(t *testing.T) ai.Procedure {
	t.Helper()
	procedure := d.procedure(t, "Printer jams")
	kbCall(t, d.api, http.MethodPatch, "/api/v1/ai/procedures/"+procedure.ID, map[string]any{"updated_at": procedure.UpdatedAt, "live": true}, d.adminA, http.StatusOK, &procedure)
	return procedure
}

func pickReply(id string) aiprovider.FakeReply {
	answer, _ := json.Marshal(map[string]any{"procedure": id})
	return aiprovider.FakeReply{Response: aiprovider.Response{Stop: aiprovider.StopDone, Text: string(answer), JSON: string(answer), Model: "claude-sonnet-5-5"}}
}

func (d draftDesk) set(t *testing.T, draftID, assignments string) {
	t.Helper()
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_drafts SET `+assignments+` WHERE id=$1`, draftID); err != nil {
		t.Fatal(err)
	}
}

func TestADraftUnderAProcedureIsNeverSentByItself(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	d.liveProcedure(t)

	for name, c := range map[string]struct {
		pick     aiprovider.FakeReply
		excluded string
	}{
		"picked": {pickReply("p1"), "procedure"},
		"failed": {pickReply("p9"), "procedure_pick_failed"},
	} {
		d.fake.Script(c.pick)
		conversation, draft := d.heldDraft(t)
		if row := d.autoSendOf(t, draft.ID); row.At != nil {
			t.Fatalf("%s: the draft waits to be sent: %+v", name, row)
		}
		if got := d.shadowOf(t, draft.ID); got.Would == nil || *got.Would || got.Excluded == nil || *got.Excluded != c.excluded {
			t.Fatalf("%s: excluded = %v", name, got.Excluded)
		}
		d.sendDue(t)
		if sent := outgoing(t, d, conversation); sent != "0" {
			t.Fatalf("%s: %s replies went out", name, sent)
		}
	}

	// The check when the hold ends says the same, whatever put the draft on hold.
	for assignments, reason := range map[string]string{
		"procedure_version=1,procedure_name='Printer jams'": "procedure",
		"procedure_pick='failed'":                           "procedure_pick_failed",
	} {
		d.fake.Script(pickReply("none"))
		conversation, draft := d.heldDraft(t)
		if row := d.autoSendOf(t, draft.ID); row.At == nil {
			t.Fatal("a conversation no procedure fits is sent as before")
		}
		d.set(t, draft.ID, assignments)
		d.dueNow(t, draft.ID)
		d.sendDue(t)
		row := d.autoSendOf(t, draft.ID)
		if sent := outgoing(t, d, conversation); sent != "0" || row.Reason == nil || *row.Reason != reason {
			t.Fatalf("%s: %s sent, row %+v", assignments, sent, row)
		}
	}

	d.fake.Script(pickReply("none"))
	conversation, draft := d.heldDraft(t)
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	if sent := outgoing(t, d, conversation); sent != "1" {
		t.Fatalf("%s replies went out for a conversation no procedure fits", sent)
	}
}

func TestDraftsUnderAProcedureNeverOpenAnArticlesGate(t *testing.T) {
	for _, assignments := range []string{"procedure_version=1", "procedure_pick='failed'"} {
		d := newDraftDesk(t)
		d.openGate(t)
		if _, err := d.pool.Exec(context.Background(), `UPDATE ai_drafts SET `+assignments+` WHERE workspace_id=$1`, d.workspaceA); err != nil {
			t.Fatal(err)
		}
		response := request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": d.providerID(t, d.adminA),
			"enabled": true, "default_level": "auto", "confirm_auto_send": true}, d.adminA, nil)
		wantResponse(t, response, http.StatusConflict, "gate_closed")
	}
}
