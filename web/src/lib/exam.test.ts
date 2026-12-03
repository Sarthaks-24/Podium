import { describe, expect, it } from 'vitest';
import { isDevToolsKey } from './exam';

const key = (o: Partial<Parameters<typeof isDevToolsKey>[0]>) => ({ key: '', code: '', ctrlKey: false, metaKey: false, shiftKey: false, altKey: false, ...o });

describe('isDevToolsKey', () => {
  it('blocks F12 and the dev tools chords', () => {
    expect(isDevToolsKey(key({ key: 'F12' }))).toBe(true);
    expect(isDevToolsKey(key({ code: 'KeyI', ctrlKey: true, shiftKey: true }))).toBe(true);
    expect(isDevToolsKey(key({ code: 'KeyJ', ctrlKey: true, shiftKey: true }))).toBe(true);
    expect(isDevToolsKey(key({ code: 'KeyC', ctrlKey: true, shiftKey: true }))).toBe(true);
    expect(isDevToolsKey(key({ code: 'KeyU', ctrlKey: true }))).toBe(true);
    expect(isDevToolsKey(key({ code: 'KeyI', metaKey: true, altKey: true }))).toBe(true);
  });
  it('leaves ordinary editing keys alone', () => {
    expect(isDevToolsKey(key({ code: 'KeyC', ctrlKey: true }))).toBe(false);
    expect(isDevToolsKey(key({ code: 'KeyI', ctrlKey: true }))).toBe(false);
    expect(isDevToolsKey(key({ code: 'KeyU' }))).toBe(false);
    expect(isDevToolsKey(key({ key: 'F11' }))).toBe(false);
  });
});
