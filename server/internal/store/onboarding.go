package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// OnboardingGoal returns the goal the workspace gave at cloud sign-up, or nil when it gave none or was
// not created by cloud sign-up.
func (s *Store) OnboardingGoal(ctx context.Context, workspaceID string) (*string, error) {
	var goal *string
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT goal FROM workspace_onboarding WHERE workspace_id=$1`, workspaceID).Scan(&goal)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read onboarding goal: %w", err)
	}
	return goal, nil
}

// SignupAttribution returns the post or ad the workspace's cloud sign-up came from; empty when it had
// none or the workspace was not created by cloud sign-up.
func (s *Store) SignupAttribution(ctx context.Context, workspaceID string) (domain.Attribution, error) {
	var found domain.Attribution
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var seen *time.Time
		err := tx.QueryRow(ctx, `SELECT COALESCE(utm_source,''), COALESCE(utm_medium,''), COALESCE(utm_campaign,''), COALESCE(utm_content,''),
			COALESCE(utm_term,''), COALESCE(ttclid,''), COALESCE(fbclid,''), click_id_seen_at, COALESCE(referrer_host,''),
			COALESCE(landing_path,'') FROM workspace_onboarding WHERE workspace_id=$1`, workspaceID).
			Scan(&found.UTMSource, &found.UTMMedium, &found.UTMCampaign, &found.UTMContent, &found.UTMTerm, &found.TTCLID, &found.FBCLID, &seen, &found.ReferrerHost, &found.LandingPath)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if seen != nil {
			found.ClickIDSeenAt = seen.UTC()
		}
		return err
	})
	if err != nil {
		return domain.Attribution{}, fmt.Errorf("read sign-up attribution: %w", err)
	}
	return found, nil
}

// OnboardingPatch is a change to the About your team answers: a field whose Set is true is written,
// with a nil value clearing the answer; the others are kept. RenewalMonth is "YYYY-MM".
type OnboardingPatch struct {
	AgentCount      Optional[int]
	CurrentTool     Optional[string]
	TicketsPerMonth Optional[string]
	RenewalMonth    Optional[string]
	Pain            Optional[string]
}

// Optional is a patched field: Set says it was given, Value nil clears it.
type Optional[T any] struct {
	Set   bool
	Value *T
}

const onboardingAnswersColumns = `agent_count, current_tool, tickets_per_month, to_char(renewal_month,'YYYY-MM'), pain, answers_updated_at`

func scanOnboardingAnswers(row pgx.Row) (domain.OnboardingAnswers, error) {
	var answers domain.OnboardingAnswers
	err := row.Scan(&answers.AgentCount, &answers.CurrentTool, &answers.TicketsPerMonth, &answers.RenewalMonth, &answers.Pain, &answers.AnsweredAt)
	if answers.AnsweredAt != nil {
		at := answers.AnsweredAt.UTC()
		answers.AnsweredAt = &at
	}
	return answers, err
}

// OnboardingAnswers reads the workspace's About your team answers; all nil when it gave none.
func (s *Store) OnboardingAnswers(ctx context.Context, workspaceID string) (domain.OnboardingAnswers, error) {
	var answers domain.OnboardingAnswers
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		answers, err = OnboardingAnswersTx(ctx, tx, workspaceID)
		return err
	})
	if err != nil {
		return domain.OnboardingAnswers{}, fmt.Errorf("read onboarding answers: %w", err)
	}
	return answers, nil
}

func OnboardingAnswersTx(ctx context.Context, tx pgx.Tx, workspaceID string) (domain.OnboardingAnswers, error) {
	answers, err := scanOnboardingAnswers(tx.QueryRow(ctx, `SELECT `+onboardingAnswersColumns+` FROM workspace_onboarding WHERE workspace_id=$1`, workspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.OnboardingAnswers{}, nil
	}
	return answers, err
}

// SetOnboardingAnswers writes the given answers and records when the team answered: an empty patch
// records that it skipped the questions. A workspace without a row (self-hosted, or created before
// sign-up kept answers) gets one that is not a cloud sign-up's, so it gets no trial emails.
func (s *Store) SetOnboardingAnswers(ctx context.Context, workspaceID string, patch OnboardingPatch, now time.Time) (domain.OnboardingAnswers, error) {
	var answers domain.OnboardingAnswers
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO workspace_onboarding(workspace_id,created_at,cloud_signup) VALUES($1,$2,false)
			ON CONFLICT (workspace_id) DO NOTHING`, workspaceID, now); err != nil {
			return err
		}
		sets, args := []string{"answers_updated_at=$2"}, []any{workspaceID, now}
		add := func(column string, set bool, value any) {
			if set {
				args = append(args, value)
				sets = append(sets, fmt.Sprintf("%s=$%d", column, len(args)))
			}
		}
		add("agent_count", patch.AgentCount.Set, patch.AgentCount.Value)
		add("current_tool", patch.CurrentTool.Set, patch.CurrentTool.Value)
		add("tickets_per_month", patch.TicketsPerMonth.Set, patch.TicketsPerMonth.Value)
		if patch.RenewalMonth.Set {
			var month *string
			if patch.RenewalMonth.Value != nil {
				first := *patch.RenewalMonth.Value + "-01"
				month = &first
			}
			args = append(args, month)
			sets = append(sets, fmt.Sprintf("renewal_month=$%d::date", len(args)))
		}
		add("pain", patch.Pain.Set, patch.Pain.Value)
		var err error
		answers, err = scanOnboardingAnswers(tx.QueryRow(ctx, `UPDATE workspace_onboarding SET `+strings.Join(sets, ",")+
			` WHERE workspace_id=$1 RETURNING `+onboardingAnswersColumns, args...))
		return err
	})
	if err != nil {
		return domain.OnboardingAnswers{}, fmt.Errorf("write onboarding answers: %w", err)
	}
	return answers, nil
}
