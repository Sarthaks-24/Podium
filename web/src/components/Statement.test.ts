// @vitest-environment jsdom
// Statement selection and copy blocking (v2.2.7 stage G, V227-20): with
// blockCopy on, the statement and examples are unselectable and refuse
// selectstart, dragstart and contextmenu while remaining real DOM text.
import { afterEach, describe, expect, it } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import Statement from './Statement.svelte';

let app: Record<string, unknown> | null = null;

afterEach(() => {
  if (app) unmount(app);
  app = null;
  document.body.innerHTML = '';
});

const samples = [{ idx: 1, input: '1 2\n', output: '3\n', truncated: false }];

function mountStatement(blockCopy: boolean) {
  const target = document.createElement('div');
  document.body.append(target);
  app = mount(Statement, {
    target,
    props: { markdown: 'Add two numbers.', samples, blockCopy },
  });
  flushSync();
  const wrap = target.querySelector('.statement-wrap');
  expect(wrap).not.toBeNull();
  return wrap as HTMLElement;
}

describe('Statement blockCopy', () => {
  it('computes user-select: none and cancels selectstart, dragstart and contextmenu when blockCopy is on', () => {
    const wrap = mountStatement(true);
    const samplePre = wrap.querySelector('.samples pre') as HTMLElement;
    expect(samplePre).not.toBeNull();
    expect(getComputedStyle(wrap).userSelect).toBe('none');
    for (const target of [wrap, samplePre]) {
      for (const type of ['selectstart', 'dragstart', 'contextmenu']) {
        const ev = new Event(type, { bubbles: true, cancelable: true });
        target.dispatchEvent(ev);
        expect(ev.defaultPrevented, `${type} on ${target.tagName}`).toBe(true);
      }
    }
  });

  it('allows selection, dragging and contextmenu when blockCopy is off', () => {
    const wrap = mountStatement(false);
    const samplePre = wrap.querySelector('.samples pre') as HTMLElement;
    expect(samplePre).not.toBeNull();
    expect(getComputedStyle(wrap).userSelect).not.toBe('none');
    for (const target of [wrap, samplePre]) {
      for (const type of ['selectstart', 'dragstart', 'contextmenu']) {
        const ev = new Event(type, { bubbles: true, cancelable: true });
        target.dispatchEvent(ev);
        expect(ev.defaultPrevented, `${type} on ${target.tagName}`).toBe(false);
      }
    }
  });
});
