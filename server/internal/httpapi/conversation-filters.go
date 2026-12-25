package httpapi

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// conversationFilterKeys are the query parameters of GET /conversations that narrow or order the list;
// a saved view holds exactly these (ConversationFilters in the contract).
var conversationFilterKeys = []string{"status", "priority", "assignee", "tag", "tag_match", "contact", "organization", "awaiting",
	"has_pending_draft", "delivery_failed", "ai_to_check", "source", "channel", "created_after", "created_before", "updated_after", "updated_before", "sort", "search", "sla",
	"satisfaction", "rated_after", "rated_before", "field", "group"}

var (
	// The statuses a list filters by: spam is the Spam view. settableStatuses are the ones a status change sets.
	conversationStatuses   = []string{"open", "pending", "resolved", "closed", "spam"}
	settableStatuses       = []string{"open", "pending", "resolved", "closed"}
	conversationPriorities = []string{"low", "normal", "high", "urgent"}
	conversationSorts      = []string{store.ConversationSortUpdatedDesc, store.ConversationSortUpdatedAsc, store.ConversationSortCreatedDesc,
		store.ConversationSortCreatedAsc, store.ConversationSortPriority, store.ConversationSortWaitingLongest, store.ConversationSortDue}
)

const (
	maxFilterIDs       = 50
	maxFilterTextRunes = 200
)

// errConversationFilter carries the sentence a 400 answers with.
type errConversationFilter struct{ message string }

func (e errConversationFilter) Error() string { return e.message }

func filterError(message string) error { return errConversationFilter{message} }

// conversationChannels are the values of a conversation's channel: every channel type this server
// runs, then the origins that come through no channel.
func (a *API) conversationChannels() []string {
	var values []string
	if registry := a.store.Channels(); registry != nil {
		for _, kind := range registry.Types() {
			values = append(values, string(kind))
		}
	}
	return append(values, domain.ConversationOrigins...)
}

