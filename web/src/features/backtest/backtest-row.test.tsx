import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { BacktestRowDetail } from '../../api/backtests';
import { BacktestRowView } from './backtest-row';
import type { BacktestRowProps } from './backtest-row';

const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
function row(over: Partial<BacktestRowDetail> = {}): BacktestRowDetail {
  return {
    conversation_id: id(30), number: 18342, subject: 'Charged twice for the annual plan', tags: [{ id: id(20), name: 'billing' }], state: 'scored', score: 'off',
    cause: 'needed_lookup', similarity: 0.18, procedure: null, handed_off: false, replay_at: '2026-10-02T03:10:00Z', error_code: null, knowledge: 'as_of_reply',
    draft_text: 'Sorry about the double charge, a refund is on its way.', real_reply_text: 'I checked your invoices: the second charge is refunded.',
    agent: { id: id(9), name: 'Mai' }, reason: 'The agent looked up the invoices first.', missing_info: 'the invoice number', reply_needed: true,
    warnings: [], sources: [], cost_micro_usd: 3_100,
    customer_messages: [{ text: 'I was charged twice.', created_at: '2026-10-02T02:00:00Z' }, { text: 'Any news?', created_at: '2026-10-02T03:00:00Z' }],
    text_cleared: false, position: { index: 2, total: 9, prev_id: id(29), next_id: id(31) }, ...over,
  };
}
function view(over: Partial<BacktestRowProps> = {}) {
  const props: BacktestRowProps = { row: row(), loading: false, gone: false, failed: false, locked: false, onRetry: () => {}, timezone: 'Asia/Ho_Chi_Minh',
    back: (children, className) => <a href="#rows" className={className}>{children}</a>, onStep: vi.fn(), ...over };
  render(<BacktestRowView {...props} />);
  return props;
}

describe('a row side by side', () => {
  it('opens on what the customer wrote before the reply, each message with its time in the viewer’s zone, beside the draft and what the agent sent', () => {
    view();
    const customer = screen.getByText('What the customer wrote · 2 messages before the reply').closest('details');
    expect(customer).toHaveAttribute('open');
    // 02:00 UTC is 9:00 AM in Ho Chi Minh City.
    expect(screen.getByText(/Oct 2, 9:00\sAM/)).toBeInTheDocument();
    expect(screen.getByText('Sorry about the double charge, a refund is on its way.')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'What Mai sent' })).toBeInTheDocument();
    expect(screen.getByText('the invoice number')).toBeInTheDocument();
    expect(screen.getByText('The agent looked up the invoices first.')).toBeInTheDocument();
    expect(screen.getByText('18%')).toBeInTheDocument();
    expect(screen.getByText('$0.003 · draft and score')).toBeInTheDocument();
    expect(screen.getByText('2 of 9')).toBeInTheDocument();
  });

  it('J and K step through the filtered rows, never while typing, and the subject takes the focus', () => {
    const props = view();
    expect(screen.getByRole('heading', { level: 1, name: 'Charged twice for the annual plan' })).toHaveFocus();
    fireEvent.keyDown(window, { key: 'j' });
    expect(props.onStep).toHaveBeenLastCalledWith(id(31));
    fireEvent.keyDown(window, { key: 'k' });
    expect(props.onStep).toHaveBeenLastCalledWith(id(29));
    const field = document.createElement('input');
    document.body.appendChild(field);
    fireEvent.keyDown(field, { key: 'j' });
    expect(props.onStep).toHaveBeenCalledTimes(2);
    field.remove();
  });

  it('90 days after the run the text is gone and the score stays', () => {
    view({ row: row({ text_cleared: true, draft_text: null, reason: null, real_reply_text: null, missing_info: null }) });
    expect(screen.getAllByText('Text deleted after 90 days. The score stays.').length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText('Off')).toBeInTheDocument();
  });

  it('a failed draft says why, in the draft and the score', () => {
    view({ row: row({ state: 'failed', score: null, cause: null, draft_text: null, error_code: 'timeout', similarity: null }) });
    expect(screen.getByText('The draft could not be written: the provider did not answer in time.')).toBeInTheDocument();
    expect(screen.getByText('Not scored: the provider did not answer in time')).toBeInTheDocument();
  });
});

describe('a row of a try of procedures', () => {
  it('says no procedure fitted, never that the run stopped', () => {
    view({ row: row({ state: 'no_procedure', score: null, cause: null, similarity: null, draft_text: null, reason: null, missing_info: null }) });
    expect(screen.getByText('Not written or scored.')).toBeInTheDocument();
    expect(screen.getByText('No procedure fit')).toBeInTheDocument();
    expect(screen.queryByText(/run stopped/)).not.toBeInTheDocument();
  });

  it('says why a row has no score when AI could not choose', () => {
    view({ row: row({ state: 'failed', error_code: 'procedure_pick_failed', score: null, draft_text: null }) });
    expect(screen.getByText('Not scored: AI could not choose a procedure')).toBeInTheDocument();
  });
});
