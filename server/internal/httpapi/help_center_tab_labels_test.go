package httpapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// tabLabelsView is what the theme answers about the header's tabs.
type tabLabelsView struct {
	HomeLabel      *string `json:"home_label"`
	SolutionsLabel *string `json:"solutions_label"`
	TabDefaults    struct {
		Home      string `json:"home"`
		Solutions string `json:"solutions"`
	} `json:"tab_defaults"`
	ContentVersion int64 `json:"content_version"`
}

func withLabels(theme map[string]any, labels map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range theme {
		out[key] = value
	}
	for key, value := range labels {
		out[key] = value
	}
	return out
}

// The labels are saved, read back with the words they replace, kept by a save that leaves them out (a
// page or an agent request written before they existed), and removed by null or an empty string.
func TestHelpCenterTabLabelsAreSavedKeptWhenLeftOutAndRemovedByNull(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	admin := createSession(t, api, service, "Label Desk", "admin@labels.example.com")
	bare := map[string]any{"custom_css": ""}

	var got tabLabelsView
	kbCall(t, api, http.MethodGet, themePath, nil, admin, http.StatusOK, &got)
	if got.HomeLabel != nil || got.SolutionsLabel != nil || got.TabDefaults.Home != "Home" || got.TabDefaults.Solutions != "Solutions" {
		t.Fatalf("default theme = %+v", got)
	}
	kbCall(t, api, http.MethodPut, themePath, withLabels(bare, map[string]any{"home_label": "  Start ", "solutions_label": "Knowledge base"}), admin, http.StatusOK, &got)
	if got.HomeLabel == nil || *got.HomeLabel != "Start" || got.SolutionsLabel == nil || *got.SolutionsLabel != "Knowledge base" {
		t.Fatalf("saved = %+v", got)
	}
	// A save that leaves them out keeps both; one that names one changes that one only.
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "logo_alt": "Acme"}, admin, http.StatusOK, &got)
	if got.HomeLabel == nil || *got.HomeLabel != "Start" || got.SolutionsLabel == nil || *got.SolutionsLabel != "Knowledge base" {
		t.Fatalf("a save without the labels changed them: %+v", got)
	}
	kbCall(t, api, http.MethodPut, themePath, withLabels(bare, map[string]any{"home_label": nil}), admin, http.StatusOK, &got)
	if got.HomeLabel != nil || got.SolutionsLabel == nil {
		t.Fatalf("null home = %+v", got)
	}
	kbCall(t, api, http.MethodPut, themePath, withLabels(bare, map[string]any{"solutions_label": "   "}), admin, http.StatusOK, &got)
	if got.SolutionsLabel != nil {
		t.Fatalf("blank solutions = %+v", got)
	}
	// A label too long or with a control character is refused by its field, and nothing is saved.
	kbCall(t, api, http.MethodPut, themePath, withLabels(bare, map[string]any{"home_label": "Start"}), admin, http.StatusOK, &got)
	version := got.ContentVersion
	for _, path := range []string{themePath, themePath + "/check"} {
		method := http.MethodPut
		if strings.HasSuffix(path, "/check") {
			method = http.MethodPost
		}
		refused := themeRefused(t, kbCall(t, api, method, path, withLabels(bare, map[string]any{"solutions_label": "Docs\u0007"}), admin, http.StatusUnprocessableEntity, nil).Body, "validation_failed")
		if refused.Error.Fields["solutions_label"] == "" {
			t.Errorf("%s fields = %v", method, refused.Error.Fields)
		}
		// The schema bounds the length too; a client that ignores it is refused the same way.
		response := serve(api, newRequest(t, method, path, withLabels(bare, map[string]any{"home_label": strings.Repeat("a", 41)}), admin, nil))
		if response.Code != http.StatusUnprocessableEntity || themeRefused(t, response.Body, "validation_failed").Error.Fields["home_label"] == "" {
			t.Errorf("%s 41 characters = %d %s", method, response.Code, response.Body.String())
		}
	}
	// 40 characters of any script fit.
	forty := strings.Repeat("知", 40)
	kbCall(t, api, http.MethodPut, themePath, withLabels(bare, map[string]any{"solutions_label": forty}), admin, http.StatusOK, &got)
	if got.SolutionsLabel == nil || *got.SolutionsLabel != forty || got.HomeLabel == nil || got.ContentVersion != version+1 {
		t.Fatalf("40 characters = %+v (version %d before)", got, version)
	}
}

