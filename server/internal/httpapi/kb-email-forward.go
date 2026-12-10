package httpapi

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A forward to the knowledge base address carries, above the forwarded text, the block a mail program
// writes to name the original mail: an opening line, then From, Date (or Sent), Subject and To. The draft
// keeps the forwarded text and the note above it; the block's sender and date become the article's
// email source. The block is found by the structure Gmail, Outlook and Apple Mail give it, so the
// language of its labels does not matter there, and in plain text only after an opening line those
// programs write. Only the outermost block goes: the blocks of a forwarded thread inside it are its text.
// A mail with no such block is left as it is, with no source.

// Labels of the forwarded-header lines that hold the date and the sender, lower case, per language a
// mail program writes; another language is one more entry. A block is cut only when its date is found
// here, so a language missing from the table keeps its block in the text rather than lose the date.
var (
	kbForwardDateLabels = []string{
		"date", "sent", // en
		"envoyé", "date d'envoi", "envoyé le", // fr
		"datum", "gesendet", // de, nl, sv
		"fecha", "enviado", "enviado el", // es, pt
		"data", "enviada", "inviato", // pt, it, pl
		"verzonden", "skickat", "sendt", "lähetetty", // nl, sv, da/no, fi
		"wysłane", "wysłano", "odesláno", "отправлено", "дата", "gönderildi", "tarih", // pl, cs, ru, tr
		"送信日時", "日付", "发送时间", "日期", "時間", "보낸 날짜", "날짜", // ja, zh, ko
		"ngày", "đã gửi", "ngày gửi", // vi
	}
	kbForwardFromLabels = []string{
		"from", "de", "von", "da", "van", "från", "fra", "lähettäjä", "od", "от", "kimden",
		"差出人", "发件人", "寄件者", "보낸 사람", "từ",
	}
)

// Subject prefixes a mail program puts before a reply's subject, per language, lower case and
// without the colon. Outlook writes the same header block above a reply's quote as above a forward,
// so a mail whose subject starts with one is a reply and keeps it.
var kbReplySubjectPrefixes = []string{
	"re",       // en and most others
	"aw",       // de
	"sv",       // sv, da, no
	"antw",     // nl
	"r", "rif", // it
	"res",           // pt
	"odp",           // pl
	"vs",            // fi
	"ynt",           // tr
	"trả lời", "tl", // vi
	"回复", "答复", "回覆", // zh
}

// kbReplySubject reports whether subject is a reply's: its first prefix is one of
// kbReplySubjectPrefixes. "Fw: Re: …" is a forward of a reply.
func kbReplySubject(subject string) bool {
	subject = strings.TrimSpace(strings.ReplaceAll(subject, "：", ":"))
	colon := strings.Index(subject, ":")
	if colon <= 0 {
		return false
	}
	prefix := strings.ToLower(strings.TrimSpace(subject[:colon]))
	if open := strings.Index(prefix, "["); open > 0 && strings.HasSuffix(prefix, "]") {
		prefix = strings.TrimSpace(prefix[:open]) // Re[2]:
	}
	return slices.Contains(kbReplySubjectPrefixes, prefix)
}

// Opening lines of Apple Mail's forward, per language, lower case and without the colon.
var kbForwardAppleOpeners = []string{
	"begin forwarded message",               // en
	"début du message réexpédié",            // fr
	"anfang der weitergeleiteten nachricht", // de
	"inicio del mensaje reenviado",          // es
	"início da mensagem reencaminhada",      // pt
	"inizio messaggio inoltrato",            // it
	"begin doorgestuurd bericht",            // nl
	"bắt đầu thư được chuyển tiếp",          // vi
}

var (
	// kbForwardLabelLine is "Label: value"; the label is one to four words, and French puts a space
	// before the colon.
	kbForwardLabelLine = regexp.MustCompile(`^([\p{L}'’]+(?:[ \-][\p{L}'’]+){0,3})\s?:\s*(.*)$`)
	// kbForwardDashes is Gmail's opening line, "---------- Forwarded message ---------" in any language.
	kbForwardDashes = regexp.MustCompile(`^-{5,}\s*\S.*\S\s*-{5,}$`)
	// kbForwardRule is Outlook's plain-text opening line.
	kbForwardRule = regexp.MustCompile(`^_{20,}$`)
	kbForwardAddr = regexp.MustCompile(`^[^\s@<>"]+@[^\s@<>"]+\.[^\s@<>"]+$`)
)

