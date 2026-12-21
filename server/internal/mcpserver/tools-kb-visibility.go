package mcpserver

// kbVisibilityOut is who an article or a collection is for, as set on it and as it applies; the API
// and the tools answer it with the same names.
type kbVisibilityOut struct {
	Visibility          string `json:"visibility"`
	EffectiveVisibility string `json:"effective_visibility"`
	// VisibilityWarning says why nobody outside the team can read it yet (signed_in with Customer
	// requests off on every help center it is on), with the next step.
	VisibilityWarning *string `json:"visibility_warning"`
}

// kbVisibilityFromOut is the collection that keeps an article more restricted than its own visibility.
type kbVisibilityFromOut struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Visibility string `json:"visibility"`
}
