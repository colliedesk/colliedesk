package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// A second help center's pending custom domain goes live on the first certificate question once DNS
// proves it, the same as the primary's: the check is read and recorded on that help center, the
// primary's domain is left as it was, and another workspace's claim of the same name stays pending.
func TestASecondHelpCentersPendingDomainGoesLiveOnTheFirstCertificateQuestion(t *testing.T) {
	api, service, _, dns := testAPIWithConfig(t, func(config *httpapi.Config) { config.HelpCenterDomain = "help.example.net" })
	site := helpCenterSite(api)
	const (
		primaryHost = "help.ask-second.example"
		host        = "docs.ask-second.example"
	)
	// Another workspace claims the name first, so oldest-first order alone cannot pick the right claim.
	other := createSession(t, api, service, "Ask Second Other", "admin@ask-second-other.example.com")
	enableHelpCenter(t, api, other, "Other answers", true)
	setDomain(t, api, other, host, http.StatusOK)
	otherBefore := customDomainState(t, api, other)

	admin := createSession(t, api, service, "Ask Second", "admin@ask-second.example.com")
	enableHelpCenter(t, api, admin, "Main answers", true)
	primary := setDomain(t, api, admin, primaryHost, http.StatusOK)
	dns.set("_help-center-verify."+primaryHost, primary.token())
	checkDomain(t, api, admin, http.StatusOK)
	primaryBefore := customDomainState(t, api, admin)
	if primaryBefore.Status != "active" {
		t.Fatalf("primary domain = %+v, want active", primaryBefore)
	}
	docs := createHelpCenter(t, api, admin, "Docs", "docs")
	path := domainPath + "?help_center_id=" + docs.ID
	var claim domainView
	kbCall(t, api, http.MethodPut, path, map[string]any{"hostname": host}, admin, http.StatusOK, &claim)
	dns.setCNAME(host, claim.cnameTarget()+".")

	if code := askCertificate(t, api, host); code != http.StatusOK {
		t.Fatalf("tls-ask for the docs help center's proved pending domain = %d, want 200", code)
	}
	var after domainView
	kbCall(t, api, http.MethodGet, path, nil, admin, http.StatusOK, &after)
	if after.Hostname == nil || *after.Hostname != host || after.Status != "active" || after.VerifiedAt == nil || after.CertificateRequestedAt == nil {
		t.Fatalf("docs help center's domain after the certificate question = %+v, want active with its certificate noted", after)
	}
	primaryAfter := customDomainState(t, api, admin)
	if primaryAfter.Hostname == nil || *primaryAfter.Hostname != primaryHost || primaryAfter.Status != "active" ||
		!sameTime(primaryAfter.VerifiedAt, primaryBefore.VerifiedAt) || !sameTime(primaryAfter.CheckedAt, primaryBefore.CheckedAt) {
		t.Fatalf("primary domain changed: before %+v, after %+v", primaryBefore, primaryAfter)
	}
	otherAfter := customDomainState(t, api, other)
	if otherAfter.Status != "pending" || !sameTime(otherAfter.CheckedAt, otherBefore.CheckedAt) || !sameTime(otherAfter.CheckError, otherBefore.CheckError) {
		t.Fatalf("the other workspace's claim of %s: before %+v, after %+v, want it pending and unchecked", host, otherBefore, otherAfter)
	}
	wantPage(t, onHost(site, host, "/"), http.StatusOK, []string{"Docs answers"}, []string{"Main answers", "Other answers"})
	wantPage(t, onHost(site, primaryHost, "/"), http.StatusOK, []string{"Main answers"}, []string{"Docs answers"})
}

// A second help center that is turned off still has its proved domain verified by the certificate
// question, but gets no certificate until it is turned on, the same as the primary's.
func TestASecondHelpCenterTurnedOffVerifiesItsDomainButGetsNoCertificate(t *testing.T) {
	api, service, _, dns := testAPIWithConfig(t, func(config *httpapi.Config) { config.HelpCenterDomain = "help.example.net" })
	const host = "docs.ask-off.example"
	admin := createSession(t, api, service, "Ask Off", "admin@ask-off.example.com")
	enableHelpCenter(t, api, admin, "Main answers", true)
	docs := createHelpCenter(t, api, admin, "Docs", "docs")
	path := domainPath + "?help_center_id=" + docs.ID
	var claim domainView
	kbCall(t, api, http.MethodPut, path, map[string]any{"hostname": host}, admin, http.StatusOK, &claim)
	kbCall(t, api, http.MethodPatch, "/api/v1/help-centers/"+docs.ID, map[string]any{"enabled": false}, admin, http.StatusOK, nil)
	dns.setCNAME(host, claim.cnameTarget()+".")

	if code := askCertificate(t, api, host); code != http.StatusNotFound {
		t.Fatalf("tls-ask for a turned-off help center's domain = %d, want 404", code)
	}
	var after domainView
	kbCall(t, api, http.MethodGet, path, nil, admin, http.StatusOK, &after)
	if after.Status != "active" || after.CertificateRequestedAt != nil {
		t.Fatalf("turned-off docs help center's domain = %+v, want active with no certificate noted", after)
	}
}

func sameTime(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
