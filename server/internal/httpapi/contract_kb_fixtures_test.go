package httpapi_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// contractKB is the knowledge base the contract cases act on: one row for each change a case makes.
type contractKB struct {
	collectionID, collectionSeen     string
	deleteCollectionID               string
	deleteCollectionSeen             string
	trashCollectionID                string
	trashCollectionSeen              string
	articleID, articleSeen           string
	deleteArticleID                  string
	deleteArticleSeen                string
	trashArticleID, trashArticleSeen string
	versionArticleID                 string
	versionArticleSeen               string
	// Published articles with unpublished changes: one to publish, one to discard.
	publishDraftID, publishDraftSeen string
	discardDraftID, discardDraftSeen string
	// Published French translations with unpublished changes: one to publish, one to discard.
	publishTranslationDraftID, publishTranslationDraftSeen string
	discardTranslationDraftID, discardTranslationDraftSeen string
	imageID, imageSeen                                     string
	// Library items: one to move to the trash, one to delete, two already in the trash.
	trashMediaID, deleteMediaID  string
	restoreMediaID, purgeMediaID string
	// replaceMediaID is shown by an article; replacementID is a replacement made at seeding to undo.
	replaceMediaID, replaceWithID string
	replacementID                 string
	// A video with a poster, one to give a poster, an upload to send a part to (then cancel, in route
	// order) and one whose parts all arrived.
	videoID, posterPath, posterVideoID string
	partUploadID, completeUploadID     string
	cancelUploadID                     string
	// Translations: fr of the article (read, changed), pt of it (a version to restore), de of the
	// versioned article (deleted), es of it in the trash (restored); a collection name in de to remove.
	translationSeen, ptSeen, esTrashSeen, deSeen string
	// Two help centers beside the primary: one to read and change, one to delete.
	helpCenterID, deleteHelpCenterID string
}

// contractMissingGap is a gap id of no workspace: the contract workspace has no signals to group.
const contractMissingGap = "00000000-0000-4000-8000-000000000346"

// contractVideoPart is the part the contract case sends: the whole of a tiny upload.
var contractVideoPart = []byte("ten bytes!")

