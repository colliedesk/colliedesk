package triage

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	maxLine   = 64 << 10
	maxLogs   = 5 << 20
	maxGroups = 50
	maxFrames = 30
	maxFields = 20
	maxWraps  = 12 // errors wrapped in one exit line
)

// A LogGroup is the warnings or errors that read the same.
type LogGroup struct {
	Level       string // WARN, ERROR, LOG (a line without a level), PANIC or EXIT
	Message     string
	Fields      []string
	Frames      []string // the stack of a panic, frames of this program only
	Count       int
	First, Last string // as the log wrote them; empty for lines without a time
}

// A LogSummary is what the log held that is safe to publish.
type LogSummary struct {
	Lines   int        // lines read
	Groups  []LogGroup // newest first
	TooLong int        // lines longer than 64 KB, skipped
	Older   int        // older groups left out beyond the newest 50
	Cut     bool       // only the last 5 MB was read
}

// Summarize reads a server log and keeps its warnings, errors, panics and exit lines, rebuilt from the
// words the code writes.
func Summarize(r io.Reader) LogSummary {
	var tail tail
	tooLong := 0
	readLines(r, tail.add, func() { tooLong++ })
	return summarize(tail, tooLong)
}

// readLines calls line for every line without its ending, and long for each line over 64 KB.
func readLines(r io.Reader, line func(string), long func()) {
	reader := bufio.NewReaderSize(r, maxLine+1)
	for {
		slice, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			long()
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = reader.ReadSlice('\n')
			}
			if err != nil {
				return
			}
			continue
		}
		if len(slice) > 0 {
			line(strings.TrimRight(string(slice), "\r\n"))
		}
		if err != nil {
			return
		}
	}
}

// tail holds the last 5 MB of a log.
type tail struct {
	lines []string
	size  int
	cut   bool
}

func (t *tail) add(line string) {
	t.lines = append(t.lines, line)
	t.size += len(line) + 1
	for t.size > maxLogs && len(t.lines) > 1 {
		t.size -= len(t.lines[0]) + 1
		t.lines = t.lines[1:]
		t.cut = true
	}
}

var (
	stamped   = regexp.MustCompile(`^([0-9]{4}/[0-9]{2}/[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2})(?:\.[0-9]+)? (.*)$`)
	levelled  = regexp.MustCompile(`^(DEBUG|INFO|WARN|ERROR)(?:[+-][0-9]+)? (.*)$`)
	attribute = regexp.MustCompile(`^(?:"(?:[^"\\]|\\.)*"|[^\s="]+)=`)
	unlisted  = regexp.MustCompile(`(?:^| )[A-Za-z_][A-Za-z0-9_.]*=`)
	fileLine  = regexp.MustCompile(`^\t(?:.*/)?([A-Za-z0-9_-]+\.go):([0-9]{1,6})(?: \+0x[0-9a-f]+)?$`)
)

// runtimePanics are the panics Go itself raises. Any other panic text is the program's data.
var runtimePanics = []string{
	"runtime error: invalid memory address or nil pointer dereference", "runtime error: index out of range",
	"runtime error: slice bounds out of range", "runtime error: integer divide by zero",
	"assignment to entry in nil map", "concurrent map writes", "concurrent map read and map write",
	"concurrent map iteration and map write", "all goroutines are asleep - deadlock!", "interface conversion",
	"send on closed channel", "close of closed channel", "close of nil channel", "sync: negative WaitGroup counter",
	"sync: unlock of unlocked mutex", "runtime: out of memory", "stack overflow",
}

// volatile are the fields that differ between two lines about the same thing.
var volatile = []string{"request_id=", "duration_ms=", "attempts=", "count="}

type grouper struct {
	groups map[string]*LogGroup
	order  map[string]int // when each group was last seen
	seen   int
}

func (g *grouper) add(entry LogGroup, at string) {
	key := []string{entry.Level, entry.Message}
	for _, one := range entry.Fields {
		if !slices.ContainsFunc(volatile, func(prefix string) bool { return strings.HasPrefix(one, prefix) }) {
			key = append(key, one)
		}
	}
	id := strings.Join(append(key, entry.Frames...), "\x00")
	g.seen++
	g.order[id] = g.seen
	group, ok := g.groups[id]
	if !ok {
		entry.Count, entry.First, entry.Last = 1, at, at
		g.groups[id] = &entry
		return
	}
	group.Count++
	group.Fields = entry.Fields
	if at != "" {
		if group.First == "" {
			group.First = at
		}
		group.Last = at
	}
}

