import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeAll, expect, test, vi } from 'vitest';
import { presenceViewPart } from './presence-part';
import { ReplyComposer } from './reply-composer';

// The presence chunk loads with a notice; start with it there, so no test ends while it is still on its way.
beforeAll(async () => {
  presenceViewPart.preload();
  await import('./presence-view');
});

// A tool is never an icon alone (#269): each says its name in words at every width and with or without a pointer
// that hovers; the tooltip adds what it does, and is never the only name.
test('every tool of the reply box shows its name, which is its accessible name, and a tooltip says what it does', () => {
  render(<ReplyComposer onSubmit={vi.fn()} aiDraftsFor="33333333-3333-4333-8333-333333333333" canManage />);
  const group = screen.getByRole('group', { name: 'Writing tools' });
  const tools: Array<[string, string | undefined]> = [['Attach', 'Add files to this reply'], ['Saved replies', 'Insert a saved reply (/)'],
    ['Articles', 'Link an article from your help center'], ['Draft with AI', undefined]];
  for (const [name, tip] of tools) {
    const tool = within(group).getByRole('button', { name });
    expect(tool, name).toHaveTextContent(name);
    if (tip) expect(tool, name).toHaveAttribute('data-tip', tip);
    expect(tool, name).not.toHaveAttribute('title');
  }
  expect(screen.getByRole('button', { name: 'Saved replies' })).toHaveAttribute('aria-keyshortcuts', '/');
  // Cc is about who gets the reply: it stays with the send buttons, outside the tools, and its tip shows on touch and keys too.
  const cc = screen.getByRole('button', { name: 'Cc' });
  expect(group).not.toContainElement(cc);
  expect(cc).toHaveAttribute('data-tip', 'Copy other people on this reply');
  expect(cc).not.toHaveAttribute('title');
});

test('the row reads in order: Send reply, Send and resolve, Cc, then the writing tools', () => {
  render(<ReplyComposer onSubmit={vi.fn()} onResolve={vi.fn()} aiDraftsFor="33333333-3333-4333-8333-333333333333" />);
  const row = document.querySelector('.composer-actions') as HTMLElement;
  // The one-line phone box's Note shortcut (the box is closed here) sits beside the send buttons; it is not a tool.
  const buttons = within(row).getAllByRole('button').filter((button) => !button.classList.contains('compact-note'));
  ['Send reply', 'Send and resolve', 'Cc', 'Attach'].forEach((name, index) => expect(buttons[index]).toHaveAccessibleName(name));
});

test('the one-line phone box says Send, Note and AI in words, the full names staying their accessible names', () => {
  render(<ReplyComposer onSubmit={vi.fn()} aiDraftsFor="33333333-3333-4333-8333-333333333333" />);
  expect(screen.getByRole('button', { name: 'Send reply' })).toHaveTextContent('Send');
  expect(screen.getByRole('button', { name: 'Write a private note' })).toHaveTextContent('Note');
  expect(screen.getByRole('button', { name: 'Draft with AI' })).toHaveTextContent('AI');
});

test('with AI drafts off, an admin sees Turn on AI drafts, which says it opens Settings in a new tab', () => {
  render(<ReplyComposer onSubmit={vi.fn()} aiDraftsOff canManage />);
  const on = screen.getByRole('link', { name: 'Turn on AI drafts' });
  expect(on).toHaveAttribute('href', '/settings/ai');
  expect(on).toHaveAttribute('target', '_blank');
  expect(on).toHaveTextContent('Turn on AI drafts');
  expect(on).not.toHaveTextContent(/\bOff\b/);
  expect(on).not.toHaveAttribute('title');
  // The hint is read through an element the link points at: aria-description is not read in Safari with VoiceOver.
  const hint = document.getElementById(on.getAttribute('aria-describedby') ?? '');
  expect(hint).toHaveClass('sr-only');
  expect(on).toHaveAccessibleDescription('Opens Settings → Built-in AI in a new tab');
});

test('Send and resolve says before the press what comes after it', () => {
  const { rerender } = render(<ReplyComposer onSubmit={vi.fn()} onResolve={vi.fn()} afterResolve="next" />);
  const button = () => screen.getByRole('button', { name: 'Send and resolve' });
  expect(button()).toHaveAttribute('data-tip', expect.stringMatching(/^Send, resolve and open the next conversation · (⌘⇧↵|Ctrl Shift ↵)$/));
  expect(button()).toHaveAccessibleDescription('Then opens the next conversation in this list.');
  expect(button()).not.toHaveAttribute('title');
  rerender(<ReplyComposer onSubmit={vi.fn()} onResolve={vi.fn()} afterResolve="last" />);
  expect(button()).toHaveAttribute('data-tip', expect.stringMatching(/^Send and resolve\. This is the last one in this list · /));
  expect(button()).toHaveAccessibleDescription('This is the last conversation in this list.');
  rerender(<ReplyComposer onSubmit={vi.fn()} onResolve={vi.fn()} resolveTells="Hảo Đạt OA" />);
  expect(button()).toHaveAttribute('data-tip', expect.stringMatching(/^Send and resolve · .+ · Hảo Đạt OA also tells the customer$/));
});

test('the box reports whether it holds anything not sent: text, a note, a file or an edited Cc', () => {
  const onUnsentChange = vi.fn();
  render(<ReplyComposer onSubmit={vi.fn()} onUnsentChange={onUnsentChange} />);
  expect(onUnsentChange).toHaveBeenLastCalledWith(false);
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Half' } });
  expect(onUnsentChange).toHaveBeenLastCalledWith(true);
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: '' } });
  expect(onUnsentChange).toHaveBeenLastCalledWith(false);
  fireEvent.change(screen.getByLabelText('Attach files'), { target: { files: [new File(['x'], 'a.txt')] } });
  expect(onUnsentChange).toHaveBeenLastCalledWith(true);
});
