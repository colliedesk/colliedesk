import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { ConflictError } from '../../api/client';
import type { AISettings } from '../../api/ai';
import { closeSheet, openSheet, page, provider, providerID, server, settings, slot } from './ai-fixtures';
import { refusal } from './ai-route';

test('a server without any provider explains the two ways to start, and every feature is off', () => {
  page();
  expect(screen.getByText('No AI provider yet.')).toBeInTheDocument();
  expect(screen.getByText(/Add your own key, or ask whoever runs this server/)).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Setup guide' })).toHaveAttribute('href', expect.stringContaining('environment-variables.md#ai-provider'));
  expect(screen.queryByText(/AI_SERVER_PROVIDER/)).toBeNull();
  for (const name of ['Triage suggestions on', 'Reply drafts on']) expect(screen.getByRole('switch', { name })).toBeDisabled();
  expect(screen.getAllByText('Add a provider first, then turn this on.')).toHaveLength(2);
  expect(screen.getByRole('switch', { name: 'Reply drafts on' })).toHaveAccessibleDescription('Add a provider first, then turn this on.');
});

test('an agent reads the settings and cannot change them', () => {
  page({ isAdmin: false, settings: settings({ server, slots: [slot({ source: 'server', model: 'claude-haiku-5-5', enabled: true, active: true }), slot({ slot: 'draft' })] }) });
  expect(screen.getByText('Only admins can change AI settings.')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Add provider/ })).not.toBeInTheDocument();
  expect(screen.getByRole('switch', { name: 'Triage suggestions on' })).toBeChecked();
  expect(screen.getByRole('switch', { name: 'Triage suggestions on' })).toBeDisabled();
  openSheet('Triage suggestions');
  expect(screen.getByRole('combobox', { name: 'Triage suggestions provider' })).toBeDisabled();
});

test('the consent banner turns both features on with the server provider, or goes away for now', () => {
  const { onConsent, onDismissConsent } = page({ showConsent: true, settings: settings({ server }) });
  const banner = screen.getByRole('region', { name: 'Turn on AI for Northwind' });
  expect(banner).toHaveTextContent('go to Colliedesk AI, which runs Anthropic’s Claude models (triage claude-haiku-5-5 · drafts claude-sonnet-5-5)');
  expect(banner).toHaveTextContent('Private notes are never sent');
  fireEvent.click(within(banner).getByRole('button', { name: 'Turn on suggestions and drafts' }));
  expect(onConsent).toHaveBeenCalled();
  fireEvent.click(within(banner).getByRole('button', { name: 'Not now' }));
  expect(onDismissConsent).toHaveBeenCalled();
});

test('a feature is switched on with its provider and model, and moving it sends the new provider', () => {
  const { onSetSlot } = page({ settings: settings({ server, providers: [provider()], slots: [slot({ source: 'server', model: 'claude-haiku-5-5' }), slot({ slot: 'draft' })] }) });
  fireEvent.click(screen.getByRole('switch', { name: 'Triage suggestions on' }));
  expect(onSetSlot).toHaveBeenLastCalledWith('triage', { source: 'server', effort: 'low', enabled: true });
  openSheet('Reply drafts');
  fireEvent.change(screen.getByRole('combobox', { name: 'Reply drafts provider' }), { target: { value: providerID } });
  expect(onSetSlot).toHaveBeenLastCalledWith('draft', { source: 'provider', provider_id: providerID, effort: 'low', enabled: false });
});

test('on the server provider a feature shows the operator’s model and offers no model to pick', () => {
  page({ settings: settings({ server, providers: [provider()], slots: [slot({ source: 'server', model: 'claude-haiku-5-5' }), slot({ slot: 'draft', source: 'server', model: 'claude-sonnet-5-5' })] }) });
  openSheet('Triage suggestions');
  expect(screen.queryByRole('combobox', { name: 'Triage suggestions model' })).not.toBeInTheDocument();
  expect(screen.getByText('Set by the server')).toBeInTheDocument();
  closeSheet();
  openSheet('Reply drafts');
  expect(screen.queryByRole('combobox', { name: 'Reply drafts model' })).not.toBeInTheDocument();
  expect(screen.getByText('Set by the server')).toBeInTheDocument();
  expect(screen.getByText('claude-sonnet-5-5')).toBeInTheDocument();
});

test('a feature on the server provider the operator switched off shows it greyed, says why on hover, and moves to another provider', async () => {
  const { onSetSlot } = page({ settings: settings({ server_off: { label: 'Colliedesk AI' }, providers: [provider()],
    slots: [slot({ source: 'server', model: 'claude-haiku-5-5', enabled: true, active: false, off_reason: 'server_provider_off' }), slot({ slot: 'draft' })] }) });
  openSheet('Triage suggestions');
  const triage = screen.getByRole('combobox', { name: 'Triage suggestions provider' });
  expect(triage).toHaveClass('ai-select-off');
  expect(within(triage).getByRole('option', { name: 'Colliedesk AI' })).toBeDisabled();
  expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();
  fireEvent.focus(triage);
  expect(await screen.findByRole('tooltip')).toHaveTextContent("Colliedesk AI, the server's default AI provider, is turned off.");
  fireEvent.keyDown(triage, { key: 'Escape' });
  await waitFor(() => expect(screen.queryByRole('tooltip')).not.toBeInTheDocument());
  fireEvent.change(triage, { target: { value: providerID } });
  expect(onSetSlot).toHaveBeenLastCalledWith('triage', { source: 'provider', provider_id: providerID, effort: 'low', enabled: true });
  closeSheet();
  // Nobody can pick it for another feature.
  openSheet('Reply drafts');
  expect(within(screen.getByRole('combobox', { name: 'Reply drafts provider' })).queryByRole('option', { name: 'Colliedesk AI' })).not.toBeInTheDocument();
});

test('a feature on a server provider the operator removed says it stopped and why', () => {
  page({ settings: settings({ slots: [slot({ source: 'server', model: 'claude-haiku-5-5', enabled: true, active: false, off_reason: 'server_provider_missing' }), slot({ slot: 'draft' })] }) });
  expect(screen.getByText('Stopped')).toBeInTheDocument();
  expect(screen.getByText(/removed the server provider/)).toBeInTheDocument();
});

test('providers show the key only by its last characters, and why a check failed', () => {
  const { onCheck } = page({ settings: settings({ providers: [provider({ used_by: ['triage'] }), provider({ id: '22222222-2222-4222-8222-222222222222', label: 'OpenRouter', kind: 'openai_compatible',
    base_url: 'https://openrouter.ai/api/v1', key_hint: 'a91f', check_status: 'failing', check_error_code: 'auth' })] }) });
  fireEvent.click(screen.getByRole('tab', { name: /Providers/ }));
  expect(screen.getByText('key ••••7Qx2')).toBeInTheDocument();
  expect(screen.getByText(/Refused the key \(401\) at the last check/)).toBeInTheDocument();
  expect(screen.getByText('3 more providers you can add.')).toBeInTheDocument();
  fireEvent.click(screen.getAllByRole('button', { name: 'Check' })[0]);
  expect(onCheck).toHaveBeenCalledWith(providerID);
});

