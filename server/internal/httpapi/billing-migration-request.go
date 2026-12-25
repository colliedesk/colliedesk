package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

const (
	migrationRequestOperation = "migration_request"
	// supportAddress receives the migration requests.
	supportAddress = "support@colliedesk.com"
	// migrationRequestsPerHour is how many requests one workspace may send per hour.
	migrationRequestsPerHour = 5
	maxMigrationTimes        = 500
	freshdeskSuffix          = ".freshdesk.com"
	maxHostLabel             = 63
)

// normalizeFreshdeskAddress reads what an admin typed (name.freshdesk.com, with or without a scheme, a
// path, a query or capitals) and returns the lower-case host name, or false when it is not exactly one
// label under freshdesk.com. A port, a user name or any other host is refused, so the address in the
// email can only ever name a Freshdesk account.
func normalizeFreshdeskAddress(input string) (string, bool) {
	value := strings.TrimSpace(input)
	lower := strings.ToLower(value)
	for _, scheme := range []string{"https://", "http://"} {
		if strings.HasPrefix(lower, scheme) {
			value = value[len(scheme):]
			break
		}
	}
	if end := strings.IndexAny(value, "/?#"); end >= 0 {
		value = value[:end]
	}
	host := strings.ToLower(value)
	label, found := strings.CutSuffix(host, freshdeskSuffix)
	if !found || label == "" || len(label) > maxHostLabel || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
		return "", false
	}
	for _, r := range label {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return "", false
		}
	}
	return host, true
}

// migrationTools are the help desks a Move my data for me request may name (#242); freshdesk when none is given.
var migrationTools = map[string]string{"freshdesk": "Freshdesk", "helpscout": "Help Scout", "zendesk": "Zendesk", "other": "another help desk"}

const maxMigrationToolName = 60