func seedContractKB(t *testing.T, api http.Handler, admin string) contractKB {
	t.Helper()
	var kb contractKB
	kb.helpCenterID = createHelpCenter(t, api, admin, "Contract hardware", "contract-hardware").ID
	kb.deleteHelpCenterID = createHelpCenter(t, api, admin, "Contract old", "contract-old").ID
	collection := kbCollection(t, api, admin, map[string]any{"name": "Contract collection"})
	kb.collectionID, kb.collectionSeen = collection.ID, collection.UpdatedAt
	deleted := kbCollection(t, api, admin, map[string]any{"name": "Contract empty collection"})
	kb.deleteCollectionID, kb.deleteCollectionSeen = deleted.ID, deleted.UpdatedAt
	trashed := kbCollection(t, api, admin, map[string]any{"name": "Contract trashed collection"})
	kbCall(t, api, http.MethodDelete, "/api/v1/kb/collections/"+trashed.ID+"?updated_at="+url.QueryEscape(trashed.UpdatedAt), nil, admin, http.StatusNoContent, nil)
	var trash struct {
		Items []kbTrashItem `json:"items"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/kb/collections/trash", nil, admin, http.StatusOK, &trash)
	kb.trashCollectionID, kb.trashCollectionSeen = trashed.ID, trashUpdatedAt(trash.Items, trashed.ID)

	image := uploadKBImage(t, api, admin, kbPNG, http.StatusCreated)
	kb.imageID, kb.imageSeen = image.ID, image.UpdatedAt
	kb.trashMediaID = uploadKBImage(t, api, admin, pngImage(201), http.StatusCreated).ID
	kb.deleteMediaID = uploadKBImage(t, api, admin, pngImage(202), http.StatusCreated).ID
	kb.restoreMediaID = uploadKBImage(t, api, admin, pngImage(203), http.StatusCreated).ID
	kb.purgeMediaID = uploadKBImage(t, api, admin, pngImage(204), http.StatusCreated).ID
	kbCall(t, api, http.MethodPost, "/api/v1/kb/media/trash", map[string]any{"ids": []string{kb.restoreMediaID, kb.purgeMediaID}}, admin, http.StatusOK, nil)
	kb.replaceMediaID = uploadKBImage(t, api, admin, pngImage(205), http.StatusCreated).ID
	kb.replaceWithID = uploadKBImage(t, api, admin, pngImage(206), http.StatusCreated).ID
	undone := uploadKBImage(t, api, admin, pngImage(207), http.StatusCreated).ID
	var replacement struct {
		ID string `json:"id"`
	}
	kbCall(t, api, http.MethodPost, "/api/v1/kb/media/"+undone+"/replace", map[string]any{"with_media_id": kb.replaceWithID}, admin, http.StatusOK, &replacement)
	kb.replacementID = replacement.ID
	video := uploadKBVideo(t, api, admin, mediaVideo(t, "h264.mp4"), 4096, nil)
	kb.videoID = video.ID
	var posted kbMediaView
	posterResponse := serve(api, kbPosterRequest(video.ID, admin, pngImage(208)))
	if posterResponse.Code != http.StatusOK {
		t.Fatalf("poster status=%d body=%s", posterResponse.Code, posterResponse.Body.String())
	}
	decode(t, posterResponse, &posted)
	kb.posterPath = *posted.PosterURL
	kb.partUploadID = startKBUpload(t, api, admin, len(contractVideoPart), nil).ID
	kb.posterVideoID = uploadKBVideo(t, api, admin, mediaVideo(t, "fragmented.mp4"), 4096, nil).ID
	webm := mediaVideo(t, "vp9.webm")
	ready := startKBUpload(t, api, admin, len(webm), nil)
	if response := serve(api, kbPartRequest(ready.ID, admin, webm, 0, len(webm)-1, len(webm))); response.Code != http.StatusOK {
		t.Fatalf("part status=%d body=%s", response.Code, response.Body.String())
	}
	kb.completeUploadID = ready.ID
	article := kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Contract article", "body_md": "![Screen](" + image.URL + ")"})
	kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Contract article to replace in", "body_md": "![Old](/api/v1/kb/images/" + kb.replaceMediaID + ")"})
	kb.articleID, kb.articleSeen = article.ID, article.UpdatedAt
	deleteArticle := kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Contract article to delete", "body_md": "x"})
	kb.deleteArticleID, kb.deleteArticleSeen = deleteArticle.ID, deleteArticle.UpdatedAt
	trashArticle := kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Contract trashed article", "body_md": "x"})
	kbCall(t, api, http.MethodDelete, "/api/v1/kb/articles/"+trashArticle.ID+"?updated_at="+url.QueryEscape(trashArticle.UpdatedAt), nil, admin, http.StatusNoContent, nil)
	var trashedArticle kbArticleView
	kbCall(t, api, http.MethodGet, "/api/v1/kb/articles/"+trashArticle.ID, nil, admin, http.StatusOK, &trashedArticle)
	kb.trashArticleID, kb.trashArticleSeen = trashArticle.ID, trashedArticle.UpdatedAt
	versioned := kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Contract versioned article", "body_md": "First"})
	var edited kbArticleView
	kbCall(t, api, http.MethodPatch, "/api/v1/kb/articles/"+versioned.ID, map[string]any{"updated_at": versioned.UpdatedAt, "body_md": "Second"}, admin, http.StatusOK, &edited)
	kb.versionArticleID, kb.versionArticleSeen = versioned.ID, edited.UpdatedAt
	kb.publishDraftID, kb.publishDraftSeen = contractDraft(t, api, admin, collection.ID, "Contract article with changes to publish")
	kb.discardDraftID, kb.discardDraftSeen = contractDraft(t, api, admin, collection.ID, "Contract article with changes to discard")
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/languages", map[string]any{"languages": contractLanguages}, admin, http.StatusOK, nil)
	var translation kbTranslationView
	kbCall(t, api, http.MethodPost, "/api/v1/kb/articles/"+article.ID+"/translations", map[string]any{"locale": "fr", "title": "Article de contrat", "body_md": "x"}, admin, http.StatusCreated, &translation)
	kb.translationSeen = translation.UpdatedAt
	kbCall(t, api, http.MethodPost, "/api/v1/kb/articles/"+article.ID+"/translations", map[string]any{"locale": "pt", "title": "Artigo", "body_md": "x"}, admin, http.StatusCreated, &translation)
	kb.ptSeen = translation.UpdatedAt
	kbCall(t, api, http.MethodPost, "/api/v1/kb/articles/"+versioned.ID+"/translations", map[string]any{"locale": "de", "title": "Vertrag", "body_md": "x"}, admin, http.StatusCreated, &translation)
	kb.deSeen = translation.UpdatedAt
	kbCall(t, api, http.MethodPost, "/api/v1/kb/articles/"+versioned.ID+"/translations", map[string]any{"locale": "es", "title": "Contrato", "body_md": "x"}, admin, http.StatusCreated, &translation)
	kbCall(t, api, http.MethodDelete, "/api/v1/kb/articles/"+versioned.ID+"/translations/es?updated_at="+url.QueryEscape(translation.UpdatedAt), nil, admin, http.StatusNoContent, nil)
	kbCall(t, api, http.MethodGet, "/api/v1/kb/articles/"+versioned.ID+"/translations/es", nil, admin, http.StatusOK, &translation)
	kb.esTrashSeen = translation.UpdatedAt
	kbCall(t, api, http.MethodPut, "/api/v1/kb/collections/"+collection.ID+"/translations/de", map[string]any{"name": "Vertragssammlung"}, admin, http.StatusOK, nil)
	kb.publishTranslationDraftID, kb.publishTranslationDraftSeen = contractTranslationDraft(t, api, admin, collection.ID, "Contract translation with changes to publish")
	kb.discardTranslationDraftID, kb.discardTranslationDraftSeen = contractTranslationDraft(t, api, admin, collection.ID, "Contract translation with changes to discard")
	return kb
}

// contractTranslationDraft makes an article with a published French translation that has unpublished
// changes, and answers the article's id and the translation's updated_at.
func contractTranslationDraft(t *testing.T, api http.Handler, admin, collectionID, title string) (string, string) {
	t.Helper()
	article := kbArticle(t, api, admin, map[string]any{"collection_id": collectionID, "title": title, "body_md": "Published", "status": "published"})
	var translation kbTranslationView
	kbCall(t, api, http.MethodPost, "/api/v1/kb/articles/"+article.ID+"/translations",
		map[string]any{"locale": "fr", "title": "Traduction", "body_md": "Publiée", "status": "published"}, admin, http.StatusCreated, &translation)
	var saved kbDraftedTranslation
	kbCall(t, api, http.MethodPatch, "/api/v1/kb/articles/"+article.ID+"/translations/fr",
		map[string]any{"updated_at": translation.UpdatedAt, "body_md": "Pas encore publiée"}, admin, http.StatusOK, &saved)
	if saved.Draft == nil {
		t.Fatalf("%s has no translation draft", title)
	}
	return article.ID, saved.UpdatedAt
}

// contractDraft makes a published article with unpublished changes and answers its id and the
// draft's updated_at.
func contractDraft(t *testing.T, api http.Handler, admin, collectionID, title string) (string, string) {
	t.Helper()
	article := kbArticle(t, api, admin, map[string]any{"collection_id": collectionID, "title": title, "body_md": "Published", "status": "published"})
	var saved kbDraftedArticle
	kbCall(t, api, http.MethodPatch, "/api/v1/kb/articles/"+article.ID, map[string]any{"updated_at": article.UpdatedAt, "body_md": "Unpublished"}, admin, http.StatusOK, &saved)
	if saved.Draft == nil {
		t.Fatalf("%s has no draft", title)
	}
	return article.ID, saved.Draft.UpdatedAt
}

// contractLanguages are the contract workspace's languages besides English.
var contractLanguages = []map[string]any{{"locale": "fr", "visible": true}, {"locale": "pt", "visible": false}, {"locale": "de", "visible": false},
	{"locale": "es", "visible": false}, {"locale": "it", "visible": false}}

// kbImageRequest is the contract request of an image upload: raw PNG bytes.
func kbImageRequest(token string, cookie *http.Cookie) *http.Request {
	req := httptest.NewRequest(http.MethodPost, kbImagesPath, bytes.NewReader(kbPNG))
	req.Header.Set("Content-Type", "image/png")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return req
}

func kbContractCases(f contractFixture) map[string]contractCase {
	admin, kb := f.adminToken, f.kb
	return map[string]contractCase{
		"GET /api/v1/kb/collections":                    {"/api/v1/kb/collections", nil, admin, 200, ""},
		"POST /api/v1/kb/collections":                   {"/api/v1/kb/collections", map[string]any{"name": "Created contract collection", "parent_id": kb.collectionID}, admin, 201, ""},
		"GET /api/v1/kb/collections/trash":              {"/api/v1/kb/collections/trash", nil, admin, 200, ""},
		"PATCH /api/v1/kb/collections/{id}":             {"/api/v1/kb/collections/" + kb.collectionID, map[string]any{"updated_at": kb.collectionSeen, "description": "Updated"}, admin, 200, ""},
		"DELETE /api/v1/kb/collections/{id}":            {"/api/v1/kb/collections/" + kb.deleteCollectionID + "?updated_at=" + url.QueryEscape(kb.deleteCollectionSeen), nil, admin, 204, ""},
		"POST /api/v1/kb/collections/{id}/restore":      {"/api/v1/kb/collections/" + kb.trashCollectionID + "/restore", map[string]any{"updated_at": kb.trashCollectionSeen}, admin, 200, ""},
		"PUT /api/v1/kb/order":                          {"/api/v1/kb/order", map[string]any{"parent_id": kb.collectionID, "collection_ids": []string{}, "article_ids": []string{}}, admin, 409, ""},
		"GET /api/v1/kb/articles":                       {"/api/v1/kb/articles?q=contract&status=draft", nil, admin, 200, ""},
		"POST /api/v1/kb/articles":                      {"/api/v1/kb/articles", map[string]any{"collection_id": kb.collectionID, "title": "Created contract article", "body_md": "Hi", "status": "published"}, admin, 201, ""},
		"GET /api/v1/kb/articles/trash":                 {"/api/v1/kb/articles/trash", nil, admin, 200, ""},
		"GET /api/v1/kb/articles/export.csv":            {"/api/v1/kb/articles/export.csv?status=draft&tag=contract", nil, admin, 200, ""},
		"GET /api/v1/kb/tags":                           {"/api/v1/kb/tags", nil, admin, 200, ""},
		"GET /api/v1/kb/searches/report":                {"/api/v1/kb/searches/report", nil, admin, 200, ""},
		"GET /api/v1/kb/gaps":                           {"/api/v1/kb/gaps?status=open&kind=vote_no", nil, admin, 200, ""},
		"GET /api/v1/kb/gaps/{id}":                      {"/api/v1/kb/gaps/" + contractMissingGap, nil, admin, 404, ""},
		"PATCH /api/v1/kb/gaps/{id}":                    {"/api/v1/kb/gaps/" + contractMissingGap, map[string]any{"status": "dismissed"}, admin, 404, ""},
		"POST /api/v1/kb/gaps/{id}/draft":               {"/api/v1/kb/gaps/" + contractMissingGap + "/draft", map[string]any{}, admin, 404, ""},
		"POST /api/v1/kb/gaps/import-drafts/{id}/start": {"/api/v1/kb/gaps/import-drafts/" + contractMissingGap + "/start", map[string]any{"cost_micro_usd": nil}, admin, 404, ""},
		"PATCH /api/v1/kb/gaps/import-drafts/{id}":      {"/api/v1/kb/gaps/import-drafts/" + contractMissingGap, map[string]any{"hidden": true}, admin, 404, ""},
		"POST /api/v1/kb/gaps/{id}/article":             {"/api/v1/kb/gaps/" + contractMissingGap + "/article", map[string]any{}, admin, 404, ""},
		// The request is filed first and taken back after it: routes run in the order they are registered.
		"POST /api/v1/conversations/{id}/article-request":   {"/api/v1/conversations/" + f.conversationID + "/article-request", map[string]any{"title": "Export the contract invoices"}, admin, 201, ""},
		"DELETE /api/v1/conversations/{id}/article-request": {"/api/v1/conversations/" + f.conversationID + "/article-request", nil, admin, 204, ""},
		"POST /api/v1/conversations/{id}/messages/{messageId}/article": {"/api/v1/conversations/" + f.conversationID + "/messages/" + f.failedReplyID + "/article",
			map[string]any{"collection_id": kb.collectionID}, admin, 201, ""},
		"GET /api/v1/kb/articles/{id}":                                {"/api/v1/kb/articles/" + kb.articleID, nil, admin, 200, ""},
		"PATCH /api/v1/kb/articles/{id}":                              {"/api/v1/kb/articles/" + kb.articleID, map[string]any{"updated_at": kb.articleSeen, "status": "published"}, admin, 200, ""},
		"DELETE /api/v1/kb/articles/{id}":                             {"/api/v1/kb/articles/" + kb.deleteArticleID + "?updated_at=" + url.QueryEscape(kb.deleteArticleSeen), nil, admin, 204, ""},
		"POST /api/v1/kb/articles/{id}/restore":                       {"/api/v1/kb/articles/" + kb.trashArticleID + "/restore", map[string]any{"updated_at": kb.trashArticleSeen}, admin, 200, ""},
		"GET /api/v1/kb/articles/{id}/versions":                       {"/api/v1/kb/articles/" + kb.versionArticleID + "/versions", nil, admin, 200, ""},
		"POST /api/v1/kb/articles/{id}/versions/{version}/restore":    {"/api/v1/kb/articles/" + kb.versionArticleID + "/versions/1/restore", map[string]any{"updated_at": kb.versionArticleSeen}, admin, 200, ""},
		"POST /api/v1/kb/articles/{id}/ai-exclusion":                  {"/api/v1/kb/articles/" + kb.articleID + "/ai-exclusion", nil, admin, 200, ""},
		"DELETE /api/v1/kb/articles/{id}/ai-exclusion":                {"/api/v1/kb/articles/" + kb.versionArticleID + "/ai-exclusion", nil, admin, 200, ""},
		"POST /api/v1/kb/articles/{id}/draft/publish":                 {"/api/v1/kb/articles/" + kb.publishDraftID + "/draft/publish", map[string]any{"updated_at": kb.publishDraftSeen}, admin, 200, ""},
		"DELETE /api/v1/kb/articles/{id}/draft":                       {"/api/v1/kb/articles/" + kb.discardDraftID + "/draft?updated_at=" + url.QueryEscape(kb.discardDraftSeen), nil, admin, 200, ""},
		"GET /api/v1/kb/articles/{id}/votes":                          {path: "/api/v1/kb/articles/" + kb.articleID + "/votes", token: admin, status: 200},
		"POST /api/v1/kb/articles/{id}/votes/reset":                   {path: "/api/v1/kb/articles/" + kb.articleID + "/votes/reset", token: admin, status: 200},
		"GET /api/v1/kb/articles/{id}/conflicts":                      {path: "/api/v1/kb/articles/" + kb.articleID + "/conflicts", token: admin, status: 200},
		"POST /api/v1/kb/articles/{id}/conflicts/clear":               {path: "/api/v1/kb/articles/" + kb.articleID + "/conflicts/clear", token: admin, status: 200},
		"GET /api/v1/kb/articles/{id}/stats":                          {path: "/api/v1/kb/articles/" + kb.articleID + "/stats", token: admin, status: 200},
		"POST /api/v1/kb/images":                                      {path: kbImagesPath, token: admin, status: 201},
		"GET /api/v1/kb/images/{id}":                                  {path: "/api/v1/kb/images/" + kb.imageID, token: admin, status: 200},
		"POST /api/v1/kb/images/import":                               {"/api/v1/kb/images/import", map[string]any{"url": f.remoteImageURL}, admin, 201, ""},
		"GET /api/v1/kb/media":                                        {path: "/api/v1/kb/media?usage=unused&sort=largest", token: admin, status: 200},
		"PATCH /api/v1/kb/media/{id}":                                 {"/api/v1/kb/media/" + kb.imageID, map[string]any{"updated_at": kb.imageSeen, "alt": "The settings screen"}, admin, 200, ""},
		"GET /api/v1/kb/media/trash":                                  {path: "/api/v1/kb/media/trash", token: admin, status: 200},
		"POST /api/v1/kb/media/trash":                                 {"/api/v1/kb/media/trash", map[string]any{"ids": []string{kb.trashMediaID}}, admin, 200, ""},
		"POST /api/v1/kb/media/trash-unused":                          {"/api/v1/kb/media/trash-unused", map[string]any{"before": "2100-01-01T00:00:00Z"}, admin, 200, ""},
		"POST /api/v1/kb/media/restore":                               {"/api/v1/kb/media/restore", map[string]any{"ids": []string{kb.trashMediaID}}, admin, 200, ""},
		"POST /api/v1/kb/media/purge":                                 {"/api/v1/kb/media/purge", map[string]any{"ids": []string{kb.purgeMediaID}}, admin, 200, ""},
		"DELETE /api/v1/kb/media/{id}":                                {path: "/api/v1/kb/media/" + kb.deleteMediaID, token: admin, status: 200},
		"POST /api/v1/kb/media/{id}/restore":                          {path: "/api/v1/kb/media/" + kb.restoreMediaID + "/restore", token: admin, status: 200},
		"POST /api/v1/kb/media/{id}/replace":                          {"/api/v1/kb/media/" + kb.replaceMediaID + "/replace", map[string]any{"with_media_id": kb.replaceWithID}, admin, 200, ""},
		"POST /api/v1/kb/media-replacements/{id}/undo":                {path: "/api/v1/kb/media-replacements/" + kb.replacementID + "/undo", token: admin, status: 200},
		"POST /api/v1/kb/media-uploads":                               {"/api/v1/kb/media-uploads", map[string]any{"size": 1000, "name": "Tour"}, admin, 201, ""},
		"GET /api/v1/kb/media-uploads/{id}":                           {path: "/api/v1/kb/media-uploads/" + kb.partUploadID, token: admin, status: 200},
		"GET /api/v1/kb/media-uploads":                                {path: "/api/v1/kb/media-uploads", token: admin, status: 200},
		"PUT /api/v1/kb/media-uploads/{id}":                           {path: "/api/v1/kb/media-uploads/" + kb.partUploadID, token: admin, status: 200},
		"DELETE /api/v1/kb/media-uploads/{id}":                        {path: "/api/v1/kb/media-uploads/" + kb.partUploadID, token: admin, status: 204},
		"POST /api/v1/kb/media-uploads/{id}/complete":                 {path: "/api/v1/kb/media-uploads/" + kb.completeUploadID + "/complete", token: admin, status: 201},
		"GET /api/v1/kb/media/{id}":                                   {path: "/api/v1/kb/media/" + kb.videoID, token: admin, status: 200},
		"PUT /api/v1/kb/media/{id}/poster":                            {path: "/api/v1/kb/media/" + kb.posterVideoID + "/poster", token: admin, status: 200},
		"GET /api/v1/kb/media/{id}/poster/{version}":                  {path: kb.posterPath, token: admin, status: 200},
		"GET /api/v1/kb/media/{id}/details":                           {path: "/api/v1/kb/media/" + kb.imageID + "/details", token: admin, status: 200},
		"GET /api/v1/kb/media/{id}/thumbnail":                         {path: "/api/v1/kb/media/" + kb.imageID + "/thumbnail", token: admin, status: 200},
		"GET /api/v1/help-center/languages":                           {"/api/v1/help-center/languages", nil, admin, 200, ""},
		"PUT /api/v1/help-center/languages":                           {"/api/v1/help-center/languages", map[string]any{"languages": contractLanguages}, admin, 200, ""},
		"GET /api/v1/kb/translations":                                 {"/api/v1/kb/translations?locale=fr&state=missing", nil, admin, 200, ""},
		"GET /api/v1/kb/translations/trash":                           {"/api/v1/kb/translations/trash", nil, admin, 200, ""},
		"POST /api/v1/kb/articles/{id}/translations":                  {"/api/v1/kb/articles/" + kb.articleID + "/translations", map[string]any{"locale": "it", "title": "Articolo", "body_md": "x"}, admin, 201, ""},
		"GET /api/v1/kb/articles/{id}/translations/{locale}":          {"/api/v1/kb/articles/" + kb.articleID + "/translations/fr", nil, admin, 200, ""},
		"PATCH /api/v1/kb/articles/{id}/translations/{locale}":        {"/api/v1/kb/articles/" + kb.articleID + "/translations/fr", map[string]any{"updated_at": kb.translationSeen, "outdated": false, "status": "published"}, admin, 200, ""},
		"DELETE /api/v1/kb/articles/{id}/translations/{locale}":       {"/api/v1/kb/articles/" + kb.versionArticleID + "/translations/de?updated_at=" + url.QueryEscape(kb.deSeen), nil, admin, 204, ""},
		"POST /api/v1/kb/articles/{id}/translations/{locale}/restore": {"/api/v1/kb/articles/" + kb.versionArticleID + "/translations/es/restore", map[string]any{"updated_at": kb.esTrashSeen}, admin, 200, ""},
		"GET /api/v1/kb/articles/{id}/translations/{locale}/versions": {"/api/v1/kb/articles/" + kb.articleID + "/translations/fr/versions", nil, admin, 200, ""},
		"POST /api/v1/kb/articles/{id}/translations/{locale}/versions/{version}/restore": {"/api/v1/kb/articles/" + kb.articleID + "/translations/pt/versions/1/restore",
			map[string]any{"updated_at": kb.ptSeen}, admin, 200, ""},
		"PUT /api/v1/kb/collections/{id}/translations/{locale}":    {"/api/v1/kb/collections/" + kb.collectionID + "/translations/fr", map[string]any{"name": "Collection de contrat"}, admin, 200, ""},
		"DELETE /api/v1/kb/collections/{id}/translations/{locale}": {"/api/v1/kb/collections/" + kb.collectionID + "/translations/de", nil, admin, 200, ""},
		"GET /api/v1/help-centers":                                 {"/api/v1/help-centers", nil, admin, 200, ""},
		"POST /api/v1/help-centers":                                {"/api/v1/help-centers", map[string]any{"name": "Contract billing", "handle": "contract-billing", "locale": "en"}, admin, 201, ""},
		"GET /api/v1/help-centers/{id}":                            {"/api/v1/help-centers/" + kb.helpCenterID, nil, admin, 200, ""},
		"GET /api/v1/help-centers/{id}/pending-requests":           {"/api/v1/help-centers/" + kb.helpCenterID + "/pending-requests", nil, admin, 200, ""},
		"PATCH /api/v1/help-centers/{id}":                          {"/api/v1/help-centers/" + kb.helpCenterID, map[string]any{"title": "Contract devices"}, admin, 200, ""},
		"DELETE /api/v1/help-centers/{id}":                         {"/api/v1/help-centers/" + kb.deleteHelpCenterID, nil, admin, 204, ""},
		"GET /api/v1/help-center":                                  {"/api/v1/help-center", nil, admin, 200, ""},
		"PUT /api/v1/help-center":                                  {"/api/v1/help-center", map[string]any{"enabled": true, "title": "Contract help", "locale": "en"}, admin, 200, ""},
		"GET /api/v1/help-center/theme":                            {path: "/api/v1/help-center/theme", token: admin, status: 200},
		"PUT /api/v1/help-center/theme":                            {"/api/v1/help-center/theme", map[string]any{"logo_media_id": kb.imageID, "colors": map[string]any{"primary": "#0b5cad"}, "custom_css": "", "header_links": []any{map[string]any{"label": "Pricing", "url": "https://acme.example/pricing"}}, "social_links": map[string]any{"x": "https://x.com/acme"}}, admin, 200, ""},
		"GET /api/v1/help-center/domain":                           {path: "/api/v1/help-center/domain", token: admin, status: 200},
		"PUT /api/v1/help-center/domain":                           {"/api/v1/help-center/domain", map[string]any{"hostname": "help.contract.example"}, admin, 200, ""},
		"POST /api/v1/help-center/domain/check":                    {"/api/v1/help-center/domain/check", nil, admin, 404, ""},
		"DELETE /api/v1/help-center/domain":                        {path: "/api/v1/help-center/domain", token: admin, status: 200},
		"GET /api/v1/help-center/search-console":                   {path: "/api/v1/help-center/search-console", token: admin, status: 200},
		"GET /api/v1/help-center/freshdesk-redirect":               {path: "/api/v1/help-center/freshdesk-redirect?plan=pro", token: admin, status: 200},
		"GET /api/v1/help-center/analytics":                        {path: "/api/v1/help-center/analytics", token: admin, status: 200},
		"PUT /api/v1/help-center/analytics": {"/api/v1/help-center/analytics",
			map[string]any{"provider": "plausible", "enabled": true, "plausible_domain": "help.contract.example"}, admin, 200, ""},
		// The contract server runs without a page view sender.
		"POST /api/v1/help-center/analytics/test":  {path: "/api/v1/help-center/analytics/test", token: admin, status: 503},
		"PUT /api/v1/help-center/search-console":   {"/api/v1/help-center/search-console", map[string]any{"google_site_verification": "Ab3dEf6hIj9lMn2pQr5tUv8xYz1-Ab3dEf6hIj9lMn2"}, admin, 200, ""},
		"POST /api/v1/help-center/theme/check":     {"/api/v1/help-center/theme/check", map[string]any{"colors": map[string]any{"text": "#999999"}}, admin, 200, ""},
		"POST /api/v1/help-center/theme/preview":   {"/api/v1/help-center/theme/preview", map[string]any{"page": "article", "theme": map[string]any{"colors": map[string]any{"text": "#999999"}}}, admin, 200, ""},
		"PUT /api/v1/kb/articles/{id}/attachments": {"/api/v1/kb/articles/" + kb.articleID + "/attachments", map[string]any{"media_ids": []string{}}, admin, 200, ""},
		"PUT /api/v1/kb/articles/{id}/translations/{locale}/attachments": {"/api/v1/kb/articles/" + kb.articleID + "/translations/fr/attachments",
			map[string]any{"media_ids": []string{}}, admin, 200, ""},
		"POST /api/v1/kb/articles/{id}/translations/{locale}/draft/publish": {"/api/v1/kb/articles/" + kb.publishTranslationDraftID + "/translations/fr/draft/publish",
			map[string]any{"updated_at": kb.publishTranslationDraftSeen}, admin, 200, ""},
		"DELETE /api/v1/kb/articles/{id}/translations/{locale}/draft": {"/api/v1/kb/articles/" + kb.discardTranslationDraftID + "/translations/fr/draft?updated_at=" +
			url.QueryEscape(kb.discardTranslationDraftSeen), nil, admin, 200, ""},
		// The contract server has no HELP_CENTER_DOMAIN, so every host name is refused.
		"GET /api/v1/public/help-center/tls-ask": {"/api/v1/public/help-center/tls-ask?domain=acme.help.example.net", nil, "", 404, ""},
	}
}

const kbImagesPath = "/api/v1/kb/images"
