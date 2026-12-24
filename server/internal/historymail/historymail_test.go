package historymail_test

import (
	"context"
	"errors"
	"io"
	"mime/quotedprintable"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/historymail"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

type sent struct{ to, message string }

type mailer struct {
	mu   sync.Mutex
	sent []sent
	// failures is how many sends the relay puts off before it takes mail again.
	failures int
}

func (m *mailer) Send(_ context.Context, _, _ string, to []string, message []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failures > 0 {
		m.failures--
		return errors.New("421 try again later")
	}
	decoded, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(string(message))))
	if err != nil {
		return err
	}
	m.sent = append(m.sent, sent{to: strings.Join(to, ","), message: string(decoded)})
	return nil
}

// take returns what was sent since the last take.
func (m *mailer) take() []sent {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.sent
	m.sent = nil
	return out
}

type env struct {
	t         *testing.T
	pool      *pgxpool.Pool
	workspace string
	mail      *mailer
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := databasetest.Pool(t)
	if err := database.Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	e := env{t: t, pool: pool, mail: &mailer{}}
	e.workspace = e.addWorkspace("Acme Support", "owner@acme.example")
	return e
}

func (e env) addWorkspace(name, admin string) string {
	e.t.Helper()
	workspace, _, err := auth.New(e.pool, "https://desk.example.com").CreateWorkspace(context.Background(), name, admin)
	if err != nil {
		e.t.Fatal(err)
	}
	return workspace.ID
}

func (e env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
}

func (e env) service(now time.Time, billing bool) *historymail.Service {
	return historymail.New(historymail.Config{DB: database.New(e.pool), Mailer: e.mail, From: "noreply@mail.example.com",
		Origin: "https://desk.example.com", Billing: billing, Now: func() time.Time { return now }})
}

