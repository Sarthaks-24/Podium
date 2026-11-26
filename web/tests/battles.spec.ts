// The battle screen and its results (v2.2.0, stage J3), against the running
// room of tests/mocks/battle-play.ts. The screens are swept at 375, 768,
// 1024 and 1440 px in light and dark (no sideways scroll, one h1, axe). The
// flows cover Run, Submit and a verdict that names the failing test only,
// the score table following the room, Give up, the host's End battle, the
// timer ending the battle, the reason a battle is unrated, the finalising
// notice, and a keyboard-only path through switching a problem, Submit and
// Give up.
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { AXE_TAGS } from './axe';
import { tabTo } from './keyboard';
import { codeEditor } from './locators';
import { BattlesServer } from './mocks/battles';
import { CODE, installPlay, PlayRoom } from './mocks/battle-play';
import { THEMES, WIDTHS } from './audit/paths';

const SETTINGS = { topics: ['arrays'], difficulty: 'medium', problems: 3, minutes: 30, rated: true };

/** Student 1 (Fast Fox) hosts room K7Q2; 2 and 3 join; the host starts it. */
function started(options: { endsInMs?: number } = {}) {
  const server = new BattlesServer();
  expect(server.create(1, SETTINGS).status).toBe(201);
  for (const id of [2, 3]) expect(server.join(id, CODE).status).toBe(200);
  expect(server.start(1, CODE).status).toBe(200);
  const play = new PlayRoom(server, 3);
  if (options.endsInMs !== undefined) play.endsAt = Date.now() + options.endsInMs;
  return { server, play };
}

async function open(page: Page, { server, play }: { server: BattlesServer; play: PlayRoom }, user: number, path = `/battles/play/${CODE}`) {
  await installPlay(page, server, play, user);
  await page.goto(path);
}

async function ready(page: Page) {
  await expect(codeEditor(page)).toBeAttached({ timeout: 20_000 });
  await expect(page.locator('.cm-content')).toHaveAttribute('data-language', /.+/);
}

async function type(page: Page, text: string) {
  await page.locator('.cm-content').click();
  await page.keyboard.press('Control+A');
  await page.keyboard.type(text);
}

async function settle(page: Page) {
  await page.evaluate(() => document.fonts.ready);
  await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => resolve(null))));
}

interface Screen {
  name: string;
  user: number;
  path?: string;
  setup?: (room: ReturnType<typeof started>) => void;
  ready: (page: Page) => Promise<unknown>;
  steps?: (page: Page) => Promise<void>;
}

const solved = (room: ReturnType<typeof started>) => {
  room.play.solve(1, 1, 7 * 60_000);
  room.play.solve(2, 1, 9 * 60_000, 1);
  room.play.miss(2, 2, 2);
  room.play.solve(1, 2, 14 * 60_000);
};

const ended = (room: ReturnType<typeof started>) => {
  solved(room);
  room.play.rated = true;
  room.play.end('timer');
};

const SCREENS: Screen[] = [
  { name: 'battle', user: 2, ready: ready },
  {
    name: 'battle-scores',
    user: 2,
    setup: solved,
    ready,
    steps: async (page) => {
      await page.getByRole('button', { name: 'Scores' }).click();
      await expect(page.getByRole('table', { name: /Scores/ })).toBeVisible();
      await expect(page.getByTestId('battle-summary')).toContainText('You are in place 2 of 3');
    },
  },
  {
    name: 'battle-give-up',
    user: 2,
    setup: (r) => r.play.giveUp(2),
    ready: async (page) => {
      await ready(page);
      await expect(page.getByText('You gave up this battle, so Run and Submit are off.').first()).toBeVisible();
    },
  },
  {
    name: 'battle-end-confirm',
    user: 1,
    ready,
    steps: async (page) => {
      await page.getByRole('button', { name: 'End battle' }).first().click();
      await expect(page.getByRole('dialog', { name: 'End battle?' })).toBeVisible();
    },
  },
  {
    name: 'battle-results',
    user: 2,
    path: '/battles/1/results',
    setup: (r) => {
      ended(r);
      r.play.finalise();
    },
    ready: (p) => expect(p.getByText('This battle counted for ratings.')).toBeVisible(),
  },
  {
    name: 'battle-results-finalising',
    user: 2,
    path: '/battles/1/results',
    setup: ended,
    ready: (p) => expect(p.getByText(/Scores are being finalised/)).toBeVisible(),
  },
  {
    name: 'battle-results-unrated',
    user: 2,
    path: '/battles/1/results',
    setup: (r) => {
      ended(r);
      r.play.rated = false;
      r.play.unratedReason = 'too_few_solvers';
      r.play.finalise();
    },
    ready: (p) => expect(p.getByText('Fewer than two players solved a problem.')).toBeVisible(),
  },
];

