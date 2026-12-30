package mcpserver

func whoamiSpec() Spec {
	return Spec{
		Name:  "colliedesk_whoami",
		Title: "Show who this token acts as",
		Description: `Show the workspace and the team member this token acts as with their roles, how the token got its permissions (a role it follows, ` +
			`or a list picked when it was made), the permissions this call has now, whether the workspace is locked, its plan and trial, which article editor the member chose, which listed tools those permissions can use, ` +
			`and the toolsets: the ones this connection lists, the others and how to add one. ` +
			`Call it first, again when a tool is refused with permission_missing, and when a task needs a tool this connection does not list.`,
		REST:  []string{"GET /api/v1/auth/me"},
		Input: noArguments,
		Output: `{"type":"object","required":["workspace","agent","token","permissions","permissions_meaning","workspace_locked","plan","kb_editor","tools_you_can_use","toolsets"],"properties":{` +
			`"workspace":{"type":"object","properties":{"name":{"type":"string"},"slug":{"type":"string"},"timezone":{"type":"string"}}},` +
			`"agent":{"type":"object","properties":{"name":{"type":"string"},"email":{"type":"string"},"roles":{"type":"array","items":{"type":"string"},"description":"Names of the roles the team member holds."}}},` +
			`"token":{"type":["object","null"],"description":"null for a person's own sign-in.","properties":{` +
			`"kind":{"type":"string","enum":["role","custom","legacy","oauth"],"description":"role: follows a role (one its person holds all the permissions of); custom: a list picked when it was made; legacy: made before roles; oauth: an AI app connected with OAuth, with everything its person holds now."},` +
			`"role":{"type":["string","null"],"description":"Name of the role it follows."},"given":{"type":"array","items":{"type":"string"},"description":"What the token was given, before it is limited to what its person holds."},` +
			`"legacy_tier":{"type":["string","null"]},"stopped":{"type":"string","description":"Only while the token is stopped: its person no longer holds every permission of the role it follows, and how to start it again."}}},` +
			`"permissions":{"type":"array","items":{"type":"string"},"description":"What this call may do now (resource:action)."},"permissions_meaning":{"type":"string"},` +
			`"workspace_locked":{"type":"boolean"},` +
			`"sandbox":{"type":"boolean","description":"True in a sandbox: sample data, and nothing sent from it reaches anyone."},"sandbox_meaning":{"type":"string"},` +
			`"plan":{"type":["object","null"],"description":"null on a self-hosted server.","properties":{"plan":{"type":"string","enum":["trial","solo","small","team","team25","founding","none"]},"trial_ends_at":{"type":"string"},` +
			`"trial_extended":{"type":"boolean","description":"True once an import extended the trial. While plan is trial and this is false, the first finished import makes the trial 30 days in all: tell the person."}}},` +
			`"kb_editor":{"type":["string","null"],"enum":["visual","markdown",null],"description":"The article editor the team member chose (colliedesk_my_kb_settings_set); null until they choose, and the visual editor opens."},` +
			`"tools_you_can_use":{"type":"array","items":{"type":"string"},"description":"Tools this connection lists that the permissions allow."},` +
			`"toolsets":{"type":"object","required":["loaded","available","how_to_add"],"properties":{"loaded":{"type":"array","items":{"type":"string"},"description":"Toolsets this connection lists."},` +
			`"available":{"type":"array","description":"Toolsets it does not list.","items":{"type":"object","properties":{"name":{"type":"string"},"for":{"type":"string"},"tools":{"type":"integer"}}}},` +
			`"how_to_add":{"type":"string"}}}}}`,
		run: whoami,
	}
}

