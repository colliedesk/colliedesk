package httpapi_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// homeOrderFixture is a workspace with a primary help center and a second one, hardware, both on.
type homeOrderFixture struct {
	api, site         http.Handler
	admin, slug       string
	primary, hardware string
}

func newHomeOrderFixture(t *testing.T, desk, email string) homeOrderFixture {
	t.Helper()
	api, service, _, _ := testAPIWithStorage(t)
	admin := createSession(t, api, service, desk, email)
	enableHelpCenter(t, api, admin, "Main answers", true)
	hardware := createHelpCenter(t, api, admin, "Hardware", "hardware")
	return homeOrderFixture{api: api, site: helpCenterSite(api), admin: admin, slug: workspaceSlug(t, api, admin),
		primary: listHelpCenters(t, api, admin).HelpCenters[0].ID, hardware: hardware.ID}
}

// shelf creates a top-level collection shown on helpCenters, with one published article.
func (f homeOrderFixture) shelf(t *testing.T, name string, helpCenters ...string) placedCollectionView {
	t.Helper()
	var created placedCollectionView
	kbCall(t, f.api, http.MethodPost, "/api/v1/kb/collections", map[string]any{"name": name, "help_center_ids": helpCenters}, f.admin, http.StatusCreated, &created)
	kbArticle(t, f.api, f.admin, map[string]any{"collection_id": created.ID, "title": "In " + name, "status": "published", "body_md": "text"})
	return created
}

// home reads GET /api/v1/kb/collections, with help_center_id when one is given, and answers the names in order.
func (f homeOrderFixture) home(t *testing.T, helpCenterID string) []string {
	t.Helper()
	path := "/api/v1/kb/collections"
	if helpCenterID != "" {
		path += "?help_center_id=" + helpCenterID
	}
	var list struct {
		Items []placedCollectionView `json:"items"`
	}
	kbCall(t, f.api, http.MethodGet, path, nil, f.admin, http.StatusOK, &list)
	names := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		names = append(names, item.Name)
	}
	return names
}

func (f homeOrderFixture) order(t *testing.T, helpCenterID string, ids ...string) {
	t.Helper()
	kbCall(t, f.api, http.MethodPut, "/api/v1/kb/order", map[string]any{"parent_id": nil, "help_center_id": helpCenterID,
		"collection_ids": ids, "article_ids": []string{}}, f.admin, http.StatusOK, nil)
}

// wantBefore checks that the public page at path names first before second.
func (f homeOrderFixture) wantBefore(t *testing.T, path, client, first, second string) {
	t.Helper()
	body := visit(f.site, path, client).Body.String()
	if a, b := strings.Index(body, first), strings.Index(body, second); a < 0 || b < 0 || a > b {
		t.Errorf("%s: %q at %d, %q at %d", path, first, a, second, b)
	}
}

// The home order of one help center is read with GET /api/v1/kb/collections?help_center_id= and set
// with PUT /api/v1/kb/order for it alone: the primary's home and the collections' own order stay.
func TestAHelpCentersHomeOrderIsReadAndSetForItAlone(t *testing.T) {
	f := newHomeOrderFixture(t, "Home Order Desk", "admin@home-order-desk.example.com")
	f.shelf(t, "Xenon shelf", f.primary)
	yarrow := f.shelf(t, "Yarrow shelf", f.primary, f.hardware)
	zinnia := f.shelf(t, "Zinnia shelf", f.primary, f.hardware)
	kbCall(t, f.api, http.MethodPost, "/api/v1/kb/collections", map[string]any{"name": "Nested", "parent_id": yarrow.ID}, f.admin, http.StatusCreated, nil)

	if got := f.home(t, f.hardware); !slices.Equal(got, []string{"Yarrow shelf", "Zinnia shelf"}) {
		t.Fatalf("hardware before any order = %v, want its top-level collections by name", got)
	}
	f.order(t, f.hardware, zinnia.ID, yarrow.ID)
	if got := f.home(t, f.hardware); !slices.Equal(got, []string{"Zinnia shelf", "Yarrow shelf"}) {
		t.Errorf("hardware after its order = %v", got)
	}
	if got := f.home(t, f.primary); !slices.Equal(got, []string{"Xenon shelf", "Yarrow shelf", "Zinnia shelf"}) {
		t.Errorf("primary = %v, want it as it was", got)
	}
	if got := f.home(t, ""); !slices.Equal(got, []string{"Xenon shelf", "Yarrow shelf", "Zinnia shelf", "Nested"}) {
		t.Errorf("every collection = %v, want them all as before", got)
	}
	f.wantBefore(t, "/help/"+f.slug+"/hardware", "198.51.100.70", "Zinnia shelf", "Yarrow shelf")
	f.wantBefore(t, "/help/"+f.slug, "198.51.100.71", "Yarrow shelf", "Zinnia shelf")

	// The read and the order_stale answer of PUT list the same collections in the same order.
	stale := kbCall(t, f.api, http.MethodPut, "/api/v1/kb/order", map[string]any{"parent_id": nil, "help_center_id": f.hardware,
		"collection_ids": []string{zinnia.ID}, "article_ids": []string{}}, f.admin, http.StatusConflict, nil)
	var refused struct {
		Error struct {
			CollectionIDs []string `json:"collection_ids"`
		} `json:"error"`
	}
	if err := json.Unmarshal(stale.Body.Bytes(), &refused); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(refused.Error.CollectionIDs, []string{zinnia.ID, yarrow.ID}) {
		t.Errorf("order_stale lists %v, want the order GET reads", refused.Error.CollectionIDs)
	}
}