// conversationFilterFromQuery reads the filters of GET /conversations, with channel one of channels.
// A value the server does not know is an error, so a typo never looks like an empty inbox.
func conversationFilterFromQuery(query url.Values, channels []string) (store.ConversationFilter, error) {
	var filter store.ConversationFilter
	var err error
	list := func(key string, allowed []string) []string {
		// An empty value is no filter, as it always was (?status= lists every status).
		if err != nil || query.Get(key) == "" {
			return nil
		}
		var values []string
		values, err = commaList(key, query.Get(key), func(value string) bool { return slices.Contains(allowed, value) })
		return values
	}
	filter.Statuses = list("status", conversationStatuses)
	filter.Priorities = list("priority", conversationPriorities)
	filter.Channels = list("channel", channels)
	filter.SLA = list("sla", []string{"overdue", "due_soon"})
	filter.Satisfaction = list("satisfaction", []string{"good", "bad", "unrated", "asked", "none"})
	if err == nil && query.Get("assignee") != "" {
		filter.Assignees, err = commaList("assignee", strings.ToLower(query.Get("assignee")), func(value string) bool {
			return value == "me" || value == "unassigned" || value == "anyone" || contactIDPattern.MatchString(value)
		})
	}
	if err == nil && query.Get("tag") != "" {
		filter.TagIDs, err = commaList("tag", strings.ToLower(query.Get("tag")), contactIDPattern.MatchString)
	}
	if err == nil && query.Get("channel_id") != "" {
		filter.ChannelIDs, err = commaList("channel_id", strings.ToLower(query.Get("channel_id")), contactIDPattern.MatchString)
	}
	if err == nil && query.Get("group") != "" {
		filter.Groups, err = commaList("group", strings.ToLower(query.Get("group")), func(value string) bool {
			return value == domain.GroupFilterMine || value == domain.GroupFilterNone || contactIDPattern.MatchString(value)
		})
		if err == nil && len(filter.Groups) > domain.MaxGroupFilter {
			err = filterError("group takes at most 50 values.")
		}
	}
	if err != nil {
		return filter, err
	}
	one := func(key string, allowed ...string) (string, error) {
		value := query.Get(key)
		if value == "" || slices.Contains(allowed, value) {
			return value, nil
		}
		return "", filterError(key + " must be one of " + strings.Join(allowed, ", ") + ".")
	}
	var match string
	if match, err = one("tag_match", "any", "all"); err != nil {
		return filter, err
	}
	filter.TagMatchAll = match == "all"
	if filter.Awaiting, err = one("awaiting", "team", "customer"); err != nil {
		return filter, err
	}
	if filter.Source, err = one("source", "imported", "native"); err != nil {
		return filter, err
	}
	if filter.Sort, err = one("sort", conversationSorts...); err != nil {
		return filter, err
	}
	if filter.Fields, err = fieldFilterFromQuery(query.Get("field")); err != nil {
		return filter, err
	}
	if ref := strings.TrimSpace(query.Get("ref")); ref != "" {
		if len(ref) > 60 {
			return filter, filterError("ref is a conversation's code, 60 characters at most.")
		}
		filter.Ref = ref
	}
	if contact := strings.ToLower(query.Get("contact")); contact != "" {
		if !contactIDPattern.MatchString(contact) {
			return filter, filterError("contact must be a contact id.")
		}
		filter.ContactID = contact
	}
	for key, target := range map[string]*string{"organization": &filter.Organization, "search": &filter.Search} {
		value := query.Get(key)
		if utf8.RuneCountInString(value) > maxFilterTextRunes {
			return filter, filterError(key + " must be at most 200 characters.")
		}
		*target = value
	}
	if filter.Search, filter.HelpCenters, err = takeHelpCenterWords(filter.Search); err != nil {
		return filter, err
	}
	for key, target := range map[string]**bool{"has_pending_draft": &filter.HasPendingDraft, "delivery_failed": &filter.DeliveryFailed, "ai_to_check": &filter.AIToCheck} {
		switch query.Get(key) {
		case "":
		case "true", "false":
			value := query.Get(key) == "true"
			*target = &value
		default:
			return filter, filterError(key + " must be true or false.")
		}
	}
	for key, target := range map[string]**time.Time{"created_after": &filter.CreatedAfter, "created_before": &filter.CreatedBefore,
		"updated_after": &filter.UpdatedAfter, "updated_before": &filter.UpdatedBefore,
		"rated_after": &filter.RatedAfter, "rated_before": &filter.RatedBefore} {
		value := query.Get(key)
		if value == "" {
			continue
		}
		parsed, parseErr := time.Parse(time.RFC3339Nano, value)
		if parseErr != nil {
			return filter, filterError(key + " must be an RFC 3339 time with an offset, for example 2026-10-01T00:00:00Z.")
		}
		*target = &parsed
	}
	return filter, nil
}

// historyResultWindow is the window of a number of "In your history": it covers the imported history.
const historyResultWindow = "history"

// resultFilterFromQuery reads the result filter of GET /conversations: `<snapshot id>:<window>.<metric>`,
// and the team report's report filter. Neither is a saved view filter: a snapshot is replaced every hour
// or so, and a report count names its period.
func resultFilterFromQuery(query url.Values, filter *store.ConversationFilter) error {
	if err := reportFilterFromQuery(query, filter); err != nil {
		return err
	}
	value := query.Get("result")
	if value == "" {
		return nil
	}
	snapshot, metric, ok := strings.Cut(value, ":")
	window, name, named := strings.Cut(metric, ".")
	// A number of one team member names them after the metric (satisfaction_bad.<agent id>, or .unassigned).
	name, member, perMember := strings.Cut(name, ".")
	var known bool
	if window == historyResultWindow {
		// A number of "In your history"; a question's conversations take its id.
		named = named && slices.Contains(results.HistoryMetrics, name) && perMember == (name == "question") &&
			(!perMember || contactIDPattern.MatchString(member))
		known = true
	} else {
		if perMember && (!slices.Contains(results.MemberMetrics, name) || (member != results.Unassigned && !contactIDPattern.MatchString(member))) {
			named = false
		}
		known = slices.ContainsFunc(results.Windows, func(w results.Window) bool { return w.Key == window }) && slices.Contains(results.Metrics, name)
	}
	if !ok || !named || !known || !contactIDPattern.MatchString(snapshot) {
		return filterError("result must name a number of the results page: <snapshot id>:<window>.<metric>, as GET /results and GET /results/history give them.")
	}
	filter.ResultSnapshotID, filter.ResultMetric = snapshot, metric
	return nil
}

