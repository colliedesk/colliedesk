package httpapi

import (
	"encoding/csv"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/results"
)

// reportCSVColumns are the columns of the team report's CSV (contracts/openapi.yaml exportResultsReport).
var reportCSVColumns = []string{"group", "name", "active", "created", "answered", "waiting", "first_response_median_seconds",
	"first_response_p90_seconds", "resolved", "resolution_median_seconds", "resolution_p90_seconds", "from", "to", "timezone", "resolved_from"}

// getResultsReport answers the team report of a period (docs/user/results.md "Team report").
func (a *API) getResultsReport(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	group := results.ReportByAgent
	switch query.Get("group") {
	case "", "agent":
	case "tag":
		group = results.ReportByTag
	default:
		writeError(response, http.StatusBadRequest, "invalid_request", "group is agent (the total and the team, the default) or tag (the tags).")
		return
	}
	tagLimit := results.MaxReportTags
	if raw := query.Get("tag_limit"); raw != "" && group != results.ReportByTag {
		writeError(response, http.StatusBadRequest, "invalid_request", "tag_limit bounds the tag rows: send it with group=tag, or leave it out.")
		return
	} else if raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > results.MaxReportTags {
			writeError(response, http.StatusBadRequest, "invalid_request", "tag_limit is a whole number from 1 to 200; leave it out for 200.")
			return
		}
		tagLimit = value
	}
	report, err := a.store.ReadReport(request.Context(), principal(request).Workspace.ID, query.Get("from"), query.Get("to"), group, tagLimit, a.now())
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, report)
}

// exportResultsReport sends the team report of a period as one CSV file: the total, every team member and
// every tag. The report is read whole first, so a refused period is a 400 before the file starts; a
// failure while writing aborts the response, so the download fails instead of ending in a short file.
func (a *API) exportResultsReport(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	who := principal(request)
	report, err := a.store.ReadReport(request.Context(), who.Workspace.ID, query.Get("from"), query.Get("to"), results.ReportWhole, 0, a.now())
	if err == nil && !report.Ready {
		// A file of zeros would read as a real report.
		err = results.ErrReportNotReady
	}
	if err != nil {
		writeStoreError(response, err)
		return
	}
	response.Header().Set("Content-Type", "text/csv; charset=utf-8")
	response.Header().Set("Content-Disposition", `attachment; filename="colliedesk-report-`+report.From+`-`+report.To+`.csv"`)
	if err := writeReportCSV(response, report); err != nil {
		slog.Error("team report export: write the file", "error", err, "workspace", who.Workspace.ID)
		panic(http.ErrAbortHandler)
	}
}

func writeReportCSV(response http.ResponseWriter, report results.Report) error {
	if _, err := response.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return err
	}
	writer := csv.NewWriter(response)
	period := []string{report.From, report.To, report.Timezone, report.ResolvedFrom.UTC().Format(time.RFC3339)}
	row := func(group, name, active string, n results.ReportNumbers) []string {
		return append([]string{group, spreadsheetText(name), active, strconv.Itoa(n.Created), strconv.Itoa(n.Answered), strconv.Itoa(n.Waiting),
			reportSeconds(n.FirstResponse.MedianSeconds), reportSeconds(n.FirstResponse.P90Seconds), strconv.Itoa(n.Resolved),
			reportSeconds(n.Resolution.MedianSeconds), reportSeconds(n.Resolution.P90Seconds)}, period...)
	}
	rows := [][]string{reportCSVColumns, row("total", "Total", "", report.Total)}
	for _, agent := range report.ByAgent {
		name := "Unassigned"
		if agent.Agent != nil {
			name = agent.Agent.Name
		}
		rows = append(rows, row("agent", name, strconv.FormatBool(agent.Active), agent.ReportNumbers))
	}
	for _, tag := range report.ByTag {
		name := "No tag"
		if tag.Tag != nil {
			name = tag.Tag.Name
		}
		rows = append(rows, row("tag", name, "", tag.ReportNumbers))
	}
	if err := writer.WriteAll(rows); err != nil {
		return err
	}
	if err := http.NewResponseController(response).Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return nil
}

// reportSeconds is a median or p90 cell: empty below 5 values.
func reportSeconds(value *int64) string {
	if value == nil {
		return ""
	}
	return strconv.FormatInt(*value, 10)
}
