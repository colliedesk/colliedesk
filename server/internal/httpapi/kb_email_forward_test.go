package httpapi

import (
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
)

// Each mail program's forward, shortened from what it writes: the draft body keeps the note above the
// block and the forwarded text, and leaves the block out; its sender and date become the source. Mail
// that is not a forward, a reply with its quote among them, is left as it is, with no source.
func TestKBEmailBodyLeavesOutTheForwardedHeaderBlock(t *testing.T) {
	bob := &domain.KBArticleEmailSource{FromName: "Bob Customer", FromAddress: "bob@customer.example", Date: "Mon, Dec 8, 2026 at 10:00 AM"}
	cases := []struct {
		name       string
		subject    string
		html, text string
		body       string
		source     *domain.KBArticleEmailSource
	}{
		{
			name: "Gmail",
			html: `<div dir="ltr">Worth an article.<br><br><div class="gmail_quote gmail_quote_container"><div dir="ltr" class="gmail_attr">---------- Forwarded message ---------<br>` +
				`From: <strong class="gmail_sendername" dir="auto">Bob Customer</strong> <span dir="auto">&lt;<a href="mailto:bob@customer.example">bob@customer.example</a>&gt;</span><br>` +
				`Date: Mon, Dec 8, 2026 at 10:00 AM<br>Subject: Kettle will not start<br>To: &lt;<a href="mailto:support@desk.example">support@desk.example</a>&gt;<br></div><br><br>` +
				`<div dir="ltr">Hold <b>Reset</b> for five seconds.<div><br></div><div>See <a href="https://example.com/manual">the manual</a>.</div></div></div></div>`,
			body:   "Worth an article.\n\nHold **Reset** for five seconds.\n\nSee [the manual](https://example.com/manual).",
			source: bob,
		},
		{
			name: "Gmail in French",
			html: `<div dir="ltr"><div class="gmail_quote"><div dir="ltr" class="gmail_attr">---------- Message transféré ---------<br>` +
				`De&nbsp;: <strong class="gmail_sendername" dir="auto">Bob Customer</strong> <span dir="auto">&lt;<a href="mailto:bob@customer.example">bob@customer.example</a>&gt;</span><br>` +
				`Date: lun. 8 déc. 2026 à 10:00<br>Subject: Bouilloire<br>To: &lt;<a href="mailto:support@desk.example">support@desk.example</a>&gt;<br></div><br><br>` +
				`<div dir="ltr">Maintenez Reset cinq secondes.</div></div></div>`,
			body:   "Maintenez Reset cinq secondes.",
			source: &domain.KBArticleEmailSource{FromName: "Bob Customer", FromAddress: "bob@customer.example", Date: "lun. 8 déc. 2026 à 10:00"},
		},
		{
			name: "Gmail plain text",
			text: "Worth an article.\n\n---------- Forwarded message ---------\nFrom: Bob Customer <bob@customer.example>\nDate: Mon, Dec 8, 2026 at 10:00 AM\n" +
				"Subject: Kettle will not start\nTo: <support@desk.example>\n\n\nHold Reset for five seconds.\n",
			body:   "Worth an article.\n\nHold Reset for five seconds.",
			source: bob,
		},
		{
			name: "Outlook on the web",
			html: `<div class="elementToProof">Worth an article.</div><div id="appendonsend"></div><hr style="display:inline-block;width:98%" tabindex="-1">` +
				`<div id="divRplyFwdMsg" dir="ltr"><font face="Calibri, sans-serif" style="font-size:11pt" color="#000000"><b>From:</b> Bob Customer &lt;bob@customer.example&gt;<br>` +
				`<b>Sent:</b> Monday, December 8, 2026 10:00 AM<br><b>To:</b> Support &lt;support@desk.example&gt;<br><b>Subject:</b> Kettle will not start</font><div>&nbsp;</div></div>` +
				`<div><p>Hold <b>Reset</b> for five seconds.</p><table><tr><th>Model</th><th>Seconds</th></tr><tr><td>K1</td><td>5</td></tr></table></div>`,
			body:   "Worth an article.\n\nHold **Reset** for five seconds.\n\n| Model | Seconds |\n|-------|---------|\n| K1    | 5       |",
			source: &domain.KBArticleEmailSource{FromName: "Bob Customer", FromAddress: "bob@customer.example", Date: "Monday, December 8, 2026 10:00 AM"},
		},
		{
			name: "Outlook for Windows",
			html: `<div class="WordSection1"><p class="MsoNormal">Worth an article.<o:p></o:p></p><p class="MsoNormal"><o:p>&nbsp;</o:p></p>` +
				`<div><div style="border:none;border-top:solid #E1E1E1 1.0pt;padding:3.0pt 0cm 0cm 0cm"><p class="MsoNormal"><b><span lang="EN-US">From:</span></b><span lang="EN-US"> Bob Customer &lt;bob@customer.example&gt; <br>` +
				`<b>Sent:</b> Monday, December 8, 2026 10:00 AM<br><b>To:</b> Support &lt;support@desk.example&gt;<br><b>Subject:</b> Kettle will not start<o:p></o:p></span></p></div></div>` +
				`<p class="MsoNormal"><o:p>&nbsp;</o:p></p><p class="MsoNormal">Hold Reset for five seconds.<o:p></o:p></p></div>`,
			body:   "Worth an article.\n\nHold Reset for five seconds.",
			source: &domain.KBArticleEmailSource{FromName: "Bob Customer", FromAddress: "bob@customer.example", Date: "Monday, December 8, 2026 10:00 AM"},
		},
		{
			name: "Outlook for Windows in German, address in brackets",
			html: `<div class="WordSection1"><div style="border:none;border-top:solid #B5C4DF 1.0pt;padding:3.0pt 0cm 0cm 0cm"><p class="MsoNormal"><b>Von:</b> Bob Customer [mailto:bob@customer.example]<br>` +
				`<b>Gesendet:</b> Montag, 8. Dezember 2026 10:00<br><b>An:</b> Support<br><b>Betreff:</b> Wasserkocher<o:p></o:p></p></div>` +
				`<p class="MsoNormal">Reset fünf Sekunden halten.<o:p></o:p></p></div>`,
			body:   "Reset fünf Sekunden halten.",
			source: &domain.KBArticleEmailSource{FromName: "Bob Customer", FromAddress: "bob@customer.example", Date: "Montag, 8. Dezember 2026 10:00"},
		},
		{
			name: "Outlook plain text",
			text: "Worth an article.\r\n\r\n________________________________\r\nFrom: Bob Customer <bob@customer.example>\r\nSent: Monday, December 8, 2026 10:00 AM\r\n" +
				"To: Support <support@desk.example>\r\nSubject: Kettle will not start\r\n\r\nHold Reset for five seconds.\r\n",
			body:   "Worth an article.\n\nHold Reset for five seconds.",
			source: &domain.KBArticleEmailSource{FromName: "Bob Customer", FromAddress: "bob@customer.example", Date: "Monday, December 8, 2026 10:00 AM"},
		},
		{
			name: "Apple Mail",
			html: `<div dir="auto">Worth an article.<br id="lineBreakAtBeginningOfSignature"><div dir="ltr"><br><blockquote type="cite">` +
				`<div dir="ltr">Begin forwarded message:</div><br class="Apple-interchange-newline">` +
				`<div style="margin: 0px;"><span style="font-family: -webkit-system-font;"><b>From: </b></span><span style="font-family: -webkit-system-font;">Bob Customer &lt;<a href="mailto:bob@customer.example">bob@customer.example</a>&gt;<br></span></div>` +
				`<div style="margin: 0px;"><span><b>Subject: </b></span><span><b>Kettle will not start</b><br></span></div>` +
				`<div style="margin: 0px;"><span><b>Date: </b></span><span>8 December 2026 at 10:00:00 GMT<br></span></div>` +
				`<div style="margin: 0px;"><span><b>To: </b></span><span>Support &lt;support@desk.example&gt;<br></span></div><br>` +
				`<div dir="ltr"><p>Hold Reset for five seconds.</p></div></blockquote></div></div>`,
			body:   "Worth an article.\n\nHold Reset for five seconds.",
			source: &domain.KBArticleEmailSource{FromName: "Bob Customer", FromAddress: "bob@customer.example", Date: "8 December 2026 at 10:00:00 GMT"},
		},
		{
			name: "Apple Mail plain text",
			text: "Worth an article.\n\nBegin forwarded message:\n\nFrom: Bob Customer <bob@customer.example>\nSubject: Kettle will not start\n" +
				"Date: 8 December 2026 at 10:00:00 GMT\nTo: Support <support@desk.example>\n\nHold Reset for five seconds.",
			body:   "Worth an article.\n\nHold Reset for five seconds.",
			source: &domain.KBArticleEmailSource{FromName: "Bob Customer", FromAddress: "bob@customer.example", Date: "8 December 2026 at 10:00:00 GMT"},
		},
		{
			// Only the outermost block goes: the one inside names a mail of the forwarded thread.
			name: "Gmail forward of a forward",
			html: `<div dir="ltr"><div class="gmail_quote"><div dir="ltr" class="gmail_attr">---------- Forwarded message ---------<br>From: Carol Agent &lt;carol@desk.example&gt;<br>` +
				`Date: Tue, Dec 9, 2026 at 9:00 AM<br>Subject: Fwd: Kettle<br>To: &lt;ann@desk.example&gt;<br></div><br><br><div dir="ltr">See below.<br><br>` +
				`<div class="gmail_quote"><div dir="ltr" class="gmail_attr">---------- Forwarded message ---------<br>From: Bob Customer &lt;bob@customer.example&gt;<br>` +
				`Date: Mon, Dec 8, 2026 at 10:00 AM<br>Subject: Kettle<br>To: &lt;carol@desk.example&gt;<br></div><br><br><div dir="ltr">Hold Reset.</div></div></div></div></div>`,
			body:   "See below.\n\n---------- Forwarded message ---------  \nFrom: Bob Customer &lt;bob@customer.example&gt;  \nDate: Mon, Dec 8, 2026 at 10:00 AM  \nSubject: Kettle  \nTo: &lt;carol@desk.example&gt;\n\nHold Reset.",
			source: &domain.KBArticleEmailSource{FromName: "Carol Agent", FromAddress: "carol@desk.example", Date: "Tue, Dec 9, 2026 at 9:00 AM"},
		},
		{
			name: "plain text forward of a forward",
			text: "---------- Forwarded message ---------\nFrom: Carol Agent <carol@desk.example>\nDate: Tue, Dec 9, 2026 at 9:00 AM\nSubject: Fwd: Kettle\n\n" +
				"See below.\n\n---------- Forwarded message ---------\nFrom: Bob Customer <bob@customer.example>\nDate: Mon, Dec 8, 2026 at 10:00 AM\n\nHold Reset.",
			body:   "See below.\n\n---------- Forwarded message ---------\nFrom: Bob Customer <bob@customer.example>\nDate: Mon, Dec 8, 2026 at 10:00 AM\n\nHold Reset.",
			source: &domain.KBArticleEmailSource{FromName: "Carol Agent", FromAddress: "carol@desk.example", Date: "Tue, Dec 9, 2026 at 9:00 AM"},
		},
		{
			name: "a Gmail reply keeps its quote",
			html: `<div dir="ltr">Thanks, fixed.</div><br><div class="gmail_quote"><div dir="ltr" class="gmail_attr">On Mon, Dec 8, 2026 at 10:00 AM Bob Customer &lt;bob@customer.example&gt; wrote:<br></div>` +
				`<blockquote class="gmail_quote" style="margin:0px 0px 0px 0.8ex">The kettle will not start.</blockquote></div>`,
			body: "Thanks, fixed.\n\nOn Mon, Dec 8, 2026 at 10:00 AM Bob Customer &lt;bob@customer.example&gt; wrote:\n\n> The kettle will not start.",
		},
		{
			name: "an Apple Mail reply keeps its quote",
			html: `<div dir="auto">Thanks, fixed.<br><div dir="ltr"><br><blockquote type="cite">On 8 Dec 2026, at 10:00, Bob Customer &lt;bob@customer.example&gt; wrote:<br><br></blockquote></div>` +
				`<blockquote type="cite"><div dir="ltr">From: the kitchen<br>Date: today<br>The kettle will not start.</div></blockquote></div>`,
			body: "Thanks, fixed.\n\n> On 8 Dec 2026, at 10:00, Bob Customer &lt;bob@customer.example&gt; wrote:\n\n> From: the kitchen  \n> Date: today  \n> The kettle will not start.",
		},
		{
			name: "a Gmail reply quoting a forward keeps it",
			html: `<div dir="ltr">Thanks.</div><div class="gmail_quote"><div dir="ltr" class="gmail_attr">On Tue, Dec 9, 2026 at 9:00 AM Carol &lt;carol@desk.example&gt; wrote:<br></div>` +
				`<blockquote class="gmail_quote"><div dir="ltr"><div class="gmail_quote"><div dir="ltr" class="gmail_attr">---------- Forwarded message ---------<br>` +
				`From: Bob Customer &lt;bob@customer.example&gt;<br>Date: Mon, Dec 8, 2026 at 10:00 AM<br></div>Hold Reset.</div></div></blockquote></div>`,
			body: "Thanks.\n\nOn Tue, Dec 9, 2026 at 9:00 AM Carol &lt;carol@desk.example&gt; wrote:\n\n> ---------- Forwarded message ---------  \n> From: Bob Customer &lt;bob@customer.example&gt;  \n> Date: Mon, Dec 8, 2026 at 10:00 AM\n> \n> Hold Reset.",
		},
		{
			name: "an Apple Mail reply quoting a forward keeps it",
			html: `<div dir="auto">Thanks.<br><blockquote type="cite">On 9 Dec 2026, Carol wrote:<br><blockquote type="cite"><div>Begin forwarded message:</div>` +
				`<div><b>From: </b>Bob Customer &lt;bob@customer.example&gt;</div><div><b>Date: </b>8 December 2026</div><div>Hold Reset.</div></blockquote></blockquote></div>`,
			body: "Thanks.\n\n> On 9 Dec 2026, Carol wrote:\n> \n> > Begin forwarded message:\n> > \n> > **From:** Bob Customer &lt;bob@customer.example&gt;\n> > \n> > **Date:** 8 December 2026\n> > \n> > Hold Reset.",
		},
		{
			name:   "a Gmail forward of attachments alone",
			html:   `<div dir="ltr"><br><div class="gmail_quote"><div dir="ltr" class="gmail_attr">---------- Forwarded message ---------<br>From: Bob Customer &lt;bob@customer.example&gt;<br>Date: Mon, Dec 8, 2026 at 10:00 AM<br>Subject: Manual<br></div><br><br></div></div>`,
			text:   "---------- Forwarded message ---------\nFrom: Bob Customer <bob@customer.example>\nDate: Mon, Dec 8, 2026 at 10:00 AM\nSubject: Manual\n",
			body:   "",
			source: bob,
		},
		{
			// Outlook writes the same block above a reply's quote: a reply keeps the mail it quotes.
			name:    "an Outlook on the web reply keeps its quote",
			subject: "RE: Kettle will not start",
			html: `<div>Fixed in the new firmware.</div><div id="appendonsend"></div><hr tabindex="-1"><div id="divRplyFwdMsg" dir="ltr"><font><b>From:</b> Bob Customer &lt;bob@customer.example&gt;<br>` +
				`<b>Sent:</b> Monday, December 8, 2026 10:00 AM<br><b>Subject:</b> Kettle will not start</font></div><div>It will not start. <div class="gmail_quote"><div class="gmail_attr">` +
				`---------- Forwarded message ---------<br>From: Carol &lt;carol@desk.example&gt;<br>Date: Sun, Dec 7, 2026<br></div>Older.</div></div>`,
			body: "Fixed in the new firmware.\n\n* * *\n\n**From:** Bob Customer &lt;bob@customer.example&gt;  \n**Sent:** Monday, December 8, 2026 10:00 AM  \n**Subject:** Kettle will not start\n\nIt will not start.\n\n---------- Forwarded message ---------  \nFrom: Carol &lt;carol@desk.example&gt;  \nDate: Sun, Dec 7, 2026\n\nOlder.",
		},
		{
			name:    "an Outlook for Windows reply in German keeps its quote",
			subject: "AW: Wasserkocher",
			html: `<div class="WordSection1"><p class="MsoNormal">Behoben.</p><div style="border:none;border-top:solid #E1E1E1 1.0pt"><p class="MsoNormal"><b>Von:</b> Bob Customer &lt;bob@customer.example&gt;<br>` +
				`<b>Gesendet:</b> Montag, 8. Dezember 2026 10:00<br><b>Betreff:</b> Wasserkocher</p></div><p class="MsoNormal">Er startet nicht.</p></div>`,
			body: "Behoben.\n\n**Von:** Bob Customer &lt;bob@customer.example&gt;  \n**Gesendet:** Montag, 8. Dezember 2026 10:00  \n**Betreff:** Wasserkocher\n\nEr startet nicht.",
		},
		{
			name:    "an Outlook plain-text reply keeps its quote",
			subject: "Re[2]: Kettle",
			text:    "Fixed.\n\n________________________________\nFrom: Bob Customer <bob@customer.example>\nSent: Monday, December 8, 2026 10:00 AM\n\nIt will not start.",
			body:    "Fixed.\n\n________________________________\nFrom: Bob Customer <bob@customer.example>\nSent: Monday, December 8, 2026 10:00 AM\n\nIt will not start.",
		},
		{
			name:    "an Outlook forward of a reply is a forward",
			subject: "FW: RE: Kettle will not start",
			html: `<div>Worth an article.</div><hr tabindex="-1"><div id="divRplyFwdMsg" dir="ltr"><font><b>From:</b> Bob Customer &lt;bob@customer.example&gt;<br>` +
				`<b>Sent:</b> Monday, December 8, 2026 10:00 AM<br><b>Subject:</b> RE: Kettle will not start</font></div><div>Hold Reset for five seconds.</div>`,
			body:   "Worth an article.\n\nHold Reset for five seconds.",
			source: &domain.KBArticleEmailSource{FromName: "Bob Customer", FromAddress: "bob@customer.example", Date: "Monday, December 8, 2026 10:00 AM"},
		},
		{
			name:    "Apple Mail text that starts with lines like labels",
			subject: "Fwd: Kettle",
			html: `<div dir="auto">Worth an article.<br id="lineBreakAtBeginningOfSignature"><div dir="ltr"><br><blockquote type="cite">` +
				`<div dir="ltr">Begin forwarded message:</div><br class="Apple-interchange-newline">` +
				`<div style="margin: 0px;"><span style="font-family: -webkit-system-font;"><b>From: </b></span><span style="font-family: -webkit-system-font;">Bob Customer &lt;<a href="mailto:bob@customer.example">bob@customer.example</a>&gt;<br></span></div>` +
				`<div style="margin: 0px;"><span><b>Subject: </b></span><span><b>Kettle will not start</b><br></span></div>` +
				`<div style="margin: 0px;"><span><b>Date: </b></span><span>8 December 2026 at 10:00:00 GMT<br></span></div>` +
				`<div style="margin: 0px;"><span><b>To: </b></span><span>Support &lt;support@desk.example&gt;<br></span></div><br>` +
				`<div dir="ltr">Problem: the kettle will not start after descaling.</div><div dir="ltr">Fix: hold Reset for five seconds.</div><div>Thanks, Bob</div></blockquote></div></div>`,
			body:   "Worth an article.\n\nProblem: the kettle will not start after descaling.\n\nFix: hold Reset for five seconds.\n\nThanks, Bob",
			source: &domain.KBArticleEmailSource{FromName: "Bob Customer", FromAddress: "bob@customer.example", Date: "8 December 2026 at 10:00:00 GMT"},
		},
		{
			name:    "a Word bordered block of bold labels that is not a forward",
			subject: "Kettle",
			html: `<div class="WordSection1"><p class="MsoNormal">Steps we found.</p><div style="border:none;border-top:solid #E1E1E1 1.0pt;padding:3.0pt 0cm 0cm 0cm">` +
				`<p class="MsoNormal"><b>Problem:</b> the kettle stops<br><b>Fix:</b> hold Reset five seconds</p></div><p class="MsoNormal">More text.</p></div>`,
			body: "Steps we found.\n\n**Problem:** the kettle stops  \n**Fix:** hold Reset five seconds\n\nMore text.",
		},
		{
			name:    "a Word bordered signature",
			subject: "Kettle",
			html: `<div class="WordSection1"><p class="MsoNormal">Please add this.</p><div style="border:none;border-top:solid #E1E1E1 1.0pt;padding:3.0pt 0cm 0cm 0cm">` +
				`<p class="MsoNormal"><b>Tel:</b> +1 555 0100<br><b>Email:</b> ann@desk.example</p></div></div>`,
			body: "Please add this.\n\n**Tel:** +1 555 0100  \n**Email:** ann@desk.example",
		},
		{
			name:    "a plain-text reply keeps its Original Message",
			subject: "RE: Kettle",
			text:    "Fixed.\n\n-----Original Message-----\nFrom: Bob Customer <bob@customer.example>\nSent: Monday, December 8, 2026 10:00 AM\nTo: Support <support@desk.example>\nSubject: Kettle\n\nIt will not start.",
			body:    "Fixed.\n\n-----Original Message-----\nFrom: Bob Customer <bob@customer.example>\nSent: Monday, December 8, 2026 10:00 AM\nTo: Support <support@desk.example>\nSubject: Kettle\n\nIt will not start.",
		},
		{
			name:    "Outlook for Windows in Spanish",
			subject: "RV: Hervidor",
			html: `<div class="WordSection1"><div style="border:none;border-top:solid #E1E1E1 1.0pt"><p class="MsoNormal"><b>De:</b> Bob &lt;bob@customer.example&gt;<br>` +
				`<b>Enviado el:</b> lunes, 8 de diciembre de 2026 10:00<br><b>Para:</b> Support<br><b>Asunto:</b> Hervidor</p></div><p class="MsoNormal">Texto.</p></div>`,
			body:   "Texto.",
			source: &domain.KBArticleEmailSource{FromName: "Bob", FromAddress: "bob@customer.example", Date: "lunes, 8 de diciembre de 2026 10:00"},
		},
		{
			name:    "Outlook on the web in Japanese",
			subject: "FW: x",
			html:    `<div>note</div><hr><div id="divRplyFwdMsg"><b>差出人:</b> Bob &lt;bob@customer.example&gt;<br><b>送信日時:</b> 2026年12月8日 10:00<br><b>宛先:</b> s<br><b>件名:</b> x</div><div>body</div>`,
			body:    "note\n\nbody",
			source:  &domain.KBArticleEmailSource{FromName: "Bob", FromAddress: "bob@customer.example", Date: "2026年12月8日 10:00"},
		},
		{
			name:    "Outlook on the web in Polish",
			subject: "PD: x",
			html:    `<div>note</div><hr><div id="divRplyFwdMsg"><b>Od:</b> Bob &lt;bob@customer.example&gt;<br><b>Wysłane:</b> poniedziałek, 8 grudnia 2026 10:00<br><b>Do:</b> s<br><b>Temat:</b> x</div><div>body</div>`,
			body:    "note\n\nbody",
			source:  &domain.KBArticleEmailSource{FromName: "Bob", FromAddress: "bob@customer.example", Date: "poniedziałek, 8 grudnia 2026 10:00"},
		},
		{
			// A block whose date label no table knows stays in the text: its date is not lost.
			name:    "a forward whose date label is unknown keeps its block",
			subject: "Fwd: x",
			text:    "---------- Forwarded message ---------\nFrom: Bob <bob@customer.example>\nWhenever: Mon, Dec 8\n\nBody.",
			body:    "---------- Forwarded message ---------\nFrom: Bob <bob@customer.example>\nWhenever: Mon, Dec 8\n\nBody.",
		},
		{
			name:    "a plain-text header with a folded line",
			subject: "Fwd: x",
			text:    "---------- Forwarded message ---------\nFrom: Bob <bob@customer.example>\nDate: Mon, Dec 8, 2026 at 10:00 AM\nSubject: x\nTo: <a@x.example>, <b@x.example>,\n <c@x.example>\n\nBody.",
			body:    "Body.",
			source:  &domain.KBArticleEmailSource{FromName: "Bob", FromAddress: "bob@customer.example", Date: "Mon, Dec 8, 2026 at 10:00 AM"},
		},
		{
			name: "a mail with From: lines of its own",
			text: "Customers write to us like this:\n\nFrom: Bob Customer <bob@customer.example>\nDate: Monday\n\nAnswer them the same day.",
			body: "Customers write to us like this:\n\nFrom: Bob Customer <bob@customer.example>\nDate: Monday\n\nAnswer them the same day.",
		},
		{
			name: "dashes not followed by a header",
			text: "Step one\n---------- Notes ----------\nKeep the lid closed.",
			body: "Step one\n---------- Notes ----------\nKeep the lid closed.",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			parsed := email.Inbound{Subject: c.subject, Body: c.text, BodyHTML: c.html}
			if c.html != "" {
				parsed.BodyHTML = "<html><head><style>p{}</style></head><body>" + c.html + "</body></html>"
				if c.text == "" {
					parsed.Body = "the plain part is not read when there is HTML"
				}
			}
			body, source, err := kbEmailBody(parsed)
			if err != nil {
				t.Fatal(err)
			}
			if body != c.body {
				t.Errorf("body =\n%q\nwant\n%q", body, c.body)
			}
			switch {
			case c.source == nil && source != nil:
				t.Errorf("source = %+v, want none", *source)
			case c.source != nil && source == nil:
				t.Errorf("source = none, want %+v", *c.source)
			case c.source != nil && *source != *c.source:
				t.Errorf("source = %+v, want %+v", *source, *c.source)
			}
		})
	}
}

