// @vitest-environment jsdom
// ProblemRail: Leave renders by default in bar and strip layouts, and is
// omitted when showLeave is false (exam mode and SEB contests, V300-90).
import { afterEach, describe, expect, it } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import ProblemRail from './ProblemRail.svelte';

let app: Record<string, unknown> | null = null;

afterEach(() => {
  if (app) unmount(app);
  app = null;
  document.body.innerHTML = '';
});

const problems = [{ label: 'A', title: 'Sum', my_score: null, max_score: 100 }];

describe('ProblemRail', () => {
  if (!Element.prototype.scrollIntoView) Element.prototype.scrollIntoView = () => {};

  it('shows Leave by default in bar and strip layouts', () => {
    for (const layout of ['bar', 'strip']) {
      const target = document.createElement('div');
      document.body.append(target);
      app = mount(ProblemRail, {
        target,
        props: { problems, slug: 'week-6', current: 'A', layout, onmessages: () => {}, onleave: () => {} },
      });
      flushSync();
      const buttons = [...target.querySelectorAll('button, a')].map((el) => el.textContent?.trim());
      expect(buttons).toContain('Leave');
      unmount(app);
      app = null;
      document.body.innerHTML = '';
    }
  });

  it('renders no Leave button or link when showLeave is false', () => {
    for (const layout of ['bar', 'strip']) {
      const target = document.createElement('div');
      document.body.append(target);
      app = mount(ProblemRail, {
        target,
        props: { problems, slug: 'week-6', current: 'A', layout, onmessages: () => {}, showLeave: false },
      });
      flushSync();
      const controls = [...target.querySelectorAll('button, a')].map((el) => el.textContent?.trim());
      expect(controls).not.toContain('Leave');
      unmount(app);
      app = null;
      document.body.innerHTML = '';
    }
  });

  it('shows Finish exam in bar and strip layouts only when onfinish is provided', () => {
    for (const layout of ['bar', 'strip']) {
      let calls = 0;
      const target = document.createElement('div');
      document.body.append(target);
      app = mount(ProblemRail, {
        target,
        props: {
          problems,
          slug: 'week-6',
          current: 'A',
          layout,
          onmessages: () => {},
          showLeave: false,
          onfinish: () => {
            calls++;
          },
        },
      });
      flushSync();
      const finishBtn = [...target.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.trim() === 'Finish exam');
      expect(finishBtn).toBeTruthy();
      finishBtn!.click();
      expect(calls).toBe(1);
      unmount(app);
      app = null;
      document.body.innerHTML = '';
    }
  });
});