for (const theme of THEMES) {
  test.describe(`${theme} theme`, () => {
    test.use({ colorScheme: theme });

    for (const screen of SCREENS) {
      test(screen.name, async ({ page }) => {
        const room = started();
        screen.setup?.(room);
        await page.setViewportSize({ width: 1440, height: 900 });
        await open(page, room, screen.user, screen.path);
        await screen.ready(page);
        await screen.steps?.(page);
        for (const width of WIDTHS) {
          await page.setViewportSize({ width, height: width < 768 ? 812 : 900 });
          await settle(page);
          const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          expect(overflow, `horizontal overflow at ${width}px`).toBeLessThanOrEqual(0);
          await expect(page.locator('h1')).toHaveCount(1);
          const results = await new AxeBuilder({ page }).withTags(AXE_TAGS).analyze();
          expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`), `axe at ${width}px`).toEqual([]);
        }
      });
    }
  });
}

test.describe('battle flows', () => {
  test.use({ viewport: { width: 1440, height: 900 } });

  test('Run shows the examples, Submit shows the verdict and the failing test, nothing more', async ({ page }) => {
    const room = started();
    await open(page, room, 2);
    await ready(page);
    await expect(page.getByRole('heading', { level: 1 })).toContainText('Problem 1 title');

    await page.getByRole('button', { name: 'Run', exact: true }).first().click();
    await expect(page.getByRole('heading', { name: 'Run on the examples' })).toBeVisible();
    await expect(page.getByText('Example 1').first()).toBeVisible();

    await type(page, 'int main() { /* WRONG */ }');
    await page.getByRole('button', { name: 'Submit' }).click();
    await expect(page.getByText('Wrong answer on test 3').first()).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole('button', { name: /^Problem 1, Problem 1 title, not solved yet/ })).toBeVisible();
    // A Submit shows no input, expected output or program output of a hidden test.
    await expect(page.locator('#ws-rpanel-submissions').getByText('Expected')).toHaveCount(0);
    await expect(page.locator('#ws-rpanel-submissions').getByText('Your output')).toHaveCount(0);

    await type(page, 'int main() { return 0; }');
    await page.getByRole('button', { name: 'Submit' }).click();
    await expect(page.locator('#ws-rpanel-submissions').getByText('Accepted').first()).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole('button', { name: /^Problem 1, Problem 1 title, solved/ })).toBeVisible();
    expect(room.play.log.filter((l) => l.startsWith('submit'))).toHaveLength(2);
  });

  test('the score table follows the room', async ({ page }) => {
    const room = started();
    await open(page, room, 2);
    await ready(page);
    await page.getByRole('button', { name: 'Scores' }).click();
    const table = page.getByRole('table', { name: /Scores/ });
    await expect(table).toBeVisible();
    await expect(table.getByRole('row')).toHaveCount(4);
    await expect(page.getByTestId('battle-summary')).toContainText('You are in place 1 of 3, with 0 problems of 3 solved.');

    room.play.solve(1, 1, 7 * 60_000 + 5000);
    await expect(page.getByTestId('battle-summary')).toContainText('You are in place 2 of 3', { timeout: 10_000 });
    const first = table.getByRole('row').nth(1);
    await expect(first.getByRole('rowheader')).toContainText('Fast Fox');
    await expect(first).toContainText('7:05');

    room.play.solve(2, 1, 9 * 60_000, 2);
    room.play.solve(2, 2, 12 * 60_000);
    await expect(page.getByTestId('battle-summary')).toContainText('You are in place 1 of 3, with 2 problems of 3 solved.', { timeout: 10_000 });
    // 9:00 plus two wrong tries at 5 minutes each, and 12:00.
    await expect(table.getByRole('row').nth(1)).toContainText('31:00');
  });

  test('Give up asks first, then the editor is read-only and Run and Submit are off', async ({ page }) => {
    const room = started();
    await open(page, room, 2);
    await ready(page);
    await page.getByRole('button', { name: 'Give up' }).first().click();
    const dialog = page.getByRole('dialog', { name: 'Give up the battle?' });
    await expect(dialog).toBeVisible();
    await dialog.getByRole('button', { name: 'Cancel' }).click();
    expect(room.play.log).toEqual([]);

    await page.getByRole('button', { name: 'Give up' }).first().click();
    await page.getByRole('dialog', { name: 'Give up the battle?' }).getByRole('button', { name: 'Give up' }).click();
    await expect(page.getByText('You gave up this battle, so Run and Submit are off.').first()).toBeVisible();
    expect(room.play.log).toEqual(['give-up 2']);
    await expect(page.getByRole('button', { name: 'Submit' })).toBeDisabled();
    await expect(page.getByRole('button', { name: 'Run', exact: true }).first()).toBeDisabled();
    await expect(page.locator('.cm-content')).toHaveAttribute('contenteditable', 'false');
    // The player keeps watching.
    await expect(page.getByRole('button', { name: 'Give up' })).toHaveCount(0);
    await page.getByRole('button', { name: 'Scores' }).click();
    await expect(page.getByRole('table', { name: /Scores/ })).toContainText('gave up');
  });

  test('only the host can end the battle, and the question says it is unrated', async ({ page }) => {
    const room = started();
    await open(page, room, 2);
    await ready(page);
    await expect(page.getByRole('button', { name: 'End battle' })).toHaveCount(0);

    const host = await page.context().newPage();
    await open(host, room, 1);
    await ready(host);
    await host.getByRole('button', { name: 'End battle' }).first().click();
    const dialog = host.getByRole('dialog', { name: 'End battle?' });
    await expect(dialog).toContainText('is unrated');
    await dialog.getByRole('button', { name: 'End battle' }).click();
    await expect(host).toHaveURL(/\/battles\/1\/results$/);
    await expect(host.getByText('The host ended the battle early.')).toBeVisible();
    // The other player is moved to the results too.
    await expect(page).toHaveURL(/\/battles\/1\/results$/, { timeout: 15_000 });
  });

  test('the timer ends the battle and the results first say the scores are being finalised', async ({ page }) => {
    const room = started({ endsInMs: 12_000 });
    solved(room);
    await open(page, room, 2);
    await ready(page);
    await expect(page.getByText('Time is up.').first()).toBeVisible({ timeout: 25_000 });
    await expect(page).toHaveURL(/\/battles\/1\/results$/, { timeout: 30_000 });
    await expect(page.getByText(/Scores are being finalised/)).toBeVisible();
    await expect(page.getByRole('columnheader', { name: 'Change' })).toHaveCount(0);

    room.play.finalise();
    await expect(page.getByText('This battle counted for ratings.')).toBeVisible({ timeout: 10_000 });
    await expect(page.getByText(/Scores are being finalised/)).toHaveCount(0);
    const row = page.getByRole('row').filter({ hasText: 'Fast Fox' });
    await expect(row).toContainText('1200');
    await expect(row).toContainText('1216');
    await expect(row).toContainText('+16');
  });

  test('an unrated battle says why in plain words', async ({ page }) => {
    const reasons: [string, string][] = [
      ['host_chose', 'The host chose an unrated battle.'],
      ['admin_ended', 'An admin ended the battle.'],
      ['host_ended', 'The host ended the battle early.'],
      ['too_few_solvers', 'Fewer than two players solved a problem.'],
    ];
    for (const [reason, text] of reasons) {
      const room = started();
      room.play.rated = false;
      room.play.unratedReason = reason;
      room.play.end('timer');
      room.play.finalise();
      const p = await page.context().newPage();
      await open(p, room, 2, '/battles/1/results');
      await expect(p.getByText('This battle did not count for ratings.')).toBeVisible();
      await expect(p.getByText(text)).toBeVisible();
      await p.close();
    }
  });

  test('keyboard only: switch problem, Submit, Give up', async ({ page }) => {
    const room = started();
    await open(page, room, 2);
    await ready(page);
    // Tab inside the editor indents, so each leg starts from the Battles link in the bar.
    const start = () => page.getByRole('link', { name: 'Battles', exact: true }).first().focus();
    await start();
    await tabTo(page, page.getByRole('button', { name: /^Problem 2, / }));
    await page.keyboard.press('Enter');
    await expect(page.getByRole('heading', { level: 1 })).toContainText('Problem 2 title');
    await expect(page.getByRole('button', { name: /^Problem 2, / })).toHaveAttribute('aria-current', 'true');

    await page.locator('.cm-content').focus();
    await page.keyboard.press('Control+Enter');
    await expect(page.locator('#ws-rpanel-submissions').getByText('Accepted').first()).toBeVisible({ timeout: 15_000 });

    await start();
    await tabTo(page, page.getByRole('button', { name: 'Give up' }).first());
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Give up the battle?' });
    await expect(dialog).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(page.getByRole('button', { name: 'Give up' }).first()).toBeFocused();
  });
});
