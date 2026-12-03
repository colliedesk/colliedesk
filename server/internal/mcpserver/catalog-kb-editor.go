package mcpserver

import (
	"maps"
	"net/http"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// myKBSettingsSet sets the editor, the list columns or both; each is its own REST call.
func myKBSettingsSet(c *call, arguments map[string]any) (any, error) {
	_, editor := arguments["editor"]
	_, columns := arguments["columns"]
	if !editor && !columns {
		return nil, &toolError{"Give editor, columns or both."}
	}
	answer := map[string]any{}
	if editor {
		out, err := myKBEditorSet(c, arguments)
		if err != nil {
			return nil, err
		}
		maps.Copy(answer, out.(map[string]any))
	}
	if columns {
		out, err := myKBListColumnsSet(c, arguments)
		if err != nil {
			return nil, err
		}
		answer["columns"], answer["default"] = out.Columns, out.Default
	}
	return answer, nil
}

func myKBEditorSet(c *call, arguments map[string]any) (any, error) {
	var out map[string]any
	if err := c.send(http.MethodPut, "/api/v1/agents/me/kb-editor", map[string]any{"editor": arguments["editor"]}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func myKBSettingsSetSpec() Spec {
	return Spec{
		Name:  "colliedesk_my_kb_settings_set",
		Title: "Choose your own article editor and list columns",
		Description: `Set how the team member this token acts as works on knowledge base articles in the web app; pass one or both. ` +
			`editor: visual (formatted text, the default for someone who never chose) or markdown (Write, Split and Preview); both edit the same Markdown, so nothing in an article changes. ` +
			`columns: the columns of the article list, in order, after Article; null gives back the default (status, author, updated), and colliedesk_workspace_settings_get shows them as your_kb_list_columns. ` +
			`Other team members keep their own choice. It is safe to repeat.`,
		Idempotent: true,
		REST:       []string{"PUT /api/v1/agents/me/kb-editor", "PUT /api/v1/agents/me/kb-list-columns"},
		Input: `{"type":"object","additionalProperties":false,"properties":{"editor":{"type":"string","enum":["visual","markdown"]},` +
			`"columns":{"type":["array","null"],"maxItems":8,"uniqueItems":true,"items":{"type":"string","enum":["` + strings.Join(domain.KBListColumnNames, `","`) + `"]}}}}`,
		Output: `{"type":"object","properties":{"editor":{"type":"string","enum":["visual","markdown"]},` +
			`"columns":{"type":"array","items":{"type":"string"},"description":"Shown after Article, in this order."},"default":{"type":"boolean","description":"True while they have not chosen columns."}}}`,
		run: myKBSettingsSet,
	}
}
