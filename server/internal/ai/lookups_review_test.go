package ai_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/lookup"
	"github.com/colliedesk/colliedesk/server/internal/lookup/lookuptest"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The turns that may call a tool end while the server is still being read: the call is noted as
// failed and the draft is written without it.
func TestASlowToolListAtTheEndOfTheTurnsStillDrafts(t *testing.T) {
	l := newLookupEnv(t)
	l.service.SetLookupTimeouts(time.Second, 5*time.Second, time.Minute)
	l.stand.Intercept(func(_ http.ResponseWriter, _ *http.Request, body string) bool {
		if strings.Contains(body, `"tools/list"`) {
			time.Sleep(2 * time.Second)
		}
		return true
	})
	l.fake.Script(asks(lookupTool, `{}`), writes("Hello."))
	draft := l.draft(t)
	if draft.Status != "ready" || draft.Text == nil || *draft.Text != "Hello." || len(l.stand.Calls()) != 0 ||
		!reflect.DeepEqual(errorCodes(draft), []string{"timeout"}) || l.sent(t) != 0 {
		t.Fatalf("draft = %s %v, lookups %v", draft.Status, draft.ErrorCode, errorCodes(draft))
	}
}

// The address Colliedesk fills in is the contact's own, whatever characters it has.
func TestTheCustomersOwnAddressIsNeverRefused(t *testing.T) {
	for _, email := range []string{"o'brien@customer.example", "a&b=c/d@customer.example"} {
		l := newLookupEnv(t)
		conversation := l.conversation(t, l.a)
		if _, err := l.pool.Exec(context.Background(), `UPDATE contacts SET email=$1 WHERE workspace_id=$2`, email, l.a.id); err != nil {
			t.Fatal(err)
		}
		l.fake.Script(asks(lookupTool, `{}`), writes("Hello."))
		id := l.draftOn(t, l.a, conversation)
		l.tick(t)
		if draft := l.read(t, l.a, conversation, id); !reflect.DeepEqual(errorCodes(draft), []string{"ok"}) || l.stand.Calls()[0].Arguments["email"] != email {
			t.Fatalf("%s: lookups = %v", email, errorCodes(draft))
		}
	}
}

// Five calls sent and the model then busy: the next attempt reads their answers from the log.
func TestARetryAfterFiveLookupsStillReadsThem(t *testing.T) {
	l := newLookupEnv(t)
	l.stand.Add(lookuptest.Tool{Name: "get_order", ReadOnly: true, Schema: lookuptest.Object("order_id")})
	checked, err := l.service.CheckLookupServer(context.Background(), l.a.id, l.actor(l.a), l.server.ID)
	if err != nil {
		t.Fatal(err)
	}
	l.allow(t, l.a, checked, map[string]string{"get_order": ""})
	five := asks("Billing_get_order", `{"order_id":"1"}`, "Billing_get_order", `{"order_id":"2"}`, "Billing_get_order", `{"order_id":"3"}`,
		"Billing_get_order", `{"order_id":"4"}`, "Billing_get_order", `{"order_id":"5"}`)
	busy := aiprovider.FakeReply{Err: &aiprovider.Error{Code: aiprovider.ErrorOverloaded, Status: 529}}
	l.fake.Script(five, busy, five, writes("Hello."))
	conversation := l.conversation(t, l.a)
	id := l.draftOn(t, l.a, conversation)
	l.tick(t)
	before := len(l.fake.Requests())
	l.clock.Add(10 * time.Minute)
	l.tick(t)
	draft := l.read(t, l.a, conversation, id)
	if first := l.fake.Requests()[before]; first.NoMoreTools {
		t.Fatal("the next attempt may not call, so it cannot read what was looked up")
	}
	if draft.Status != "ready" || len(l.stand.Calls()) != 5 || !reflect.DeepEqual(errorCodes(draft), []string{"ok", "ok", "ok", "ok", "ok"}) {
		t.Fatalf("%s, %d calls, %v", draft.Status, len(l.stand.Calls()), errorCodes(draft))
	}
}

// An admin's "stop" holds for a draft already running: what is turned off is not called again.
func TestAToolTurnedOffWhileADraftRunsIsNotCalledAgain(t *testing.T) {
	off := false
	for name, change := range map[string]ai.LookupServerChange{
		"server turned off": {Enabled: &off},
		"tool disallowed":   {Tools: &[]ai.LookupToolChoice{}},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLookupEnv(t)
			answered := 0
			l.stand.Add(lookuptest.Tool{Name: "get_subscription", ReadOnly: true, Schema: lookuptest.Object("email", "n"),
				Answer: func(map[string]any) (*mcp.CallToolResult, error) {
					if answered++; answered == 1 {
						if _, err := l.service.UpdateLookupServer(context.Background(), l.a.id, l.actor(l.a), l.server.ID, change); err != nil {
							t.Error(err)
						}
					}
					return lookuptest.Text("x")
				}})
			checked, err := l.service.CheckLookupServer(context.Background(), l.a.id, l.actor(l.a), l.server.ID)
			if err != nil {
				t.Fatal(err)
			}
			l.allow(t, l.a, checked, map[string]string{"get_subscription": "email"})
			l.fake.Script(asks(lookupTool, `{"n":"1"}`), asks(lookupTool, `{"n":"2"}`), writes("Hello."))
			draft := l.draft(t)
			if len(l.stand.Calls()) != 1 || !reflect.DeepEqual(errorCodes(draft), []string{"ok", "changed"}) || l.sent(t) != 1 {
				t.Fatalf("%d calls, %v", len(l.stand.Calls()), errorCodes(draft))
			}
		})
	}
}

