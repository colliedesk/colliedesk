import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, test } from 'vitest';
import { SettingsPage } from './settings-page';

afterEach(() => { localStorage.clear(); document.documentElement.removeAttribute('data-theme'); });

test('settings offers light and dark, light chosen by default', () => {
  render(<SettingsPage page="account" sessions={[]} invites={[]} timezone="UTC" />);
  expect(screen.getByRole('radio', { name: 'Light' })).toBeChecked();
  expect(screen.getByRole('radio', { name: 'Dark' })).not.toBeChecked();
});

test('choosing dark switches the page and remembers it', () => {
  render(<SettingsPage page="account" sessions={[]} invites={[]} timezone="UTC" />);
  fireEvent.click(screen.getByRole('radio', { name: 'Dark' }));
  expect(document.documentElement.dataset.theme).toBe('dark');
  expect(localStorage.getItem('colliedesk.theme')).toBe('dark');
  fireEvent.click(screen.getByRole('radio', { name: 'Light' }));
  expect(document.documentElement.dataset.theme).toBe('light');
  expect(localStorage.getItem('colliedesk.theme')).toBe('light');
});

test('a theme chosen in another tab moves the choice shown here and the page', () => {
  render(<SettingsPage page="account" sessions={[]} invites={[]} timezone="UTC" />);
  act(() => { window.dispatchEvent(new StorageEvent('storage', { key: 'colliedesk.theme', newValue: 'dark' })); });
  expect(screen.getByRole('radio', { name: 'Dark' })).toBeChecked();
  expect(document.documentElement.dataset.theme).toBe('dark');
});

test('the plan stays a link away beside the setup guide, and a workspace with trial emails offers to stop them', () => {
  render(<SettingsPage page="account" sessions={[]} invites={[]} timezone="UTC" onSetSetupGuideHidden={() => undefined} setupGuideHidden
    trialEmails={<div className="field" id="trial-emails"><label><input type="checkbox" defaultChecked />Emails from Chinh about your trial</label></div>} />);
  expect(screen.getByRole('link', { name: 'Open your setup plan' })).toHaveAttribute('href', '/setup');
  expect(screen.getByRole('checkbox', { name: 'Emails from Chinh about your trial' })).toBeChecked();
});
