package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// checkSavedReplyActions refuses actions whose tags or teammate are not the workspace's: every tag must
// exist and the teammate must be active, so a saved reply never names another workspace's rows.
func checkSavedReplyActions(ctx context.Context, tx pgx.Tx, workspaceID string, actions *domain.SavedReplyActions) error {
	if err := domain.CheckSavedReplyActions(actions); err != nil {
		return err
	}
	tags := append(append([]string{}, actions.AddTagIDs...), actions.RemoveTagIDs...)
	if len(tags) > 0 {
		var found int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM tags WHERE workspace_id=$1 AND id=ANY($2::uuid[])`, workspaceID, tags).Scan(&found); err != nil {
			return fmt.Errorf("check saved reply tags: %w", err)
		}
		if found != len(tags) {
			return &domain.InvalidSavedReplyError{Message: "A tag of the actions is not a tag of this workspace; list tags with GET /api/v1/tags."}
		}
	}
	if actions.Assignee != nil && actions.Assignee.Kind == "" {
		var active bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agents WHERE workspace_id=$1 AND id=$2 AND deactivated_at IS NULL)`,
			workspaceID, actions.Assignee.AgentID).Scan(&active); err != nil {
			return fmt.Errorf("check saved reply assignee: %w", err)
		}
		if !active {
			return &domain.InvalidSavedReplyError{Message: "The assignee of the actions is not an active teammate of this workspace."}
		}
	}
	return nil
}

func readSavedReplyActions(raw []byte) (domain.SavedReplyActions, error) {
	var actions domain.SavedReplyActions
	if len(raw) == 0 {
		return actions, nil
	}
	if err := json.Unmarshal(raw, &actions); err != nil {
		return actions, fmt.Errorf("read saved reply actions: %w", err)
	}
	return actions, nil
}

// savedReplyNames holds the names of the tags and teammates some actions name.
type savedReplyNames struct {
	tags   map[string]string
	agents map[string]*string
}

// loadSavedReplyNames reads, in two queries, the names of every tag and teammate the actions name. A
// deleted tag has no name; a removed teammate has a nil one.
func loadSavedReplyNames(ctx context.Context, tx pgx.Tx, workspaceID string, all []domain.SavedReplyActions) (savedReplyNames, error) {
	names := savedReplyNames{tags: map[string]string{}, agents: map[string]*string{}}
	var tags, agents []string
	for _, actions := range all {
		tags = append(append(tags, actions.AddTagIDs...), actions.RemoveTagIDs...)
		if actions.Assignee != nil && actions.Assignee.Kind == "" {
			agents = append(agents, actions.Assignee.AgentID)
		}
	}
	if len(tags) > 0 {
		rows, err := tx.Query(ctx, `SELECT id::text,name FROM tags WHERE workspace_id=$1 AND id=ANY($2::uuid[])`, workspaceID, tags)
		if err != nil {
			return names, fmt.Errorf("name saved reply tags: %w", err)
		}
		var id, name string
		if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { names.tags[id] = name; return nil }); err != nil {
			return names, fmt.Errorf("name saved reply tags: %w", err)
		}
	}
	if len(agents) > 0 {
		rows, err := tx.Query(ctx, `SELECT id::text,COALESCE(NULLIF(display_name,''),email) FROM agents WHERE workspace_id=$1 AND id=ANY($2::uuid[])`, workspaceID, agents)
		if err != nil {
			return names, fmt.Errorf("name saved reply assignee: %w", err)
		}
		var id, name string
		if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { named := name; names.agents[id] = &named; return nil }); err != nil {
			return names, fmt.Errorf("name saved reply assignee: %w", err)
		}
	}
	return names, nil
}

func (n savedReplyNames) view(actions domain.SavedReplyActions) domain.SavedReplyActionsView {
	view := domain.SavedReplyActionsView{Status: actions.Status, Priority: actions.Priority, AddTags: n.namedTags(actions.AddTagIDs), RemoveTags: n.namedTags(actions.RemoveTagIDs)}
	if actions.Assignee != nil {
		if actions.Assignee.Kind != "" {
			view.Assignee = actions.Assignee.Kind
		} else {
			view.Assignee = domain.SavedReplyNamedAgent{AgentID: actions.Assignee.AgentID, Name: n.agents[actions.Assignee.AgentID]}
		}
	}
	return view
}

func (n savedReplyNames) namedTags(ids []string) []domain.SavedReplyNamedTag {
	named := []domain.SavedReplyNamedTag{}
	for _, id := range ids {
		if name, ok := n.tags[id]; ok {
			named = append(named, domain.SavedReplyNamedTag{ID: id, Name: name})
		}
	}
	return named
}

// nameSavedReplies fills Actions of each reply from its RawActions.
func nameSavedReplies(ctx context.Context, tx pgx.Tx, workspaceID string, replies []*domain.SavedReply) error {
	all := make([]domain.SavedReplyActions, len(replies))
	for index, reply := range replies {
		all[index] = reply.RawActions
	}
	names, err := loadSavedReplyNames(ctx, tx, workspaceID, all)
	if err != nil {
		return err
	}
	for _, reply := range replies {
		reply.Actions = names.view(reply.RawActions)
	}
	return nil
}
