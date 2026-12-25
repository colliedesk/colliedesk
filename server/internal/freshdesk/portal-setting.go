package freshdesk

import (
	"fmt"
	"strings"
)

// A help center setting the import turns on when the old portal showed the same thing (article counts
// beside its folders, an article's author). Each column is NULL until someone sets it, and the import
// writes only a NULL one, so a re-run or a sync never turns back on what an admin turned off.

// What the import did with such a setting.
const (
	PortalSettingTurnedOn   = "turned_on"
	PortalSettingAlreadySet = "already_set"
	PortalSettingNotShown   = "not_shown_on_old_portal"
	PortalSettingUnverified = "unverified"
)

// PortalSettingReport says what the import did with one help center setting it reads off the old
// portal, and why: Detail is the report line's sentence after "<label>: ", lower case first ("turned
// on, as on the old home page (5 of 6 folders)."). FoldersSeen and FoldersWithCount count the folder links of the old home
// page and those that showed a number, for the article counts; another setting leaves them 0.
type PortalSettingReport struct {
	State            string `json:"state"`
	Detail           string `json:"detail"`
	FoldersSeen      int    `json:"folders_seen"`
	FoldersWithCount int    `json:"folders_with_count"`
}

// writePortalSetting writes the report's line for the setting named label: its Detail, the sentence
// the web app shows too, or the state alone when there is none; nil writes nothing.
func writePortalSetting(b *strings.Builder, label string, s *PortalSettingReport) {
	if s == nil {
		return
	}
	sentence := s.Detail
	if sentence == "" {
		sentence = strings.ReplaceAll(s.State, "_", " ")
	}
	fmt.Fprintf(b, "- %s: %s\n", label, sentence)
}
