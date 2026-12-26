package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// startTrial is a sign-in from the "Start free trial" link: the exchange with start_trial.
func (f signupFixture) startTrial(t *testing.T, email string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body["start_trial"] = true
	req := newRequest(t, http.MethodPost, "/api/v1/auth/cloud/exchange", body, f.token(t, map[string]any{"email": email}), nil)
	req.Header.Set("Origin", testOrigin)
	return serve(f.api, req)
}

func wantChoices(t *testing.T, response *httptest.ResponseRecorder, trialAvailable bool, slugs ...string) {
	t.Helper()
	var got struct {
		TrialAvailable *bool `json:"trial_available"`
		Workspaces     []struct {
			Slug string `json:"slug"`
		} `json:"workspaces"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil || response.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s err=%v, want 409 with the choices", response.Code, response.Body.String(), err)
	}
	if got.TrialAvailable == nil || *got.TrialAvailable != trialAvailable {
		t.Fatalf("body=%s, want trial_available=%v", response.Body.String(), trialAvailable)
	}
	if len(got.Workspaces) != len(slugs) {
		t.Fatalf("body=%s, want workspaces %v", response.Body.String(), slugs)
	}
	for index, slug := range slugs {
		if got.Workspaces[index].Slug != slug {
			t.Fatalf("body=%s, want workspaces %v", response.Body.String(), slugs)
		}
	}
}

func (f signupFixture) workspaceOf(t *testing.T, name, email string) {
	t.Helper()
	if _, _, err := f.service.CreateWorkspace(context.Background(), name, email); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceChoicesSayWhetherTheEmailCanStartATrial(t *testing.T) {
	f := newSignupFixture(t, nil)
	for _, name := range []string{"Alpha", "Beta"} {
		f.workspaceOf(t, name, "ana.b@gmail.com")
	}
	wantChoices(t, exchange(t, f.api, f.token(t, map[string]any{"email": "ana.b@gmail.com"}), "", testOrigin), true, "alpha", "beta")
	// The same mailbox under another spelling had its one trial: sign-up would refuse a second.
	wantResponse(t, f.signUp(t, "anab+x@gmail.com", "Gamma", defaultPeer), http.StatusCreated, "")
	wantChoices(t, exchange(t, f.api, f.token(t, map[string]any{"email": "ana.b@gmail.com"}), "", testOrigin), false, "alpha", "beta")
}

func TestWorkspaceChoicesOfferNoTrialWhereSignUpIsOff(t *testing.T) {
	f := newSignupFixture(t, func(config *httpapi.Config) { config.SignupDisabled = true })
	for _, name := range []string{"Alpha", "Beta"} {
		f.workspaceOf(t, name, "sam@example.com")
	}
	wantChoices(t, f.startTrial(t, "sam@example.com", map[string]any{}), false, "alpha", "beta")
}

func TestStartingATrialWithOneWorkspaceAsksInsteadOfOpeningIt(t *testing.T) {
	f := newSignupFixture(t, nil)
	f.workspaceOf(t, "Alpha", "sam@example.com")
	f.workspaceOf(t, "Other", "someone@example.com")
	wantChoices(t, f.startTrial(t, "sam@example.com", map[string]any{}), true, "alpha")
	// The workspace the person then picks opens, and a plain sign-in still goes straight in.
	wantResponse(t, f.startTrial(t, "sam@example.com", map[string]any{"workspace_slug": "alpha"}), http.StatusOK, "")
	wantResponse(t, exchange(t, f.api, f.token(t, map[string]any{"email": "sam@example.com"}), "", testOrigin), http.StatusOK, "")
	// The trial the page then offers is one the server gives.
	wantResponse(t, f.signUp(t, "sam@example.com", "Second Team", defaultPeer), http.StatusCreated, "")
}

func TestStartingATrialAgainOpensTheOneWorkspaceOfAnEmailThatHadOne(t *testing.T) {
	f := newSignupFixture(t, nil)
	wantResponse(t, f.signUp(t, "sam@example.com", "Alpha", defaultPeer), http.StatusCreated, "")
	wantResponse(t, f.startTrial(t, "sam@example.com", map[string]any{}), http.StatusOK, "")
}

func TestStartingATrialWithoutAWorkspaceIsStillForbiddenAtTheExchange(t *testing.T) {
	f := newSignupFixture(t, nil)
	wantResponse(t, f.startTrial(t, "new@example.com", map[string]any{}), http.StatusForbidden, "forbidden")
}
