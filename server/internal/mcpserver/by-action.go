package mcpserver

import (
	"maps"
	"slices"
	"strings"
)

// byAction is the handler of a tool that does one of a few actions on one resource, all with the same
// effect and the same permissions (colliedesk_rule_trash: delete or restore). It runs the handler the
// action argument names with the other arguments, so each action keeps its own checks and answer.
func byAction(handlers map[string]handler) handler {
	return func(c *call, arguments map[string]any) (any, error) {
		action, _ := arguments["action"].(string)
		run, ok := handlers[action]
		if !ok {
			names := slices.Sorted(maps.Keys(handlers))
			return nil, &toolError{"action must be one of: " + strings.Join(names, ", ") + "."}
		}
		rest := maps.Clone(arguments)
		delete(rest, "action")
		return run(c, rest)
	}
}

// actionProperty is the action argument of a byAction tool.
func actionProperty(actions ...string) string {
	return `"action":{"type":"string","enum":["` + strings.Join(actions, `","`) + `"]}`
}
