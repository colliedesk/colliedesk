import { useQuery } from '@tanstack/react-query';
import { useEffect } from 'react';
import { z } from 'zod';
import { request } from '../../api/client';
import { noContentSchema } from '../../api/schemas';
import type { Generated } from '../../api/schemas';
import { navigation } from '../../lib/stale-build';
import './sandbox.css';

// What the sandbox's parts and the pages it closes share: the calls and the note. One module, so one chunk: its
// name would otherwise be listed a second time in the first bundle. None of it loads with the first bundle.

const sandboxStatusSchema = z.object({
  sandbox: z.object({
    slug: z.string(), name: z.string(), url: z.string(), created_at: z.string().datetime(),
    seeded_at: z.string().datetime().nullable(), conversations: z.number().int().nonnegative(),
  }).nullable(),
  in_sandbox: z.boolean(),
  parent: z.object({ name: z.string(), url: z.string() }).nullable(),
  can_return: z.boolean(),
}) satisfies z.ZodType<Generated<'SandboxStatus'>>;

const sandboxLinkSchema = z.object({
  url: z.string(), expires_at: z.string().datetime().nullable(), opens: z.enum(['sandbox', 'workspace']),
}) satisfies z.ZodType<Generated<'SandboxLink'>>;

export type SandboxStatus = z.infer<typeof sandboxStatusSchema>;
export type SandboxLink = z.infer<typeof sandboxLinkSchema>;

export const sandboxKey = ['sandbox'] as const;

export const sandboxApi = {
  status: () => request('/api/v1/sandbox', sandboxStatusSchema),
  // Safe to repeat: a workspace has at most one sandbox.
  create: () => request('/api/v1/sandbox', sandboxStatusSchema, { method: 'PUT' }),
  reset: () => request('/api/v1/sandbox/reset', sandboxStatusSchema, { method: 'POST' }),
  remove: () => request('/api/v1/sandbox', noContentSchema, { method: 'DELETE' }),
  open: () => request('/api/v1/sandbox/open', sandboxLinkSchema, { method: 'POST' }),
};

// useReloadOnReturn loads the page again when the browser's Back brings it out of memory as it was left: the
// session may be another workspace's by now, and the button that left still reads Opening.
export function useReloadOnReturn() {
  useEffect(() => {
    const shown = (event: PageTransitionEvent) => { if (event.persisted) navigation.reload(); };
    window.addEventListener('pageshow', shown);
    return () => window.removeEventListener('pageshow', shown);
  }, []);
}

// What a sandbox does not do, per page, and where it is done instead: the same page of the workspace it came from.
const notes = {
  channels: { text: () => 'A sandbox has no channels of its own.', link: (name: string) => `Connect channels in ${name}`, path: '/settings/channels' },
  members: { text: (name: string) => `People come from ${name}.`, link: (name: string) => `Invite people in ${name}`, path: '/settings/members' },
  data: { text: () => 'A sandbox cannot import.', link: (name: string) => `Import in ${name}`, path: '/settings/data' },
  billing: { text: () => 'A sandbox is free.', link: (name: string) => `Open billing in ${name}`, path: '/settings/billing' },
  help_center: { text: () => 'A sandbox has no public help center.', link: (name: string) => `Open the help center settings in ${name}`, path: '/knowledge/settings' },
  autofix: { text: () => 'A sandbox has no Autofix.', link: (name: string) => `Open Autofix in ${name}`, path: '/settings/autofix' },
  results: { text: () => 'A sandbox has no share link and sends no weekly email.', link: (name: string) => `Open Reports in ${name}`, path: '/results' },
  ai: { text: () => 'The included AI is off in a sandbox. To use drafts here, add your own AI key.', link: undefined, path: '' },
};

export type SandboxNotePage = keyof typeof notes;

// SandboxNote is the line at the top of a page a sandbox closes. Where the workspace runs on this same address a
// link would only open the sandbox's page again, so the words say where and Back in the strip leads there.
export function SandboxNote({ page }: { page: SandboxNotePage }) {
  const parent = useQuery({ queryKey: sandboxKey, queryFn: sandboxApi.status }).data?.parent;
  const note = notes[page];
  const name = parent?.name ?? 'your workspace';
  const target = parent && note.link ? new URL(note.path, parent.url) : undefined;
  return (
    <p className="sandbox-note" data-quiet="state">
      {note.text(name)}
      {target && note.link && (target.host === window.location.host ? ` ${note.link(name)}.` : <> <a href={target.href}>{note.link(name)}</a></>)}
    </p>
  );
}