// The source keeps at most domain.MaxKBEmailSourceDate characters of the date, and an address only
// when it is one.
func TestKBEmailForwardSourceIsBounded(t *testing.T) {
	long := ""
	for range 150 {
		long += "é"
	}
	_, source := kbForwardPlain("---------- Forwarded message ---------\nFrom: Bob <not an address>\nDate: " + long + "\n\nText")
	if source != nil {
		t.Fatalf("a header without an address = %+v, want none", *source)
	}
	_, source = kbForwardPlain("---------- Forwarded message ---------\nFrom: Bob <bob@customer.example>\nDate: " + long + "\n\nText")
	if source == nil || len([]rune(source.Date)) != domain.MaxKBEmailSourceDate || source.FromName != "Bob" {
		t.Fatalf("source = %+v, want the date cut to %d characters", source, domain.MaxKBEmailSourceDate)
	}
}

func TestKBReplySubjectIsTheFirstPrefix(t *testing.T) {
	for subject, want := range map[string]bool{"Re: Kettle": true, "RE: Kettle": true, "AW: Kettle": true, "Sv: Kettle": true, "Re[2]: Kettle": true,
		"回复：Kettle": true, "Fwd: Re: Kettle": false, "FW: Kettle": false, "Kettle": false, "Reset: how to": false, "": false} {
		if got := kbReplySubject(subject); got != want {
			t.Errorf("kbReplySubject(%q) = %v, want %v", subject, got, want)
		}
	}
}
