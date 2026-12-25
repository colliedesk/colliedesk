package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// A procedure is how a team wants AI reply drafts to handle one kind of request, with the read tools
// it may use (docs/internals/ai.md, "Procedures"). Its text is versioned like a saved reply's: version
// is the newest one, live_version the one drafts follow, and turning it on or off adds no version.

const (
	// MaxProcedures is the most procedures of a workspace outside the trash.
	MaxProcedures = 50
	// MaxLiveProcedures is the most procedures drafts choose from.
	MaxLiveProcedures = 20
	// MaxProcedureTools is the most tools one procedure may name.
	MaxProcedureTools = 10

	maxProcedureName    = 80
	maxProcedureUseWhen = 300
	maxProcedureSteps   = 8000
	maxProcedureHandOff = 1000

	// procedureTrashRetention is how long a deleted procedure can be restored.
	procedureTrashRetention = 30 * 24 * time.Hour
)

var (
	// ErrProcedureNotFound means no procedure with that id in this workspace, in the state the call needs.
	ErrProcedureNotFound = errors.New("no procedure with that id in this workspace")
	// ErrProcedureNotLive means the procedure asked for is not live, so no draft follows it.
	ErrProcedureNotLive = errors.New("that procedure is not live")
	// ErrProcedureVersionNotFound means the procedure has no version with that number.
	ErrProcedureVersionNotFound = errors.New("the procedure has no version with that number")
	// ErrProcedureChanged means it was changed since the updated_at the caller sent.
	ErrProcedureChanged = errors.New("the procedure was changed since it was read")
	// ErrProcedureNameTaken means another procedure of the workspace has that name.
	ErrProcedureNameTaken = errors.New("another procedure of this workspace has that name")
	// ErrProcedureLimit means the workspace already has MaxProcedures procedures.
	ErrProcedureLimit = errors.New("the workspace has as many procedures as it may")
	// ErrConfirmLiveNeeded means a suggestion that was never live was asked to go live without a person's
	// confirmation that they read it.
	ErrConfirmLiveNeeded = errors.New("a procedure suggested from history goes live only once a person confirmed reading it")
	// ErrProcedureLiveLimit means MaxLiveProcedures procedures are already live.
	ErrProcedureLiveLimit = errors.New("the workspace has as many live procedures as it may")
)

// ProcedureToolRef names one tool of one lookup server.
type ProcedureToolRef struct {
	ServerID string `json:"server_id"`
	Tool     string `json:"tool"`
}

// ProcedureTool is a tool a procedure names, as it stands now.
type ProcedureTool struct {
	ServerID          string  `json:"server_id"`
	ServerLabel       string  `json:"server_label"`
	Tool              string  `json:"tool"`
	Title             *string `json:"title"`
	Available         bool    `json:"available"`
	UnavailableReason *string `json:"unavailable_reason"`
}

// ProcedureChange is who made one version of a procedure, and how.
type ProcedureChange struct {
	Version             int                      `json:"version"`
	Kind                string                   `json:"kind"`
	RestoredFromVersion *int                     `json:"restored_from_version"`
	ChangedBy           *domain.SavedReplyPerson `json:"changed_by"`
	Token               *domain.SavedReplyToken  `json:"token"`
	CreatedAt           time.Time                `json:"created_at"`
}

// ProcedureVersion is one version with the text and tools it had.
type ProcedureVersion struct {
	ProcedureChange
	Name        string          `json:"name"`
	UseWhen     string          `json:"use_when"`
	Steps       string          `json:"steps"`
	HandOffWhen string          `json:"hand_off_when"`
	Tools       []ProcedureTool `json:"tools"`
}

// ProcedureNumbers is what the drafts written under a procedure in the last 30 days came to.
type ProcedureNumbers struct {
	Drafts       int    `json:"drafts"`
	Sent         int    `json:"sent"`
	Corrected    int    `json:"corrected"`
	HandedOff    int    `json:"handed_off"`
	Resolved     int    `json:"resolved"`
	CostMicroUSD *int64 `json:"cost_micro_usd"`
}

