package email

import (
	"encoding/base64"
	"io"
	"mime/quotedprintable"
	"regexp"
	"strings"
)

const (
	// maxFileBytes bounds one decoded part; the request body is already capped at 25 MiB.
	maxFileBytes = 25 << 20
	// maxInlineImageBytes bounds the images embedded into the HTML original as data: URIs.
	maxInlineImageBytes = 5 << 20
)

// File is one attachment, inline image or embedded message, decoded from its transfer encoding.
type File struct {
	Filename    string
	ContentType string
	ContentID   string
	Inline      bool
	// Embedded is true when inlineImages wrote this part into the HTML as a data: URI, so the message
	// already shows it.
	Embedded bool
	Data     []byte
}

func decodeFile(encoding string, body io.Reader) []byte {
	reader := io.LimitReader(body, maxFileBytes)
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		reader = base64.NewDecoder(base64.StdEncoding, newlineStripper{reader})
	case "quoted-printable":
		reader = quotedprintable.NewReader(reader)
	}
	data, _ := io.ReadAll(reader)
	return data
}

var cidPattern = regexp.MustCompile(`(?i)cid:([^"'\s)>]+)`)

// inlineImages points cid: references in the HTML original at the matching image as a data: URI, so
// the sandboxed original shows inline images without loading anything from the network. References
// to missing or non-image parts, or beyond the size budget, are removed. Every reference spends the
// budget, a repeat of an image already embedded too: each one copies the whole data: URI into the HTML.
func inlineImages(html string, files []File) string {
	byID := make(map[string]*File, len(files))
	for i := range files {
		if files[i].ContentID != "" {
			byID[strings.ToLower(files[i].ContentID)] = &files[i]
		}
	}
	budget := maxInlineImageBytes
	encoded := map[string]string{}
	return cidPattern.ReplaceAllStringFunc(html, func(reference string) string {
		id := strings.ToLower(cidPattern.FindStringSubmatch(reference)[1])
		file, ok := byID[id]
		if !ok || !strings.HasPrefix(file.ContentType, "image/") || len(file.Data) > budget {
			return ""
		}
		budget -= len(file.Data)
		if _, ok := encoded[id]; !ok {
			file.Embedded = true
			encoded[id] = "data:" + file.ContentType + ";base64," + base64.StdEncoding.EncodeToString(file.Data)
		}
		return encoded[id]
	})
}

func contentID(value string) string {
	return strings.Trim(strings.TrimSpace(value), "<>")
}
