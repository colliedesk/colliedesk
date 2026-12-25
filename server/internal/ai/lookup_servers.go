package ai

import (
	"bytes"
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/colliedesk/colliedesk/server/internal/lookup"
	"github.com/jackc/pgx/v5"
	"golang.org/x/net/http/httpguts"
)

// Lookup servers are the MCP servers a workspace connects so reply drafts can read customer data
// from them (docs/internals/ai.md, "Lookups"). An admin allows each tool; a tool that changes or
// disappears is turned off, and nothing turns one on by itself.

const (
	// MaxLookupServers is the most lookup servers of a workspace.
	MaxLookupServers = 5
	// MaxAllowedLookupTools is the most tools a workspace's drafts may be offered.
	MaxAllowedLookupTools = 10
	// maxLookupCredential is the most characters of a credential; signed tokens are long.
	maxLookupCredential = 4000
)

var (
	// ErrLookupNotFound means no lookup server with that id in this workspace.
	ErrLookupNotFound = errors.New("no lookup server with that id in this workspace")
	// ErrLookupLimit means the workspace already has MaxLookupServers servers.
	ErrLookupLimit = errors.New("the workspace has as many lookup servers as it may")
	// ErrLookupNameTaken means another lookup server of the workspace has that name.
	ErrLookupNameTaken = errors.New("another lookup server of this workspace has that name")
	// ErrLookupToolLimit means the change would allow more than MaxAllowedLookupTools tools.
	ErrLookupToolLimit = errors.New("the workspace would allow too many lookup tools")
	// ErrLookupNoCredential means the server was added without a credential.
	ErrLookupNoCredential = errors.New("this lookup server takes no credential")
)

// LookupCheckError is a server that could not be read: nothing was saved.
type LookupCheckError struct{ Code lookup.Code }

func (e *LookupCheckError) Error() string { return "the lookup server check failed: " + string(e.Code) }

// LookupToolError refuses one tool of a change. Changed means it is no longer the tool that was read.
type LookupToolError struct {
	Tool    string
	Changed bool
	Message string
}

func (e *LookupToolError) Error() string { return e.Message }

// LookupTool is one tool a server offered when it was last read.
type LookupTool struct {
	Name             string            `json:"name"`
	Title            *string           `json:"title"`
	Description      string            `json:"description"`
	Arguments        []lookup.Argument `json:"arguments"`
	ReadOnly         bool              `json:"read_only"`
	Fingerprint      string            `json:"fingerprint"`
	Allowed          bool              `json:"allowed"`
	CustomerArgument *string           `json:"customer_argument"`
	AnyCustomer      bool              `json:"any_customer"`
	ChangedAt        *time.Time        `json:"changed_at"`
	BlockedReason    *string           `json:"blocked_reason"`
}

// LookupServer is one server, without its credential.
type LookupServer struct {
	ID             string       `json:"id"`
	Label          string       `json:"label"`
	URL            string       `json:"url"`
	AuthKind       string       `json:"auth_kind"`
	HeaderName     *string      `json:"header_name"`
	CredentialHint *string      `json:"credential_hint"`
	Enabled        bool         `json:"enabled"`
	CheckStatus    string       `json:"check_status"`
	CheckErrorCode *string      `json:"check_error_code"`
	CheckedAt      time.Time    `json:"checked_at"`
	CreatedAt      time.Time    `json:"created_at"`
	Calls30d       int          `json:"calls_30d"`
	Failed30d      int          `json:"failed_30d"`
	Tools          []LookupTool `json:"tools"`
}

// LookupServerList is the workspace's servers and its limits.
type LookupServerList struct {
	Servers             []LookupServer `json:"servers"`
	ServerLimit         int            `json:"server_limit"`
	ToolLimit           int            `json:"tool_limit"`
	AllowedTools        int            `json:"allowed_tools"`
	CanStoreCredentials bool           `json:"can_store_credentials"`
}

// LookupServerInput adds a server.
type LookupServerInput struct {
	Label      string
	URL        string
	AuthKind   string
	HeaderName string
	Credential string
}

// LookupToolChoice allows one tool, as it was read: CustomerArgument is the argument Colliedesk
// fills with the contact's email, AnyCustomer says the tool is not limited to that customer.
type LookupToolChoice struct {
	Name             string
	Fingerprint      string
	CustomerArgument *string
	AnyCustomer      bool
}

// LookupToolSeen is a changed tool a person saw, as it was shown.
type LookupToolSeen struct{ Name, Fingerprint string }

