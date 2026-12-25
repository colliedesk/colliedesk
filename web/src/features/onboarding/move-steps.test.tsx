import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';
import { MoveSteps } from './move-steps';

// A team that runs its Freshdesk queue with AI agents says so here and gets the page that names the Colliedesk tool for
// each of their Freshdesk actions (#375).
test('the page for AI agents stays folded until the team says it uses them', () => {
  render(<MoveSteps />);
  const link = screen.getByText('See the tools');
  expect(link).not.toBeVisible();

  fireEvent.click(screen.getByText('We use AI agents with Freshdesk'));

  expect(link).toBeVisible();
  expect(link).toHaveAttribute('href', 'https://colliedesk.com/docs/freshdesk-mcp-map');
  expect(link).toHaveAttribute('target', '_blank');
  expect(link).toHaveAttribute('rel', 'noopener noreferrer');
});

test('the AI agent line stays while the import keeps Colliedesk in sync', () => {
  render(<MoveSteps syncing />);
  expect(screen.getByText('We use AI agents with Freshdesk')).toBeVisible();
});
