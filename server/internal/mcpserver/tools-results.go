package mcpserver

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

func resultsGet(c *call, arguments map[string]any) (any, error) {
	path, _ := c.atHelpCenter("/api/v1/results", arguments)
	var page json.RawMessage
	if err := c.get(path, nil, &page); err != nil {
		return nil, err
	}
	return map[string]any{"results": page}, nil
}

func resultsShareLinkGet(c *call, _ map[string]any) (any, error) {
	var state json.RawMessage
	if err := c.get("/api/v1/results/share-link", nil, &state); err != nil {
		return nil, err
	}
	return state, nil
}

func resultsShareLinkCreate(c *call, _ map[string]any) (any, error) {
	out, err := passOn(c, http.MethodPost, "/api/v1/results/share-link", nil)
	if err != nil {
		return nil, err
	}
	out["next"] = "Anyone with url sees the results page's totals without signing in; the old link stopped working. Give it to the person you work for; revoke it with colliedesk_results_share_link_revoke."
	return out, nil
}

func resultsShareLinkRevoke(c *call, _ map[string]any) (any, error) {
	var state json.RawMessage
	if err := c.send(http.MethodDelete, "/api/v1/results/share-link", nil, &state); err != nil {
		return nil, err
	}
	return state, nil
}

func resultsReport(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		From     string `json:"from"`
		To       string `json:"to"`
		CSV      bool   `json:"csv"`
		TagLimit int    `json:"tag_limit"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	values := url.Values{}
	for key, value := range map[string]string{"from": args.From, "to": args.To} {
		if value != "" {
			values.Set(key, value)
		}
	}
	if !args.CSV {
		// The API answers one group a call: the total and the team, then the tags.
		var report, tags map[string]json.RawMessage
		values.Set("group", "agent")
		if err := c.get(resultsReportPath, values, &report); err != nil {
			return nil, err
		}
		values.Set("group", "tag")
		if args.TagLimit > 0 {
			values.Set("tag_limit", strconv.Itoa(args.TagLimit))
		}
		if err := c.get(resultsReportPath, values, &tags); err != nil {
			return nil, err
		}
		report["by_tag"], report["tags_total"] = tags["by_tag"], tags["tags_total"]
		delete(report, "group")
		return map[string]any{"report": report,
			"next": `To list the conversations behind a count, call colliedesk_inbox_search with report "<metric>:<from>:<to>" and :agent:<id>, :unassigned, :tag:<id> or :untagged for a row.`}, nil
	}
	path := resultsReportCSVPath
	if encoded := values.Encode(); encoded != "" {
		path += "?" + encoded
	}
	_, body, err := c.download(path, inlineFilesLimit+1)
	if err != nil {
		return nil, err
	}
	if len(body) > inlineFilesLimit {
		return nil, &toolError{"This report fills more than " + inlineFilesLimitWords + " of CSV, too large for one answer. Call it without csv (at most 200 tags), or give the person you work for the path " + path + " on this Colliedesk to download it."}
	}
	text := bytes.TrimPrefix(body, []byte("\xEF\xBB\xBF"))
	records, err := csv.NewReader(bytes.NewReader(text)).ReadAll()
	if err != nil || len(records) == 0 {
		return nil, fmt.Errorf("read the team report export: %w", err)
	}
	return map[string]any{"csv": string(text), "rows": len(records) - 1, "download_path": path,
		"next": "download_path is a path on this Colliedesk: put the address the person opens Colliedesk at in front of it; it downloads the file while they are signed in."}, nil
}
