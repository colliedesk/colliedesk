package store

import (
	"context"
	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store runs every query in a workspace-scoped transaction (row-level security applies) except the
// few reviewed cross-workspace lookups, which use database.DB.Privileged.
type Store struct {
	db       *database.DB
	outbound OutboundPolicy
	// channels routes what arrives and every reply through the channel types; see WithChannels.
	channels *channels.Registry
	// sealKeys seal channel secrets (MAILBOX_TOKEN_KEYS); see WithSealKeys.
	sealKeys tokenseal.Keys
	// limits turns on the trial, lock and agent cap of the hosted cloud; the zero value (self-hosted) has none.
	limits bool
	// plansOnSale are the plans this server sells; a seat refusal points to the next one up.
	plansOnSale []string
	clock       func() time.Time
	// paidStorage replaces the storage cap of plans that count imported files when above zero; tests use a small one.
	paidStorage int64
	// objects is attachment storage, used to verify and discard objects; nil skips both.
	objects attachments.Storage
	// appHost and helpCenterDomain name the help center hosts a reply's links are read on; see
	// WithHelpCenterHosts.
	appHost, helpCenterDomain string
	// aboutLines start the line of a customer's email that names the article it was written from; see
	// WithArticleAboutLines.
	aboutLines []string
	// surveyLinks says this server has an address a customer can open, so it asks for ratings; see
	// WithSurveyLinks.
	surveyLinks bool
}

func New(pool *pgxpool.Pool) *Store {
	return NewWithDB(database.New(pool))
}

// NewWithDB uses db as is, for example one built with database.NewSplit.
func NewWithDB(db *database.DB) *Store {
	return &Store{db: db}
}

// scoped runs fn in one transaction scoped to the workspace and returns its result.
func scoped[T any](ctx context.Context, s *Store, workspaceID string, fn func(pgx.Tx) (T, error)) (T, error) {
	var result T
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		result, err = fn(tx)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

// WithPlanLimits returns a store that applies the hosted cloud's trial and lock rules. Without it
// (self-hosted) there is no trial and no lock.
func (s *Store) WithPlanLimits(enabled bool) *Store {
	copy := *s
	copy.limits = enabled
	return &copy
}

// WithPaidStorageBytes returns a store that applies cap instead of the attachment cap of any plan that counts imported files.
// Zero keeps the default.
func (s *Store) WithPaidStorageBytes(cap int64) *Store {
	copy := *s
	copy.paidStorage = cap
	return &copy
}

// WithPlansOnSale returns a store whose seat refusals point to the next plan up among plans.
func (s *Store) WithPlansOnSale(plans []string) *Store {
	copy := *s
	copy.plansOnSale = plans
	return &copy
}

// WithClock returns a store that reads now from the given clock; tests move it instead of sleeping.
func (s *Store) WithClock(now func() time.Time) *Store {
	copy := *s
	copy.clock = now
	return &copy
}

func (s *Store) now() time.Time {
	if s.clock != nil {
		return s.clock().UTC()
	}
	return time.Now().UTC()
}

// Now is the store's clock, for an adapter that runs in the store's transaction.
func (s *Store) Now() time.Time { return s.now() }