const (
	maxKBForwardName = 200
	maxKBForwardAddr = 254
)

// kbForwardHeader reads the lines of a forwarded-header block: the original sender from the first line
// with a label, the date from the line whose label names a date. It is nil when the lines are not such
// a block: fewer than two labelled lines, no date label kbForwardDateLabels knows, or a first line
// that has no address (with needAddress) or neither an address nor a sender label.
func kbForwardHeader(lines []string, needAddress bool) *domain.KBArticleEmailSource {
	source := &domain.KBArticleEmailSource{}
	labelled, fromLabel := 0, false
	for _, line := range lines {
		match := kbForwardLabelLine.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		label, value := strings.ToLower(strings.TrimSpace(match[1])), strings.TrimSpace(match[2])
		if labelled == 0 {
			source.FromName, source.FromAddress = kbForwardSender(value)
			fromLabel = slices.Contains(kbForwardFromLabels, label)
		} else if source.Date == "" && slices.Contains(kbForwardDateLabels, label) {
			source.Date = kbForwardCut(value, domain.MaxKBEmailSourceDate)
		}
		labelled++
	}
	if labelled < 2 || source.Date == "" || (source.FromAddress == "" && (needAddress || !fromLabel)) {
		return nil
	}
	return source
}

// kbForwardSender splits `Name <address>`, `"Name" <address>`, `<address>`, Outlook's
// `Name [mailto:address]` or a bare address. An address that is not one is left empty.
func kbForwardSender(value string) (string, string) {
	value = strings.TrimSpace(value)
	name, address := value, ""
	if open, end := strings.LastIndex(value, "<"), strings.LastIndex(value, ">"); open >= 0 && end > open {
		name, address = value[:open], value[open+1:end]
	} else if open, end := strings.LastIndex(value, "[mailto:"), strings.LastIndex(value, "]"); open >= 0 && end > open {
		name, address = value[:open], value[open+len("[mailto:"):end]
	} else if kbForwardAddr.MatchString(value) {
		name, address = "", value
	}
	address = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(address), "mailto:"))
	if !kbForwardAddr.MatchString(address) || len(address) > maxKBForwardAddr {
		address = ""
	}
	name = strings.TrimSpace(strings.Trim(strings.TrimSpace(name), `"'`))
	if strings.EqualFold(name, address) {
		name = ""
	}
	return kbForwardCut(name, maxKBForwardName), address
}

func kbForwardCut(value string, most int) string {
	if utf8.RuneCountInString(value) > most {
		value = strings.TrimSpace(string([]rune(value)[:most]))
	}
	return value
}

// kbForwardPlain cuts the outermost forwarded-header block out of a plain-text mail: an opening line
// (Gmail's dashes, Apple Mail's "Begin forwarded message:", or Outlook's rule followed at once by a
// labelled line), then labelled lines, with the indented lines that continue one, up to the first
// blank or unlabelled line.
func kbForwardPlain(text string) (string, *domain.KBArticleEmailSource) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		rule := kbForwardRule.MatchString(trimmed)
		if !rule && !kbForwardDashes.MatchString(trimmed) && !kbForwardAppleOpener(trimmed) {
			continue
		}
		start := i + 1
		if !rule {
			for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
				start++
			}
		}
		end := start
		for end < len(lines) && (kbForwardLabelLine.MatchString(strings.TrimSpace(lines[end])) ||
			(end > start && strings.TrimSpace(lines[end]) != "" && strings.TrimLeft(lines[end], " \t") != lines[end])) {
			end++
		}
		source := kbForwardHeader(lines[start:end], true)
		if source == nil {
			continue
		}
		for end < len(lines) && strings.TrimSpace(lines[end]) == "" {
			end++
		}
		before := strings.TrimRight(strings.Join(lines[:i], "\n"), " \t\n")
		after := strings.Join(lines[end:], "\n")
		if before == "" {
			return strings.TrimSpace(after), source
		}
		return strings.TrimSpace(before + "\n\n" + after), source
	}
	return text, nil
}

func kbForwardAppleOpener(line string) bool {
	line = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ":")))
	return slices.Contains(kbForwardAppleOpeners, line)
}