// ProcedureReplay is the latest finished replay of past conversations that tried a procedure.
type ProcedureReplay struct {
	RunID   string    `json:"run_id"`
	Version int       `json:"version"`
	At      time.Time `json:"at"`
	// UsedFor and Scored are the run's by_procedure chosen and scored for this procedure.
	UsedFor int `json:"used_for"`
	Scored  int `json:"scored"`
}

// ProcedureSource is a conversation a suggested procedure was written from.
type ProcedureSource struct {
	ConversationID string    `json:"conversation_id"`
	Number         int64     `json:"number"`
	Subject        *string   `json:"subject"`
	ResolvedAt     time.Time `json:"resolved_at"`
}

// Procedure is one procedure as the API shows it.
type Procedure struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	UseWhen     string           `json:"use_when"`
	Steps       string           `json:"steps"`
	HandOffWhen string           `json:"hand_off_when"`
	Tools       []ProcedureTool  `json:"tools"`
	Version     int              `json:"version"`
	LiveVersion *int             `json:"live_version"`
	Numbers     ProcedureNumbers `json:"numbers_30d"`
	LastReplay  *ProcedureReplay `json:"last_replay"`
	LastChange  *ProcedureChange `json:"last_change"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
	DeletedAt   *time.Time       `json:"deleted_at"`
	PurgesAt    *time.Time       `json:"purges_at"`
	// Origin is person, or history for a suggestion; NeedsConfirmation says a suggestion was never
	// made live, so turning it on the first time takes a person's confirmation.
	Origin              string            `json:"origin"`
	NeedsConfirmation   bool              `json:"needs_confirmation"`
	Warnings            []DraftWarning    `json:"warnings"`
	SourceConversations []ProcedureSource `json:"source_conversations"`

	refs []ProcedureToolRef
}

// ProcedureList is the workspace's procedures and its limits.
type ProcedureList struct {
	Items     []Procedure `json:"items"`
	Limit     int         `json:"limit"`
	LiveLimit int         `json:"live_limit"`
	// Suggestion is the newest run of suggestions from history, nil before one.
	Suggestion *SuggestionRun `json:"suggestion"`
}

// ProcedureInput writes a new procedure.
type ProcedureInput struct {
	Name, UseWhen, Steps, HandOffWhen string
	Tools                             []ProcedureToolRef
}

// ProcedureEdit changes what is not nil. Seen is the updated_at the caller read. Live true makes the
// newest version, after this change, the one drafts follow; false stops it.
type ProcedureEdit struct {
	Seen                              time.Time
	Name, UseWhen, Steps, HandOffWhen *string
	Tools                             *[]ProcedureToolRef
	Live                              *bool
	// ConfirmLive says a person read a suggestion that was never live.
	ConfirmLive bool
}

// procedureText is the versioned part of a procedure.
type procedureText struct {
	name, useWhen, steps, handOffWhen string
	tools                             []ProcedureToolRef
}

func (t procedureText) equal(other procedureText) bool {
	return t.name == other.name && t.useWhen == other.useWhen && t.steps == other.steps &&
		t.handOffWhen == other.handOffWhen && slices.Equal(t.tools, other.tools)
}

// cleanProcedureField trims a field and checks its length in characters.
func cleanProcedureField(value, field string, min, max int) (string, error) {
	value = strings.TrimSpace(value)
	length := utf8.RuneCountInString(value)
	if length < min || length > max || strings.ContainsRune(value, 0) {
		if min == 0 {
			return "", invalid("%s is at most %d characters.", field, max)
		}
		return "", invalid("%s needs %d to %d characters.", field, min, max)
	}
	return value, nil
}

func cleanProcedureText(text procedureText) (procedureText, error) {
	var err error
	if text.name, err = cleanProcedureField(text.name, "name", 1, maxProcedureName); err != nil {
		return text, err
	}
	if strings.ContainsFunc(text.name, unicode.IsControl) {
		return text, invalid("name is one line of text.")
	}
	if text.useWhen, err = cleanProcedureField(text.useWhen, "use_when", 1, maxProcedureUseWhen); err != nil {
		return text, err
	}
	if text.steps, err = cleanProcedureField(text.steps, "steps", 1, maxProcedureSteps); err != nil {
		return text, err
	}
	text.handOffWhen, err = cleanProcedureField(text.handOffWhen, "hand_off_when", 0, maxProcedureHandOff)
	return text, err
}

// lookupToolStates is every tool of the workspace's lookup servers, for showing what a procedure names.
type lookupToolStates map[string]*lookupServerState

type lookupServerState struct {
	label   string
	enabled bool
	tools   map[string]lookupToolState
}

type lookupToolState struct {
	title            *string
	offered, allowed bool
}

func loadLookupToolStates(ctx context.Context, tx pgx.Tx, workspaceID string) (lookupToolStates, error) {
	rows, err := tx.Query(ctx, `SELECT s.id::text,s.label,s.enabled,t.name,t.title,t.offered,t.allowed
		FROM ai_lookup_servers s LEFT JOIN ai_lookup_tools t ON t.workspace_id=s.workspace_id AND t.server_id=s.id
		WHERE s.workspace_id=$1`, workspaceID)
	if err != nil {
		return nil, err
	}
	states := lookupToolStates{}
	var id, label string
	var enabled bool
	var name, title *string
	var offered, allowed *bool
	_, err = pgx.ForEachRow(rows, []any{&id, &label, &enabled, &name, &title, &offered, &allowed}, func() error {
		server := states[id]
		if server == nil {
			server = &lookupServerState{label: label, enabled: enabled, tools: map[string]lookupToolState{}}
			states[id] = server
		}
		if name != nil {
			server.tools[*name] = lookupToolState{title: title, offered: *offered, allowed: *allowed}
		}
		return nil
	})
	return states, err
}

func (states lookupToolStates) view(ref ProcedureToolRef) ProcedureTool {
	view := ProcedureTool{ServerID: ref.ServerID, Tool: ref.Tool}
	reason := ""
	server := states[ref.ServerID]
	if server == nil {
		reason = "server_removed"
	} else {
		view.ServerLabel = server.label
		tool, found := server.tools[ref.Tool]
		view.Title = tool.title
		switch {
		case !server.enabled:
			reason = "server_off"
		case !found || !tool.offered:
			reason = "tool_gone"
		case !tool.allowed:
			reason = "tool_off"
		}
	}
	view.Available = reason == ""
	if reason != "" {
		view.UnavailableReason = &reason
	}
	return view
}

func (states lookupToolStates) views(refs []ProcedureToolRef) []ProcedureTool {
	views := make([]ProcedureTool, 0, len(refs))
	for _, ref := range refs {
		views = append(views, states.view(ref))
	}
	return views
}

// checkProcedureTools refuses a tool a draft could not be offered now, and drops repeats. A server of
// another workspace is not in states, so it reads as removed.
func checkProcedureTools(states lookupToolStates, refs, kept []ProcedureToolRef) ([]ProcedureToolRef, error) {
	checked := []ProcedureToolRef{}
	for _, ref := range refs {
		ref.ServerID, ref.Tool = strings.ToLower(ref.ServerID), strings.TrimSpace(ref.Tool)
		view := states.view(ref)
		if !view.Available && !slices.Contains(kept, ref) {
			name := ref.Tool
			if view.ServerLabel != "" {
				name = view.ServerLabel + " / " + ref.Tool
			}
			return nil, invalid("The tool %s cannot be used: it is not an allowed read tool of a lookup server of this workspace (%s). Allow it under Settings, Built-in AI, Lookups, or leave it out.", name, *view.UnavailableReason)
		}
		if !slices.Contains(checked, ref) {
			checked = append(checked, ref)
		}
	}
	if len(checked) > MaxProcedureTools {
		return nil, invalid("A procedure may name at most %d tools.", MaxProcedureTools)
	}
	return checked, nil
}

const procedureChangeColumns = `v.version,v.kind,v.restored_from_version,v.changed_by_agent_id::text,COALESCE(NULLIF(a.display_name,''),a.email),
	v.token_id::text,v.token_label,v.created_at`

// procedureChangeRow receives procedureChangeColumns.
type procedureChangeRow struct {
	change                             ProcedureChange
	agentID, name, tokenID, tokenLabel *string
}

func (r *procedureChangeRow) targets() []any {
	return []any{&r.change.Version, &r.change.Kind, &r.change.RestoredFromVersion, &r.agentID, &r.name, &r.tokenID, &r.tokenLabel, &r.change.CreatedAt}
}

func (r *procedureChangeRow) value() ProcedureChange {
	change := r.change
	change.CreatedAt = change.CreatedAt.UTC()
	if r.agentID != nil && r.name != nil {
		change.ChangedBy = &domain.SavedReplyPerson{AgentID: r.agentID, Name: *r.name}
	}
	if r.tokenLabel != nil {
		change.Token = &domain.SavedReplyToken{ID: r.tokenID, Label: *r.tokenLabel}
	}
	return change
}

const procedureSelect = `SELECT p.id::text,p.name,p.use_when,p.steps,p.hand_off_when,p.tools,p.version,p.live_version,
	p.created_at,p.updated_at,p.deleted_at,p.origin,p.origin='history' AND p.confirmed_at IS NULL,p.warnings,` + procedureChangeColumns + `
	FROM ai_procedures p
	JOIN ai_procedure_versions v ON v.workspace_id=p.workspace_id AND v.procedure_id=p.id AND v.version=p.version
	LEFT JOIN agents a ON a.workspace_id=v.workspace_id AND a.id=v.changed_by_agent_id`

func scanProcedure(row pgx.CollectableRow) (Procedure, error) {
	var p Procedure
	var tools, warnings []byte
	var change procedureChangeRow
	targets := append([]any{&p.ID, &p.Name, &p.UseWhen, &p.Steps, &p.HandOffWhen, &tools, &p.Version, &p.LiveVersion,
		&p.CreatedAt, &p.UpdatedAt, &p.DeletedAt, &p.Origin, &p.NeedsConfirmation, &warnings}, change.targets()...)
	if err := row.Scan(targets...); err != nil {
		return p, err
	}
	p.CreatedAt, p.UpdatedAt = p.CreatedAt.UTC(), p.UpdatedAt.UTC()
	if p.DeletedAt != nil {
		deleted := p.DeletedAt.UTC()
		purges := deleted.Add(procedureTrashRetention)
		p.DeletedAt, p.PurgesAt = &deleted, &purges
	}
	last := change.value()
	p.LastChange = &last
	p.Warnings, p.SourceConversations = []DraftWarning{}, []ProcedureSource{}
	var stored []DraftWarning
	if err := json.Unmarshal(warnings, &stored); err != nil {
		return p, err
	}
	// A warning goes once a person edited the text it was about out.
	text := strings.Join([]string{p.Name, p.UseWhen, p.Steps, p.HandOffWhen}, "\n")
	for _, warning := range stored {
		if strings.Contains(text, warning.Value) {
			p.Warnings = append(p.Warnings, warning)
		}
	}
	return p, json.Unmarshal(tools, &p.refs)
}

// readProcedures runs procedureSelect with the given end and shows each procedure's tools and its
// numbers as of now.
func readProcedures(ctx context.Context, tx pgx.Tx, workspaceID string, now time.Time, end string, args ...any) ([]Procedure, error) {
	rows, err := tx.Query(ctx, procedureSelect+` WHERE p.workspace_id=$1 `+end, append([]any{workspaceID}, args...)...)
	if err != nil {
		return nil, err
	}
	procedures, err := pgx.CollectRows(rows, scanProcedure)
	if err != nil || len(procedures) == 0 {
		return []Procedure{}, err
	}
	states, err := loadLookupToolStates(ctx, tx, workspaceID)
	if err != nil {
		return nil, err
	}
	for i := range procedures {
		procedures[i].Tools = states.views(procedures[i].refs)
	}
	if err := fillProcedureSources(ctx, tx, workspaceID, procedures); err != nil {
		return nil, err
	}
	if err := fillProcedureReplays(ctx, tx, workspaceID, procedures); err != nil {
		return nil, err
	}
	return procedures, fillProcedureNumbers(ctx, tx, workspaceID, procedures, now)
}

// fillProcedureSources adds the conversations each suggestion was written from, newest first.
func fillProcedureSources(ctx context.Context, tx pgx.Tx, workspaceID string, procedures []Procedure) error {
	index := map[string]int{}
	ids := []string{}
	for i, p := range procedures {
		if p.Origin == "history" {
			index[p.ID], ids = i, append(ids, p.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT x.procedure_id::text,c.id::text,c.number,c.subject,`+domain.ConversationAskedAtSQL+`
		FROM ai_procedure_sources x JOIN conversations c ON c.workspace_id=x.workspace_id AND c.id=x.conversation_id
		WHERE x.workspace_id=$1 AND x.procedure_id=ANY($2::uuid[]) ORDER BY 5 DESC,c.id`, workspaceID, ids)
	if err != nil {
		return err
	}
	var procedure string
	var source ProcedureSource
	var subject string
	_, err = pgx.ForEachRow(rows, []any{&procedure, &source.ConversationID, &source.Number, &subject, &source.ResolvedAt}, func() error {
		one, title := source, subject
		one.Subject, one.ResolvedAt = &title, one.ResolvedAt.UTC()
		p := &procedures[index[procedure]]
		p.SourceConversations = append(p.SourceConversations, one)
		return nil
	})
	return err
}