// A collection newly shown on a help center other than the primary goes last there once its home was
// ordered by hand, and falls in by name until then, whatever the primary's order.
func TestACollectionNewlyShownOnAnOrderedHelpCenterGoesLast(t *testing.T) {
	f := newHomeOrderFixture(t, "Goes Last Desk", "admin@goes-last-desk.example.com")
	spare := createHelpCenter(t, f.api, f.admin, "Spare", "spare").ID
	xenon := f.shelf(t, "Xenon shelf", f.primary)
	yarrow := f.shelf(t, "Yarrow shelf", f.primary, f.hardware, spare)
	zinnia := f.shelf(t, "Zinnia shelf", f.primary, f.hardware, spare)
	f.order(t, f.hardware, zinnia.ID, yarrow.ID)
	f.order(t, f.primary, xenon.ID, zinnia.ID, yarrow.ID)

	var shown placedCollectionView
	kbCall(t, f.api, http.MethodPatch, "/api/v1/kb/collections/"+xenon.ID, map[string]any{"help_center_ids": []string{f.primary, f.hardware, spare},
		"updated_at": xenon.UpdatedAt}, f.admin, http.StatusOK, &shown)
	if got := f.home(t, f.hardware); !slices.Equal(got, []string{"Zinnia shelf", "Yarrow shelf", "Xenon shelf"}) {
		t.Errorf("hardware, ordered by hand = %v, want Xenon last", got)
	}
	// Saving the help centers a collection is already shown on keeps its place on each.
	kbCall(t, f.api, http.MethodPatch, "/api/v1/kb/collections/"+zinnia.ID, map[string]any{"help_center_ids": []string{f.primary, f.hardware, spare},
		"updated_at": zinnia.UpdatedAt}, f.admin, http.StatusOK, nil)
	if got := f.home(t, f.hardware); !slices.Equal(got, []string{"Zinnia shelf", "Yarrow shelf", "Xenon shelf"}) {
		t.Errorf("hardware after Zinnia's help centers are saved as they were = %v, want it first still", got)
	}
	if got := f.home(t, spare); !slices.Equal(got, []string{"Xenon shelf", "Yarrow shelf", "Zinnia shelf"}) {
		t.Errorf("spare, never ordered = %v, want them by name", got)
	}
	if got := f.home(t, f.primary); !slices.Equal(got, []string{"Xenon shelf", "Zinnia shelf", "Yarrow shelf"}) {
		t.Errorf("primary = %v, want its order as it was", got)
	}
	// Back on the primary, a collection takes its own position there, which the primary's home follows.
	var off, back placedCollectionView
	kbCall(t, f.api, http.MethodPatch, "/api/v1/kb/collections/"+xenon.ID, map[string]any{"help_center_ids": []string{f.hardware, spare},
		"updated_at": shown.UpdatedAt}, f.admin, http.StatusOK, &off)
	kbCall(t, f.api, http.MethodPatch, "/api/v1/kb/collections/"+xenon.ID, map[string]any{"help_center_ids": []string{f.primary, f.hardware, spare},
		"updated_at": off.UpdatedAt}, f.admin, http.StatusOK, &back)
	if got := f.home(t, f.primary); !slices.Equal(got, []string{"Xenon shelf", "Zinnia shelf", "Yarrow shelf"}) {
		t.Errorf("primary after Xenon is shown there again = %v, want its own place first", got)
	}
	created := f.shelf(t, "Alder shelf", f.hardware)
	if got := f.home(t, f.hardware); !slices.Equal(got, []string{"Zinnia shelf", "Yarrow shelf", "Xenon shelf", "Alder shelf"}) {
		t.Errorf("hardware after a new collection %s = %v, want it last", created.ID, got)
	}
}

// The home of a help center lists every top-level collection shown on it, agents only included, as
// PUT /api/v1/kb/order needs them all; an id that is not a uuid is 400 and says how to fix it. Another
// workspace's or a deleted help center is 404 (TestEveryRouteThatNamesAHelpCenterIsNotFound…).
func TestAHelpCentersHomeOrderIsNotReadAcrossWorkspaces(t *testing.T) {
	f := newHomeOrderFixture(t, "Home Read Desk", "admin@home-read-desk.example.com")
	f.shelf(t, "Public shelf", f.hardware)
	kbCall(t, f.api, http.MethodPost, "/api/v1/kb/collections", map[string]any{"name": "Team shelf", "visibility": "agents",
		"help_center_ids": []string{f.hardware}}, f.admin, http.StatusCreated, nil)
	if got := f.home(t, f.hardware); !slices.Equal(got, []string{"Public shelf", "Team shelf"}) {
		t.Errorf("hardware = %v, want the agents-only collection too", got)
	}
	bad := kbCall(t, f.api, http.MethodGet, "/api/v1/kb/collections?help_center_id=abc", nil, f.admin, http.StatusBadRequest, nil)
	if !strings.Contains(bad.Body.String(), "GET /api/v1/help-centers") {
		t.Errorf("not a uuid = %s, want how to find one", bad.Body.String())
	}
}
