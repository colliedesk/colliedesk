package httpapi_test

import (
	"context"
	"encoding/json"
	"github.com/colliedesk/colliedesk/server/internal/autofixworker"
	"github.com/colliedesk/colliedesk/server/internal/cursor/cursortest"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/lookup/lookuptest"
	"github.com/colliedesk/colliedesk/server/internal/mailimage"
	"github.com/colliedesk/colliedesk/server/internal/microsoft"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
	"github.com/jackc/pgx/v5/pgxpool"
)

type contractFixture struct {
	// trialOfferToken is an open trial offer of the main workspace to read; trialAcceptToken one to accept.
	trialOfferToken, trialAcceptToken string
	// The operator console: a link to redeem, a token that reads and asks, one to sign out, and a
	// browser session.
	operatorLink, operatorToken, operatorLogoutToken, operatorCookie string
	// operatorRequestID is a request the operator token filed; operatorCancelID one it withdraws.
	operatorRequestID, operatorCancelID string
	// github is the Autofix GitHub App's stand-in and what the fixture connected through it.
	github contractGitHub
	api    http.Handler
	// oauthClientID is an AI app registered with this server (dynamic client registration).
	oauthClientID             string
	adminToken, agentToken    string
	agentID                   string
	contactID, conversationID string
	// mergeDuplicateID is merged by the contract case; undoMergeID is a merge the undo case reverts.
	mergeDuplicateID, undoMergeID string
	// timeEntryID is time logged on conversationID: changed, deleted and restored by the cases.
	timeEntryID                  string
	inviteID, sessionID          string
	updateTagID, deleteTagID     string
	updateReplyID, deleteReplyID string
	updateReplySeen              string
	trashReplyID, restoreReplyID string
	restoreReplySeen             string
	deleteReplySeen              string
	trashReplySeen               string
	updateViewID, deleteViewID   string
	updateViewSeen               string
	// fieldID is a dropdown with a value on conversationID, changed by its case; deleteFieldID was never used.
	fieldID, fieldSeen, deleteFieldID string
	// groupID has a member and conversationID in it, changed by its case; deleteGroupID was never used.
	groupID, groupSeen, deleteGroupID string
	trashViewID                       string
	attachmentID                      string
	mailImagePath                     string
	remoteImageURL                    string
	redeemToken, logoutToken          string
	usedInviteToken                   string
	waitingInviteID                   string
	revocableInviteID                 string
	inboundSecret                     string
	failedReplyID                     string
	// noteID is a note of the admin that the contract case asks the agent on.
	noteID                   string
	deleteChannelToken       string
	portalToken, webhookBody string
	// requestToken is a read token that has the conversation open.
	// roleID is a role the cases read, change and give; spareRoleID one they delete; deletedRoleID one they restore.
	roleID, spareRoleID, deletedRoleID                 string
	requestToken                                       string
	approveRequestID, rejectRequestID, cancelRequestID string
	kb                                                 contractKB
	kbTemplates                                        contractKBTemplates
	kbReviews                                          contractKBReviews
	rules                                              contractRules
	webhooks                                           contractWebhooks
	imports                                            importJobs
	// aiProviderID is changed, checked and finally deleted by the AI cases.
	aiProviderID string
	// aiDraftID is a draft of conversationID, still queued: read, then discarded by the cases.
	aiDraftID string
	// lookupURL is a stand-in MCP server, lookupServerID the lookup server added for it.
	lookupURL, lookupServerID string
	procedures                contractProcedures
	// backtestID is a finished backtest of conversationID that the cases read; backtestDeleteID one they delete.
	backtestID, backtestDeleteID string
	// aiTriageID is a ready suggestion of conversationID (high priority), accepted by the cases;
	// aiTriageOtherID a ready one of another conversation, dismissed.
	aiTriageID, aiTriageOtherID, aiTriageOtherConversation, aiTriageNewConversation, aiDraftsProviderID string
	// aiTriageAutoID is a suggestion AI applied by itself on aiTriageAutoConversation, undone by its case.
	aiTriageAutoID, aiTriageAutoConversation string
	// webFormChannelID is changed and checked by the channel cases; emailChannelID is removed by one.
	webFormChannelID, emailChannelID string
	// fixID is an Autofix fix of conversationID, merged, so every nullable field the contract allows is read.
	fixID string
	// secondEmailChannelID is a second email channel of the admin's workspace.
	secondEmailChannelID string
	// aiChatID is a handed-off chat with an answer, its sources and feedback: read, then deleted.
	aiChatID string
	// intakeCardID is a card of the intake queue, set aside and put back by the intake cases.
	intakeCardID string
}

