import { useState } from 'react';
import type { ReactNode } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';
import { Dialog } from './dialog';

// A page with the button that opens the dialog, as a person finds it: the button has the focus when it is pressed.
function Page({ alert, children }: { alert?: boolean; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  return <><button type="button" onClick={() => setOpen(true)}>Open</button>
    {open && <Dialog title="Add channel" alert={alert} closeLabel="Close" onClose={() => setOpen(false)} footer={<button type="button">Cancel</button>}>{children}</Dialog>}</>;
}

function open(children: ReactNode, alert = false) {
  render(<Page alert={alert}>{children}</Page>);
  const opener = screen.getByRole('button', { name: 'Open' });
  opener.focus();
  fireEvent.click(opener);
  return { opener, dialog: screen.getByRole(alert ? 'alertdialog' : 'dialog', { name: 'Add channel' }) };
}

test.each([['dialog', false], ['alertdialog', true]])('a %s that focuses nothing takes the focus itself; Escape closes it and the focus goes back to the button', (_, alert) => {
  const { opener, dialog } = open(<button type="button">Web form</button>, alert);
  expect(dialog).toHaveFocus();
  fireEvent.keyDown(document.activeElement!, { key: 'Escape' });
  expect(dialog).not.toBeInTheDocument();
  expect(opener).toHaveFocus();
});

test('a dialog that focuses a field keeps the focus there', () => {
  const { opener } = open(<input aria-label="Name" autoFocus />);
  expect(screen.getByRole('textbox', { name: 'Name' })).toHaveFocus();
  fireEvent.keyDown(document.activeElement!, { key: 'Escape' });
  expect(opener).toHaveFocus();
});

test('a field that does not ask for the focus does not get it, so a phone keeps its keyboard down', () => {
  const { dialog } = open(<input aria-label="Name" />);
  expect(dialog).toHaveFocus();
});

test('Shift+Tab from the dialog itself goes to its last control, not to the page behind', () => {
  const { dialog } = open(<button type="button">Web form</button>);
  fireEvent.keyDown(dialog, { key: 'Tab', shiftKey: true });
  expect(screen.getByRole('button', { name: 'Cancel' })).toHaveFocus();
});
