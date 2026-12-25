package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/jackc/pgx/v5"
)

// TimeViewer is who reads or changes time entries. An entry is editable by the person who logged it,
// and by anyone with Manage (workspace:update); CanWrite is whether the call may log time at all.
type TimeViewer struct {
	AgentID  string
	CanWrite bool
	Manage   bool
}

func (v TimeViewer) edits(agentID *string) bool {
	return v.CanWrite && (v.Manage || (agentID != nil && *agentID == v.AgentID))
}

// timeEntryColumns reads an entry with its author's name and token label. An imported name wins over
// the member's, as on messages.
const timeEntryColumns = `t.id::text,t.conversation_id::text,t.agent_id::text,
	COALESCE(NULLIF(t.agent_name,''),NULLIF(a.display_name,''),a.email,''),
	t.minutes,t.note,t.billable,t.executed_at,t.updated_at,s.label`

const timeEntryJoins = ` LEFT JOIN agents a ON a.workspace_id=t.workspace_id AND a.id=t.agent_id
	LEFT JOIN sessions s ON s.workspace_id=t.workspace_id AND s.id=t.agent_token_id `

const importedTimeEntry = `EXISTS(SELECT 1 FROM import_items i WHERE i.workspace_id=t.workspace_id
	AND i.entity='time_entry' AND i.target_id=t.id)`

func scanTimeEntry(row pgx.Row, extra ...any) (domain.TimeEntry, error) {
	var item domain.TimeEntry
	err := row.Scan(append([]any{&item.ID, &item.ConversationID, &item.AgentID, &item.AgentName, &item.Minutes, &item.Note,
		&item.Billable, &item.ExecutedAt, &item.UpdatedAt, &item.TokenLabel}, extra...)...)
	item.ExecutedAt = domain.UTC(item.ExecutedAt)
	if item.UpdatedAt != nil {
		updated := domain.UTC(*item.UpdatedAt)
		item.UpdatedAt = &updated
	}
	return item, err
}

func readLoggedTime(ctx context.Context, tx pgx.Tx, workspaceID, id string, viewer TimeViewer) (domain.LoggedTime, error) {
	var imported bool
	item, err := scanTimeEntry(tx.QueryRow(ctx, `SELECT `+timeEntryColumns+`,`+importedTimeEntry+` FROM time_entries t`+
		timeEntryJoins+`WHERE t.workspace_id=$1 AND t.id=$2`, workspaceID, id), &imported)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.LoggedTime{}, fmt.Errorf("time entry: %w", pgx.ErrNoRows)
	}
	if err != nil {
		return domain.LoggedTime{}, fmt.Errorf("read time entry: %w", err)
	}
	return domain.LoggedTime{TimeEntry: item, Imported: imported, Editable: viewer.edits(item.AgentID)}, nil
}

// ListTimeEntries returns the time logged on one conversation of a workspace, oldest first: the live
// entries, or with deleted only the deleted ones. The count is how many are deleted.
func (s *Store) ListTimeEntries(ctx context.Context, workspaceID, conversationID string, deleted bool, viewer TimeViewer) ([]domain.LoggedTime, int, error) {
	type list struct {
		items   []domain.LoggedTime
		deleted int
	}
	found, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (list, error) {
		rows, err := tx.Query(ctx, `SELECT `+timeEntryColumns+`,`+importedTimeEntry+` FROM time_entries t`+timeEntryJoins+
			`WHERE t.workspace_id=$1 AND t.conversation_id=$2 AND (t.deleted_at IS NOT NULL)=$3 ORDER BY t.executed_at,t.id`,
			workspaceID, conversationID, deleted)
		if err != nil {
			return list{}, fmt.Errorf("list time entries: %w", err)
		}
		defer rows.Close()
		found := list{items: make([]domain.LoggedTime, 0)}
		for rows.Next() {
			var imported bool
			item, err := scanTimeEntry(rows, &imported)
			if err != nil {
				return list{}, fmt.Errorf("scan time entry: %w", err)
			}
			found.items = append(found.items, domain.LoggedTime{TimeEntry: item, Imported: imported, Editable: viewer.edits(item.AgentID)})
		}
		if err := rows.Err(); err != nil {
			return list{}, fmt.Errorf("iterate time entries: %w", err)
		}
		rows.Close()
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM time_entries WHERE workspace_id=$1 AND conversation_id=$2 AND deleted_at IS NOT NULL`,
			workspaceID, conversationID).Scan(&found.deleted); err != nil {
			return list{}, fmt.Errorf("count deleted time entries: %w", err)
		}
		return found, nil
	})
	return found.items, found.deleted, err
}

// NewTimeEntry is time the caller logs as themselves; TokenID is set when an agent token logs it.
type NewTimeEntry struct {
	Minutes    int
	Note       string
	Billable   bool
	ExecutedAt time.Time
	TokenID    *string
}

// LogTime logs time on a conversation of the workspace as the viewer.
func (s *Store) LogTime(ctx context.Context, workspaceID, conversationID string, entry NewTimeEntry, viewer TimeViewer) (domain.LoggedTime, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.LoggedTime, error) {
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO time_entries(workspace_id,conversation_id,agent_id,agent_name,minutes,note,billable,executed_at,agent_token_id)
			SELECT c.workspace_id,c.id,a.id,a.display_name,$4,$5,$6,$7,$8 FROM conversations c JOIN agents a ON a.workspace_id=c.workspace_id AND a.id=$3
			WHERE c.workspace_id=$1 AND c.id=$2 RETURNING id::text`,
			workspaceID, conversationID, viewer.AgentID, entry.Minutes, entry.Note, entry.Billable, entry.ExecutedAt, entry.TokenID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.LoggedTime{}, fmt.Errorf("time entry: %w", pgx.ErrNoRows)
		}
		if err != nil {
			return domain.LoggedTime{}, fmt.Errorf("log time: %w", err)
		}
		return readLoggedTime(ctx, tx, workspaceID, id, viewer)
	})
}