func summarize(t tail, tooLong int) LogSummary {
	g := &grouper{groups: map[string]*LogGroup{}, order: map[string]int{}}
	var (
		panicking *LogGroup
		panicAt   string
		function  string
		exiting   string // the line the server stopped with, and the lines under it
	)
	stopped := func() {
		if exiting != "" {
			g.add(exitLine(exiting), "")
		}
		exiting = ""
	}
	flush := func() {
		if panicking != nil {
			g.add(*panicking, panicAt)
		}
		panicking, function = nil, ""
	}
	startPanic := func(text, at string) {
		flush()
		message := "(panic message hidden)"
		for _, known := range runtimePanics {
			if strings.Contains(text, known) {
				message = known
				break
			}
		}
		panicking, panicAt = &LogGroup{Level: "PANIC", Message: message}, at
	}
	for _, line := range t.lines {
		// An error written over several lines, one for each address tried, is indented under the first.
		if exiting != "" && strings.HasPrefix(line, "\t") {
			if len(exiting) < maxLine {
				exiting += " " + strings.TrimSpace(line)
			}
			continue
		}
		stopped()
		if strings.HasPrefix(line, "panic: ") || strings.HasPrefix(line, "fatal error: ") {
			startPanic(line, "")
			continue
		}
		if rest, ok := strings.CutPrefix(line, "collie: "); ok {
			flush()
			exiting = rest
			continue
		}
		match := stamped.FindStringSubmatch(line)
		if match == nil {
			if panicking != nil {
				if name, ok := frameFunction(line); ok {
					function = name
				} else if place := fileLine.FindStringSubmatch(line); place != nil && function != "" {
					if len(panicking.Frames) < maxFrames && program().files[place[1]] {
						panicking.Frames = append(panicking.Frames, function+" "+place[1]+":"+place[2])
					}
					function = ""
				} else {
					function = ""
				}
			}
			continue
		}
		flush()
		at := strings.ReplaceAll(match[1], "/", "-")
		rest := match[2]
		if strings.HasPrefix(rest, "http: panic serving ") {
			startPanic(rest, at)
			continue
		}
		if level := levelled.FindStringSubmatch(rest); level != nil {
			if level[1] == "WARN" || level[1] == "ERROR" {
				g.add(logLine(level[1], level[2]), at)
			}
			continue
		}
		for _, prefix := range words().printf {
			if strings.HasPrefix(rest, prefix) {
				g.add(LogGroup{Level: "LOG", Message: strings.TrimRight(prefix, " :")}, at)
				break
			}
		}
	}
	stopped()
	flush()

	summary := LogSummary{Lines: len(t.lines), TooLong: tooLong, Cut: t.cut}
	ids := make([]string, 0, len(g.groups))
	for id := range g.groups {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int { return g.order[b] - g.order[a] })
	if len(ids) > maxGroups {
		summary.Older, ids = len(ids)-maxGroups, ids[:maxGroups]
	}
	for _, id := range ids {
		summary.Groups = append(summary.Groups, *g.groups[id])
	}
	return summary
}

// logLine rebuilds a slog line: a message the code writes, then its fields.
func logLine(level, rest string) LogGroup {
	group := LogGroup{Level: level, Message: "(message not listed)"}
	attributes := ""
	found := false
	for _, message := range words().log {
		after, ok := strings.CutPrefix(rest, message)
		if !ok {
			continue
		}
		if after == "" {
			group.Message, found = message, true
			break
		}
		if after, ok = strings.CutPrefix(after, " "); ok && attribute.MatchString(after) {
			group.Message, attributes, found = message, after, true
			break
		}
	}
	// A message built with its parameters, such as the one that says why sign-up is off.
	for _, prefix := range words().printf {
		if !found && strings.HasPrefix(rest, prefix) {
			group.Message, found = strings.TrimRight(prefix, " :"), true
		}
	}
	if !found {
		if at := unlisted.FindStringIndex(rest); at != nil {
			attributes = strings.TrimPrefix(rest[at[0]:], " ")
		}
	}
	for attributes != "" {
		key, value, rest, ok := nextAttribute(attributes)
		if !ok {
			break
		}
		if rendered := field(key, value); len(group.Fields) < maxFields && !slices.Contains(group.Fields, rendered) {
			group.Fields = append(group.Fields, rendered)
		}
		attributes = rest
	}
	return group
}