// readProcedure is one procedure of the workspace, also one in the trash.
func readProcedure(ctx context.Context, tx pgx.Tx, workspaceID, id string, now time.Time) (Procedure, error) {
	if !isUUID(id) {
		return Procedure{}, ErrProcedureNotFound
	}
	procedures, err := readProcedures(ctx, tx, workspaceID, now, `AND p.id=$2`, id)
	if err != nil {
		return Procedure{}, err
	}
	if len(procedures) == 0 {
		return Procedure{}, ErrProcedureNotFound
	}
	return procedures[0], nil
}

// Procedures lists the workspace's procedures by name, or those in the trash, the last deleted first.
func (s *Service) Procedures(ctx context.Context, workspaceID string, trash bool) (ProcedureList, error) {
	list := ProcedureList{Limit: MaxProcedures, LiveLimit: MaxLiveProcedures}
	end := `AND p.deleted_at IS NULL ORDER BY lower(p.name),p.id`
	if trash {
		end = `AND p.deleted_at IS NOT NULL ORDER BY p.deleted_at DESC,p.id`
	}
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		if list.Items, err = readProcedures(ctx, tx, workspaceID, s.now(), end); err != nil {
			return err
		}
		list.Suggestion, err = newestSuggestionRun(ctx, tx, workspaceID)
		return err
	})
	return list, err
}

