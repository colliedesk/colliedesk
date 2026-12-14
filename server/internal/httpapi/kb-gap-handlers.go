package httpapi

import (
	"net/http"
	"strconv"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// listKBGaps lists what readers asked for and did not find, highest rank first.
func (a *API) listKBGaps(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	filter := domain.KBGapFilter{Status: query.Get("status"), Kind: query.Get("kind"), Similar: query.Get("similar")}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 {
			writeError(response, http.StatusBadRequest, "invalid_request", "limit must be a whole number from 1 to "+strconv.Itoa(domain.MaxKBGapsListed)+".")
			return
		}
		filter.Limit = limit
	}
	gaps, err := a.store.ListKBGaps(request.Context(), principal(request).Workspace.ID, filter)
	if err != nil {
		writeKBError(response, err)
		return
	}
	// The offer of drafts after an import leads the open list (#349); a filtered list has none.
	var importDrafts *domain.KBImportDrafts
	if filter.Status == "" || filter.Status == "open" {
		if filter.Kind == "" && filter.Similar == "" {
			if importDrafts, err = a.ai.KBImportDraftsShown(request.Context(), principal(request).Workspace.ID); err != nil {
				writeKBError(response, err)
				return
			}
		}
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": gaps, "import_drafts": importDrafts})
}

// getKBGap answers one gap with its newest signals and, for a caller who may read conversations, the
// conversations that asked for its article.
func (a *API) getKBGap(response http.ResponseWriter, request *http.Request) {
	who := principal(request)
	gap, err := a.store.GetKBGap(request.Context(), who.Workspace.ID, request.PathValue("id"))
	if err != nil {
		writeKBError(response, err)
		return
	}
	if !who.Can(auth.PermConversationsRead) {
		gap.Conversations = []domain.KBArticleGapConversation{}
	}
	writeJSON(response, http.StatusOK, gap)
}

// updateKBGap links the gap to an article, dismisses it or opens it again.
func (a *API) updateKBGap(response http.ResponseWriter, request *http.Request) {
	var change domain.KBGapChange
	if err := decodeJSON(request, &change); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send status (open, fixed or dismissed), fixed_by_article_id or both.")
		return
	}
	who := principal(request)
	gap, err := a.store.UpdateKBGap(request.Context(), who.Workspace.ID, savedReplyActor(request.Context(), who), request.PathValue("id"), change)
	if err != nil {
		writeKBError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, gap)
}
