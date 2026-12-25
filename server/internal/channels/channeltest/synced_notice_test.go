package channeltest_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/channeltest"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// A conversation kept in sync with Freshdesk (#98) takes what its customer writes, but tells them
// nothing until the team switches: Freshdesk is still where they are answered. After the switch the
// notice goes out as usual.
func TestAReopenNoticeSkipsAConversationKeptInSyncUntilTheTeamSwitches(t *testing.T) {
	loop := channeltest.NewLoopback("loopback", channels.Async)
	loop.Defaults.Commands = map[string]channels.Command{"reopen": {Action: channels.ActionReopen, Match: channels.MatchWords, Phrases: []string{"not fixed"}}}
	loop.Defaults.Notices.Reopened = "{ref} is open again."
	d := newLoopDesk(t, loop)
	ctx := context.Background()
	year := d.clock.Year()
	next, start, startYear := int64(170), int64(170), year
	if _, err := d.store.SetNumberSeries(ctx, d.workspaceID, "ref", store.NumberSeriesInput{Format: ptr("REF-{yyyy}-{n:04}"), Next: &next, Start: &start, StartYear: &startYear}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.store.UpdateChannel(ctx, d.workspaceID, d.channel.ID, store.ChannelInput{Settings: []byte(`{"number_series":"ref"}`)}, store.ChannelActor{AgentID: d.agentID}); err != nil {
		t.Fatal(err)
	}
	d.send(t, channeltest.LoopbackEvent{ID: "s-1", From: "u1", Text: "the printer jams"})
	conversation := d.one(t, `SELECT id::text FROM conversations WHERE workspace_id=$1`)
	var job string
	if err := d.pool.QueryRow(ctx, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,options,status,report,started_at,full_pass_finished_at)
		VALUES($1,'import','freshdesk','synced.freshdesk.com','freshdesk:account:4242','syncing','sync','{"keep_in_sync":true}','OK','{}',now(),now()) RETURNING id::text`,
		d.workspaceID).Scan(&job); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{
		`UPDATE conversations SET status='resolved', origin='{"system":"freshdesk","external_id":"801"}' WHERE workspace_id=$1 AND id=$2::uuid`,
		`INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) VALUES($1,'freshdesk:account:4242','ticket','801',$2::uuid,'done')`,
	} {
		if _, err := d.pool.Exec(ctx, step, d.workspaceID, conversation); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	code := fmt.Sprintf("REF-%d-0170", year)
	notices := func() string {
		t.Helper()
		return d.one(t, `SELECT count(*)::text FROM messages WHERE workspace_id=$1 AND notice_kind='reopened'`)
	}
	*d.clock = d.clock.Add(time.Second)
	d.send(t, channeltest.LoopbackEvent{ID: "s-2", From: "u1", Text: "not fixed " + code + " still jams"})
	if got := d.one(t, `SELECT count(*)::text FROM messages WHERE workspace_id=$1 AND conversation_id=$2::uuid AND external_id='loopback:s-2'`, conversation); got != "1" {
		t.Fatalf("the customer's message on a synced conversation was kept %s times", got)
	}
	if notices() != "0" {
		t.Fatalf("a synced conversation told its customer: %s notices", notices())
	}
	// After the switch, the next one is told.
	if _, err := d.pool.Exec(ctx, `UPDATE import_jobs SET phase='switch', state='queued', switched_at=now() WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(ctx, `UPDATE conversations SET status='resolved' WHERE id=$1::uuid`, conversation); err != nil {
		t.Fatal(err)
	}
	*d.clock = d.clock.Add(time.Second)
	d.send(t, channeltest.LoopbackEvent{ID: "s-3", From: "u1", Text: "not fixed " + code + " again"})
	if notices() != "1" {
		t.Fatalf("notices after the switch = %s", notices())
	}
}
