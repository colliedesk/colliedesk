package mcpserver

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type timeEntryOut struct {
	ID                       string     `json:"id"`
	Agent                    *personOut `json:"agent,omitempty"`
	Minutes                  int        `json:"minutes"`
	Billable                 bool       `json:"billable"`
	ExecutedAt               string     `json:"executed_at"`
	UpdatedAt                string     `json:"updated_at,omitempty"`
	Via                      string     `json:"via,omitempty"`
	Imported                 bool       `json:"imported"`
	Editable                 bool       `json:"editable"`
	UntrustedCustomerContent struct {
		AgentName string `json:"agent_name,omitempty"`
		Note      string `json:"note,omitempty"`
	} `json:"untrusted_customer_content"`
}

func timeEntryRow(agents map[string]restAgent, entry restTimeEntry) timeEntryOut {
	row := timeEntryOut{ID: entry.ID, Agent: person(agents, entry.AgentID), Minutes: entry.Minutes, Billable: entry.Billable,
		ExecutedAt: utc(entry.ExecutedAt), Imported: entry.Imported, Editable: entry.Editable}
	if entry.UpdatedAt != nil {
		row.UpdatedAt = utc(*entry.UpdatedAt)
	}
	if entry.TokenLabel != nil {
		row.Via = *entry.TokenLabel
	}
	row.UntrustedCustomerContent.AgentName, row.UntrustedCustomerContent.Note = entry.AgentName, entry.Note
	return row
}

type restTimeList struct {
	Items        []restTimeEntry `json:"items"`
	DeletedCount int             `json:"deleted_count"`
}

func (l restTimeList) minutes() int {
	total := 0
	for _, entry := range l.Items {
		total += entry.Minutes
	}
	return total
}

func timeEntriesPath(conversationID string) string {
	return "/api/v1/conversations/" + url.PathEscape(conversationID) + "/time-entries"
}

func notFoundTimeEntry(conversationID, entryID string) string {
	return "No time entry " + entryID + " to act on in conversation " + conversationID + " of this workspace, or it is deleted. " +
		"List them with colliedesk_time_entries_list (deleted true for the deleted ones); restore one with colliedesk_time_entry_delete (restore true)."
}

func timeEntriesList(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ConversationID string `json:"conversation_id"`
		Deleted        bool   `json:"deleted"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	c.notFound = notFoundConversation(args.ConversationID)
	query := url.Values{}
	if args.Deleted {
		query.Set("deleted", "true")
	}
	var listed restTimeList
	if err := c.get(timeEntriesPath(args.ConversationID), query, &listed); err != nil {
		return nil, err
	}
	agents, err := c.agentsByID()
	if err != nil {
		return nil, err
	}
	entries := make([]timeEntryOut, 0, len(listed.Items))
	for _, entry := range listed.Items {
		entries = append(entries, timeEntryRow(agents, entry))
	}
	result := map[string]any{"conversation_id": args.ConversationID, "entries": entries, "total_minutes": listed.minutes(), "deleted_count": listed.DeletedCount}
	switch {
	case args.Deleted && len(entries) > 0:
		result["next"] = "These are deleted and count nowhere. Restore one with colliedesk_time_entry_delete (restore true)."
	case !args.Deleted && listed.DeletedCount > 0:
		result["next"] = "deleted_count entries are deleted: list them with deleted true, then restore one with colliedesk_time_entry_delete (restore true)."
	}
	return result, nil
}

// timeAfter is the answer after a write: the entry, and the conversation's time as it is now.
func timeAfter(c *call, conversationID string, entry restTimeEntry) (map[string]any, error) {
	var listed restTimeList
	if err := c.get(timeEntriesPath(conversationID), nil, &listed); err != nil {
		return nil, err
	}
	agents, err := c.agentsByID()
	if err != nil {
		return nil, err
	}
	return map[string]any{"conversation_id": conversationID, "entry": timeEntryRow(agents, entry),
		"total_minutes": listed.minutes(), "deleted_count": listed.DeletedCount}, nil
}

func timeEntrySave(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ConversationID string  `json:"conversation_id"`
		EntryID        string  `json:"entry_id"`
		Minutes        *int    `json:"minutes"`
		Note           *string `json:"note"`
		Billable       *bool   `json:"billable"`
		ExecutedAt     *string `json:"executed_at"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for _, field := range []string{"minutes", "note", "billable", "executed_at"} {
		if value, given := arguments[field]; given {
			body[field] = value
		}
	}
	method, path := http.MethodPost, timeEntriesPath(args.ConversationID)
	c.notFound = notFoundConversation(args.ConversationID)
	switch {
	case args.EntryID != "":
		if len(body) == 0 {
			return nil, &toolError{"Give what to change: minutes, note, billable or executed_at."}
		}
		method, path = http.MethodPatch, path+"/"+url.PathEscape(args.EntryID)
		c.notFound = notFoundTimeEntry(args.ConversationID, args.EntryID)
	case args.Minutes == nil:
		return nil, &toolError{"Give minutes (1 to 1440) to log time, or entry_id to change an entry."}
	}
	var entry restTimeEntry
	if err := c.send(method, path, body, &entry); err != nil {
		return nil, err
	}
	result, err := timeAfter(c, args.ConversationID, entry)
	if err != nil {
		return nil, err
	}
	delete(result, "deleted_count")
	return result, nil
}