func newContractFixture(t *testing.T) contractFixture {
	t.Helper()
	storage, err := attachments.NewLocalDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fakePolar := newFakePolarAPI(t)
	fakeGitHub := startContractGitHub(t)
	cursorStandIn := cursortest.New(cursorCanaryKey)
	t.Cleanup(cursorStandIn.Close)
	imageHost := newImageHost(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pasted.png" { // a whole image, as the media library takes it
			serveBytes("image/png", kbPNG)(w, r)
			return
		}
		serveBytes("image/png", tinyPNG)(w, r)
	})
	api, service, pool, dns := testAPIWithConfig(t, func(config *httpapi.Config) {
		config.Attachments = storage
		config.MailImages = mailimage.NewFetcher(allowing(imageHost))
		config.Billing = fakePolar.config()
		hostedConfig(config)
		config.Email.ResendWebhookSecret = resendWebhookSecret
		config.Email.MailFromDomain = "mail.contract.example"
		config.AlertMailer = &recordingMailer{}
		config.ProblemReportWorkspace = "contract-support"
		keys, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{ClientID: "contract-client", ClientSecret: "not-a-secret", Keys: keys, Base: "http://127.0.0.1:1"}
		config.Microsoft = microsoft.Config{ClientID: "contract-client", ClientSecret: "not-a-secret", Tenant: "common", Keys: keys, Base: "http://127.0.0.1:1"}
		config.AI = fakeAIConfig(&aiprovider.Fake{})
		// The stand-in lookup server is on loopback.
		config.AI.AllowPrivateBaseURLs = true
		config.GitHub = fakeGitHub.Config()
		config.Cursor = &autofixworker.Cursor{Base: cursorStandIn.URL()}
	})
	createSession(t, api, service, "Contract Support", "support@contract-support.example.com")
	operatorLink, operatorToken, operatorLogoutToken, operatorCookie := contractOperators(t, api, pool)
	operatorRequestID, operatorCancelID := contractOperatorRequest(t, api, operatorToken), contractOperatorRequest(t, api, operatorToken)
	adminToken := createSession(t, api, service, "Contract All", "admin@contract-all.example.com")
	contactID := create(t, api, adminToken, "/api/v1/contacts", map[string]any{
		"name": "Contract Contact", "email": "contact@contract-all.example.com",
	})
	conversationID := create(t, api, adminToken, "/api/v1/conversations", map[string]any{
		"contact_id": contactID, "subject": "Contract conversation",
	})
	mergeDuplicateID := create(t, api, adminToken, "/api/v1/contacts", map[string]any{"name": "Merge duplicate", "email": "merge@contract-all.example.com"})
	undoDuplicateID := create(t, api, adminToken, "/api/v1/contacts", map[string]any{"name": "Undo duplicate", "email": "undo@contract-all.example.com"})
	undoMergeID := create(t, api, adminToken, "/api/v1/contacts/"+contactID+"/merges", map[string]any{"contact_id": undoDuplicateID})
	noteID := create(t, api, adminToken, "/api/v1/conversations/"+conversationID+"/messages", map[string]any{
		"kind": "note", "body": "Contract note",
	})
	attachmentID := seedAttachment(t, pool, storage, adminToken, api, noteID, "contract.txt", "contract bytes")
	seedImportDetails(t, pool, workspaceID(t, api, adminToken), conversationID, noteID)
	timeEntryID := logTime(t, api, adminToken, conversationID, map[string]any{"minutes": 5}).ID
	fixID := seedContractFix(t, api, pool, adminToken, conversationID)
	github := seedContractGitHub(t, api, fakeGitHub, adminToken)
	updateTagID := create(t, api, adminToken, "/api/v1/tags", map[string]any{"name": "Update contract tag"})
	deleteTagID := create(t, api, adminToken, "/api/v1/tags", map[string]any{"name": "Delete contract tag"})
	updateReplyID := create(t, api, adminToken, "/api/v1/saved-replies", map[string]any{"title": "Update contract reply", "body": "Hello {{customer.name}}"})
	updateReplySeen := seenAt(t, api, adminToken, updateReplyID)
	deleteReplyID := create(t, api, adminToken, "/api/v1/saved-replies", map[string]any{"title": "Delete contract reply", "body": "Bye"})
	deleteReplySeen := seenAt(t, api, adminToken, deleteReplyID)
	trashReplyID := create(t, api, adminToken, "/api/v1/saved-replies", map[string]any{"title": "Trashed contract reply", "body": "Back soon"})
	if response := request(t, api, http.MethodDelete, deletePath(t, api, adminToken, trashReplyID), nil, adminToken, nil); response.Code != http.StatusNoContent {
		t.Fatalf("trash contract reply status=%d body=%s", response.Code, response.Body.String())
	}
	trashReplySeen := undeleteBody(t, api, adminToken, trashReplyID)["updated_at"].(string)
	restoreReplyID := create(t, api, adminToken, "/api/v1/saved-replies", map[string]any{"title": "Restore contract reply", "body": "First"})
	if response := patchReply(t, api, adminToken, restoreReplyID, map[string]any{"body": "Second"}); response.Code != http.StatusOK {
		t.Fatalf("edit contract reply status=%d body=%s", response.Code, response.Body.String())
	}
	restoreReplySeen := seenAt(t, api, adminToken, restoreReplyID)
	kb := seedContractKB(t, api, adminToken)
	kbTemplates := seedContractKBTemplates(t, api, adminToken)
	rules := seedContractRules(t, api, adminToken)
	updateViewID := create(t, api, adminToken, "/api/v1/saved-views", map[string]any{"name": "Update contract view", "scope": "shared", "filters": map[string]any{"status": []string{"open"}}})
	updateViewSeen := viewSeen(t, api, adminToken, updateViewID)
	deleteViewID := create(t, api, adminToken, "/api/v1/saved-views", map[string]any{"name": "Delete contract view", "scope": "personal", "filters": map[string]any{}})
	trashViewID := create(t, api, adminToken, "/api/v1/saved-views", map[string]any{"name": "Trashed contract view", "scope": "shared", "filters": map[string]any{"has_pending_draft": true}})
	if response := request(t, api, http.MethodDelete, "/api/v1/saved-views/"+trashViewID, nil, adminToken, nil); response.Code != http.StatusOK {
		t.Fatalf("trash contract view status=%d body=%s", response.Code, response.Body.String())
	}
	fieldID, fieldSeen, deleteFieldID := seedContractFields(t, api, adminToken, conversationID)
	groupID, groupSeen, deleteGroupID := seedContractGroups(t, api, adminToken, conversationID, agentID(t, api, adminToken))

	inviteID, agentURL := createContractInvite(t, api, adminToken, "agent@contract-all.example.com", "agent")
	waitingInviteID, _ := createContractInvite(t, api, adminToken, "waiting@contract-all.example.com", "agent")
	revocableInviteID, _ := createContractInvite(t, api, adminToken, "revocable@contract-all.example.com", "agent")
	agentRedeem := request(t, api, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, agentURL)}, "", nil)
	var agentSession struct {
		Token string `json:"token"`
	}
	decode(t, agentRedeem, &agentSession)

	extraURL, err := service.Pair(context.Background(), "contract-all", "admin@contract-all.example.com")
	if err != nil {
		t.Fatal(err)
	}
	extraRedeem := request(t, api, http.MethodPost, "/api/v1/auth/redeem", map[string]any{
		"token": linkToken(t, extraURL), "label": "Contract revoke target",
	}, "", nil)
	var extraSession struct {
		Token string `json:"token"`
	}
	decode(t, extraRedeem, &extraSession)
	sessionID := findSessionID(t, api, adminToken, "Contract revoke target")

	redeemURL, err := service.Pair(context.Background(), "contract-all", "admin@contract-all.example.com")
	if err != nil {
		t.Fatal(err)
	}
	logoutURL, err := service.Pair(context.Background(), "contract-all", "admin@contract-all.example.com")
	if err != nil {
		t.Fatal(err)
	}
	logoutRedeem := request(t, api, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, logoutURL)}, "", nil)
	var logout struct {
		Token string `json:"token"`
	}
	decode(t, logoutRedeem, &logout)

	api, inboundSecret, failedReplyID := withFailedEmailReply(t, api, pool, adminToken, conversationID)
	mailImagePath := seedMailImage(t, api, pool, adminToken, conversationID, imageHost.URL+"/contract.png")
	record := domainState(t, api, adminToken).Channel
	dns.set(record.DNSRecordName, record.DNSRecordValue)
	deleteChannelToken := createSession(t, api, service, "Contract Disconnect", "admin@contract-disconnect.example.com")
	_ = connectEmail(t, api, deleteChannelToken, "support@contract-disconnect.example.com")

	// A workspace with a paid subscription, so the portal has a Polar customer to open.
	portalToken := createSession(t, api, service, "Contract Billing", "admin@contract-billing.example.com")
	subscription := activeTeam(workspaceID(t, api, portalToken), "sub_contract", time.Now())
	if response := serve(api, signedWebhookRequest("msg_contract_seed", subscription.event("subscription.active"))); response.Code != http.StatusOK {
		t.Fatalf("seed subscription webhook status=%d body=%s", response.Code, response.Body.String())
	}

	if response := request(t, api, http.MethodPut, "/api/v1/channels/web-form", map[string]any{"enabled": true, "allowed_origins": []string{}}, adminToken, nil); response.Code != http.StatusOK {
		t.Fatalf("enable web form status=%d body=%s", response.Code, response.Body.String())
	}
	channelIDs := map[string]string{}
	var channelList struct {
		Items []struct{ ID, Type string } `json:"items"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/channels", nil, adminToken, nil), &channelList)
	for _, item := range channelList.Items {
		if channelIDs[item.Type] == "" {
			channelIDs[item.Type] = item.ID
		}
	}
	// A second mailbox on the same domain, for the routes of one email channel of several.
	var billing struct {
		ID string `json:"id"`
	}
	decode(t, request(t, api, http.MethodPost, "/api/v1/channels", map[string]any{"type": "email", "name": "Billing",
		"config": map[string]any{"support_address": "billing@contract-all.example.com"}}, adminToken, nil), &billing)
	if billing.ID == "" {
		t.Fatal("add a second email channel")
	}

	agentID := memberIDByEmail(t, api, adminToken, "agent@contract-all.example.com")
	kbReviews := seedContractKBReviews(t, api, adminToken, agentSession.Token, kb.collectionID)
	requestToken := issueToken(t, api, adminToken, "Contract requester", "read").Token
	// Agent requests are gone; the two decision routes answer 410 to a workspace session.
	approveRequestID, rejectRequestID, cancelRequestID := "00000000-0000-4000-8000-0000000000a1", "00000000-0000-4000-8000-0000000000a2", ""
	// Roles: one to read, change and give, one nothing uses (deleted by the cases), one deleted (restored).
	roleID := create(t, api, adminToken, "/api/v1/roles", map[string]any{"name": "Contract editors", "description": "Edits articles", "permissions": []string{"kb_articles:read", "kb_articles:update"}})
	spareRoleID := create(t, api, adminToken, "/api/v1/roles", map[string]any{"name": "Contract spare", "permissions": []string{}})
	deletedRoleID := create(t, api, adminToken, "/api/v1/roles", map[string]any{"name": "Contract old", "permissions": []string{"tags:read"}})
	if response := request(t, api, http.MethodDelete, "/api/v1/roles/"+deletedRoleID, nil, adminToken, nil); response.Code != http.StatusNoContent {
		t.Fatalf("delete a role: %d %s", response.Code, response.Body.String())
	}
	// A teammate writing and an agent token have the conversation open, so the presence answers and the
	// activity poll carry viewers of both kinds.
	for _, viewer := range []string{agentSession.Token, requestToken} {
		body := map[string]any{"client_id": "contract-viewer", "writing": viewer == agentSession.Token}
		if response := request(t, api, http.MethodPut, "/api/v1/conversations/"+conversationID+"/presence", body, viewer, nil); response.Code != http.StatusOK {
			t.Fatalf("announce presence status=%d body=%s", response.Code, response.Body.String())
		}
	}
	imports := seedImportJobs(t, pool, workspaceID(t, api, adminToken))
	trialOfferToken := seedTrialOffer(t, pool, workspaceID(t, api, adminToken))
	trialAcceptToken := seedTrialOffer(t, pool, workspaceID(t, api, adminToken))
	aiProviderID := create(t, api, adminToken, "/api/v1/ai/providers", map[string]any{"kind": "anthropic", "label": "Contract key", "api_key": "sk-contract-0001", "models": []string{"claude-sonnet-5-5", "claude-haiku-5-5"}})
	// Reply drafts run on a provider of their own, which the provider cases leave alone.
	draftsProvider := create(t, api, adminToken, "/api/v1/ai/providers", map[string]any{"kind": "anthropic", "label": "Contract drafts", "api_key": "sk-contract-0004", "models": []string{"claude-sonnet-5-5"}})
	if response := request(t, api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": draftsProvider, "enabled": true}, adminToken, nil); response.Code != http.StatusOK {
		t.Fatalf("turn reply drafts on: %d %s", response.Code, response.Body.String())
	}
	queued := request(t, api, http.MethodPost, "/api/v1/conversations/"+conversationID+"/ai-drafts", map[string]any{"prompt": "Contract draft"}, adminToken, nil)
	var draft struct {
		ID string `json:"id"`
	}
	decode(t, queued, &draft)
	if queued.Code != http.StatusAccepted || draft.ID == "" {
		t.Fatalf("ask for an AI draft: %d %s", queued.Code, queued.Body.String())
	}
	aiDraftID := draft.ID
	lookups := lookuptest.New(t, nil)
	lookups.Add(lookuptest.Tool{Name: "get_subscription", ReadOnly: true})
	lookupServerID := create(t, api, adminToken, "/api/v1/ai/lookup-servers", map[string]any{"label": "Contract billing", "url": lookups.URL(), "auth_kind": "bearer", "credential": "lk-contract-0001"})
	if _, err := pool.Exec(context.Background(), `INSERT INTO ai_lookup_calls(workspace_id,draft_id,server_id,server_label,tool,any_customer,sent,automatic,status,started_at,finished_at,latency_ms)
		SELECT d.workspace_id,d.id,$2,'Contract billing','get_subscription',false,true,false,'ok',now(),now(),3 FROM ai_drafts d WHERE d.id=$1`, aiDraftID, lookupServerID); err != nil {
		t.Fatal(err)
	}
	procedures := seedContractProcedures(t, api, adminToken)
	if err := pool.QueryRow(context.Background(), `INSERT INTO ai_procedure_runs(workspace_id,state,trigger,conversations)
		VALUES($1,'cancelled','manual',30) RETURNING id::text`, workspaceID(t, api, adminToken)).Scan(&procedures.suggestionRunID); err != nil {
		t.Fatal(err)
	}
	aiChatID := seedChatSession(t, pool, workspaceID(t, api, adminToken), conversationID)
	backtestID, backtestDeleteID := seedBacktests(t, pool, workspaceID(t, api, adminToken), conversationID)
	if response := request(t, api, http.MethodPut, "/api/v1/ai/slots/triage", map[string]any{"source": "provider", "provider_id": draftsProvider, "enabled": true}, adminToken, nil); response.Code != http.StatusOK {
		t.Fatalf("turn triage on: %d %s", response.Code, response.Body.String())
	}
	readyTriage := func(conversation string) string {
		var id string
		if err := pool.QueryRow(context.Background(), `INSERT INTO ai_triage_suggestions(workspace_id,conversation_id,status,priority,reason,model,ready_at)
			SELECT workspace_id,id,'ready','high','Printer down','claude-haiku-5-5',now() FROM conversations WHERE id=$1 RETURNING id::text`, conversation).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	aiTriageID := readyTriage(conversationID)
	otherTriageConversation := create(t, api, adminToken, "/api/v1/conversations", map[string]any{"contact_id": contactID, "subject": "Triage contract"})
	aiTriageOtherID := readyTriage(otherTriageConversation)
	// One AI applied by itself (the priority), on a conversation of its own: the undo case takes it back.
	autoTriageConversation := create(t, api, adminToken, "/api/v1/conversations", map[string]any{"contact_id": contactID, "subject": "AI applied"})
	var aiTriageAutoID string
	if err := pool.QueryRow(context.Background(), `WITH c AS (UPDATE conversations SET priority='urgent' WHERE id=$1 RETURNING workspace_id,id)
		INSERT INTO ai_triage_suggestions(workspace_id,conversation_id,status,automatic,priority,reason,base,ready_at,applied,auto_applied,auto_applied_at,outcome,decided_at)
		SELECT workspace_id,id,'ready',true,'urgent','Printer down','{"priority":"normal","assignee_agent_id":null}',now(),
			'{"tag_ids":[],"priority":"urgent","assignee_agent_id":null}','{"tag_ids":[],"priority":"urgent","assignee_agent_id":null}',now(),'auto_applied',now() FROM c
		RETURNING id::text`, autoTriageConversation).Scan(&aiTriageAutoID); err != nil {
		t.Fatal(err)
	}
	newTriageConversation := create(t, api, adminToken, "/api/v1/conversations", map[string]any{"contact_id": contactID, "subject": "Triage asked for"})
	var intakeCardID string
	if err := pool.QueryRow(context.Background(), `INSERT INTO intake_gatherings(workspace_id,channel_id,scope,lane_key,state,review_reason,rules_action,rules_rule,opened_at,closed_at)
		SELECT workspace_id,id,'group','thread:contract','review','no_command','review','review_hold',now(),now() FROM channels WHERE id=$1 RETURNING id::text`,
		channelIDs["web_form"]).Scan(&intakeCardID); err != nil {
		t.Fatal(err)
	}
	oauthClientID := registerContractOAuthClient(t, api)
	return contractFixture{procedures: procedures, lookupURL: lookups.URL(), lookupServerID: lookupServerID, trialOfferToken: trialOfferToken, trialAcceptToken: trialAcceptToken, oauthClientID: oauthClientID, intakeCardID: intakeCardID, operatorRequestID: operatorRequestID, operatorCancelID: operatorCancelID, operatorLink: operatorLink, operatorToken: operatorToken, operatorLogoutToken: operatorLogoutToken, operatorCookie: operatorCookie, github: github, fixID: fixID, webFormChannelID: channelIDs["web_form"], emailChannelID: channelIDs["email"], secondEmailChannelID: billing.ID, aiTriageAutoID: aiTriageAutoID, aiTriageAutoConversation: autoTriageConversation, aiDraftID: aiDraftID, aiChatID: aiChatID, backtestID: backtestID, backtestDeleteID: backtestDeleteID, aiTriageID: aiTriageID, aiTriageOtherID: aiTriageOtherID, aiTriageOtherConversation: otherTriageConversation, aiTriageNewConversation: newTriageConversation, aiDraftsProviderID: draftsProvider, aiProviderID: aiProviderID, imports: imports, requestToken: requestToken, approveRequestID: approveRequestID, rejectRequestID: rejectRequestID, cancelRequestID: cancelRequestID, roleID: roleID, spareRoleID: spareRoleID, deletedRoleID: deletedRoleID, agentID: agentID, api: api, portalToken: portalToken, webhookBody: string(subscription.event("subscription.updated")), inboundSecret: inboundSecret, failedReplyID: failedReplyID, noteID: noteID, deleteChannelToken: deleteChannelToken, adminToken: adminToken, agentToken: agentSession.Token,
		contactID: contactID, conversationID: conversationID, mergeDuplicateID: mergeDuplicateID, undoMergeID: undoMergeID, timeEntryID: timeEntryID, inviteID: inviteID, waitingInviteID: waitingInviteID, revocableInviteID: revocableInviteID, sessionID: sessionID,
		updateTagID: updateTagID, deleteTagID: deleteTagID, updateReplyID: updateReplyID, updateReplySeen: updateReplySeen, deleteReplyID: deleteReplyID, trashReplyID: trashReplyID, restoreReplyID: restoreReplyID, restoreReplySeen: restoreReplySeen, deleteReplySeen: deleteReplySeen, trashReplySeen: trashReplySeen, updateViewID: updateViewID, updateViewSeen: updateViewSeen, deleteViewID: deleteViewID, trashViewID: trashViewID, fieldID: fieldID, fieldSeen: fieldSeen, deleteFieldID: deleteFieldID, deleteGroupID: deleteGroupID, groupSeen: groupSeen, groupID: groupID, attachmentID: attachmentID, mailImagePath: mailImagePath, remoteImageURL: imageHost.URL + "/pasted.png", redeemToken: linkToken(t, redeemURL), usedInviteToken: linkToken(t, agentURL), logoutToken: logout.Token, kb: kb, kbTemplates: kbTemplates, kbReviews: kbReviews, rules: rules, webhooks: seedContractWebhooks(t, api, adminToken)}
}

// seedContractFields adds a required field that stays empty on the conversation, a dropdown with a
// value there, and a field nothing ever used.
func seedContractFields(t *testing.T, api http.Handler, admin, conversationID string) (fieldID, fieldSeen, deleteFieldID string) {
	t.Helper()
	add := func(input map[string]any) (string, string) {
		response := request(t, api, http.MethodPost, "/api/v1/conversation-fields", input, admin, nil)
		var field struct {
			ID        string `json:"id"`
			UpdatedAt string `json:"updated_at"`
		}
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &field) != nil {
			t.Fatalf("contract field status=%d body=%s", response.Code, response.Body.String())
		}
		return field.ID, field.UpdatedAt
	}
	add(map[string]any{"name": "Contract order number", "type": "text", "required_on_close": true})
	fieldID, fieldSeen = add(map[string]any{"name": "Contract plan", "type": "dropdown", "options": []string{"Free", "Paid"}})
	deleteFieldID, _ = add(map[string]any{"name": "Contract unused", "type": "number"})
	if response := request(t, api, http.MethodPatch, "/api/v1/conversations/"+conversationID, map[string]any{"fields": []map[string]any{{"id": fieldID, "value": "Paid"}}}, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("contract field value status=%d body=%s", response.Code, response.Body.String())
	}
	return fieldID, fieldSeen, deleteFieldID
}

// seedContractGroups adds a group with a member and the conversation in it, and a group nothing ever
// used.
func seedContractGroups(t *testing.T, api http.Handler, admin, conversationID, member string) (groupID, groupSeen, deleteGroupID string) {
	t.Helper()
	add := func(input map[string]any) (string, string) {
		response := request(t, api, http.MethodPost, "/api/v1/groups", input, admin, nil)
		var group struct {
			ID        string `json:"id"`
			UpdatedAt string `json:"updated_at"`
		}
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &group) != nil {
			t.Fatalf("contract group status=%d body=%s", response.Code, response.Body.String())
		}
		return group.ID, group.UpdatedAt
	}
	groupID, groupSeen = add(map[string]any{"name": "Contract billing", "agent_ids": []string{member}})
	deleteGroupID, _ = add(map[string]any{"name": "Contract unused group"})
	if response := request(t, api, http.MethodPatch, "/api/v1/conversations/"+conversationID, map[string]any{"group_id": groupID}, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("contract group move status=%d body=%s", response.Code, response.Body.String())
	}
	return groupID, groupSeen, deleteGroupID
}

// seedMailImage gives the conversation's incoming message HTML with one remote image and returns the
// proxy path the timeline offers for it.
func seedMailImage(t *testing.T, api http.Handler, pool *pgxpool.Pool, admin, conversationID, imageURL string) string {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `UPDATE messages SET body_html=$2 WHERE conversation_id=$1 AND kind='incoming'`, conversationID, `<p>Hi <img src="`+imageURL+`"></p>`); err != nil {
		t.Fatal(err)
	}
	for _, item := range storedMessages(t, api, admin, conversationID) {
		if item.BodyHTML != nil {
			if match := proxySrc.FindStringSubmatch(*item.BodyHTML); match != nil {
				return html.UnescapeString(match[1])
			}
		}
	}
	t.Fatal("the timeline offers no proxy path")
	return ""
}

func createContractInvite(t *testing.T, api http.Handler, token, email, role string) (string, string) {
	t.Helper()
	name := map[string]string{"agent": "Agent", "admin": "Admin"}[role]
	response := request(t, api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": email, "roles": []string{name}}, token, nil)
	var created struct {
		Invite struct {
			ID string `json:"id"`
		} `json:"invite"`
		URL string `json:"url"`
	}
	decode(t, response, &created)
	return created.Invite.ID, created.URL
}

func findSessionID(t *testing.T, api http.Handler, token, label string) string {
	t.Helper()
	response := request(t, api, http.MethodGet, "/api/v1/auth/sessions", nil, token, nil)
	var list struct {
		Items []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"items"`
	}
	decode(t, response, &list)
	for _, session := range list.Items {
		if session.Label == label {
			return session.ID
		}
	}
	t.Fatalf("session %q not found", label)
	return ""
}

