package importjobs

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/workspacehost"
	"github.com/jackc/pgx/v5"
)

// Mailer hands one composed message of a workspace to the mail relay; a sandbox sends none.
type Mailer = mailgate.Mailer

// noticeMessages say what an ended import means and what to do, by error code; the page says more.
var noticeMessages = map[string]string{
	CodeKeyRejected:      "Freshdesk refused the API key. Check it in Freshdesk (Profile settings > API key) and start a new import.",
	CodeNeedsAdminKey:    "The API key belongs to an agent without admin rights. Start a new import with the key of a Freshdesk admin.",
	CodePlanNoAPI:        "The Freshdesk account has no API calls: the Free plan has none, and a trial of a higher plan that ended falls back to it. Start a 14-day trial of a higher Freshdesk plan, then start a new import.",
	CodeUnavailable:      "Freshdesk could not be reached for a day. Start a new import later: nothing is copied twice.",
	CodeRunningElsewhere: "Another import or undo kept the workspace busy for a day. Start a new import once it ends.",
	CodeStorageCap:       "The rest of the account does not fit the attachment storage of the plan. Move to a plan with more storage, then start a new import.",
	CodeKnowledgeBase:    "The knowledge base is larger than a workspace can hold.",
	CodeNoProgress:       "The import stopped several times without getting further. Start a new import, or report a problem.",
	CodeEndFailed:        "The server could not record the end of the import. Start a new import to finish it (nothing is copied twice), or report the problem.",
}

// notifyAdmins mails, one message each, the person who started an import and every active admin when it ends on its own
// (finished or failed), from the platform address. A preview (the person is on the page), a cancel (a
// person did it) and an undo send nothing. Without a mailer the page alone says it. It is sent once,
// after the end is committed; a failure to send is logged, never retried.
func (r *jobRun) notifyAdmins(ctx context.Context, state, status, code string, report []byte) {
	if r.job.Phase == PhasePreview || (state != StateFinished && state != StateFailed) {
		return
	}
	r.mailAdmins(ctx, func(workspace, address string) ([]byte, error) {
		return r.composeNotice(workspace, address, state, status, code, report)
	})
}

// notifySync tells the admins that the sync with Freshdesk needs them (or that the switch did not end).
func (r *jobRun) notifySync(ctx context.Context, subject, message string) {
	page := workspacehost.Origin(r.worker.options.Origin, r.worker.options.HelpCenterDomain, r.job.slug) + "/settings/import-freshdesk"
	r.mailAdmins(ctx, func(workspace, address string) ([]byte, error) {
		body := fmt.Sprintf("The sync of %s with the Colliedesk workspace \"%s\" needs a look.\n\n%s\n\nThe sync: %s\n\nYou get this message because you are an admin of the workspace or started the import.\n",
			r.job.Domain, workspace, message, page)
		return r.compose(address, subject+": "+r.job.Domain, body)
	})
}

// mailAdmins sends compose's message to the person who started the import and every admin, one each.
func (r *jobRun) mailAdmins(ctx context.Context, compose func(workspace, address string) ([]byte, error)) {
	w := r.worker
	if w.options.Mailer == nil || w.options.MailFrom == "" || r.job.Kind != KindImport {
		return
	}
	ctx = context.WithoutCancel(ctx)
	var name string
	var to []string
	err := w.options.DB.InWorkspace(ctx, r.item.workspaceID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT name FROM workspaces WHERE id=$1`, r.item.workspaceID).Scan(&name); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT lower(a.email) FROM agents a WHERE a.workspace_id=$1 AND a.deactivated_at IS NULL
			AND (`+store.HoldsPermission("$3")+` OR a.id=(SELECT created_by FROM import_jobs WHERE workspace_id=$1 AND id=$2)) ORDER BY 1`, r.item.workspaceID, r.item.id, "imports:read")
		if err != nil {
			return err
		}
		to, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil || len(to) == 0 {
		if err != nil {
			w.options.Logger.Error("import notice", "job", r.item.id, "error", err)
		}
		return
	}
	for _, address := range to {
		message, err := compose(name, address)
		if err == nil {
			err = w.options.Mailer.Send(ctx, r.item.workspaceID, w.options.MailFrom, []string{address}, message)
		}
		if err != nil {
			w.options.Logger.Error("import notice", "job", r.item.id, "error", err)
		}
	}
}

func (r *jobRun) composeNotice(workspace, to string, state, status, code string, report []byte) ([]byte, error) {
	page := workspacehost.Origin(r.worker.options.Origin, r.worker.options.HelpCenterDomain, r.job.slug) + "/settings/import-freshdesk"
	var subject, body string
	if state == StateFinished {
		headline := map[string]string{"OK": "complete", "FAILED": "incomplete", "UNVERIFIED": "done, not verified"}[status]
		subject = fmt.Sprintf("Freshdesk import %s: %s", headline, r.job.Domain)
		var counts struct {
			Tickets struct {
				Source   int `json:"source"`
				Imported int `json:"imported"`
			} `json:"tickets"`
			Missing []string `json:"missing"`
		}
		_ = json.Unmarshal(report, &counts)
		explain := map[string]string{
			"OK":         "Every item Freshdesk holds is in Colliedesk, checked against Freshdesk's own totals.",
			"FAILED":     "Some items were not imported; the report lists them. Start a new import to try them again: nothing is copied twice.",
			"UNVERIFIED": "Nothing failed, but Freshdesk's totals could not confirm that everything was imported. The report says what to check.",
		}[status]
		body = fmt.Sprintf("The import of %s into the Colliedesk workspace \"%s\" has ended: %s.\n\n%d of %d tickets are in Colliedesk. %s\n\nThe report, to read or download, and the undo: %s\n",
			r.job.Domain, workspace, status, counts.Tickets.Imported, counts.Tickets.Source, explain, page)
		if status == "OK" || status == "UNVERIFIED" {
			body += "\n" + domain.KBImportDraftsNextStep + ": " + workspacehost.Origin(r.worker.options.Origin, r.worker.options.HelpCenterDomain, r.job.slug) + "/knowledge/gaps\n"
		}
	} else {
		subject = fmt.Sprintf("Freshdesk import stopped: %s", r.job.Domain)
		next := noticeMessages[code]
		if next == "" {
			next = "It stopped on an error; the import page shows the details."
		}
		body = fmt.Sprintf("The import of %s into the Colliedesk workspace \"%s\" stopped before it finished. What it imported stays.\n\n%s\n\nDetails, a new import or the undo: %s\n",
			r.job.Domain, workspace, next, page)
	}
	if r.job.Options.KeepInSync && state == StateFinished && r.job.Phase != PhaseSwitch {
		body += "\nColliedesk now keeps in sync with Freshdesk every five minutes. Answer customers in Freshdesk until your support email reaches Colliedesk, then choose I have switched on the import page.\n"
	}
	body += "\nYou get this message because you are an admin of the workspace or started the import.\n"
	return r.compose(to, subject, body)
}

func (r *jobRun) compose(to, subject, body string) ([]byte, error) {
	from := r.worker.options.MailFrom
	id, err := email.NewMessageID(from[strings.LastIndex(from, "@")+1:])
	if err != nil {
		return nil, err
	}
	return email.Compose(email.Outgoing{FromName: "Colliedesk", FromAddress: from, ToAddress: to, Subject: subject, Body: body,
		MessageID: id, Date: r.now().Truncate(time.Second), Standalone: true})
}