// TimeEntryChange is the fields of an entry to change; nil ones stay.
type TimeEntryChange struct {
	Minutes    *int
	Note       *string
	Billable   *bool
	ExecutedAt *time.Time
}

// ownTimeEntry locks an entry of the conversation and refuses a viewer who may not change it; it says
// whether the entry is deleted.
func ownTimeEntry(ctx context.Context, tx pgx.Tx, workspaceID, conversationID, id string, viewer TimeViewer) (deleted bool, err error) {
	var agentID *string
	err = tx.QueryRow(ctx, `SELECT agent_id::text,deleted_at IS NOT NULL FROM time_entries
		WHERE workspace_id=$1 AND conversation_id=$2 AND id=$3 FOR UPDATE`, workspaceID, conversationID, id).Scan(&agentID, &deleted)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("time entry: %w", pgx.ErrNoRows)
	}
	if err != nil {
		return false, fmt.Errorf("lock time entry: %w", err)
	}
	if !viewer.edits(agentID) {
		return false, domain.ErrNotYourTimeEntry
	}
	return deleted, nil
}

// UpdateTimeEntry changes an entry that is not deleted.
func (s *Store) UpdateTimeEntry(ctx context.Context, workspaceID, conversationID, id string, change TimeEntryChange, viewer TimeViewer) (domain.LoggedTime, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.LoggedTime, error) {
		deleted, err := ownTimeEntry(ctx, tx, workspaceID, conversationID, id, viewer)
		if err != nil {
			return domain.LoggedTime{}, err
		}
		if deleted {
			return domain.LoggedTime{}, domain.ErrTimeEntryDeleted
		}
		if _, err := tx.Exec(ctx, `UPDATE time_entries SET minutes=COALESCE($3,minutes),note=COALESCE($4,note),billable=COALESCE($5,billable),
			executed_at=COALESCE($6,executed_at),updated_at=now(),updated_by_agent_id=$7 WHERE workspace_id=$1 AND id=$2`,
			workspaceID, id, change.Minutes, change.Note, change.Billable, change.ExecutedAt, viewer.AgentID); err != nil {
			return domain.LoggedTime{}, fmt.Errorf("change time entry: %w", err)
		}
		return readLoggedTime(ctx, tx, workspaceID, id, viewer)
	})
}

// DeleteTimeEntry takes an entry out of every total until it is restored; repeating it changes nothing.
func (s *Store) DeleteTimeEntry(ctx context.Context, workspaceID, conversationID, id string, viewer TimeViewer) (domain.LoggedTime, error) {
	return s.setTimeEntryDeleted(ctx, workspaceID, conversationID, id, viewer, true)
}

// RestoreTimeEntry undoes DeleteTimeEntry; on an entry that is not deleted it changes nothing.
func (s *Store) RestoreTimeEntry(ctx context.Context, workspaceID, conversationID, id string, viewer TimeViewer) (domain.LoggedTime, error) {
	return s.setTimeEntryDeleted(ctx, workspaceID, conversationID, id, viewer, false)
}