// withFailedEmailReply connects the email channel and leaves one reply whose delivery failed, so retry has a target.
func withFailedEmailReply(t *testing.T, api http.Handler, pool *pgxpool.Pool, admin, conversationID string) (http.Handler, string, string) {
	t.Helper()
	secret := connectEmail(t, api, admin, "support@contract-all.example.com")
	// The workspace is on a trial, which replies only to customers who wrote first.
	if _, err := pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,email_meta)
		SELECT workspace_id,id,'incoming','Customer question','{"from":"contact@contract-all.example.com","authentication":"pass","via":"platform"}' FROM conversations WHERE id=$1`, conversationID); err != nil {
		t.Fatal(err)
	}
	replyID := create(t, api, admin, "/api/v1/conversations/"+conversationID+"/messages", map[string]any{"kind": "outgoing", "body": "Contract reply"})
	if _, err := pool.Exec(context.Background(), `UPDATE channel_outbox SET status='failed', last_error='550 mailbox unavailable' WHERE message_id=$1`, replyID); err != nil {
		t.Fatal(err)
	}
	return api, secret, replyID
}

func memberIDByEmail(t *testing.T, api http.Handler, token, email string) string {
	t.Helper()
	var body struct {
		Items []teamMemberView `json:"items"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/agents", nil, token, nil), &body)
	for _, item := range body.Items {
		if item.Email == email {
			return item.ID
		}
	}
	t.Fatalf("no agent %s", email)
	return ""
}