func contactsFindSpec() Spec {
	return Spec{
		Name:  "colliedesk_contacts_find",
		Title: "Find customers",
		Description: `Find customers (contacts) whose name or email contains your words. Returns up to limit matches, ordered by name, and says in truncated whether more matched. ` +
			`The query needs at least 2 characters.` +
			"\n\n" + untrustedNotice,
		REST: []string{"GET /api/v1/contacts"},
		Input: `{"type":"object","additionalProperties":false,"required":["query"],"properties":{` +
			`"query":{"type":"string","minLength":2,"maxLength":200,"description":"Part of a name or an email address."},` +
			`"limit":{"type":"integer","minimum":1,"maximum":50,"default":10},` + detailProperty + `}}`,
		Output: `{"type":"object","required":["contacts","truncated"],"properties":{"contacts":{"type":"array","items":{"type":"object","required":["id","untrusted_customer_content"],"properties":{` +
			`"id":{"type":"string"},"created_at":{"type":"string"},"untrusted_customer_content":{"type":"object","properties":{"name":{"type":"string"},"email":{"type":"string"},"organization":{"type":["string","null"]}}}}}},` +
			`"truncated":{"type":"boolean","description":"True when more contacts matched than were returned; narrow the query."}}}`,
		run: contactsFind,
	}
}

func tagsListSpec() Spec {
	return Spec{
		Name:  "colliedesk_tags_list",
		Title: "List tags",
		Description: `List the tags of this workspace. Use these exact names in colliedesk_inbox_search (tag) and colliedesk_conversation_update (add_tags, remove_tags). ` +
			`Look here before you add a tag: colliedesk_conversation_update creates a tag only when no tag has the name, so reuse an existing one. ` +
			`conversation_count is how many conversations carry each tag, in any status: what a rename changes and a delete takes the tag off.`,
		REST:   []string{"GET /api/v1/tags"},
		Input:  noArguments,
		Output: `{"type":"object","required":["tags","count"],"properties":{"tags":{"type":"array","items":{"type":"object","required":["id","name","conversation_count"],"properties":{"id":{"type":"string"},"name":{"type":"string"},"conversation_count":{"type":"integer"}}}},"count":{"type":"integer"}}}`,
		run:    tagsList,
	}
}

func agentsListSpec() Spec {
	return Spec{
		Name:        "colliedesk_agents_list",
		Title:       "List team members",
		Description: `List the people on the support team who can own a conversation, with the name and email to use in colliedesk_conversation_update (assignee).`,
		REST:        []string{"GET /api/v1/agents"},
		Input:       noArguments,
		Output:      `{"type":"object","required":["agents","count"],"properties":{"agents":{"type":"array","items":{"type":"object","required":["id","name","email","roles"],"properties":{"id":{"type":"string"},"name":{"type":"string"},"first_name":{"type":"string","description":"What the team calls them in the assignee list."},"last_name":{"type":"string"},"email":{"type":"string"},"roles":{"type":"array","items":{"type":"string"},"description":"Names of the roles they hold."}}}},"count":{"type":"integer"}}}`,
		run:         agentsList,
	}
}

func docsSearchSpec() Spec {
	return Spec{
		Name:  "colliedesk_docs_search",
		Title: "Search the user guides",
		Description: `Search the Colliedesk user guides built into this server and return the best matching sections with an excerpt. ` +
			`Use it when you need to know how a feature works or what a setting does. It reads no workspace data and needs no network.`,
		Input: `{"type":"object","additionalProperties":false,"required":["query"],"properties":{` +
			`"query":{"type":"string","minLength":1,"maxLength":200,"description":"Words to look for, for example: revoke an invite."},` +
			`"limit":{"type":"integer","minimum":1,"maximum":10,"default":5}}}`,
		Output: `{"type":"object","required":["results","count"],"properties":{"results":{"type":"array","items":{"type":"object","required":["page","title","section","excerpt"],"properties":{` +
			`"page":{"type":"string","description":"The guide, for example invites."},"title":{"type":"string"},"section":{"type":"string"},"excerpt":{"type":"string"}}}},` +
			`"count":{"type":"integer"},"hint":{"type":"string"}}}`,
		run: docsSearch,
	}
}
