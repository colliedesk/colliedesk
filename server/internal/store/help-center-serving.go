package store

import "github.com/colliedesk/colliedesk/server/internal/domain"

// ServingHelpCenterSQL is the SQL condition that help center h (an alias of help_centers) serves its
// public address: it is outside the trash and on, and it is the primary, or has an active custom
// domain of its own, or the primary is on (a help center without a domain is served at /<handle>
// below the primary's address, which answers 404 while the primary is off). customDomains is false
// for a workspace on the hosted cloud's trial: it serves on no custom domain until it is paid
// (OpenHelpCenterAt), so only the primary or a help center below an open primary serves. Whether the
// server knows its own address (APP_ORIGIN) and whether the workspace is locked are the caller's to add.
func ServingHelpCenterSQL(h string, customDomains bool) string {
	domains := ``
	if customDomains {
		domains = `
		OR EXISTS (SELECT 1 FROM help_center_domains sd WHERE sd.workspace_id=` + h + `.workspace_id AND sd.help_center_id=` + h + `.id AND sd.status='active')`
	}
	return `(` + h + `.deleted_at IS NULL AND ` + h + `.enabled AND (` + h + `.primary_help_center` + domains + `
		OR EXISTS (SELECT 1 FROM help_centers sp WHERE sp.workspace_id=` + h + `.workspace_id AND sp.primary_help_center AND sp.enabled AND sp.deleted_at IS NULL)))`
}

// CustomDomainsServe tells whether a workspace's active custom domains serve its help centers: always
// on a self-hosted server (limits false), and on the hosted cloud once the workspace is past its trial.
func CustomDomainsServe(limits bool, access domain.Access) bool {
	return !limits || access.Plan != domain.PlanTrial
}