// reportFilterPattern is the report filter of GET /conversations: one count of the team report.
var reportFilterPattern = regexp.MustCompile(`^(created|answered|waiting|resolved):(\d{4}-\d{2}-\d{2}):(\d{4}-\d{2}-\d{2})(?::(agent|tag):([0-9a-f-]{36})|:(unassigned|untagged))?$`)

// reportFilterFromQuery reads the report filter: `<metric>:<from>:<to>[:agent:<id>|:unassigned|:tag:<id>|:untagged]`.
// Like result it is not a saved view filter. The period is checked against the workspace's timezone by
// the store.
func reportFilterFromQuery(query url.Values, filter *store.ConversationFilter) error {
	value := query.Get("report")
	if value == "" {
		return nil
	}
	parts := reportFilterPattern.FindStringSubmatch(value)
	if parts == nil || (parts[5] != "" && !contactIDPattern.MatchString(parts[5])) {
		return filterError("report must name a count of the team report: <metric>:<from>:<to>, metric created, answered, waiting or resolved and days YYYY-MM-DD, " +
			"then optionally :agent:<id>, :unassigned, :tag:<id> or :untagged, as GET /results/report counts them.")
	}
	report := &store.ReportFilter{Metric: parts[1], From: parts[2], To: parts[3], Unassigned: parts[6] == "unassigned", Untagged: parts[6] == "untagged"}
	switch parts[4] {
	case "agent":
		report.AgentID = parts[5]
	case "tag":
		report.TagID = parts[5]
	}
	filter.Report = report
	return nil
}

// fieldFilterFromQuery reads the `field` filter: at most 20 conditions, comma-separated, each
// <field id>.<option id>, .none, .any, .is.<text>, .min.<value> or .max.<value>. The text of `is` is
// percent-encoded, so it may hold a comma. The store checks the field and its type.
func fieldFilterFromQuery(value string) ([]store.FieldCondition, error) {
	if value == "" {
		return nil, nil
	}
	refused := func(condition string) error {
		return filterError("field has a condition the server does not know: " + strconv.Quote(condition) +
			". Write <field id>.<option id>, <field id>.none, .any, .is.<text>, .min.<value> or .max.<value>, at most 20, separated by commas.")
	}
	var conditions []store.FieldCondition
	seen := map[string]bool{}
	for _, raw := range strings.Split(value, ",") {
		raw = strings.TrimSpace(raw)
		parts := strings.SplitN(raw, ".", 3)
		if len(parts) < 2 || !contactIDPattern.MatchString(strings.ToLower(parts[0])) {
			return nil, refused(raw)
		}
		condition := store.FieldCondition{FieldID: strings.ToLower(parts[0])}
		switch op := parts[1]; {
		case (op == store.FieldIsNone || op == store.FieldIsAny) && len(parts) == 2:
			condition.Op = op
		case (op == store.FieldIs || op == store.FieldMin || op == store.FieldMax) && len(parts) == 3:
			text, err := url.PathUnescape(parts[2])
			if err != nil || text == "" || utf8.RuneCountInString(text) > maxFilterTextRunes {
				return nil, refused(raw)
			}
			condition.Op, condition.Value = op, text
		case len(parts) == 2 && contactIDPattern.MatchString(strings.ToLower(op)):
			condition.Op, condition.Value = store.FieldIsOption, strings.ToLower(op)
		default:
			return nil, refused(raw)
		}
		if key := condition.FieldID + condition.Op + condition.Value; !seen[key] {
			seen[key] = true
			conditions = append(conditions, condition)
		}
	}
	if len(conditions) > domain.MaxFieldConditions {
		return nil, filterError("field takes at most 20 conditions.")
	}
	return conditions, nil
}

// commaList splits a comma-separated value, refusing empty items, unknown values and more than 50.
func commaList(key, raw string, valid func(string) bool) ([]string, error) {
	values := []string{}
	for _, value := range strings.Split(raw, ",") {
		value = strings.TrimSpace(value)
		if value == "" || !valid(value) {
			return nil, filterError(key + " has a value the server does not know: " + strconv.Quote(value) + ".")
		}
		if !slices.Contains(values, value) {
			values = append(values, value)
		}
	}
	if len(values) > maxFilterIDs {
		return nil, filterError(key + " takes at most 50 values.")
	}
	return values, nil
}

func isFilterError(err error) (string, bool) {
	var target errConversationFilter
	if errors.As(err, &target) {
		return target.message, true
	}
	return "", false
}