// One limit covers connecting and reading the tools when a server is added or checked.
func TestAServerThatDoesNotAnswerACheckEndsAtTheCallLimit(t *testing.T) {
	l := newLookupEnv(t)
	l.service.SetLookupTimeouts(time.Minute, 500*time.Millisecond, time.Minute)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	l.stand.Intercept(func(_ http.ResponseWriter, _ *http.Request, body string) bool {
		if strings.Contains(body, `"tools/list"`) {
			select {
			case <-release:
			case <-time.After(3 * time.Second):
			}
		}
		return true
	})
	checked, err := l.service.CheckLookupServer(context.Background(), l.a.id, l.actor(l.a), l.server.ID)
	if err != nil || checked.CheckStatus != "failing" || checked.CheckErrorCode == nil || *checked.CheckErrorCode != "timeout" {
		t.Fatalf("check = %v %+v", err, checked)
	}
	_, added := l.service.AddLookupServer(context.Background(), l.a.id, l.actor(l.a), ai.LookupServerInput{Label: "Other", URL: l.stand.URL(), AuthKind: "none"})
	var failed *ai.LookupCheckError
	if !errors.As(added, &failed) || failed.Code != lookup.Timeout {
		t.Fatalf("add = %v", added)
	}
}

// The contact's own address, repeated by a draft that looked them up, is no surprise when the newest
// message is proven to be theirs.
func TestTheContactsOwnAddressIsNotFlaggedOnAProvenLookup(t *testing.T) {
	reply := writes("We wrote to " + lookupCustomer + ". Or ask billing@vendor.example.")
	emails := func(draft ai.Draft) []string {
		var values []string
		for _, warning := range draft.Warnings {
			if warning.Kind == "email" {
				values = append(values, warning.Value)
			}
		}
		return values
	}
	for name, c := range map[string]struct {
		proven, looks bool
		want          []string
	}{
		"proven, looked up":   {true, true, []string{"billing@vendor.example"}},
		"unproven, looked up": {false, true, []string{lookupCustomer, "billing@vendor.example"}},
		"proven, no lookup":   {true, false, []string{lookupCustomer, "billing@vendor.example"}},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLookupEnv(t)
			conversation := l.conversation(t, l.a)
			l.message(t, l.a, conversation, lookupCustomer, "platform", "pass", c.proven)
			if c.looks {
				l.fake.Script(asks(lookupTool, `{}`), reply)
			} else {
				l.fake.Script(reply)
			}
			id := l.draftOn(t, l.a, conversation)
			l.tick(t)
			if got := emails(l.read(t, l.a, conversation, id)); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("email warnings = %v, want %v", got, c.want)
			}
		})
	}
}

// A deploy stops the worker while a tool is read or runs: nothing is recorded as the server's fault,
// and the next attempt asks again.
func TestAStoppingServerDoesNotRecordALookupAsFailed(t *testing.T) {
	for name, c := range map[string]struct {
		listing bool
		calls   int
	}{"while the tool runs": {false, 2}, "while the tools are read": {true, 1}} {
		t.Run(name, func(t *testing.T) {
			l := newLookupEnv(t)
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			release := make(chan struct{})
			defer close(release)
			var stopped sync.Once
			var armed atomic.Bool
			stopHere := func() {
				stopped.Do(func() {
					stop()
					select {
					case <-release:
					case <-time.After(time.Second):
					}
				})
			}
			l.stand.Add(lookuptest.Tool{Name: "get_subscription", ReadOnly: true, Answer: func(map[string]any) (*mcp.CallToolResult, error) {
				if !c.listing {
					stopHere()
				}
				return lookuptest.Text("Plan Pro")
			}})
			checked, err := l.service.CheckLookupServer(context.Background(), l.a.id, l.actor(l.a), l.server.ID)
			if err != nil {
				t.Fatal(err)
			}
			l.allow(t, l.a, checked, map[string]string{"get_subscription": "email"})
			l.stand.Intercept(func(_ http.ResponseWriter, _ *http.Request, body string) bool {
				if c.listing && armed.Load() && strings.Contains(body, `"tools/list"`) {
					stopHere()
				}
				return true
			})
			armed.Store(true)
			l.fake.Script(asks(lookupTool, `{}`), asks(lookupTool, `{}`), writes("Hello."))
			conversation := l.conversation(t, l.a)
			id := l.draftOn(t, l.a, conversation)
			if err := l.worker.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			l.worker.Wait()
			if n := l.count(t, `SELECT count(*) FROM ai_lookup_calls WHERE status<>'started'`); n != 0 {
				t.Fatalf("%d calls were given an outcome while the server stopped", n)
			}
			l.tick(t)
			draft := l.read(t, l.a, conversation, id)
			if draft.Status != "ready" || len(l.stand.Calls()) != c.calls || !reflect.DeepEqual(errorCodes(draft), []string{"ok"}) {
				t.Fatalf("%s, %d calls, %v", draft.Status, len(l.stand.Calls()), errorCodes(draft))
			}
		})
	}
}