// GetProcedure is one procedure, also one in the trash.
func (s *Service) GetProcedure(ctx context.Context, workspaceID, id string) (Procedure, error) {
	var procedure Procedure
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		procedure, err = readProcedure(ctx, tx, workspaceID, id, s.now())
		return err
	})
	return procedure, err
}

// ProcedureVersions is one page of a procedure's versions, newest first, older than before (0 for
// the newest), and the number to ask the next page with, nil on the last one.
func (s *Service) ProcedureVersions(ctx context.Context, workspaceID, id string, limit, before int) ([]ProcedureVersion, *int, error) {
	if !isUUID(id) {
		return nil, nil, ErrProcedureNotFound
	}
	versions := []ProcedureVersion{}
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_procedures WHERE workspace_id=$1 AND id=$2)`, workspaceID, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrProcedureNotFound
		}
		states, err := loadLookupToolStates(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT v.name,v.use_when,v.steps,v.hand_off_when,v.tools,`+procedureChangeColumns+`
			FROM ai_procedure_versions v LEFT JOIN agents a ON a.workspace_id=v.workspace_id AND a.id=v.changed_by_agent_id
			WHERE v.workspace_id=$1 AND v.procedure_id=$2 AND ($3=0 OR v.version<$3) ORDER BY v.version DESC LIMIT $4`,
			workspaceID, id, before, limit+1)
		if err != nil {
			return err
		}
		versions, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (ProcedureVersion, error) {
			var v ProcedureVersion
			var tools []byte
			var change procedureChangeRow
			targets := append([]any{&v.Name, &v.UseWhen, &v.Steps, &v.HandOffWhen, &tools}, change.targets()...)
			if err := row.Scan(targets...); err != nil {
				return v, err
			}
			v.ProcedureChange = change.value()
			var refs []ProcedureToolRef
			if err := json.Unmarshal(tools, &refs); err != nil {
				return v, err
			}
			v.Tools = states.views(refs)
			return v, nil
		})
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	var next *int
	if len(versions) > limit {
		versions = versions[:limit]
		next = &versions[limit-1].Version
	}
	return versions, next, nil
}