// The labels replace Home and Solutions on the primary language's pages: the header, the breadcrumb,
// the Solutions page's heading and title, and the structured data; another language keeps its
// translation. A change of label changes the pages' ETag.
func TestHelpCenterTabLabelsShowOnThePrimaryLanguagesPages(t *testing.T) {
	f := newLanguagesFixture(t)
	before := visit(f.site, f.base, "198.51.100.71").Header().Get("ETag")
	kbCall(t, f.api, http.MethodPut, themePath, map[string]any{"custom_css": "", "home_label": "Start", "solutions_label": "Guides & docs"}, f.admin, http.StatusOK, nil)
	home := visit(f.site, f.base, "198.51.100.71")
	if home.Header().Get("ETag") == before {
		t.Errorf("the ETag did not change with the labels")
	}
	// With a label of its own the tabs take a row of their own, after the first in reading order.
	wantPage(t, home, http.StatusOK, []string{fmt.Sprintf(`<a href="%s" aria-current="page">Start</a>`, f.base), fmt.Sprintf(`<a href="%s/c/">Guides &amp; docs</a>`, f.base),
		"</div>\n<div class=\"wrap masthead-tabs\">\n<nav class=\"site-nav\" aria-label=\"Help center\">"}, []string{`aria-current="page">Home</a>`})
	if body := home.Body.String(); strings.Count(body, `class="site-nav"`) != 1 {
		t.Errorf("the tabs show %d times", strings.Count(body, `class="site-nav"`))
	}
	wantPage(t, visit(f.site, f.base+"/c/", "198.51.100.71"), http.StatusOK, []string{
		`<title>Guides &amp; docs · Answers</title>`, `<h1>Guides &amp; docs</h1>`, fmt.Sprintf(`<a href="%s">Start</a>`, f.base), `"name":"Start"`, "\"name\":\"Guides \\u0026 docs\"",
	}, []string{">Solutions<", ">Home<"})
	wantPage(t, visit(f.site, f.base+"/a/1-pay-by-card", "198.51.100.71"), http.StatusOK, []string{fmt.Sprintf(`<a href="%s">Start</a>`, f.base)}, []string{">Home<"})
	// French keeps its own words.
	wantPage(t, visit(f.site, f.base+"/fr", "198.51.100.71"), http.StatusOK, []string{fmt.Sprintf(`<a href="%s/fr" aria-current="page">Accueil</a>`, f.base),
		fmt.Sprintf(`<a href="%s/fr/c/">Solutions</a>`, f.base)}, []string{">Start<", "Guides &amp; docs", "masthead-tabs"})
}

