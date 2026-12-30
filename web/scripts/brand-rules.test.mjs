// @vitest-environment node
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { expect, test } from 'vitest';

// Brand guideline rules of docs/internals/design.md that a stylesheet can break.
// "Colour means something" (rule 2): amber is focus, private
// notes and the pending status, nothing else. A warning uses the warning tokens (--warn, --warn-soft),
// so a reader never takes it for a private note.
const read = (path) => readFileSync(new URL(`../src/${path}`, import.meta.url), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '');
const amber = /var\(--(?:note-[a-z]+|focus|focus-ring|pending)\)/;

function rule(css, selector) {
  const at = css.indexOf(`\n${selector} {`);
  expect(at, `missing rule "${selector}"`).toBeGreaterThanOrEqual(0);
  return css.slice(at, css.indexOf('}', at));
}

const warnings = [
  // The Knowledge page banner "The help center is off": a neutral card, the warning colour on its icon.
  ['features/kb/kb.css', ['.kb-notice', '.kb-notice > svg']],
  // The thread badge "Unverified sender (web form)" and "Sender not verified".
  ['styles/components.css', ['.badge-none']],
];

for (const [file, selectors] of warnings) {
  test(`${selectors[0]} is a warning, not amber`, () => {
    const css = selectors.map((selector) => rule(read(file), selector)).join('\n');
    expect(css).not.toMatch(amber);
    expect(css).toMatch(/var\(--warn(?:-soft)?\)/);
  });
}

// Avatars (design.md, Rules): the hue tells people apart; it is low chroma, comes from tokens, and is
// never used for status. The initials stay readable (4.5:1) on every hue the app picks.
const tokens = readFileSync(new URL('../src/styles/tokens.css', import.meta.url), 'utf8');
const shared = tokens.match(/^:root \{([^}]*)\}/m)[1];
const token = (name) => Number(shared.match(new RegExp(`${name}:\\s*([0-9.]+)`))?.[1]);
const hues = readFileSync(new URL('../src/ui/avatar.tsx', import.meta.url), 'utf8').match(/const hues = \[([^\]]*)\]/)[1].split(',').map(Number);

// Relative luminance of an OKLCH colour (Björn Ottosson's OKLab matrices), clamped to sRGB.
function luminance(l, c, h) {
  const a = c * Math.cos((h * Math.PI) / 180), b = c * Math.sin((h * Math.PI) / 180);
  const [L, M, S] = [l + 0.3963377774 * a + 0.2158037573 * b, l - 0.1055613458 * a - 0.0638541728 * b, l - 0.0894841775 * a - 1.291485548 * b].map((v) => v ** 3);
  const clamp = (v) => Math.min(1, Math.max(0, v));
  const r = clamp(4.0767416621 * L - 3.3077115913 * M + 0.2309699292 * S);
  const g = clamp(-1.2684380046 * L + 2.6097574011 * M - 0.3413193965 * S);
  const bl = clamp(-0.0041960863 * L - 0.7034186147 * M + 1.707614701 * S);
  return 0.2126 * r + 0.7152 * g + 0.0722 * bl;
}

test('avatar colours come from tokens, not numbers in the component rule', () => {
  const avatar = rule(read('styles/components.css'), '.avatar');
  expect(avatar).toMatch(/background:\s*oklch\(var\(--avatar-lightness\) var\(--avatar-chroma\) var\(--avatar-hue\)\)/);
  expect(avatar).toMatch(/color:\s*oklch\(var\(--avatar-text-lightness\) var\(--avatar-text-chroma\) var\(--avatar-hue\)\)/);
});