// LookupServerChange changes a server; nil fields stay. The address never changes. Tools is the
// whole list of allowed tools. Reviewed clears the warning of the changed tools a person saw.
type LookupServerChange struct {
	Label    *string
	Enabled  *bool
	Tools    *[]LookupToolChoice
	Reviewed []LookupToolSeen
}

// storedLookupServer is a server row with what opens its credential.
type storedLookupServer struct {
	LookupServer
	sealed   []byte
	sealedID *string
}

type storedLookupTool struct {
	Name, Description string
	Title             *string
	InputSchema       map[string]any
	ReadOnly          bool
	Fingerprint       []byte
	Offered, Allowed  bool
	CustomerArgument  *string
	AnyCustomer       bool
	ChangedAt         *time.Time
}

func (t storedLookupTool) view() LookupTool {
	view := LookupTool{Name: t.Name, Title: t.Title, Description: t.Description, Arguments: lookup.Arguments(t.InputSchema),
		ReadOnly: t.ReadOnly, Fingerprint: hex.EncodeToString(t.Fingerprint), Allowed: t.Allowed, CustomerArgument: t.CustomerArgument,
		AnyCustomer: t.AnyCustomer}
	if view.Arguments == nil {
		view.Arguments = []lookup.Argument{}
	}
	if t.ChangedAt != nil {
		at := t.ChangedAt.UTC()
		view.ChangedAt = &at
	}
	reason := ""
	switch {
	case !t.Offered:
		reason = "not_offered"
	case !t.ReadOnly:
		reason = "not_read_only"
	case !lookup.Supported(t.InputSchema):
		reason = "schema_unsupported"
	}
	if reason != "" {
		view.BlockedReason = &reason
	}
	return view
}

func lookupSealContext(workspaceID, serverID string) string {
	return "ai-lookup-server:" + workspaceID + ":" + serverID
}

func lockLookupServers(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "ai-lookup-servers:"+workspaceID)
	return err
}

const lookupServerColumns = `id::text,label,url,auth_kind,header_name,credential_hint,enabled,check_status,check_error_code,checked_at,created_at,sealed_credential,sealed_key_id`

func scanLookupServer(row pgx.CollectableRow) (storedLookupServer, error) {
	var s storedLookupServer
	err := row.Scan(&s.ID, &s.Label, &s.URL, &s.AuthKind, &s.HeaderName, &s.CredentialHint, &s.Enabled, &s.CheckStatus, &s.CheckErrorCode,
		&s.CheckedAt, &s.CreatedAt, &s.sealed, &s.sealedID)
	s.CheckedAt, s.CreatedAt = s.CheckedAt.UTC(), s.CreatedAt.UTC()
	return s, err
}

func loadLookupServer(ctx context.Context, tx pgx.Tx, workspaceID, id string, lock bool) (storedLookupServer, error) {
	if !isUUID(id) {
		return storedLookupServer{}, ErrLookupNotFound
	}
	query := `SELECT ` + lookupServerColumns + ` FROM ai_lookup_servers WHERE workspace_id=$1 AND id=$2`
	if lock {
		query += ` FOR UPDATE`
	}
	rows, err := tx.Query(ctx, query, workspaceID, id)
	if err != nil {
		return storedLookupServer{}, err
	}
	server, err := pgx.CollectExactlyOneRow(rows, scanLookupServer)
	if errors.Is(err, pgx.ErrNoRows) {
		return storedLookupServer{}, ErrLookupNotFound
	}
	return server, err
}

// loadLookupTools reads a server's tools by name.
func loadLookupTools(ctx context.Context, tx pgx.Tx, workspaceID, serverID string) ([]storedLookupTool, error) {
	rows, err := tx.Query(ctx, `SELECT name,description,title,input_schema,read_only,fingerprint,offered,allowed,customer_argument,any_customer,changed_at
		FROM ai_lookup_tools WHERE workspace_id=$1 AND server_id=$2 ORDER BY name`, workspaceID, serverID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[storedLookupTool])
}

