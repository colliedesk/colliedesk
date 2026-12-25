package triage

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/configerr"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/mcpserver"
	"github.com/colliedesk/colliedesk/server/internal/serverconfig"
)

const hiddenError = "(error text hidden)"

var (
	sqlState   = regexp.MustCompile(`SQLSTATE ([0-9A-Z]{2})([0-9P][0-9]{2})\b`)
	httpStatus = regexp.MustCompile(`(?:HTTP|status(?: code)?:?) ([1-5][0-9]{2})\b`)
	smtpReply  = regexp.MustCompile(`SMTP[^:"]*: ([245][0-9]{2})\b|(?:^|: )([245][0-9]{2}) [245]\.[0-9]{1,3}\.[0-9]{1,3}\b`)
	eofWord    = regexp.MustCompile(`\bEOF\b`)
)

// sqlClasses are the classes of PostgreSQL's error codes (appendix A of its manual).
var sqlClasses = []string{"00", "01", "02", "03", "08", "09", "0A", "0B", "0F", "0L", "0P", "0Z", "20", "21", "22",
	"23", "24", "25", "26", "27", "28", "2B", "2D", "2F", "34", "38", "39", "3B", "3D", "3F", "40", "42", "44",
	"53", "54", "55", "57", "58", "72", "F0", "HV", "P0", "XX"}

var errorPhrases = []string{
	"connection refused", "no such host", "i/o timeout", "context deadline exceeded", "x509",
	"permission denied", "no space left on device", "password authentication failed", "too many clients",
}

// ErrorKind says what sort of failure an error text names, in words that are safe to publish: the
// setting that was refused, SQLSTATE, HTTP or SMTP codes and a few fixed phrases. The text itself is
// never returned.
func ErrorKind(text string) string {
	kinds := failureKinds(text)
	if setting, ok := findSetting(text); ok {
		kinds = append([]string{setting}, kinds...)
	}
	if len(kinds) == 0 {
		return hiddenError
	}
	return strings.Join(kinds, ", ")
}

// classified is the part of a long text that is read for its kind: an error says what it is at its
// start and at its end.
func classified(text string) string {
	const half = 2048
	if len(text) <= 2*half {
		return text
	}
	return text[:half] + " " + text[len(text)-half:]
}

// failureKinds are the codes and fixed phrases a text holds.
func failureKinds(text string) []string {
	text = classified(text)
	var kinds []string
	add := func(kind string) {
		if !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	for _, match := range sqlState.FindAllStringSubmatch(text, -1) {
		if slices.Contains(sqlClasses, match[1]) {
			add("SQLSTATE " + match[1] + match[2])
		}
	}
	for _, match := range httpStatus.FindAllStringSubmatch(text, -1) {
		add("HTTP " + match[1])
	}
	for _, match := range smtpReply.FindAllStringSubmatch(text, -1) {
		add(match[1] + match[2])
	}
	lower := strings.ToLower(text)
	for _, phrase := range errorPhrases {
		if strings.Contains(lower, phrase) {
			add(phrase)
		}
	}
	if eofWord.MatchString(text) {
		add("EOF")
	}
	return kinds
}

// A settingTemplate is one refusal of a setting: a message of the configuration's parsers
// (configerr.Config) or an error format of a check the start runs. It holds the words around the
// parameters, and how it reads with every parameter left out.
type settingTemplate struct {
	anywhere, atStart *regexp.Regexp
	longest           string // its longest run of words, looked for before the pattern runs
	said              string
	named             bool // it starts with a parameter, which the patterns capture
}

// say is how the refusal reads once matched. The parameter it starts with is printed when it is the
// name of a setting, which tells apart settings refused in the same words.
func (t settingTemplate) say(match []string) string {
	if t.named {
		if words := strings.Fields(match[1]); len(words) > 0 && isSettingName(words[len(words)-1]) {
			return words[len(words)-1] + strings.TrimPrefix(t.said, "…")
		}
	}
	return t.said
}

var (
	templateParam = regexp.MustCompile(`\{"?[a-z_]+"?\}`)
	formatParam   = regexp.MustCompile(`%[-+# 0-9.*]*[a-zA-Z]`)
)

var settingTemplates = sync.OnceValue(func() []settingTemplate {
	type ranked struct {
		settingTemplate
		literal int
	}
	var all []ranked
	// rest is what a parameter at the end of the template takes.
	add := func(template string, param *regexp.Regexp, suffix, rest string) {
		parts := param.Split(template, -1)
		length, longest := 0, ""
		for i, part := range parts {
			length += len(part)
			if len(part) > len(longest) {
				longest = part
			}
			parts[i] = regexp.QuoteMeta(part)
		}
		// Too few words of its own would match any error.
		if length < 8 {
			return
		}
		named := len(parts) > 1 && parts[0] == ""
		pattern := strings.Join(parts, `.*?`)
		if named {
			// A name holds no colon, so the words that wrap the refusal are not taken for it.
			pattern = `([^:\n]*?)` + strings.Join(parts[1:], `.*?`)
		}
		if parts[len(parts)-1] == "" {
			pattern += rest
		}
		all = append(all, ranked{settingTemplate: settingTemplate{
			anywhere: regexp.MustCompile(`(?s)` + pattern),
			atStart:  regexp.MustCompile(`(?s)^(?:` + pattern + `)`),
			longest:  longest,
			said:     param.ReplaceAllString(template, "…") + suffix,
			named:    named,
		}, literal: length})
	}
	for code, template := range configerr.Config {
		add(template, templateParam, " ("+code+")", `.*$`)
	}
	for _, format := range words().sentences {
		// An error it wraps follows after a colon, and is read on its own.
		add(format, formatParam, "", `.*?(?:: |$)`)
	}
	slices.SortFunc(all, func(a, b ranked) int {
		if a.literal != b.literal {
			return b.literal - a.literal
		}
		return strings.Compare(a.said, b.said)
	})
	templates := make([]settingTemplate, len(all))
	for i, one := range all {
		templates[i] = one.settingTemplate
	}
	return templates
})

func findSetting(text string) (string, bool) {
	text = classified(text)
	for _, template := range settingTemplates() {
		if !strings.Contains(text, template.longest) {
			continue
		}
		if match := template.anywhere.FindStringSubmatch(text); match != nil {
			return template.say(match), true
		}
	}
	return "", false
}

var (
	proxyFreeID = regexp.MustCompile(`^[0-9a-f]{12}$`)
	httpMethods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "CONNECT", "TRACE"}
)

