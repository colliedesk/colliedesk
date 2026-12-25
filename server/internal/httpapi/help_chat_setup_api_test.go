package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
	"github.com/jackc/pgx/v5/pgxpool"
)

// goLiveDesk is a workspace as it is before its help chat goes live: a published article, the help center
// still off (as every new workspace has it), no help chat channel and AI chat off, on a server whose
// own AI (the recording fake) offers a chat model.
type goLiveDesk struct {
	api     http.Handler
	service *auth.Service
	pool    *pgxpool.Pool
	fake    *aiprovider.Fake
	admin   string
	ws      string
	slug    string
	article kbArticleView
}

func newGoLiveDesk(t *testing.T, name string, mutate func(*httpapi.Config)) goLiveDesk {
	t.Helper()
	fake := &aiprovider.Fake{FakeKind: aiprovider.KindAnthropic}
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) {
		config.AI = fakeAIConfig(fake)
		config.AI.Server = chatServerProvider()
		if mutate != nil {
			mutate(config)
		}
	})
	return newGoLiveDeskOn(t, api, service, pool, fake, name, "Shipping times")
}

func newGoLiveDeskOn(t *testing.T, api http.Handler, service *auth.Service, pool *pgxpool.Pool, fake *aiprovider.Fake, name, title string) goLiveDesk {
	t.Helper()
	d := goLiveDesk{api: api, service: service, pool: pool, fake: fake}
	d.admin = createSession(t, api, service, name, "admin@"+strings.ToLower(strings.ReplaceAll(name, " ", "-"))+".example.com")
	d.ws, d.slug = workspaceID(t, api, d.admin), workspaceSlug(t, api, d.admin)
	if title != "" {
		collection := kbCollection(t, api, d.admin, map[string]any{"name": "Orders"})
		d.article = kbArticle(t, api, d.admin, map[string]any{"collection_id": collection.ID, "title": title, "status": "published", "body_md": "Orders ship in 2 days."})
		if _, err := store.New(pool).BuildAIRetrieval(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

type helpChatSetupView struct {
	Live    bool `json:"live"`
	Channel *struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
		Config  struct {
			Greeting    string   `json:"greeting"`
			Suggestions []string `json:"suggestions"`
			Live        bool     `json:"live"`
		} `json:"config"`
	} `json:"channel"`
	Channels []struct {
		ID             string `json:"id"`
		Name           string `json:"name"`
		HelpCenterName string `json:"help_center_name"`
	} `json:"channels"`
	HelpCenter struct {
		ID        string   `json:"id"`
		Name      string   `json:"name"`
		Enabled   bool     `json:"enabled"`
		URL       string   `json:"url"`
		Languages []string `json:"languages"`
	} `json:"help_center"`
	Articles int `json:"articles"`
	AI       struct {
		Active bool    `json:"active"`
		Source string  `json:"source"`
		Label  *string `json:"label"`
		Model  *string `json:"model"`
	} `json:"ai"`
	Defaults struct {
		Greeting    string   `json:"greeting"`
		Suggestions []string `json:"suggestions"`
	} `json:"defaults"`
	Blockers []struct {
		Code    string  `json:"code"`
		Message string  `json:"message"`
		Fix     *string `json:"fix"`
	} `json:"blockers"`
}

type helpChatChangedView struct {
	ChannelCreated      bool `json:"channel_created"`
	ChannelTurnedOn     bool `json:"channel_turned_on"`
	ChannelTurnedOff    bool `json:"channel_turned_off"`
	AIChatTurnedOn      bool `json:"ai_chat_turned_on"`
	AIChatTurnedOff     bool `json:"ai_chat_turned_off"`
	HelpCenterTurnedOn  bool `json:"help_center_turned_on"`
	HelpCenterTurnedOff bool `json:"help_center_turned_off"`
}

type helpChatLiveView struct {
	Setup   helpChatSetupView   `json:"setup"`
	Changed helpChatChangedView `json:"changed"`
}

func (d goLiveDesk) setup(t *testing.T, query string) helpChatSetupView {
	t.Helper()
	var setup helpChatSetupView
	kbCall(t, d.api, http.MethodGet, "/api/v1/help-chat"+query, nil, d.admin, http.StatusOK, &setup)
	return setup
}

func (d goLiveDesk) live(t *testing.T, body map[string]any, token string) helpChatLiveView {
	t.Helper()
	var result helpChatLiveView
	kbCall(t, d.api, http.MethodPut, "/api/v1/help-chat/live", body, token, http.StatusOK, &result)
	return result
}

// chatPage is the status of the help center's chat page, as a customer opens it.
func (d goLiveDesk) chatPage(t *testing.T) int {
	t.Helper()
	req := newRequest(t, http.MethodGet, "/help/"+d.slug+"/chat", nil, "", nil)
	req.Host = testOriginHost
	return serve(helpCenterSite(d.api), req).Code
}

func (d goLiveDesk) state(t *testing.T) (channels, enabledChannels int, chatOn, helpCenterOn bool) {
	t.Helper()
	if err := d.pool.QueryRow(context.Background(), `SELECT
			(SELECT count(*) FROM channels WHERE workspace_id=$1 AND type='help_chat' AND deleted_at IS NULL),
			(SELECT count(*) FROM channels WHERE workspace_id=$1 AND type='help_chat' AND deleted_at IS NULL AND enabled),
			COALESCE((SELECT enabled FROM ai_slots WHERE workspace_id=$1 AND slot='chat'),false),
			COALESCE((SELECT enabled FROM help_centers WHERE workspace_id=$1 AND primary_help_center),false)`, d.ws).
		Scan(&channels, &enabledChannels, &chatOn, &helpCenterOn); err != nil {
		t.Fatal(err)
	}
	return channels, enabledChannels, chatOn, helpCenterOn
}

// One call makes the help chat live on a new workspace: it adds the channel with a greeting and
// suggested questions written from the articles, turns AI chat on with the server's AI (recording the
// person's consent and the change, as the AI settings do) and publishes the help center, and the
// customer's chat page opens. Called again it changes nothing; live false pauses only the channel.
func TestOneCallMakesTheHelpChatLive(t *testing.T) {
	d := newGoLiveDesk(t, "Live Alpha", nil)
	before := d.setup(t, "")
	if before.Live || before.Channel != nil || before.HelpCenter.Enabled || before.Articles != 1 || before.AI.Active || before.AI.Source != ai.SourceServer ||
		before.AI.Label == nil || *before.AI.Label != "Colliedesk AI" || len(before.Blockers) != 0 || len(before.Defaults.Suggestions) != 1 ||
		before.Defaults.Suggestions[0] != "Shipping times" || !strings.Contains(before.Defaults.Greeting, "Ask a question") || before.HelpCenter.URL == "" ||
		len(before.HelpCenter.Languages) != 1 || before.HelpCenter.Languages[0] != "en" {
		t.Fatalf("before = %+v", before)
	}
	if code := d.chatPage(t); code != http.StatusNotFound {
		t.Fatalf("chat page before = %d", code)
	}

	result := d.live(t, map[string]any{"live": true}, d.admin)
	changed := result.Changed
	if !changed.ChannelCreated || !changed.ChannelTurnedOn || !changed.AIChatTurnedOn || !changed.HelpCenterTurnedOn || changed.ChannelTurnedOff {
		t.Fatalf("changed = %+v", changed)
	}
	after := result.Setup
	if !after.Live || after.Channel == nil || !after.Channel.Enabled || after.Channel.Config.Greeting != before.Defaults.Greeting ||
		len(after.Channel.Config.Suggestions) != 1 || after.Channel.Config.Suggestions[0] != "Shipping times" || !after.AI.Active || !after.HelpCenter.Enabled ||
		len(after.Channels) != 1 || after.Channels[0].ID != after.Channel.ID {
		t.Fatalf("after = %+v", after)
	}
	if code := d.chatPage(t); code != http.StatusOK {
		t.Fatalf("chat page live = %d", code)
	}
	// What a person's switch records: consent, the AI history and the channel's.
	var consented, events, added int
	if err := d.pool.QueryRow(context.Background(), `SELECT
			(SELECT count(*) FROM ai_slots s JOIN agents a ON a.workspace_id=s.workspace_id AND a.id=s.consented_by WHERE s.workspace_id=$1 AND s.slot='chat' AND s.uses_server),
			(SELECT count(*) FROM ai_settings_events WHERE workspace_id=$1 AND kind='slot_changed' AND slot='chat' AND actor_agent_id IS NOT NULL),
			(SELECT count(*) FROM channel_events WHERE workspace_id=$1 AND kind='added' AND actor_agent_id IS NOT NULL)`, d.ws).
		Scan(&consented, &events, &added); err != nil || consented != 1 || events != 1 || added != 1 {
		t.Fatalf("consent=%d events=%d added=%d %v", consented, events, added, err)
	}

	again := d.live(t, map[string]any{"live": true}, d.admin)
	if again.Changed != (helpChatChangedView{}) || !again.Setup.Live {
		t.Fatalf("again = %+v", again.Changed)
	}

	paused := d.live(t, map[string]any{"live": false}, d.admin)
	if paused.Changed != (helpChatChangedView{ChannelTurnedOff: true}) || paused.Setup.Live {
		t.Fatalf("paused = %+v", paused.Changed)
	}
	if channels, on, chatOn, helpCenterOn := d.state(t); channels != 1 || on != 0 || !chatOn || !helpCenterOn {
		t.Fatalf("after pause: channels=%d on=%d chat=%v help center=%v", channels, on, chatOn, helpCenterOn)
	}
	if code := d.chatPage(t); code != http.StatusNotFound {
		t.Fatalf("chat page paused = %d", code)
	}
	// On again: only the channel.
	if back := d.live(t, map[string]any{"live": true}, d.admin); back.Changed != (helpChatChangedView{ChannelTurnedOn: true}) {
		t.Fatalf("back = %+v", back.Changed)
	}
}

// Undo right after going live sends back what it changed: AI chat and the help center go back off, the
// channel stays, off, with its greeting.
func TestUndoPutsBackWhatGoingLiveChanged(t *testing.T) {
	d := newGoLiveDesk(t, "Live Bravo", nil)
	went := d.live(t, map[string]any{"live": true}, d.admin)
	undone := d.live(t, map[string]any{"live": false, "channel_id": went.Setup.Channel.ID,
		"restore": map[string]any{"channel_created": went.Changed.ChannelCreated, "ai_chat_turned_on": went.Changed.AIChatTurnedOn,
			"help_center_turned_on": went.Changed.HelpCenterTurnedOn}}, d.admin)
	if undone.Changed != (helpChatChangedView{ChannelTurnedOff: true, AIChatTurnedOff: true, HelpCenterTurnedOff: true}) {
		t.Fatalf("undone = %+v", undone.Changed)
	}
	if channels, on, chatOn, helpCenterOn := d.state(t); channels != 1 || on != 0 || chatOn || helpCenterOn {
		t.Fatalf("after undo: channels=%d on=%d chat=%v help center=%v", channels, on, chatOn, helpCenterOn)
	}
	setup := undone.Setup
	if setup.Live || setup.Channel == nil || setup.Channel.Config.Greeting == "" || setup.HelpCenter.Enabled || setup.AI.Active || setup.AI.Source != ai.SourceServer {
		t.Fatalf("after undo = %+v", setup)
	}
	// A help center that was on before stays on through an undo that did not turn it on.
	d2 := newGoLiveDeskOn(t, d.api, d.service, d.pool, d.fake, "Live Bravo Two", "Returns")
	enableHelpCenter(t, d.api, d2.admin, "Bravo two help", true)
	went = d2.live(t, map[string]any{"live": true}, d2.admin)
	if went.Changed.HelpCenterTurnedOn {
		t.Fatal("an open help center was turned on again")
	}
	d2.live(t, map[string]any{"live": false, "restore": map[string]any{"ai_chat_turned_on": true, "help_center_turned_on": false}}, d2.admin)
	if _, _, chatOn, helpCenterOn := d2.state(t); chatOn || !helpCenterOn {
		t.Fatalf("after undo: chat=%v help center=%v", chatOn, helpCenterOn)
	}
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": true, "restore": map[string]any{"ai_chat_turned_on": true}}, d.admin, nil),
		http.StatusBadRequest, "invalid_request")
}

// Two switches at once add one help chat, not two.
func TestTwoGoLivesAtOnceMakeOneChannel(t *testing.T) {
	d := newGoLiveDesk(t, "Live Charlie", nil)
	var wait sync.WaitGroup
	codes := make([]int, 4)
	for index := range codes {
		wait.Add(1)
		go func() {
			defer wait.Done()
			codes[index] = request(t, d.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": true}, d.admin, nil).Code
		}()
	}
	wait.Wait()
	for _, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("codes = %v", codes)
		}
	}
	if channels, on, chatOn, helpCenterOn := d.state(t); channels != 1 || on != 1 || !chatOn || !helpCenterOn {
		t.Fatalf("channels=%d on=%d chat=%v help center=%v", channels, on, chatOn, helpCenterOn)
	}
}

