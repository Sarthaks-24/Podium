// The screens the audit visits (V201-16). To add one, add an entry:
//
//   name   the file stem of its screenshots and its heading in REPORT.md
//   path   the route to open
//   mock   installs the API mock (tests/mocks/) for the page
//   ready  optional: waits until the page has loaded (defaults to main or h1)
//   steps  optional: reaches the state to audit, for example opens a dialog
//
// A state that leaves a <dialog> open also gets the focus-after-Escape check.
import { expect, type Page, type Route } from '@playwright/test';
import * as ai from '../mocks/ai';
import { BattlesServer, install as installBattles } from '../mocks/battles';
import { CODE as BATTLE_CODE, installPlay, PlayRoom } from '../mocks/battle-play';
import * as contests from '../mocks/contests';
import * as pointsMock from '../mocks/points';
import * as bans from '../mocks/bans';
import * as problems from '../mocks/problems';
import * as ratings from '../mocks/ratings';
import * as screens from '../mocks/screens';
import * as workspace from '../mocks/workspace';
import { codeEditor } from '../locators';

export interface AuditScreen {
  name: string;
  path: string;
  mock: (page: Page) => Promise<unknown>;
  ready?: (page: Page) => Promise<void>;
  steps?: (page: Page) => Promise<void>;
}

type Json = Record<string, unknown>;

const bank = async (page: Page) => problems.mockApi(page);
const bankAccept = async (page: Page) => {
  const state = await problems.mockApi(page);
  state.problems[1].tags = ['AI draft'];
  state.problems[1].origin = 'ai';
  state.problems[1].validated = true;
  state.problems[1].validated_at = problems.T0;
  await page.route('**/api/me', (route) => json(route, 200, { ...problems.ADMIN, role: 'admin' }));
};
const bankRestoreTaken = async (page: Page) => {
  const state = await problems.mockApi(page);
  state.restoreTaken = true;
};
const contestsAs = (options: contests.Options) => (page: Page) => contests.mockApi(page, options);
const organiser = contestsAs({ who: 'organiser', phase: 'during' });

const json = (route: Route, status: number, body: unknown) => route.fulfill({ status, contentType: 'application/json; charset=utf-8', body: JSON.stringify(body) });

const bankLoaded = (page: Page) => expect(page.getByRole('link', { name: 'Interval covering', exact: true })).toBeVisible();
const acceptDialog = async (page: Page) => {
  await page.getByRole('checkbox', { name: 'Select A plus B' }).check();
  await page.getByRole('button', { name: 'Accept without review' }).click();
  await expect(page.getByRole('dialog', { name: 'Accept AI drafts without review' })).toBeVisible();
};
const bankTagRemoval = async (page: Page) => {
  await page.getByRole('checkbox', { name: 'Select A plus B' }).check();
  await page.getByLabel('Tag to remove').selectOption({ label: 'math' });
};
const contestsLoaded = (page: Page) => expect(page.getByRole('link', { name: 'Week 7 contest', exact: true })).toBeVisible();
const editorLoaded = (page: Page) => expect(page.getByLabel('Title', { exact: true })).toHaveValue('Week 6 contest');
const contestWorkspaceLoaded = (page: Page) => expect(page.getByRole('button', { name: 'Submit', exact: true })).toBeVisible();

