import { render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';
import { hasActions, noActions, onSendText, OnSendLine } from './on-send';
import type { SavedReplyActions } from './on-send';

const tag = (name: string) => ({ id: `id-${name}`, name });
const full: SavedReplyActions = { status: 'resolved', priority: 'high', assignee: 'me', add_tags: [tag('refund'), tag('billing')], remove_tags: [tag('urgent')] };

test('the summary names each action in a fixed order: status, priority, assignee, tags added, tags removed', () => {
  expect(onSendText(full)).toBe('Sets Resolved · High priority · Assigns to me · Adds refund, billing · Removes urgent');
  expect(onSendText({ ...noActions, assignee: 'nobody' })).toBe('Unassigns');
  expect(onSendText({ ...noActions, assignee: { agent_id: 'a1', name: 'Lan Pham' } })).toBe('Assigns to Lan Pham');
});

test('a deactivated or removed teammate is said in words, never by colour alone', () => {
  const minh = { ...noActions, assignee: { agent_id: 'a2', name: 'Minh Tran' } };
  expect(onSendText(minh, { inactive: (id) => id === 'a2' })).toBe('Assigns to Minh Tran (deactivated)');
  expect(onSendText({ ...noActions, assignee: { agent_id: 'a3', name: null } })).toBe('Assigns to a removed teammate (deactivated)');
});

test('past three tags a short summary counts the rest', () => {
  const many = { ...noActions, add_tags: ['a', 'b', 'c', 'd', 'e'].map(tag) };
  expect(onSendText(many, { most: 3 })).toBe('Adds a, b, c +2');
  expect(onSendText(many)).toBe('Adds a, b, c, d, e');
});

test('a reply without actions has no line, but the history says "No actions"', () => {
  expect(hasActions(noActions)).toBe(false);
  expect(hasActions(full)).toBe(true);
  const { container, rerender } = render(<OnSendLine actions={noActions} />);
  expect(container).toBeEmptyDOMElement();
  rerender(<OnSendLine actions={noActions} always />);
  expect(screen.getByText('No actions')).toBeInTheDocument();
  rerender(<OnSendLine actions={full} />);
  expect(container.querySelector('.on-send-line')).toHaveAttribute('title', 'On send: Sets Resolved · High priority · Assigns to me · Adds refund, billing · Removes urgent');
});
