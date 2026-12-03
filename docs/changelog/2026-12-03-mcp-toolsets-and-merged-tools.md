---
title: AI agents get the daily inbox tools by default
summary: The MCP server lists the inbox toolset unless the connector URL asks for more, and tools with the same effect are merged.
areas: [agents]
docs: [../user/mcp.md]
prs: [860, 862]
---

To keep the full list, add `?toolsets=all`, or the toolsets you need, to the connector URL. A tool outside the listed toolsets still answers a call by its name.

A script or prompt that calls a merged tool by its old name gets "unknown tool". The [changelog](https://github.com/colliedesk/colliedesk/blob/main/CHANGELOG.md) lists each old name and its new one. See [Toolsets](../user/mcp.md#toolsets).
