package mcpserver

import (
	"net/http"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// kbListColumnsSchema is a member's columns of the knowledge base article list, as both tools answer it.
var kbListColumnsSchema = `{"type":"object","required":["columns","default"],"properties":{` +
	`"columns":{"type":"array","items":{"type":"string"},"description":"Shown after Article, in this order."},` +
	`"default":{"type":"boolean","description":"True while they have not chosen."}}}`

func myKBListColumnsSet(c *call, arguments map[string]any) (domain.KBListColumns, error) {
	var out domain.KBListColumns
	err := c.send(http.MethodPut, "/api/v1/agents/me/kb-list-columns", map[string]any{"columns": arguments["columns"]}, &out)
	return out, err
}