// kbForwardHTML removes the outermost forwarded-header block from a mail's HTML body, in document
// order and outside any quote, and returns its sender and date; nil, with the body untouched, when
// there is none.
func kbForwardHTML(body *html.Node) *domain.KBArticleEmailSource {
	var found *domain.KBArticleEmailSource
	var walk func(*html.Node) bool
	walk = func(node *html.Node) bool {
		if node.Type == html.ElementNode {
			if source := kbForwardCutHTML(node); source != nil {
				found = source
				return true
			}
			// A quote that is not a forward is a reply's history: a forward quoted there is not this mail's.
			if node.DataAtom == atom.Blockquote {
				return false
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if walk(child) {
				return true
			}
		}
		return false
	}
	walk(body)
	return found
}

// kbForwardCutHTML removes node when it is the header block of a Gmail, Outlook or Apple Mail
// forward, and returns the block's sender and date.
func kbForwardCutHTML(node *html.Node) *domain.KBArticleEmailSource {
	switch {
	case node.DataAtom == atom.Div && kbHasClass(node, "gmail_attr"):
		// Gmail: the attribution line of a reply ("On …, X wrote:") has no dashes and stays.
		lines := kbNodeLines(node)
		if len(lines) == 0 || !kbForwardDashes.MatchString(lines[0]) {
			return nil
		}
		source := kbForwardHeader(lines[1:], true)
		if source != nil {
			node.Parent.RemoveChild(node)
		}
		return source
	case node.DataAtom == atom.Div && kbAttr(node, "id") == "divRplyFwdMsg":
		// Outlook on the web: the block, with the rule and the empty marker Outlook puts before it.
		source := kbForwardHeader(kbNodeLines(node), false)
		if source == nil {
			return nil
		}
		for previous := kbPreviousElement(node); previous != nil && (previous.DataAtom == atom.Hr || kbAttr(previous, "id") == "appendonsend"); previous = kbPreviousElement(node) {
			previous.Parent.RemoveChild(previous)
		}
		node.Parent.RemoveChild(node)
		return source
	case node.DataAtom == atom.Div && kbOutlookDesktopBlock(node):
		// Outlook for Windows writes Word HTML: the block is a div with a top border whose labels are bold.
		source := kbForwardHeader(kbNodeLines(node), false)
		if source == nil || kbBoldLabels(node) < 2 {
			return nil
		}
		kbRemoveWordBlock(node)
		return source
	case node.DataAtom == atom.Blockquote && strings.EqualFold(kbAttr(node, "type"), "cite"):
		return kbForwardApple(node)
	}
	return nil
}

// kbRemoveWordBlock removes Outlook's header block with the div that only wraps it, and the empty
// paragraph Word writes on each side of it, which would stay in the draft as lines of a lone space.
func kbRemoveWordBlock(node *html.Node) {
	for node.Parent != nil && node.Parent.DataAtom == atom.Div && kbNextContent(node.Parent.FirstChild) == node && kbNextContent(node.NextSibling) == nil {
		node = node.Parent
	}
	for _, side := range []*html.Node{kbPreviousElement(node), kbNextElement(node)} {
		if side != nil && side.DataAtom == atom.P && len(kbNodeLines(side)) == 0 && findElement(side, atom.Img) == nil {
			side.Parent.RemoveChild(side)
		}
	}
	node.Parent.RemoveChild(node)
}

// kbForwardApple handles Apple Mail's forward: "Begin forwarded message:" inside the quote (or just
// before it), then one element per labelled line. The opening line and the labelled lines go, and the
// quote is unwrapped, so the forwarded text is not a quote in the draft. A reply's quote has no opening
// line and stays.
func kbForwardApple(quote *html.Node) *domain.KBArticleEmailSource {
	var opener *html.Node
	child := kbNextContent(quote.FirstChild)
	if child != nil && kbForwardAppleOpener(kbNodeText(child)) {
		opener, child = child, kbNextContent(child.NextSibling)
	} else if previous := kbPreviousElement(quote); previous != nil && kbForwardAppleOpener(kbNodeText(previous)) {
		opener = previous
	} else {
		return nil
	}
	// One element per labelled line, each starting with its bold label, one after another: a <br> or
	// a line of another kind ends the block, so text that starts "Problem: …" stays.
	var labelled []*html.Node
	var lines []string
	for child != nil {
		text := strings.TrimSpace(kbNodeText(child))
		if child.Type != html.ElementNode || !kbForwardLabelLine.MatchString(text) || kbBoldLabels(child) == 0 {
			break
		}
		labelled, lines = append(labelled, child), append(lines, text)
		child = child.NextSibling
		for child != nil && child.Type == html.TextNode && strings.TrimSpace(child.Data) == "" {
			child = child.NextSibling
		}
	}
	source := kbForwardHeader(lines, true)
	if source == nil {
		return nil
	}
	// The blank lines and <br>s between the opening line, the labels and the text go with them.
	var stop *html.Node
	if len(labelled) > 0 {
		stop = labelled[len(labelled)-1].NextSibling
	}
	for stop != nil && kbBlank(stop) {
		stop = stop.NextSibling
	}
	if opener.Parent != quote {
		opener.Parent.RemoveChild(opener)
	}
	for item := quote.FirstChild; item != nil && item != stop; {
		next := item.NextSibling
		quote.RemoveChild(item)
		item = next
	}
	parent := quote.Parent
	for item := quote.FirstChild; item != nil; {
		next := item.NextSibling
		quote.RemoveChild(item)
		parent.InsertBefore(item, quote)
		item = next
	}
	parent.RemoveChild(quote)
	return source
}

// kbNodeLines is the text of node, a line per <br> and per block element, without empty lines.
func kbNodeLines(node *html.Node) []string {
	var text strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch {
		case n.Type == html.TextNode:
			text.WriteString(strings.ReplaceAll(n.Data, " ", " "))
		case n.Type == html.ElementNode && n.DataAtom == atom.Br:
			text.WriteString("\n")
		case n.Type == html.ElementNode:
			block := slices.Contains([]atom.Atom{atom.Div, atom.P, atom.Li, atom.Tr, atom.Blockquote, atom.H1, atom.H2, atom.H3, atom.H4}, n.DataAtom)
			if block {
				text.WriteString("\n")
			}
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
			if block {
				text.WriteString("\n")
			}
		}
	}
	walk(node)
	var lines []string
	for _, line := range strings.Split(text.String(), "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func kbNodeText(node *html.Node) string {
	return strings.Join(kbNodeLines(node), " ")
}

func kbAttr(node *html.Node, key string) string {
	for _, attribute := range node.Attr {
		if attribute.Key == key {
			return attribute.Val
		}
	}
	return ""
}

func kbHasClass(node *html.Node, class string) bool {
	return slices.Contains(strings.Fields(kbAttr(node, "class")), class)
}

// kbOutlookDesktopBlock is a div whose style draws a solid top border and no other border, as Word
// HTML draws the line above a forwarded or replied-to header.
func kbOutlookDesktopBlock(node *html.Node) bool {
	style := strings.ToLower(strings.Join(strings.Fields(kbAttr(node, "style")), ""))
	return strings.Contains(style, "border-top:solid")
}

// kbBoldLabels counts the bold "Label:" runs the block starts its lines with.
func kbBoldLabels(node *html.Node) int {
	count := 0
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.DataAtom == atom.B || n.DataAtom == atom.Strong) && strings.HasSuffix(strings.TrimSpace(kbNodeText(n)), ":") {
			count++
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return count
}

// kbBlank is a <br> or a text node of white space.
func kbBlank(node *html.Node) bool {
	return (node.Type == html.ElementNode && node.DataAtom == atom.Br) ||
		(node.Type == html.TextNode && strings.TrimSpace(strings.ReplaceAll(node.Data, " ", " ")) == "")
}

// kbNextContent is node or the first sibling after it that is not blank.
func kbNextContent(node *html.Node) *html.Node {
	for node != nil && kbBlank(node) {
		node = node.NextSibling
	}
	return node
}

// kbPreviousElement is the element before node, past blank siblings; nil when text comes first.
func kbPreviousElement(node *html.Node) *html.Node {
	for previous := node.PrevSibling; previous != nil; previous = previous.PrevSibling {
		if kbBlank(previous) {
			continue
		}
		if previous.Type == html.ElementNode {
			return previous
		}
		return nil
	}
	return nil
}

// kbNextElement is the element after node, past blank siblings; nil when text comes first.
func kbNextElement(node *html.Node) *html.Node {
	next := kbNextContent(node.NextSibling)
	if next == nil || next.Type != html.ElementNode {
		return nil
	}
	return next
}