// viewLookupServer completes a row with its tools, changed ones first, and its last 30 days.
func (s *Service) viewLookupServer(ctx context.Context, tx pgx.Tx, workspaceID string, row storedLookupServer) (LookupServer, error) {
	server := row.LookupServer
	tools, err := loadLookupTools(ctx, tx, workspaceID, server.ID)
	if err != nil {
		return LookupServer{}, err
	}
	server.Tools = make([]LookupTool, 0, len(tools))
	for _, tool := range tools {
		server.Tools = append(server.Tools, tool.view())
	}
	changed := func(t LookupTool) int {
		if t.ChangedAt != nil {
			return 0
		}
		return 1
	}
	slices.SortFunc(server.Tools, func(a, b LookupTool) int {
		return cmp.Or(cmp.Compare(changed(a), changed(b)), cmp.Compare(a.Name, b.Name))
	})
	err = tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status='error') FROM ai_lookup_calls
		WHERE workspace_id=$1 AND server_id=$2 AND sent AND started_at>$3`, workspaceID, server.ID, s.now().UTC().AddDate(0, 0, -30)).
		Scan(&server.Calls30d, &server.Failed30d)
	return server, err
}

// readLookupServer is one server of the workspace as the API shows it.
func (s *Service) readLookupServer(ctx context.Context, tx pgx.Tx, workspaceID, id string) (LookupServer, error) {
	row, err := loadLookupServer(ctx, tx, workspaceID, id, false)
	if err != nil {
		return LookupServer{}, err
	}
	return s.viewLookupServer(ctx, tx, workspaceID, row)
}

// LookupServers lists the workspace's lookup servers, the oldest first.
func (s *Service) LookupServers(ctx context.Context, workspaceID string) (LookupServerList, error) {
	list := LookupServerList{Servers: []LookupServer{}, ServerLimit: MaxLookupServers, ToolLimit: MaxAllowedLookupTools,
		CanStoreCredentials: s.config.Keys.Configured()}
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+lookupServerColumns+` FROM ai_lookup_servers WHERE workspace_id=$1 ORDER BY created_at,id`, workspaceID)
		if err != nil {
			return err
		}
		stored, err := pgx.CollectRows(rows, scanLookupServer)
		if err != nil {
			return err
		}
		for _, row := range stored {
			server, err := s.viewLookupServer(ctx, tx, workspaceID, row)
			if err != nil {
				return err
			}
			list.Servers = append(list.Servers, server)
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM ai_lookup_tools WHERE workspace_id=$1 AND allowed`, workspaceID).Scan(&list.AllowedTools)
	})
	return list, err
}

func cleanLookupLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if label == "" || len([]rune(label)) > 80 {
		return "", invalid("Give the server a name of 1 to 80 characters.")
	}
	return label, nil
}

// cleanLookupURL checks the address of an MCP server a workspace typed. Unlike a provider's base URL
// its path is kept as typed: a server may answer only with or only without the last slash, and a
// redirect is not followed.
func (s *Service) cleanLookupURL(value string) (string, error) {
	value = strings.TrimSpace(value)
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || len(value) > 500 {
		return "", invalid("The url is the MCP server's address, for example https://mcp.example.com/mcp, without a user, a query or a fragment.")
	}
	blocked, insecure := s.publicAddress(parsed)
	if blocked {
		return "", &LookupCheckError{Code: lookup.BlockedAddress}
	}
	if insecure {
		return "", invalid("Use an https address: the customer's email and the credential must not cross the network in clear.")
	}
	return value, nil
}

// cleanLookupAuth checks how a server is signed in to.
func cleanLookupAuth(kind, header, credential string) (string, string, error) {
	header, credential = strings.TrimSpace(header), strings.TrimSpace(credential)
	switch kind {
	case "none":
		if header != "" || credential != "" {
			return "", "", invalid("auth_kind none sends nothing; leave header_name and credential out, or use bearer or header.")
		}
		return "", "", nil
	case "bearer":
		if header != "" {
			return "", "", invalid("auth_kind bearer uses the Authorization header; leave header_name out, or use auth_kind header.")
		}
	case "header":
		lower := strings.ToLower(header)
		if !httpguts.ValidHeaderFieldName(header) || len(header) > 64 || lower == "host" || lower == "connection" ||
			lower == "transfer-encoding" || lower == "cookie" || strings.HasPrefix(lower, "content-") || strings.HasPrefix(lower, "mcp-") {
			return "", "", invalid("header_name is the header that carries the credential, such as X-Api-Key: not Host, Cookie, Connection, Transfer-Encoding, Content-* or Mcp-*.")
		}
	default:
		return "", "", invalid("auth_kind is none, bearer or header.")
	}
	clean, err := cleanLookupCredential(credential)
	return header, clean, err
}

func cleanLookupCredential(credential string) (string, error) {
	credential = strings.TrimSpace(credential)
	if credential == "" || len(credential) > maxLookupCredential || strings.ContainsFunc(credential, unicode.IsControl) {
		return "", invalid("Paste the server's credential: 1 to %d characters on one line.", maxLookupCredential)
	}
	return credential, nil
}