// Neither route reads or changes another workspace: its channel is not found, and its articles, views
// and titles never reach this workspace's count or suggested questions.
func TestHelpChatLiveStaysInItsWorkspace(t *testing.T) {
	a := newGoLiveDesk(t, "Live Delta", nil)
	b := newGoLiveDeskOn(t, a.api, a.service, a.pool, a.fake, "Live Echo", "Echo secret plans")
	bLive := b.live(t, map[string]any{"live": true}, b.admin)
	if _, err := a.pool.Exec(context.Background(), `INSERT INTO kb_article_views(workspace_id,kb_article_id,locale,day,views) VALUES($1,$2,'en',current_date,500)`,
		b.ws, b.article.ID); err != nil {
		t.Fatal(err)
	}
	other := bLive.Setup.Channel.ID
	wantResponse(t, request(t, a.api, http.MethodGet, "/api/v1/help-chat?channel_id="+other, nil, a.admin, nil), http.StatusNotFound, "not_found")
	wantResponse(t, request(t, a.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": false, "channel_id": other}, a.admin, nil), http.StatusNotFound, "not_found")
	wantResponse(t, request(t, a.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": true, "channel_id": other}, a.admin, nil), http.StatusNotFound, "not_found")
	if _, on, chatOn, _ := b.state(t); on != 1 || !chatOn {
		t.Fatal("workspace A changed B's help chat")
	}
	if channels, _, chatOn, helpCenterOn := a.state(t); channels != 0 || chatOn || helpCenterOn {
		t.Fatal("a refused call changed A")
	}
	setup := a.setup(t, "")
	if setup.Articles != 1 || len(setup.Defaults.Suggestions) != 1 || setup.Defaults.Suggestions[0] != "Shipping times" || len(setup.Channels) != 0 || setup.Channel != nil {
		t.Fatalf("A's setup = %+v", setup)
	}
	body := request(t, a.api, http.MethodGet, "/api/v1/help-chat", nil, a.admin, nil).Body.String()
	if strings.Contains(body, "Echo") || strings.Contains(body, other) {
		t.Fatalf("A's setup names B: %s", body)
	}
	wantResponse(t, request(t, a.api, http.MethodGet, "/api/v1/help-chat?channel_id=nope", nil, a.admin, nil), http.StatusBadRequest, "invalid_request")
	// The test chat of A, with B's channel, is not found either.
	wantResponse(t, request(t, a.api, http.MethodPost, "/api/v1/ai/chat/preview", map[string]any{"question": "Plans?", "channel_id": other}, a.admin, nil),
		http.StatusNotFound, "not_found")
}

// Going live needs channels:update, and the permission of each thing it turns on: a token without
// ai_settings:update (AI chat off) or help_center:update (help center off) is refused with the
// permission named and nothing changes; a person who is not an admin is refused too.
func TestGoingLiveNeedsThePermissionOfWhatItTurnsOn(t *testing.T) {
	d := newGoLiveDesk(t, "Live Foxtrot", nil)
	on := map[string]any{"live": true}
	reader := customToken(t, d.api, d.admin, "Reads channels", auth.PermChannelsRead)
	refused(t, d.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": false}, reader, auth.PermChannelsUpdate)
	channelsOnly := customToken(t, d.api, d.admin, "Channels only", auth.PermChannelsRead, auth.PermChannelsUpdate)
	// One refusal names every permission missing, so one new token is enough.
	for _, body := range []map[string]any{on, {"live": false, "restore": map[string]any{"ai_chat_turned_on": true, "help_center_turned_on": true}}} {
		both := request(t, d.api, http.MethodPut, "/api/v1/help-chat/live", body, channelsOnly, nil)
		wantResponse(t, both, http.StatusForbidden, "permission_missing")
		var refusal struct {
			Error struct {
				Missing []string `json:"missing_permissions"`
			} `json:"error"`
		}
		decode(t, both, &refusal)
		slices.Sort(refusal.Error.Missing)
		if !slices.Equal(refusal.Error.Missing, []string{auth.PermAISettingsUpdate, auth.PermHelpCenterUpdate}) {
			t.Fatalf("%v: missing = %v (%s)", body, refusal.Error.Missing, both.Body.String())
		}
	}
	withAI := customToken(t, d.api, d.admin, "Channels and AI", auth.PermChannelsRead, auth.PermChannelsUpdate, auth.PermAISettingsUpdate)
	refused(t, d.api, http.MethodPut, "/api/v1/help-chat/live", on, withAI, auth.PermHelpCenterUpdate)
	agent := agentSession(t, d.api, d.admin, "agent@live-foxtrot.example.com")
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/help-chat/live", on, agent, nil), http.StatusForbidden, "")
	if channels, _, chatOn, helpCenterOn := d.state(t); channels != 0 || chatOn || helpCenterOn {
		t.Fatalf("a refused call changed: channels=%d chat=%v help center=%v", channels, chatOn, helpCenterOn)
	}
	// A member of the team reads the page.
	kbCall(t, d.api, http.MethodGet, "/api/v1/help-chat", nil, agent, http.StatusOK, nil)
	every := customToken(t, d.api, d.admin, "Help chat", auth.PermChannelsRead, auth.PermChannelsUpdate, auth.PermAISettingsUpdate, auth.PermHelpCenterUpdate)
	if result := d.live(t, on, every); !result.Setup.Live {
		t.Fatalf("with every permission = %+v", result)
	}
	// Undo needs the same permissions as what it turns back off.
	refused(t, d.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": false, "restore": map[string]any{"ai_chat_turned_on": true}}, channelsOnly, auth.PermAISettingsUpdate)
	if _, on, _, _ := d.state(t); on != 1 {
		t.Fatal("a refused undo turned the channel off")
	}
	refused(t, d.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": false, "restore": map[string]any{"help_center_turned_on": true}}, withAI, auth.PermHelpCenterUpdate)
	if _, on, chatOn, helpCenterOn := d.state(t); on != 1 || !chatOn || !helpCenterOn {
		t.Fatal("a refused undo turned something off")
	}
	// Once on, the channel alone needs only channels:update.
	if paused := d.live(t, map[string]any{"live": false}, channelsOnly); !paused.Changed.ChannelTurnedOff {
		t.Fatalf("pause = %+v", paused.Changed)
	}
	if back := d.live(t, on, channelsOnly); !back.Changed.ChannelTurnedOn {
		t.Fatalf("back on = %+v", back.Changed)
	}
}

// What keeps the chat from going live is named with what fixes it, and the switch then changes nothing:
// no published article, or no AI (each with its fix). A channel that answers live goes live without AI,
// since the team answers.
func TestABlockerSaysWhatToFixAndChangesNothing(t *testing.T) {
	empty := newGoLiveDesk(t, "Live Golf", nil)
	desk := newGoLiveDeskOn(t, empty.api, empty.service, empty.pool, empty.fake, "Live Golf Empty", "")
	setup := desk.setup(t, "")
	if setup.Articles != 0 || len(setup.Blockers) != 1 || setup.Blockers[0].Code != "no_articles" || setup.Blockers[0].Fix == nil || *setup.Blockers[0].Fix != "write_article" {
		t.Fatalf("empty setup = %+v", setup)
	}
	response := request(t, desk.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": true}, desk.admin, nil)
	wantResponse(t, response, http.StatusConflict, "no_articles")
	if !strings.Contains(response.Body.String(), "colliedesk_kb_article_create") {
		t.Fatalf("refusal = %s", response.Body.String())
	}
	if channels, _, chatOn, helpCenterOn := desk.state(t); channels != 0 || chatOn || helpCenterOn {
		t.Fatal("a blocked call changed something")
	}

	keys := func(config *httpapi.Config) {
		sealed, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{Keys: sealed}
	}
	for _, test := range []struct {
		name   string
		mutate func(*httpapi.Config)
		fix    string
	}{
		{"no server AI", func(config *httpapi.Config) { config.AI.Server = nil }, ai.FixOperator},
		{"server AI off", func(config *httpapi.Config) { config.AI.ServerOff = true }, ai.FixServerOff},
		{"server AI without chat", func(config *httpapi.Config) {
			config.AI.Server.Models = map[string][]string{ai.SlotDraft: {"claude-haiku-5-5"}}
		}, ai.FixOperator},
		// A server that stores keys: the workspace adds a provider of its own.
		{"a workspace may add a provider", func(config *httpapi.Config) { config.AI.Server = nil; keys(config) }, ai.FixProvider},
	} {
		t.Run(test.name, func(t *testing.T) {
			d := newGoLiveDesk(t, "Live Hotel", test.mutate)
			setup := d.setup(t, "")
			if setup.AI.Source != ai.SourceNone || len(setup.Blockers) != 1 || setup.Blockers[0].Code != "no_ai_model" || *setup.Blockers[0].Fix != test.fix {
				t.Fatalf("setup = %+v", setup)
			}
			wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": true}, d.admin, nil), http.StatusConflict, "no_ai_model")
			wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/ai/chat/preview", map[string]any{"question": "When?"}, d.admin, nil), http.StatusConflict, "no_ai_model")
			// Answer live: the team answers, so no AI is needed.
			var created struct {
				ID string `json:"id"`
			}
			kbCall(t, d.api, http.MethodPost, "/api/v1/channels", map[string]any{"type": "help_chat", "enabled": false, "config": map[string]any{"live": true}}, d.admin, http.StatusCreated, &created)
			result := d.live(t, map[string]any{"live": true, "channel_id": created.ID}, d.admin)
			if result.Changed.AIChatTurnedOn || !result.Changed.ChannelTurnedOn || !result.Setup.Live || len(result.Setup.Blockers) != 0 {
				t.Fatalf("answer live = %+v", result)
			}
		})
	}
}

// The test chat answers before anything is on (AI chat, the help center, the channel), with the AI turning
// the chat on would use and the articles the chat would read, and says which AI wrote it. It asks in a
// language of the help center, refusing one it does not show. Its spend follows the limits of whoever
// pays for it: on the cloud's own AI, a trial past its day gets the articles and no call.
func TestTheTestChatAnswersBeforeTheChatIsOn(t *testing.T) {
	d := newGoLiveDesk(t, "Live India", nil)
	d.fake.Script(chatReply("Orders ship in 2 days [#" + num(d.article.Number) + "]."))
	var preview struct {
		Status     string `json:"status"`
		AnsweredBy struct {
			Label string `json:"label"`
			Model string `json:"model"`
		} `json:"answered_by"`
		Sources []struct {
			Title string `json:"title"`
		} `json:"sources"`
	}
	kbCall(t, d.api, http.MethodPost, "/api/v1/ai/chat/preview", map[string]any{"question": "When does it ship?"}, d.admin, http.StatusOK, &preview)
	if preview.Status != "answered" || len(preview.Sources) != 1 || preview.Sources[0].Title != "Shipping times" ||
		preview.AnsweredBy.Label != "Colliedesk AI" || preview.AnsweredBy.Model != "claude-haiku-5-5" {
		t.Fatalf("preview = %+v", preview)
	}
	var usage int
	if err := d.pool.QueryRow(context.Background(), `SELECT count(*) FROM ai_usage WHERE workspace_id=$1 AND feature='chat' AND billed_to='server'`, d.ws).Scan(&usage); err != nil || usage != 1 {
		t.Fatalf("usage = %d %v", usage, err)
	}
	if channels, _, chatOn, helpCenterOn := d.state(t); channels != 0 || chatOn || helpCenterOn {
		t.Fatal("the test chat turned something on")
	}

	// A second language of the help center: the chat reads the article in it.
	kbCall(t, d.api, http.MethodPut, "/api/v1/help-center/languages", map[string]any{"languages": []map[string]any{{"locale": "fr", "visible": true}}}, d.admin, http.StatusOK, nil)
	kbCall(t, d.api, http.MethodPost, "/api/v1/kb/articles/"+d.article.ID+"/translations", map[string]any{"locale": "fr", "title": "Délais d’expédition", "status": "published",
		"body_md": "Les commandes partent en 2 jours."}, d.admin, http.StatusCreated, nil)
	if setup := d.setup(t, ""); len(setup.HelpCenter.Languages) != 2 || setup.HelpCenter.Languages[1] != "fr" {
		t.Fatalf("languages = %v", setup.HelpCenter.Languages)
	}
	d.fake.Script(chatReply("Elles partent en 2 jours [#" + num(d.article.Number) + "]."))
	kbCall(t, d.api, http.MethodPost, "/api/v1/ai/chat/preview", map[string]any{"question": "Quand ?", "locale": "FR"}, d.admin, http.StatusOK, &preview)
	requests := d.fake.Requests()
	sent, _ := json.Marshal(requests[len(requests)-1])
	if !strings.Contains(string(sent), "Les commandes partent") || preview.Sources[0].Title != "Délais d’expédition" {
		t.Fatalf("the French test read %+v", preview)
	}
	response := request(t, d.api, http.MethodPost, "/api/v1/ai/chat/preview", map[string]any{"question": "Wann?", "locale": "de"}, d.admin, nil)
	wantResponse(t, response, http.StatusBadRequest, "invalid_request")
	if !strings.Contains(response.Body.String(), "en, fr") {
		t.Fatalf("locale refusal = %s", response.Body.String())
	}

	// On the cloud's own AI a trial answers 5 a day; past them the test gets the articles, no call.
	fake := &aiprovider.Fake{FakeKind: aiprovider.KindAnthropic}
	f := newLimitsFixtureConfigured(t, true, nil, func(config *httpapi.Config) {
		config.AI = fakeAIConfig(fake)
		config.AI.Server = chatServerProvider()
	})
	trial := newGoLiveDeskOn(t, f.api, f.billing.service, f.pool, fake, "Live Juliett", "Shipping times")
	if _, err := f.pool.Exec(context.Background(), `WITH c AS (INSERT INTO channels(workspace_id,type,name) VALUES($1,'help_chat','Old chat') RETURNING id),
			s AS (INSERT INTO ai_chat_sessions(workspace_id,channel_id,token_hash,surface,created_at,last_turn_at)
				SELECT $1,c.id,sha256('earlier'::bytea),'help_center',$2,$2 FROM c RETURNING id)
		INSERT INTO ai_chat_turns(workspace_id,session_id,seq,question,answer,status,created_at,finished_at)
		SELECT $1,s.id,n,'Earlier?','Yes.','answered',$2,$2 FROM s, generate_series(1,5) n`, trial.ws, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	kbCall(t, trial.api, http.MethodPost, "/api/v1/ai/chat/preview", map[string]any{"question": "When?"}, trial.admin, http.StatusOK, &preview)
	if preview.Status != "over_limit" || len(fake.Requests()) != 0 {
		t.Fatalf("trial past its day: %+v, %d calls", preview, len(fake.Requests()))
	}
}

// The greeting and suggested questions a new help chat starts with are written from the articles: the
// titles of the two read most in the last 30 days (an article kept from help chat never), cut to one
// line of 120 characters; a channel that already exists keeps its own.
func TestTheHelpChatStartsWithQuestionsFromTheArticles(t *testing.T) {
	d := newGoLiveDesk(t, "Live Kilo", nil)
	collection := kbCollection(t, d.api, d.admin, map[string]any{"name": "More"})
	long := strings.Repeat("How do I change the address of an order ", 4)
	read := kbArticle(t, d.api, d.admin, map[string]any{"collection_id": collection.ID, "title": long, "slug": "change-the-address", "status": "published", "body_md": "From the order page."})
	hidden := kbArticle(t, d.api, d.admin, map[string]any{"collection_id": collection.ID, "title": "Team only refunds", "status": "published", "visibility": "agents", "body_md": "Internal."})
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO kb_article_views(workspace_id,kb_article_id,locale,day,views) VALUES
			($1,$2,'en',current_date,40),($1,$3,'en',current_date,900),($1,$4,'en',current_date-40,5000)`, d.ws, read.ID, hidden.ID, d.article.ID); err != nil {
		t.Fatal(err)
	}
	setup := d.setup(t, "")
	if setup.Articles != 2 || len(setup.Defaults.Suggestions) != 2 || !strings.HasPrefix(setup.Defaults.Suggestions[0], "How do I change") ||
		len([]rune(setup.Defaults.Suggestions[0])) != 120 || !strings.HasSuffix(setup.Defaults.Suggestions[0], "…") || setup.Defaults.Suggestions[1] != "Shipping times" {
		t.Fatalf("defaults = %+v (articles %d)", setup.Defaults, setup.Articles)
	}
	var created struct {
		ID string `json:"id"`
	}
	kbCall(t, d.api, http.MethodPost, "/api/v1/channels", map[string]any{"type": "help_chat", "enabled": false}, d.admin, http.StatusCreated, &created)
	// A help chat added off (the page saves what the admin edits before the switch) shows nothing to
	// customers and turns nothing else on.
	if channels, on, chatOn, helpCenterOn := d.state(t); channels != 1 || on != 0 || chatOn || helpCenterOn || d.chatPage(t) != http.StatusNotFound {
		t.Fatalf("a channel added off: channels=%d on=%d chat=%v help center=%v", channels, on, chatOn, helpCenterOn)
	}
	if setup := d.setup(t, ""); setup.Live || setup.Channel == nil || setup.Channel.ID != created.ID {
		t.Fatalf("setup with a channel added off = %+v", setup)
	}
	// The switch without channel_id turns that one on, adds no second one and keeps what it says.
	result := d.live(t, map[string]any{"live": true}, d.admin)
	if result.Changed.ChannelCreated || !result.Changed.ChannelTurnedOn || result.Setup.Channel.ID != created.ID || len(result.Setup.Channel.Config.Suggestions) != 0 ||
		result.Setup.Channel.Config.Greeting != "" {
		t.Fatalf("an existing channel = %+v %+v", result.Changed, result.Setup.Channel)
	}
	if channels, on, _, _ := d.state(t); channels != 1 || on != 1 || d.chatPage(t) != http.StatusOK {
		t.Fatalf("after the switch: channels=%d on=%d", channels, on)
	}
}

// Undo sends back the whole changed the go-live answered, as the contract says: it names the help chat it
// turned on, so the undo turns that one off (not the default) with AI chat and the help center.
func TestUndoWithTheWholeChangedPutsBackTheChatItTurnedOn(t *testing.T) {
	d := newGoLiveDesk(t, "Live Lima", nil)
	ids := make([]string, 2)
	for index, name := range []string{"Site A", "Site B"} {
		var created struct {
			ID string `json:"id"`
		}
		kbCall(t, d.api, http.MethodPost, "/api/v1/channels", map[string]any{"type": "help_chat", "name": name, "enabled": false}, d.admin, http.StatusCreated, &created)
		ids[index] = created.ID
	}
	var went map[string]map[string]any
	kbCall(t, d.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": true, "channel_id": ids[1]}, d.admin, http.StatusOK, &went)
	if went["changed"]["channel_id"] != ids[1] || went["changed"]["ai_chat_turned_on"] != true {
		t.Fatalf("changed = %v", went["changed"])
	}
	undone := d.live(t, map[string]any{"live": false, "restore": went["changed"]}, d.admin)
	if undone.Changed != (helpChatChangedView{ChannelTurnedOff: true, AIChatTurnedOff: true, HelpCenterTurnedOff: true}) || undone.Setup.Channel.ID != ids[1] {
		t.Fatalf("undone = %+v on %s", undone.Changed, undone.Setup.Channel.ID)
	}
	if channels, on, chatOn, helpCenterOn := d.state(t); channels != 2 || on != 0 || chatOn || helpCenterOn {
		t.Fatalf("after undo: channels=%d on=%d chat=%v help center=%v", channels, on, chatOn, helpCenterOn)
	}
}

// A help chat that answers live turns AI chat on too when it goes live and the server has an AI, as the
// switch says; one that is already live without AI stays as it is when the switch is sent again.
func TestGoingLiveTurnsAIChatOnForAChatThatAnswersLive(t *testing.T) {
	d := newGoLiveDesk(t, "Live Mike", nil)
	var created struct {
		ID string `json:"id"`
	}
	kbCall(t, d.api, http.MethodPost, "/api/v1/channels", map[string]any{"type": "help_chat", "enabled": false, "config": map[string]any{"live": true}}, d.admin, http.StatusCreated, &created)
	went := d.live(t, map[string]any{"live": true}, d.admin)
	if !went.Changed.AIChatTurnedOn || !went.Setup.AI.Active || !went.Setup.Live {
		t.Fatalf("answer live with an AI = %+v", went)
	}
	// AI chat turned off by hand later: the chat stays live (answered live); the switch sent again
	// finds it live and changes nothing.
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/chat", map[string]any{"source": "server", "enabled": false}, d.admin, http.StatusOK, nil)
	again := d.live(t, map[string]any{"live": true}, d.admin)
	if again.Changed != (helpChatChangedView{}) || again.Setup.AI.Active || !again.Setup.Live {
		t.Fatalf("again = %+v", again)
	}
}

// AI chat that chose the workspace's own provider and was turned off goes back on with that provider,
// not the server's: the test chat answers with it first, and the switch keeps it.
func TestGoingLiveKeepsTheProviderAIChatChose(t *testing.T) {
	d := newGoLiveDesk(t, "Live November", func(config *httpapi.Config) {
		sealed, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{Keys: sealed}
	})
	provider := create(t, d.api, d.admin, "/api/v1/ai/providers", map[string]any{"kind": "anthropic", "label": "Team key", "api_key": "sk-team-2222", "models": []string{"claude-sonnet-5-5"}})
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/chat", map[string]any{"source": "provider", "provider_id": provider, "enabled": false}, d.admin, http.StatusOK, nil)
	setup := d.setup(t, "")
	if setup.AI.Active || setup.AI.Source != ai.SourceProvider || setup.AI.Label == nil || *setup.AI.Label != "Team key" || *setup.AI.Model != "claude-sonnet-5-5" {
		t.Fatalf("setup ai = %+v", setup.AI)
	}
	d.fake.Script(chatReply("Orders ship in 2 days [#" + num(d.article.Number) + "]."))
	var preview struct {
		AnsweredBy struct {
			Label string `json:"label"`
			Model string `json:"model"`
		} `json:"answered_by"`
	}
	kbCall(t, d.api, http.MethodPost, "/api/v1/ai/chat/preview", map[string]any{"question": "When?"}, d.admin, http.StatusOK, &preview)
	if preview.AnsweredBy.Label != "Team key" || preview.AnsweredBy.Model != "claude-sonnet-5-5" {
		t.Fatalf("preview answered by %+v", preview.AnsweredBy)
	}
	went := d.live(t, map[string]any{"live": true}, d.admin)
	if !went.Changed.AIChatTurnedOn || !went.Setup.AI.Active || went.Setup.AI.Source != ai.SourceProvider || *went.Setup.AI.Label != "Team key" {
		t.Fatalf("went = %+v", went.Setup.AI)
	}
}

// Undo turns off only what the go-live turned on: a help chat that was already on stays on when the
// switch only had to turn AI chat on.
func TestUndoLeavesOnAChatThatWasAlreadyOn(t *testing.T) {
	d := newGoLiveDesk(t, "Live Oscar", nil)
	enableHelpCenter(t, d.api, d.admin, "Oscar help", true)
	kbCall(t, d.api, http.MethodPost, "/api/v1/channels", map[string]any{"type": "help_chat"}, d.admin, http.StatusCreated, nil)
	var went map[string]map[string]any
	kbCall(t, d.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": true}, d.admin, http.StatusOK, &went)
	if went["changed"]["channel_turned_on"] != false || went["changed"]["ai_chat_turned_on"] != true || went["changed"]["help_center_turned_on"] != false {
		t.Fatalf("changed = %v", went["changed"])
	}
	undone := d.live(t, map[string]any{"live": false, "restore": went["changed"]}, d.admin)
	if undone.Changed != (helpChatChangedView{AIChatTurnedOff: true}) {
		t.Fatalf("undone = %+v", undone.Changed)
	}
	if channels, on, chatOn, helpCenterOn := d.state(t); channels != 1 || on != 1 || chatOn || !helpCenterOn {
		t.Fatalf("after undo: channels=%d on=%d chat=%v help center=%v", channels, on, chatOn, helpCenterOn)
	}
	// The help center turned off later (AI chat on): the switch turns it back on, and its undo turns
	// only the help center off again.
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/chat", map[string]any{"source": "server", "enabled": true}, d.admin, http.StatusOK, nil)
	enableHelpCenter(t, d.api, d.admin, "Oscar help", false)
	kbCall(t, d.api, http.MethodPut, "/api/v1/help-chat/live", map[string]any{"live": true}, d.admin, http.StatusOK, &went)
	if went["changed"]["channel_turned_on"] != false || went["changed"]["help_center_turned_on"] != true || went["changed"]["ai_chat_turned_on"] != false {
		t.Fatalf("help center off later: changed = %v", went["changed"])
	}
	if undone := d.live(t, map[string]any{"live": false, "restore": went["changed"]}, d.admin); undone.Changed != (helpChatChangedView{HelpCenterTurnedOff: true}) {
		t.Fatalf("undone = %+v", undone.Changed)
	}
	if _, on, chatOn, helpCenterOn := d.state(t); on != 1 || !chatOn || helpCenterOn {
		t.Fatalf("after the second undo: on=%d chat=%v help center=%v", on, chatOn, helpCenterOn)
	}
}