// lockProcedures orders the workspace's writes of procedures, so limits and version numbers hold.
func lockProcedures(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "ai-procedures:"+workspaceID)
	return err
}

// addProcedureVersion records the procedure's current text and tools as version p.version. The
// caller wrote the row in tx first, under lockProcedures.
func addProcedureVersion(ctx context.Context, tx pgx.Tx, workspaceID, id string, actor Actor, kind string, restoredFrom *int) error {
	_, err := tx.Exec(ctx, `INSERT INTO ai_procedure_versions(workspace_id,procedure_id,version,kind,restored_from_version,
			name,use_when,steps,hand_off_when,tools,changed_by_agent_id,token_id,token_label,created_at)
		SELECT p.workspace_id,p.id,p.version,$3,$4,p.name,p.use_when,p.steps,p.hand_off_when,p.tools,$5,t.id,t.label,clock_timestamp()
		FROM ai_procedures p LEFT JOIN sessions t ON t.workspace_id=p.workspace_id AND t.id=$6
		WHERE p.workspace_id=$1 AND p.id=$2`,
		workspaceID, id, kind, restoredFrom, nullable(actor.AgentID), nullable(actor.TokenID))
	if err != nil {
		return fmt.Errorf("record procedure version: %w", err)
	}
	return nil
}