func timeEntryDelete(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ConversationID string `json:"conversation_id"`
		EntryID        string `json:"entry_id"`
		Restore        bool   `json:"restore"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	c.notFound = notFoundTimeEntry(args.ConversationID, args.EntryID)
	method, path := http.MethodDelete, timeEntriesPath(args.ConversationID)+"/"+url.PathEscape(args.EntryID)
	if args.Restore {
		method, path = http.MethodPost, path+"/restore"
	}
	var entry restTimeEntry
	if err := c.send(method, path, nil, &entry); err != nil {
		return nil, err
	}
	return timeAfter(c, args.ConversationID, entry)
}

type restTimeTotals struct {
	Minutes         int `json:"minutes"`
	BillableMinutes int `json:"billable_minutes"`
	Entries         int `json:"entries"`
	Conversations   int `json:"conversations"`
}

type timeCompanyOut struct {
	restTimeTotals
	UntrustedCustomerContent struct {
		Company *string `json:"company"`
	} `json:"untrusted_customer_content"`
}

func timeEntriesExport(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		From     string  `json:"from"`
		To       string  `json:"to"`
		Company  *string `json:"company"`
		Billable *bool   `json:"billable"`
		Limit    int     `json:"limit"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if args.From != "" {
		query.Set("from", args.From)
	}
	if args.To != "" {
		query.Set("to", args.To)
	}
	if args.Company != nil {
		query.Set("company", *args.Company)
	}
	if args.Billable != nil {
		query.Set("billable", strconv.FormatBool(*args.Billable))
	}
	var report struct {
		From      string         `json:"from"`
		To        string         `json:"to"`
		Timezone  string         `json:"timezone"`
		Total     restTimeTotals `json:"total"`
		Companies []struct {
			Company *string `json:"company"`
			restTimeTotals
		} `json:"companies"`
		CompaniesTotal int `json:"companies_total"`
	}
	if err := c.get("/api/v1/time-entries/report", query, &report); err != nil {
		return nil, err
	}
	// The file covers the days the report read, also when none were asked for.
	query.Set("from", report.From)
	query.Set("to", report.To)
	path := "/api/v1/time-entries/export.csv?" + query.Encode()
	_, body, err := c.download(path, inlineFilesLimit+1)
	if err != nil {
		return nil, err
	}
	if len(body) > inlineFilesLimit {
		return nil, &toolError{"This time fills more than " + inlineFilesLimitWords + " of CSV, too large for one answer. Narrow from and to or give one company, " +
			"or give the person you work for the path " + path + " on this Colliedesk to download it all."}
	}
	records, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(body, []byte("\xEF\xBB\xBF")))).ReadAll()
	if err != nil || len(records) == 0 {
		return nil, fmt.Errorf("read the time export: %w", err)
	}
	limit := timeExportToolRows
	if args.Limit > 0 {
		limit = min(args.Limit, timeExportToolRows)
	}
	rows := records[1:]
	truncated := len(rows) > limit
	if truncated {
		rows = rows[:limit]
	}
	var text strings.Builder
	if err := csv.NewWriter(&text).WriteAll(append(records[:1:1], rows...)); err != nil {
		return nil, fmt.Errorf("write the time export: %w", err)
	}
	companies := make([]timeCompanyOut, len(report.Companies))
	for index, company := range report.Companies {
		companies[index].restTimeTotals = company.restTimeTotals
		companies[index].UntrustedCustomerContent.Company = company.Company
	}
	next := "download_path is a path on this Colliedesk: put the address the person opens Colliedesk at in front of it; it downloads the whole file while they are signed in."
	if report.CompaniesTotal > len(companies) {
		next = fmt.Sprintf("companies lists %d of %d, those with the most minutes: total counts them all, so take the others from the file, not from companies. ",
			len(companies), report.CompaniesTotal) + next
	}
	return map[string]any{"from": report.From, "to": report.To, "timezone": report.Timezone, "total": report.Total,
		"companies": companies, "companies_total": report.CompaniesTotal, "rows": len(rows), "truncated": truncated, "download_path": path,
		"untrusted_customer_content": map[string]any{"csv": text.String()},
		"next":                       next}, nil
}