test('avatar hues are low chroma and their initials pass 4.5:1 on every hue', () => {
  expect(token('--avatar-chroma')).toBeLessThanOrEqual(0.08);
  expect(token('--avatar-text-chroma')).toBeLessThanOrEqual(0.08);
  for (const hue of hues) {
    const tile = luminance(token('--avatar-lightness'), token('--avatar-chroma'), hue);
    const text = luminance(token('--avatar-text-lightness'), token('--avatar-text-chroma'), hue);
    expect((Math.max(tile, text) + 0.05) / (Math.min(tile, text) + 0.05), `hue ${hue}`).toBeGreaterThanOrEqual(4.5);
  }
});

// "Rings, not borders" (rule 4): the composer is a raised card on its ring; a 1px border on top of the
// ring drew a second outline. The amber focus outline and the amber note ring stay.
test('the composer card sits on its ring, without a border', () => {
  const components = read('styles/components.css');
  expect(rule(components, '.composer-card')).not.toMatch(/border:\s*1px/);
  expect(rule(components, '.composer-card')).toMatch(/box-shadow:\s*var\(--shadow-2\)/);
  expect(rule(components, '.composer-card[data-kind="note"]')).not.toMatch(/border-color/);
  expect(rule(components, '.composer-card[data-kind="note"]')).toMatch(/box-shadow:\s*inset 0 0 0 1px var\(--note-line\), var\(--shadow-2\)/);
  expect(rule(components, '.composer-card:focus-within')).toMatch(/outline:\s*2px solid var\(--focus\)/);
});

// "Ink, paper and one orange" (rule 2): the orange belongs to Colliedesk itself, the logo tile. Only the
// token file and the mark may name it, so it never turns up on a button, chip or warning.
test('the brand orange appears only in the logo', () => {
  const root = new URL('../src/', import.meta.url);
  const files = (dir) => readdirSync(dir).flatMap((name) => {
    const url = new URL(name, dir);
    return statSync(url).isDirectory() ? files(new URL(`${name}/`, dir)) : [url];
  });
  // The operator console draws the same mark coloured by class (its CSP allows no inline style).
  const allowed = ['styles/tokens.css', 'ui/logo.tsx', 'operator/operator.css'];
  const offenders = files(root)
    .filter((url) => /\.(css|tsx?)$/.test(url.pathname) && !url.pathname.endsWith('.test.tsx') && !url.pathname.endsWith('.test.ts'))
    .map((url) => url.pathname.slice(root.pathname.length))
    .filter((path) => !allowed.includes(path) && /#c2410c|--logo-tile/i.test(readFileSync(new URL(path, root), 'utf8')));
  expect(offenders).toEqual([]);
});

// Priority (design.md, Brand guideline): nothing is filled at rest. Urgent is a red arrow and red text and
// outranks High, an arrow and grey text; neither is a chip. The warning orange never marks a priority.
test('priority is an arrow and a word, Urgent red, nothing filled', () => {
  const css = read('styles/components.css');
  const high = rule(css, '.priority-high');
  const urgent = rule(css, '.priority-urgent');
  for (const r of [high, urgent]) {
    expect(r).not.toMatch(/var\(--warn(?:-soft)?\)/);
    expect(r).not.toMatch(/background:\s*var\(/);
  }
  expect(urgent).toMatch(/color:\s*var\(--danger\)/);
  expect(high).toMatch(/color:\s*var\(--text-2\)/);
});

// A plain notice is a neutral card: amber belongs to notes, focus and pending only.
test('a plain notice is neutral, not note amber', () => {
  expect(rule(read('ui/controls.css'), '.notice')).not.toMatch(amber);
  expect(rule(read('features/results/results.css'), '.results-notice')).not.toMatch(amber);
});

// The trial strip is the one notice filled at rest (owner 14/11/2026: the neutral card was lost among the
// others): ink in light, paper in dark, never the brand orange or a warning fill. Its warning mark mixes
// the warning colour into the strip's text, so tokens.css (shared with the operator console) does not grow.
test('the trial strip is ink, and its warning mark reads on it', () => {
  const css = read('styles/components.css');
  expect(rule(css, '.plan-banner')).toMatch(/background:\s*var\(--surface-inverse\)/);
  expect(rule(css, '.plan-banner p')).toMatch(/color:\s*var\(--text-inverse\)/);
  expect(rule(css, '.plan-banner .icon-warn')).toMatch(/color:\s*color-mix\(in srgb, var\(--warn\) 60%, var\(--text-inverse\)\)/);
  expect(read('styles/tokens.css')).not.toMatch(/--warn-on-inverse/);
  expect(rule(css, '.plan-banner')).not.toMatch(amber);
});

// The strip is one control-high line, 28 px (owner 15/11/2026: the 44 px card with a white button was too big): the plan
// choice is a text link with an arrow, and the close mark is a 24 px icon (44 px by touch).
test('the trial strip is one slim line with a text action', () => {
  const css = read('styles/components.css');
  expect(rule(css, '.plan-banner')).toMatch(/min-height:\s*var\(--control\)/);
  const action = rule(css, '.plan-banner .plan-banner-action');
  expect(action).toMatch(/background:\s*none/);
  expect(action).toMatch(/text-decoration:\s*underline/);
  expect(rule(css, '.plan-banner .plan-banner-close')).toMatch(/--control:\s*24px/);
});

// Rule 4: a box sits on a ring or a surface step, never a border and a ring at once.
test('a panel sits on its ring, without a border', () => {
  expect(rule(read('styles/layout.css'), '.panel')).not.toMatch(/border:\s*1px/);
});

// Serif is for page titles: h1s, the sign-in promise and the KB title field. Empty states and sections are sans.
test('IBM Plex Serif sets page titles only', () => {
  const files = ['styles/components.css', 'styles/layout.css', 'features/results/results.css', 'features/kb/kb.css', 'features/settings/ai-settings.css', 'features/autofix/autofix.css'];
  const offenders = files.flatMap((file) => [...read(file).matchAll(/([^{}]+)\{[^}]*var\(--font-display\)[^}]*\}/g)]
    .map((m) => m[1].trim()).filter((selector) => /\b(?:h2|h3|h4)\b/.test(selector)).map((selector) => `${file}: ${selector}`));
  expect(offenders).toEqual([]);
});

