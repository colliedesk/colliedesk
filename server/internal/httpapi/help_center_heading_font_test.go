package httpapi_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	fontFaceURL    = regexp.MustCompile(`url\("([^"]+\.woff2)"\)`)
	sameFolderFont = regexp.MustCompile(`url\("[a-z0-9-]+\.woff2"\)`)
)

// The help center serves its serif heading font itself, beside its sheet, under the page's own policy.
// Which letters the files draw is TestHeadingsUseOneTypefaceInEveryLanguage's to say.
func TestHelpCenterServesItsHeadingFonts(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	site := helpCenterSite(api)
	admin := createSession(t, api, service, "Heading Font", "admin@heading-font.example.com")
	slug := workspaceSlug(t, api, admin)
	enableHelpCenter(t, api, admin, "Trợ giúp", true)
	base := "/help/" + slug

	page := visit(site, base, "192.0.2.70")
	if csp := page.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "font-src 'self';") {
		t.Fatalf("page policy lets no font load: %q", csp)
	}
	sheets := stylesheets(page.Body.String())
	if len(sheets) == 0 {
		t.Fatalf("page links no style sheet")
	}
	sheetURL, _ := url.Parse(sheets[0])
	sheet := visit(site, sheets[0], "192.0.2.70").Body.String()
	if !strings.Contains(sheet, `--serif: var(--served-serif) "Iowan Old Style"`) {
		t.Fatalf("the heading stack does not start with the served font's place:\n%s", sheet)
	}
	fonts := fontFaceURL.FindAllStringSubmatch(sheet, -1)
	if len(fonts) != 4 {
		t.Fatalf("font faces in the sheet = %v, want the regular and the bold Noto Serif, Latin and Cyrillic", fonts)
	}
	for _, found := range fonts {
		ref, _ := url.Parse(found[1])
		address := sheetURL.ResolveReference(ref).Path
		response := visit(site, address, "192.0.2.70")
		header := response.Header()
		if response.Code != http.StatusOK || header.Get("Content-Type") != "font/woff2" || header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Fatalf("%s status=%d headers=%v", address, response.Code, header)
		}
		if body := response.Body.String(); !strings.HasPrefix(body, "wOF2") || header.Get("Content-Length") != strconv.Itoa(len(body)) {
			t.Errorf("%s is no whole WOFF2 file (%d bytes, Content-Length %s)", address, len(body), header.Get("Content-Length"))
		}
		// A name that is not the current font's is the help center's 404, never a font kept for good.
		stale := strings.Replace(address, ".woff2", "0.woff2", 1)
		if response := visit(site, stale, "192.0.2.70"); response.Code != http.StatusNotFound {
			t.Errorf("%s status=%d, want 404", stale, response.Code)
		}
	}

	// Another help center of the workspace, below its handle, serves the same fonts beside its own sheet.
	createHelpCenter(t, api, admin, "Hardware", "hardware")
	for _, found := range fonts {
		if response := visit(site, base+"/hardware/_/"+found[1], "192.0.2.70"); response.Code != http.StatusOK || response.Header().Get("Content-Type") != "font/woff2" {
			t.Errorf("%s of another help center status=%d type=%q", found[1], response.Code, response.Header().Get("Content-Type"))
		}
	}

	// A theme that picks a serif heading keeps the served font first.
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "heading_font": "transitional-serif"}, admin, http.StatusOK, nil)
	brand := visit(site, brandSheet(t, visit(site, base, "192.0.2.70")), "192.0.2.70").Body.String()
	if !strings.Contains(brand, `--font-head:var(--served-serif) `) {
		t.Fatalf("transitional-serif brand sheet:\n%s", brand)
	}
}
