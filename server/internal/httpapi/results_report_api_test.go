package httpapi_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// teamReport is the answer of GET /results/report as a test reads it.
type teamReport struct {
	From         string        `json:"from"`
	To           string        `json:"to"`
	Timezone     string        `json:"timezone"`
	StartsAt     time.Time     `json:"starts_at"`
	EndsAt       time.Time     `json:"ends_at"`
	ResolvedFrom time.Time     `json:"resolved_from"`
	UpdatedAt    *time.Time    `json:"updated_at"`
	Ready        bool          `json:"ready"`
	Total        reportNumbers `json:"total"`
	ByAgent      []struct {
		Agent *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"agent"`
		Active bool `json:"active"`
		reportNumbers
	} `json:"by_agent"`
	ByTag []struct {
		Tag *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"tag"`
		reportNumbers
	} `json:"by_tag"`
	TagsTotal int `json:"tags_total"`
}

type reportDuration struct {
	MedianSeconds *int64 `json:"median_seconds"`
	P90Seconds    *int64 `json:"p90_seconds"`
}

type reportNumbers struct {
	Created       int            `json:"created"`
	Answered      int            `json:"answered"`
	Waiting       int            `json:"waiting"`
	FirstResponse reportDuration `json:"first_response"`
	Resolved      int            `json:"resolved"`
	Resolution    reportDuration `json:"resolution"`
}

// counts writes a row's counts and durations in one line, nil durations as "-".
func (n reportNumbers) counts() string {
	value := func(v *int64) string {
		if v == nil {
			return "-"
		}
		return time.Duration(*v * int64(time.Second)).String()
	}
	return strings.Join([]string{"created", strconv.Itoa(n.Created), "answered", strconv.Itoa(n.Answered), "waiting", strconv.Itoa(n.Waiting),
		"frt", value(n.FirstResponse.MedianSeconds), value(n.FirstResponse.P90Seconds),
		"resolved", strconv.Itoa(n.Resolved), "res", value(n.Resolution.MedianSeconds), value(n.Resolution.P90Seconds)}, " ")
}

// teamReportSeed seeds conversations of one workspace straight into the tables, at the times given.
type teamReportSeed struct {
	t         *testing.T
	pool      *pgxpool.Pool
	workspace string
	contact   string
}

func newTeamReportSeed(t *testing.T, pool *pgxpool.Pool, workspace string) *teamReportSeed {
	t.Helper()
	f := &teamReportSeed{t: t, pool: pool, workspace: workspace}
	// Status history long before every period of the test (a new workspace's starts when it is created).
	f.exec(`UPDATE workspaces SET status_history_since=now() - interval '400 days' WHERE id=$1`, workspace)
	f.contact = f.id(`INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Casey',$2) RETURNING id::text`, workspace, workspace+"@report.example")
	return f
}

