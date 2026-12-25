package helpchat

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"html/template"
	"log"

	"github.com/colliedesk/colliedesk/server/internal/channels"
)

// The end user's side of the chat: its page, the script and style sheet the page and an article's chat
// box load, and the script a company's site loads (the widget). They are the help center's own files:
// no other origin, no inline script or style, and every DOM write through textContent (Trusted Types).

//go:embed web/chat.js web/chat.css web/widget.js web/page.html web/article.html
var web embed.FS

// File is one of the chat's files, with a version that names its bytes.
type File struct {
	Body        []byte
	ContentType string
	Version     string
}

var files = func() map[string]File {
	out := map[string]File{}
	for name, kind := range map[string]string{"chat.js": "text/javascript; charset=utf-8", "chat.css": "text/css; charset=utf-8", "widget.js": "text/javascript; charset=utf-8"} {
		body, err := web.ReadFile("web/" + name)
		if err != nil {
			panic(err)
		}
		sum := sha256.Sum256(body)
		out[name] = File{Body: body, ContentType: kind, Version: hex.EncodeToString(sum[:6])}
	}
	return out
}()

var (
	page    = template.Must(template.ParseFS(web, "web/page.html"))
	article = template.Must(template.ParseFS(web, "web/article.html"))
)

// Asset is one of the chat's files by name: chat.js, chat.css or widget.js.
func Asset(name string) (File, bool) {
	file, ok := files[name]
	return file, ok
}

// Page is the chat page: the help center's look, the reader's language and the page's own words in it,
// whether a site frames it, and what chat.js needs (JSON).
type Page struct {
	Look          channels.HelpCenterLook
	Lang          string
	Title         string
	Words         PageWords
	Embed         bool
	Config        string
	Script, Style string
}

// PageWords are the words the page shows before chat.js runs, or without it.
type PageWords struct{ Skip, NeedsJS, SearchArticles, OrGoBackTo string }

// RenderPage renders the chat page.
func RenderPage(p Page) []byte {
	var out bytes.Buffer
	if err := page.Execute(&out, p); err != nil {
		log.Printf("help chat: render the chat page: %v", err)
		return []byte("<!doctype html><title>Error</title><p>This page could not be shown.</p>")
	}
	return out.Bytes()
}

// ArticlePage is an article in the chat's frame (/chat/articles/{number}?embed=1): the help center's
// look, the article as its page renders it, Back to the chat and the article on the help center. It runs
// no script.
type ArticlePage struct {
	Look                channels.HelpCenterLook
	Lang, Style         string
	Title, Collection   string
	Updated, UpdatedISO string
	Body                template.HTML
	Back, Page          string
	Words               ArticleWords
}

// ArticleWords are the frame's words around the article.
type ArticleWords struct{ BackToChat, Updated, OpenInHelpCenter, OpensNewTab string }

// RenderArticle renders an article in the chat's frame.
func RenderArticle(p ArticlePage) []byte {
	var out bytes.Buffer
	if err := article.Execute(&out, p); err != nil {
		log.Printf("help chat: render an article in the frame: %v", err)
		return []byte("<!doctype html><title>Error</title><p>This page could not be shown.</p>")
	}
	return out.Bytes()
}
