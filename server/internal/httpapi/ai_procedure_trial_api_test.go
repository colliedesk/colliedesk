package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
)

// The trial of procedures over the API: the query and body carry which procedures, the rows filter by
// procedure and by hand off, and another workspace's procedure is not found.
func TestATrialOfProceduresThroughTheAPI(t *testing.T) {
	d := newBacktestDesk(t)
	d.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		switch {
		case strings.HasPrefix(request.System, "You choose which procedure"):
			return fakeResponse(`{"procedure":"p1"}`), nil
		case strings.HasPrefix(request.System, draftSystemPrefix):
			return fakeResponse(`{"reply_text":"We will.","source_ids":[],"missing_info":"","reply_needed":true,"handoff_reason":"A person decides."}`), nil
		}
		return fakeResponse(`{"score":"close","cause":"other","reason":"The same."}`), nil
	}
	procedure := func(token, name string) ai.Procedure {
		response := request(t, d.api, http.MethodPost, "/api/v1/ai/procedures", map[string]any{"name": name, "use_when": "Paper jams.", "steps": "Open tray two."}, token, nil)
		if response.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", response.Code, response.Body.String())
		}
		var made ai.Procedure
		decode(t, response, &made)
		return made
	}
	mine, theirs := procedure(d.adminA, "Paper jam"), procedure(d.adminB, "Theirs")
	for _, path := range []string{"/api/v1/ai/backtests/estimate?purpose=procedures&procedures=" + theirs.ID, "/api/v1/ai/backtests/estimate?purpose=procedures&procedures=nonsense"} {
		if response := request(t, d.api, http.MethodGet, path, nil, d.adminA, nil); response.Code != http.StatusNotFound {
			t.Fatalf("%s: %d %s", path, response.Code, response.Body.String())
		}
	}
	response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/estimate?purpose=procedures&procedures="+mine.ID, nil, d.adminA, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("estimate: %d %s", response.Code, response.Body.String())
	}
	var estimate ai.BacktestEstimate
	decode(t, response, &estimate)
	body := map[string]any{"purpose": "procedures", "procedures": []string{theirs.ID}, "confirm": true, "estimate_micro_usd": estimate.EstimateMicroUSD}
	if response := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", body, d.adminA, nil); response.Code != http.StatusNotFound {
		t.Fatalf("start with B's: %d %s", response.Code, response.Body.String())
	}
	body["procedures"] = []string{mine.ID}
	response = request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", body, d.adminA, nil)
	if response.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", response.Code, response.Body.String())
	}
	var run ai.BacktestRun
	decode(t, response, &run)
	d.finish(t, d.workspaceA, run.ID)
	report := d.report(t, d.adminA, run.ID)
	if len(report.ByProcedure) != 1 || report.ByProcedure[0].Chosen != 22 || report.ByProcedure[0].HandedOff != 22 || report.ByProcedure[0].Close != 22 {
		t.Fatalf("report = %+v", report.ByProcedure)
	}
	// The export keeps what the trial tried and what each row was written under.
	exported := string(unzip(t, request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.adminA, nil).Body.Bytes())["ai-backtests.ndjson"])
	for _, want := range []string{`"purpose":"procedures"`, `"procedures":[{`, `"name":"Paper jam"`, `"procedure_id":"` + mine.ID + `"`, `"procedure_version":1`, `"handed_off":true`} {
		if !strings.Contains(exported, want) {
			t.Fatalf("the exported backtest lacks %s:\n%.2000s", want, exported)
		}
	}
	rows := "/api/v1/ai/backtests/" + run.ID + "/rows"
	for query, want := range map[string]int{"?procedure=" + mine.ID: 22, "?procedure=" + theirs.ID: 0, "?procedure=none": 0, "?handed_off=true": 22} {
		response := request(t, d.api, http.MethodGet, rows+query, nil, d.adminA, nil)
		var page ai.BacktestRowPage
		decode(t, response, &page)
		if response.Code != http.StatusOK || page.Total != want {
			t.Fatalf("%s: %d total %d, want %d", query, response.Code, page.Total, want)
		}
	}
	for _, query := range []string{"?procedure=x", "?handed_off=yes"} {
		if response := request(t, d.api, http.MethodGet, rows+query, nil, d.adminA, nil); response.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", query, response.Code)
		}
	}
	if response := request(t, d.api, http.MethodGet, rows+"?procedure="+mine.ID, nil, d.adminB, nil); response.Code != http.StatusNotFound {
		t.Fatalf("B reads A's trial: %d", response.Code)
	}
}