func (s *Store) setTimeEntryDeleted(ctx context.Context, workspaceID, conversationID, id string, viewer TimeViewer, delete bool) (domain.LoggedTime, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.LoggedTime, error) {
		deleted, err := ownTimeEntry(ctx, tx, workspaceID, conversationID, id, viewer)
		if err != nil {
			return domain.LoggedTime{}, err
		}
		if deleted != delete {
			if _, err := tx.Exec(ctx, `UPDATE time_entries SET deleted_at=CASE WHEN $3 THEN now() END,
				deleted_by_agent_id=CASE WHEN $3 THEN $4::uuid END WHERE workspace_id=$1 AND id=$2`,
				workspaceID, id, delete, viewer.AgentID); err != nil {
				return domain.LoggedTime{}, fmt.Errorf("delete or restore time entry: %w", err)
			}
		}
		return readLoggedTime(ctx, tx, workspaceID, id, viewer)
	})
}

// TimeFilter narrows a time report: the days From to To (as results.ParseReportPeriod reads them),
// one Company whatever its case ("" is customers without one), billable entries only or the others.
type TimeFilter struct {
	From, To string
	Company  *string
	Billable *bool
}

// timeSource is which entries a report counts: the condition on time_entries t, its arguments, and the
// days it covers. The totals and the rows of the file both read it, so they cannot differ.
func timeSource(ctx context.Context, tx pgx.Tx, workspaceID string, filter TimeFilter, now time.Time) (string, []any, results.ReportPeriod, *time.Location, error) {
	var zone string
	if err := tx.QueryRow(ctx, `SELECT timezone FROM workspaces WHERE id=$1`, workspaceID).Scan(&zone); err != nil {
		return "", nil, results.ReportPeriod{}, nil, fmt.Errorf("read the workspace's timezone: %w", err)
	}
	location := results.Location(zone)
	period, err := results.ParseReportPeriod(now, location, filter.From, filter.To)
	if err != nil {
		return "", nil, results.ReportPeriod{}, nil, err
	}
	where := `t.workspace_id=$1 AND t.deleted_at IS NULL AND t.executed_at>=$2 AND t.executed_at<$3`
	args := []any{workspaceID, period.Start, period.End}
	if filter.Company != nil {
		args = append(args, *filter.Company)
		where += fmt.Sprintf(` AND t.conversation_id IN (SELECT fc.id FROM conversations fc
			JOIN contacts fk ON fk.workspace_id=fc.workspace_id AND fk.id=fc.contact_id
			WHERE fc.workspace_id=$1 AND COALESCE(lower(btrim(fk.organization)),'')=lower(btrim($%d)))`, len(args))
	}
	if filter.Billable != nil {
		args = append(args, *filter.Billable)
		where += fmt.Sprintf(` AND t.billable=$%d`, len(args))
	}
	return where, args, period, location, nil
}

// TimeReport adds up the time of the filter per company, most minutes first, customers without a
// company last; at most domain.MaxTimeCompanies of the named ones, while the total counts them all.
//
// The entries are added up per conversation, then per contact, then per spelling of the company, so a
// name is read once per contact and not once per entry (TestTimeReportLatencyBudget). A conversation
// has one contact, so the conversations of a company add up without counting one twice. A company is
// shown in the spelling most of its entries have, as in the file (mode() in TimeRows).
func (s *Store) TimeReport(ctx context.Context, workspaceID string, filter TimeFilter, now time.Time) (domain.TimeReport, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.TimeReport, error) {
		where, args, period, location, err := timeSource(ctx, tx, workspaceID, filter, now)
		if err != nil {
			return domain.TimeReport{}, err
		}
		report := domain.TimeReport{From: period.From, To: period.To, Timezone: location.String(), Companies: []domain.TimeCompany{}}
		rows, err := tx.Query(ctx, `WITH per_conversation AS (
				SELECT t.conversation_id,sum(t.minutes) AS minutes,sum(t.minutes) FILTER (WHERE t.billable) AS billable_minutes,count(*) AS entries
				FROM time_entries t WHERE `+where+` GROUP BY t.conversation_id),
			per_contact AS (
				SELECT c.contact_id,sum(p.minutes) AS minutes,sum(p.billable_minutes) AS billable_minutes,sum(p.entries) AS entries,count(*) AS conversations
				FROM per_conversation p JOIN conversations c ON c.workspace_id=$1 AND c.id=p.conversation_id GROUP BY c.contact_id),
			spellings AS (
				SELECT NULLIF(btrim(k.organization),'') AS spelling,sum(p.minutes) AS minutes,sum(p.billable_minutes) AS billable_minutes,
					sum(p.entries) AS entries,sum(p.conversations) AS conversations
				FROM per_contact p JOIN contacts k ON k.workspace_id=$1 AND k.id=p.contact_id GROUP BY 1),
			groups AS (
				SELECT GROUPING(lower(spelling))=1 AS whole,lower(spelling) AS company_key,
					(array_agg(spelling ORDER BY entries DESC,spelling))[1] AS company,
					COALESCE(sum(minutes),0)::bigint AS minutes,COALESCE(sum(billable_minutes),0)::bigint AS billable_minutes,
					COALESCE(sum(entries),0)::bigint AS entries,COALESCE(sum(conversations),0)::bigint AS conversations
				FROM spellings GROUP BY GROUPING SETS ((lower(spelling)),()))
			SELECT whole,CASE WHEN NOT whole THEN company END,minutes,billable_minutes,entries,conversations FROM groups
			ORDER BY whole DESC,(company_key IS NULL),minutes DESC,company`, args...)
		if err != nil {
			return domain.TimeReport{}, fmt.Errorf("add up time: %w", err)
		}
		defer rows.Close()
		named := 0
		for rows.Next() {
			var whole bool
			var company domain.TimeCompany
			if err := rows.Scan(&whole, &company.Company, &company.Minutes, &company.BillableMinutes, &company.Entries, &company.Conversations); err != nil {
				return domain.TimeReport{}, fmt.Errorf("read time totals: %w", err)
			}
			if whole {
				report.Total = company.TimeTotals
				continue
			}
			report.CompaniesTotal++
			if company.Company != nil {
				if named++; named > domain.MaxTimeCompanies {
					continue
				}
			}
			report.Companies = append(report.Companies, company)
		}
		if err := rows.Err(); err != nil {
			return domain.TimeReport{}, fmt.Errorf("add up time: %w", err)
		}
		return report, nil
	})
}

