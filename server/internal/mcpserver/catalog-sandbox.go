package mcpserver

const sandboxSchema = `{"type":["object","null"],"properties":{"name":{"type":"string"},"slug":{"type":"string"},"url":{"type":"string"},` +
	`"created_at":{"type":"string"},"seeded_at":{"type":["string","null"],"description":"null when the samples are not written: colliedesk_sandbox_reset writes them."},"conversations":{"type":"integer"}}}`

func sandboxOpenSpec() Spec {
	return Spec{
		Name:  "colliedesk_sandbox_open",
		Title: "Open the sandbox",
		Description: `Get a link into this workspace's sandbox, a copy with sample conversations where replies look sent and reach nobody: ` +
			`where to try an AI agent or a prompt. Makes the sandbox first when there is none and you may change the workspace. ` +
			`Give the link to the person; this connection stays in the workspace it is in.`,
		REST:      []string{"GET /api/v1/sandbox", "PUT /api/v1/sandbox", "POST /api/v1/sandbox/open"},
		IfAllowed: []string{"PUT /api/v1/sandbox"},
		Input:     noArguments,
		Output: `{"type":"object","required":["in_sandbox","created","sandbox","next"],"properties":{"in_sandbox":{"type":"boolean","description":"True when this token already works inside a sandbox."},` +
			`"created":{"type":"boolean"},"sandbox":` + sandboxSchema + `,"link":{"type":"string","description":"Signs the person in once; give it to them, never open it."},` +
			`"expires_at":{"type":["string","null"]},"next":{"type":"string"}}}`,
		run: sandboxOpen,
	}
}

func sandboxResetSpec() Spec {
	return Spec{
		Name:  "colliedesk_sandbox_reset",
		Title: "Reset or delete the sandbox",
		Description: `Put the sandbox back to its sample conversations: everything added to it is deleted, members and tokens stay. ` +
			`With delete true the sandbox itself is deleted. Neither touches the workspace, and either one cannot be undone. ` + confirmFirst,
		REST:   []string{"POST /api/v1/sandbox/reset", "DELETE /api/v1/sandbox"},
		Input:  `{"type":"object","additionalProperties":false,"properties":{"delete":{"type":"boolean","default":false,"description":"true: delete the sandbox instead of resetting it."}}}`,
		Output: `{"type":"object","required":["deleted"],"properties":{"deleted":{"type":"boolean"},"sandbox":` + sandboxSchema + `}}`,
		run:    sandboxReset,
	}
}