func roomForLookupServer(ctx context.Context, tx pgx.Tx, workspaceID, label string) error {
	var count int
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(bool_or(label=$2),false) FROM ai_lookup_servers WHERE workspace_id=$1`,
		workspaceID, label).Scan(&count, &taken); err != nil {
		return err
	}
	switch {
	case taken:
		return ErrLookupNameTaken
	case count >= MaxLookupServers:
		return ErrLookupLimit
	}
	return nil
}

// listLookupTools connects and reads a server's tools, within the workspace's checks a minute. No
// transaction is open meanwhile.
func (s *Service) listLookupTools(ctx context.Context, workspaceID string, server lookup.Server) ([]lookup.Tool, error) {
	if !s.checks.allow(workspaceID, s.now()) {
		return nil, ErrCheckRateLimited
	}
	ctx, cancel := context.WithTimeout(ctx, s.lookupEach)
	defer cancel()
	tools, err := s.lookups.List(ctx, server)
	var failed *lookup.Error
	if errors.As(err, &failed) {
		return nil, &LookupCheckError{Code: failed.Code}
	}
	return tools, err
}

// lookupTarget is how to reach a stored server, its credential opened.
func (s *Service) lookupTarget(workspaceID string, row storedLookupServer) (lookup.Server, error) {
	target := lookup.Server{URL: row.URL, AuthKind: row.AuthKind}
	if row.HeaderName != nil {
		target.HeaderName = *row.HeaderName
	}
	if row.sealed != nil {
		plain, err := s.config.Keys.Open(*row.sealedID, row.sealed, lookupSealContext(workspaceID, row.ID))
		if err != nil {
			return lookup.Server{}, fmt.Errorf("open the lookup credential of server %s: %w", row.ID, err)
		}
		target.Credential = string(plain)
	}
	return target, nil
}

// syncLookupTools makes the stored tools of a server match what it offers now. An allowed tool that
// changed or is gone is turned off and marked; nothing is ever turned on.
func syncLookupTools(ctx context.Context, tx pgx.Tx, workspaceID, serverID, label string, listed []lookup.Tool, actor Actor, now time.Time) error {
	stored, err := loadLookupTools(ctx, tx, workspaceID, serverID)
	if err != nil {
		return err
	}
	offered := map[string]lookup.Tool{}
	for _, tool := range listed {
		offered[tool.Name] = tool
	}
	known := map[string]bool{}
	var changed, gone []string
	for _, old := range stored {
		known[old.Name] = true
		tool, ok := offered[old.Name]
		if !ok {
			// Only a tool someone had allowed leaves a warning behind.
			if !old.Allowed && old.ChangedAt == nil {
				if _, err := tx.Exec(ctx, `DELETE FROM ai_lookup_tools WHERE workspace_id=$1 AND server_id=$2 AND name=$3`, workspaceID, serverID, old.Name); err != nil {
					return err
				}
				continue
			}
			if !old.Offered {
				continue
			}
			if old.Allowed {
				gone = append(gone, old.Name)
			}
			if _, err := tx.Exec(ctx, `UPDATE ai_lookup_tools SET offered=false,allowed=false,allowed_by=NULL,allowed_at=NULL,
					changed_at=CASE WHEN allowed THEN $4 ELSE changed_at END
				WHERE workspace_id=$1 AND server_id=$2 AND name=$3`, workspaceID, serverID, old.Name, now); err != nil {
				return err
			}
			continue
		}
		fingerprint := lookup.Fingerprint(tool)
		turnOff := old.Allowed && !bytes.Equal(fingerprint, old.Fingerprint)
		if turnOff {
			changed = append(changed, old.Name)
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_lookup_tools SET title=$4,description=$5,input_schema=$6,read_only=$7,fingerprint=$8,offered=true,
				allowed=allowed AND NOT $9,allowed_by=CASE WHEN $9 THEN NULL ELSE allowed_by END,
				allowed_at=CASE WHEN $9 THEN NULL ELSE allowed_at END,changed_at=CASE WHEN $9 THEN $10 ELSE changed_at END
			WHERE workspace_id=$1 AND server_id=$2 AND name=$3`,
			workspaceID, serverID, old.Name, nullable(tool.Title), tool.Description, tool.InputSchema, tool.ReadOnly, fingerprint, turnOff, now); err != nil {
			return err
		}
	}
	for _, tool := range listed {
		if known[tool.Name] {
			continue
		}
		known[tool.Name] = true
		if _, err := tx.Exec(ctx, `INSERT INTO ai_lookup_tools(workspace_id,server_id,name,title,description,input_schema,read_only,fingerprint)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, workspaceID, serverID, tool.Name, nullable(tool.Title), tool.Description, tool.InputSchema,
			tool.ReadOnly, lookup.Fingerprint(tool)); err != nil {
			return err
		}
	}
	for _, off := range []struct {
		reason string
		names  []string
	}{{"changed", changed}, {"not_offered", gone}} {
		if len(off.names) == 0 {
			continue
		}
		if err := addEvent(ctx, tx, workspaceID, "lookup_tools_changed", actor, "", "", "",
			map[string]any{"label": label, "allowed": []string{}, "stopped": off.names, "reason": off.reason}, now); err != nil {
			return err
		}
	}
	return nil
}

// AddLookupServer reads a new server's tools and saves it only when that works. Its tools are off.
func (s *Service) AddLookupServer(ctx context.Context, workspaceID string, actor Actor, input LookupServerInput) (LookupServer, error) {
	label, err := cleanLookupLabel(input.Label)
	if err != nil {
		return LookupServer{}, err
	}
	header, credential, err := cleanLookupAuth(input.AuthKind, input.HeaderName, input.Credential)
	if err != nil {
		return LookupServer{}, err
	}
	address, err := s.cleanLookupURL(input.URL)
	if err != nil {
		return LookupServer{}, err
	}
	if credential != "" && !s.config.Keys.Configured() {
		return LookupServer{}, ErrKeysMissing
	}
	// A cheap refusal before connecting; the insert below checks again under the lock.
	if err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error { return roomForLookupServer(ctx, tx, workspaceID, label) }); err != nil {
		return LookupServer{}, err
	}
	tools, err := s.listLookupTools(ctx, workspaceID, lookup.Server{URL: address, AuthKind: input.AuthKind, HeaderName: header, Credential: credential})
	if err != nil {
		return LookupServer{}, err
	}
	id := newID()
	var sealed []byte
	var sealedID, hint any
	if credential != "" {
		keyID, ciphertext, err := s.config.Keys.Seal([]byte(credential), lookupSealContext(workspaceID, id))
		if err != nil {
			return LookupServer{}, fmt.Errorf("seal the lookup credential: %w", err)
		}
		sealed, sealedID, hint = ciphertext, keyID, keyHint(credential)
	}
	now := s.now().UTC()
	var server LookupServer
	err = s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := lockLookupServers(ctx, tx, workspaceID); err != nil {
			return err
		}
		if err := roomForLookupServer(ctx, tx, workspaceID, label); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ai_lookup_servers(id,workspace_id,label,url,auth_kind,header_name,sealed_credential,sealed_key_id,
				credential_hint,check_status,checked_at,created_by,created_at,updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'ok',$10,$11,$10,$10)`,
			id, workspaceID, label, address, input.AuthKind, nullable(header), sealed, sealedID, hint, now, nullable(actor.AgentID)); err != nil {
			return err
		}
		if err := syncLookupTools(ctx, tx, workspaceID, id, label, tools, actor, now); err != nil {
			return err
		}
		if err := addEvent(ctx, tx, workspaceID, "lookup_server_added", actor, "", "", "", map[string]any{"label": label}, now); err != nil {
			return err
		}
		server, err = s.readLookupServer(ctx, tx, workspaceID, id)
		return err
	})
	return server, err
}

