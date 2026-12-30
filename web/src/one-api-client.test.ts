// @vitest-environment node
import { readFileSync, readdirSync } from 'node:fs';
import { expect, test } from 'vitest';

// Screens call the server through api/client.ts, whose sessionFetch names the workspace of every request.
// A file here calls the network itself, and says why.
const own: Record<string, string> = {
  'api/session-fetch.ts': 'the one that carries the session',
  'api/client.ts': 'signs in to a workspace with a cloud token, before there is a session',
  'api/cloud-signup.ts': 'signs up, before there is a session',
  'api/results.ts': 'reads a shared result without a session',
  'operator/api.ts': 'the operator console, a separate app with its own session',
  'features/kb/media-api.ts': 'XMLHttpRequest reports upload progress, fetch does not',
  'features/kb/article-editor.tsx': 'reads a pasted data: or blob: image',
  'features/kb/annotate/use-source-image.ts': 'reads an image file',
  'features/settings/web-form-section.tsx': 'sample code for the customer to copy',
};

const root = new URL('./', import.meta.url);
const callers = readdirSync(root, { recursive: true, encoding: 'utf8' })
  .filter(path => /\.tsx?$/.test(path) && !/\.(?:test|fixture)\.|generated/.test(path))
  .filter(path => /(?<![\w.])(?:(?:window|globalThis)\.)?fetch\(|new XMLHttpRequest/.test(readFileSync(new URL(path, root), 'utf8')));

test('only the listed files call the network themselves; a screen uses api/client.ts', () => {
  expect(callers.sort()).toEqual(Object.keys(own).sort());
});
