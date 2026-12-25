// Whether the server refused a change because a field the team needs before resolving is empty (#443): only that
// refusal names what is missing.
export const needsFields = (error: unknown) => (error as { detail?: { missing?: unknown } } | undefined)?.detail?.missing;
