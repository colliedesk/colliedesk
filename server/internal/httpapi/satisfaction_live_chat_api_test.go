package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// A rating request of a help chat conversation is emailed, with its links, even while the visitor is in
// the live chat: a chat line would carry no link (#120 Q7: ratings by email only).
func TestARatingRequestOfAHelpChatIsEmailedWhileTheVisitorIsHere(t *testing.T) {
	d := newLiveDesk(t, "Live Rating", nil)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "rita@example.com"})
	d.live(t, "", cookie)
	conversation := d.conversation(t)
	if got := via(d.reply(t, conversation, map[string]any{"body": "Here is your answer."})); got != "chat" {
		t.Fatalf("the team's reply went %s, want chat", got)
	}
	kbCall(t, d.api, http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"status": "resolved"}, d.admin, http.StatusOK, nil)
	if _, err := d.pool.Exec(context.Background(), `UPDATE satisfaction_surveys SET due_at=now()-interval '1 minute' WHERE conversation_id=$1`, conversation); err != nil {
		t.Fatal(err)
	}
	d.live(t, "", cookie)
	if sent, err := d.api.(*httpapi.Server).Store().SendDueSatisfactionSurveys(context.Background(), time.Now().UTC(), 50); err != nil || sent != 1 {
		t.Fatalf("sent %d: %v", sent, err)
	}
	message := queryString(t, d.pool, `SELECT message_id::text FROM satisfaction_surveys WHERE conversation_id=$1 AND state='sent'`, conversation)
	if kind := queryString(t, d.pool, `SELECT channel_type||':'||status FROM channel_outbox WHERE message_id=$1`, message); kind != "email:queued" {
		t.Fatalf("the rating request is on %s, want email:queued", kind)
	}
	if channel := queryString(t, d.pool, `SELECT channel_id::text FROM messages WHERE id=$1`, message); channel != d.emailChannel {
		t.Fatalf("the rating request went through %s, want the email channel %s", channel, d.emailChannel)
	}
}