// createMigrationRequest emails Colliedesk support that an admin wants the workspace's data moved, from
// Freshdesk, Help Scout, Zendesk or another help desk, with the team's About your team answers, then stores
// the request so Plan and billing and the setup plan can show when it was sent. Nothing is stored when the
// mail does not go out.
func (a *API) createMigrationRequest(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Tool             string `json:"tool"`
		ToolName         string `json:"tool_name"`
		FreshdeskAddress string `json:"freshdesk_address"`
		Times            string `json:"times"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "The body must be a JSON object with a tool (freshdesk, helpscout, zendesk or other) and, for Freshdesk, a freshdesk_address.")
		return
	}
	tool := input.Tool
	if tool == "" {
		tool = "freshdesk"
	}
	if _, ok := migrationTools[tool]; !ok {
		writeError(response, http.StatusBadRequest, "invalid_request", "tool must be freshdesk, helpscout, zendesk or other.")
		return
	}
	fields := map[string]string{}
	var address string
	if tool == "freshdesk" {
		var ok bool
		if address, ok = normalizeFreshdeskAddress(input.FreshdeskAddress); !ok {
			fields["freshdesk_address"] = "Use your Freshdesk address, like yourcompany.freshdesk.com."
		}
	}
	var toolName string
	if tool == "other" {
		toolName = oneLine(input.ToolName, math.MaxInt)
		switch length := utf8.RuneCountInString(toolName); {
		case length == 0:
			fields["tool_name"] = "Name the help desk your data is in."
		case length > maxMigrationToolName:
			fields["tool_name"] = fmt.Sprintf("Keep the name under %d characters.", maxMigrationToolName)
		}
	}
	times := oneLine(input.Times, math.MaxInt)
	if utf8.RuneCountInString(times) > maxMigrationTimes {
		fields["times"] = fmt.Sprintf("Keep the times under %d characters.", maxMigrationTimes)
	}
	if len(fields) > 0 {
		writeJSON(response, http.StatusUnprocessableEntity, map[string]any{"error": errorBody(response, map[string]any{
			"code": "validation_failed", "message": "Check the highlighted fields.", "fields": fields})})
		return
	}
	if a.config.AlertMailer == nil || a.config.Email.MailFromDomain == "" {
		writeError(response, http.StatusServiceUnavailable, "mail_unavailable", "This server cannot send mail, so the request was not sent. Write to "+supportAddress+" instead.")
		return
	}
	who := principal(request)
	asked := store.MigrationRequest{Tool: tool, ToolName: toolName, FreshdeskAddress: address, Times: times}
	a.runOnce(response, request, http.StatusOK, migrationRequestOperation, []string{tool, toolName, address, times}, func(ctx context.Context) (any, error) {
		if allowed, wait := a.migrationRequests.allow(who.Workspace.ID, a.now()); !allowed {
			response.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			writeError(response, http.StatusTooManyRequests, "rate_limited", fmt.Sprintf("You can send %d migration requests an hour. Try again later.", migrationRequestsPerHour))
			return nil, errAnswered
		}
		answers, err := a.store.OnboardingAnswers(ctx, who.Workspace.ID)
		if err != nil {
			return nil, err
		}
		// Kept to the microsecond the database stores, so two requests in one second keep their order.
		requestedAt := a.now().UTC().Truncate(time.Microsecond)
		if err := a.sendMigrationRequestMail(ctx, who, asked, answers, requestedAt); err != nil {
			slog.Error("send migration request", "error", err, "workspace_id", who.Workspace.ID)
			writeError(response, http.StatusBadGateway, "mail_failed", "The request could not be sent. Try again.")
			return nil, errAnswered
		}
		if err := a.store.CreateMigrationRequest(ctx, who.Workspace.ID, who.Agent.ID, asked, requestedAt); err != nil {
			return nil, err
		}
		return map[string]any{"tool": tool, "tool_name": nullIfEmpty(toolName), "freshdesk_address": nullIfEmpty(address), "times": times,
			"requested_at": requestedAt.Format(time.RFC3339Nano)}, nil
	})
}

func nullIfEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// sendMigrationRequestMail writes the request to support with the admin's address as Reply-To. It names
// the workspace, the admin and the team's About your team answers (fixed lists and a number) and carries no
// customer data. The send outlives the request, so a client that gives up does not drop it.
func (a *API) sendMigrationRequestMail(ctx context.Context, who auth.Principal, asked store.MigrationRequest, answers domain.OnboardingAnswers, requestedAt time.Time) error {
	domainName := a.config.Email.MailFromDomain
	from := "noreply@" + domainName
	messageID, err := email.NewMessageID(domainName)
	if err != nil {
		return fmt.Errorf("compose migration request: %w", err)
	}
	name := who.Agent.DisplayName
	if name == "" {
		name = who.Agent.Email
	}
	times := asked.Times
	if times == "" {
		times = "none given"
	}
	plan := who.Access.Plan
	if plan == "" {
		plan = "none (no plan limits)"
	}
	toolLabel := migrationTools[asked.Tool]
	if asked.Tool == "other" {
		toolLabel = "other: " + asked.ToolName
	}
	var body strings.Builder
	fmt.Fprintf(&body, "An admin asked Colliedesk to move the workspace's %s data.\n\n", migrationTools[asked.Tool])
	fmt.Fprintf(&body, "Workspace: %s\nSlug: %s\nWorkspace id: %s\nPlan: %s\n", oneLine(who.Workspace.Name, 200), who.Workspace.Slug, who.Workspace.ID, plan)
	fmt.Fprintf(&body, "Help desk: %s\n", toolLabel)
	if asked.Tool == "freshdesk" {
		fmt.Fprintf(&body, "Freshdesk address: %s\n", asked.FreshdeskAddress)
	}
	fmt.Fprintf(&body, "Times that suit them: %s\n", times)
	fmt.Fprintf(&body, "\nAbout the team (sign-up answers):\n%s\n", migrationAnswers(answers))
	fmt.Fprintf(&body, "Admin: %s <%s>\nRequested at: %s\nServer: version %s, realm %s\n\nReply to this email to answer the admin.\n",
		oneLine(name, 200), who.Agent.Email, requestedAt.Format(time.RFC3339Nano), a.version(), a.realm())
	subject := "Freshdesk migration request: " + oneLine(who.Workspace.Name, 200)
	if asked.Tool != "freshdesk" {
		subject = "Migration request (" + oneLine(toolLabel, 80) + "): " + oneLine(who.Workspace.Name, 200)
	}
	message, err := email.Compose(email.Outgoing{FromName: "Colliedesk", FromAddress: from, ToAddress: supportAddress,
		ReplyTo: who.Agent.Email, ReplyToName: oneLine(name, 200),
		Subject: subject, Body: body.String(), MessageID: messageID, Date: requestedAt, Opening: true})
	if err != nil {
		return fmt.Errorf("compose migration request: %w", err)
	}
	sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), alertSendTimeout)
	defer cancel()
	return a.config.AlertMailer.Send(sendCtx, mailgate.Platform, from, []string{supportAddress}, message)
}

// migrationAnswers lists the About your team answers for support, "not answered" for each one missing.
func migrationAnswers(answers domain.OnboardingAnswers) string {
	label := func(value *string, labels map[string]string) string {
		if value == nil {
			return "not answered"
		}
		if name, ok := labels[*value]; ok {
			return name
		}
		return *value
	}
	agents := "not answered"
	if answers.AgentCount != nil {
		agents = strconv.Itoa(*answers.AgentCount)
	}
	renews := "not answered"
	if answers.RenewalMonth != nil {
		renews = *answers.RenewalMonth
		if month, err := time.Parse("2006-01", renews); err == nil {
			renews = month.Format("January 2006")
		}
	}
	return fmt.Sprintf("- Agents: %s\n- Help desk now: %s\n- Tickets a month: %s\n- Plan renews: %s\n- What hurts most: %s\n",
		agents, label(answers.CurrentTool, answerLabels), label(answers.TicketsPerMonth, answerLabels), renews, label(answers.Pain, answerLabels))
}

// answerLabels are the About your team answers as a person reads them.
var answerLabels = map[string]string{
	"freshdesk": "Freshdesk", "helpscout": "Help Scout", "zendesk": "Zendesk", "email_only": "Email only", "other": "Other",
	"under_100": "Under 100", "100_500": "100 to 500", "500_2000": "500 to 2,000", "over_2000": "Over 2,000",
	"cost": "Cost", "slow_replies": "Slow replies", "too_complex": "Too complex", "missing_features": "Missing features",
	"switching_effort": "Switching effort",
}
