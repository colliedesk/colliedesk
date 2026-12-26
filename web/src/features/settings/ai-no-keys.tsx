import type { AISettings } from '../../api/ai';
import { selfHostGuide } from '../../lib/self-host-guide';

// What every place says that would ask for an API key while the server has no key to encrypt one with.
const text = {
  notice: 'This server cannot store API keys yet.',
  body: 'Its key that encrypts stored API keys is not set up: ask whoever runs this server. They find the steps here:',
  guide: 'Self-hosting guide: the key that encrypts stored secrets',
};

// canAddProvider: a provider with a key needs a server that can store it; one without a key needs a server that lets
// workspaces use a model server on its own network.
export const canAddProvider = (settings: AISettings) => settings.can_store_keys || settings.allow_private_base_urls;

// whyNoProvider is why a feature without a provider cannot be used: usual ("Add a provider first."), or that nobody can
// add one here yet.
export const whyNoProvider = (settings: AISettings, usual: string) => (canAddProvider(settings) ? usual : text.notice);

export function NoKeysText() {
  return <><strong>{text.notice}</strong> {text.body}{' '}
    <a href={selfHostGuide('environment-variables.md', 'variables')} target="_blank" rel="noopener noreferrer">{text.guide}</a></>;
}
