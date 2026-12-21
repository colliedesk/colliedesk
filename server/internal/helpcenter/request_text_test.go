package helpcenter

import (
	"reflect"
	"strings"
	"testing"
)

// placeholders are the %s and %d a text holds, in order.
func placeholders(text string) string {
	var out []string
	for i := 0; i+1 < len(text); i++ {
		if text[i] == '%' && (text[i+1] == 's' || text[i+1] == 'd') {
			out = append(out, text[i:i+2])
		}
	}
	return strings.Join(out, ",")
}

// Every language the help center speaks has every word of the request pages (Before you send included) and of their emails, each
// with the placeholders English has, and no other language is listed.
func TestTheRequestPagesAndTheirEmailsHaveEveryWordInEveryLanguage(t *testing.T) {
	check := func(kind string, texts map[string]reflect.Value) {
		english := texts["en"]
		for locale := range uiTexts {
			text, ok := texts[locale]
			if !ok {
				t.Errorf("%s: no words for %s", kind, locale)
				continue
			}
			for i := 0; i < text.NumField(); i++ {
				name, value, want := text.Type().Field(i).Name, text.Field(i).String(), english.Field(i).String()
				if strings.TrimSpace(value) == "" {
					t.Errorf("%s %s: %s is empty", kind, locale, name)
				}
				if placeholders(value) != placeholders(want) {
					t.Errorf("%s %s: %s = %q has %q, want %q as English", kind, locale, name, value, placeholders(value), placeholders(want))
				}
			}
		}
		for locale := range texts {
			if _, ok := uiTexts[locale]; !ok {
				t.Errorf("%s: words for %s, which the help center does not have", kind, locale)
			}
		}
	}
	pages, mails := map[string]reflect.Value{}, map[string]reflect.Value{}
	for locale, text := range requestTexts {
		pages[locale] = reflect.ValueOf(text)
	}
	for locale, text := range requestMailTexts {
		mails[locale] = reflect.ValueOf(text)
	}
	signedIn := map[string]reflect.Value{}
	for locale, text := range signedInTexts {
		signedIn[locale] = reflect.ValueOf(text)
	}
	before := map[string]reflect.Value{}
	for locale, text := range beforeSendTexts {
		before[locale] = reflect.ValueOf(text)
	}
	check("request pages", pages)
	check("request emails", mails)
	check("signed-in customers", signedIn)
	check("before you send", before)
	if requestTextFor("fr-CA").Submit != requestTexts["fr"].Submit || requestTextFor("zh-TW").Submit != requestTexts["en"].Submit {
		t.Error("a regional locale does not fall back as the other pages do")
	}
}

// The email's title is one line of at most 60 characters, and the email repeats nothing but the
// help center's title and host and the link.
func TestARequestEmailSaysOnlyWhereTheAddressWasEntered(t *testing.T) {
	title := "Acme\r\nBcc: victim@example.com " + strings.Repeat("x", 80)
	if got := RequestMailTitle(title); strings.ContainsAny(got, "\r\n") || len([]rune(got)) > MaxRequestMailTitle {
		t.Fatalf("title = %q", got)
	}
	subject, body := RequestMail("vi", true, "Acme Help", "help.acme.example", "https://help.acme.example/requests/confirm/abc")
	if subject != "Xác nhận yêu cầu bạn gửi tới Acme Help" || !strings.Contains(body, "help.acme.example") || !strings.Contains(body, "\n\nhttps://help.acme.example/requests/confirm/abc\n\n") {
		t.Fatalf("subject %q body %q", subject, body)
	}
}
