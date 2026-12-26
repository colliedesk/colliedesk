---
title: The export carries each article's out-of-date flags and who cleared them
summary: The workspace export adds a file with every May be out of date flag, open and cleared, with when it was raised and who cleared it.
areas: [account, help-center]
docs: [../user/export.md, ../user/knowledge-base.md]
prs: [899]
---

The new file is `kb-article-conflicts.ndjson`, and the manifest counts it. The export format version stays the same, so tools that read the older files keep working.
