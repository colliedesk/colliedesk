---
title: AI agent docs and tokens list every permission an action needs
summary: Actions that need a second permission, such as asking for an article from a conversation, now list both in the MCP guide and tool list, and a refusal names every permission that is missing.
areas: [agents]
docs: [../user/mcp.md, ../user/roles-and-permissions.md]
prs: [891]
---

A token built from the guide's permission table now works for these actions. A call that lacks permissions is refused at once with one message that lists all of them, and the tool list no longer offers a tool the token cannot finish.

One change to know: letting an AI agent accept or undo an AI triage suggestion now also needs the permission to update conversations, since accepting changes the conversation. Dismissing still needs only the AI permission.
