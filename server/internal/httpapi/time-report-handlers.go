package httpapi

import (
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// timeFilter reads the query of the time report and its file; it answers a refusal itself.
func timeFilter(response http.ResponseWriter, request *http.Request) (store.TimeFilter, bool) {
	query := request.URL.Query()
	filter := store.TimeFilter{From: query.Get("from"), To: query.Get("to")}
	if query.Has("company") {
		company := query.Get("company")
		if utf8.RuneCountInString(company) > maxCompanyName {
			writeError(response, http.StatusBadRequest, "invalid_request",
				fmt.Sprintf("company is at most %d characters; leave it empty for customers without one.", maxCompanyName))
			return filter, false
		}
		filter.Company = &company
	}
	if query.Has("billable") {
		value := query.Get("billable")
		if value != "true" && value != "false" {
			writeError(response, http.StatusBadRequest, "invalid_request", "billable is true or false; leave it out for both.")
			return filter, false
		}
		billable := value == "true"
		filter.Billable = &billable
	}
	return filter, true
}

func (a *API) getTimeReport(response http.ResponseWriter, request *http.Request) {
	filter, ok := timeFilter(response, request)
	if !ok {
		return
	}
	report, err := a.store.TimeReport(request.Context(), principal(request).Workspace.ID, filter, a.now())
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, report)
}

// exportTimeEntries sends the entries of the report's filter as one CSV file. They are read whole
// first, so a refused period or one too big is a 400 before the file starts, and no transaction stays
// open while the file is written.
func (a *API) exportTimeEntries(response http.ResponseWriter, request *http.Request) {
	filter, ok := timeFilter(response, request)
	if !ok {
		return
	}
	who := principal(request)
	rows, period, location, err := a.store.TimeRows(request.Context(), who.Workspace.ID, filter, a.now())
	if errors.Is(err, domain.ErrTooManyTimeEntries) {
		writeError(response, http.StatusBadRequest, "invalid_request",
			fmt.Sprintf("That period has more than %d time entries: narrow the period (from, to) or pick one company.", domain.MaxTimeExportRows))
		return
	}
	if err != nil {
		writeStoreError(response, err)
		return
	}
	response.Header().Set("Content-Type", "text/csv; charset=utf-8")
	response.Header().Set("Content-Disposition", `attachment; filename="time-`+period.From+`-`+period.To+`.csv"`)
	if err := writeTimeCSV(response, rows, period, location); err != nil {
		slog.Error("time export: write the file", "error", err, "workspace", who.Workspace.ID)
		panic(http.ErrAbortHandler)
	}
}

var timeCSVColumns = []string{"date", "company", "contact", "conversation", "subject", "agent", "via_token", "minutes", "hours",
	"billable", "note", "entry_id", "timezone"}

func writeTimeCSV(response http.ResponseWriter, rows []domain.TimeRow, period results.ReportPeriod, location *time.Location) error {
	if _, err := response.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return err
	}
	writer := csv.NewWriter(response)
	if err := writer.Write(timeCSVColumns); err != nil {
		return err
	}
	for _, row := range rows {
		if err := writer.Write([]string{
			row.ExecutedAt.In(location).Format(results.DateLayout), spreadsheetText(row.Company), spreadsheetText(row.Contact),
			spreadsheetText(row.Conversation), spreadsheetText(row.Subject), spreadsheetText(row.Agent), spreadsheetText(row.ViaToken),
			strconv.Itoa(row.Minutes), strconv.FormatFloat(float64(row.Minutes)/60, 'f', 2, 64), strconv.FormatBool(row.Billable),
			spreadsheetText(row.Note), row.EntryID, location.String(),
		}); err != nil {
			return err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return err
	}
	if err := http.NewResponseController(response).Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return nil
}