// UpdateLookupServer renames a server, turns it off or on, sets its allowed tools and clears the
// warnings a person saw, all or nothing.
func (s *Service) UpdateLookupServer(ctx context.Context, workspaceID string, actor Actor, id string, change LookupServerChange) (LookupServer, error) {
	now := s.now().UTC()
	var server LookupServer
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := lockLookupServers(ctx, tx, workspaceID); err != nil {
			return err
		}
		row, err := loadLookupServer(ctx, tx, workspaceID, id, true)
		if err != nil {
			return err
		}
		label, enabled := row.Label, row.Enabled
		if change.Label != nil {
			if label, err = cleanLookupLabel(*change.Label); err != nil {
				return err
			}
		}
		if change.Enabled != nil {
			enabled = *change.Enabled
		}
		if label != row.Label || enabled != row.Enabled {
			if label != row.Label {
				var taken bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ai_lookup_servers WHERE workspace_id=$1 AND label=$2 AND id<>$3)`,
					workspaceID, label, id).Scan(&taken); err != nil {
					return err
				}
				if taken {
					return ErrLookupNameTaken
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE ai_lookup_servers SET label=$3,enabled=$4,updated_at=$5 WHERE workspace_id=$1 AND id=$2`,
				workspaceID, id, label, enabled, now); err != nil {
				return err
			}
			if err := addEvent(ctx, tx, workspaceID, "lookup_server_changed", actor, "", "", "", map[string]any{"label": label,
				"from": map[string]any{"label": row.Label, "enabled": row.Enabled}, "to": map[string]any{"label": label, "enabled": enabled}}, now); err != nil {
				return err
			}
		}
		if err := s.changeLookupTools(ctx, tx, workspaceID, id, label, change, actor, now); err != nil {
			return err
		}
		server, err = s.readLookupServer(ctx, tx, workspaceID, id)
		return err
	})
	return server, err
}