func (f *teamReportSeed) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func (f *teamReportSeed) id(sql string, args ...any) string {
	f.t.Helper()
	var id string
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (f *teamReportSeed) agent(name string, left bool) string {
	f.t.Helper()
	var deactivated any
	if left {
		deactivated = time.Now().UTC().Add(-time.Hour)
	}
	return f.id(`INSERT INTO agents(workspace_id,email,display_name,role,deactivated_at) VALUES($1,$2,$3,'agent',$4) RETURNING id::text`,
		f.workspace, strings.ToLower(name)+"@"+f.workspace+".example", name, deactivated)
}

func (f *teamReportSeed) tag(name string) string {
	f.t.Helper()
	return f.id(`INSERT INTO tags(workspace_id,name) VALUES($1,$2) RETURNING id::text`, f.workspace, name)
}

// reportConversation is one conversation to seed: created at created, the customer writing first (unless
// teamFirst), the team replying after reply (0: never), and its status history as moves from the status
// before, each at its time; its status now is the last one.
type reportConversation struct {
	created   time.Time
	reply     time.Duration
	assignee  string
	tags      []string
	channel   string
	teamFirst bool
	moves     []statusMove
	merged    string
	autoSent  bool
}

type statusMove struct {
	to string
	at time.Time
}

func (f *teamReportSeed) conversation(c reportConversation) string {
	f.t.Helper()
	channel := c.channel
	if channel == "" {
		channel = "email"
	}
	status := "open"
	if len(c.moves) > 0 {
		status = c.moves[len(c.moves)-1].to
	}
	var assignee any
	if c.assignee != "" {
		assignee = c.assignee
	}
	var merged any
	if c.merged != "" {
		merged = c.merged
	}
	id := f.id(`INSERT INTO conversations(workspace_id,contact_id,subject,channel,status,assignee_id,merged_into_id,created_at,updated_at)
		VALUES($1,$2,'Help',$3,$4,$5,$6,$7,$7) RETURNING id::text`, f.workspace, f.contact, channel, status, assignee, merged, c.created)
	first := "incoming"
	if c.teamFirst {
		first = "outgoing"
	}
	f.exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) VALUES($1,$2,$3,'Hi',$4)`, f.workspace, id, first, c.created)
	if c.autoSent {
		draft := f.id(`INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,ready_at,reply_needed,auto_send_candidate,would_auto_send,auto_send_at,
				outcome,decided_at,auto_check_wanted) VALUES($1,$2,'ready',true,'Try this',$3,true,true,true,$3,'auto_sent',$3,false) RETURNING id::text`, f.workspace, id, c.created.Add(time.Minute))
		f.exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at,ai_draft_id) VALUES($1,$2,'outgoing','Try this',$3,$4)`,
			f.workspace, id, c.created.Add(time.Minute), draft)
	}
	if c.reply > 0 {
		f.exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) VALUES($1,$2,'outgoing','On it',$3)`, f.workspace, id, c.created.Add(c.reply))
	}
	for _, tag := range c.tags {
		f.exec(`INSERT INTO conversation_tags(workspace_id,conversation_id,tag_id) VALUES($1,$2,$3)`, f.workspace, id, tag)
	}
	from := "open"
	for _, move := range c.moves {
		f.exec(`INSERT INTO conversation_status_changes(workspace_id,conversation_id,from_status,to_status,changed_at) VALUES($1,$2,$3,$4,$5)`,
			f.workspace, id, from, move.to, move.at)
		from = move.to
	}
	return id
}

func runReportWorker(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	worker := results.NewWorker(database.New(pool))
	worker.ReportEvery = time.Nanosecond
	if _, err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// readTeamReport reads both groups of the report (group=agent without tag_limit, group=tag with it) and
// checks each answer leaves out the other group's fields.
func readTeamReport(t *testing.T, api http.Handler, token, query string) teamReport {
	t.Helper()
	values, err := url.ParseQuery(query)
	if err != nil {
		t.Fatal(err)
	}
	read := func(group string, values url.Values, absent ...string) teamReport {
		t.Helper()
		values.Set("group", group)
		response := request(t, api, http.MethodGet, "/api/v1/results/report?"+values.Encode(), nil, token, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("GET /results/report?%s = %d %s", values.Encode(), response.Code, response.Body.String())
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(response.Body.Bytes(), &fields); err != nil {
			t.Fatal(err)
		}
		for _, name := range absent {
			if _, ok := fields[name]; ok {
				t.Errorf("group=%s sends %s", group, name)
			}
		}
		if got := string(fields["group"]); got != `"`+group+`"` {
			t.Errorf("group=%s answers group %s", group, got)
		}
		var report teamReport
		decode(t, response, &report)
		return report
	}
	tags := url.Values{}
	for key, value := range values {
		tags[key] = value
	}
	values.Del("tag_limit")
	report := read("agent", values, "by_tag", "tags_total")
	byTag := read("tag", tags, "total", "by_agent")
	report.ByTag, report.TagsTotal = byTag.ByTag, byTag.TagsTotal
	return report
}

func seconds(value int64) *int64 { return &value }

func sameDuration(got reportDuration, median, p90 *int64) bool {
	equal := func(a, b *int64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	return equal(got.MedianSeconds, median) && equal(got.P90Seconds, p90)
}

// The report counts by the results page's definitions, worked out by hand here: customer-started
// conversations, not imported, not problem reports, not in Spam (one back from Spam counts), not merged;
// first response over those created in the period (a reply AI sent by itself is not one), resolved over
// those whose last resolution falls in it and that stay resolved or closed (a close after a resolve does
// not move it; a reopen takes it out). Per agent by the assignee now, the agents adding up to the total;
// per tag by the tags now, a conversation under each of its tags. Medians below 5 values are null.
func TestTeamReportCountsByAgentAndTag(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Report Desk", "admin@report.example.com")
	workspace := workspaceID(t, api, admin)
	f := newTeamReportSeed(t, pool, workspace)
	xena, yuri := f.agent("Xena", false), f.agent("Yuri", true)
	billing, bugs := f.tag("billing"), f.tag("bugs")

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	day := today.AddDate(0, 0, -5).Add(10 * time.Hour)
	at := func(hours float64) time.Time { return day.Add(time.Duration(hours * float64(time.Hour))) }

	// Xena: five answered after 10 to 50 minutes.
	c1 := f.conversation(reportConversation{created: day, reply: 10 * time.Minute, assignee: xena, tags: []string{billing, bugs}, moves: []statusMove{{"resolved", at(2)}}})
	f.conversation(reportConversation{created: day, reply: 20 * time.Minute, assignee: xena, tags: []string{billing},
		moves: []statusMove{{"resolved", at(3)}, {"closed", at(75)}}}) // the close three days later does not move the resolve
	f.conversation(reportConversation{created: day, reply: 30 * time.Minute, assignee: xena,
		moves: []statusMove{{"resolved", at(1)}, {"open", at(4)}}}) // reopened, not resolved again: not resolved
	f.conversation(reportConversation{created: day, reply: 40 * time.Minute, assignee: xena, tags: []string{bugs},
		moves: []statusMove{{"resolved", at(1)}, {"open", at(2)}, {"resolved", at(5)}}}) // counted at its last resolve, 5 hours
	f.conversation(reportConversation{created: day, reply: 50 * time.Minute, assignee: xena})
	// Yuri, who left: one answered after 5 minutes, resolved after an hour.
	f.conversation(reportConversation{created: day, reply: 5 * time.Minute, assignee: yuri, tags: []string{billing}, moves: []statusMove{{"resolved", at(1)}}})
	// Unassigned: one waiting, one AI answered (in neither count), one back from Spam answered after 15 minutes.
	f.conversation(reportConversation{created: day})
	f.conversation(reportConversation{created: day, autoSent: true})
	f.conversation(reportConversation{created: day, reply: 15 * time.Minute, moves: []statusMove{{"spam", at(0.1)}, {"open", at(0.2)}}})
	// Not counted: imported, a problem report, in Spam, merged into another, started by the team.
	f.conversation(reportConversation{created: day, reply: time.Minute, channel: "imported"})
	f.conversation(reportConversation{created: day, reply: time.Minute, channel: "problem_report"})
	f.conversation(reportConversation{created: day, reply: time.Minute, moves: []statusMove{{"spam", at(1)}}})
	f.conversation(reportConversation{created: day, reply: time.Minute, assignee: xena, merged: c1, moves: []statusMove{{"closed", at(0.5)}}})
	f.conversation(reportConversation{created: day, reply: time.Minute, assignee: xena, teamFirst: true, moves: []statusMove{{"resolved", at(1)}}})
	// Created 20 days ago, before the period, and resolved in it: resolved only, after 15 days.
	f.conversation(reportConversation{created: today.AddDate(0, 0, -20).Add(10 * time.Hour), reply: time.Minute, assignee: xena, moves: []statusMove{{"resolved", day}}})

	// Before the worker has counted the history, the report says so and counts nothing.
	period := "from=" + today.AddDate(0, 0, -9).Format(time.DateOnly) + "&to=" + today.Format(time.DateOnly)
	if report := readTeamReport(t, api, admin, period); report.Ready || report.UpdatedAt != nil || report.Total.Created != 0 || len(report.ByAgent) != 0 {
		t.Fatalf("before the first count = %+v", report)
	}
	runReportWorker(t, pool)
	report := readTeamReport(t, api, admin, period)
	if !report.Ready || report.UpdatedAt == nil || report.Timezone != "UTC" || report.From != today.AddDate(0, 0, -9).Format(time.DateOnly) || report.To != today.Format(time.DateOnly) {
		t.Fatalf("report header = %+v", report)
	}
	if want := "created 9 answered 7 waiting 1 frt 20m0s 50m0s resolved 5 res 3h0m0s 360h0m0s"; report.Total.counts() != want {
		t.Errorf("total = %s, want %s", report.Total.counts(), want)
	}
	// Replies after 5, 10, 15, 20, 30, 40, 50 minutes: median 20 minutes, p90 (rank 7 of 7) 50. Resolves after
	// 1, 2, 3, 5 hours and 15 days: median 3 hours, p90 15 days.
	if !sameDuration(report.Total.FirstResponse, seconds(1200), seconds(3000)) || !sameDuration(report.Total.Resolution, seconds(10800), seconds(1296000)) {
		t.Errorf("total durations = %+v", report.Total)
	}

	var agents []string
	sum := 0
	for _, row := range report.ByAgent {
		name := "Unassigned"
		if row.Agent != nil {
			name = row.Agent.Name
		}
		if !row.Active {
			name += " (left)"
		}
		agents = append(agents, name+": "+row.counts())
		sum += row.Created
	}
	adminName := report.ByAgent[2].Agent
	want := []string{
		"Xena: created 5 answered 5 waiting 0 frt 30m0s 50m0s resolved 4 res - -",
		"Yuri (left): created 1 answered 1 waiting 0 frt - - resolved 1 res - -",
		adminName.Name + ": created 0 answered 0 waiting 0 frt - - resolved 0 res - -",
		"Unassigned: created 3 answered 1 waiting 1 frt - - resolved 0 res - -",
	}
	if strings.Join(agents, "\n") != strings.Join(want, "\n") {
		t.Errorf("by agent =\n%s\nwant\n%s", strings.Join(agents, "\n"), strings.Join(want, "\n"))
	}
	if sum != report.Total.Created {
		t.Errorf("agents add up to %d, total %d", sum, report.Total.Created)
	}

	var tags []string
	for _, row := range report.ByTag {
		name := "No tag"
		if row.Tag != nil {
			name = row.Tag.Name
		}
		tags = append(tags, name+": created "+strconv.Itoa(row.Created)+" resolved "+strconv.Itoa(row.Resolved))
	}
	if got, want := strings.Join(tags, ", "), "billing: created 3 resolved 3, bugs: created 2 resolved 2, No tag: created 5 resolved 1"; got != want || report.TagsTotal != 2 {
		t.Errorf("by tag = %s (tags_total %d), want %s", got, report.TagsTotal, want)
	}
	// tag_limit keeps the tags with the most conversations; No tag still closes the list.
	if limited := readTeamReport(t, api, admin, period+"&tag_limit=1"); len(limited.ByTag) != 2 || limited.ByTag[0].Tag.Name != "billing" || limited.ByTag[1].Tag != nil || limited.TagsTotal != 2 {
		t.Errorf("tag_limit 1 = %+v", limited.ByTag)
	}
	// A reassign moves the numbers at the next refresh; a deleted tag leaves its conversations under the
	// others. Neither touches updated_at here (as an import or a rule may not): the triggers queue them.
	f.exec(`UPDATE conversations SET assignee_id=NULL WHERE id=$1`, c1)
	f.exec(`DELETE FROM tags WHERE id=$1`, bugs)
	runReportWorker(t, pool)
	moved := readTeamReport(t, api, admin, period)
	if moved.ByAgent[0].Created != 4 || moved.ByAgent[len(moved.ByAgent)-1].Created != 4 || len(moved.ByTag) != 2 || moved.ByTag[1].Created != 6 {
		t.Errorf("after a reassign and a deleted tag: agents %+v tags %+v", moved.ByAgent, moved.ByTag)
	}
}

// The period's days are cut in the workspace's timezone: a conversation at 23:30 there on the last day is
// in, one at 00:30 the day after is not. Changing the timezone cuts the days again.
func TestTeamReportPeriodIsCutInTheWorkspaceTimezone(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Report Zone Desk", "admin@report-zone.example.com")
	workspace := workspaceID(t, api, admin)
	f := newTeamReportSeed(t, pool, workspace)
	f.exec(`UPDATE workspaces SET timezone='Asia/Ho_Chi_Minh' WHERE id=$1`, workspace)
	zone, _ := time.LoadLocation("Asia/Ho_Chi_Minh")
	local := time.Now().In(zone)
	last := time.Date(local.Year(), local.Month(), local.Day()-3, 0, 0, 0, 0, zone)
	f.conversation(reportConversation{created: last.Add(23*time.Hour + 30*time.Minute).UTC(), reply: time.Minute})
	f.conversation(reportConversation{created: last.Add(24*time.Hour + 30*time.Minute).UTC(), reply: time.Minute})
	runReportWorker(t, pool)

	query := "from=" + last.AddDate(0, 0, -2).Format(time.DateOnly) + "&to=" + last.Format(time.DateOnly)
	report := readTeamReport(t, api, admin, query)
	if report.Total.Created != 1 || report.Timezone != "Asia/Ho_Chi_Minh" || !report.EndsAt.Equal(last.AddDate(0, 0, 1)) || !report.StartsAt.Equal(last.AddDate(0, 0, -2)) {
		t.Fatalf("in Asia/Ho_Chi_Minh = %+v", report)
	}
	// In UTC (7 hours behind) both are on the last day (16:30 and 17:30).
	f.exec(`UPDATE workspaces SET timezone='UTC' WHERE id=$1`, workspace)
	if utc := readTeamReport(t, api, admin, query); utc.Total.Created != 2 || utc.Timezone != "UTC" {
		t.Fatalf("in UTC = %+v", utc)
	}
	// Left out, the period is the last 30 days to today in the workspace's timezone (from 17:00 UTC on,
	// Asia/Ho_Chi_Minh is already on the next day).
	f.exec(`UPDATE workspaces SET timezone='Asia/Ho_Chi_Minh' WHERE id=$1`, workspace)
	reportPeriodEdges(t, api, admin, f, pool, last)
	now := time.Now().In(zone)
	today := now.Format(time.DateOnly)
	if latest := readTeamReport(t, api, admin, ""); latest.To != today || latest.From != now.AddDate(0, 0, -29).Format(time.DateOnly) {
		t.Fatalf("default period = %s to %s", latest.From, latest.To)
	}
}

// A period that cannot be read is refused with what to send instead, for the report, its CSV and the
// list a count opens.
func TestTeamReportRefusesABadPeriodAndSaysHowToFixIt(t *testing.T) {
	api, service, _ := testAPIWithPool(t)
	admin := createSession(t, api, service, "Report Period Desk", "admin@report-period.example.com")
	today := time.Now().UTC()
	day := func(offset int) string { return today.AddDate(0, 0, offset).Format(time.DateOnly) }
	for name, query := range map[string]string{
		"from after to":  "from=" + day(-1) + "&to=" + day(-3),
		"to after today": "from=" + day(-3) + "&to=" + day(2),
		"367 days":       "from=" + day(-366) + "&to=" + day(0),
		"not a day":      "from=2026-02-30&to=" + day(0),
		"not a date":     "from=yesterday",
	} {
		for _, path := range []string{"/api/v1/results/report?", "/api/v1/results/report/export.csv?"} {
			response := request(t, api, http.MethodGet, path+query, nil, admin, nil)
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "at most 366 days apart") {
				t.Errorf("%s %s = %d %s", name, path, response.Code, response.Body.String())
			}
		}
	}
	if response := request(t, api, http.MethodGet, "/api/v1/results/report?from="+day(-365)+"&to="+day(0), nil, admin, nil); response.Code != http.StatusOK {
		t.Errorf("366 days = %d %s", response.Code, response.Body.String())
	}
	for query, says := range map[string]string{
		"group=tag&tag_limit=0":   "tag_limit is a whole number",
		"tag_limit=5":             "send it with group=tag",
		"group=agent&tag_limit=5": "send it with group=tag",
		"group=team":              "group is agent",
	} {
		if response := request(t, api, http.MethodGet, "/api/v1/results/report?"+query, nil, admin, nil); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), says) {
			t.Errorf("%s = %d %s", query, response.Code, response.Body.String())
		}
	}
	for _, report := range []string{"created:" + day(-1) + ":" + day(-3), "volume:" + day(-3) + ":" + day(0), "created:" + day(-3) + ":" + day(0) + ":agent:x"} {
		response := request(t, api, http.MethodGet, "/api/v1/conversations?report="+url.QueryEscape(report), nil, admin, nil)
		if response.Code != http.StatusBadRequest {
			t.Errorf("report=%s = %d %s", report, response.Code, response.Body.String())
		}
	}
}

// Every count opens exactly the conversations it counts, in any status, for the total and for each row:
// a team member, Unassigned, a tag, No tag.
func TestTeamReportFilterOpensTheCountedConversations(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Report List Desk", "admin@report-list.example.com")
	workspace := workspaceID(t, api, admin)
	f := newTeamReportSeed(t, pool, workspace)
	xena := f.agent("Xena", false)
	billing := f.tag("billing")
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -2).Add(9 * time.Hour)
	f.conversation(reportConversation{created: day, reply: time.Minute, assignee: xena, tags: []string{billing}, moves: []statusMove{{"resolved", day.Add(time.Hour)}}})
	f.conversation(reportConversation{created: day, reply: time.Minute, assignee: xena, moves: []statusMove{{"closed", day.Add(time.Hour)}}})
	f.conversation(reportConversation{created: day, tags: []string{billing}})
	f.conversation(reportConversation{created: day, autoSent: true})
	f.conversation(reportConversation{created: day, reply: time.Hour, moves: []statusMove{{"pending", day.Add(2 * time.Hour)}}})
	runReportWorker(t, pool)
	from, to := now.AddDate(0, 0, -6).Format(time.DateOnly), now.Format(time.DateOnly)
	report := readTeamReport(t, api, admin, "from="+from+"&to="+to)

	type row struct {
		suffix string
		n      reportNumbers
	}
	rows := []row{{"", report.Total}}
	for _, agent := range report.ByAgent {
		if agent.Agent == nil {
			rows = append(rows, row{":unassigned", agent.reportNumbers})
		} else {
			rows = append(rows, row{":agent:" + agent.Agent.ID, agent.reportNumbers})
		}
	}
	for _, tag := range report.ByTag {
		if tag.Tag == nil {
			rows = append(rows, row{":untagged", tag.reportNumbers})
		} else {
			rows = append(rows, row{":tag:" + tag.Tag.ID, tag.reportNumbers})
		}
	}
	if len(rows) != 6 || report.Total.Created != 5 || report.Total.Answered != 3 || report.Total.Waiting != 1 || report.Total.Resolved != 2 {
		t.Fatalf("report = %+v", report)
	}
	for _, r := range rows {
		for metric, count := range map[string]int{"created": r.n.Created, "answered": r.n.Answered, "waiting": r.n.Waiting, "resolved": r.n.Resolved} {
			code, listed := listedIDs(t, api, admin, "report="+url.QueryEscape(metric+":"+from+":"+to+r.suffix))
			if code != http.StatusOK || len(listed) != count {
				t.Errorf("report=%s:%s%s lists %d (%d), counts %d", metric, from, r.suffix, len(listed), code, count)
			}
		}
	}
}

// Another workspace's conversations, team members and tags never reach a report, its CSV or the list a
// count opens; an id of theirs lists nothing.
func TestTeamReportStaysInItsWorkspace(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Report Own Desk", "admin@report-own.example.com")
	other := createSession(t, api, service, "Report Other Desk", "admin@report-other.example.com")
	mine := newTeamReportSeed(t, pool, workspaceID(t, api, admin))
	theirs := newTeamReportSeed(t, pool, workspaceID(t, api, other))
	now := time.Now().UTC().Add(-2 * time.Hour)
	mine.conversation(reportConversation{created: now, reply: time.Minute})
	theirAgent, theirTag := theirs.agent("Secret Agent", false), theirs.tag("secret-tag")
	for range 3 {
		theirs.conversation(reportConversation{created: now, reply: time.Minute, assignee: theirAgent, tags: []string{theirTag}, moves: []statusMove{{"resolved", now.Add(time.Hour)}}})
	}
	runReportWorker(t, pool)

	report := readTeamReport(t, api, admin, "")
	if report.Total.Created != 1 || report.Total.Resolved != 0 || len(report.ByTag) != 1 || report.ByTag[0].Tag != nil {
		t.Fatalf("my report = %+v", report)
	}
	for _, row := range report.ByAgent {
		if row.Agent != nil && row.Agent.ID == theirAgent {
			t.Fatalf("their agent in my report: %+v", report.ByAgent)
		}
	}
	csvResponse := request(t, api, http.MethodGet, "/api/v1/results/report/export.csv", nil, admin, nil)
	if body := csvResponse.Body.String(); csvResponse.Code != http.StatusOK || strings.Contains(body, "Secret Agent") || strings.Contains(body, "secret-tag") {
		t.Fatalf("my CSV = %d %s", csvResponse.Code, body)
	}
	from, to := report.From, report.To
	for _, suffix := range []string{":agent:" + theirAgent, ":tag:" + theirTag} {
		code, listed := listedIDs(t, api, admin, "report="+url.QueryEscape("created:"+from+":"+to+suffix))
		if code != http.StatusOK || len(listed) != 0 {
			t.Errorf("report filter with their id %s = %d %v", suffix, code, listed)
		}
	}
	// Row level security: inside my workspace's scope, their facts are not there to read.
	var seen int
	if err := database.New(pool).InWorkspace(context.Background(), workspaceID(t, api, admin), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM report_conversations`).Scan(&seen)
	}); err != nil || seen != 1 {
		t.Fatalf("facts seen in my scope = %d (%v), want only my 1", seen, err)
	}
}

