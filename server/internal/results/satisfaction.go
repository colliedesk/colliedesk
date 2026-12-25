package results

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// Customer ratings (#120, docs/user/results.md "Customer satisfaction"): the rating requests sent in a
// window, by when each was sent, and the last answer the customer gave to each. One date decides both, so
// the share answered (response_rate) is of the same requests.

// Metric names of the ratings; a team member's adds ".<agent id>" or ".unassigned" (MemberMetrics).
const (
	MetricSatisfactionAsked = "satisfaction_asked"
	MetricSatisfactionRated = "satisfaction_rated"
	MetricSatisfactionGood  = "satisfaction_good"
	MetricSatisfactionBad   = "satisfaction_bad"
	// Unassigned names the numbers of the conversations nobody was assigned when resolved.
	Unassigned = "unassigned"
)

// MemberMetrics are the metrics a team member's numbers have too.
var MemberMetrics = []string{MetricSatisfactionAsked, MetricSatisfactionRated, MetricSatisfactionGood, MetricSatisfactionBad}

// Survey is one rating request sent: whom it counts for and the customer's last answer ("" for none).
type Survey struct {
	ConversationID string
	AgentID        string
	AgentName      string
	Active         bool
	SentAt         time.Time
	Rating         string
}

// Satisfaction is one window's ratings (contracts/openapi.yaml ResultsSatisfaction).
type Satisfaction struct {
	Asked        int                 `json:"asked"`
	Rated        int                 `json:"rated"`
	Good         int                 `json:"good"`
	Bad          int                 `json:"bad"`
	Rate         *float64            `json:"rate"`
	ResponseRate *float64            `json:"response_rate"`
	ByAgent      []SatisfactionAgent `json:"by_agent"`
}

// SatisfactionAgent is one team member's ratings; Agent is nil for the unassigned.
type SatisfactionAgent struct {
	Agent  *AgentName `json:"agent"`
	Active bool       `json:"active"`
	Asked  int        `json:"asked"`
	Rated  int        `json:"rated"`
	Good   int        `json:"good"`
	Bad    int        `json:"bad"`
	Rate   *float64   `json:"rate"`
}

// AgentName is a team member by id and name.
type AgentName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func share(part, of int) *float64 {
	if of < MinSample {
		return nil
	}
	value := float64(part) / float64(of)
	return &value
}

// satisfactionWindow counts the requests sent in (end-length, end].
func satisfactionWindow(in Input, n *Numbers, length time.Duration) *Satisfaction {
	window := Range{From: in.End.Add(-length), To: in.End}
	out := &Satisfaction{ByAgent: []SatisfactionAgent{}}
	at := map[string]int{}
	for _, survey := range in.Surveys {
		if !window.holds(survey.SentAt) {
			continue
		}
		member := survey.AgentID
		if member == "" {
			member = Unassigned
		}
		index, ok := at[member]
		if !ok {
			row := SatisfactionAgent{Active: survey.AgentID == "" || survey.Active}
			if survey.AgentID != "" {
				row.Agent = &AgentName{ID: survey.AgentID, Name: survey.AgentName}
			}
			index = len(out.ByAgent)
			at[member] = index
			out.ByAgent = append(out.ByAgent, row)
		}
		row := &out.ByAgent[index]
		count := func(metric string) {
			n.members[metric] = append(n.members[metric], survey.ConversationID)
			n.members[metric+"."+member] = append(n.members[metric+"."+member], survey.ConversationID)
		}
		out.Asked++
		row.Asked++
		count(MetricSatisfactionAsked)
		if survey.Rating == "" {
			continue
		}
		out.Rated++
		row.Rated++
		count(MetricSatisfactionRated)
		if survey.Rating == "good" {
			out.Good++
			row.Good++
			count(MetricSatisfactionGood)
		} else {
			out.Bad++
			row.Bad++
			count(MetricSatisfactionBad)
		}
	}
	out.Rate, out.ResponseRate = share(out.Good, out.Rated), share(out.Rated, out.Asked)
	for i := range out.ByAgent {
		out.ByAgent[i].Rate = share(out.ByAgent[i].Good, out.ByAgent[i].Rated)
	}
	// Most requests first, the unassigned last; equal ones by name.
	sort.SliceStable(out.ByAgent, func(i, j int) bool {
		a, b := out.ByAgent[i], out.ByAgent[j]
		if (a.Agent == nil) != (b.Agent == nil) {
			return b.Agent == nil
		}
		if a.Asked != b.Asked {
			return a.Asked > b.Asked
		}
		return a.Agent != nil && b.Agent != nil && a.Agent.Name < b.Agent.Name
	})
	return out
}

// loadSurveys reads the rating requests sent in the 30 days before m whose email did not fail (a failed one
// never asked anybody; store.SurveyLeftSQL), with the team member each counts for.
func loadSurveys(ctx context.Context, tx pgx.Tx, workspaceID string, m time.Time, in *Input) error {
	rows, err := tx.Query(ctx, `SELECT v.conversation_id::text,COALESCE(v.agent_id::text,''),COALESCE(NULLIF(a.display_name,''),a.email,''),
			COALESCE(a.deactivated_at IS NULL,false),v.sent_at,COALESCE(v.rating,'')
		FROM satisfaction_surveys v LEFT JOIN agents a ON a.workspace_id=v.workspace_id AND a.id=v.agent_id
		WHERE v.workspace_id=$1 AND v.state='sent' AND v.sent_at>$2 AND v.sent_at<=$3
			AND EXISTS(SELECT 1 FROM channel_outbox o WHERE o.workspace_id=v.workspace_id AND o.message_id=v.message_id AND o.status<>'failed')`, workspaceID, m.Add(-30*Day), m)
	if err != nil {
		return fmt.Errorf("read rating requests: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var survey Survey
		if err := rows.Scan(&survey.ConversationID, &survey.AgentID, &survey.AgentName, &survey.Active, &survey.SentAt, &survey.Rating); err != nil {
			return fmt.Errorf("read rating requests: %w", err)
		}
		survey.SentAt = survey.SentAt.UTC()
		in.Surveys = append(in.Surveys, survey)
	}
	return rows.Err()
}