// seedBacktests writes two finished backtests, the first with one scored row of the conversation.
func seedBacktests(t *testing.T, pool *pgxpool.Pool, workspaceID, conversationID string) (string, string) {
	t.Helper()
	ids := make([]string, 2)
	for i := range ids {
		if err := pool.QueryRow(context.Background(), `INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,
				draft_source,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,started_at,finished_at)
			VALUES($1,'finished','manual','as_of_reply',200,1,1,1,'server','Contract AI','claude-haiku-5-5','low','server','Contract AI','claude-haiku-5-5','grade-1',
				now(),now())
			RETURNING id::text`, workspaceID).Scan(&ids[i]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,
			draft_text,score,cause,reason,similarity,has_missing_info)
		SELECT $1,$2,$3,1,m.id,m.created_at,'scored','Try tray two.','partly','needed_lookup','The agent looked up the order.',0.4,false
		FROM messages m WHERE m.workspace_id=$1 AND m.conversation_id=$3 ORDER BY m.created_at LIMIT 1`, workspaceID, ids[0], conversationID); err != nil {
		t.Fatal(err)
	}
	// The first run sorted the conversation too, with a type of the team's and the model's guess.
	if _, err := pool.Exec(context.Background(), `UPDATE ai_backtest_runs SET sort_size=1,sort_considered=1,sort_marked_spam=0,sort_types='{Billing}' WHERE id=$1`,
		ids[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO ai_backtest_sorted(workspace_id,run_id,conversation_id,position,state,automated,need,type_expected,
			type_guess,reason,sorted_at)
		VALUES($1,$2,$3,1,'sorted',false,'lookup','Billing','Billing','The customer asks where the order is.',now())`, workspaceID, ids[0], conversationID); err != nil {
		t.Fatal(err)
	}
	return ids[0], ids[1]
}