test('adding a provider checks the fields, sends them, and shows a refusal under the field it is about', async () => {
  const { onAdd } = page();
  fireEvent.click(screen.getAllByRole('button', { name: /Add provider/ })[0]);
  const dialog = screen.getByRole('dialog', { name: 'Add a provider' });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Check and save' }));
  expect(within(dialog).getByText('Give the provider a name.')).toBeInTheDocument();
  expect(onAdd).not.toHaveBeenCalled();
  fireEvent.click(within(dialog).getByRole('radio', { name: /Other or self-hosted/ }));
  fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Office' } });
  fireEvent.change(within(dialog).getByLabelText('Base URL'), { target: { value: 'https://10.0.0.12/v1' } });
  fireEvent.change(within(dialog).getByLabelText('API key'), { target: { value: 'sk-1' } });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Type model names instead' }));
  fireEvent.change(within(dialog).getByLabelText('Model names'), { target: { value: 'llama, qwen ,' } });
  expect(within(dialog).getByLabelText('API key')).toHaveAttribute('type', 'password');
  onAdd.mockResolvedValueOnce({ field: 'base_url', text: 'This address is on a private network.' });
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Check and save' })); });
  expect(onAdd).toHaveBeenCalledWith({ kind: 'openai_compatible', label: 'Office', base_url: 'https://10.0.0.12/v1', api_key: 'sk-1', models: ['llama', 'qwen'] });
  expect(within(dialog).getByLabelText('Base URL')).toHaveAttribute('aria-invalid', 'true');
  expect(within(dialog).getByText('This address is on a private network.')).toBeInTheDocument();
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Check and save' })); });
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

test('the model search finds a model whatever punctuation, spacing, case or word order is typed', async () => {
  const { onListModels } = page();
  const all = ['gpt-5-mini', 'gpt-5.4-nano', 'gpt-6-sol', 'o3', 'claude-sonnet-4-6', 'claude-opus-4-6', 'gpt-5.6-terra', 'gpt-5', 'gpt-6.1-sol', 'gpt-5.5', 'gpt-6-luna', 'gpt-5.4'];
  onListModels.mockResolvedValueOnce(all);
  fireEvent.click(screen.getAllByRole('button', { name: /Add provider/ })[0]);
  const dialog = screen.getByRole('dialog', { name: 'Add a provider' });
  fireEvent.click(within(dialog).getByText('OpenAI', { exact: true }));
  fireEvent.change(within(dialog).getByLabelText('API key'), { target: { value: 'sk-1' } });
  await act(async () => { fireEvent.blur(within(dialog).getByLabelText('API key')); });
  const models = within(dialog).getByRole('group', { name: 'Models' });
  const search = within(models).getByRole('searchbox', { name: 'Search models' });
  const shown = (query: string) => {
    fireEvent.change(search, { target: { value: query } });
    return within(models).queryAllByRole('checkbox').map((box) => box.closest('label')?.textContent?.replace('Default', ''));
  };
  expect(shown('gpt5mini')).toEqual(['gpt-5-mini']);
  expect(shown('GPT 5 Mini')).toEqual(['gpt-5-mini']);
  expect(shown('mini gpt5')).toEqual(['gpt-5-mini']);
  expect(shown('gpt 5.4 nano')).toEqual(['gpt-5.4-nano']);
  expect(shown('sonnet 4.6')).toEqual(['claude-sonnet-4-6']);
  expect(shown('6.1sol')).toEqual(['gpt-6.1-sol']);
  expect(shown('  ')).toHaveLength(all.length);
  expect(shown('gemini')).toEqual([]);
});

test('the models a key may use are loaded and ticked instead of typed; the first ticked is the default', async () => {
  const { onAdd, onListModels } = page();
  onListModels.mockResolvedValueOnce(['claude-opus-5-5', 'claude-sonnet-5-5', 'claude-haiku-5-5']);
  fireEvent.click(screen.getAllByRole('button', { name: /Add provider/ })[0]);
  const dialog = screen.getByRole('dialog', { name: 'Add a provider' });
  expect(within(dialog).getByRole('button', { name: 'Load models' })).toBeDisabled();
  fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Team key' } });
  fireEvent.change(within(dialog).getByLabelText('API key'), { target: { value: 'sk-ant-1' } });
  // Leaving the key loads the list, so the next step is to pick.
  await act(async () => { fireEvent.blur(within(dialog).getByLabelText('API key')); });
  expect(onListModels).toHaveBeenCalledWith({ kind: 'anthropic', api_key: 'sk-ant-1' });
  const models = within(dialog).getByRole('group', { name: 'Models' });
  // The newest Sonnet is ticked as the default, not the newest (often dearest) model.
  expect(within(models).getByRole('checkbox', { name: /claude-opus-5-5/ })).not.toBeChecked();
  expect(within(models).getByRole('checkbox', { name: /claude-sonnet-5-5/ })).toBeChecked();
  expect(within(models).getByText('Default')).toBeInTheDocument();
  fireEvent.click(within(models).getByRole('checkbox', { name: /claude-haiku-5-5/ }));
  fireEvent.click(within(models).getByRole('checkbox', { name: /claude-sonnet-5-5/ }));
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Check and save' })); });
  expect(onAdd).toHaveBeenCalledWith({ kind: 'anthropic', label: 'Team key', api_key: 'sk-ant-1', models: ['claude-haiku-5-5'] });
});

test('a provider that keeps no list of models says why and takes typed names', async () => {
  const { onAdd, onListModels } = page();
  onListModels.mockResolvedValueOnce({ field: 'models', text: 'This provider does not list its models. Type the model names instead.' });
  fireEvent.click(screen.getAllByRole('button', { name: /Add provider/ })[0]);
  const dialog = screen.getByRole('dialog', { name: 'Add a provider' });
  fireEvent.click(within(dialog).getByRole('radio', { name: /Other or self-hosted/ }));
  fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Office' } });
  fireEvent.change(within(dialog).getByLabelText('Base URL'), { target: { value: 'https://llm.example.com/v1' } });
  fireEvent.change(within(dialog).getByLabelText('API key'), { target: { value: 'sk-1' } });
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Load models' })); });
  expect(onListModels).toHaveBeenCalledWith({ kind: 'openai_compatible', base_url: 'https://llm.example.com/v1', api_key: 'sk-1' });
  expect(within(dialog).getByText('This provider does not list its models. Type the model names instead.')).toBeInTheDocument();
  expect(within(dialog).getByLabelText('Model names')).toHaveAttribute('aria-invalid', 'true');
  fireEvent.change(within(dialog).getByLabelText('Model names'), { target: { value: 'qwen3' } });
  // Typing a name answers the refusal: the field is no longer marked wrong, and its help stays.
  expect(within(dialog).getByLabelText('Model names')).not.toHaveAttribute('aria-invalid');
  expect(within(dialog).getByText(/Separate with commas/)).toBeInTheDocument();
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Check and save' })); });
  expect(onAdd).toHaveBeenCalledWith({ kind: 'openai_compatible', label: 'Office', base_url: 'https://llm.example.com/v1', api_key: 'sk-1', models: ['qwen3'] });
});

test('a list loaded for a key changed since is dropped, and a list that fails on leaving the key keeps the focus where the person went', async () => {
  const { onListModels } = page();
  let first: (value: string[]) => void = () => {};
  onListModels.mockImplementationOnce(() => new Promise((resolve) => { first = resolve; }));
  onListModels.mockResolvedValueOnce({ field: 'api_key', text: 'The provider refused this key.' });
  fireEvent.click(screen.getAllByRole('button', { name: /Add provider/ })[0]);
  const dialog = screen.getByRole('dialog', { name: 'Add a provider' });
  const key = within(dialog).getByLabelText('API key');
  fireEvent.change(key, { target: { value: 'sk-old' } });
  await act(async () => { fireEvent.blur(key); });
  // The key changes while the old list is on its way: that list is not this key's.
  fireEvent.change(key, { target: { value: 'sk-new' } });
  await act(async () => { first(['claude-old-model']); });
  expect(within(dialog).queryByText('claude-old-model')).not.toBeInTheDocument();
  const name = within(dialog).getByLabelText('Name');
  await act(async () => { fireEvent.blur(key); name.focus(); });
  expect(within(dialog).getByText('The provider refused this key.')).toBeInTheDocument();
  expect(name).toHaveFocus();
});

test('models ticked for one provider are not sent after switching to another', async () => {
  const { onAdd, onListModels } = page();
  onListModels.mockResolvedValueOnce(['claude-sonnet-5-5']);
  fireEvent.click(screen.getAllByRole('button', { name: /Add provider/ })[0]);
  const dialog = screen.getByRole('dialog', { name: 'Add a provider' });
  fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Team' } });
  fireEvent.change(within(dialog).getByLabelText('API key'), { target: { value: 'sk-1' } });
  await act(async () => { fireEvent.blur(within(dialog).getByLabelText('API key')); });
  expect(within(dialog).getByRole('checkbox', { name: /claude-sonnet-5-5/ })).toBeChecked();
  fireEvent.click(within(dialog).getByRole('radio', { name: /^OpenAI/ }));
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Check and save' })); });
  expect(onAdd).not.toHaveBeenCalled();
  expect(within(dialog).getByText('Pick at least one model.')).toBeInTheDocument();
});

const cannotStore = 'This server cannot store API keys yet. Its key that encrypts stored API keys is not set up: ask whoever runs this server. They find the steps here: Self-hosting guide: the key that encrypts stored secrets';
const keyGuide = 'https://github.com/colliedesk/colliedesk/blob/main/docs/self-host/environment-variables.md#variables';

test('a server that cannot store keys says so on the page, where Add provider would be, and offers no key', () => {
  page({ settings: settings({ can_store_keys: false }) });
  const notice = screen.getByRole('status');
  expect(notice).toHaveTextContent(cannotStore);
  expect(within(notice).getByRole('link', { name: 'Self-hosting guide: the key that encrypts stored secrets' })).toHaveAttribute('href', keyGuide);
  expect(within(notice).getByRole('link', { name: 'Setup guide' })).toBeInTheDocument();
  expect(notice).not.toHaveTextContent('Add your own key');
  expect(notice).not.toHaveTextContent('MAILBOX_TOKEN_KEYS');
  expect(screen.queryByRole('button', { name: 'Add provider' })).not.toBeInTheDocument();
  // The switches say the same reason, not a step nobody can take.
  expect(screen.getByRole('switch', { name: 'Reply drafts on' })).toHaveAccessibleDescription('This server cannot store API keys yet.');
});

test('the Providers tab of a server that cannot store keys says why Add provider and Change key are off', () => {
  page({ settings: settings({ can_store_keys: false, providers: [provider()] }) });
  // Features has a provider and no notice, so it offers no Add provider that leads nowhere.
  expect(screen.queryByRole('button', { name: 'Add provider' })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('tab', { name: /Providers/ }));
  const panel = screen.getByRole('tabpanel');
  expect(panel).toHaveTextContent(cannotStore);
  expect(panel).not.toHaveTextContent('you can add');
  const add = screen.getByRole('button', { name: 'Add provider' });
  expect(add).toBeDisabled();
  expect(add).toHaveAccessibleDescription(cannotStore);
  const change = screen.getByRole('button', { name: 'Change key' });
  expect(change).toBeDisabled();
  expect(change).toHaveAccessibleDescription(cannotStore);
  expect(screen.getByRole('button', { name: 'Check' })).toBeEnabled();
});

test('the empty Providers tab of a server that cannot store keys does not ask for a key', () => {
  page({ initialTab: 'providers', settings: settings({ can_store_keys: false }) });
  expect(screen.getByRole('tabpanel')).toHaveTextContent(cannotStore);
  expect(screen.queryByText(/Add one with your own API key/)).not.toBeInTheDocument();
  expect(screen.queryByText(/Keys are encrypted on the server/)).not.toBeInTheDocument();
});

test('Add provider from the Backtest tab opens the Providers tab with the reason when no key can be stored', async () => {
  page({ initialTab: 'backtest', settings: settings({ can_store_keys: false }), backtest: (steps) => <button type="button" onClick={steps.addProvider}>Next step</button> });
  fireEvent.click(screen.getByRole('button', { name: 'Next step' }));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  const tab = screen.getByRole('tab', { name: /Providers/ });
  expect(tab).toHaveAttribute('aria-selected', 'true');
  await waitFor(() => expect(tab).toHaveFocus());
  expect(screen.getByRole('tabpanel')).toHaveTextContent(cannotStore);
});

test('a feature opened on a server that cannot store keys gives that as the reason its levels are off', () => {
  page({ settings: settings({ can_store_keys: false }) });
  for (const name of ['Triage suggestions', 'Reply drafts']) {
    const sheet = openSheet(name);
    expect(sheet).toHaveTextContent('This server cannot store API keys yet.');
    expect(sheet).not.toHaveTextContent('Add a provider first');
    closeSheet();
  }
});

test('a used-up allowance on a server that cannot store keys says so instead of offering Add provider', () => {
  page({ settings: settings({ can_store_keys: false, server, slots: [slot({ source: 'server', enabled: true, active: true })],
    allowance: { limit_micro_usd: 1, used_micro_usd: 1, resets_at: '2026-12-01T00:00:00Z', drafts_left: null } }) });
  const alert = screen.getByRole('alert');
  expect(alert).toHaveTextContent('allowance is used up');
  expect(alert).toHaveTextContent(cannotStore);
  expect(screen.queryByRole('button', { name: 'Add provider' })).not.toBeInTheDocument();
});

test('a server that cannot store keys but allows private addresses still adds a model server without a key', () => {
  page({ settings: settings({ can_store_keys: false, allow_private_base_urls: true }) });
  expect(screen.getByRole('status')).toHaveTextContent(cannotStore);
  const add = screen.getByRole('button', { name: 'Add provider' });
  expect(add).not.toHaveClass('primary-action');
  fireEvent.click(add);
  const dialog = screen.getByRole('dialog', { name: 'Add a provider' });
  // It opens on the one service that works; a service that needs a key says why it cannot be saved.
  expect(within(dialog).getByRole('radio', { name: /^Other or self-hosted/ })).toBeChecked();
  expect(within(dialog).queryByRole('alert')).not.toBeInTheDocument();
  expect(within(dialog).getByRole('button', { name: 'Check and save' })).toBeEnabled();
  fireEvent.click(within(dialog).getByRole('radio', { name: /^Anthropic/ }));
  expect(within(dialog).getByRole('alert')).toHaveTextContent(cannotStore);
  expect(within(within(dialog).getByRole('alert')).getByRole('link', { name: 'Self-hosting guide: the key that encrypts stored secrets' })).toHaveAttribute('href', keyGuide);
  expect(within(dialog).getByRole('button', { name: 'Check and save' })).toBeDisabled();
});

test('changing a key keeps the address, and says how to use another one', () => {
  page({ settings: settings({ providers: [provider({ kind: 'openai_compatible', base_url: 'https://openrouter.ai/api/v1' })] }) });
  fireEvent.click(screen.getByRole('tab', { name: /Providers/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Change key' }));
  const dialog = screen.getByRole('dialog', { name: 'Change the key of Team key' });
  expect(within(dialog).getByText('The address stays https://openrouter.ai/api/v1. To use another address, add a new provider.')).toBeInTheDocument();
});

test('changing to a key that fails says the old key still works', async () => {
  const { onSetKey } = page({ settings: settings({ providers: [provider()] }) });
  onSetKey.mockResolvedValueOnce({ field: 'api_key', text: 'The provider refused this key.' });
  fireEvent.click(screen.getByRole('tab', { name: /Providers/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Change key' }));
  const dialog = screen.getByRole('dialog', { name: 'Change the key of Team key' });
  fireEvent.change(within(dialog).getByLabelText('New key'), { target: { value: 'sk-bad' } });
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Check and replace' })); });
  expect(within(dialog).getByText(/Nothing changed: ••••7Qx2 is still in use./)).toBeInTheDocument();
});

test('deleting a provider names the features that will turn off', async () => {
  const { onRemove } = page({ settings: settings({ providers: [provider({ used_by: ['triage'] })] }) });
  fireEvent.click(screen.getByRole('tab', { name: /Providers/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Delete Team key' }));
  const dialog = screen.getByRole('alertdialog', { name: 'Delete Team key?' });
  expect(within(dialog).getByRole('listitem')).toHaveTextContent('Triage suggestions');
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Delete provider' })); });
  expect(onRemove).toHaveBeenCalledWith(providerID);
});

test('the history reads as sentences and never shows a key', () => {
  page({ settings: settings({ events: [
    { id: 'e1', kind: 'provider_key_changed', actor_agent_id: null, actor_name: 'Mai Tran', via_token: false, provider_id: providerID, provider_label: 'Team key', slot: null,
      detail: { from_hint: '3bQ1', to_hint: '7Qx2' }, created_at: '2026-10-22T08:00:00Z' },
    { id: 'e2', kind: 'slot_changed', actor_agent_id: null, actor_name: 'Mai Tran', via_token: true, provider_id: null, provider_label: 'Colliedesk AI', slot: 'draft',
      detail: { from: { enabled: false }, to: { enabled: true, provider_label: 'Colliedesk AI' } }, created_at: '2026-10-22T07:00:00Z' },
  ] }) });
  fireEvent.click(screen.getByRole('tab', { name: 'History' }));
  expect(screen.getByText(/changed the key of Team key \(••••3bQ1 → ••••7Qx2\)/)).toBeInTheDocument();
  expect(screen.getByText(/through an agent token/)).toBeInTheDocument();
  expect(screen.getByText(/turned on Reply drafts on Colliedesk AI/)).toBeInTheDocument();
});

test('a failed check is placed under the field it is about', () => {
  expect(refusal(new ConflictError('private', { code: 'ai_check_failed', check_error_code: 'blocked_address' }))).toEqual({ field: 'base_url', text: 'private' });
  expect(refusal(new ConflictError('refused', { code: 'ai_check_failed', check_error_code: 'auth' }))).toEqual({ field: 'api_key', text: 'refused' });
  expect(refusal(new ConflictError('no model', { code: 'ai_check_failed', check_error_code: 'model_not_found' }))).toEqual({ field: 'models', text: 'no model' });
  expect(refusal(new ConflictError('taken', { code: 'ai_provider_name_taken' }))).toEqual({ field: 'label', text: 'taken' });
  expect(refusal(new Error('API 500')).field).toBe('form');
});

test('the automatic runs are shown on triage and changed by an admin', async () => {
  const { onSetAutomatic } = page({ settings: settings({ server, slots: [slot({ source: 'server', model: 'claude-haiku-5-5', enabled: true, active: true }), slot({ slot: 'draft' })] }) });
  openSheet('Reply drafts');
  expect(screen.getByText('None: only when an agent asks')).toBeInTheDocument();
  closeSheet();
  openSheet('Triage suggestions');
  expect(screen.getByText('300 a day · 30 a minute')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Change the automatic limits' }));
  const dialog = screen.getByRole('dialog', { name: 'Automatic runs' });
  fireEvent.change(within(dialog).getByLabelText('A day (UTC)'), { target: { value: '500' } });
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Save' })); });
  expect(onSetAutomatic).toHaveBeenCalledWith(500, 30, 100, 200);
});

test('a number out of range marks its own field', async () => {
  const { onSetAutomatic } = page({ settings: settings({ server, slots: [slot({ source: 'server', model: 'claude-haiku-5-5', enabled: true, active: true }), slot({ slot: 'draft' })] }) });
  openSheet('Triage suggestions');
  fireEvent.click(screen.getByRole('button', { name: 'Change the automatic limits' }));
  const dialog = screen.getByRole('dialog', { name: 'Automatic runs' });
  fireEvent.change(within(dialog).getByLabelText('A minute'), { target: { value: '5000' } });
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Save' })); });
  expect(onSetAutomatic).not.toHaveBeenCalled();
  expect(within(dialog).getByLabelText('A minute')).toHaveAttribute('aria-invalid', 'true');
  expect(within(dialog).getByLabelText('A minute')).toHaveAccessibleDescription('Enter a whole number from 0 to 1000.');
  expect(within(dialog).getByLabelText('A day (UTC)')).not.toHaveAttribute('aria-invalid');
});

test('a paused day and a used-up allowance each say what happens and what to do', () => {
  page({ settings: settings({ server, slots: [slot({ source: 'server', model: 'claude-haiku-5-5', enabled: true, active: true }), slot({ slot: 'draft', source: 'server', model: 'claude-sonnet-5-5', enabled: true, active: true })],
    automatic: { per_day: 300, per_minute: 30, used_today: 300, paused_until: '2026-10-23T00:00:00Z', draft_per_day: 100, drafts_today: 0, drafts_paused_until: null, drafts_reserved_until: null, intake_per_day: 300, intake_today: 0, intake_paused_until: null, lookup_per_day: 200, lookups_today: 0 },
    allowance: { limit_micro_usd: 9_000_000, used_micro_usd: 9_000_000, resets_at: '2026-11-01T00:00:00Z', drafts_left: 0 } }) });
  expect(screen.queryByText(/drafts left/)).not.toBeInTheDocument();
  expect(screen.getByRole('status')).toHaveTextContent('Today’s limit of 300 is reached');
  expect(screen.getByRole('button', { name: 'Raise the daily limit' })).toBeInTheDocument();
  expect(screen.getByRole('alert')).toHaveTextContent('This month’s Colliedesk AI allowance is used up');
  expect(screen.getByRole('meter', { name: 'Allowance used this month' })).toHaveAttribute('aria-valuetext', '$9.00 of $9.00 used');
  expect(screen.getAllByText('Stopped: allowance used')).toHaveLength(2);
  expect(document.querySelector('.ai-st-ok')).toBeNull();
});

test('the usage tab is asked for when it opens and sums each feature', () => {
  const { onUsageMonth } = page({ usage: { month: '2026-10', allowance: null, rows: [
    { feature: 'draft', billed_to: 'server', provider_label: 'Colliedesk AI', calls: 87, failed: 1, automatic: 0, input_tokens: 740_000, output_tokens: 98_000, cost_micro_usd: 2_150_000, provider_cost: null },
    { feature: 'check', billed_to: 'workspace_key', provider_label: 'Team key', calls: 6, failed: 2, automatic: 0, input_tokens: 400, output_tokens: 100, cost_micro_usd: null, provider_cost: null },
  ] } });
  fireEvent.click(screen.getByRole('tab', { name: 'Usage' }));
  expect(onUsageMonth).toHaveBeenCalled();
  const rows = screen.getAllByRole('row');
  expect(rows[1]).toHaveTextContent('Reply drafts');
  expect(rows[1]).toHaveTextContent('$2.15');
  expect(rows[1]).toHaveTextContent('740.0k · 98.0k');
  expect(rows[2]).toHaveTextContent('Your key');
  expect(rows[2]).toHaveTextContent('—');
});

test('agents do not see the usage tab', () => {
  page({ isAdmin: false });
  expect(screen.queryByRole('tab', { name: 'Usage' })).not.toBeInTheDocument();
});

test('a paused feature says so on its row', () => {
  page({ settings: settings({ server, slots: [slot({ source: 'server', model: 'claude-haiku-5-5', enabled: true, active: true }), slot({ slot: 'draft' })],
    automatic: { per_day: 0, per_minute: 30, used_today: 0, paused_until: '2026-10-23T00:00:00Z', draft_per_day: 100, drafts_today: 0, drafts_paused_until: null, drafts_reserved_until: null, intake_per_day: 300, intake_today: 0, intake_paused_until: null, lookup_per_day: 200, lookups_today: 0 } }) });
  expect(screen.getByText('Paused until tomorrow')).toBeInTheDocument();
});

test('a server allowance of nothing reads as none included', () => {
  page({ settings: settings({ server, allowance: { limit_micro_usd: 0, used_micro_usd: 0, resets_at: '2026-11-01T00:00:00Z', drafts_left: 0 } }) });
  expect(screen.getByText(/No AI is included on this server/)).toBeInTheDocument();
});

test('the allowance says about how many reply drafts are left', () => {
  page({ settings: settings({ server, allowance: { limit_micro_usd: 9_000_000, used_micro_usd: 2_000_000, resets_at: '2026-11-01T00:00:00Z', drafts_left: 1240 } }) });
  expect(screen.getByText('About 1,240 reply drafts left')).toBeInTheDocument();
});

const triageLevel = () => screen.getByRole('group', { name: 'Triage: default for channels' });
const draftLevel = () => screen.getByRole('group', { name: 'Reply drafts: default for channels' });

test('an admin turns on automatic triage only through a dialog that says what it does', async () => {
  const onSetSlot = vi.fn();
  const on = slot({ source: 'provider', provider_id: providerID, model: 'claude-haiku-5-5', enabled: true, active: true, default_level: 'suggest' });
  page({ settings: settings({ providers: [provider({ used_by: ['triage'] })], slots: [on, slot({ slot: 'draft' })] }), onSetSlot });
  openSheet('Triage suggestions');
  expect(within(triageLevel()).getByRole('radio', { name: 'Suggest' })).toBeChecked();
  expect(screen.queryByRole('checkbox', { name: 'Tags' })).not.toBeInTheDocument();
  fireEvent.click(within(triageLevel()).getByRole('radio', { name: 'Auto' }));
  const dialog = await screen.findByRole('dialog', { name: 'Apply triage suggestions automatically?' });
  expect(within(dialog).getByText('New tickets get AI’s tags and priority on arrival.')).toBeInTheDocument();
  expect(onSetSlot).not.toHaveBeenCalled();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Turn on' }));
  expect(onSetSlot).toHaveBeenCalledWith('triage', { source: 'provider', provider_id: providerID, model: 'claude-haiku-5-5', effort: 'low', enabled: true, default_level: 'auto' });
});

test('an admin lowers triage to on demand at once, without a dialog', () => {
  const onSetSlot = vi.fn();
  const on = slot({ source: 'provider', provider_id: providerID, model: 'claude-haiku-5-5', enabled: true, active: true, default_level: 'suggest' });
  page({ settings: settings({ providers: [provider({ used_by: ['triage'] })], slots: [on, slot({ slot: 'draft' })] }), onSetSlot });
  openSheet('Triage suggestions');
  fireEvent.click(within(triageLevel()).getByRole('radio', { name: 'Off' }));
  // Only the sheet is open: no confirmation dialog came up.
  expect(screen.getAllByRole('dialog')).toHaveLength(1);
  expect(onSetSlot).toHaveBeenCalledWith('triage', expect.objectContaining({ default_level: 'off' }));
});

test('the channels that set their own level are listed under the feature, each linking to its AI tab', () => {
  const on = slot({ source: 'provider', provider_id: providerID, model: 'claude-haiku-5-5', enabled: true, active: true, default_level: 'suggest' });
  const level = (change: Partial<AISettings['channels'][number]>) => ({ channel_id: '44444444-4444-4444-8444-444444444444', channel_name: 'Zalo HC Labs', scope: 'group',
    slot: 'triage' as const, level: 'auto' as const, effective_level: 'auto' as const, off_reason: null, options: null, updated_by: null, updated_at: '2026-10-25T10:00:00Z', ...change });
  page({ settings: settings({ providers: [provider({ used_by: ['triage'] })], slots: [on, slot({ slot: 'draft' })],
    channels: [level({}), level({ scope: 'direct', level: 'off', effective_level: 'off' })] }) });
  openSheet('Triage suggestions');
  const chip = screen.getByRole('link', { name: 'Zalo HC Labs · Groups: Auto · One-to-one: Off' });
  expect(chip).toHaveAttribute('href', '/settings/channels/44444444-4444-4444-8444-444444444444?tab=ai');
  closeSheet();
  openSheet('Reply drafts');
  expect(screen.getByText('Every channel follows this default.')).toBeInTheDocument();
});

test('with automatic triage on, an admin picks what it applies, sees how it went, and turns it off at once', () => {
  const onSetSlot = vi.fn();
  const on = slot({ source: 'provider', provider_id: providerID, model: 'claude-haiku-5-5', enabled: true, active: true, default_level: 'auto', automatic: true, auto_parts: ['tags', 'priority'] });
  page({ settings: settings({ providers: [provider({ used_by: ['triage'] })], slots: [on, slot({ slot: 'draft' })], auto_triage: { applied: 212, undone: 9 } }), onSetSlot });
  openSheet('Triage suggestions');
  expect(screen.getByText('AI applied 212, undone 9')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('checkbox', { name: 'Assignee' }));
  expect(onSetSlot).toHaveBeenCalledWith('triage', expect.objectContaining({ auto_parts: ['tags', 'priority', 'assignee'] }));
  fireEvent.click(within(triageLevel()).getByRole('radio', { name: 'Suggest' }));
  expect(onSetSlot).toHaveBeenLastCalledWith('triage', expect.objectContaining({ default_level: 'suggest' }));
});

test('automatic triage waits for the feature to be on, and says when a provider change turned it off', () => {
  const off = slot({ source: 'provider', provider_id: providerID, model: 'claude-haiku-5-5' });
  page({ settings: settings({ providers: [provider()], slots: [off, slot({ slot: 'draft' })] }) });
  openSheet('Triage suggestions');
  expect(screen.getByText('Turn on Triage suggestions first.')).toBeInTheDocument();
  expect(triageLevel()).toBeDisabled();
  cleanup();
  const moved = { id: '33333333-3333-4333-8333-333333333333', kind: 'slot_changed' as const, actor_agent_id: null, actor_name: 'Mai Tran', via_token: false,
    provider_id: providerID, provider_label: 'Team key', slot: 'triage' as const, created_at: '2026-10-22T10:00:00Z',
    detail: { from: { enabled: true, automatic: true, provider_label: 'Colliedesk AI' }, to: { enabled: true, automatic: false, provider_label: 'Team key' } } };
  page({ settings: settings({ providers: [provider()], slots: [{ ...off, enabled: true, active: true }, slot({ slot: 'draft' })], events: [moved] }) });
  expect(screen.getByText(/Apply suggestions automatically turned off: Triage suggestions moved to Team key/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Turn on again' })).toBeInTheDocument();
});

test('an admin turns on automatic drafts only after a dialog estimates what they cost', async () => {
  const onSetSlot = vi.fn();
  const drafts = slot({ slot: 'draft', source: 'server', model: 'claude-sonnet-5-5', enabled: true, active: true });
  page({ settings: settings({ server, slots: [slot(), drafts], allowance: { limit_micro_usd: 9_000_000, used_micro_usd: 0, resets_at: '2026-11-01T00:00:00Z', drafts_left: 140 },
    auto_draft_estimate: { customer_messages: 412, draft_cost_micro_usd: 64_000 } }), onSetSlot });
  openSheet('Reply drafts');
  fireEvent.click(within(draftLevel()).getByRole('radio', { name: 'Suggest' }));
  const dialog = await screen.findByRole('dialog', { name: 'Write a draft for every customer message?' });
  expect(within(dialog).getByText('412 customer messages')).toBeInTheDocument();
  expect(within(dialog).getByText('$26.37 a month · $0.06 a draft')).toBeInTheDocument();
  expect(within(dialog).getByText(/Automatic drafts may use half: \$4\.50, about 70 drafts/)).toBeInTheDocument();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Turn on' }));
  expect(onSetSlot).toHaveBeenCalledWith('draft', expect.objectContaining({ source: 'server', enabled: true, default_level: 'suggest' }));
});

test('automatic drafts paused for the day say so and offer to raise the limit', () => {
  const drafts = slot({ slot: 'draft', source: 'server', model: 'claude-sonnet-5-5', enabled: true, active: true, default_level: 'suggest', automatic: true });
  const onSetAutomatic = vi.fn().mockResolvedValue(undefined);
  page({ settings: settings({ server, slots: [slot(), drafts],
    automatic: { per_day: 300, per_minute: 30, used_today: 100, paused_until: null, draft_per_day: 100, drafts_today: 100, drafts_paused_until: '2026-10-24T00:00:00Z', drafts_reserved_until: null, intake_per_day: 300, intake_today: 0, intake_paused_until: null, lookup_per_day: 200, lookups_today: 0 } }),
  onSetAutomatic });
  openSheet('Reply drafts');
  expect(screen.getByText('100 of 100 automatic drafts today.')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Raise the limit' }));
  expect(screen.getByRole('dialog', { name: 'Automatic runs' })).toBeInTheDocument();
  expect(screen.getByLabelText('Automatic drafts a day')).toHaveValue(100);
});

test('OpenAI and OpenRouter need only a key: their address is filled in', async () => {
  const { onAdd, onListModels } = page();
  onListModels.mockResolvedValueOnce(['openai/gpt-5', 'anthropic/claude-sonnet-5-5']);
  fireEvent.click(screen.getAllByRole('button', { name: /Add provider/ })[0]);
  const dialog = screen.getByRole('dialog', { name: 'Add a provider' });
  fireEvent.click(within(dialog).getByRole('radio', { name: /OpenRouter/ }));
  expect(within(dialog).queryByLabelText('Base URL')).not.toBeInTheDocument();
  fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Router' } });
  fireEvent.change(within(dialog).getByLabelText('API key'), { target: { value: 'sk-or-1' } });
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Load models' })); });
  expect(onListModels).toHaveBeenCalledWith({ kind: 'openai_compatible', base_url: 'https://openrouter.ai/api/v1', api_key: 'sk-or-1' });
  fireEvent.click(within(dialog).getByRole('checkbox', { name: /openai\/gpt-5/ }));
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Check and save' })); });
  expect(onAdd).toHaveBeenCalledWith({ kind: 'openai_compatible', label: 'Router', base_url: 'https://openrouter.ai/api/v1', api_key: 'sk-or-1', models: ['openai/gpt-5'] });
});

test('where the page says a person accepts each suggestion, it names the admin exception, Apply suggestions automatically', () => {
  page();
  openSheet('Triage suggestions');
  for (const claim of [/AI sends by itself only when an admin turned on Auto/, /An agent accepts or dismisses each one/]) {
    expect(screen.getAllByText(claim)[0]).toHaveTextContent(/unless an admin turns on Apply suggestions automatically/);
  }
});

test('the page never says nothing reaches a customer: the AI chat answers customers once an admin turns it on', () => {
  page();
  const intro = screen.getByRole('heading', { name: 'Built-in AI', level: 2 }).parentElement!;
  expect(intro).not.toHaveTextContent(/nothing reaches a customer/i);
  expect(intro).toHaveTextContent(/AI chat answers customers on your help center from its public articles, once an admin turns it on/);
});

test('the data notice says what a draft keeps, for how long, and that it is exported', () => {
  page({ settings: settings({ server }) });
  openSheet('Reply drafts');
  const notice = document.querySelector('.ai-sends');
  expect(notice).toHaveTextContent('Private notes are never sent. A draft keeps its text and your request for 90 days after it ended, and both are in the export.');
  expect(notice).not.toHaveTextContent('prompts are not stored');
});


test('a channel level equal to what it follows is not listed as differing, and a level the server lowered says why', () => {
  const on = slot({ source: 'provider', provider_id: providerID, model: 'claude-haiku-5-5', enabled: true, active: true, default_level: 'suggest' });
  const drafts = slot({ slot: 'draft', source: 'provider', provider_id: providerID, model: 'claude-haiku-5-5', enabled: true, active: true, default_level: 'off' });
  const level = (change: Partial<AISettings['channels'][number]>) => ({ channel_id: '44444444-4444-4444-8444-444444444444', channel_name: 'Contact form', scope: '',
    slot: 'draft' as const, level: 'off' as const, effective_level: 'off' as const, off_reason: null, options: null, updated_by: null, updated_at: '2026-10-25T10:00:00Z', ...change });
  const lowered = { id: '33333333-3333-4333-8333-333333333334', kind: 'channel_level_changed' as const, actor_agent_id: null, actor_name: 'Mai Tran', via_token: false,
    provider_id: null, provider_label: null, slot: 'intake' as const, created_at: '2026-10-25T10:00:00Z',
    detail: { channel_name: 'Zalo HC Labs', scope: 'group', before: 'auto', after: 'suggest', reason: 'model_changed', options_changed: false } };
  page({ settings: settings({ providers: [provider({ used_by: ['triage', 'draft'] })], slots: [on, drafts],
    channels: [level({}), level({ slot: 'triage', level: 'suggest', effective_level: 'suggest' })], events: [lowered] }) });
  openSheet('Triage suggestions');
  expect(screen.queryByRole('link', { name: /Contact form/ })).toBeNull();
  expect(screen.getByText('Every channel follows this default.')).toBeInTheDocument();
  closeSheet();
  openSheet('Reply drafts');
  expect(screen.queryByRole('link', { name: /Contact form/ })).toBeNull();
  expect(screen.getByText('Every channel follows this default.')).toBeInTheDocument();
  closeSheet();
  fireEvent.click(screen.getByRole('tab', { name: 'History' }));
  expect(screen.getByText(/moved Chat intake to another model, so it went down to Suggest on Zalo HC Labs · Groups/)).toBeInTheDocument();
});

test('chat intake has a row only where a chat channel collects messages; its default is Off or Suggest, Auto is per channel', () => {
  const intake = slot({ slot: 'intake', source: 'provider', provider_id: providerID, model: 'claude-haiku-5-5', enabled: true, active: true });
  const withIntake = settings({ providers: [provider({ used_by: ['intake'] })], slots: [slot(), slot({ slot: 'draft' }), intake] });
  page({ settings: withIntake });
  expect(screen.queryByText('Chat intake')).not.toBeInTheDocument();
  cleanup();
  const handlers = page({ settings: withIntake, chatChannels: true });
  openSheet('Chat intake');
  const level = screen.getByRole('group', { name: 'Intake: default for channels' });
  expect(within(level).getAllByRole('radio').map((radio) => radio.closest('label')?.textContent)).toEqual(['Off', 'Suggest']);
  expect(screen.getByText(/Auto is set on each chat channel/)).toBeInTheDocument();
  expect(screen.getByText('300 decisions a day, inside the automatic runs')).toBeInTheDocument();
  fireEvent.click(within(level).getByRole('radio', { name: 'Suggest' }));
  expect(handlers.onSetSlot).toHaveBeenCalledWith('intake', expect.objectContaining({ source: 'provider', provider_id: providerID, default_level: 'suggest' }));
});

test('an admin agrees that chat intake may send pictures or the customer\'s profile, and takes it back', async () => {
  const intake = slot({ slot: 'intake', source: 'provider', provider_id: providerID, model: 'claude-haiku-5-5', enabled: true, active: true });
  const onSourceConsent = vi.fn().mockResolvedValue(undefined);
  page({ chatChannels: true, onSourceConsent, settings: settings({ providers: [provider({ used_by: ['intake'] })], slots: [slot(), slot({ slot: 'draft' }), intake],
    source_consents: [{ source_class: 'images', consented_by: null, consented_at: '2026-10-25T08:00:00Z' }] }) });
  openSheet('Chat intake');
  const group = screen.getByRole('group', { name: 'What chat intake may send besides the messages' });
  const images = within(group).getByRole('switch', { name: 'Images customers sent' });
  const profile = within(group).getByRole('switch', { name: 'The customer’s profile' });
  expect(images).toBeChecked();
  expect(profile).not.toBeChecked();
  fireEvent.click(profile);
  expect(onSourceConsent).toHaveBeenCalledWith('contact_profile', true);
  fireEvent.click(images);
  expect(onSourceConsent).toHaveBeenCalledWith('images', false);
  cleanup();
  page({ isAdmin: false, chatChannels: true, onSourceConsent, settings: settings({ providers: [provider({ used_by: ['intake'] })], slots: [slot(), slot({ slot: 'draft' }), intake] }) });
  openSheet('Chat intake');
  expect(within(screen.getByRole('group', { name: 'What chat intake may send besides the messages' })).getByRole('switch', { name: 'Images customers sent' })).toBeDisabled();
});

test('Built-in AI keeps one short line, and the rest of what it does sits in its help tip', () => {
  page();
  expect(screen.getByText('Drafts, triage and the AI chat, and what each does alone.')).toBeVisible();
  expect(screen.getByText(/AI sends by itself only when an admin turned on Auto and every article it cites has earned it; otherwise a person presses Send\./)).not.toBeVisible();
  expect(screen.getByRole('button', { name: 'About Built-in AI' })).toHaveAccessibleDescription(/AI sends by itself only when an admin turned on Auto and every article it cites has earned it; otherwise a person presses Send\./);
});

// The page has two views: the built-in AI, and the outside agents that work through a token. The view is in the address.
test('AI & agents has the tabs Built-in AI and External AI agents, and shows only the one that is open', () => {
  page({ agents: <p>Agent tokens panel</p> });
  const tabs = screen.getByRole('tablist', { name: 'AI & agents' });
  expect(within(tabs).getAllByRole('tab').map((tab) => tab.textContent)).toEqual(['Built-in AI', 'External AI agents']);
  expect(within(tabs).getByRole('tab', { name: 'Built-in AI' })).toHaveAttribute('aria-selected', 'true');
  expect(screen.getByRole('switch', { name: 'Triage suggestions on' })).toBeInTheDocument();
  expect(screen.queryByText('Agent tokens panel')).not.toBeInTheDocument();
});

test('the External AI agents tab holds the agent tokens and none of the built-in AI', () => {
  page({ agents: <p>Agent tokens panel</p>, view: 'external' });
  expect(screen.getByRole('tab', { name: 'External AI agents' })).toHaveAttribute('aria-selected', 'true');
  expect(screen.getByText('Agent tokens panel')).toBeInTheDocument();
  expect(screen.queryByRole('switch', { name: 'Triage suggestions on' })).not.toBeInTheDocument();
});

test('choosing a view tells the address', () => {
  const onView = vi.fn();
  page({ agents: <p>Agent tokens panel</p>, onView });
  fireEvent.click(screen.getByRole('tab', { name: 'External AI agents' }));
  expect(onView).toHaveBeenCalledWith('external', 'click');
});

test('a person who may not read the AI settings sees the agent tokens alone, without tabs', () => {
  page({ builtIn: false, agents: <p>Agent tokens panel</p> });
  expect(screen.queryByRole('tablist', { name: 'AI & agents' })).not.toBeInTheDocument();
  expect(screen.getByText('Agent tokens panel')).toBeInTheDocument();
});

// The tab's aria-controls names the element that is its panel, for the built-in AI as for the agents.
test('each AI & agents tab controls a tabpanel that the tab labels', () => {
  page({ agents: <p>Agent tokens panel</p> });
  const tab = screen.getByRole('tab', { name: 'Built-in AI' });
  const panel = document.getElementById(tab.getAttribute('aria-controls')!);
  expect(panel).toHaveAttribute('role', 'tabpanel');
  expect(panel).toHaveAttribute('aria-labelledby', tab.id);
  expect(within(panel!).getByRole('switch', { name: 'Triage suggestions on' })).toBeInTheDocument();
  cleanup();
  page({ agents: <p>Agent tokens panel</p>, view: 'external' });
  const external = screen.getByRole('tab', { name: 'External AI agents' });
  expect(document.getElementById(external.getAttribute('aria-controls')!)).toHaveAttribute('role', 'tabpanel');
});

// Someone with no agent tokens to make or revoke has nothing on the External AI agents tab: it is not offered, and an
// address that names it opens the built-in AI.
test('without agent tokens to show there is no External AI agents tab, and a link to it opens the built-in AI', () => {
  page({ view: 'external' });
  expect(screen.queryByRole('tablist', { name: 'AI & agents' })).not.toBeInTheDocument();
  expect(screen.getByRole('switch', { name: 'Triage suggestions on' })).toBeInTheDocument();
});

// The tab names the view, so the panel does not name it again as a heading: its one line and its tip come first.
test('under the selected Built-in AI tab there is no heading that repeats the tab, and the panel is named by its tab', () => {
  page({ agents: <p>Agent tokens panel</p> });
  expect(screen.queryByRole('heading', { level: 2, name: 'Built-in AI' })).not.toBeInTheDocument();
  const panel = screen.getByRole('tabpanel', { name: 'Built-in AI' });
  expect(within(panel).getByText('Drafts, triage and the AI chat, and what each does alone.')).toBeInTheDocument();
  expect(within(panel).getByRole('button', { name: /Built-in AI/ })).toBeInTheDocument();
});

test('a page with no tabs keeps the heading of its one view', () => {
  page({});
  expect(screen.getByRole('heading', { level: 2, name: 'Built-in AI' })).toBeInTheDocument();
});

test('the Backtest tab sits between AI chat and Usage, and its steps move the page and the focus to the tab they open', async () => {
  const steps: { openFeatures: () => void; addProvider: () => void }[] = [];
  page({ settings: settings({ server }), backtest: (given) => { steps.push(given); return <p>Backtest panel</p>; } });
  expect(screen.getAllByRole('tab').map((tab) => tab.textContent)).toEqual(expect.arrayContaining(['AI chat', 'Backtest', 'Usage']));
  const names = screen.getAllByRole('tab').map((tab) => tab.textContent ?? '');
  expect(names.indexOf('Backtest')).toBe(names.indexOf('AI chat') + 1);
  expect(names.indexOf('Usage')).toBe(names.indexOf('Backtest') + 1);
  fireEvent.click(screen.getByRole('tab', { name: 'Backtest' }));
  expect(screen.getByText('Backtest panel')).toBeInTheDocument();
  act(() => steps[steps.length - 1].openFeatures());
  await waitFor(() => expect(screen.getByRole('tab', { name: 'Features' })).toHaveFocus());
  expect(screen.getByRole('tab', { name: 'Features' })).toHaveAttribute('aria-selected', 'true');
});

test('without a backtest panel (no results:read) the page has no Backtest tab', () => {
  page({ settings: settings({ server }) });
  expect(screen.queryByRole('tab', { name: 'Backtest' })).not.toBeInTheDocument();
});

test('the history names every provider and model a confirmed backtest sends the conversations to', () => {
  page({ settings: settings({ events: [
    { id: 'e3', kind: 'backtest_confirmed', actor_agent_id: null, actor_name: 'Mai Tran', via_token: false, provider_id: null, provider_label: null, slot: null,
      detail: { sample_size: 200, recipients: ['Colliedesk AI (claude-haiku-5-5)', 'OpenRouter (anthropic/claude-sonnet-5-5)'] }, created_at: '2026-11-29T08:00:00Z' },
  ] }) });
  fireEvent.click(screen.getByRole('tab', { name: 'History' }));
  expect(screen.getByText(/ran an AI backtest of 200 conversations, sent to Colliedesk AI \(claude-haiku-5-5\) and OpenRouter \(anthropic\/claude-sonnet-5-5\)/)).toBeInTheDocument();
});

test('the Procedures tab sits before Lookups, opens its list and offers no Add provider there', async () => {
  vi.stubGlobal('fetch', vi.fn(async (input: string) => new Response(JSON.stringify(String(input).includes('lookup-servers')
    ? { servers: [], server_limit: 5, tool_limit: 10, can_store_credentials: true, allowed_tools: 0 } : { items: [], limit: 50, live_limit: 20, suggestion: null }), { headers: { 'Content-Type': 'application/json' } })));
  page({ settings: settings({ server }) });
  const names = screen.getAllByRole('tab').map((tab) => tab.textContent ?? '');
  expect(names.indexOf('Procedures')).toBe(names.findIndex((name) => name.startsWith('Providers')) + 1);
  expect(names.indexOf('Lookups')).toBe(names.indexOf('Procedures') + 1);
  fireEvent.click(screen.getByRole('tab', { name: 'Procedures' }));
  expect(await screen.findByRole('heading', { name: 'Tell AI how your team handles a request' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Add provider/ })).not.toBeInTheDocument();
  vi.unstubAllGlobals();
});

test('leaving the Procedures tab with unsaved text asks first, for another tab and for the other view', async () => {
  vi.stubGlobal('fetch', vi.fn(async (input: string) => new Response(JSON.stringify(String(input).includes('lookup-servers')
    ? { servers: [], server_limit: 5, tool_limit: 10, can_store_credentials: true, allowed_tools: 0 } : { items: [], limit: 50, live_limit: 20, suggestion: null }), { headers: { 'Content-Type': 'application/json' } })));
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
  const onView = vi.fn();
  page({ settings: settings({ server }), view: 'built-in', onView, agents: <p>Agents outside.</p> });
  fireEvent.click(screen.getByRole('tab', { name: 'Procedures' }));
  fireEvent.click(await screen.findByRole('button', { name: 'New procedure' }));
  fireEvent.change(screen.getByLabelText('Steps'), { target: { value: 'Typed and not saved.' } });
  fireEvent.click(screen.getByRole('tab', { name: 'Features' }));
  expect(confirm).toHaveBeenCalledTimes(1);
  expect(screen.getByLabelText('Steps')).toHaveValue('Typed and not saved.');
  fireEvent.click(screen.getByRole('tab', { name: 'External AI agents' }));
  expect(confirm).toHaveBeenCalledTimes(2);
  expect(onView).not.toHaveBeenCalled();
  confirm.mockRestore();
  vi.unstubAllGlobals();
});