func toolChanged(name string) error {
	return &LookupToolError{Tool: name, Changed: true,
		Message: fmt.Sprintf("The tool %s is not the one that was read: read the server again, look at it, and send its new fingerprint. Nothing changed.", name)}
}

func refuseTool(name, format string, args ...any) error {
	return &LookupToolError{Tool: name, Message: fmt.Sprintf(format, args...) + " Nothing changed."}
}

// allowedArgument checks one choice against the tool it names and returns the argument to fill, "".
func allowedArgument(tool storedLookupTool, choice LookupToolChoice) (string, error) {
	if !tool.ReadOnly {
		return "", refuseTool(choice.Name, "The tool %s can change data (its server does not say readOnlyHint), so drafts may not call it.", choice.Name)
	}
	if !lookup.Supported(tool.InputSchema) {
		return "", refuseTool(choice.Name, "The input of the tool %s is not a plain object, or is over %d KB, so drafts cannot call it.", choice.Name, lookup.MaxSchemaBytes>>10)
	}
	argument := ""
	if choice.CustomerArgument != nil {
		argument = *choice.CustomerArgument
	}
	if argument == "" {
		if !choice.AnyCustomer {
			return "", refuseTool(choice.Name, "For %s say which argument takes the customer's email (customer_argument), or any_customer: true when it may return any customer's data.", choice.Name)
		}
		return "", nil
	}
	if !slices.ContainsFunc(lookup.Arguments(tool.InputSchema), func(a lookup.Argument) bool { return a.Name == argument && a.Type == "string" }) {
		return "", refuseTool(choice.Name, "customer_argument names a top-level string argument of %s; %q is not one.", choice.Name, argument)
	}
	return argument, nil
}

