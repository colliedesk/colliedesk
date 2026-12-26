package importjobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/importjobs"
)

const peopleSource = "freshdesk:account:777"

// previewWithAgents runs a preview through the worker with Alice (the workspace admin's email) and Bob.
func (e *env) previewWithAgents(t *testing.T) importjobs.Job {
	t.Helper()
	var adminEmail string
	if err := e.pool.QueryRow(context.Background(), `SELECT email FROM agents WHERE id=$1`, e.a.agentID).Scan(&adminEmail); err != nil {
		t.Fatal(err)
	}
	job := e.preview(t, e.a)
	w := e.worker(t, e.keys)
	importjobs.StubImporter(w, nil, func(context.Context, freshdesk.Options) (*freshdesk.PreviewResult, error) {
		return &freshdesk.PreviewResult{Domain: "acme.freshdesk.com", AccountID: 777, Source: peopleSource, Agents: []freshdesk.PreviewAgent{
			{ID: 101, Name: "Alice", Email: adminEmail, Active: true}, {ID: 102, Name: "Bob", Email: "bob@old.example", Active: false},
		}}, nil
	}, nil)
	tick(t, w)
	return job
}

// seedImported writes what an import of the account leaves for agent 102: two replies and two tickets
// assigned to them, one of which a person reassigned since. It returns the reassigned ticket's agent.
func (e *env) seedImported(t *testing.T) (other string) {
	t.Helper()
	e.exec(t, `INSERT INTO agents(workspace_id,email,role) VALUES($1,'carol@acme.example','agent')`, e.a.id)
	if err := e.pool.QueryRow(context.Background(), `SELECT id::text FROM agents WHERE email='carol@acme.example'`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `WITH c AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Customer','customer@example.com') RETURNING id),
		conv AS (INSERT INTO conversations(workspace_id,contact_id,subject,assignee_id,origin,channel)
			SELECT $1,c.id,'Ticket '||n,CASE WHEN n=2 THEN $2::uuid END,jsonb_build_object('system','freshdesk','external_id',n::text,'responder_external_id','102'),'imported'
			FROM c, generate_series(1,2) n RETURNING id, origin->>'external_id' AS ext),
		ledger AS (INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) SELECT $1,$3,'ticket',ext,id,'done' FROM conv),
		msg AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,author_name,origin)
			SELECT $1,conv.id,'outgoing','Hello','Bob',jsonb_build_object('system','freshdesk','external_id','70'||conv.ext,'kind','reply','author_external_id','102') FROM conv RETURNING id, origin->>'external_id' AS ext)
		INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) SELECT $1,$3,'conversation',ext,id,'done' FROM msg`, e.a.id, other, peopleSource)
	return other
}

func (e *env) authors(t *testing.T) (linked, assigned int, assignees map[string]int) {
	t.Helper()
	ctx := context.Background()
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE workspace_id=$1 AND author_agent_id=$2`, e.a.id, e.a.agentID).Scan(&linked); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM conversations WHERE workspace_id=$1 AND assignee_id=$2`, e.a.id, e.a.agentID).Scan(&assigned); err != nil {
		t.Fatal(err)
	}
	return linked, assigned, nil
}

