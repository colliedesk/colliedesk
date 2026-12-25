---
title: The AI app sign-in page warns when the answer goes to your computer
summary: An app that registers itself can send people back only to your computer, its own app scheme or a known AI app's website, and the page warns before an answer goes to your computer.
areas: [agents]
docs: [../user/mcp.md]
prs: [512]
---

Before, an app could register itself with any website as the place the sign-in answer goes. Someone could have named such an app after a known AI app and sent you its sign-in link.

Now the sign-in page refuses those apps. When the answer goes to a program on your computer, such as Claude Code or Codex, the page says so: choose **Allow** only if you just started connecting from that computer.

If you build your own app, publish a client ID metadata document for any other website. See [Connect an AI agent](../user/mcp.md#endpoint-and-sign-in).

Self-hosted: fixed in v1.1.0.
