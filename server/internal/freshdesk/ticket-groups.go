package freshdesk

// Freshdesk groups: each becomes a team group (or shares the team's group of the same name), its
// agents its members once they have an account, and each ticket's group the group of its
// conversation. docs/internals/groups.md says what a later run keeps.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

const (
	groupsPathPrefix = "/api/v2/groups"
	groupsBatch      = 500
)

// ticketGroup is a Freshdesk group and the group it became.
type ticketGroup struct {
	id string
	// name and description are Freshdesk's; name is the ledger's for a group no longer listed.
	name, description string
	// agentIDs are the group's Freshdesk agents, nil when not read this run.
	agentIDs []int64
	listed   bool
	// groupID is the group it became, "" for none; hereName is that group's name now.
	groupID, hereName string
	created           bool
	// mapped: the ledger says which group it goes to.
	mapped bool
	// full: the workspace had no room for one more group.
	full bool
}

func (g *ticketGroup) read(source fdGroup) {
	g.name = strings.TrimSpace(storable(source.Name))
	if source.Description != nil {
		g.description = strings.TrimSpace(storable(*source.Description))
	}
	if source.AgentIDs != nil {
		g.agentIDs = *source.AgentIDs
	}
	g.listed = true
}

// loadTicketGroups reads the account's groups, makes those new here and places their people. A sync
// pass reads only the ledger: a group it does not know is read by its id when a ticket names it.
func (r *run) loadTicketGroups(ctx context.Context) error {
	if err := r.readImportedGroups(ctx); err != nil {
		return err
	}
	if r.opts.Mode == ModeSync {
		return nil
	}
	var list []fdGroup
	err := listAll(ctx, r.client, r.endpoint(groupsPathPrefix, pageQuery()), func(group fdGroup) error {
		list = append(list, group)
		return nil
	})
	if errors.Is(err, errForbidden) || errors.Is(err, errNotFound) {
		r.refuseGroups(err)
		return nil
	}
	if err != nil {
		return fmt.Errorf("list groups: %w", err)
	}
	r.groupsListed = true
	for _, listed := range list {
		// The list may leave the agents out; then each group is read on its own.
		if listed.AgentIDs == nil {
			var one fdGroup
			_, err := r.client.getJSON(ctx, r.endpoint(groupsPathPrefix+"/"+strconv.FormatInt(listed.ID, 10), nil), &one)
			switch {
			case errors.Is(err, errForbidden):
				r.refuseGroups(err)
			case errors.Is(err, errNotFound):
			case err != nil:
				return fmt.Errorf("read group: %w", err)
			default:
				listed.AgentIDs = one.AgentIDs
			}
		}
		group := r.ticketGroupOf(strconv.FormatInt(listed.ID, 10))
		group.read(listed)
	}
	if r.opts.DryRun {
		return nil
	}
	for _, id := range r.groupOrder {
		group := r.groups[id]
		if !group.listed || group.gone() {
			continue
		}
		if err := r.ensureGroup(ctx, group); err != nil {
			return err
		}
	}
	return nil
}

func (r *run) refuseGroups(cause error) {
	r.groupsRefused = true
	r.warn("ticket_groups_unavailable", "Freshdesk did not list the groups ("+cause.Error()+"). Tickets of groups not imported before keep their Freshdesk group on the imported ticket only; run the import again with an admin's API key to put them in groups.", "")
}

// gone: the ledger maps the group to one the team has deleted; only a ticket in it brings it back.
func (g *ticketGroup) gone() bool { return g.mapped && g.groupID == "" }

func (r *run) ticketGroupOf(id string) *ticketGroup {
	group := r.groups[id]
	if group == nil {
		group = &ticketGroup{id: id}
		r.groups[id] = group
		r.groupOrder = append(r.groupOrder, id)
	}
	return group
}