func TestThePreviewListsTheFreshdeskAgentsAndLinksTheOnesWithTheSameEmail(t *testing.T) {
	e := newEnv(t, true)
	job := e.previewWithAgents(t)
	people, err := e.service.People(context.Background(), e.a.id, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 2 || people[0].ExternalID != "101" || people[0].LinkedAgentID == nil || *people[0].LinkedAgentID != e.a.agentID || !people[0].LinkedByEmail ||
		people[1].ExternalID != "102" || people[1].LinkedAgentID != nil {
		t.Fatalf("people = %+v", people)
	}
}

func TestLinkingAFreshdeskAgentMovesTheirImportedRepliesAndTicketsAndUnlinkingTakesThemBack(t *testing.T) {
	e := newEnv(t, true)
	job := e.previewWithAgents(t)
	other := e.seedImported(t)
	w := e.worker(t, e.keys)
	person, err := e.service.Link(context.Background(), e.a.id, job.ID, "102", e.a.agentID)
	if err != nil || !person.Pending || person.LinkedAgentID == nil {
		t.Fatalf("link = %+v, %v", person, err)
	}
	tick(t, w)
	linked, assigned, _ := e.authors(t)
	if linked != 2 || assigned != 1 {
		t.Fatalf("after the link: %d replies, %d tickets of the agent; want 2 and 1 (a person reassigned the other)", linked, assigned)
	}
	var stillOther int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM conversations WHERE assignee_id=$1`, other).Scan(&stillOther); err != nil || stillOther != 1 {
		t.Fatalf("the reassigned ticket moved: %d (%v)", stillOther, err)
	}
	people, _ := e.service.People(context.Background(), e.a.id, job.ID)
	if people[1].Pending {
		t.Fatalf("the link is still pending after the worker ran: %+v", people[1])
	}

	if _, err := e.service.Unlink(context.Background(), e.a.id, job.ID, "102"); err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	if linked, assigned, _ := e.authors(t); linked != 0 || assigned != 0 {
		t.Fatalf("after the unlink: %d replies, %d tickets; want 0 and 0", linked, assigned)
	}
	var names int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE workspace_id=$1 AND author_name='Bob'`, e.a.id).Scan(&names); err != nil || names != 2 {
		t.Fatalf("the replies lost the Freshdesk name: %d (%v)", names, err)
	}
}