// changeLookupTools applies the tool part of a change. Every entry is checked before any row changes.
func (s *Service) changeLookupTools(ctx context.Context, tx pgx.Tx, workspaceID, serverID, label string, change LookupServerChange, actor Actor, now time.Time) error {
	if change.Tools == nil && len(change.Reviewed) == 0 {
		return nil
	}
	tools, err := loadLookupTools(ctx, tx, workspaceID, serverID)
	if err != nil {
		return err
	}
	stored := map[string]storedLookupTool{}
	for _, tool := range tools {
		stored[tool.Name] = tool
	}
	current := func(name, fingerprint string) (storedLookupTool, error) {
		tool, ok := stored[name]
		if !ok || hex.EncodeToString(tool.Fingerprint) != fingerprint {
			return storedLookupTool{}, toolChanged(name)
		}
		return tool, nil
	}
	for _, seen := range change.Reviewed {
		if _, err := current(seen.Name, seen.Fingerprint); err != nil {
			return err
		}
	}
	chosen := map[string]LookupToolChoice{}
	if change.Tools != nil {
		for _, choice := range *change.Tools {
			if _, twice := chosen[choice.Name]; twice {
				return invalid("List each tool once; %s is listed twice.", choice.Name)
			}
			tool, err := current(choice.Name, choice.Fingerprint)
			if err != nil {
				return err
			}
			if !tool.Offered {
				return toolChanged(choice.Name)
			}
			argument, err := allowedArgument(tool, choice)
			if err != nil {
				return err
			}
			choice.CustomerArgument = &argument
			chosen[choice.Name] = choice
		}
		var elsewhere int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ai_lookup_tools WHERE workspace_id=$1 AND server_id<>$2 AND allowed`, workspaceID, serverID).Scan(&elsewhere); err != nil {
			return err
		}
		if len(chosen) > 0 && elsewhere+len(chosen) > MaxAllowedLookupTools {
			return ErrLookupToolLimit
		}
		allowed, stopped := []string{}, []string{}
		for _, tool := range tools {
			choice, keep := chosen[tool.Name]
			switch {
			case keep:
				argument := *choice.CustomerArgument
				same := tool.Allowed && tool.AnyCustomer == choice.AnyCustomer && ((tool.CustomerArgument == nil && argument == "") ||
					(tool.CustomerArgument != nil && *tool.CustomerArgument == argument))
				if same {
					continue
				}
				allowed = append(allowed, tool.Name)
				if _, err := tx.Exec(ctx, `UPDATE ai_lookup_tools SET allowed=true,customer_argument=$4,any_customer=$5,allowed_by=$6,allowed_at=$7,changed_at=NULL
					WHERE workspace_id=$1 AND server_id=$2 AND name=$3`, workspaceID, serverID, tool.Name, nullable(argument), choice.AnyCustomer,
					nullable(actor.AgentID), now); err != nil {
					return err
				}
			case tool.Allowed:
				stopped = append(stopped, tool.Name)
				if _, err := tx.Exec(ctx, `UPDATE ai_lookup_tools SET allowed=false,customer_argument=NULL,any_customer=false,allowed_by=NULL,allowed_at=NULL
					WHERE workspace_id=$1 AND server_id=$2 AND name=$3`, workspaceID, serverID, tool.Name); err != nil {
					return err
				}
			}
		}
		if len(allowed)+len(stopped) > 0 {
			if err := addEvent(ctx, tx, workspaceID, "lookup_tools_changed", actor, "", "", "",
				map[string]any{"label": label, "allowed": allowed, "stopped": stopped}, now); err != nil {
				return err
			}
		}
	}
	for _, seen := range change.Reviewed {
		if _, ok := chosen[seen.Name]; ok {
			continue
		}
		query := `UPDATE ai_lookup_tools SET changed_at=NULL WHERE workspace_id=$1 AND server_id=$2 AND name=$3`
		if !stored[seen.Name].Offered {
			query = `DELETE FROM ai_lookup_tools WHERE workspace_id=$1 AND server_id=$2 AND name=$3`
		}
		if _, err := tx.Exec(ctx, query, workspaceID, serverID, seen.Name); err != nil {
			return err
		}
	}
	return nil
}

// SetLookupCredential replaces a server's credential once the server accepted the new one.
func (s *Service) SetLookupCredential(ctx context.Context, workspaceID string, actor Actor, id, value string) (LookupServer, error) {
	credential, err := cleanLookupCredential(value)
	if err != nil {
		return LookupServer{}, err
	}
	var row storedLookupServer
	if err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) (err error) {
		row, err = loadLookupServer(ctx, tx, workspaceID, id, false)
		return err
	}); err != nil {
		return LookupServer{}, err
	}
	if row.AuthKind == "none" {
		return LookupServer{}, ErrLookupNoCredential
	}
	if !s.config.Keys.Configured() {
		return LookupServer{}, ErrKeysMissing
	}
	target := lookup.Server{URL: row.URL, AuthKind: row.AuthKind, Credential: credential}
	if row.HeaderName != nil {
		target.HeaderName = *row.HeaderName
	}
	tools, err := s.listLookupTools(ctx, workspaceID, target)
	if err != nil {
		return LookupServer{}, err
	}
	keyID, sealed, err := s.config.Keys.Seal([]byte(credential), lookupSealContext(workspaceID, row.ID))
	if err != nil {
		return LookupServer{}, fmt.Errorf("seal the lookup credential: %w", err)
	}
	now := s.now().UTC()
	var server LookupServer
	err = s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := lockLookupServers(ctx, tx, workspaceID); err != nil {
			return err
		}
		current, err := loadLookupServer(ctx, tx, workspaceID, id, true)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_lookup_servers SET sealed_credential=$3,sealed_key_id=$4,credential_hint=$5,check_status='ok',
				check_error_code=NULL,checked_at=$6,updated_at=$6 WHERE workspace_id=$1 AND id=$2`,
			workspaceID, id, sealed, keyID, keyHint(credential), now); err != nil {
			return err
		}
		if err := syncLookupTools(ctx, tx, workspaceID, id, current.Label, tools, actor, now); err != nil {
			return err
		}
		if err := addEvent(ctx, tx, workspaceID, "lookup_credential_changed", actor, "", "", "",
			map[string]any{"label": current.Label, "from_hint": current.CredentialHint, "to_hint": keyHint(credential)}, now); err != nil {
			return err
		}
		server, err = s.readLookupServer(ctx, tx, workspaceID, id)
		return err
	})
	return server, err
}

