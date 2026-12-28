---
title: Admins are warned when a support mailbox stops receiving mail
summary: A busy email address that gets no mail for 24 hours shows Needs attention, the people who can change channels get one email, and the warning clears with the next mail.
areas: [channels]
docs: [../user/email-channel.md, ../user/channels.md]
prs: [909]
---

It catches a removed forwarding rule or a changed MX record before a customer complains. An address with low or new traffic never counts, and a mailbox that only gets mail on weekdays is not warned on a weekend. The warning names the address and the time of the last mail in your workspace timezone, and an AI agent can read it through the email channel tool.
