import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { psql, servers } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// The AI backtest report at the widths people use (390 phone, 768 tablet upright, 1024 tablet on its side, 1280
// desktop) with three runs: the run picker's labels (day, time, size, an 80-character model name) are longer than
// the screen, and the page never scrolls sideways. On a touch screen, and below 44 rem, every target is 44 px. jsdom
// does no layout, so this is measured in a browser.

const model = 'openrouter/anthropic/claude-sonnet-5-5-extended-context-preview-2026-11-very-long-name';
const widths = [{ width: 390, height: 844, touch: true }, { width: 768, height: 1024, touch: true }, { width: 1024, height: 768, touch: true }, { width: 1280, height: 800, touch: false }];

// overflow is how far the page scrolls sideways (scrollWidth − clientWidth, never innerWidth) and what ends past the edge.
async function overflow(page: Page): Promise<{ sideways: number; past: string[] }> {
  return page.evaluate(() => {
    const edge = document.documentElement.clientWidth;
    const past = Array.from(document.querySelectorAll<HTMLElement>('main *')).filter((element) => {
      const box = element.getBoundingClientRect();
      return box.width > 0 && box.right > edge + 0.5;
    }).slice(0, 5).map((element) => `${element.tagName.toLowerCase()}.${element.className} → ${Math.round(element.getBoundingClientRect().right)}`);
    return { sideways: document.documentElement.scrollWidth - edge, past };
  });
}

// smallTargets lists the report's controls under 44 px where a touch target must be 44 (a link inside text is exempt).
async function smallTargets(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    if (!matchMedia('(max-width: 44rem), (pointer: coarse)').matches) return [];
    return Array.from(document.querySelectorAll<HTMLElement>('main :is(button, select, a.button, .results-number, .results-sublink, .results-footer a, .bt-table th a)')).filter((element) => {
      const box = element.getBoundingClientRect();
      return box.width > 0 && (box.height < 43.5 || box.width < 43.5);
    }).slice(0, 5).map((element) => `${element.tagName.toLowerCase()} "${element.textContent?.trim().slice(0, 30)}" ${Math.round(element.getBoundingClientRect().width)}×${Math.round(element.getBoundingClientRect().height)}`);
  });
}

for (const size of widths) {
  test.describe(`at ${size.width} px`, () => {
    test.use({ viewport: { width: size.width, height: size.height }, hasTouch: size.touch });

    test(`the backtest report with three runs of a long model name never scrolls sideways at ${size.width} px`, async ({ page }) => {
      const suffix = `${size.width}-${Date.now()}-${process.pid}`;
      const desk = createWorkspaceWithSlug(`Narrow Backtest ${suffix}`, `owner-${suffix}@example.com`);
      await redeemLink(page, desk.url);
      const workspace = psql(`SELECT id FROM workspaces WHERE slug = '${desk.slug}'`);
      // Three finished runs, two of them in one minute, so the header shows the run picker with long labels.
      const ids = ['2026-11-28 22:53:39+00', '2026-11-28 23:10:05+00', '2026-11-28 23:10:41+00'].map((at) => psql(`INSERT INTO ai_backtest_runs (workspace_id, state,
          trigger, knowledge, requested_size, sample_size, considered, eligible, draft_source, draft_provider_label, draft_model, draft_effort, judge_source,
          judge_provider_label, judge_model, grader_version, created_at, started_at, finished_at)
        VALUES ('${workspace}', 'finished', 'manual', 'as_of_reply', 230, 230, 240, 230, 'server', 'Colliedesk AI', '${model}', 'low', 'server',
          'Colliedesk AI', '${model}', 'grade-1', '${at}', '${at}', '${at}') RETURNING id`).split('\n')[0]);
      await page.goto(`${servers.main}/results/backtest/${ids[2]}`);
      const picker = page.getByRole('combobox', { name: 'Run' });
      await expect(picker).toBeVisible();
      await expect(picker.locator('option')).toHaveCount(3);
      await expect(picker.locator('option').first()).toContainText(model);
      // Two runs of one minute read apart by their seconds.
      const labels = await picker.locator('option').allTextContents();
      expect(new Set(labels).size).toBe(3);
      expect(await overflow(page), 'nothing ends past the screen').toEqual({ sideways: 0, past: [] });
      const box = await picker.boundingBox();
      expect((box?.x ?? 0) + (box?.width ?? 0), 'the picker ends inside the screen').toBeLessThanOrEqual(size.width);
      expect(await smallTargets(page), 'every touch target is 44 px').toEqual([]);
    });

    test(`a comparison of three models with long names never scrolls sideways at ${size.width} px`, async ({ page }) => {
      const suffix = `compare-${size.width}-${Date.now()}-${process.pid}`;
      const desk = createWorkspaceWithSlug(`Narrow Compare ${suffix}`, `owner-${suffix}@example.com`);
      await redeemLink(page, desk.url);
      const workspace = psql(`SELECT id FROM workspaces WHERE slug = '${desk.slug}'`);
      const group = psql('SELECT gen_random_uuid()');
      // Three models of one comparison on one sample, in run order; the 80-character name is the first.
      const ids = [model, 'claude-haiku-5-5', `${model}-second`].map((name, index) => psql(`INSERT INTO ai_backtest_runs (workspace_id, state, trigger,
          knowledge, requested_size, sample_size, considered, eligible, draft_source, draft_provider_label, draft_model, draft_effort, judge_source,
          judge_provider_label, judge_model, grader_version, group_id, group_position, created_at, started_at, finished_at)
        VALUES ('${workspace}', 'finished', 'manual', 'as_of_reply', 200, 200, 240, 230, 'server', 'Colliedesk AI', '${name}', 'low', 'server',
          'Colliedesk AI', '${model}', 'grade-1', '${group}', ${index + 1}, '2026-11-28 22:53:39+00', '2026-11-28 22:53:39+00', '2026-11-28 23:20:00+00')
        RETURNING id`).split('\n')[0]);
      await page.goto(`${servers.main}/results/backtest/${ids[0]}`);
      await expect(page.getByRole('heading', { name: 'Models compared' })).toBeVisible();
      await expect(page.getByRole('group', { name: 'Showing' }).getByRole('button')).toHaveCount(3);
      // Below 44 rem a card per model, above it the table: one of the two is shown.
      const cards = page.getByRole('list', { name: 'Models compared on the same 200 conversations' });
      if (size.width < 704) await expect(cards).toBeVisible();
      else await expect(cards).toBeHidden();
      expect(await overflow(page), 'nothing ends past the screen').toEqual({ sideways: 0, past: [] });
      expect(await smallTargets(page), 'every touch target is 44 px').toEqual([]);
    });
  });
}