// TimeRows are the entries the report of the same filter counts, oldest first, with the period and
// timezone; ErrTooManyTimeEntries when there are more than one file holds. The spellings are worked out
// once (MATERIALIZED): on a table without statistics, as after a large import, the planner worked them out
// again for every entry and the export never ended.
func (s *Store) TimeRows(ctx context.Context, workspaceID string, filter TimeFilter, now time.Time) ([]domain.TimeRow, results.ReportPeriod, *time.Location, error) {
	type file struct {
		rows     []domain.TimeRow
		period   results.ReportPeriod
		location *time.Location
	}
	found, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (file, error) {
		where, args, period, location, err := timeSource(ctx, tx, workspaceID, filter, now)
		if err != nil {
			return file{}, err
		}
		args = append(args, domain.MaxTimeExportRows+1)
		rows, err := tx.Query(ctx, `WITH entries AS (
				SELECT t.id,t.conversation_id,t.minutes,t.billable,t.executed_at,t.note,t.agent_id,t.agent_name,t.agent_token_id,
					c.display_ref,c.subject,k.name AS contact,NULLIF(btrim(k.organization),'') AS company,
					COALESCE(lower(btrim(k.organization)),'') AS company_key
				FROM time_entries t
				JOIN conversations c ON c.workspace_id=t.workspace_id AND c.id=t.conversation_id
				JOIN contacts k ON k.workspace_id=c.workspace_id AND k.id=c.contact_id
				WHERE `+where+`),
			names AS MATERIALIZED (SELECT company_key,mode() WITHIN GROUP (ORDER BY company) AS company FROM entries GROUP BY company_key) `+fmt.Sprintf(`SELECT e.id::text,e.executed_at,COALESCE(n.company,''),e.contact,e.display_ref,e.subject,
				COALESCE(NULLIF(e.agent_name,''),NULLIF(a.display_name,''),a.email,''),COALESCE(s.label,''),e.minutes,e.billable,e.note
			FROM entries e JOIN names n ON n.company_key=e.company_key
			LEFT JOIN agents a ON a.workspace_id=$1 AND a.id=e.agent_id
			LEFT JOIN sessions s ON s.workspace_id=$1 AND s.id=e.agent_token_id
			ORDER BY e.executed_at,e.id LIMIT $%d`, len(args)), args...)
		if err != nil {
			return file{}, fmt.Errorf("read time entries: %w", err)
		}
		entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.TimeRow, error) {
			var r domain.TimeRow
			return r, row.Scan(&r.EntryID, &r.ExecutedAt, &r.Company, &r.Contact, &r.Conversation, &r.Subject, &r.Agent, &r.ViaToken, &r.Minutes, &r.Billable, &r.Note)
		})
		if err != nil {
			return file{}, fmt.Errorf("read time entries: %w", err)
		}
		if len(entries) > domain.MaxTimeExportRows {
			return file{}, domain.ErrTooManyTimeEntries
		}
		return file{rows: entries, period: period, location: location}, nil
	})
	return found.rows, found.period, found.location, err
}
