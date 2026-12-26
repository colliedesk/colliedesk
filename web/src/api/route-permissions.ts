// Generated from contracts/openapi.yaml by scripts/route-permissions.mjs (corepack pnpm generate:api). Do not edit.
// The permission each GET route needs: a read the session may not make is skipped, never sent for a 403.
export const routePermissions = `ai_assist:read ai/procedures ai/procedures/* ai/procedures/*/drafts ai/procedures/*/versions conversations/*/ai-drafts conversations/*/ai-drafts/* conversations/*/ai-drafts/*/files/* conversations/*/ai-triage
ai_settings:read ai ai/draft/readiness ai/lookup-calls ai/lookup-servers
ai_settings:update ai/backtests/estimate ai/procedures/suggestions/estimate
autofix_settings:read autofix/github/installations/*/repositories autofix/settings
autofix:read autofix/fixes autofix/fixes/* autofix/status conversations/*/fixes
billing:read ai/chat/usage ai/usage billing
channels:read channels channels/* channels/*/ai channels/*/ai/intake/evaluations channels/*/ai/intake/readiness channels/*/email channels/*/email/forwarding-confirmation channels/email channels/events channels/web-form help-chat rules rules/trash
contacts:read contacts contacts/*
conversations:read ai/backtests/*/rows ai/backtests/*/sorted conversation-fields conversation-number-series conversations conversations/* conversations/*/fields conversations/*/message-moves conversations/*/saved-reply-applications conversations/*/time-entries groups inbox/activity intake/stats intake/summary live-chats response-targets workspace/setup
help_center:read help-center help-center/analytics help-center/domain help-center/freshdesk-redirect help-center/languages help-center/search-console help-center/theme help-centers help-centers/* help-centers/*/pending-requests
imports:read imports imports/* imports/*/people imports/*/report
kb_articles:read kb/articles kb/articles/* kb/articles/*/conflicts kb/articles/*/reviews kb/articles/*/stats kb/articles/*/translations/* kb/articles/*/translations/*/reviews kb/articles/*/translations/*/versions kb/articles/*/versions kb/articles/*/votes kb/articles/export.csv kb/articles/trash kb/collections kb/collections/trash kb/gaps kb/gaps/* kb/reviews kb/reviews/* kb/searches/report kb/tags kb/templates kb/templates/* kb/templates/*/versions kb/templates/trash kb/translations kb/translations/trash
kb_media:read kb/images/* kb/media kb/media-uploads kb/media-uploads/* kb/media/* kb/media/*/details kb/media/*/poster/* kb/media/*/thumbnail kb/media/trash
messages:read ai/auto-answer/feedback ai/backtests/*/rows/* ai/chat/sessions ai/chat/sessions/* attachments/* attachments/*/thumbnail channel-thread-items channels/*/senders channels/*/threads channels/*/threads/*/items conversations/*/chat conversations/*/intake conversations/*/messages intake/gatherings intake/gatherings/* intake/gatherings/*/items/*/files/* mentions
results:read ai/backtests ai/backtests/* ai/backtests/*/auto-answer results results/history results/report results/report/export.csv time-entries/export.csv time-entries/report
results:share results/share-link
saved_replies:read saved-replies saved-replies/*/versions saved-replies/trash
saved_views:read saved-views saved-views/trash
tags:read tags
team:create_tokens sandbox
team:read agents auth/invites roles roles/*
workspace:export export
workspace:update webhooks webhooks/*/deliveries`;
