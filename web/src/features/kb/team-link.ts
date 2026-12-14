// teamLink marks a link the app opens on the help center's own host (a custom domain, the workspace's host) as the
// team's: the help center, seeing the app's address as Referer, keeps a cookie on that host and stops counting that
// browser's views (docs/internals/knowledge-base.md › Views and uses). Only for the href of a link that opens a page
// (with rel={teamRel}: noreferrer would drop the Referer); never for an address shown, copied or put in a reply.
// A page on the app's own host is left as it is: the session already marks the team there.

export const teamMark = 'colliedesk_team';

// rel for a link that carries the mark: noopener keeps the opened tab away from the app, and the Referer is still sent.
export const teamRel = 'noopener';

export function teamLink(address: string): string {
  let url: URL;
  try {
    url = new URL(address);
  } catch {
    return address;
  }
  if ((url.protocol !== 'https:' && url.protocol !== 'http:') || url.origin === window.location.origin) return address;
  url.searchParams.set(teamMark, '1');
  return url.toString();
}