// A help center other than the primary has labels of its own; another workspace sees and changes none
// of them.
func TestHelpCenterTabLabelsBelongToTheirHelpCenterAndWorkspace(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	alpha := createSession(t, api, service, "Label Alpha", "admin@label-alpha.example.com")
	beta := createSession(t, api, service, "Label Beta", "admin@label-beta.example.com")
	enableHelpCenter(t, api, alpha, "Alpha help", true)
	second := createHelpCenter(t, api, alpha, "Hardware", "hardware")
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "home_label": "Start"}, alpha, http.StatusOK, nil)
	kbCall(t, api, http.MethodPut, themePath+"?help_center_id="+second.ID, map[string]any{"custom_css": "", "home_label": "Hardware home"}, alpha, http.StatusOK, nil)

	var primary, other, seen tabLabelsView
	kbCall(t, api, http.MethodGet, themePath, nil, alpha, http.StatusOK, &primary)
	kbCall(t, api, http.MethodGet, themePath+"?help_center_id="+second.ID, nil, alpha, http.StatusOK, &other)
	if primary.HomeLabel == nil || *primary.HomeLabel != "Start" || other.HomeLabel == nil || *other.HomeLabel != "Hardware home" {
		t.Fatalf("primary %+v, second %+v", primary, other)
	}
	wantPage(t, visit(helpCenterSite(api), "/help/"+workspaceSlug(t, api, alpha)+"/hardware", "198.51.100.72"), http.StatusOK, []string{`aria-current="page">Hardware home</a>`}, []string{">Start<"})

	// Beta's theme is its own; alpha's help center is not found from beta.
	kbCall(t, api, http.MethodGet, themePath, nil, beta, http.StatusOK, &seen)
	if seen.HomeLabel != nil {
		t.Fatalf("beta sees %+v", seen)
	}
	kbCall(t, api, http.MethodGet, themePath+"?help_center_id="+second.ID, nil, beta, http.StatusNotFound, nil)
	kbCall(t, api, http.MethodPut, themePath+"?help_center_id="+second.ID, map[string]any{"custom_css": "", "home_label": "Taken"}, beta, http.StatusNotFound, nil)
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "home_label": "Beta"}, beta, http.StatusOK, nil)
	kbCall(t, api, http.MethodGet, themePath+"?help_center_id="+second.ID, nil, alpha, http.StatusOK, &other)
	kbCall(t, api, http.MethodGet, themePath, nil, alpha, http.StatusOK, &primary)
	if *other.HomeLabel != "Hardware home" || *primary.HomeLabel != "Start" {
		t.Fatalf("beta changed alpha's labels: primary %+v, second %+v", primary, other)
	}
}

// A preview shows the saved labels when the candidate leaves them out, as a save would keep them, and
// the candidate's when it sends them.
func TestHelpCenterThemePreviewShowsTheLabelsASaveWouldKeep(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	admin := createSession(t, api, service, "Label Preview", "admin@label-preview.example.com")
	enableHelpCenter(t, api, admin, "Preview help", true)
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "home_label": "Start"}, admin, http.StatusOK, nil)
	var preview struct {
		HTML string `json:"html"`
	}
	kbCall(t, api, http.MethodPost, themePath+"/preview", map[string]any{"page": "home", "theme": map[string]any{"logo_alt": "x"}}, admin, http.StatusOK, &preview)
	if !strings.Contains(preview.HTML, `aria-current="page">Start</a>`) || !strings.Contains(preview.HTML, `>Solutions</a>`) {
		t.Fatalf("preview without labels does not show the saved one:\n%s", preview.HTML)
	}
	kbCall(t, api, http.MethodPost, themePath+"/preview", map[string]any{"page": "home", "theme": map[string]any{"home_label": nil, "solutions_label": "Docs"}}, admin, http.StatusOK, &preview)
	if !strings.Contains(preview.HTML, `aria-current="page">Home</a>`) || !strings.Contains(preview.HTML, `>Docs</a>`) {
		t.Fatalf("preview with labels:\n%s", preview.HTML)
	}
}

// The export carries the labels, so a move away keeps them; a help center without them exports null.
func TestExportCarriesTheTabLabels(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Label Export", "admin@label-export.example.com")
	enableHelpCenter(t, api, admin, "Export help", true)
	export := func() map[string]any {
		response := request(t, api, http.MethodGet, "/api/v1/export", nil, admin, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("export status=%d body=%s", response.Code, response.Body.String())
		}
		lines := ndjsonLines(t, unzip(t, response.Body.Bytes())["help-center.ndjson"])
		if len(lines) != 1 {
			t.Fatalf("help-center.ndjson = %v", lines)
		}
		return lines[0]
	}
	if line := export(); line["home_label"] != nil || line["solutions_label"] != nil {
		t.Fatalf("a new help center exports labels: %v", line)
	}
	if _, ok := export()["home_label"]; !ok {
		t.Fatal("help-center.ndjson has no home_label")
	}
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "home_label": "Start", "solutions_label": "Docs"}, admin, http.StatusOK, nil)
	if line := export(); line["home_label"] != "Start" || line["solutions_label"] != "Docs" {
		t.Fatalf("export = %v, want both labels", line)
	}
}