// numberFields are the fields printed as whole numbers, each with its largest believable value: a
// longer run of digits could be a phone number.
var numberFields = map[string][2]int{
	"status": {100, 599}, "duration_ms": {0, 86_400_000}, "count": {0, 10_000_000},
	"attempts": {0, 10_000}, "version": {0, 1_000_000},
}

var toolNames = sync.OnceValue(func() map[string]bool {
	names := map[string]bool{}
	for _, spec := range mcpserver.Catalog() {
		names[spec.Name] = true
	}
	return names
})

// closedValues are the values of the fields whose values come from a fixed set in the code.
func closedValues(key string) []string {
	switch key {
	case "check":
		return []string{"postgres", "migrations"}
	case "feature":
		names := []string{domain.MailboxGoogle, domain.MailboxMicrosoft}
		for _, feature := range serverconfig.Features() {
			names = append(names, feature.Name)
		}
		return names
	case "outcome":
		return []string{"ok", "agent_request", "refused", "error", "denied", "wrong_person", "expired", "signed_out",
			"forbidden", "no_address", "no_refresh_token", "send_not_granted", "mailbox_unavailable", "server_misconfigured"}
	case "kind":
		return []string{ai.SlotTriage, ai.SlotDraft, ai.SlotChat, ai.SlotIntake, ai.TaskBacktestDraft, ai.TaskBacktestJudge, ai.TaskBacktestSort}
	}
	return nil
}

func isSettingName(name string) bool {
	if _, ok := serverconfig.Lookup(name); ok {
		return true
	}
	if slices.Contains(serverconfig.Bootstrap, name) || name == serverconfig.SignupHashKeyEnv {
		return true
	}
	return slices.ContainsFunc(serverconfig.ProductEnvs, func(product serverconfig.Product) bool { return product.Env == name })
}

// field renders one attribute of a log line: its value only when the value is of a kind known to be
// safe, else the field's name when the code has a field of that name, else "(other field)".
func field(key, value string) string {
	switch key {
	case "error":
		return "error=" + strconv.Quote(ErrorKind(value))
	case "request_id":
		if proxyFreeID.MatchString(value) {
			return "request_id=" + value
		}
		return "request_id=(id from your proxy)"
	case "path":
		return "path=" + routePattern(value)
	case "method":
		if slices.Contains(httpMethods, value) {
			return "method=" + value
		}
		return key
	case "tool":
		if toolNames()[value] {
			return "tool=" + value
		}
		return key
	case "error_type":
		if words().errorTypes[value] {
			return "error_type=" + value
		}
		return key
	case "missing":
		names := strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune(" ,[]", r) })
		if len(names) == 0 || slices.ContainsFunc(names, func(name string) bool { return !isSettingName(name) }) {
			return key
		}
		return "missing=" + strings.Join(names, ",")
	}
	if bounds, ok := numberFields[key]; ok {
		if number, err := strconv.Atoi(value); err == nil && number >= bounds[0] && number <= bounds[1] {
			return key + "=" + strconv.Itoa(number)
		}
		return key
	}
	if slices.Contains(closedValues(key), value) {
		return key + "=" + value
	}
	if words().keys[key] {
		return key
	}
	return "(other field)"
}

// otherPaths are the addresses the server answers outside its API routes.
var otherPaths = []string{"/mcp", "/livez", "/readyz"}

// routes are the server's route patterns, split at "/".
var routes = sync.OnceValue(func() [][]string {
	var patterns [][]string
	for _, route := range httpapi.Routes() {
		patterns = append(patterns, strings.Split(route.Pattern, "/"))
	}
	return patterns
})

// routePattern is the route a path belongs to, with its parameters as names: "(path not listed)" when
// the server has no such route. The route with the most fixed segments wins.
func routePattern(path string) string {
	if slices.Contains(otherPaths, path) {
		return path
	}
	segments := strings.Split(path, "/")
	best, bestFixed := "(path not listed)", -1
	for _, pattern := range routes() {
		if len(pattern) != len(segments) {
			continue
		}
		fixed, matches := 0, true
		for i, part := range pattern {
			switch {
			case strings.HasPrefix(part, "{") && segments[i] != "":
			case part == segments[i]:
				fixed++
			default:
				matches = false
			}
			if !matches {
				break
			}
		}
		if matches && fixed > bestFixed {
			best, bestFixed = strings.Join(pattern, "/"), fixed
		}
	}
	return best
}