// readImportedGroups reads the groups earlier runs made or shared, by the ledger.
func (r *run) readImportedGroups(ctx context.Context) error {
	r.groups = map[string]*ticketGroup{}
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("read imported groups: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read only
	rows, err := tx.Query(ctx, `SELECT i.source_id,i.meta,g.id::text,g.name FROM import_items i
		LEFT JOIN agent_groups g ON g.workspace_id=i.workspace_id AND g.id=i.target_id
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity=$3 ORDER BY length(i.source_id),i.source_id`, r.workspaceID, r.ledger.source, entityTicketGroup)
	if err != nil {
		return fmt.Errorf("read imported groups: %w", err)
	}
	var id string
	var meta []byte
	var target, name *string
	if _, err := pgx.ForEachRow(rows, []any{&id, &meta, &target, &name}, func() error {
		var recorded ticketMeta
		if err := json.Unmarshal(meta, &recorded); err != nil {
			return err
		}
		group := r.ticketGroupOf(id)
		group.name, group.created, group.mapped = recorded.GroupName, recorded.Created, true
		if target != nil {
			group.groupID, group.hereName = *target, *name
		}
		return nil
	}); err != nil {
		return fmt.Errorf("read imported groups: %w", err)
	}
	return nil
}

// ensureGroup makes the group a Freshdesk group goes to (the team's group of the same name that no
// other Freshdesk group goes to, else a new one) and places the people Freshdesk has in it.
func (r *run) ensureGroup(ctx context.Context, group *ticketGroup) error {
	if group.full || group.name == "" {
		return nil
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("import group: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := store.LockGroups(ctx, tx, r.workspaceID); err != nil {
		return err
	}
	groupID, hereName, created := group.groupID, group.hereName, group.created
	if groupID == "" {
		if groupID, hereName, created, err = r.makeGroup(ctx, tx, group); errors.Is(err, domain.ErrGroupLimit) {
			group.full = true
			r.warn("ticket_group_limit", "A workspace keeps at most 100 groups in use and 300 with archived ones. These Freshdesk groups have no room, so their tickets keep their group on the imported ticket only; delete groups you do not use and run the import again.", group.id)
			return nil
		} else if err != nil {
			return fmt.Errorf("import group %s: %w", group.id, err)
		}
		if err := r.ledger.mark(ctx, tx, ledgerMark{entity: entityTicketGroup, sourceID: group.id, targetID: &groupID, status: ledgerDone,
			meta: &ticketMeta{Created: created, GroupName: group.name}}); err != nil {
			return err
		}
	}
	if err := r.placeMembers(ctx, tx, groupID, group.agentIDs); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("import group: %w", err)
	}
	group.groupID, group.hereName, group.created, group.mapped = groupID, hereName, created, true
	return nil
}

func (r *run) makeGroup(ctx context.Context, tx pgx.Tx, group *ticketGroup) (id, name string, created bool, err error) {
	for attempt := 0; ; attempt++ {
		suffix := ""
		switch {
		case attempt == 1:
			suffix = " (Freshdesk)"
		case attempt > 1:
			suffix = " (Freshdesk " + strconv.Itoa(attempt) + ")"
		}
		name = cutGroupName(group.name, suffix)
		var found, foundName string
		var claimed bool
		err = tx.QueryRow(ctx, `SELECT g.id::text,g.name,EXISTS(SELECT 1 FROM import_items i WHERE i.workspace_id=g.workspace_id AND i.source=$3
				AND i.entity=$4 AND i.target_id=g.id AND i.source_id<>$5)
			FROM agent_groups g WHERE g.workspace_id=$1 AND g.archived_at IS NULL AND lower(g.name)=lower($2)`,
			r.workspaceID, name, r.ledger.source, entityTicketGroup, group.id).Scan(&found, &foundName, &claimed)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			description := group.description
			if utf8.RuneCountInString(description) > domain.MaxGroupDescription {
				description = string([]rune(description)[:domain.MaxGroupDescription])
			}
			id, err = store.AddGroup(ctx, tx, r.workspaceID, "", name, description, r.now())
			return id, name, true, err
		case err != nil:
			return "", "", false, err
		case !claimed:
			return found, foundName, false, nil
		}
	}
}

// cutGroupName is the name a group of that name gets: cut so it fits with the suffix.
func cutGroupName(name, suffix string) string {
	runes := []rune(strings.TrimSpace(name))
	return strings.TrimSpace(string(runes[:min(len(runes), domain.MaxGroupName-len(suffix))])) + suffix
}