// Motion comes from the tokens, so prefers-reduced-motion (which zeroes them) stops it.
test('transitions use the motion tokens', () => {
  const files = ['styles/components.css', 'styles/layout.css', 'styles/base-plain.css', 'ui/controls.css'];
  const raw = files.flatMap((file) => [...read(file).matchAll(/transition:[^;}]*\b\d+m?s\b[^;}]*/g)].map((m) => `${file}: ${m[0]}`));
  expect(raw).toEqual([]);
});

// Icons draw the stroke the tokens declare.
test('icons read --icon-stroke', () => {
  expect(read('styles/base-plain.css')).toMatch(/\.icon\s*\{[^}]*stroke-width:\s*var\(--icon-stroke\)/);
  expect(readFileSync(new URL('../src/ui/icons.tsx', import.meta.url), 'utf8')).toMatch(/className=\{?["`']?icon/);
});

test('the help center palette is ink and paper', () => {
  const css = readFileSync(new URL('../../server/internal/helpcenter/static/site.css', import.meta.url), 'utf8');
  const tinted = [...css.matchAll(/--(paper|surface|ink|muted|rule|accent|accent-ink|accent-soft|tab):\s*#([0-9a-f]{6})/gi)]
    .filter(([, , hex]) => !(hex.slice(0, 2) === hex.slice(2, 4) && hex.slice(2, 4) === hex.slice(4, 6)))
    .map(([, name, hex]) => `--${name} #${hex}`);
  expect(tinted).toEqual([]);
});

test('the search palette sits above every popover of the frame, and Quick start above the open menus', () => {
  const layer = (file, selector) => Number(rule(read(file), selector).match(/z-index:\s*(\d+)/)?.[1]);
  const palette = layer('features/shell/command-palette.css', '.palette-backdrop');
  const quickStart = layer('styles/layout.css', '.quick-start-popover');
  expect(palette).toBeGreaterThan(quickStart);
  for (const menu of ['.filter-popover', '.action-popover']) expect(quickStart, menu).toBeGreaterThan(layer('styles/components.css', menu));
});

test('Quick start marks a finished step with the success disc and strikes its title through', () => {
  const css = read('features/onboarding/setup-checklist.css');
  const done = rule(css, '.checklist-step[data-state="done"] .setup-mark');
  // The disc is drawn in the success colour (currentColor), never a status colour of its own.
  expect(done).not.toMatch(/background|box-shadow/);
  expect(done).toMatch(/(?<![-\w])color:\s*var\(--ok\)/);
  expect(rule(css, '.checklist-step[data-state="done"] .setup-title')).toMatch(/text-decoration:\s*line-through/);
  // The next step's row is a link styled as a primary action: the link drops the button weight, and its lines
  // keep their own (the title bold, "Needs attention" bold, the rest regular), so no rule reweights a line under it.
  expect(rule(css, '.checklist-step > a.primary-action, .checklist-step > a.primary-action:hover')).toMatch(/font-weight:\s*400/);
  expect(css).not.toMatch(/\.primary-action \.setup-state/);
  expect(rule(css, '.setup-state[data-attention]')).toMatch(/font-weight:\s*600/);
});

test('the setup guide never styles .setup-step, the class of the email setup steps', () => {
  // Shared once: after the inbox had shown the guide, its grid squeezed each email step head into a 20 px column.
  const shared = read('features/onboarding/setup-checklist.css').split('\n').filter((line) => /\.setup-step(?![-\w])/.test(line));
  expect(shared).toEqual([]);
});

test('the email setup wizard styles only its own steps, never the setup guide rows that share the class name', () => {
  // Once Settings → Email has loaded, its stylesheet stays on the page; a bare .setup-step rule boxed the guide's rows.
  const bare = read('channels/email/email-setup.css').split('\n').filter((line) => /(^|[\s,])\.setup-step(?![-\w])/.test(line) && !/:where\(\.setup-steps\) > \.setup-step/.test(line));
  expect(bare).toEqual([]);
});

// One control height (design.md, Rules): every button, field and tab is --control, 28 px with a mouse and 44 px by
// touch (owner 15/11/2026: "chỗ to chỗ nhỏ"). These rules once set 28, 36, 40 px or no height at all.
test('frame controls and tabs take the one control height', () => {
  const layout = read('styles/layout.css');
  const components = read('styles/components.css');
  for (const [css, selector] of [[layout, '.sidebar-toggle'], [layout, '.topbar-search']]) expect(rule(css, selector)).not.toMatch(/--control:/);
  expect(rule(layout, '.sidebar-toggle')).toMatch(/width:\s*var\(--control\)/);
  expect(rule(layout, '.rail-avatar')).toMatch(/height:\s*var\(--control\)/);
  expect(rule(components, '.status-tabs label')).toMatch(/min-height:\s*var\(--control\)/);
  expect(rule(read('ui/controls.css'), '.seg-tabs-underline button')).toMatch(/min-height:\s*var\(--control\)/);
  expect(rule(read('features/inbox/mentions.css'), '.mentions-tab')).toMatch(/min-height:\s*var\(--control\)/);
  // --control is 32 px on :root and 44 px by touch, so a bare var(--control) is a real height everywhere.
  expect(read('styles/base-plain.css')).toMatch(/:root\s*\{\s*--control:\s*28px;\s*\}/);
  // Dense like the input it sits beside (owner 15/11/2026: "so với ô input mọi thứ đang to quá"): no control
  // outside the touch rules is taller than 28 px with a mouse.
  const files = readdirSync(new URL('../src/', import.meta.url), { recursive: true }).filter((f) => f.endsWith('.css') && !f.startsWith('operator'));
  const tall = files.flatMap((f) => read(f).split('\n').filter((line) => /(min-height|--control):\s*32px/.test(line)).map((line) => `${f}: ${line.trim().slice(0, 60)}`));
  expect(tall).toEqual([]);
});

// One page title size: every app page title is --fs-heading (26 px). The setup flow and the sign-in panel are
// full-screen moments with their own display size.
test('app page titles take the one heading size', () => {
  for (const [file, selector] of [['styles/layout.css', '.settings-page > header h1'], ['styles/layout.css', '.list-title h1'],
    ['features/results/results.css', '.results-title h1'], ['features/review/review.css', '.review-page > header h1'],
    ['features/contacts/contacts.css', '.contact-page .contact-name-row h1'], ['features/shell/locked.css', 'main.locked-screen > header h1'],
    ['features/autofix/autofix.css', '.af-page-head h1']]) {
    expect(rule(read(file), selector), `${file} ${selector}`).toMatch(/font:\s*500 var\(--fs-heading\)/);
  }
});

// The active place carries the brand: the current rail item and settings item have an orange icon, the open
// conversation an orange edge, the chosen status tab orange words.
test('the active place is marked in the brand colour', () => {
  const layout = read('styles/layout.css');
  expect(rule(layout, '.rail-link[aria-current="page"] svg')).toMatch(/color:\s*var\(--accent\)/);
  expect(rule(read('styles/components.css'), '.conversation-row[aria-current="true"]')).toMatch(/box-shadow:\s*inset 2px 0 var\(--accent\)/);
  expect(rule(read('styles/components.css'), '.status-tabs label:has(input:checked)')).toMatch(/color:\s*var\(--accent-text\)/);
});

// A button with a face is a key on its base, drawn in one place (styles/keys.css). One without a face says so with
// `--key: initial`, or it would carry a base under nothing and move under the mouse. The operator console has flat buttons.
test('a button without a face takes no base, and no button draws an edge of its own', () => {
  const files = readdirSync(new URL('../src/', import.meta.url), { recursive: true }).filter((f) => !f.startsWith('operator') && !f.includes('.test.'));
  const buttons = new Set(files.filter((f) => f.endsWith('.tsx')).flatMap((f) => [...read(f).matchAll(/<button\b(?:[^>]|=>)*?className=(?:"([^"]+)"|\{([^}]*)\})/g)]
    .flatMap(([, plain, code]) => (plain ? [plain] : [...code.matchAll(/'([^']+)'/g)].map(([, words]) => words)).flatMap((words) => words.split(/\s+/)))));
  const rules = files.filter((f) => f.endsWith('.css') && !f.endsWith('base-plain.css') && !f.endsWith('controls.css') && !f.endsWith('keys.css'))
    .flatMap((f) => [...read(f).replace(/\/\*[\s\S]*?\*\//g, '').matchAll(/([^{}]+)\{([^{}]*)\}/g)].map(([, selector, body]) => ({ f, selector: selector.trim().replace(/\s+/g, ' '), body })));
  // The last simple selector of a rule is what it styles.
  const isButton = ({ selector }) => selector.split(/,(?![^(]*\))/).some((one) => {
    const last = one.trim().split(/[\s>+~]+(?![^(]*\))/).at(-1).replace(/\[[^\]]*\]/g, '');
    return !/::|:hover|input|select/.test(last) && (/^button\b/.test(last) || [...last.matchAll(/\.([\w-]+)/g)].some(([, name]) => buttons.has(name)));
  });
  const flat = rules.filter((rule) => isButton(rule) && /background(-color)?:\s*(none|transparent)/.test(rule.body) && /border(-color)?:\s*(0|none|transparent)/.test(rule.body));
  const says = (rule) => /--key:/.test(rule.body);
  expect(flat.length).toBeGreaterThan(40);
  expect(flat.filter((rule) => !says(rule)).map(({ f, selector }) => `${f}: ${selector}`)).toEqual([]);
  expect(rules.filter((rule) => isButton(rule) && /border:\s*1px solid/.test(rule.body) && /box-shadow:\s*var\(--shadow-1\)/.test(rule.body)).map(({ f, selector }) => `${f}: ${selector}`)).toEqual([]);
  // The base's colour is named nowhere else, so no page paints a key of its own.
  expect(rules.filter((rule) => /--key-edge/.test(rule.body)).map(({ f }) => f)).toEqual([]);
});

// The way out is plain words beside the key, the same in every dialog: Cancel, Discard and Dismiss never have a face.
// Red (.danger-action) is for a Discard that itself throws saved work away, such as an unpublished draft.
test('Cancel, Discard and Dismiss are words, never a key', () => {
  const files = readdirSync(new URL('../src/', import.meta.url), { recursive: true }).filter((f) => /\.tsx?$/.test(f) && !f.startsWith('operator') && !f.includes('.test.'));
  // Every name the app gives those three words (cancel, teamCancel, discardDraft…).
  const names = [...new Set(files.flatMap((f) => [...read(f).matchAll(/(\w+): '(?:Cancel|Discard|Dismiss)'/g)].map(([, name]) => name)))].join('|');
  const wayOut = new RegExp(`[{?:]\\s*\\w+\\.(${names})\\s*\\}\\s*$`);
  const out = files.filter((f) => f.endsWith('.tsx')).flatMap((f) => read(f).split(/<(?:button|a|Link)(?=\s)/).slice(1).map((after) => after.split(/<\/(?:button|a|Link)>/)[0])
    .filter((button) => wayOut.test(button))
    .map((button) => ({ f, button: button.replace(/\s+/g, ' ').slice(0, 90) })));
  expect(out.length).toBeGreaterThan(80);
  expect(out.filter(({ button }) => !/className="[^"]*(ghost|link-button|link-action|icon-button|danger-action)/.test(button)).map(({ f, button }) => `${f}:${button}`)).toEqual([]);
});

// The guideline names the colours people copy. They are the ones the app draws, in both themes.
test('the main values in design.md are the values of the tokens', () => {
  const guide = readFileSync(new URL('../../docs/internals/design.md', import.meta.url), 'utf8').replace(/\s+/g, ' ');
  const [, light, dark] = guide.match(/Main values, light: (.*?) Dark: (.*?)\. /);
  const [day, night] = read('styles/tokens.css').split(':root[data-theme="dark"]').map((css) => Object.fromEntries([...css.matchAll(/(--[\w-]+):\s*(#[0-9a-f]{6})/g)].map(([, name, hex]) => [name, hex])));
  const names = { 'app background': '--surface-0', page: '--surface-0', panel: '--surface-1', text: '--text-1', 'primary action': '--accent', link: '--accent-text', 'focus (amber)': '--focus', focus: '--focus' };
  for (const [theme, words, tokens] of [['light', light, day], ['dark', dark, night]]) {
    const said = [...words.matchAll(/([a-z ()]+?) `(#[0-9a-f]{6})`/g)].map(([, name, hex]) => [name.trim(), hex]);
    expect(said.length, theme).toBeGreaterThanOrEqual(5);
    for (const [name, hex] of said) expect(`${name} ${hex}`, theme).toBe(`${name} ${tokens[names[name]]}`);
  }
});

// The main button of the access forms (sign-up, an invite, the name asked once) is as tall as the fields above it
// (owner 30/12/2026): --control, which is 44 px by touch and in a narrow window already.
test('the main button of an access form takes the one control height, like its fields', () => {
  for (const file of ['styles/components.css', 'styles/layout.css', 'features/auth/auth.css']) {
    const own = read(file).split('\n').filter((line) => /(\.cloud-signup|\.redeem-panel|\.name-form)[^{,]*\.primary-action[^{]*\{[^}]*(--control|height):/.test(line));
    expect(own, file).toEqual([]);
  }
});
