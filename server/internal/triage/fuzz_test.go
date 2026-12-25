package triage

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var (
	safeKind = regexp.MustCompile(`^(SQLSTATE [0-9A-Z]{2}[0-9P][0-9]{2}|HTTP [1-5][0-9]{2}|[245][0-9]{2}|EOF)$`)
	safeAt   = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2})?$`)
)

// onlyKnownWords fails unless everything in the group is a word of the code or a value of a closed set.
func onlyKnownWords(t *testing.T, group LogGroup) {
	t.Helper()
	if !slices.Contains([]string{"WARN", "ERROR", "LOG", "PANIC", "EXIT"}, group.Level) {
		t.Errorf("level %q", group.Level)
	}
	if !safeAt.MatchString(group.First) || !safeAt.MatchString(group.Last) {
		t.Errorf("times %q %q", group.First, group.Last)
	}
	said := []string{"(message not listed)", "(panic message hidden)"}
	said = append(said, runtimePanics...)
	said = append(said, words().log...)
	for _, prefix := range words().printf {
		said = append(said, strings.TrimRight(prefix, " :"))
	}
	settings := []string{}
	for _, template := range settingTemplates() {
		settings = append(settings, template.said)
	}
	// A refusal that starts with a setting's name reads as its template once the name is taken out.
	unnamed := func(text string) string {
		for _, setting := range settings {
			tail, named := strings.CutPrefix(setting, "…")
			if at := strings.Index(text, tail); named && at > 0 {
				name := text[:at]
				name = name[strings.LastIndexAny(name, " \"")+1:]
				if isSettingName(name) {
					text = text[:at-len(name)] + "…" + text[at:]
				}
			}
		}
		return text
	}
	if group.Level == "EXIT" {
		rest := unnamed(group.Message)
		for _, part := range append(append([]string{}, settings...), words().startup...) {
			rest = strings.ReplaceAll(rest, part, "")
		}
		for _, part := range strings.Split(rest, ": ") {
			if isSettingName(part) {
				rest = strings.Replace(rest, part, "", 1)
			}
		}
		if rest != "(message not listed)" && strings.Trim(rest, ": ") != "" {
			t.Errorf("exit line holds %q", rest)
		}
	} else if !slices.Contains(said, group.Message) {
		t.Errorf("message %q", group.Message)
	}
	for _, one := range group.Fields {
		key, value, has := strings.Cut(one, "=")
		ok := false
		switch {
		case one == "(other field)":
			ok = true
		case !has:
			ok = words().keys[key]
		case key == "error":
			text, err := strconv.Unquote(value)
			text = unnamed(text)
			for _, setting := range settings {
				text = strings.ReplaceAll(text, setting, "EOF")
			}
			ok = err == nil && (text == hiddenError || !slices.ContainsFunc(strings.Split(text, ", "), func(kind string) bool {
				return !safeKind.MatchString(kind) && !slices.Contains(errorPhrases, kind)
			}))
		case key == "request_id":
			ok = value == "(id from your proxy)" || proxyFreeID.MatchString(value)
		case key == "path":
			ok = value == "(path not listed)" || slices.Contains(otherPaths, value) || routePattern(value) == value
		case key == "method":
			ok = slices.Contains(httpMethods, value)
		case key == "tool":
			ok = toolNames()[value]
		case key == "error_type":
			ok = words().errorTypes[value]
		case key == "missing":
			ok = !slices.ContainsFunc(strings.Split(value, ","), func(name string) bool { return !isSettingName(name) })
		default:
			if bounds, number := numberFields[key]; number {
				n, err := strconv.Atoi(value)
				ok = err == nil && n >= bounds[0] && n <= bounds[1]
			} else {
				ok = slices.Contains(closedValues(key), value)
			}
		}
		if !ok {
			t.Errorf("field %q", one)
		}
	}
	for _, frame := range group.Frames {
		name, place, _ := strings.Cut(frame, " ")
		file, _, _ := strings.Cut(place, ":")
		known := program().functions
		if !program().files[file] || !(known[module+name] || known[module+name+"["] || known[name] || known[name+"["]) {
			t.Errorf("frame %q", frame)
		}
	}
}

func FuzzLogLine(f *testing.F) {
	for _, seed := range []string{
		`2026/12/24 10:00:00 ERROR api request request_id=sk-ant-api03-abc method=GET path=/api/v1/me status=200`,
		`2026/12/24 10:00:00 WARN readiness check failed check=acme error="SQLSTATE 28P01 secret"`,
		`2026/12/24 10:00:00 ERROR mcp tool call tool=colliedesk_acme "quoted key"=1 missing="[SMTP_HOST acme]"`,
		`2026/12/24 10:00:00 ERROR acme slug=acme kind=draft outcome=ok`,
		`2026/12/24 10:00:00 help center: render secret`,
		`collie: open database: connect: secret`,
		`collie: SMTP_PORT must be a TCP port, got "secret"`,
		`collie: MAILBOX_TOKEN_KEYS: key "secret" must be 32 random bytes in standard base64 (openssl rand -base64 32)`,
		"panic: secret\ngithub.com/colliedesk/colliedesk/server/internal/triage.secret()\n\t/src/logs.go:1",
		`2026/12/24 10:00:00 http: panic serving 1.2.3.4: secret`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, line string) {
		for _, group := range Summarize(strings.NewReader(line)).Groups {
			onlyKnownWords(t, group)
		}
	})
}