// placeMembers records who Freshdesk has in the group, then makes those with an account members.
// No member is taken out: the team's removals and additions stay. Someone still waiting for an account
// whom Freshdesk no longer has in the group stops waiting. agentIDs nil: Freshdesk did not say.
func (r *run) placeMembers(ctx context.Context, tx pgx.Tx, groupID string, agentIDs []int64) error {
	for _, agentID := range agentIDs {
		name, email := "Freshdesk agent "+strconv.FormatInt(agentID, 10), ""
		agent, known := r.agents[agentID]
		if known {
			name, email = storable(agent.Contact.Name), strings.TrimSpace(storable(agent.Contact.Email))
		}
		if _, err := tx.Exec(ctx, `INSERT INTO agent_group_waiting(workspace_id,group_id,source,external_id,name,email,inactive_at_source) VALUES($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (workspace_id,group_id,source,external_id) DO UPDATE SET name=EXCLUDED.name,email=EXCLUDED.email,inactive_at_source=EXCLUDED.inactive_at_source`,
			r.workspaceID, groupID, r.ledger.source, strconv.FormatInt(agentID, 10), name, email, known && !agent.Contact.Active); err != nil {
			return fmt.Errorf("import group members: %w", err)
		}
	}
	if agentIDs != nil {
		current := make([]string, len(agentIDs))
		for i, agentID := range agentIDs {
			current[i] = strconv.FormatInt(agentID, 10)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agent_group_waiting WHERE workspace_id=$1 AND group_id=$2 AND source=$3
			AND agent_id IS NULL AND dismissed_at IS NULL AND external_id<>ALL($4)`, r.workspaceID, groupID, r.ledger.source, current); err != nil {
			return fmt.Errorf("import group members: %w", err)
		}
	}
	return store.PlaceGroupMembers(ctx, tx, r.workspaceID, store.WaitingFilter{Source: r.ledger.source})
}

// resolvedGroup is where a ticket's Freshdesk group goes: the group, "" for none here. known is false
// when the run cannot say yet (the list was refused, or there is no room), so a later run decides.
type resolvedGroup struct {
	sourceID, name, groupID string
	known                   bool
}

// resolveGroup finds the group of a ticket in Freshdesk group sourceID (nil: in none), reading it from
// Freshdesk when this run has not heard of it. conversationID is the ticket's conversation, "" when it
// has none yet: a group deleted here is not made again for a ticket whose group was chosen here.
func (r *run) resolveGroup(ctx context.Context, sourceID *int64, conversationID string) (resolvedGroup, error) {
	if sourceID == nil {
		return resolvedGroup{known: true}, nil
	}
	out := resolvedGroup{sourceID: strconv.FormatInt(*sourceID, 10)}
	group := r.groups[out.sourceID]
	if group == nil {
		group = r.ticketGroupOf(out.sourceID)
		if !r.groupsRefused && !r.groupsListed {
			var listed fdGroup
			_, err := r.client.getJSON(ctx, r.endpoint(groupsPathPrefix+"/"+out.sourceID, nil), &listed)
			switch {
			case errors.Is(err, errForbidden):
				r.refuseGroups(err)
			case errors.Is(err, errNotFound):
			case err != nil:
				return out, fmt.Errorf("read group: %w", err)
			default:
				group.read(listed)
			}
		}
	}
	if group.groupID == "" && !r.opts.DryRun && (group.listed || group.gone()) {
		keep := false
		if group.gone() {
			var err error
			if keep, err = r.groupChosenHere(ctx, conversationID); err != nil {
				return out, err
			}
		}
		if !keep {
			if err := r.ensureGroup(ctx, group); err != nil {
				return out, err
			}
		}
	}
	out.name, out.groupID = group.name, group.groupID
	// A group neither listed nor in the ledger is deleted at Freshdesk, unless the list was refused.
	out.known = group.groupID != "" || (!r.groupsRefused && !group.listed && !group.mapped)
	return out, nil
}

// groupChosenHere reports whether someone here chose the group of the conversation, so an import
// leaves it.
func (r *run) groupChosenHere(ctx context.Context, conversationID string) (bool, error) {
	if conversationID == "" {
		return false, nil
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return false, fmt.Errorf("read ticket group: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read only
	var chosen bool
	err = tx.QueryRow(ctx, `SELECT COALESCE(group_source,'import')<>'import' FROM conversations WHERE workspace_id=$1 AND id=$2`,
		r.workspaceID, conversationID).Scan(&chosen)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("read ticket group: %w", err)
	}
	return chosen, nil
}

// hasGroups: the account has groups, had some, or could not say.
func (r *run) hasGroups() bool { return len(r.groups) > 0 || r.groupsRefused }

type pendingGroup struct {
	ticketID, conversationID string
	group                    resolvedGroup
}

// fillTicketGroup queues the group of a ticket the run skips because it did not change, when it was
// imported before groups were. A listed ticket brought its group with the list; another is read. It
// never touches updated_at.
func (r *run) fillTicketGroup(ctx context.Context, ref ticketRef, conversationID string, read func() (fdTicket, error)) error {
	key := strconv.FormatInt(ref.id, 10)
	sourceID := ref.groupID
	if !ref.groupRead {
		ticket, err := read()
		if errors.Is(err, errNotFound) {
			return nil
		}
		if err != nil {
			return r.ticketFailed(ctx, key, fmt.Errorf("read ticket group: %w", err))
		}
		sourceID = ticket.GroupID
	}
	group, err := r.resolveGroup(ctx, sourceID, conversationID)
	if err != nil {
		return r.ticketFailed(ctx, key, err)
	}
	return r.queueGroup(ctx, pendingGroup{ticketID: key, conversationID: conversationID, group: group})
}

// placeKnownGroup places a skipped ticket whose group was read before but could not be placed then.
func (r *run) placeKnownGroup(ctx context.Context, ticketID int64, conversationID, sourceID string) error {
	if r.unplaced == nil {
		if err := r.readUnplaced(ctx); err != nil {
			return err
		}
	}
	if !r.unplaced[conversationID] {
		return nil
	}
	id, err := strconv.ParseInt(sourceID, 10, 64)
	if err != nil {
		return nil
	}
	group, err := r.resolveGroup(ctx, &id, conversationID)
	if err != nil {
		return err
	}
	if group.groupID == "" {
		return nil
	}
	return r.queueGroup(ctx, pendingGroup{ticketID: strconv.FormatInt(ticketID, 10), conversationID: conversationID, group: group})
}

// readUnplaced reads the conversations of this source not yet in the group of their Freshdesk group,
// where nobody chose another here: those never placed, and those a run could not move on.
func (r *run) readUnplaced(ctx context.Context) error {
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("read unplaced groups: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read only
	rows, err := tx.Query(ctx, `SELECT c.id::text FROM import_items i JOIN conversations c ON c.workspace_id=i.workspace_id AND c.id=i.target_id
		LEFT JOIN import_items g ON g.workspace_id=i.workspace_id AND g.source=i.source AND g.entity=$3 AND g.source_id=i.meta->>'group'
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='ticket' AND i.meta->>'group'<>''
			AND (c.group_source IS NULL OR c.group_source='import' AND c.group_id IS DISTINCT FROM g.target_id)`, r.workspaceID, r.ledger.source, entityTicketGroup)
	if err != nil {
		return fmt.Errorf("read unplaced groups: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("read unplaced groups: %w", err)
	}
	r.unplaced = make(map[string]bool, len(ids))
	for _, id := range ids {
		r.unplaced[id] = true
	}
	return nil
}

func (r *run) queueGroup(ctx context.Context, pending pendingGroup) error {
	r.pendingGroups = append(r.pendingGroups, pending)
	if len(r.pendingGroups) >= groupsBatch {
		return r.flushGroups(ctx)
	}
	return nil
}

func (r *run) flushGroups(ctx context.Context) error {
	if len(r.pendingGroups) == 0 {
		return nil
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("fill ticket groups: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	for _, pending := range r.pendingGroups {
		if err := r.writeGroup(ctx, tx, pending.conversationID, pending.group); err != nil {
			return err
		}
		// Read, whether or not it could be placed: a later run places it without asking Freshdesk.
		if _, err := tx.Exec(ctx, `UPDATE import_items SET meta=meta||jsonb_build_object('group',$4::text),updated_at=now()
			WHERE workspace_id=$1 AND source=$2 AND entity='ticket' AND source_id=$3 AND meta->>'group' IS DISTINCT FROM $4::text`,
			r.workspaceID, r.ledger.source, pending.ticketID, pending.group.sourceID); err != nil {
			return fmt.Errorf("fill ticket groups: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("fill ticket groups: %w", err)
	}
	r.pendingGroups = r.pendingGroups[:0]
	return nil
}

// writeGroup puts a ticket's Freshdesk group on its conversation: the group while nobody changed it
// here (group_source NULL or 'import'), and always the origin. updated_at stays.
func (r *run) writeGroup(ctx context.Context, tx pgx.Tx, conversationID string, group resolvedGroup) error {
	var origin []byte
	if group.sourceID != "" {
		var err error
		if origin, err = json.Marshal(domain.OriginGroup{ID: group.sourceID, Name: group.name}); err != nil {
			return fmt.Errorf("encode ticket group: %w", err)
		}
	}
	// $3 is the group ('' none); $4 says the run knows where the ticket goes.
	if _, err := tx.Exec(ctx, `UPDATE conversations SET
			group_id=CASE WHEN $4 AND COALESCE(group_source,'import')='import' THEN NULLIF($3,'')::uuid ELSE group_id END,
			group_source=CASE WHEN $4 AND COALESCE(group_source,'import')='import' AND ($3<>'' OR group_source='import') THEN 'import' ELSE group_source END,
			origin=CASE WHEN origin IS NULL THEN NULL WHEN $5::jsonb IS NULL THEN origin-'group' ELSE jsonb_set(origin,'{group}',$5::jsonb) END
		WHERE workspace_id=$1 AND id=$2`, r.workspaceID, conversationID, group.groupID, group.known, origin); err != nil {
		return fmt.Errorf("write ticket group: %w", err)
	}
	return nil
}

// TicketGroupsReport says what became of the account's groups.
type TicketGroupsReport struct {
	Groups []TicketGroupReport `json:"groups"`
	// MissingAtSource are the groups tickets name that Freshdesk no longer has.
	MissingAtSource []MissingTicketGroup `json:"missing_at_source"`
}

type TicketGroupReport struct {
	ExternalID string  `json:"external_id"`
	Name       string  `json:"name"`
	GroupID    *string `json:"group_id"`
	// Created: the import made the group (else it shares one the team had).
	Created bool `json:"created"`
	// TicketsSource counts the tickets in the group at Freshdesk, TicketsImported those whose
	// conversation is in the group or was moved here since; fewer fails the report.
	TicketsSource   int `json:"tickets_source"`
	TicketsImported int `json:"tickets_imported"`
	KeptChangedHere int `json:"kept_changed_here"`
	// Members are in (MembersIn), waiting for an account or removed here; fewer fails the report.
	MembersSource      int    `json:"members_source"`
	MembersIn          int    `json:"members_in"`
	MembersWaiting     int    `json:"members_waiting"`
	MembersRemovedHere int    `json:"members_removed_here"`
	Note               string `json:"note"`
}

type MissingTicketGroup struct {
	ExternalID string `json:"external_id"`
	Tickets    int    `json:"tickets"`
}

// groupNote says what differs from Freshdesk.
func groupNote(group *ticketGroup) string {
	var notes []string
	switch {
	case group.full:
		notes = append(notes, "No room for more groups: its tickets keep it on the imported ticket only.")
	case group.hereName != "" && !strings.EqualFold(group.hereName, group.name):
		if utf8.RuneCountInString(group.name) > domain.MaxGroupName && strings.EqualFold(group.hereName, cutGroupName(group.name, "")) {
			notes = append(notes, "The name was shortened to 80 characters.")
		} else {
			notes = append(notes, fmt.Sprintf("Freshdesk calls it %q.", group.name))
		}
	}
	return strings.Join(notes, " ")
}

// countTicketGroups reconciles each group: the tickets in it at Freshdesk against those whose
// conversation is in it here, and its agents against its members, those waiting and those removed here.
func (r *run) countTicketGroups(ctx context.Context, report *Report, ticketIDs, _ []string) error {
	report.TicketGroups = TicketGroupsReport{Groups: []TicketGroupReport{}, MissingAtSource: []MissingTicketGroup{}}
	if !r.hasGroups() {
		return nil
	}
	type counted struct{ source, imported, changed int }
	counts := map[string]counted{}
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("reconcile groups: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read only
	if r.opts.DryRun {
		for _, ref := range r.refs {
			if ref.groupID == nil {
				continue
			}
			id := strconv.FormatInt(*ref.groupID, 10)
			count := counts[id]
			count.source++
			counts[id] = count
		}
	} else {
		// A conversation moved here since counts as in: the move is the team's.
		rows, err := tx.Query(ctx, `SELECT i.meta->>'group',count(*),
				count(*) FILTER (WHERE c.group_source IN ('person','token','rule','split') OR c.group_id=g.target_id),
				count(*) FILTER (WHERE c.group_source IN ('person','token','rule','split'))
			FROM import_items i
			LEFT JOIN conversations c ON c.workspace_id=i.workspace_id AND c.id=i.target_id
			LEFT JOIN import_items g ON g.workspace_id=i.workspace_id AND g.source=i.source AND g.entity=$4 AND g.source_id=i.meta->>'group'
			WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='ticket' AND i.source_id=ANY($3) AND i.meta->>'group'<>''
			GROUP BY 1`, r.workspaceID, r.ledger.source, ticketIDs, entityTicketGroup)
		if err != nil {
			return fmt.Errorf("reconcile groups: %w", err)
		}
		var id string
		var count counted
		if _, err := pgx.ForEachRow(rows, []any{&id, &count.source, &count.imported, &count.changed}, func() error { counts[id] = count; return nil }); err != nil {
			return fmt.Errorf("reconcile groups: %w", err)
		}
	}
	for _, id := range r.groupOrder {
		group := r.groups[id]
		if !group.listed && !group.mapped {
			// Neither Freshdesk nor the ledger has it: deleted at Freshdesk, unless the list was refused.
			if !r.groupsRefused && counts[id].source > 0 {
				report.TicketGroups.MissingAtSource = append(report.TicketGroups.MissingAtSource, MissingTicketGroup{ExternalID: id, Tickets: counts[id].source})
			}
			continue
		}
		if group.gone() && counts[id].source == 0 {
			continue
		}
		name := group.hereName
		if name == "" {
			name = group.name
		}
		item := TicketGroupReport{ExternalID: id, Name: name, Created: group.created, TicketsSource: counts[id].source,
			TicketsImported: counts[id].imported, KeptChangedHere: counts[id].changed, Note: groupNote(group)}
		if group.groupID != "" {
			item.GroupID = &group.groupID
		} else if !r.opts.DryRun && group.gone() && !group.full && counts[id].changed == counts[id].source {
			item.Note = "Deleted here, and not made again: the groups of its tickets were changed here."
		}
		if err := r.countGroupMembers(ctx, tx, group, &item); err != nil {
			return err
		}
		report.TicketGroups.Groups = append(report.TicketGroups.Groups, item)
	}
	return nil
}

func (r *run) countGroupMembers(ctx context.Context, tx pgx.Tx, group *ticketGroup, item *TicketGroupReport) error {
	external := make([]string, len(group.agentIDs))
	for i, id := range group.agentIDs {
		external[i] = strconv.FormatInt(id, 10)
	}
	external = uniqueSorted(external)
	item.MembersSource = len(external)
	if r.opts.DryRun || group.groupID == "" {
		for _, id := range group.agentIDs {
			if _, ok := r.agentTargets[id]; ok {
				item.MembersIn++
			} else {
				item.MembersWaiting++
			}
		}
		return nil
	}
	if err := tx.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE w.dismissed_at IS NULL AND m.agent_id IS NOT NULL AND m.removed_at IS NULL),
			count(*) FILTER (WHERE w.dismissed_at IS NULL AND w.agent_id IS NULL),
			count(*) FILTER (WHERE w.dismissed_at IS NOT NULL OR m.removed_at IS NOT NULL)
		FROM agent_group_waiting w
		LEFT JOIN agent_group_members m ON m.workspace_id=w.workspace_id AND m.group_id=w.group_id AND m.agent_id=w.agent_id
		WHERE w.workspace_id=$1 AND w.group_id=$2 AND w.source=$3 AND w.external_id=ANY($4)`,
		r.workspaceID, group.groupID, r.ledger.source, external).Scan(&item.MembersIn, &item.MembersWaiting, &item.MembersRemovedHere); err != nil {
		return fmt.Errorf("reconcile group members: %w", err)
	}
	return nil
}

// missingGroups are the report's lines for tickets and people a group did not get.
func missingGroups(report *Report) []string {
	var out []string
	if report.DryRun {
		return out
	}
	for _, group := range report.TicketGroups.Groups {
		// A group with no room is said in the warnings; its tickets keep it on the imported ticket.
		if group.GroupID == nil {
			continue
		}
		if group.TicketsImported < group.TicketsSource {
			out = append(out, fmt.Sprintf("group %s: %d of %d tickets not in it", group.Name, group.TicketsSource-group.TicketsImported, group.TicketsSource))
		}
		if in := group.MembersIn + group.MembersWaiting + group.MembersRemovedHere; in < group.MembersSource {
			out = append(out, fmt.Sprintf("group %s: %d of %d people not in it", group.Name, group.MembersSource-in, group.MembersSource))
		}
	}
	return out
}

// writeTicketGroups is the "Groups" section of the report.
func writeTicketGroups(b *strings.Builder, groups TicketGroupsReport, dryRun bool) {
	if len(groups.Groups) == 0 && len(groups.MissingAtSource) == 0 {
		return
	}
	b.WriteString("\n## Groups\n\n")
	cell := func(value string) string { return strings.ReplaceAll(strings.ReplaceAll(value, "|", "/"), "\n", " ") }
	if len(groups.Groups) > 0 {
		b.WriteString("| Group | Tickets | Imported | Changed here, kept | People | In it | Waiting for an account | Removed here | Note |\n|---|---:|---:|---:|---:|---:|---:|---:|---|\n")
		for _, group := range groups.Groups {
			note := group.Note
			// The web app says this from created and group_id; the file has to say it itself.
			if group.GroupID != nil && !group.Created {
				note = strings.TrimSpace(note + " Uses your group of this name.")
			}
			fmt.Fprintf(b, "| %s | %d | %d | %d | %d | %d | %d | %d | %s |\n", cell(group.Name), group.TicketsSource, group.TicketsImported, group.KeptChangedHere,
				group.MembersSource, group.MembersIn, group.MembersWaiting, group.MembersRemovedHere, cell(note))
		}
		waiting := slices.ContainsFunc(groups.Groups, func(group TicketGroupReport) bool { return group.MembersWaiting > 0 })
		if waiting && !dryRun {
			b.WriteString("\nPeople waiting for an account join their groups when they join the workspace; invite them in Settings, Members, Groups.\n")
		}
	}
	for _, group := range groups.MissingAtSource {
		fmt.Fprintf(b, "\n%d ticket(s) name the Freshdesk group %s, which Freshdesk no longer has: they are in no group, and keep its id on the imported ticket.\n", group.Tickets, group.ExternalID)
	}
}

// PreviewGroup is a Freshdesk group and how many agents it holds.
type PreviewGroup struct {
	Name    string `json:"name"`
	Members int    `json:"members"`
}

// previewGroups lists the account's groups, reading each one the list leaves without its agents.
func (r *run) previewGroups(ctx context.Context) (Access, []PreviewGroup, error) {
	var list []fdGroup
	err := listAll(ctx, r.client, r.endpoint(groupsPathPrefix, pageQuery()), func(group fdGroup) error {
		list = append(list, group)
		return nil
	})
	out := []PreviewGroup{}
	for i := 0; err == nil && i < len(list); i++ {
		if list[i].AgentIDs == nil {
			var one fdGroup
			_, err = r.client.getJSON(ctx, r.endpoint(groupsPathPrefix+"/"+strconv.FormatInt(list[i].ID, 10), nil), &one)
			list[i].AgentIDs = one.AgentIDs
		}
	}
	if ctx.Err() != nil {
		return "", nil, ctx.Err()
	}
	if access := accessOf(err, false); access != AccessReadable {
		return access, out, nil
	}
	for _, group := range list {
		members := 0
		if group.AgentIDs != nil {
			members = len(*group.AgentIDs)
		}
		out = append(out, PreviewGroup{Name: group.Name, Members: members})
	}
	return AccessReadable, out, nil
}