// CheckLookupServer reads a server's tools again and records how that went.
func (s *Service) CheckLookupServer(ctx context.Context, workspaceID string, actor Actor, id string) (LookupServer, error) {
	var row storedLookupServer
	if err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) (err error) {
		row, err = loadLookupServer(ctx, tx, workspaceID, id, false)
		return err
	}); err != nil {
		return LookupServer{}, err
	}
	target, err := s.lookupTarget(workspaceID, row)
	if err != nil {
		return LookupServer{}, err
	}
	tools, err := s.listLookupTools(ctx, workspaceID, target)
	var failed *LookupCheckError
	if err != nil && !errors.As(err, &failed) {
		return LookupServer{}, err
	}
	now := s.now().UTC()
	var server LookupServer
	err = s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := lockLookupServers(ctx, tx, workspaceID); err != nil {
			return err
		}
		current, err := loadLookupServer(ctx, tx, workspaceID, id, true)
		if err != nil {
			return err
		}
		status, code := "ok", any(nil)
		if failed != nil {
			status, code = "failing", string(failed.Code)
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_lookup_servers SET check_status=$3,check_error_code=$4,checked_at=$5 WHERE workspace_id=$1 AND id=$2`,
			workspaceID, id, status, code, now); err != nil {
			return err
		}
		if failed == nil {
			if err := syncLookupTools(ctx, tx, workspaceID, id, current.Label, tools, actor, now); err != nil {
				return err
			}
		}
		server, err = s.readLookupServer(ctx, tx, workspaceID, id)
		return err
	})
	return server, err
}

// RemoveLookupServer deletes a server, its tools and its credential. Its log stays.
func (s *Service) RemoveLookupServer(ctx context.Context, workspaceID string, actor Actor, id string) error {
	if !isUUID(id) {
		return ErrLookupNotFound
	}
	now := s.now().UTC()
	return s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := lockLookupServers(ctx, tx, workspaceID); err != nil {
			return err
		}
		var label string
		err := tx.QueryRow(ctx, `DELETE FROM ai_lookup_servers WHERE workspace_id=$1 AND id=$2 RETURNING label`, workspaceID, id).Scan(&label)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLookupNotFound
		}
		if err != nil {
			return err
		}
		return addEvent(ctx, tx, workspaceID, "lookup_server_removed", actor, "", "", "", map[string]any{"label": label}, now)
	})
}

// LookupCall is one line of the lookup log: what was asked of which server, never its text.
type LookupCall struct {
	ID              string    `json:"id"`
	ServerLabel     string    `json:"server_label"`
	Tool            string    `json:"tool"`
	Status          string    `json:"status"`
	ErrorCode       *string   `json:"error_code"`
	Sent            bool      `json:"sent"`
	Automatic       bool      `json:"automatic"`
	ConversationID  *string   `json:"conversation_id"`
	ConversationRef *string   `json:"conversation_ref"`
	StartedAt       time.Time `json:"started_at"`
	LatencyMS       *int      `json:"latency_ms"`
}

// MaxLookupCallsPage is the most lines of the log one read returns.
const MaxLookupCallsPage = 50

// LookupCalls reads the log, newest first, after the line named by before ("" from the top).
func (s *Service) LookupCalls(ctx context.Context, workspaceID, before string, limit int) ([]LookupCall, *string, error) {
	if before != "" && !isUUID(before) {
		return nil, nil, invalid("before is the next_before of the page above.")
	}
	if limit < 1 || limit > MaxLookupCallsPage {
		return nil, nil, invalid("limit is 1 to %d.", MaxLookupCallsPage)
	}
	calls := []LookupCall{}
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.id::text,c.server_label,c.tool,c.status,c.error_code,c.sent,c.automatic,d.conversation_id::text,
				COALESCE(NULLIF(v.display_ref,''),'#'||v.number::text),c.started_at,c.latency_ms
			FROM ai_lookup_calls c
			LEFT JOIN ai_drafts d ON d.workspace_id=c.workspace_id AND d.id=c.draft_id
			LEFT JOIN conversations v ON v.workspace_id=c.workspace_id AND v.id=d.conversation_id
			WHERE c.workspace_id=$1 AND ($2::uuid IS NULL OR (c.started_at,c.id) <
				(SELECT b.started_at,b.id FROM ai_lookup_calls b WHERE b.workspace_id=$1 AND b.id=$2::uuid))
			ORDER BY c.started_at DESC,c.id DESC LIMIT $3`, workspaceID, nullable(before), limit+1)
		if err != nil {
			return err
		}
		found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[LookupCall])
		if found != nil {
			calls = found
		}
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	var next *string
	if len(calls) > limit {
		calls = calls[:limit]
		next = &calls[limit-1].ID
	}
	for i := range calls {
		calls[i].StartedAt = calls[i].StartedAt.UTC()
	}
	return calls, next, nil
}