// seedChatSession adds a help chat channel and one handed-off chat of the workspace with every field
// the contract allows filled.
func seedChatSession(t *testing.T, pool *pgxpool.Pool, workspaceID, conversationID string) string {
	t.Helper()
	var chatID string
	err := pool.QueryRow(context.Background(), `WITH c AS (INSERT INTO channels(workspace_id,type,name) VALUES($1,'help_chat','Contract chat') RETURNING id),
			s AS (INSERT INTO ai_chat_sessions(workspace_id,channel_id,token_hash,surface,status,conversation_id,history_cut_at)
				SELECT $1,c.id,sha256('contract-chat'::bytea),'widget','handed_off',$2,now() FROM c RETURNING id),
			t AS (INSERT INTO ai_chat_turns(workspace_id,session_id,seq,question,answer,status,model,ttft_ms,finished_at)
				SELECT $1,s.id,1,'Where is my order?','It ships in 2 days [#1].','answered','claude-haiku-5-5',900,now() FROM s RETURNING id),
			o AS (INSERT INTO ai_chat_sources(workspace_id,turn_id,ordinal,article_number,article_version,title,folder) SELECT $1,t.id,1,1,1,'Shipping','Orders' FROM t),
			f AS (INSERT INTO ai_chat_feedback(workspace_id,turn_id,rating) SELECT $1,t.id,'helpful' FROM t)
		SELECT id::text FROM s`, workspaceID, conversationID).Scan(&chatID)
	if err != nil {
		t.Fatal(err)
	}
	return chatID
}