// The CSV is the report as a spreadsheet: a byte order mark, the header, the total, every team member, every
// tag (not only the first 200), an empty cell for a median below 5 values, a formula-like name kept as text,
// and a file name with the period.
func TestTeamReportCSV(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Report CSV Desk", "admin@report-csv.example.com")
	f := newTeamReportSeed(t, pool, workspaceID(t, api, admin))
	formula := f.tag("=SUM(1)")
	quoted := f.tag(`Ünïcode, "quoted"`)
	xena := f.agent("Xena", false)
	now := time.Now().UTC()
	created := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1).Add(8 * time.Hour)
	for minutes := range 5 {
		f.conversation(reportConversation{created: created, reply: time.Duration(minutes+1) * time.Minute, assignee: xena, tags: []string{formula}})
	}
	f.conversation(reportConversation{created: created, tags: []string{quoted}})
	runReportWorker(t, pool)

	from, to := now.AddDate(0, 0, -6).Format(time.DateOnly), now.Format(time.DateOnly)
	response := request(t, api, http.MethodGet, "/api/v1/results/report/export.csv?from="+from+"&to="+to, nil, admin, nil)
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/csv; charset=utf-8" ||
		response.Header().Get("Content-Disposition") != `attachment; filename="colliedesk-report-`+from+`-`+to+`.csv"` {
		t.Fatalf("CSV = %d %v", response.Code, response.Header())
	}
	body := response.Body.Bytes()
	if !bytes.HasPrefix(body, []byte("\xEF\xBB\xBF")) {
		t.Fatal("CSV has no byte order mark")
	}
	records, err := csv.NewReader(bytes.NewReader(body[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	report := readTeamReport(t, api, admin, "from="+from+"&to="+to)
	var lines []string
	for _, record := range records {
		lines = append(lines, strings.Join(record[:11], "|")+"|"+strings.Join(record[11:14], "|"))
	}
	tail := "|" + from + "|" + to + "|UTC"
	adminName := report.ByAgent[1].Agent.Name
	want := []string{
		"group|name|active|created|answered|waiting|first_response_median_seconds|first_response_p90_seconds|resolved|resolution_median_seconds|resolution_p90_seconds|from|to|timezone",
		"total|Total||6|5|1|180|300|0|||" + from + "|" + to + "|UTC",
		"agent|Xena|true|5|5|0|180|300|0||" + tail,
		"agent|" + adminName + "|true|0|0|0|||0||" + tail,
		"agent|Unassigned|true|1|0|1|||0||" + tail,
		"tag|'=SUM(1)||5|5|0|180|300|0||" + tail,
		`tag|Ünïcode, "quoted"||1|0|1|||0||` + tail,
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("CSV =\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if len(records[0]) != 15 || records[0][14] != "resolved_from" || records[1][14] != report.ResolvedFrom.UTC().Format(time.RFC3339) {
		t.Errorf("resolved_from column = %v / %v", records[0], records[1])
	}
}

// Every role reads the report (results:read); a role without it is refused.
func TestTeamReportPermission(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Report Role Desk", "admin@report-role.example.com")
	runReportWorker(t, pool)
	_, inviteURL := createContractInvite(t, api, admin, "agent@report-role.example.com", "agent")
	agent := redeemLabelled(t, api, inviteURL, "Agent")
	for _, token := range []string{admin, agent} {
		for _, path := range []string{"/api/v1/results/report", "/api/v1/results/report/export.csv"} {
			if response := request(t, api, http.MethodGet, path, nil, token, nil); response.Code != http.StatusOK {
				t.Errorf("%s = %d", path, response.Code)
			}
		}
	}
	// A token without results:read is refused; one with only results:read reads it.
	without := customToken(t, api, admin, "No results", "conversations:read")
	with := customToken(t, api, admin, "Results only", "results:read")
	for _, path := range []string{"/api/v1/results/report", "/api/v1/results/report/export.csv"} {
		if response := request(t, api, http.MethodGet, path, nil, without, nil); response.Code != http.StatusForbidden {
			t.Errorf("%s without results:read = %d", path, response.Code)
		}
		if response := request(t, api, http.MethodGet, path, nil, with, nil); response.Code != http.StatusOK {
			t.Errorf("%s with results:read = %d", path, response.Code)
		}
	}
}

// The status history starts when the workspace started recording it: a period that begins before counts
// resolutions only from then, and says so.
func TestTeamReportSaysWhenStatusHistoryStarts(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Report History Desk", "admin@report-history.example.com")
	workspace := workspaceID(t, api, admin)
	f := newTeamReportSeed(t, pool, workspace)
	since := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
	f.exec(`UPDATE workspaces SET status_history_since=$2 WHERE id=$1`, workspace, since)
	early := since.Add(-24 * time.Hour)
	f.conversation(reportConversation{created: early.Add(-time.Hour), reply: time.Minute, moves: []statusMove{{"resolved", early}}})
	f.conversation(reportConversation{created: early.Add(-time.Hour), reply: time.Minute, moves: []statusMove{{"resolved", since.Add(time.Hour)}}})
	runReportWorker(t, pool)
	report := readTeamReport(t, api, admin, "")
	if !report.ResolvedFrom.Equal(since) || report.Total.Resolved != 1 || report.Total.Created != 2 {
		t.Fatalf("report = resolved_from %s, %+v", report.ResolvedFrom, report.Total)
	}
	code, listed := listedIDs(t, api, admin, "report="+url.QueryEscape("resolved:"+report.From+":"+report.To))
	if code != http.StatusOK || len(listed) != 1 {
		t.Fatalf("resolved list = %d %v", code, listed)
	}
	sort.Strings(listed)
}

// reportFact is a conversation's row of report facts, as text: "absent" when the report does not count it.
func reportFact(t *testing.T, pool *pgxpool.Pool, conversation string) string {
	t.Helper()
	var fact string
	err := pool.QueryRow(context.Background(), `SELECT CASE WHEN first_reply_at IS NULL THEN CASE WHEN ai_answered THEN 'ai' ELSE 'waiting' END ELSE 'answered' END
		||' '||CASE WHEN resolved_at IS NULL THEN 'unresolved' ELSE 'resolved' END FROM report_conversations WHERE conversation_id=$1`, conversation).Scan(&fact)
	if errors.Is(err, pgx.ErrNoRows) {
		return "absent"
	}
	if err != nil {
		t.Fatal(err)
	}
	return fact
}

// Every write that changes what the report counts is in the next refresh: a reply, a resolve, a close
// after it, a reopen, a bulk resolve, Spam and back, a merge (every customer message moved to another
// conversation), and AI sending a reply by itself (decided after the message was written).
func TestTeamReportFollowsEveryChangeAfterARefresh(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Report Refresh Desk", "admin@report-refresh.example.com")
	workspace := workspaceID(t, api, admin)
	f := newTeamReportSeed(t, pool, workspace)
	created := time.Now().UTC().Add(-3 * time.Hour)
	first := f.conversation(reportConversation{created: created})
	second := f.conversation(reportConversation{created: created})
	third := f.conversation(reportConversation{created: created})
	runReportWorker(t, pool)
	step := func(name, conversation, want string) {
		t.Helper()
		runReportWorker(t, pool)
		if got := reportFact(t, pool, conversation); got != want {
			t.Fatalf("after %s: %s, want %s", name, got, want)
		}
	}
	step("the backfill", first, "waiting unresolved")
	patch := func(conversation string, changes map[string]any) {
		t.Helper()
		if response := request(t, api, http.MethodPatch, "/api/v1/conversations/"+conversation, changes, admin, nil); response.Code != http.StatusOK {
			t.Fatalf("PATCH %v: %d %s", changes, response.Code, response.Body.String())
		}
	}

	reply(t, api, admin, first, "On it")
	step("a reply", first, "answered unresolved")
	patch(first, map[string]any{"status": "resolved"})
	step("a resolve", first, "answered resolved")
	var resolvedAt time.Time
	if err := pool.QueryRow(context.Background(), `SELECT resolved_at FROM report_conversations WHERE conversation_id=$1`, first).Scan(&resolvedAt); err != nil {
		t.Fatal(err)
	}
	patch(first, map[string]any{"status": "closed"})
	step("a close", first, "answered resolved")
	var closedAt time.Time
	if err := pool.QueryRow(context.Background(), `SELECT resolved_at FROM report_conversations WHERE conversation_id=$1`, first).Scan(&closedAt); err != nil || !closedAt.Equal(resolvedAt) {
		t.Fatalf("a close moved the resolve from %s to %s (%v)", resolvedAt, closedAt, err)
	}
	patch(first, map[string]any{"status": "open"})
	step("a reopen", first, "answered unresolved")

	if response := request(t, api, http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": []string{first, second}, "changes": map[string]any{"status": "resolved"}}, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("bulk resolve: %d %s", response.Code, response.Body.String())
	}
	step("a bulk resolve", second, "waiting resolved")

	if response := request(t, api, http.MethodPut, "/api/v1/conversations/spam", map[string]any{"ids": []string{second}, "spam": true}, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("spam: %d %s", response.Code, response.Body.String())
	}
	step("Spam", second, "absent")
	if response := request(t, api, http.MethodPut, "/api/v1/conversations/spam", map[string]any{"ids": []string{second}, "spam": false}, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("not spam: %d %s", response.Code, response.Body.String())
	}
	step("back from Spam", second, "waiting resolved")

	var incoming string
	if err := pool.QueryRow(context.Background(), `SELECT id::text FROM messages WHERE conversation_id=$1 AND kind='incoming'`, third).Scan(&incoming); err != nil {
		t.Fatal(err)
	}
	if response := request(t, api, http.MethodPost, "/api/v1/conversations/"+third+"/messages/move",
		map[string]any{"message_ids": []string{incoming}, "to": map[string]any{"conversation_id": first}, "close_source": true}, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", response.Code, response.Body.String())
	}
	step("a merge", third, "absent")

	// AI sends a reply by itself: the message is written first, the draft decided after, which the
	// conversation does not record (the worker reads the decision).
	fourth := f.conversation(reportConversation{created: created})
	step("a new conversation", fourth, "waiting unresolved")
	draft := f.id(`INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,ready_at,reply_needed,auto_send_candidate,would_auto_send,auto_send_at)
		VALUES($1,$2,'ready',true,'Try this',now(),true,true,true,now()) RETURNING id::text`, workspace, fourth)
	f.exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body,ai_draft_id) VALUES($1,$2,'outgoing','Try this',$3)`, workspace, fourth, draft)
	f.exec(`UPDATE conversations SET updated_at=now() WHERE id=$1`, fourth)
	step("the auto reply's message", fourth, "answered unresolved")
	f.exec(`UPDATE ai_drafts SET outcome='auto_sent',decided_at=now(),auto_check_wanted=false WHERE id=$1`, draft)
	step("the auto reply's decision", fourth, "ai unresolved")

	// The assignee and the tags the facts keep follow every way they change: a bulk assign, a tag put on,
	// an assignee set without touching updated_at (as an import or an arrival rule may), and a tag deleted
	// with every conversation it was on.
	owner := func(conversation string) string {
		t.Helper()
		var assignee, tags string
		if err := pool.QueryRow(context.Background(), `SELECT COALESCE(assignee_id::text,'-'),array_to_string(tag_ids,',') FROM report_conversations WHERE conversation_id=$1`, conversation).Scan(&assignee, &tags); err != nil {
			t.Fatal(err)
		}
		return assignee + "|" + tags
	}
	xena := f.agent("Xena", false)
	billing := f.tag("billing")
	if response := request(t, api, http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": []string{fourth}, "changes": map[string]any{"assignee_id": xena}}, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("bulk assign: %d %s", response.Code, response.Body.String())
	}
	if response := request(t, api, http.MethodPut, "/api/v1/conversations/"+fourth+"/tags/"+billing, nil, admin, nil); response.Code/100 != 2 {
		t.Fatalf("tag: %d %s", response.Code, response.Body.String())
	}
	runReportWorker(t, pool)
	if got := owner(fourth); got != xena+"|"+billing {
		t.Fatalf("after a bulk assign and a tag: %s", got)
	}
	f.exec(`UPDATE conversations SET assignee_id=NULL WHERE id=$1`, fourth)
	if response := request(t, api, http.MethodDelete, "/api/v1/tags/"+billing, nil, admin, nil); response.Code/100 != 2 {
		t.Fatalf("delete tag: %d %s", response.Code, response.Body.String())
	}
	var foreign int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM report_changes WHERE conversation_id=$1 AND workspace_id<>$2`, fourth, workspace).Scan(&foreign); err != nil || foreign != 0 {
		t.Fatalf("a change was queued under another workspace: %d (%v)", foreign, err)
	}
	runReportWorker(t, pool)
	if got := owner(fourth); got != "-|" {
		t.Fatalf("after an unassign without updated_at and a deleted tag: %s", got)
	}
	var left int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM report_changes WHERE workspace_id=$1`, workspace).Scan(&left); err != nil || left != 0 {
		t.Fatalf("the refresh left %d queued changes (%v)", left, err)
	}
}

// reportPeriodEdges: a period holds its first instant, 00:00 of from in the workspace's timezone, and not
// 00:00 of the day after to, for the counts and for the lists they open.
func reportPeriodEdges(t *testing.T, api http.Handler, admin string, f *teamReportSeed, pool *pgxpool.Pool, last time.Time) {
	t.Helper()
	first := last.AddDate(0, 0, -2)
	after := last.AddDate(0, 0, 1)
	edge := f.tag("edge")
	atStart := f.conversation(reportConversation{created: first.UTC(), reply: time.Minute, tags: []string{edge}})
	atEnd := f.conversation(reportConversation{created: first.Add(time.Hour).UTC(), reply: time.Minute, tags: []string{edge},
		moves: []statusMove{{"resolved", after.UTC()}}})
	inside := f.conversation(reportConversation{created: first.Add(2 * time.Hour).UTC(), reply: time.Minute, tags: []string{edge},
		moves: []statusMove{{"resolved", after.Add(-time.Microsecond).UTC()}}})
	beforeStart := f.conversation(reportConversation{created: first.Add(-time.Microsecond).UTC(), reply: time.Minute, tags: []string{edge}})
	// Written now (as a reply or a status change would be), so the next refresh counts them.
	f.exec(`UPDATE conversations SET updated_at=now() WHERE id=ANY($1::uuid[])`, []string{atStart, atEnd, inside, beforeStart})
	runReportWorker(t, pool)
	span := first.Format(time.DateOnly) + ":" + last.Format(time.DateOnly)
	list := func(report string) []string {
		t.Helper()
		code, ids := listedIDs(t, api, admin, "report="+url.QueryEscape(report))
		if code != http.StatusOK {
			t.Fatalf("report=%s: %d", report, code)
		}
		return ids
	}
	contains := func(ids []string, id string) bool { return slices.Contains(ids, id) }
	created, resolved := list("created:"+span), list("resolved:"+span)
	if !contains(created, atStart) || contains(created, beforeStart) {
		t.Errorf("created at 00:00 of from listed %v, at 1µs before listed %v", contains(created, atStart), contains(created, beforeStart))
	}
	if !contains(resolved, inside) || contains(resolved, atEnd) {
		t.Errorf("resolved 1µs before the end listed %v, at 00:00 after to listed %v", contains(resolved, inside), contains(resolved, atEnd))
	}
	report := readTeamReport(t, api, admin, "from="+first.Format(time.DateOnly)+"&to="+last.Format(time.DateOnly))
	if report.Total.Created != len(created) || report.Total.Resolved != len(resolved) || report.Total.Resolved != 1 {
		t.Errorf("counts created %d resolved %d, lists %d and %d", report.Total.Created, report.Total.Resolved, len(created), len(resolved))
	}
	// The tag rows cut the period the same way: the three created from 00:00 of from, the one resolved
	// before 00:00 of the day after to.
	found := false
	for _, row := range report.ByTag {
		if row.Tag != nil && row.Tag.ID == edge {
			found = true
			if row.Created != 3 || row.Resolved != 1 {
				t.Errorf("tag at the edges: created %d resolved %d, want 3 and 1", row.Created, row.Resolved)
			}
		}
	}
	if !found {
		t.Errorf("no row for the tag at the edges: %+v", report.ByTag)
	}
}

// Until the first count of a workspace's history ends, the report says so (ready false) and the file and
// the lists a count opens are refused with when to try again, never a report of zeros.
func TestTeamReportSaysItIsStillCountingInsteadOfZeros(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Report Counting Desk", "admin@report-counting.example.com")
	workspace := workspaceID(t, api, admin)
	f := newTeamReportSeed(t, pool, workspace)
	f.conversation(reportConversation{created: time.Now().UTC().Add(-time.Hour)})
	if report := readTeamReport(t, api, admin, ""); report.Ready || report.UpdatedAt != nil {
		t.Fatalf("before the first count = %+v", report)
	}
	today := time.Now().UTC().Format(time.DateOnly)
	for _, path := range []string{"/api/v1/results/report/export.csv", "/api/v1/conversations?report=" + url.QueryEscape("created:"+today+":"+today)} {
		response := request(t, api, http.MethodGet, path, nil, admin, nil)
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "report_not_ready") || !strings.Contains(response.Body.String(), "Try again") {
			t.Errorf("%s before the first count = %d %s", path, response.Code, response.Body.String())
		}
	}
	runReportWorker(t, pool)
	if response := request(t, api, http.MethodGet, "/api/v1/results/report/export.csv", nil, admin, nil); response.Code != http.StatusOK {
		t.Errorf("CSV after the first count = %d %s", response.Code, response.Body.String())
	}
}
