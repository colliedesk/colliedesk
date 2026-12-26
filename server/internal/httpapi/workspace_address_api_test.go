package httpapi_test

import (
	"net/http"
	"regexp"
	"testing"
)

// addressOwner is the admin of a workspace that signed up, and the address it got.
type addressOwner struct {
	cookie *http.Cookie
	slug   string
}

func signUpOwner(t *testing.T, f signupFixture, email, name, peer string) addressOwner {
	t.Helper()
	response := f.signUp(t, email, name, peer)
	wantResponse(t, response, http.StatusCreated, "")
	var created struct {
		Workspace struct {
			Slug string `json:"slug"`
		} `json:"workspace"`
	}
	decode(t, response, &created)
	return addressOwner{cookie: sessionCookie(t, response), slug: created.Workspace.Slug}
}

// An address a workspace had is never another's: links, bookmarks and mailboxes still name it. Neither a rename
// nor a sign-up gets it, and the workspace itself may go back to it.
func TestAWorkspacesFormerAddressIsNotGivenToAnother(t *testing.T) {
	f := newSignupFixture(t, nil)
	first := signUpOwner(t, f, "one@example.com", "Acme", "198.51.100.1:1")
	rename := func(who addressOwner, slug string) int {
		req := newRequest(t, http.MethodPatch, "/api/v1/workspace/slug", map[string]any{"slug": slug}, "", who.cookie)
		req.Header.Set("Origin", testOrigin)
		return serve(f.api, req).Code
	}
	if code := rename(first, "acme-help"); code != http.StatusOK {
		t.Fatalf("rename: status=%d", code)
	}

	second := signUpOwner(t, f, "two@example.com", "Acme", "198.51.100.2:1")
	if !regexp.MustCompile(`^acme-[0-9a-f]{4}$`).MatchString(second.slug) {
		t.Fatalf("a new Acme got the address %q, want acme-<4 hex>", second.slug)
	}
	if code := rename(second, "acme"); code != http.StatusConflict {
		t.Fatalf("another workspace took the former address: status=%d, want 409", code)
	}
	if code := rename(second, "acme-support"); code != http.StatusOK {
		t.Fatalf("a free address: status=%d", code)
	}

	for _, slug := range []string{"acme", "acme-help", "acme"} {
		if code := rename(first, slug); code != http.StatusOK {
			t.Fatalf("back to its own address %q: status=%d", slug, code)
		}
	}
	if code := rename(second, "acme-help"); code != http.StatusConflict {
		t.Fatalf("every address it had stays its own: status=%d, want 409", code)
	}
}