// contractOperators makes an operator, a link for the redeem case, a browser session and two tokens.
func contractOperators(t *testing.T, api http.Handler, pool *pgxpool.Pool) (link, token, logoutToken, cookie string) {
	t.Helper()
	service := auth.NewOperatorService(database.New(pool), tokenseal.Keys{}, testOrigin+"/operator", nil)
	linkFor := func() string {
		raw, err := service.Pair(context.Background(), "ops@contract.example.com", false, "contract")
		if err != nil {
			t.Fatal(err)
		}
		return raw[strings.Index(raw, "token=")+len("token="):]
	}
	redeemed := request(t, api, http.MethodPost, "/api/v1/operator/auth/redeem", map[string]any{"token": linkFor()}, "", nil)
	for _, made := range redeemed.Result().Cookies() {
		cookie = made.Value
	}
	if cookie == "" {
		t.Fatalf("operator redeem: %d %s", redeemed.Code, redeemed.Body.String())
	}
	makeToken := func(label string) string {
		req := newRequest(t, http.MethodPost, "/api/v1/operator/tokens", map[string]any{"label": label, "permissions": auth.OperatorPermissions}, "", &http.Cookie{Name: "__Host-colliedesk_operator", Value: cookie})
		req.Header.Set("Origin", testOrigin)
		response := serve(api, req)
		var made struct{ Token string }
		decode(t, response, &made)
		return made.Token
	}
	return linkFor(), makeToken("contract reader"), makeToken("contract sign out"), cookie
}