func (e env) run(now time.Time, billing bool) []sent {
	e.t.Helper()
	if _, err := e.service(now, billing).RunOnce(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	return e.mail.take()
}

// imported gives the workspace a finished import whose questions were read at read, and counts its history.
func (e env) imported(workspace string, read time.Time) {
	e.t.Helper()
	e.exec(`INSERT INTO results_state(workspace_id,baseline_source,baseline_anchor_at,baseline_import_status)
		VALUES($1,'freshdesk:account:1',$2,'OK') ON CONFLICT (workspace_id) DO UPDATE SET baseline_source=EXCLUDED.baseline_source,
		baseline_anchor_at=EXCLUDED.baseline_anchor_at,baseline_import_status='OK'`, workspace, read)
	e.exec(`INSERT INTO kb_import_reads(workspace_id,source,window_from,window_to,conversations,read_at)
		VALUES($1,'freshdesk:account:1',$2::timestamptz - interval '90 days',$2,40,$2)
		ON CONFLICT (workspace_id,source) DO UPDATE SET window_from=EXCLUDED.window_from,window_to=EXCLUDED.window_to,read_at=EXCLUDED.read_at`, workspace, read)
	worker := results.NewWorker(database.New(e.pool))
	worker.ReportEvery = time.Nanosecond
	if _, err := worker.RunOnce(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func TestHistoryReadyIsMailedOnceToThoseWhoShareResults(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()
	e.exec(`INSERT INTO agents(workspace_id,email,display_name,role) VALUES($1,'reader@acme.example','Reader','agent')`, e.workspace)
	// An admin who left gets nothing.
	e.exec(`INSERT INTO agents(workspace_id,email,display_name,role) VALUES($1,'gone@acme.example','Gone','admin')`, e.workspace)
	e.exec(`UPDATE agents SET deactivated_at=now() WHERE workspace_id=$1 AND email='gone@acme.example'`, e.workspace)
	// A workspace of the same name gets nothing of the first one.
	other := e.addWorkspace("Other Support", "owner@other.example")
	e.exec(`UPDATE workspaces SET name='Acme Support' WHERE id=$1`, other)
	if got := e.run(now, false); len(got) != 0 {
		t.Fatalf("without an import: %+v", got)
	}
	e.imported(e.workspace, now.Add(-time.Hour))

	// Two servers at once send one mail.
	var wait sync.WaitGroup
	for range 2 {
		wait.Go(func() {
			if _, err := e.service(now, false).RunOnce(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	got := e.mail.take()
	if len(got) != 1 || got[0].to != "owner@acme.example" || !strings.Contains(got[0].message, "Acme Support") ||
		!strings.Contains(got[0].message, "/results?view=history") || !strings.Contains(got[0].message, "Freshdesk") {
		t.Fatalf("sent = %+v", got)
	}
	if again := e.run(now.Add(time.Hour), false); len(again) != 0 {
		t.Fatalf("mailed twice: %+v", again)
	}
}

func TestHistoryReadyIsNotMailedForAnOldReadOrWhileABacktestRuns(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()
	e.imported(e.workspace, now.Add(-72*time.Hour))
	if got := e.run(now, false); len(got) != 0 {
		t.Fatalf("a read of three days ago: %+v", got)
	}
	e.exec(`INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,
			draft_source,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,started_at)
		VALUES($1,'running','manual','current',20,20,41,41,'server','AI','model','low','server','AI','model','v1',now())`, e.workspace)
	e.imported(e.workspace, now.Add(-time.Hour))
	if got := e.run(now, false); len(got) != 0 {
		t.Fatalf("while a backtest runs: %+v", got)
	}
}

func TestOldDeskRenewalIsMailedAWeekBeforeInTheWorkspaceTimezone(t *testing.T) {
	e := newEnv(t)
	e.exec(`UPDATE workspaces SET timezone='Pacific/Auckland' WHERE id=$1`, e.workspace)
	e.exec(`INSERT INTO results_history_settings(workspace_id,old_desk_renews_on) VALUES($1,'2027-03-20')`, e.workspace)
	auckland, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2027, 3, 13, 0, 0, 0, 0, auckland).UTC()
	if got := e.run(day.Add(-time.Second), false); len(got) != 0 {
		t.Fatalf("eight days before: %+v", got)
	}
	// A relay that puts the mail off gets it again at the next pass, once.
	e.mail.failures = 1
	if got := e.run(day, false); len(got) != 0 {
		t.Fatalf("while the relay is away: %+v", got)
	}
	got := e.run(day, false)
	if len(got) != 1 || !strings.Contains(got[0].message, "March 20") || !strings.Contains(got[0].message, "/results?view=history") {
		t.Fatalf("seven days before: %+v", got)
	}
	if again := e.run(day.Add(24*time.Hour), false); len(again) != 0 {
		t.Fatalf("mailed twice: %+v", again)
	}
	// A new date is a new reminder; a cancelled desk gets none.
	e.exec(`UPDATE results_history_settings SET old_desk_renews_on='2027-03-18' WHERE workspace_id=$1`, e.workspace)
	if got := e.run(day.Add(24*time.Hour), false); len(got) != 1 {
		t.Fatalf("a changed date: %+v", got)
	}
	e.exec(`UPDATE results_history_settings SET old_desk_renews_on='2027-03-19', old_desk_cancelled_at=now() WHERE workspace_id=$1`, e.workspace)
	if got := e.run(day.Add(24*time.Hour), false); len(got) != 0 {
		t.Fatalf("after cancelling: %+v", got)
	}
	e.exec(`UPDATE results_history_settings SET old_desk_renews_on='2027-03-17', old_desk_cancelled_at=NULL WHERE workspace_id=$1`, e.workspace)
	if got := e.run(time.Date(2027, 3, 18, 1, 0, 0, 0, auckland).UTC(), false); len(got) != 0 {
		t.Fatalf("after the date: %+v", got)
	}
}

func TestLockedWorkspacesGetNoHistoryMail(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()
	e.exec(`UPDATE workspaces SET trial_ends_at=$2 WHERE id=$1`, e.workspace, now.Add(-24*time.Hour))
	e.exec(`INSERT INTO results_history_settings(workspace_id,old_desk_renews_on) VALUES($1,$2)`, e.workspace, now.AddDate(0, 0, 3))
	if got := e.run(now, true); len(got) != 0 {
		t.Fatalf("locked: %+v", got)
	}
}

func TestPlanRenewalCarriesTheMeasuredMonth(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()
	end := now.Add(48 * time.Hour)
	e.exec(`INSERT INTO workspace_billing(workspace_id,polar_subscription_id,plan,polar_customer_id,status,current_period_end,source_modified_at,operator_told_at)
		VALUES($1,'sub_1','team','cus_1','active',$2,now(),now())`, e.workspace, end)
	if got := e.run(now, true); len(got) != 0 {
		t.Fatalf("with nothing measured: %+v", got)
	}
	// Reading the results is not paying for them: only who manages billing is told of a renewal.
	e.exec(`INSERT INTO agents(workspace_id,email,display_name,role) VALUES($1,'reader@acme.example','Reader','agent')`, e.workspace)
	e.avoidedRequest(now.Add(-24 * time.Hour))
	e.exec(`UPDATE workspace_billing SET cancel_at_period_end=true WHERE workspace_id=$1`, e.workspace)
	if got := e.run(now, true); len(got) != 0 {
		t.Fatalf("a cancelled plan: %+v", got)
	}
	e.exec(`UPDATE workspace_billing SET cancel_at_period_end=false WHERE workspace_id=$1`, e.workspace)
	if got := e.run(now, false); len(got) != 0 {
		t.Fatalf("a server without billing: %+v", got)
	}
	got := e.run(now, true)
	if len(got) != 1 || got[0].to != "owner@acme.example" || !strings.Contains(got[0].message, "1 request") || !strings.Contains(got[0].message, "/settings/billing") {
		t.Fatalf("sent = %+v", got)
	}
	if again := e.run(now.Add(time.Hour), true); len(again) != 0 {
		t.Fatalf("mailed twice: %+v", again)
	}
}

// avoidedRequest records a customer a suggested article answered.
func (e env) avoidedRequest(at time.Time) {
	e.t.Helper()
	ctx := context.Background()
	s := store.New(e.pool)
	collection, err := s.CreateKBCollection(ctx, e.workspace, store.Actor{}, store.KBCollectionInput{Name: "Help"})
	if err != nil {
		e.t.Fatal(err)
	}
	article, err := s.CreateKBArticle(ctx, e.workspace, store.Actor{}, store.KBArticleInput{CollectionID: collection.ID, Title: "Reset", BodyMD: "Open Settings.", Status: "published"})
	if err != nil {
		e.t.Fatal(err)
	}
	e.exec(`INSERT INTO help_centers(workspace_id) SELECT $1 WHERE NOT EXISTS (SELECT 1 FROM help_centers WHERE workspace_id=$1)`, e.workspace)
	e.exec(`INSERT INTO kb_requests_avoided(workspace_id,nonce_hash,kb_article_id,help_center_id,via,created_at)
		SELECT $1,sha256('one'::bytea),$2,h.id,'web_form',$3 FROM help_centers h WHERE h.workspace_id=$1 LIMIT 1`, e.workspace, article.ID, at)
}
