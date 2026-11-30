package ai

import (
	"context"
	"errors"
	"slices"

	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// The AI side of turning the help chat on in one step (PUT /api/v1/help-chat/live): which AI the chat
// would answer with, turning AI chat on or back off in the caller's transaction, and the test chat's
// answer before the chat is on. docs/internals/ai-chat.md records the decisions.

// What fixes a chat that has no AI to answer with (ChatChoice.Fix).
const (
	// FixProvider: the workspace can choose a provider of its own for AI chat.
	FixProvider = "provider"
	// FixOperator: this server has no AI and the workspace cannot add one; whoever runs it sets one.
	FixOperator = "operator"
	// FixServerOff: the server's operator turned its AI off, and the workspace cannot add one.
	FixServerOff = "server_off"
)

// ChatChoice is the AI the help chat answers with: AI chat as it is while it can answer (Active), else
// the AI turning the chat on would use. Source is SourceNone when there is none; Fix then says what
// fixes it.
type ChatChoice struct {
	Active     bool
	Source     string
	ProviderID string
	Label      string
	Model      string
	Effort     string
	// OffReason is why AI chat, turned on, cannot run (an AISlot off_reason).
	OffReason *string
	Fix       string
	// Enabled says AI chat is turned on, whether or not it can run.
	Enabled bool
}

// ChatChoiceIn reads the help chat's ChatChoice in the caller's transaction, which is in the workspace.
// It keeps the provider AI chat has chosen while that provider still offers the model, else takes the
// server's AI.
func (s *Service) ChatChoiceIn(ctx context.Context, tx pgx.Tx, workspaceID string) (ChatChoice, error) {
	slots, err := s.readSlots(ctx, tx, workspaceID, false)
	if err != nil {
		return ChatChoice{}, err
	}
	row, found := slots[SlotChat]
	choice := ChatChoice{Source: SourceNone, Effort: row.effort}
	if found {
		view := s.view(SlotChat, row, true)
		choice.Enabled, choice.OffReason = row.enabled, view.OffReason
		if view.Active && row.model != nil {
			choice.Active, choice.Source, choice.Model = true, row.source(), *row.model
			if row.providerID != nil {
				choice.ProviderID = *row.providerID
			}
			choice.Label, err = s.choiceLabel(ctx, tx, workspaceID, row)
			return choice, err
		}
		if row.providerID != nil && row.model != nil {
			stored, err := loadProvider(ctx, tx, workspaceID, *row.providerID, false)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return ChatChoice{}, err
			}
			if err == nil && slices.Contains(stored.Models, *row.model) {
				choice.Source, choice.ProviderID, choice.Label, choice.Model = SourceProvider, stored.ID, stored.Label, *row.model
				return choice, nil
			}
		}
	}
	if !s.config.ServerOff && s.config.Server != nil {
		if models := s.config.Server.ModelsFor(SlotChat); len(models) > 0 {
			choice.Source, choice.Label, choice.Model = SourceServer, s.config.Server.Label, models[0]
			return choice, nil
		}
	}
	var providers int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM ai_providers WHERE workspace_id=$1`, workspaceID).Scan(&providers); err != nil {
		return ChatChoice{}, err
	}
	switch {
	case providers > 0 || s.config.Keys.Configured():
		choice.Fix = FixProvider
	case s.config.ServerOff:
		choice.Fix = FixServerOff
	default:
		choice.Fix = FixOperator
	}
	return choice, nil
}

func (s *Service) choiceLabel(ctx context.Context, tx pgx.Tx, workspaceID string, row slotRow) (string, error) {
	if row.usesServer {
		if s.config.Server == nil {
			return "", nil
		}
		return s.config.Server.Label, nil
	}
	var label string
	err := tx.QueryRow(ctx, `SELECT label FROM ai_providers WHERE workspace_id=$1 AND id=$2`, workspaceID, *row.providerID).Scan(&label)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return label, err
}

// ErrNoChatModel means no AI can answer the help chat: AI chat has no provider that works and the
// server offers none (ChatChoice.Fix says what fixes it).
var ErrNoChatModel = errors.New("no AI can answer the help chat")

// TurnChatOnIn turns AI chat on with its ChatChoice, in the caller's transaction, recording the actor's
// consent and the change as a person's switch does (SetSlotIn); turned is false when it was on and
// could answer. It returns ErrNoChatModel without a choice.
func (s *Service) TurnChatOnIn(ctx context.Context, tx pgx.Tx, workspaceID string, actor Actor) (turned bool, err error) {
	choice, err := s.ChatChoiceIn(ctx, tx, workspaceID)
	if err != nil || choice.Active {
		return false, err
	}
	if choice.Source == SourceNone {
		return false, ErrNoChatModel
	}
	input := SlotInput{Source: choice.Source, ProviderID: choice.ProviderID, Model: choice.Model, Effort: choice.Effort, Enabled: true}
	if _, err := s.SetSlotIn(ctx, tx, workspaceID, actor, SlotChat, input); err != nil {
		return false, err
	}
	return true, nil
}

// TurnChatOffIn turns AI chat off in the caller's transaction, keeping its provider, model and limit
// for the next time; turned is false when it was off.
func (s *Service) TurnChatOffIn(ctx context.Context, tx pgx.Tx, workspaceID string, actor Actor) (turned bool, err error) {
	slots, err := s.readSlots(ctx, tx, workspaceID, false)
	if err != nil {
		return false, err
	}
	row, found := slots[SlotChat]
	if !found || !row.enabled {
		return false, nil
	}
	input := SlotInput{Source: row.source(), Effort: row.effort}
	if row.providerID != nil {
		input.ProviderID = *row.providerID
	}
	if row.model != nil && !row.usesServer {
		input.Model = *row.model
	}
	// A server that no longer offers AI chat cannot be chosen again: off, the feature names none.
	if row.usesServer && (s.config.ServerOff || len(s.config.Server.ModelsFor(SlotChat)) == 0) {
		input = SlotInput{Source: SourceNone, Effort: row.effort}
	}
	if _, err := s.SetSlotIn(ctx, tx, workspaceID, actor, SlotChat, input); err != nil {
		return false, err
	}
	return true, nil
}

// resolvePreview is the binding the test chat answers with: AI chat's while it can answer, else the
// one turning the chat on would use. It returns ErrNoChatModel without one.
func (s *Service) resolvePreview(ctx context.Context, workspaceID string) (Binding, error) {
	binding, err := s.Resolve(ctx, workspaceID, SlotChat)
	if !errors.Is(err, ErrFeatureOff) {
		return binding, err
	}
	err = s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		choice, err := s.ChatChoiceIn(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		row := slotRow{slot: SlotChat, effort: choice.Effort, model: &choice.Model}
		switch choice.Source {
		case SourceServer:
			row.usesServer = true
		case SourceProvider:
			row.providerID = &choice.ProviderID
		default:
			return ErrNoChatModel
		}
		if row.effort == "" {
			row.effort = "low"
		}
		binding, err = s.bindingOf(ctx, tx, workspaceID, SlotChat, row)
		return err
	})
	return binding, err
}

// ChatArticles is what the help chat of help center helpCenterID ("" the primary) answers from: how many
// published articles (those kept for help chat in, those kept away from AI out) and the titles of the
// limit most read in the last 30 days, else the newest. It reads them as the chat does (inHelpChat), so
// it counts the same articles, the help center on or off.
func (s *Service) ChatArticles(ctx context.Context, workspaceID, helpCenterID string, limit int) (count int, titles []string, err error) {
	var articles []store.ChatKBArticle
	if err := s.inHelpChat(ctx, workspaceID, helpCenterID, func(tx pgx.Tx) error {
		var err error
		articles, err = store.ChatKBArticlesIn(ctx, tx, workspaceID, false, "")
		return err
	}); err != nil {
		return 0, nil, err
	}
	titles = []string{}
	if len(articles) == 0 || limit <= 0 {
		return len(articles), titles, nil
	}
	ids, byID := make([]string, 0, len(articles)), map[string]string{}
	for _, article := range articles {
		ids, byID[article.ID] = append(ids, article.ID), article.Title
	}
	var picked []string
	err = s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		picked, err = store.MostReadKBArticlesIn(ctx, tx, workspaceID, ids, s.now(), limit)
		return err
	})
	for _, id := range picked {
		titles = append(titles, byID[id])
	}
	return len(articles), titles, err
}