// contractOperatorRequest files an operator request with the token and returns its id.
func contractOperatorRequest(t *testing.T, api http.Handler, token string) string {
	t.Helper()
	var filed struct {
		RequestID string `json:"request_id"`
	}
	decode(t, request(t, api, http.MethodPatch, "/api/v1/operator/config", map[string]any{"base_version": 0, "set": map[string]any{"internal_signup.emails": "@contract.example"}}, token, nil), &filed)
	return filed.RequestID
}

// registerContractOAuthClient registers an AI app whose redirect is on this computer, for the consent routes.
func registerContractOAuthClient(t *testing.T, api http.Handler) string {
	t.Helper()
	response := request(t, api, http.MethodPost, "/oauth/register", map[string]any{"client_name": "Contract app", "redirect_uris": []string{"http://127.0.0.1/callback"}}, "", nil)
	var body struct {
		ClientID string `json:"client_id"`
	}
	decode(t, response, &body)
	return body.ClientID
}

// seedTrialOffer makes an open trial offer for the workspace, as the operator command does, and returns its token.
func seedTrialOffer(t *testing.T, pool *pgxpool.Pool, workspace string) string {
	t.Helper()
	_, token, err := store.New(pool).CreateTrialOffer(context.Background(), workspace, "ops", time.Now(), store.TrialOfferMaxValidity)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// contractRules are arrival rules for the rule routes' cases: one to change, one to delete and one in
// the trash to restore. Their condition matches no fixture mail.
type contractRules struct {
	updateID, updateSeen, deleteID, trashID string
}

func seedContractRules(t *testing.T, api http.Handler, admin string) contractRules {
	t.Helper()
	add := func(name string) (string, string) {
		response := request(t, api, http.MethodPost, "/api/v1/rules", map[string]any{"name": name,
			"conditions": []map[string]any{{"field": "to", "value": "nobody@contract-rules.example"}}, "actions": map[string]any{"priority": "low"}}, admin, nil)
		if response.Code != http.StatusCreated {
			t.Fatalf("contract rule %s: %d %s", name, response.Code, response.Body.String())
		}
		var rule struct {
			ID        string `json:"id"`
			UpdatedAt string `json:"updated_at"`
		}
		decode(t, response, &rule)
		return rule.ID, rule.UpdatedAt
	}
	var rules contractRules
	rules.updateID, rules.updateSeen = add("Update contract rule")
	rules.deleteID, _ = add("Delete contract rule")
	rules.trashID, _ = add("Trashed contract rule")
	if response := request(t, api, http.MethodDelete, "/api/v1/rules/"+rules.trashID, nil, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("trash contract rule: %d %s", response.Code, response.Body.String())
	}
	return rules
}

// contractProcedures are one procedure per case that changes it; id is the one the reads open.
type contractProcedures struct {
	id, updateID, updateSeen, deleteID, deleteSeen, trashID, trashSeen, restoreID, restoreSeen string
	// suggestionRunID is a stopped run of suggestions: stopping it again answers it, and leaves the
	// workspace free for the case that starts one.
	suggestionRunID string
}

func seedContractProcedures(t *testing.T, api http.Handler, admin string) contractProcedures {
	t.Helper()
	write := func(name string) (string, string) {
		response := request(t, api, http.MethodPost, "/api/v1/ai/procedures", procedureBody(name), admin, nil)
		wantResponse(t, response, http.StatusCreated, "")
		var p struct {
			ID        string `json:"id"`
			UpdatedAt string `json:"updated_at"`
		}
		decode(t, response, &p)
		return p.ID, p.UpdatedAt
	}
	var out contractProcedures
	out.id, _ = write("Contract refunds")
	out.updateID, out.updateSeen = write("Contract update")
	out.deleteID, out.deleteSeen = write("Contract delete")
	out.restoreID, out.restoreSeen = write("Contract version")
	trashID, seen := write("Contract trashed")
	wantResponse(t, request(t, api, http.MethodDelete, "/api/v1/ai/procedures/"+trashID+"?updated_at="+url.QueryEscape(seen), nil, admin, nil), http.StatusNoContent, "")
	response := request(t, api, http.MethodGet, "/api/v1/ai/procedures/"+trashID, nil, admin, nil)
	var trashed struct {
		UpdatedAt string `json:"updated_at"`
	}
	decode(t, response, &trashed)
	out.trashID, out.trashSeen = trashID, trashed.UpdatedAt
	return out
}

// contractWebhooks are webhooks for their routes' cases: one with a failed test in its log to read,
// change, test and send again, and one to delete. Their address answers nothing.
type contractWebhooks struct{ id, seen, deleteID string }

func seedContractWebhooks(t *testing.T, api http.Handler, admin string) contractWebhooks {
	t.Helper()
	const address = "http://127.0.0.1:1/contract"
	kept, gone := makeWebhook(t, api, admin, address), makeWebhook(t, api, admin, address)
	if response := request(t, api, http.MethodPost, "/api/v1/webhooks/"+kept.Webhook.ID+"/test", nil, admin, nil); response.Code != http.StatusCreated {
		t.Fatalf("contract webhook test: %d %s", response.Code, response.Body.String())
	}
	return contractWebhooks{id: kept.Webhook.ID, seen: kept.Webhook.UpdatedAt.Format(time.RFC3339Nano), deleteID: gone.Webhook.ID}
}