/** Opens "Theme and colours" from the account menu (the Menu panel under 768 px). */
/** Full screen is simulated (the browser will not enter it here); then the exam starts. */
async function startFakeExam(page: Page, waitForExits = true) {
  await page.evaluate(() => {
    let el: Element | null = null;
    let hidden = false;
    Object.defineProperty(Document.prototype, 'fullscreenElement', { configurable: true, get: () => el });
    Object.defineProperty(Document.prototype, 'hidden', { configurable: true, get: () => hidden });
    (window as unknown as { leaveFullscreen: () => void }).leaveFullscreen = () => {
      el = null;
      document.dispatchEvent(new Event('fullscreenchange'));
    };
    (window as unknown as { setHidden: (h: boolean) => void }).setHidden = (h: boolean) => {
      hidden = h;
      document.dispatchEvent(new Event('visibilitychange'));
    };
    Element.prototype.requestFullscreen = () => {
      el = document.documentElement;
      document.dispatchEvent(new Event('fullscreenchange'));
      return Promise.resolve();
    };
  });
  await page.getByRole('button', { name: 'Start the exam' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/A plus B/);
  if (waitForExits) await expect(page.getByRole('status').filter({ hasText: /^Exits left: / })).toBeVisible();
}

async function themeDialog(page: Page) {
  await page.route('**/api/me/preferences', (route) => json(route, 200, {}));
  if ((page.viewportSize()?.width ?? 1440) < 768) {
    await page.getByRole('button', { name: 'Menu' }).click();
    await page.locator('#site-menu').getByRole('button', { name: 'Theme and colours' }).click();
  } else {
    await page.getByRole('button', { name: /Priya Raman|Account/ }).click();
    await page.getByRole('button', { name: 'Theme and colours' }).click();
  }
  const dialog = page.getByRole('dialog', { name: 'Theme and colours' });
  await expect(dialog).toBeVisible();
  return dialog;
}

const owner = (page: Page) => screens.mockApi(page, 'owner');
const ownerReady = (page: Page) => expect(page.locator('h1')).toBeVisible();

const conflictDialog = (page: Page) => page.getByRole('dialog', { name: 'A problem with the slug a-plus-b already exists' });

/** Picks a pack whose slug (a-plus-b) is taken, which opens the import conflict dialog. */
async function importConflict(page: Page) {
  await page.locator('input[type="file"]').setInputFiles(problems.zipFile('dupe.zip', 'dupe pack'));
  await expect(conflictDialog(page)).toBeVisible();
}

/** Opens a problem's menu, picks an item, and waits for the named dialog. */
async function fromMenu(page: Page, item: string, dialog: string) {
  await page.getByRole('button', { name: 'More' }).click();
  await page.locator('#problem-menu').getByRole('button', { name: item }).click();
  await expect(page.getByRole('dialog', { name: dialog })).toBeVisible();
}

/** The Restore confirm on the bank's archived row, then the slug step (the mock says the slug is taken). */
async function bankRestore(page: Page, toSlugStep: boolean) {
  await page.getByRole('button', { name: 'Restore Old sorting' }).click();
  const confirm = page.getByRole('dialog', { name: 'Restore Old sorting?' });
  await expect(confirm).toBeVisible();
  if (!toSlugStep) return;
  await confirm.getByRole('button', { name: 'Restore' }).click();
  await expect(page.getByRole('dialog', { name: 'Restore Old sorting' }).getByLabel('New address')).toBeVisible();
}

/** POST .../restore of a contest answers 409 with a free slug, as the server does when the address was taken. */
async function takenSlug(page: Page, id: number) {
  await page.route(`**/api/admin/contests/${id}/restore`, (route) => {
    const body = route.request().postDataJSON() as Json;
    if (body.slug !== '') return json(route, 200, {});
    const message = 'Another contest now uses week-4. Choose a new slug.';
    return json(route, 409, { error: { code: 'conflict', message, fields: { slug: message }, suggested_slug: 'week-4-2' } });
  });
}

/**
 * The Contests list with "Show archived" on and one archived contest (Week 4),
 * built from the mock's own list.
 */
async function archivedContests(page: Page) {
  const real = await page.evaluate(async () => (await fetch('/api/admin/contests')).json());
  const first = real.contests[0];
  const gap = 14 * 86_400_000;
  const week4 = { ...first, id: 9, slug: 'week-4', title: 'Week 4 contest', archived: true, published: true, state: 'ended', problems: [], starts_at: first.starts_at - gap, ends_at: first.ends_at - gap, close_at: first.ends_at - gap };
  await page.route(
    (url) => url.pathname === '/api/admin/contests' && url.searchParams.get('archived') === '1',
    (route) => json(route, 200, { ...real, contests: [...real.contests, week4] }),
  );
  await takenSlug(page, 9);
  await page.getByLabel('Show archived').check();
  await expect(page.getByRole('button', { name: 'Restore Week 4 contest' })).toBeVisible();
}

async function contestsRestore(page: Page, toSlugStep: boolean) {
  await archivedContests(page);
  const confirm = page.getByRole('dialog', { name: 'Restore Week 4 contest?' });
  // From the keyboard: at 768 px Playwright's click hangs scrolling this button into view.
  await page.getByRole('button', { name: 'Restore Week 4 contest' }).focus();
  await page.keyboard.press('Enter');
  await expect(confirm).toBeVisible();
  if (!toSlugStep) return;
  await confirm.getByRole('button', { name: 'Restore' }).click();
  await expect(page.getByRole('dialog', { name: 'Restore Week 4 contest' }).getByLabel('New address')).toBeVisible();
}

/** The contest editor for an archived contest: More, Restore, and optionally on to the slug step. */
async function editorRestore(page: Page, toSlugStep: boolean) {
  const real = await page.evaluate(async () => (await fetch('/api/admin/contests/4')).json());
  await page.route('**/api/admin/contests/4', (route) => (route.request().method() === 'GET' ? json(route, 200, { ...real, archived: true, archived_slug: 'week-6' }) : route.fallback()));
  await takenSlug(page, 4);
  await page.reload();
  await editorLoaded(page);
  await page.getByRole('button', { name: 'More' }).click();
  await page.getByRole('button', { name: 'Restore' }).first().click();
  const confirm = page.getByRole('dialog', { name: 'Restore Week 6 contest?' });
  await expect(confirm).toBeVisible();
  if (!toSlugStep) return;
  await confirm.getByRole('button', { name: 'Restore' }).click();
  await expect(page.getByRole('dialog', { name: 'Restore Week 6 contest' }).getByLabel('New address')).toBeVisible();
}

/** An admin sees the wizard's custom-prompt note: the key route says so and /api/me says admin. */
async function customPromptNote(page: Page) {
  const real = await page.evaluate(async () => (await fetch('/api/admin/ai/key')).json());
  const me = await page.evaluate(async () => (await fetch('/api/me')).json());
  await page.route('**/api/admin/ai/key', (route) => (route.request().method() === 'GET' ? json(route, 200, { ...real, custom_prompt: true }) : route.fallback()));
  await page.route('**/api/me', (route) => json(route, 200, { ...me, role: 'admin' }));
  await page.reload();
  await expect(page.getByText('This site uses a custom prompt.')).toBeVisible();
}

const PROMPT = 'You are helping an organiser write a problem.\nproblem.yaml\n=== PROBLEM DESCRIPTION ===\n';

/** Battles setup screens (v2.2.0, stage J2): student 2 as a player, student 1 as the host of room K7Q2. */
const battlesAs = (user: number, options: ConstructorParameters<typeof BattlesServer>[0], room: boolean) => async (page: Page) => {
  const server = new BattlesServer(options);
  if (room) {
    server.create(1, { topics: ['arrays', 'math'], difficulty: 'medium', problems: 2, minutes: 30, rated: true });
    server.join(2, 'K7Q2');
    server.join(3, 'K7Q2');
  }
  await installBattles(page, server, user);
};

/** A running battle (stage J3): student 1 hosts K7Q2, 2 and 3 play; `shape` moves the room to the state to audit. */
const playAs = (user: number, shape: (play: PlayRoom) => void = () => undefined) => async (page: Page) => {
  const server = new BattlesServer();
  server.create(1, { topics: ['arrays'], difficulty: 'medium', problems: 3, minutes: 30, rated: true });
  server.join(2, BATTLE_CODE);
  server.join(3, BATTLE_CODE);
  server.start(1, BATTLE_CODE);
  const play = new PlayRoom(server, 3);
  shape(play);
  await installPlay(page, server, play, user);
};
const scored = (play: PlayRoom) => {
  play.solve(1, 1, 7 * 60_000);
  play.solve(2, 1, 9 * 60_000, 1);
  play.miss(2, 2, 2);
  play.solve(1, 2, 14 * 60_000);
};
const over = (play: PlayRoom, finalised: boolean, reason = '') => {
  scored(play);
  play.rated = reason === '';
  play.unratedReason = reason;
  play.end('timer');
  if (finalised) play.finalise();
};
const editorReady = (p: Page) => expect(p.locator('.cm-content')).toHaveAttribute('data-language', /.+/);

const TABBED = new Set(['contest-during', 'contest-console', 'contest-unlimited-submissions']);
const tabbedScreen = (screen: AuditScreen): AuditScreen =>
  TABBED.has(screen.name) ? { ...screen, ready: undefined } : screen;

export const AUDIT_SCREENS: AuditScreen[] = [
  // Battles setup (stage J2).
  { name: 'battles', path: '/battles', mock: battlesAs(2, { rating: true }, false), ready: (p) => expect(p.getByText('Your rating')).toBeVisible() },
  { name: 'battles-off', path: '/battles', mock: battlesAs(2, { on: false }, false), ready: (p) => expect(p.getByText('Battles are off right now')).toBeVisible() },
  { name: 'battles-new', path: '/battles/new', mock: battlesAs(2, {}, false), ready: (p) => expect(p.getByRole('button', { name: 'Create room' })).toBeVisible() },
  { name: 'battles-waiting-host', path: '/battles/room/K7Q2', mock: battlesAs(1, {}, true), ready: (p) => expect(p.getByRole('button', { name: 'Start battle' })).toBeVisible() },
  { name: 'battles-waiting-player', path: '/battles/room/K7Q2', mock: battlesAs(2, {}, true), ready: (p) => expect(p.getByRole('button', { name: 'Leave room' })).toBeVisible() },

  // Battle screen and results (stage J3).
  { name: 'battle-play', path: `/battles/play/${BATTLE_CODE}`, mock: playAs(2), ready: editorReady },
  {
    name: 'battle-play-scores',
    path: `/battles/play/${BATTLE_CODE}`,
    mock: playAs(2, scored),
    ready: editorReady,
    steps: async (p) => {
      await p.getByRole('button', { name: 'Scores' }).click();
      await expect(p.getByRole('table', { name: /Scores/ })).toBeVisible();
    },
  },
  {
    name: 'battle-play-gave-up',
    path: `/battles/play/${BATTLE_CODE}`,
    mock: playAs(2, (play) => play.giveUp(2)),
    ready: editorReady,
  },
  {
    name: 'battle-end-confirm',
    path: `/battles/play/${BATTLE_CODE}`,
    mock: playAs(1),
    ready: editorReady,
    steps: async (p) => {
      await p.getByRole('button', { name: 'End battle' }).first().click();
      await expect(p.getByRole('dialog', { name: 'End battle?' })).toBeVisible();
    },
  },
  { name: 'battle-results', path: '/battles/1/results', mock: playAs(2, (play) => over(play, true)), ready: (p) => expect(p.getByText('This battle counted for ratings.')).toBeVisible() },
  { name: 'battle-results-finalising', path: '/battles/1/results', mock: playAs(2, (play) => over(play, false)), ready: (p) => expect(p.getByText(/Scores are being finalised/)).toBeVisible() },
  {
    name: 'battle-results-unrated',
    path: '/battles/1/results',
    mock: playAs(2, (play) => over(play, true, 'host_ended')),
    ready: (p) => expect(p.getByText('The host ended the battle early.')).toBeVisible(),
  },

  // Contest points (stage J3).
  { name: 'points', path: '/points', mock: (p) => pointsMock.install(p, pointsMock.FULL), ready: (p) => expect(p.getByRole('table', { name: 'Leaderboard' })).toBeVisible() },
  { name: 'points-empty', path: '/points', mock: (p) => pointsMock.install(p, pointsMock.EMPTY), ready: (p) => expect(p.getByText('Points appear when the contest is over')).toBeVisible() },
  { name: 'points-hidden-self', path: '/points', mock: (p) => pointsMock.install(p, pointsMock.HIDDEN_SELF), ready: (p) => expect(p.getByText('You are hidden from leaderboards.')).toBeVisible() },
  { name: 'points-off', path: '/points', mock: (p) => pointsMock.install(p, { on: false }), ready: (p) => expect(p.getByText('Contest points are off right now')).toBeVisible() },

  // Problem bank, archive and restore.
  { name: 'bank', path: '/admin/problems', mock: bank, ready: bankLoaded },
  { name: 'bank-tag-removal', path: '/admin/problems', mock: bank, ready: bankLoaded, steps: bankTagRemoval },
  { name: 'bank-accept-dialog', path: '/admin/problems', mock: bankAccept, ready: bankLoaded, steps: acceptDialog },
  { name: 'bank-archived', path: '/admin/problems?archived=1', mock: bank, ready: (p) => expect(p.getByRole('button', { name: 'Restore Old sorting' })).toBeVisible() },
  {
    name: 'bank-archive-dialog',
    path: '/admin/problems/1',
    mock: async (page) => {
      const state = await problems.mockApi(page);
      state.problems[1].open_contests = [{ title: 'Week 6 practice' }, { title: 'Week 7 contest' }];
    },
    steps: (p) => fromMenu(p, 'Archive', 'Archive A plus B?'),
  },
  { name: 'bank-restore-confirm', path: '/admin/problems?archived=1', mock: bankRestoreTaken, steps: (p) => bankRestore(p, false) },
  { name: 'bank-restore-slug', path: '/admin/problems?archived=1', mock: bankRestoreTaken, steps: (p) => bankRestore(p, true) },
  { name: 'problem-restore-confirm', path: '/admin/problems/3', mock: bank, steps: (p) => fromMenu(p, 'Restore', 'Restore Old sorting?') },

  // Import conflict.
  { name: 'import-conflict', path: '/admin/problems', mock: bank, ready: bankLoaded, steps: importConflict },
  {
    name: 'import-conflict-archive',
    path: '/admin/problems',
    mock: bank,
    ready: bankLoaded,
    steps: async (p) => {
      await importConflict(p);
      await conflictDialog(p).getByRole('radio', { name: /Archive the existing problem/ }).check();
      await expect(conflictDialog(p).getByText('Week 6 practice', { exact: true })).toBeVisible();
    },
  },
  {
    name: 'import-conflict-replace-disabled',
    path: '/admin/problems',
    mock: async (page) => {
      const state = await problems.mockApi(page);
      state.importLive = true;
    },
    ready: bankLoaded,
    steps: async (p) => {
      await importConflict(p);
      await expect(conflictDialog(p).getByRole('radio', { name: /Replace the existing problem/ })).toBeDisabled();
    },
  },
  {
    name: 'import-conflict-slug-error',
    path: '/admin/problems',
    mock: bank,
    ready: bankLoaded,
    steps: async (p) => {
      await importConflict(p);
      await conflictDialog(p).getByLabel('New slug').fill('');
      await conflictDialog(p).getByRole('button', { name: 'Import as new' }).click();
      await expect(conflictDialog(p).getByText('Enter a slug.')).toBeVisible();
    },
  },
  {
    name: 'new-problem-same-title',
    path: '/admin/problems',
    mock: bank,
    ready: bankLoaded,
    steps: async (p) => {
      await p.getByRole('button', { name: 'New problem' }).click();
      await p.getByLabel('Title', { exact: true }).fill('Old sorting');
      await expect(p.locator('#create-problem').getByRole('status')).toContainText('A problem called Old sorting already exists.');
    },
  },

  // Prompt for another AI, and the wizard note.
  {
    name: 'prompt-panel',
    path: '/admin/problems',
    mock: async (page) => {
      await problems.mockApi(page);
      await page.route('**/api/admin/problems/pack-prompt', (route) => json(route, 200, { prompt: PROMPT }));
    },
    ready: bankLoaded,
    steps: async (p) => {
      await p.getByRole('button', { name: 'Prompt for another AI' }).click();
      await expect(p.getByRole('textbox', { name: 'Prompt for another AI' })).toHaveValue(PROMPT);
    },
  },
  {
    name: 'wizard-custom-prompt',
    path: '/admin/ai/new',
    mock: (p) => ai.mockApi(p),
    ready: (p) => expect(p.getByRole('heading', { name: 'Add a key to start' })).toBeVisible(),
    steps: customPromptNote,
  },

  // Contests.
  { name: 'contests-list', path: '/admin/contests', mock: organiser, ready: contestsLoaded },
  { name: 'contests-archived', path: '/admin/contests', mock: organiser, ready: contestsLoaded, steps: archivedContests },
  { name: 'contests-restore-confirm', path: '/admin/contests', mock: organiser, ready: contestsLoaded, steps: (p) => contestsRestore(p, false) },
  { name: 'contests-restore-slug', path: '/admin/contests', mock: organiser, ready: contestsLoaded, steps: (p) => contestsRestore(p, true) },
  { name: 'contest-editor-restore-confirm', path: '/admin/contests/4', mock: organiser, ready: editorLoaded, steps: (p) => editorRestore(p, false) },
  { name: 'contest-editor-restore-slug', path: '/admin/contests/4', mock: organiser, ready: editorLoaded, steps: (p) => editorRestore(p, true) },
  {
    name: 'contest-editor-unlimited-submissions',
    path: '/admin/contests/4',
    mock: contestsAs({ who: 'organiser', unlimitedSubmissions: true }),
    ready: editorLoaded,
    steps: async (p) => {
      await p.locator('#advanced summary').click();
      await expect(p.getByLabel('Submissions per problem')).toHaveValue('No limit');
    },
  },
  tabbedScreen({
    name: 'contest-unlimited-submissions',
    path: '/contests/week-6/problems/A',
    mock: contestsAs({ phase: 'during', unlimitedSubmissions: true, submissionCount: 3 }),
    ready: contestWorkspaceLoaded,
    steps: async (p) => {
      await p.getByRole('contentinfo').getByRole('button', { name: 'Help' }).click();
      await expect(p.getByText('You can submit as often as you like, one submission every 30 s across all problems.')).toBeVisible();
    },
  }),
  {
    name: 'contest-new-graded-error',
    path: '/admin/contests',
    mock: organiser,
    ready: contestsLoaded,
    steps: async (p) => {
      await p.getByRole('button', { name: 'New contest' }).click();
      await p.getByLabel('Title', { exact: true }).fill('Week 9');
      await p.getByRole('button', { name: 'Create contest' }).click();
      await expect(p.locator('#new-graded-error')).toBeVisible();
    },
  },
  {
    name: 'contest-editor-graded-locked',
    path: '/admin/contests/4',
    mock: organiser,
    ready: editorLoaded,
    steps: async (p) => {
      await p.locator('#advanced summary').click();
      await expect(p.locator('#f-graded-help')).toContainText('Locked');
    },
  },
  {
    name: 'problem-editor-battles',
    path: '/admin/problems/1',
    mock: bank,
    steps: async (p) => {
      await p.getByRole('tab', { name: 'Checking' }).click();
      await p.locator('#battles summary').click();
      await expect(p.getByRole('checkbox', { name: 'Allowed in battles' })).toBeVisible();
    },
  },
  {
    name: 'contest-editor-contact',
    path: '/admin/contests/4',
    mock: organiser,
    ready: editorLoaded,
    steps: async (p) => {
      await p.locator('#advanced summary').click();
      await expect(p.getByLabel('Contact email for this contest')).toBeVisible();
    },
  },
  {
    name: 'contest-editor-organisers-editable',
    path: '/admin/contests/4',
    mock: async (p) => {
      await organiser(p);
      await p.route('**/api/admin/contests/4/organisers**', (route) => {
        if (route.request().url().endsWith('/candidates')) {
          return json(route, 200, { candidates: [{ user_id: 9, email: 'asha@college.edu', name: 'Asha', role: 'organiser' }] });
        }
        return json(route, 200, {
          organisers: [
            { user_id: 1, email: 'creator@college.edu', name: 'Creator', role: 'organiser', added_at: 1 },
            { user_id: 2, email: 'co@college.edu', name: 'Co', role: 'organiser', added_at: 2 },
          ],
          can_edit: true,
          server_now: Date.now(),
        });
      });
    },
    ready: editorLoaded,
    steps: async (p) => {
      const select = p.getByLabel('Add an organiser');
      await expect(select).toBeVisible();
      await select.focus();
      await expect(select).toBeFocused();
    },
  },
  {
    name: 'contest-editor-organisers-readonly',
    path: '/admin/contests/4',
    mock: async (p) => {
      await organiser(p);
      await p.route('**/api/admin/contests/4/organisers**', (route) =>
        json(route, 200, {
          organisers: [
            { user_id: 1, email: 'creator@college.edu', name: 'Creator', role: 'organiser', added_at: 1 },
            { user_id: 2, email: 'co@college.edu', name: 'Co', role: 'organiser', added_at: 2 },
          ],
          can_edit: false,
          server_now: Date.now(),
        }),
      );
    },
    ready: editorLoaded,
    steps: async (p) => {
      await expect(p.getByText("Only the contest's creator or an admin can change organisers.")).toBeVisible();
      await expect(p.getByLabel('Add an organiser')).toHaveCount(0);
    },
  },
  {
    name: 'contest-page-contact',
    path: '/contests/week-6',
    mock: contestsAs({ phase: 'ready', contestContact: 'week6@college.edu' }),
    ready: (p) => expect(p.getByText('Questions about this contest?')).toBeVisible(),
  },
  {
    name: 'contest-page-contact-long',
    path: '/contests/week-6',
    mock: contestsAs({ phase: 'ready', contestContact: `${'contest-organisers-'.repeat(4)}ab@college.edu`.slice(0, 100) }),
    ready: (p) => expect(p.getByText('Questions about this contest?')).toBeVisible(),
  },

  {
    name: 'contest-exam-rules',
    path: '/contests/week-6',
    mock: contestsAs({ phase: 'ready', exam: { exam_mode: true } }),
    ready: (p) => expect(p.getByRole('button', { name: 'Start the exam' })).toBeVisible(),
  },
  {
    name: 'contest-exam-out',
    path: '/contests/week-6',
    mock: contestsAs({ phase: 'ready', exam: { exam_mode: true } }),
    steps: async (p) => {
      await startFakeExam(p);
      await p.evaluate(() => (window as unknown as { leaveFullscreen: () => void }).leaveFullscreen());
      await expect(p.getByRole('alertdialog', { name: 'You left full screen' })).toBeVisible();
    },
  },
  {
    name: 'contest-exam-switched',
    path: '/contests/week-6',
    mock: contestsAs({ phase: 'ready', exam: { exam_mode: true } }),
    steps: async (p) => {
      await startFakeExam(p);
      await p.evaluate(() => {
        const w = window as unknown as { setHidden: (h: boolean) => void };
        w.setHidden(true);
        w.setHidden(false);
      });
      await expect(p.getByRole('alertdialog', { name: 'You left the exam window' })).toBeVisible();
    },
  },
  {
    name: 'contest-exam-panel',
    path: '/contests/week-6',
    mock: contestsAs({ phase: 'ready', exam: { exam_mode: true }, panelMode: 'cover' }),
    steps: async (p) => {
      await p.evaluate(() => {
        Object.defineProperty(window, 'screen', {
          configurable: true,
          value: { width: window.innerWidth * 2, height: window.innerHeight, availWidth: window.innerWidth * 2, availHeight: window.innerHeight },
        });
      });
      await startFakeExam(p);
      await expect(p.getByRole('alertdialog', { name: 'Close the side panel' })).toBeVisible({ timeout: 5_000 });
    },
  },
  {
    name: 'contest-exam-ended',
    path: '/contests/week-6',
    mock: contestsAs({ phase: 'ready', exam: { exam_mode: true, exam_exit_limit: 0 } }),
    steps: async (p) => {
      await startFakeExam(p);
      await p.evaluate(() => (window as unknown as { leaveFullscreen: () => void }).leaveFullscreen());
      await expect(p.getByRole('heading', { name: 'Exam ended' })).toBeVisible();
    },
  },
  {
    name: 'contest-exam-other-window',
    path: '/contests/week-6',
    mock: contestsAs({ phase: 'ready', exam: { exam_mode: true }, windowRef: { current: 'another-window' } }),
    steps: async (p) => {
      await startFakeExam(p, false);
      await expect(p.getByText('This exam is now open in another window.')).toBeVisible();
    },
  },
  {
    name: 'contest-exam-editor',
    path: '/admin/contests/4',
    mock: contestsAs({ who: 'organiser', phase: 'upcoming', published: false, exam: { exam_mode: true } }),
    steps: async (p) => {
      await p.getByRole('heading', { name: 'Advanced' }).click();
      await expect(p.getByLabel('Exits allowed')).toBeVisible();
    },
  },

  // Theme and colours (v2.0.1 stage E): the open picker, a preset, the custom builder, an editor scheme.
  {
    name: 'theme-picker',
    path: '/',
    mock: owner,
    ready: ownerReady,
    steps: async (p) => {
      await themeDialog(p);
    },
  },
  {
    name: 'theme-picker-preset',
    path: '/',
    mock: owner,
    ready: ownerReady,
    steps: async (p) => {
      const d = await themeDialog(p);
      await d.getByRole('radio', { name: /^Nordic slate/ }).check();
      await expect(d).toContainText('Current theme: Nordic slate');
    },
  },
  {
    name: 'theme-picker-custom',
    path: '/',
    mock: owner,
    ready: ownerReady,
    steps: async (p) => {
      const d = await themeDialog(p);
      await d.getByRole('radio', { name: /^Custom/ }).check();
      await d.getByLabel('Background', { exact: true }).fill('#1c2430');
      await d.getByLabel('Accent', { exact: true }).fill('#5cc489');
      await expect(d.getByText('Adjusted so text stays readable')).toBeVisible();
      await d.getByLabel('Accent', { exact: true }).scrollIntoViewIfNeeded();
    },
  },
  {
    name: 'theme-picker-editor-paper',
    path: '/',
    mock: owner,
    ready: ownerReady,
    steps: async (p) => {
      const d = await themeDialog(p);
      await d.getByRole('radio', { name: /^Paper/ }).check();
      await d.getByRole('radio', { name: /^Paper/ }).scrollIntoViewIfNeeded();
    },
  },

  // Ratings tab of the Dashboard (v2.2.0 stage K): the owner's view and an admin's.
  {
    name: 'dashboard-ratings-owner',
    path: '/admin/dashboard?tab=ratings',
    mock: (p) => ratings.install(p, { who: 'owner' }),
    ready: (p) => expect(p.getByRole('heading', { name: 'Students' })).toBeVisible(),
  },
  {
    name: 'dashboard-ratings-admin',
    path: '/admin/dashboard?tab=ratings',
    mock: (p) => ratings.install(p, { who: 'admin' }),
    ready: (p) => expect(p.getByRole('heading', { name: 'Students' })).toBeVisible(),
  },
  {
    name: 'dashboard-ratings-edit',
    path: '/admin/dashboard?tab=ratings',
    mock: (p) => ratings.install(p, { who: 'owner' }),
    ready: (p) => expect(p.getByRole('heading', { name: 'Students' })).toBeVisible(),
    steps: async (p) => {
      await p.getByRole('button', { name: 'Edit rating of Asha Rao' }).click();
      await expect(p.getByRole('dialog', { name: 'Edit rating for Asha Rao' })).toBeVisible();
    },
  },

  // Bans tab of the Dashboard (v2.2.5 stage F3a): the list and the Ban dialog.
  {
    name: 'dashboard-bans',
    path: '/admin/dashboard?tab=bans',
    mock: (p) => bans.install(p, { who: 'admin' }),
    ready: (p) => expect(p.getByRole('heading', { name: 'Bans', exact: true })).toBeVisible(),
  },
  {
    name: 'dashboard-bans-dialog',
    path: '/admin/dashboard?tab=bans',
    mock: (p) => bans.install(p, { who: 'owner' }),
    ready: (p) => expect(p.getByRole('heading', { name: 'Bans', exact: true })).toBeVisible(),
    steps: async (p) => {
      await p.getByRole('button', { name: 'Ban', exact: true }).click();
      await expect(p.getByRole('dialog', { name: 'Ban a person' })).toBeVisible();
    },
  },
  {
    name: 'contest-banned',
    path: '/contests/week-6',
    mock: contestsAs({ who: 'student', phase: 'during', ban: { scope: 'contest', until: null } }),
    ready: (p) => expect(p.getByRole('main')).toContainText("You can't take part in Week 6 contest until the organiser lifts the ban."),
  },
  {
    name: 'console-ban-dialog',
    path: '/admin/contests/4/console',
    mock: contestsAs({ who: 'organiser', phase: 'during', rowEmails: true }),
    ready: (p) => expect(p.getByRole('heading', { level: 1 })).toBeVisible(),
    steps: async (p) => {
      await p.getByRole('group', { name: 'Contest actions' }).getByRole('button', { name: 'Ban a student' }).click();
      await expect(p.getByRole('dialog', { name: 'Ban a student from this contest' })).toBeVisible();
    },
  },
  {
    name: 'dashboard-export-dialog',
    path: '/admin/dashboard',
    mock: owner,
    ready: (p) => expect(p.getByRole('heading', { name: 'The list' })).toBeVisible(),
    steps: async (p) => {
      await p.getByRole('button', { name: 'Export data for Asha Rao' }).click();
      await expect(p.getByRole('dialog', { name: 'Export data for Asha Rao' })).toBeVisible();
    },
  },

  // The Exam page and its let back dialog (stage G5b, v2.2.7 stage I).
  {
    name: 'exam-page',
    path: '/admin/contests/4/exam',
    mock: contestsAs({
      who: 'admin',
      phase: 'during',
      exam: { exam_mode: true, exam_exit_limit: 3 },
      panelMode: 'flag',
      examFlags: [
        {
          id: 101,
          user_id: 7,
          name: 'Asha Rao',
          email: 'asha@college.edu',
          kind: 'side_panel',
          page_w: 1600,
          page_h: 1080,
          screen_w: 1920,
          screen_h: 1080,
          at: Date.now() - 60_000,
          client_at: null,
          state: 'pending',
          auto: false,
          reviewed_by: null,
          reviewer_name: '',
          reviewer_email: '',
          reviewed_at: null,
          reason: '',
        },
        {
          id: 102,
          user_id: 8,
          name: 'Bilal Khan',
          email: 'bilal@college.edu',
          kind: 'side_panel',
          page_w: 1520,
          page_h: 1080,
          screen_w: 1920,
          screen_h: 1080,
          at: Date.now() - 180_000,
          client_at: null,
          state: 'declined',
          auto: true,
          reviewed_by: null,
          reviewer_name: '',
          reviewer_email: '',
          reviewed_at: Date.now() - 180_000,
          reason: '',
        },
      ],
    }),
    ready: (p) => expect(p.getByRole('table', { name: /Exam attempts/ })).toBeVisible(),
  },
  // Safe Exam Browser (v3.0.0 stage E): student run panel, staff panel with stuck list, organiser sheet.
  {
    name: 'seb-run-panel',
    path: '/contests/week-6',
    mock: contestsAs({ phase: 'ready', seb: true }),
    ready: (p) => expect(p.getByRole('link', { name: /Safe Exam Browser/ }).first()).toBeVisible(),
  },
  {
    name: 'seb-staff-panel',
    path: '/admin/contests/4/exam',
    mock: contestsAs({ who: 'admin', phase: 'during', exam: { exam_mode: true }, seb: true }),
    ready: (p) => expect(p.getByRole('table', { name: /Exam attempts/ })).toBeVisible(),
  },
  {
    name: 'seb-staff-checklist',
    path: '/admin/contests/4/exam',
    mock: contestsAs({ who: 'organiser', phase: 'upcoming', exam: { exam_mode: true }, seb: true }),
    ready: (p) => expect(p.getByRole('button', { name: 'I have the master code' })).toBeVisible(),
  },
  {
    name: 'seb-sheet',
    path: '/admin/contests/4/seb-sheet',
    mock: contestsAs({ who: 'admin', phase: 'during', seb: true }),
    ready: (p) => expect(p.getByText('k7Pq-2mXd-9vRa')).toBeVisible(),
  },
  {
    name: 'exam-page-let-back',
    path: '/admin/contests/4/exam',
    mock: contestsAs({ who: 'organiser', phase: 'during', exam: { exam_mode: true, exam_exit_limit: 3 } }),
    ready: (p) => expect(p.getByRole('table', { name: /Exam attempts/ })).toBeVisible(),
    steps: async (p) => {
      await p.getByRole('table', { name: /Exam attempts/ }).getByRole('row').filter({ hasText: 'Asha Rao' }).getByRole('button', { name: /Let back in/ }).click();
      await expect(p.getByRole('dialog', { name: 'Let back in Asha Rao' })).toBeVisible();
    },
  },

  // Footer, sign-in and the main pages.
  { name: 'footer', path: '/', mock: (p) => screens.mockApi(p, 'student'), ready: (p) => expect(p.locator('footer')).toContainText('Problems with the site?') },
  {
    name: 'signin',
    path: '/signin',
    mock: (p) => screens.mockApi(p, 'signed-out'),
    ready: (p) => expect(p.getByText('Sign in with the Google account of the email the organisers added.')).toBeVisible(),
  },
  // Their own ready checks wait for desktop-only content (the editor, the feed and the statement sit behind tabs under 1024 px), so they use the default.
  ...contests.SCREENS.map((s) => tabbedScreen({ name: s.name, path: s.path, mock: contestsAs(s.options), ready: s.ready })),
  ...problems.SCREENS.filter((s) => s.name === 'problem-editor').map((s) => ({ name: s.name, path: s.path, mock: bank })),
  {
    name: 'workspace-try',
    path: '/admin/problems/1/try',
    mock: (p) => workspace.mockApi(p, { submissions: workspace.HISTORY }),
    ready: async (p) => {
      await expect(p.getByRole('heading', { level: 1 })).toHaveText('A plus B');
      await expect(codeEditor(p)).toHaveCount(1);
    },
  },
];
