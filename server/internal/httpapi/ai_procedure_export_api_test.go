package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
)

// The export holds every procedure, also one in the trash, every version of it, and on each draft the
// procedure it followed; never another workspace's.
func TestTheExportCarriesProceduresAndWhatEachDraftFollowed(t *testing.T) {
	d := newDraftDesk(t)
	procedure := d.liveProcedure(t)
	kbCall(t, d.api, http.MethodPatch, "/api/v1/ai/procedures/"+procedure.ID, map[string]any{"updated_at": procedure.UpdatedAt, "steps": "Second steps."}, d.adminA,
		http.StatusOK, &procedure)
	trashed := d.procedure(t, "Old shipping steps")
	request(t, d.api, http.MethodDelete, "/api/v1/ai/procedures/"+trashed.ID, map[string]any{"updated_at": trashed.UpdatedAt}, d.adminA, nil)
	var theirs ai.Procedure
	decode(t, request(t, d.api, http.MethodPost, "/api/v1/ai/procedures", procedureBody("PROCEDURE-OF-B"), d.adminB, nil), &theirs)

	answer, _ := json.Marshal(map[string]any{"reply_text": "We will.", "source_ids": []string{}, "missing_info": "", "reply_needed": true,
		"handoff_reason": "They want their money back."})
	d.fake.Script(pickReply("p1"), aiprovider.FakeReply{Response: aiprovider.Response{Stop: aiprovider.StopDone, Text: string(answer), JSON: string(answer),
		Model: "claude-sonnet-5-5"}})
	d.ask(t, d.adminA, d.conversationA, "")
	d.run(t)

	exported := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.adminA, nil)
	if exported.Code != http.StatusOK {
		t.Fatalf("export: %d %s", exported.Code, exported.Body.String())
	}
	files := unzip(t, exported.Body.Bytes())
	procedures, versions, drafts := string(files["ai-procedures.ndjson"]), string(files["ai-procedure-versions.ndjson"]), string(files["ai-drafts.ndjson"])
	if strings.Count(procedures, "\n") != 2 || !strings.Contains(procedures, `"name":"Printer jams"`) || !strings.Contains(procedures, `"live_version":1`) ||
		!strings.Contains(procedures, `"version":2`) || !strings.Contains(procedures, `"name":"Old shipping steps"`) || strings.Contains(procedures, `"deleted_at":null,"deleted_by_agent_id":null,"name":"Old`) {
		t.Fatalf("procedures = %s", procedures)
	}
	if strings.Count(versions, "\n") != 3 || !strings.Contains(versions, `"steps":"Check the plan, then answer."`) || !strings.Contains(versions, `"steps":"Second steps."`) {
		t.Fatalf("versions = %s", versions)
	}
	for _, want := range []string{`"procedure_asked":"auto"`, `"procedure_pick":"picked"`, `"procedure_id":"` + procedure.ID + `"`, `"procedure_version":1`,
		`"procedure_name":"Printer jams"`, `"handed_off":true`, `"handoff_reason":"They want their money back."`} {
		if !strings.Contains(drafts, want) {
			t.Fatalf("drafts lack %s:\n%s", want, drafts)
		}
	}
	if strings.Contains(string(unzipAll(t, exported.Body.Bytes())), "PROCEDURE-OF-B") {
		t.Fatal("another workspace's procedure is in the export")
	}
}