func isProcedureNameTaken(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "ai_procedures_name"
}

// writeProcedure runs write in a transaction of the workspace under lockProcedures and answers the
// procedure it wrote.
func (s *Service) writeProcedure(ctx context.Context, workspaceID string, write func(pgx.Tx) (string, error)) (Procedure, error) {
	var procedure Procedure
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := lockProcedures(ctx, tx, workspaceID); err != nil {
			return err
		}
		id, err := write(tx)
		if err != nil {
			return err
		}
		procedure, err = readProcedure(ctx, tx, workspaceID, id, s.now())
		return err
	})
	if isProcedureNameTaken(err) {
		return Procedure{}, ErrProcedureNameTaken
	}
	if err != nil {
		return Procedure{}, err
	}
	return procedure, nil
}

// CreateProcedure writes a procedure that is not live.
func (s *Service) CreateProcedure(ctx context.Context, workspaceID string, actor Actor, input ProcedureInput) (Procedure, error) {
	text, err := cleanProcedureText(procedureText{name: input.Name, useWhen: input.UseWhen, steps: input.Steps, handOffWhen: input.HandOffWhen})
	if err != nil {
		return Procedure{}, err
	}
	return s.writeProcedure(ctx, workspaceID, func(tx pgx.Tx) (string, error) {
		if err := checkProcedureRoom(ctx, tx, workspaceID); err != nil {
			return "", err
		}
		states, err := loadLookupToolStates(ctx, tx, workspaceID)
		if err != nil {
			return "", err
		}
		refs, err := checkProcedureTools(states, input.Tools, nil)
		if err != nil {
			return "", err
		}
		tools, err := json.Marshal(refs)
		if err != nil {
			return "", err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO ai_procedures(workspace_id,name,use_when,steps,hand_off_when,tools,created_by_agent_id,created_at,updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,clock_timestamp(),clock_timestamp()) RETURNING id::text`,
			workspaceID, text.name, text.useWhen, text.steps, text.handOffWhen, tools, nullable(actor.AgentID)).Scan(&id); err != nil {
			return "", err
		}
		return id, addProcedureVersion(ctx, tx, workspaceID, id, actor, "create", nil)
	})
}

// checkProcedureRoom refuses one more procedure outside the trash than MaxProcedures.
func checkProcedureRoom(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM ai_procedures WHERE workspace_id=$1 AND deleted_at IS NULL`, workspaceID).Scan(&count); err != nil {
		return err
	}
	if count >= MaxProcedures {
		return ErrProcedureLimit
	}
	return nil
}

// procedureToChange reads a procedure a write is about: outside the trash, or in it when trashed, and
// still as the caller saw it.
func (s *Service) procedureToChange(ctx context.Context, tx pgx.Tx, workspaceID, id string, seen time.Time, trashed bool) (Procedure, error) {
	procedure, err := readProcedure(ctx, tx, workspaceID, id, s.now())
	if err != nil {
		return procedure, err
	}
	if (procedure.DeletedAt != nil) != trashed {
		return procedure, ErrProcedureNotFound
	}
	if !procedure.UpdatedAt.Equal(seen) {
		return procedure, ErrProcedureChanged
	}
	return procedure, nil
}

func (p Procedure) text() procedureText {
	return procedureText{name: p.Name, useWhen: p.UseWhen, steps: p.Steps, handOffWhen: p.HandOffWhen, tools: p.refs}
}

// saveProcedureText writes text as the procedure's next version.
func saveProcedureText(ctx context.Context, tx pgx.Tx, workspaceID, id string, text procedureText, actor Actor, kind string, restoredFrom *int) error {
	if text.tools == nil {
		text.tools = []ProcedureToolRef{}
	}
	tools, err := json.Marshal(text.tools)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE ai_procedures SET name=$3,use_when=$4,steps=$5,hand_off_when=$6,tools=$7,version=version+1,updated_at=clock_timestamp()
		WHERE workspace_id=$1 AND id=$2`, workspaceID, id, text.name, text.useWhen, text.steps, text.handOffWhen, tools); err != nil {
		return err
	}
	return addProcedureVersion(ctx, tx, workspaceID, id, actor, kind, restoredFrom)
}

// UpdateProcedure edits a procedure, turns it on or off, or both, all or nothing.
func (s *Service) UpdateProcedure(ctx context.Context, workspaceID string, actor Actor, id string, edit ProcedureEdit) (Procedure, error) {
	return s.writeProcedure(ctx, workspaceID, func(tx pgx.Tx) (string, error) {
		current, err := s.procedureToChange(ctx, tx, workspaceID, id, edit.Seen, false)
		if err != nil {
			return "", err
		}
		text := current.text()
		for _, field := range []struct {
			to   *string
			from *string
		}{{&text.name, edit.Name}, {&text.useWhen, edit.UseWhen}, {&text.steps, edit.Steps}, {&text.handOffWhen, edit.HandOffWhen}} {
			if field.from != nil {
				*field.to = *field.from
			}
		}
		if text, err = cleanProcedureText(text); err != nil {
			return "", err
		}
		if edit.Tools != nil {
			states, err := loadLookupToolStates(ctx, tx, workspaceID)
			if err != nil {
				return "", err
			}
			if text.tools, err = checkProcedureTools(states, *edit.Tools, current.refs); err != nil {
				return "", err
			}
		}
		version := current.Version
		if !text.equal(current.text()) {
			if err := saveProcedureText(ctx, tx, workspaceID, id, text, actor, "edit", nil); err != nil {
				return "", err
			}
			version++
		}
		if edit.Live != nil {
			if *edit.Live && current.NeedsConfirmation {
				if !edit.ConfirmLive {
					return "", ErrConfirmLiveNeeded
				}
				if _, err := tx.Exec(ctx, `UPDATE ai_procedures SET confirmed_at=$3 WHERE workspace_id=$1 AND id=$2`, workspaceID, id, s.now().UTC()); err != nil {
					return "", err
				}
			}
			if err := s.setProcedureLive(ctx, tx, workspaceID, actor, current, text.name, version, *edit.Live); err != nil {
				return "", err
			}
		}
		return id, nil
	})
}

// setProcedureLive makes version the one drafts follow, or stops the procedure, and keeps that in
// the AI settings history. Nothing happens when it already is so.
func (s *Service) setProcedureLive(ctx context.Context, tx pgx.Tx, workspaceID string, actor Actor, current Procedure, name string, version int, live bool) error {
	var next *int
	kind := "procedure_off"
	if live {
		next, kind = &version, "procedure_live"
	}
	if (next == nil && current.LiveVersion == nil) || (next != nil && current.LiveVersion != nil && *next == *current.LiveVersion) {
		return nil
	}
	if live && current.LiveVersion == nil {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ai_procedures WHERE workspace_id=$1 AND live_version IS NOT NULL`, workspaceID).Scan(&count); err != nil {
			return err
		}
		if count >= MaxLiveProcedures {
			return ErrProcedureLiveLimit
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE ai_procedures SET live_version=$3,updated_at=clock_timestamp() WHERE workspace_id=$1 AND id=$2`,
		workspaceID, current.ID, next); err != nil {
		return err
	}
	detail := map[string]any{"name": name}
	if live {
		detail["version"] = version
	}
	return addEvent(ctx, tx, workspaceID, kind, actor, "", "", "", detail, s.now().UTC())
}

// RestoreProcedureVersion makes an earlier version's text and tools the newest one. What is live
// stays live.
func (s *Service) RestoreProcedureVersion(ctx context.Context, workspaceID string, actor Actor, id string, version int, seen time.Time) (Procedure, error) {
	return s.writeProcedure(ctx, workspaceID, func(tx pgx.Tx) (string, error) {
		if _, err := s.procedureToChange(ctx, tx, workspaceID, id, seen, false); err != nil {
			return "", err
		}
		var text procedureText
		var tools []byte
		err := tx.QueryRow(ctx, `SELECT name,use_when,steps,hand_off_when,tools FROM ai_procedure_versions
			WHERE workspace_id=$1 AND procedure_id=$2 AND version=$3`, workspaceID, id, version).
			Scan(&text.name, &text.useWhen, &text.steps, &text.handOffWhen, &tools)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrProcedureVersionNotFound
		}
		if err != nil {
			return "", err
		}
		if err := json.Unmarshal(tools, &text.tools); err != nil {
			return "", err
		}
		return id, saveProcedureText(ctx, tx, workspaceID, id, text, actor, "restore", &version)
	})
}

// DeleteProcedure moves a procedure to the trash and stops it at once.
func (s *Service) DeleteProcedure(ctx context.Context, workspaceID string, actor Actor, id string, seen time.Time) error {
	_, err := s.writeProcedure(ctx, workspaceID, func(tx pgx.Tx) (string, error) {
		current, err := s.procedureToChange(ctx, tx, workspaceID, id, seen, false)
		if err != nil {
			return "", err
		}
		if err := s.setProcedureLive(ctx, tx, workspaceID, actor, current, current.Name, current.Version, false); err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_procedures SET deleted_at=$3,deleted_by_agent_id=$4,version=version+1,updated_at=clock_timestamp()
			WHERE workspace_id=$1 AND id=$2`, workspaceID, id, s.now().UTC(), nullable(actor.AgentID)); err != nil {
			return "", err
		}
		return id, addProcedureVersion(ctx, tx, workspaceID, id, actor, "delete", nil)
	})
	return err
}

// RestoreProcedure takes a procedure out of the trash, not live.
func (s *Service) RestoreProcedure(ctx context.Context, workspaceID string, actor Actor, id string, seen time.Time) (Procedure, error) {
	return s.writeProcedure(ctx, workspaceID, func(tx pgx.Tx) (string, error) {
		if _, err := s.procedureToChange(ctx, tx, workspaceID, id, seen, true); err != nil {
			return "", err
		}
		if err := checkProcedureRoom(ctx, tx, workspaceID); err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_procedures SET deleted_at=NULL,deleted_by_agent_id=NULL,version=version+1,updated_at=clock_timestamp()
			WHERE workspace_id=$1 AND id=$2`, workspaceID, id); err != nil {
			return "", err
		}
		return id, addProcedureVersion(ctx, tx, workspaceID, id, actor, "undelete", nil)
	})
}