// nextAttribute reads one key=value of slog's text form, where either may be quoted.
func nextAttribute(text string) (key, value, rest string, ok bool) {
	read := func(text string, until string) (string, string, bool) {
		if strings.HasPrefix(text, `"`) {
			quoted, err := strconv.QuotedPrefix(text)
			if err != nil {
				return "", "", false
			}
			unquoted, err := strconv.Unquote(quoted)
			return unquoted, text[len(quoted):], err == nil
		}
		end := strings.Index(text, until)
		if end < 0 {
			end = len(text)
		}
		return text[:end], text[end:], true
	}
	key, after, ok := read(text, "=")
	if !ok {
		return "", "", "", false
	}
	after, ok = strings.CutPrefix(after, "=")
	if !ok {
		return "", "", "", false
	}
	value, after, ok = read(after, " ")
	return key, value, strings.TrimLeft(after, " "), ok
}

// exitLine rebuilds the line collie stops with: the words the code wraps its errors in, the setting it
// refused and the kind of the failure.
func exitLine(rest string) LogGroup {
	var parts []string
	remaining := classified(rest)
	for remaining != "" && len(parts) < maxWraps {
		if said, length := settingAt(remaining); length > 0 {
			parts = append(parts, said)
			remaining = strings.TrimLeft(remaining[length:], ": ")
			continue
		}
		// "MAILBOX_TOKEN_KEYS: …" names the setting the rest of the line is about.
		if name, after, found := strings.Cut(remaining, ": "); found && isSettingName(name) {
			parts = append(parts, name)
			remaining = after
			continue
		}
		prefix := ""
		for _, known := range words().startup {
			if strings.HasPrefix(remaining, known) {
				prefix = known
				break
			}
		}
		if prefix == "" {
			break
		}
		parts = append(parts, prefix)
		// Past the parameters of this wrapping, to what it wraps.
		_, after, found := strings.Cut(remaining[len(prefix):], ": ")
		if !found {
			break
		}
		remaining = after
	}
	group := LogGroup{Level: "EXIT", Message: strings.Join(parts, ": ")}
	if len(parts) == 0 {
		group.Message = "(message not listed)"
	}
	// The setting is in the message already.
	if kinds := failureKinds(rest); len(kinds) > 0 {
		group.Fields = []string{"error=" + strconv.Quote(strings.Join(kinds, ", "))}
	}
	return group
}

func settingAt(text string) (string, int) {
	for _, template := range settingTemplates() {
		if !strings.Contains(text, template.longest) {
			continue
		}
		if match := template.atStart.FindStringSubmatch(text); match != nil {
			return template.say(match), len(match[0])
		}
	}
	return "", 0
}

const module = "github.com/colliedesk/colliedesk/server/"

// frameFunction is the function of a stack frame line when it is one of this program's, shortened.
func frameFunction(line string) (string, bool) {
	name := strings.TrimPrefix(line, "created by ")
	if before, _, ok := strings.Cut(name, " in goroutine "); ok {
		name = before
	}
	// The arguments are the last parenthesised group.
	if strings.HasSuffix(name, ")") {
		if at := strings.LastIndex(name, "("); at > 0 {
			name = name[:at]
		}
	}
	if !strings.HasPrefix(name, module) && !strings.HasPrefix(name, "main.") {
		return "", false
	}
	// A generic function is written with [...] for its types.
	if before, _, generic := strings.Cut(name, "["); generic {
		name = before + "["
	}
	if !program().functions[name] {
		return "", false
	}
	return strings.TrimPrefix(strings.TrimSuffix(name, "["), module), true
}

// symbols are the functions and source files this binary holds a name of: a stack of it can name no
// others, so a line that only looks like a stack frame, with a secret where the function goes, is not
// printed.
type symbols struct {
	functions map[string]bool // the server's own and package main; a generic one ends in "["
	files     map[string]bool // base names of .go files
}

var program = sync.OnceValue(func() symbols {
	found := symbols{functions: map[string]bool{}, files: map[string]bool{}}
	path, err := os.Executable()
	if err != nil {
		return found
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return found
	}
	// The line table ends every function and file name with a zero byte.
	for _, prefix := range []string{module, "main."} {
		for rest := content; ; {
			at := bytes.Index(rest, []byte("\x00"+prefix))
			if at < 0 {
				break
			}
			rest = rest[at+1:]
			end := bytes.IndexByte(rest, 0)
			if end < 0 {
				break
			}
			name := string(rest[:end])
			found.functions[name] = true
			if before, _, generic := strings.Cut(name, "["); generic {
				found.functions[before+"["] = true
			}
			rest = rest[end:]
		}
	}
	for rest := content; ; {
		at := bytes.Index(rest, []byte(".go\x00"))
		if at < 0 {
			break
		}
		end := at + len(".go")
		if slash := bytes.LastIndexByte(rest[max(0, at-100):at], '/'); slash >= 0 {
			found.files[string(rest[max(0, at-100)+slash+1:end])] = true
		}
		rest = rest[end:]
	}
	return found
})