func TestAnAgentWhoJoinsIsLinkedToTheFreshdeskAgentWithTheirEmail(t *testing.T) {
	e := newEnv(t, true)
	job := e.previewWithAgents(t)
	e.seedImported(t)
	e.exec(t, `INSERT INTO agents(workspace_id,email,role) VALUES($1,'BOB@old.example','agent')`, e.a.id)
	var bob string
	if err := e.pool.QueryRow(context.Background(), `SELECT id::text FROM agents WHERE email='BOB@old.example'`).Scan(&bob); err != nil {
		t.Fatal(err)
	}
	n, err := e.service.LinkByEmail(context.Background(), e.a.id, bob, "BOB@old.example")
	if err != nil || n != 1 {
		t.Fatalf("linked %d, %v", n, err)
	}
	tick(t, e.worker(t, e.keys))
	var replies int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE author_agent_id=$1`, bob).Scan(&replies); err != nil || replies != 2 {
		t.Fatalf("Bob's replies = %d (%v)", replies, err)
	}
	people, _ := e.service.People(context.Background(), e.a.id, job.ID)
	if !people[1].LinkedByEmail {
		t.Fatalf("people = %+v", people)
	}
}

func TestPeopleOfAnotherWorkspaceCannotBeSeenOrLinked(t *testing.T) {
	e := newEnv(t, true)
	job := e.previewWithAgents(t)
	ctx := context.Background()
	if _, err := e.service.People(ctx, e.b.id, job.ID); !errors.Is(err, importjobs.ErrNotFound) {
		t.Errorf("people: %v", err)
	}
	if _, err := e.service.Link(ctx, e.b.id, job.ID, "102", e.b.agentID); !errors.Is(err, importjobs.ErrNotFound) {
		t.Errorf("link: %v", err)
	}
	if _, err := e.service.Unlink(ctx, e.b.id, job.ID, "101"); !errors.Is(err, importjobs.ErrNotFound) {
		t.Errorf("unlink: %v", err)
	}
	// An agent of another workspace is not an agent to link to.
	if _, err := e.service.Link(ctx, e.a.id, job.ID, "102", e.b.agentID); !errors.Is(err, importjobs.ErrAgent) {
		t.Errorf("link to another workspace's agent: %v", err)
	}
	if n, err := e.service.LinkByEmail(ctx, e.b.id, e.b.agentID, "bob@old.example"); err != nil || n != 0 {
		t.Errorf("link by email in another workspace: %d, %v", n, err)
	}
	if _, err := e.service.Link(ctx, e.a.id, job.ID, "999", e.a.agentID); !errors.Is(err, importjobs.ErrNotFound) {
		t.Errorf("unknown Freshdesk agent: %v", err)
	}
}

func TestAnUnlinkAPersonMadeIsNotUndoneByTheirNextSignIn(t *testing.T) {
	e := newEnv(t, true)
	job := e.previewWithAgents(t)
	var email string
	if err := e.pool.QueryRow(context.Background(), `SELECT email FROM agents WHERE id=$1`, e.a.agentID).Scan(&email); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.Unlink(context.Background(), e.a.id, job.ID, "101"); err != nil {
		t.Fatal(err)
	}
	if n, err := e.service.LinkByEmail(context.Background(), e.a.id, e.a.agentID, email); err != nil || n != 0 {
		t.Fatalf("a sign-in linked %d again (%v)", n, err)
	}
	// After the import ran, a new preview of the account does not link them again either.
	e.exec(t, `UPDATE import_jobs SET state='finished', status='OK', started_at=now(), sealed_key=NULL, sealed_key_id=NULL WHERE id=$1`, job.ID)
	e.previewWithAgents(t)
	people, _ := e.service.People(context.Background(), e.a.id, job.ID)
	if people[0].LinkedAgentID != nil {
		t.Fatalf("people = %+v", people)
	}
}

func TestTheFreshdeskAgentsGoWithAPreviewNobodyStartedAndWithAnUndo(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	count := func() int {
		var n int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM import_people WHERE workspace_id=$1`, e.a.id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	job := e.previewWithAgents(t)
	if _, err := e.service.Cancel(ctx, e.a.id, job.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 0 {
		t.Fatalf("a discarded preview left %d Freshdesk agents", n)
	}
	job = e.previewWithAgents(t)
	e.exec(t, `UPDATE import_jobs SET updated_at=now()-interval '61 minutes' WHERE id=$1`, job.ID)
	tick(t, e.worker(t, e.keys))
	if n := count(); n != 0 {
		t.Fatalf("an expired preview left %d Freshdesk agents", n)
	}
	job = e.previewWithAgents(t)
	e.exec(t, `UPDATE import_jobs SET state='finished', status='OK', started_at=now(), sealed_key=NULL, sealed_key_id=NULL WHERE id=$1`, job.ID)
	// A new preview of the same account, discarded, keeps the agents of the import.
	other := e.previewWithAgents(t)
	if _, err := e.service.Cancel(ctx, e.a.id, other.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 2 {
		t.Fatalf("the agents of a finished import went with another preview: %d", n)
	}
	undo, err := e.service.Undo(ctx, e.a.id, e.a.agentID, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	w := e.worker(t, e.keys)
	groups := make([]string, 23)
	for i := range groups {
		groups[i] = fmt.Sprintf("Kept %02d", i+1)
	}
	importjobs.StubImporter(w, nil, nil, func(_ context.Context, o freshdesk.UndoOptions) (freshdesk.UndoResult, error) {
		return freshdesk.UndoResult{Source: o.Source, KeptGroups: groups}, nil
	})
	tick(t, w)
	if got := e.get(t, undo.ID); got.State != importjobs.StateFinished {
		t.Fatalf("undo = %+v", got)
	}
	// The report names the first 20 kept groups and counts them all; the Markdown names every one.
	raw, markdown, _, err := e.service.Report(ctx, e.a.id, undo.ID)
	var report freshdesk.UndoResult
	if err != nil || markdown == nil || json.Unmarshal(raw, &report) != nil {
		t.Fatalf("undo report = %s, %v", raw, err)
	}
	if len(report.KeptGroups) != 20 || report.KeptGroupsTotal != 23 || !strings.Contains(*markdown, "Kept 23") {
		t.Fatalf("kept groups = %d of %d\n%s", len(report.KeptGroups), report.KeptGroupsTotal, *markdown)
	}
	if n := count(); n != 0 {
		t.Fatalf("the undo left %d Freshdesk agents", n)
	}
}

func TestAnUndoOfTheAccountReleasesTheAgentsOfItsEarlierStoppedImportsToo(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	stopped := e.previewWithAgents(t)
	e.exec(t, `UPDATE import_jobs SET state='cancelled', phase='full', started_at=now()-interval '1 hour', sealed_key=NULL, sealed_key_id=NULL WHERE id=$1`, stopped.ID)
	done := e.previewWithAgents(t)
	e.exec(t, `UPDATE import_jobs SET state='finished', status='OK', phase='full', started_at=now()-interval '30 minutes', sealed_key=NULL, sealed_key_id=NULL WHERE id=$1`, done.ID)
	if _, err := e.service.Undo(ctx, e.a.id, e.a.agentID, done.ID); err != nil {
		t.Fatal(err)
	}
	w := e.worker(t, e.keys)
	importjobs.StubImporter(w, nil, nil, func(_ context.Context, o freshdesk.UndoOptions) (freshdesk.UndoResult, error) {
		return freshdesk.UndoResult{Source: o.Source}, nil
	})
	tick(t, w)
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM import_people WHERE workspace_id=$1`, e.a.id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("after the undo of the account %d Freshdesk agents stay (%v)", n, err)
	}
}

// A shutdown, or the heartbeat finding the claim the end released, cancels the run right after the undo
// ended; the agents of the account still go with it.
func TestTheAgentsGoWithAnUndoEvenWhenTheRunIsCancelledAsItEnds(t *testing.T) {
	e := newEnv(t, true)
	job := e.previewWithAgents(t)
	e.exec(t, `UPDATE import_jobs SET state='finished', status='OK', started_at=now(), sealed_key=NULL, sealed_key_id=NULL WHERE id=$1`, job.ID)
	undo, err := e.service.Undo(context.Background(), e.a.id, e.a.agentID, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := e.worker(t, e.keys)
	importjobs.StubImporter(w, nil, nil, func(_ context.Context, o freshdesk.UndoOptions) (freshdesk.UndoResult, error) {
		cancel()
		return freshdesk.UndoResult{Source: o.Source}, nil
	})
	if err := w.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	w.Wait()
	if got := e.get(t, undo.ID); got.State != importjobs.StateFinished {
		t.Fatalf("undo = %+v", got)
	}
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM import_people WHERE workspace_id=$1`, e.a.id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the undo left %d Freshdesk agents (%v)", n, err)
	}
}

// An import that ended is cancelled right after; the replies of its linked agents still get their link.
func TestTheLinksOfAFinishedImportApplyEvenWhenTheRunIsCancelledAsItEnds(t *testing.T) {
	e := newEnv(t, true)
	job := e.previewWithAgents(t)
	e.seedImported(t)
	// Bob was linked before the import wrote his replies; nothing is pending yet.
	e.exec(t, `UPDATE import_people SET linked_agent_id=$2, relink_pending=false WHERE workspace_id=$1 AND external_id='102'`, e.a.id, e.a.agentID)
	if _, err := e.service.Start(context.Background(), e.a.id, job.ID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := e.worker(t, e.keys)
	importjobs.StubImporter(w, func(_ context.Context, o freshdesk.Options) (*freshdesk.Report, error) {
		if o.Mode == freshdesk.ModeRecent {
			return &freshdesk.Report{Status: freshdesk.StatusInterim, Interim: true}, nil
		}
		cancel()
		return &freshdesk.Report{Status: freshdesk.StatusOK}, nil
	}, nil, nil)
	if err := w.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	w.Wait()
	if got := e.get(t, job.ID); got.State != importjobs.StateFinished {
		t.Fatalf("job = %+v", got)
	}
	tick(t, e.worker(t, e.keys))
	if linked, _, _ := e.authors(t); linked != 2 {
		t.Fatalf("%d replies of the linked agent; want 2", linked)
	}
}

// seedImportedGroup is what an import leaves for agent 102 in a group: a row waiting for an account, and
// a person the team added.
func (e *env) seedImportedGroup(t *testing.T) (group, carol string) {
	t.Helper()
	ctx := context.Background()
	e.exec(t, `INSERT INTO agents(workspace_id,email,role) VALUES($1,'carol@acme.example','agent'),($1,'dave@acme.example','agent')`, e.a.id)
	if err := e.pool.QueryRow(ctx, `SELECT id::text FROM agents WHERE email='carol@acme.example'`).Scan(&carol); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO agent_groups(workspace_id,name) VALUES($1,'Billing') RETURNING id::text`, e.a.id).Scan(&group); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `INSERT INTO agent_group_members(workspace_id,group_id,agent_id,source)
		SELECT $1,$2,id,'person' FROM agents WHERE email='dave@acme.example'`, e.a.id, group)
	e.exec(t, `INSERT INTO agent_group_waiting(workspace_id,group_id,source,external_id,name,email) VALUES($1,$2,$3,'102','Bob','bob@old.example')`,
		e.a.id, group, peopleSource)
	return group, carol
}

// groupMembers are the emails and sources of a group's people, and who it still waits for.
func (e *env) groupMembers(t *testing.T, group string) string {
	t.Helper()
	var members string
	if err := e.pool.QueryRow(context.Background(), `SELECT COALESCE(string_agg(entry,',' ORDER BY entry),'') FROM (
			SELECT a.email||':'||m.source AS entry FROM agent_group_members m JOIN agents a ON a.id=m.agent_id WHERE m.group_id=$1 AND m.removed_at IS NULL
			UNION SELECT 'waiting:'||email FROM agent_group_waiting WHERE group_id=$1 AND agent_id IS NULL AND dismissed_at IS NULL) people`,
		group).Scan(&members); err != nil {
		t.Fatal(err)
	}
	return members
}

func TestLinkingAPersonByHandMovesTheirGroups(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	job := e.previewWithAgents(t)
	group, carol := e.seedImportedGroup(t)
	w := e.worker(t, e.keys)
	link := func(agent string) {
		t.Helper()
		if _, err := e.service.Link(ctx, e.a.id, job.ID, "102", agent); err != nil {
			t.Fatal(err)
		}
		tick(t, w)
	}
	want := func(members string) {
		t.Helper()
		if got := e.groupMembers(t, group); got != members {
			t.Fatalf("members = %q, want %q", got, members)
		}
	}
	var admin string
	if err := e.pool.QueryRow(ctx, `SELECT email FROM agents WHERE id=$1`, e.a.agentID).Scan(&admin); err != nil {
		t.Fatal(err)
	}

	link(carol)
	want("carol@acme.example:import,dave@acme.example:person")
	link(e.a.agentID)
	want(admin + ":import,dave@acme.example:person")
	if _, err := e.service.Unlink(ctx, e.a.id, job.ID, "102"); err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	want("dave@acme.example:person,waiting:bob@old.example")

	// Someone the team added stays theirs through a link and an unlink.
	e.exec(t, `INSERT INTO agent_group_members(workspace_id,group_id,agent_id,source) VALUES($1,$2,$3,'person')`, e.a.id, group, carol)
	link(carol)
	link(e.a.agentID)
	want(admin + ":import,carol@acme.example:person,dave@acme.example:person")
}

// Two imported people linked to one agent: the membership stays while one of them still is.
func TestUnlinkingOneOfTwoPeopleOfAnAgentKeepsTheGroup(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	job := e.previewWithAgents(t)
	group, carol := e.seedImportedGroup(t)
	e.exec(t, `INSERT INTO import_people(workspace_id,source,external_id,name,email,active) VALUES($1,$2,'103','Robert','robert@old.example',true)`, e.a.id, peopleSource)
	e.exec(t, `INSERT INTO agent_group_waiting(workspace_id,group_id,source,external_id,name,email) VALUES($1,$2,$3,'103','Robert','robert@old.example')`,
		e.a.id, group, peopleSource)
	w := e.worker(t, e.keys)
	for _, person := range []string{"102", "103"} {
		if _, err := e.service.Link(ctx, e.a.id, job.ID, person, carol); err != nil {
			t.Fatal(err)
		}
		tick(t, w)
	}
	if _, err := e.service.Unlink(ctx, e.a.id, job.ID, "102"); err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	if got := e.groupMembers(t, group); got != "carol@acme.example:import,dave@acme.example:person,waiting:bob@old.example" {
		t.Fatalf("members = %q", got)
	}
}

// Linking an imported person moves their imported tickets to them, and unlinking takes them back:
// the import's work, which no webhook hears of.
func TestImportsSendNoWebhooks(t *testing.T) {
	e := newEnv(t, true)
	job := e.previewWithAgents(t)
	e.seedImported(t)
	databasetest.AddWebhook(t, e.pool, e.a.id)
	w := e.worker(t, e.keys)
	if _, err := e.service.Link(context.Background(), e.a.id, job.ID, "102", e.a.agentID); err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	if _, assigned, _ := e.authors(t); assigned != 1 {
		t.Fatalf("the link moved %d tickets, want 1", assigned)
	}
	if _, err := e.service.Unlink(context.Background(), e.a.id, job.ID, "102"); err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	if n := databasetest.QueuedWebhooks(t, e.pool, e.a.id); n != 0 {
		t.Fatalf("linking and unlinking queued %d deliveries", n)
	}
}
