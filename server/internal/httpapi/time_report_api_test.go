package httpapi_test

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

type timeTotalsView struct {
	Minutes         int `json:"minutes"`
	BillableMinutes int `json:"billable_minutes"`
	Entries         int `json:"entries"`
	Conversations   int `json:"conversations"`
}

type timeReportView struct {
	From      string         `json:"from"`
	To        string         `json:"to"`
	Timezone  string         `json:"timezone"`
	Total     timeTotalsView `json:"total"`
	Companies []struct {
		timeTotalsView
		Company *string `json:"company"`
	} `json:"companies"`
	CompaniesTotal int `json:"companies_total"`
}

func timeReport(t *testing.T, api http.Handler, token, query string) timeReportView {
	t.Helper()
	response := request(t, api, http.MethodGet, "/api/v1/time-entries/report?"+query, nil, token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("report %s status=%d body=%s", query, response.Code, response.Body.String())
	}
	var report timeReportView
	decode(t, response, &report)
	return report
}

// timeCSV reads the CSV of query as rows keyed by the header's names.
func timeCSV(t *testing.T, api http.Handler, token, query string) []map[string]string {
	t.Helper()
	response := request(t, api, http.MethodGet, "/api/v1/time-entries/export.csv?"+query, nil, token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("export %s status=%d body=%s", query, response.Code, response.Body.String())
	}
	body := response.Body.Bytes()
	if !bytes.HasPrefix(body, []byte("\xEF\xBB\xBF")) {
		t.Fatal("the file has no byte order mark")
	}
	records, err := csv.NewReader(bytes.NewReader(body[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	header := []string{"date", "company", "contact", "conversation", "subject", "agent", "via_token", "minutes", "hours", "billable", "note", "entry_id", "timezone"}
	if strings.Join(records[0], ",") != strings.Join(header, ",") {
		t.Fatalf("header=%v", records[0])
	}
	rows := make([]map[string]string, 0, len(records)-1)
	for _, record := range records[1:] {
		row := map[string]string{}
		for i, name := range header {
			row[name] = record[i]
		}
		rows = append(rows, row)
	}
	return rows
}

func sumCSV(t *testing.T, rows []map[string]string) (minutes, billable, conversations int) {
	t.Helper()
	seen := map[string]bool{}
	for _, row := range rows {
		n, err := strconv.Atoi(row["minutes"])
		if err != nil {
			t.Fatalf("minutes=%q", row["minutes"])
		}
		minutes += n
		if row["billable"] == "true" {
			billable += n
		}
		seen[row["conversation"]] = true
	}
	return minutes, billable, len(seen)
}

// company makes a contact of the workspace with a company (none when empty) and one conversation.
func (f teamFixture) companyConversation(t *testing.T, name, email, company, subject string) string {
	t.Helper()
	contact := create(t, f.api, f.admin, "/api/v1/contacts", map[string]any{"name": name, "email": email})
	if company != "" {
		if response := request(t, f.api, http.MethodPatch, "/api/v1/contacts/"+contact, map[string]any{"organization": company}, f.admin, nil); response.Code != http.StatusOK {
			t.Fatalf("set company status=%d body=%s", response.Code, response.Body.String())
		}
	}
	return create(t, f.api, f.admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject})
}

const timePeriod = "from=2026-05-01&to=2026-05-31"

func TestTimeReportTotalsEqualTheCSV(t *testing.T) {
	f := newTeamFixture(t)
	acme := f.companyConversation(t, "Ada", "ada@acme.example.com", "Acme Corp", "Printer, \"again\"")
	acmeTwo := f.companyConversation(t, "Al", "al@acme.example.com", " acme corp ", "Second")
	globex := f.companyConversation(t, "Gus", "gus@globex.example.com", "Globex", "Globex one")
	none := f.companyConversation(t, "Nora", "nora@example.com", "", "No company here")
	at := func(day int) string { return "2026-05-" + strconv.Itoa(10+day) + "T10:00:00Z" }
	logTime(t, f.api, f.ann, acme, map[string]any{"minutes": 30, "note": "comma, \"quote\"\nsecond line, tiếng Việt", "executed_at": at(1)})
	logTime(t, f.api, f.ann, acme, map[string]any{"minutes": 7, "billable": false, "executed_at": at(2)})
	logTime(t, f.api, f.bob, acmeTwo, map[string]any{"minutes": 100, "executed_at": at(3)})
	logTime(t, f.api, f.bob, globex, map[string]any{"minutes": 45, "executed_at": at(4)})
	logTime(t, f.api, f.bob, none, map[string]any{"minutes": 13, "billable": false, "executed_at": at(5)})
	// Outside the period, and deleted inside it: neither counts anywhere.
	logTime(t, f.api, f.bob, globex, map[string]any{"minutes": 500, "executed_at": "2026-04-30T10:00:00Z"})
	gone := logTime(t, f.api, f.bob, globex, map[string]any{"minutes": 300, "executed_at": at(6)})
	if code, _, _ := timeCall(t, f.api, f.bob, http.MethodDelete, "/api/v1/conversations/"+globex+"/time-entries/"+gone.ID, nil); code != http.StatusOK {
		t.Fatal("delete")
	}

	report := timeReport(t, f.api, f.admin, timePeriod)
	if report.From != "2026-05-01" || report.To != "2026-05-31" || report.Timezone != "UTC" {
		t.Fatalf("period=%s..%s %s", report.From, report.To, report.Timezone)
	}
	want := timeTotalsView{Minutes: 195, BillableMinutes: 175, Entries: 5, Conversations: 4}
	if report.Total != want || report.CompaniesTotal != 3 || len(report.Companies) != 3 {
		t.Fatalf("total=%+v companies=%d/%d, want %+v and 3", report.Total, len(report.Companies), report.CompaniesTotal, want)
	}
	names := []string{}
	for _, company := range report.Companies {
		name := "(none)"
		if company.Company != nil {
			name = *company.Company
		}
		names = append(names, name+":"+strconv.Itoa(company.Minutes))
	}
	// Most minutes first, the row without a company last although it is not the smallest.
	if strings.Join(names, ",") != "Acme Corp:137,Globex:45,(none):13" {
		t.Fatalf("companies=%v", names)
	}

	for _, filter := range []string{"", "&billable=true", "&billable=false"} {
		report := timeReport(t, f.api, f.admin, timePeriod+filter)
		rows := timeCSV(t, f.api, f.admin, timePeriod+filter)
		minutes, billable, conversations := sumCSV(t, rows)
		if minutes != report.Total.Minutes || billable != report.Total.BillableMinutes || len(rows) != report.Total.Entries || conversations != report.Total.Conversations {
			t.Errorf("%q: CSV %d/%d/%d/%d, report %+v", filter, minutes, billable, len(rows), conversations, report.Total)
		}
		for _, company := range report.Companies {
			name := ""
			if company.Company != nil {
				name = *company.Company
			}
			query := timePeriod + filter + "&company=" + url.QueryEscape(name)
			rows := timeCSV(t, f.api, f.admin, query)
			minutes, billable, conversations := sumCSV(t, rows)
			if minutes != company.Minutes || billable != company.BillableMinutes || len(rows) != company.Entries || conversations != company.Conversations {
				t.Errorf("%q %q: CSV %d/%d/%d/%d, row %+v", filter, name, minutes, billable, len(rows), conversations, company.timeTotalsView)
			}
			if one := timeReport(t, f.api, f.admin, query); one.Total != company.timeTotalsView || one.CompaniesTotal != 1 {
				t.Errorf("%q %q: report of one company %+v/%d, row %+v", filter, name, one.Total, one.CompaniesTotal, company.timeTotalsView)
			}
		}
	}

	rows := timeCSV(t, f.api, f.admin, timePeriod)
	first := rows[0]
	if first["date"] != "2026-05-11" || first["company"] != "Acme Corp" || first["contact"] != "Ada" || !strings.HasPrefix(first["conversation"], "#") ||
		first["subject"] != "Printer, \"again\"" || first["agent"] == "" || first["via_token"] != "" || first["minutes"] != "30" || first["hours"] != "0.50" ||
		first["billable"] != "true" || first["note"] != "comma, \"quote\"\nsecond line, tiếng Việt" || first["timezone"] != "UTC" || first["entry_id"] == "" {
		t.Fatalf("first row=%v", first)
	}
	for _, row := range rows {
		for _, value := range row {
			for _, customer := range []string{"ada@", "al@", "gus@", "nora@"} {
				if strings.Contains(value, customer) {
					t.Fatalf("a customer's email address in the file: %v", row)
				}
			}
		}
	}
	response := request(t, f.api, http.MethodGet, "/api/v1/time-entries/export.csv?"+timePeriod, nil, f.admin, nil)
	if got := response.Header().Get("Content-Disposition"); got != `attachment; filename="time-2026-05-01-2026-05-31.csv"` {
		t.Errorf("Content-Disposition=%q", got)
	}
}

func TestTimeReportDaysAreTheWorkspacesTimezone(t *testing.T) {
	f := newTeamFixture(t)
	workspace := workspaceID(t, f.api, f.admin)
	seedSQL(t, f.pool, `UPDATE workspaces SET timezone='Europe/London' WHERE id=$1`, workspace)
	conversation := f.companyConversation(t, "Lee", "lee@london.example.com", "London Ltd", "Clocks")
	// 29 March 2026 is the day the clock goes forward in London (23 hours).
	for i, at := range []string{"2026-03-28T23:30:00Z", "2026-03-29T00:30:00Z", "2026-03-29T22:30:00Z", "2026-03-29T23:30:00Z"} {
		logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": i + 1, "executed_at": at})
	}
	report := timeReport(t, f.api, f.admin, "from=2026-03-29&to=2026-03-29")
	if report.Timezone != "Europe/London" || report.Total.Minutes != 5 || report.Total.Entries != 2 {
		t.Fatalf("report=%+v, want the 00:30 and 23:30 local entries of the 29th", report.Total)
	}
	for _, row := range timeCSV(t, f.api, f.admin, "from=2026-03-29&to=2026-03-29") {
		if row["date"] != "2026-03-29" {
			t.Errorf("date=%s", row["date"])
		}
	}
	rows := timeCSV(t, f.api, f.admin, "from=2026-03-28&to=2026-03-30")
	dates := []string{}
	for _, row := range rows {
		dates = append(dates, row["date"])
	}
	if strings.Join(dates, ",") != "2026-03-28,2026-03-29,2026-03-29,2026-03-30" {
		t.Fatalf("dates=%v", dates)
	}
}

func TestTimeReportGroupsACompanyWhateverItsCase(t *testing.T) {
	f := newTeamFixture(t)
	for i, company := range []string{"Initech", "INITECH", "  initech  "} {
		conversation := f.companyConversation(t, "P"+strconv.Itoa(i), "p"+strconv.Itoa(i)+"@initech.example.com", company, "S")
		logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": 10, "executed_at": "2026-05-02T10:00:00Z"})
		// The first spelling has one entry more than the others, so it names the company; it is neither
		// first nor last in alphabetical order.
		if company == "Initech" {
			logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": 1, "executed_at": "2026-05-02T11:00:00Z"})
		}
	}
	report := timeReport(t, f.api, f.admin, timePeriod)
	if len(report.Companies) != 1 || report.Companies[0].Minutes != 31 || report.Companies[0].Conversations != 3 || report.Companies[0].Entries != 4 ||
		report.Companies[0].Company == nil || *report.Companies[0].Company != "Initech" {
		t.Fatalf("companies=%+v, want Initech alone with 31 minutes", report.Companies)
	}
	for _, row := range timeCSV(t, f.api, f.admin, timePeriod) {
		if row["company"] != "Initech" {
			t.Fatalf("company in the file=%q, want the name the screen shows", row["company"])
		}
	}
	if got := timeReport(t, f.api, f.admin, timePeriod+"&company=iNiTeCh").Total.Minutes; got != 31 {
		t.Fatalf("company filter whatever its case=%d, want 31", got)
	}
}

// Santiago's clock jumps from midnight to 01:00 on 2025-09-07: the hour before belongs to the 6th, and
// the 7th is a day a team can bill.
func TestTimeReportDayTheClockMovesAtMidnight(t *testing.T) {
	f := newTeamFixture(t)
	seedSQL(t, f.pool, `UPDATE workspaces SET timezone='America/Santiago' WHERE id=$1`, workspaceID(t, f.api, f.admin))
	conversation := f.companyConversation(t, "Pedro", "pedro@andes.example.com", "Andes", "S")
	logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": 10, "executed_at": "2025-09-07T03:30:00Z"})
	logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": 1, "executed_at": "2025-09-07T04:00:00Z"})
	for day, minutes := range map[string]int{"2025-09-06": 10, "2025-09-07": 1} {
		query := "from=" + day + "&to=" + day
		if got := timeReport(t, f.api, f.admin, query).Total.Minutes; got != minutes {
			t.Errorf("%s: report=%d minutes, want %d", day, got, minutes)
		}
		rows := timeCSV(t, f.api, f.admin, query)
		if len(rows) != 1 || rows[0]["minutes"] != strconv.Itoa(minutes) || !strings.HasPrefix(rows[0]["date"], day) {
			t.Errorf("%s: rows=%v, want one of %d minutes on that day", day, rows, minutes)
		}
	}
}

// The first instant of the day after `to` is the next period's: counted here too, two months would
// both bill it.
func TestTimeReportPeriodStopsBeforeTheNextDay(t *testing.T) {
	f := newTeamFixture(t)
	conversation := f.companyConversation(t, "Ed", "ed@edge.example.com", "Edge", "S")
	for minutes, at := range map[int]string{1: "2026-05-01T00:00:00Z", 2: "2026-05-31T23:59:59Z", 4: "2026-06-01T00:00:00Z", 8: "2026-04-30T23:59:59Z"} {
		logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": minutes, "executed_at": at})
	}
	if got := timeReport(t, f.api, f.admin, timePeriod).Total.Minutes; got != 3 {
		t.Fatalf("report=%d minutes, want 3", got)
	}
	if rows := timeCSV(t, f.api, f.admin, timePeriod); len(rows) != 2 {
		t.Fatalf("rows=%v, want the two of May", rows)
	}
}

// An import writes the company as the old help desk had it, spaces and all.
func TestTimeReportTrimsACompanyAsStored(t *testing.T) {
	f := newTeamFixture(t)
	for i, contact := range []struct {
		stored  string
		entries int
	}{{" Acme ", 1}, {"ACME", 2}} {
		email := "t" + strconv.Itoa(i) + "@trim.example.com"
		conversation := f.companyConversation(t, "T"+strconv.Itoa(i), email, "placeholder", "S")
		seedSQL(t, f.pool, `UPDATE contacts SET organization=$1 WHERE email=$2`, contact.stored, email)
		for range contact.entries {
			logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": 5, "executed_at": "2026-05-02T10:00:00Z"})
		}
	}
	report := timeReport(t, f.api, f.admin, timePeriod)
	if len(report.Companies) != 1 || report.Companies[0].Minutes != 15 || report.Companies[0].Company == nil || *report.Companies[0].Company != "ACME" {
		t.Fatalf("companies=%+v, want ACME alone", report.Companies)
	}
	for _, row := range timeCSV(t, f.api, f.admin, timePeriod) {
		if row["company"] != "ACME" {
			t.Errorf("company in the file=%q, want ACME", row["company"])
		}
	}
	if got := timeReport(t, f.api, f.admin, timePeriod+"&company=acme").Total.Minutes; got != 15 {
		t.Errorf("company filter=%d, want 15", got)
	}
}

func TestTimeReportNamesAtMostFiveHundredCompanies(t *testing.T) {
	f := newTeamFixture(t)
	seedSQL(t, f.pool, `WITH contact AS (
			INSERT INTO contacts(workspace_id,name,email,organization)
			SELECT $1,'c','many'||g||'@example.com',CASE WHEN g=0 THEN '' ELSE 'Company '||g END FROM generate_series(0,501) g RETURNING id,organization),
		conversation AS (
			INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,id,organization FROM contact RETURNING id,subject)
		INSERT INTO time_entries(workspace_id,conversation_id,minutes,billable,executed_at)
		SELECT $1,id,CASE subject WHEN '' THEN 7 WHEN 'Company 501' THEN 1 ELSE 2 END,true,'2026-05-02T10:00:00Z' FROM conversation`,
		workspaceID(t, f.api, f.admin))
	report := timeReport(t, f.api, f.admin, timePeriod)
	if report.CompaniesTotal != 502 || len(report.Companies) != 501 || report.Total.Minutes != 1008 || report.Total.Entries != 502 {
		t.Fatalf("companies=%d/%d total=%+v", len(report.Companies), report.CompaniesTotal, report.Total)
	}
	if last := report.Companies[500]; last.Company != nil || last.Minutes != 7 {
		t.Errorf("last=%+v, want the customers without a company", last)
	}
	for _, company := range report.Companies {
		if company.Company != nil && *company.Company == "Company 501" {
			t.Error("the company with the fewest minutes is listed")
		}
	}
}

func TestTimeCSVKeepsFormulasAsText(t *testing.T) {
	f := newTeamFixture(t)
	formulas := []string{"=HYPERLINK(1)", "+1", "-1", "@cmd", "\tx"}
	for i, formula := range formulas {
		conversation := f.companyConversation(t, formula+" name", "f"+strconv.Itoa(i)+"@formula.example.com", formula+" co", formula+" subject")
		logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": 1, "note": formula + " note", "executed_at": "2026-05-02T10:00:00Z"})
	}
	// Who logged it and through which token are free text too.
	token := customToken(t, f.api, f.admin, "=cmd()", "conversations:read", "conversations:update")
	logTime(t, f.api, token, f.companyConversation(t, "Tok", "tok@formula.example.com", "Token co", "S"), map[string]any{"minutes": 1, "executed_at": "2026-05-02T10:00:00Z"})
	seedSQL(t, f.pool, `UPDATE time_entries SET agent_name='=HYPERLINK(2)'`)
	rows := timeCSV(t, f.api, f.admin, timePeriod)
	if len(rows) != len(formulas)+1 {
		t.Fatalf("rows=%d", len(rows))
	}
	tokens := 0
	for _, row := range rows {
		if row["via_token"] != "" {
			tokens++
		}
		for _, column := range []string{"company", "contact", "subject", "note", "agent", "via_token"} {
			if value := row[column]; value != "" && strings.ContainsRune("=+-@\t\r", rune(value[0])) {
				t.Errorf("%s=%q runs as a formula", column, value)
			}
		}
	}
	if tokens != 1 {
		t.Errorf("rows through a token=%d, want 1", tokens)
	}
}

func TestTimeReportRefusalsAndPermissions(t *testing.T) {
	f := newTeamFixture(t)
	for _, query := range []string{"from=2026-05-02&to=2026-05-01", "from=nope", "from=2024-01-01&to=2026-05-01", "billable=yes", "company=" + strings.Repeat("x", 201)} {
		for _, path := range []string{"report", "export.csv"} {
			if response := request(t, f.api, http.MethodGet, "/api/v1/time-entries/"+path+"?"+query, nil, f.admin, nil); response.Code != http.StatusBadRequest {
				t.Errorf("%s?%s status=%d body=%s, want 400", path, query, response.Code, response.Body.String())
			}
		}
	}
	// An Agent reads the report; a token needs both results and conversations.
	if got := timeReport(t, f.api, f.ann, timePeriod); got.Total.Entries != 0 {
		t.Errorf("an empty workspace reports %+v", got.Total)
	}
	noResults := customToken(t, f.api, f.admin, "Conversations only", "conversations:read")
	noConversations := customToken(t, f.api, f.admin, "Results only", "results:read")
	for _, token := range []string{noResults, noConversations} {
		for _, path := range []string{"report", "export.csv"} {
			if response := request(t, f.api, http.MethodGet, "/api/v1/time-entries/"+path, nil, token, nil); response.Code != http.StatusForbidden {
				t.Errorf("%s status=%d, want 403", path, response.Code)
			}
		}
	}
}

func TestTimeExportRefusesMoreThanItCanHold(t *testing.T) {
	f := newTeamFixture(t)
	conversation := f.companyConversation(t, "Many", "many@example.com", "Many Inc", "Many")
	workspace := workspaceID(t, f.api, f.admin)
	seedSQL(t, f.pool, `INSERT INTO time_entries(workspace_id,conversation_id,minutes,billable,executed_at)
		SELECT $1,$2,1,true,timestamptz '2026-05-02 10:00:00+00' FROM generate_series(1,50001)`, workspace, conversation)
	response := request(t, f.api, http.MethodGet, "/api/v1/time-entries/export.csv?"+timePeriod, nil, f.admin, nil)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "narrow") {
		t.Fatalf("status=%d body=%.200s, want 400 that says to narrow the period", response.Code, response.Body.String())
	}
	if got := timeReport(t, f.api, f.admin, timePeriod).Total.Minutes; got != 50001 {
		t.Fatalf("report minutes=%d, want all counted", got)
	}
}

func TestTimeReportNeverCrossesWorkspaces(t *testing.T) {
	f := newTeamFixture(t)
	mine := f.companyConversation(t, "Mine", "mine@example.com", "Shared Name", "Mine")
	logTime(t, f.api, f.ann, mine, map[string]any{"minutes": 11, "executed_at": "2026-05-02T10:00:00Z"})
	contact := create(t, f.api, f.otherAdmin, "/api/v1/contacts", map[string]any{"name": "Theirs", "email": "theirs@example.com"})
	if response := request(t, f.api, http.MethodPatch, "/api/v1/contacts/"+contact, map[string]any{"organization": "Shared Name"}, f.otherAdmin, nil); response.Code != http.StatusOK {
		t.Fatal(response.Body.String())
	}
	theirs := create(t, f.api, f.otherAdmin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Theirs"})
	logTime(t, f.api, f.otherAdmin, theirs, map[string]any{"minutes": 999, "executed_at": "2026-05-02T10:00:00Z"})
	for token, want := range map[string]int{f.admin: 11, f.otherAdmin: 999} {
		for _, query := range []string{timePeriod, timePeriod + "&company=shared+name"} {
			if got := timeReport(t, f.api, token, query).Total.Minutes; got != want {
				t.Errorf("report %q = %d, want %d", query, got, want)
			}
			if got, _, _ := sumCSV(t, timeCSV(t, f.api, token, query)); got != want {
				t.Errorf("csv %q = %d, want %d", query, got, want)
			}
		}
	}
}
