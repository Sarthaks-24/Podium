/**
 * The code in the workspace editor and where it is kept: the
 * language and source, the copy on the server and the mirror on this
 * device (lib/drafts.ts), the editor settings, and the language memory.
 *One per Workspace; the component holds the timers and calls
 * save() every 10 s, on blur and when the page hides.
 *
 * - On load the newer of the server's draft and the device mirror wins;
 *   an empty draft starts from the language's starter (lib/starters.ts).
 * - A language switch keeps the code typed so far under the old language
 *   on this device and brings back the new language's own code, or its
 *   starter while the code is still a starter; over typed code it waits
 *   in `pendingLanguage` for the confirm, and Cancel keeps the code.
 * - Reset puts the starter back and saves at once, so the next timed save
 *   or a reload cannot bring the old code back.
 * - A Java starter with two forms (lib/starters.ts, v2.1.0 F13) is a choice
 *   while the code equals one of them: `forms` lists them and `untouchedForm`
 *   names the one in the editor. Nothing about the choice is stored; it is
 *   read from the code.
 */
import { ApiError, isSignedOut, sendJSON } from './api';
import { serverClock } from './clock';
import {
  DEFAULT_FONT_SIZE,
  DEFAULT_LINE_HEIGHT,
  draftStorage,
  languageMirrorKey,
  mayMirror,
  mirrorKey,
  pickDraft,
  readEditorPrefs,
  readMirror,
  writeEditorPrefs,
  writeMirror,
  type LineHeight,
} from './drafts';
import { isStarterOrEmpty, listChoice, starter, type StarterForm } from './starters';
import type { Language, Workspace } from './workspace';

export type SaveState = 'saved' | 'saving' | 'local' | 'failed';

/** The editor settings Settings changes. */
export interface EditorSettingsValue {
  fontSize: number;
  tabSize: 2 | 4;
  wrap: boolean;
  tabMovesFocus: boolean;
  lineHeight: LineHeight;
  cursorBlink: boolean;
}

/** What the draft needs of the editor component. */
export interface EditorLike {
  setDoc(doc: string): void;
  focus(): void;
}

export class Draft {
  language = $state<Language>('cpp17');
  source = $state('');
  /** The code the editor starts with. */
  initialDoc = $state('');
  saveState = $state<SaveState>('saved');
  fontSize = $state(DEFAULT_FONT_SIZE);
  tabMovesFocus = $state(false);
  tabSize = $state<2 | 4>(4);
  wrap = $state(false);
  lineHeight = $state<LineHeight>(DEFAULT_LINE_HEIGHT);
  cursorBlink = $state(true);
  cursor = $state({ line: 1, col: 1 });
  /** A language chosen over typed code, waiting for the confirm. */
  pendingLanguage = $state<Language | null>(null);
  editor: EditorLike | undefined;

  private loaded = false;
  /** The problem's own starters, by language (v4 E5). */
  private starters = $state.raw<Partial<Record<string, string>>>({});
  private savedLanguage = '';
  private savedSource = '';
  private mirrorTimer: ReturnType<typeof setTimeout> | undefined;
  private readonly storage = draftStorage();

  /** Where the device mirror is kept: `mirrorId` when given, else the API base. */
  private readonly mirrorBase: string;

  /**
   * `base` is the workspace's API base; the mirror belongs to `owner`
   * (lib/drafts.ts). `mirrorId` names the mirror instead of the base, so a
   * contest's mirror follows its id, not its slug, and a new contest on a
   * reused slug starts empty (v2.2.0).
   */
  constructor(
    private readonly base: string,
    private readonly owner: number,
    narrow: boolean,
    mirrorId?: string,
  ) {
    this.mirrorBase = mirrorId ?? base;
    const prefs = readEditorPrefs(this.storage, owner, narrow);
    this.language = prefs.language ?? 'cpp17';
    this.fontSize = prefs.fontSize;
    this.tabMovesFocus = prefs.tabMovesFocus;
    this.tabSize = prefs.tabSize;
    this.wrap = prefs.wrap;
    this.lineHeight = prefs.lineHeight;
    this.cursorBlink = prefs.cursorBlink;
  }

  /** True when the code on screen differs from the server's copy. */
  get unsaved(): boolean {
    return this.source !== this.savedSource || this.language !== this.savedLanguage;
  }

  /** The starting forms of the language shown, array form first, when its starter offers a choice; empty otherwise. */
  get forms(): StarterForm[] {
    return this.language === 'java21' ? listChoice(this.starters) : [];
  }

  /** The two types of the problem's Java choice, in any language; null when it has none. */
  get pair(): string[] | null {
    const forms = listChoice(this.starters);
    return forms.length > 0 ? forms.map((f) => f.name) : null;
  }

  /** The name of the form the editor still holds unchanged, or null once the code was typed over (or there is no choice). */
  get untouchedForm(): string | null {
    return this.forms.find((f) => f.code.trim() === this.source.trim())?.name ?? null;
  }

  /** Takes the loaded workspace's draft, or the device mirror when it is newer, or the starter. */
  restore(data: Workspace): void {
    this.starters = data.starters ?? {};
    const allowed = (data.languages ?? []).map((l) => l.id);
    if (allowed.length > 0 && !allowed.includes(this.language)) this.language = allowed[0];
    const picked = pickDraft(data.draft, readMirror(this.storage, mirrorKey(this.owner, this.mirrorBase), this.owner));
    if (picked.draft && (allowed.length === 0 || allowed.includes(picked.draft.language))) {
      this.language = picked.draft.language;
      this.source = picked.draft.source;
    } else if (picked.draft) {
      this.source = picked.draft.source;
    } else {
      this.source = starter(this.language, this.starters);
    }
    this.initialDoc = this.source;
    this.loaded = true;
    if (picked.origin === 'server' && data.draft) {
      this.savedLanguage = data.draft.language;
      this.savedSource = data.draft.source;
      this.saveState = 'saved';
    } else {
      // The local copy is newer, or there is nothing on the server yet.
      this.savedLanguage = '';
      this.savedSource = '';
      this.saveState = picked.origin === 'local' ? 'local' : 'saved';
      if (picked.origin === 'local') void this.save();
    }
  }

  /** The editor's text changed. */
  change(next: string): void {
    this.source = next;
    this.queueMirror();
  }

  private saving: Promise<void> | null = null;

  /**
   * Saves to the server now when the code changed since the last save. A
   * call while a save is on its way joins it: leaving the window fires the
   * editor's blur, the window's blur and the visibility change in one tick,
   * and the server refuses a second save within 2 s.
   */
  save(): Promise<void> {
    this.saving ??= this.saveNow().finally(() => {
      this.saving = null;
    });
    return this.saving;
  }

  private async saveNow(): Promise<void> {
    if (!this.loaded || !this.unsaved) return;
    const body = { language: this.language, source: this.source };
    this.mirror({ ...body, updated_at: serverClock.serverNow() });
    this.saveState = 'saving';
    try {
      await sendJSON<void>('PUT', `${this.base}/draft`, body);
      this.savedLanguage = body.language;
      this.savedSource = body.source;
      this.saveState = this.unsaved ? 'local' : 'saved';
    } catch (e) {
      if (isSignedOut(e)) return;
      // Saved too soon after the last save: the copy here is kept and the next save sends it.
      this.saveState = e instanceof ApiError && e.status === 429 ? 'local' : 'failed';
    }
  }

  /** The last chance to save when the page goes away; not awaited. */
  saveOnLeave(): void {
    if (!this.unsaved || !mayMirror(this.owner)) return;
    const body = { language: this.language, source: this.source };
    this.mirror({ ...body, updated_at: serverClock.serverNow() });
    try {
      void fetch(`${this.base}/draft`, {
        method: 'PUT',
        keepalive: true,
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify(body),
      }).catch(() => undefined);
    } catch {
      // The local mirror still has it.
    }
  }

  /** A language picked in the select. */
  choose(next: Language): void {
    if (next === this.language) return;
    this.keep(this.language, this.source);
    const kept = readMirror(this.storage, languageMirrorKey(this.owner, this.mirrorBase, next), this.owner);
    if (kept && !isStarterOrEmpty(kept.source, this.starters)) this.switchTo(next, kept.source);
    else if (isStarterOrEmpty(this.source, this.starters)) this.switchTo(next, starter(next, this.starters));
    else this.pendingLanguage = next;
  }

  /** Ends the confirm: `useStarter` loads the new language's starter, otherwise the code stays. */
  confirmLanguage(useStarter: boolean): void {
    const next = this.pendingLanguage;
    if (next) this.switchTo(next, useStarter ? starter(next, this.starters) : null);
  }

  /** Swaps the untouched starting code for another form; nothing typed is lost, so nothing is asked. */
  chooseForm(name: string): void {
    const form = this.forms.find((f) => f.name === name);
    if (!form) return;
    this.source = form.code;
    this.editor?.setDoc(form.code);
    this.queueMirror();
    void this.save();
  }

  /** Reset: the starter (or the named form of a choice) replaces the code and is saved at once. */
  async reset(form?: string): Promise<void> {
    const code = this.forms.find((f) => f.name === form)?.code ?? starter(this.language, this.starters);
    this.source = code;
    this.editor?.setDoc(code);
    await this.save();
  }

  /** Use this code: a past submission's code (and its language) replaces the editor's and is saved at once. */
  async useCode(language: Language, code: string): Promise<void> {
    this.keep(this.language, this.source);
    this.switchTo(language, code);
    await this.save();
  }

  settings(next: Partial<EditorSettingsValue>): void {
    if (next.fontSize !== undefined) this.fontSize = next.fontSize || DEFAULT_FONT_SIZE;
    if (next.tabSize !== undefined) this.tabSize = next.tabSize;
    if (next.wrap !== undefined) this.wrap = next.wrap;
    if (next.tabMovesFocus !== undefined) this.tabMovesFocus = next.tabMovesFocus;
    if (next.lineHeight !== undefined) this.lineHeight = next.lineHeight;
    if (next.cursorBlink !== undefined) this.cursorBlink = next.cursorBlink;
    this.savePrefs();
  }

  dispose(): void {
    clearTimeout(this.mirrorTimer);
  }

  private switchTo(next: Language, code: string | null): void {
    this.pendingLanguage = null;
    this.language = next;
    this.savePrefs();
    if (code !== null) {
      this.source = code;
      this.editor?.setDoc(code);
    }
    this.queueMirror();
  }

  private savePrefs(): void {
    const { fontSize, tabMovesFocus, tabSize, wrap, lineHeight, cursorBlink, language } = this;
    writeEditorPrefs(this.storage, { fontSize, tabMovesFocus, tabSize, wrap, lineHeight, cursorBlink, language }, this.owner);
  }

  private queueMirror(): void {
    if (this.saveState === 'saved' && this.unsaved) this.saveState = 'local';
    clearTimeout(this.mirrorTimer);
    this.mirrorTimer = setTimeout(() => this.mirror({ language: this.language, source: this.source, updated_at: serverClock.serverNow() }), 400);
  }

  private keep(language: Language, source: string): void {
    if (mayMirror(this.owner)) writeMirror(this.storage, languageMirrorKey(this.owner, this.mirrorBase, language), { language, source, updated_at: serverClock.serverNow() }, this.owner);
  }

  /**
   * Mirrors the draft on this device, only while its owner is still the
   * signed-in user: at sign-out the shell unmounts the workspace after the
   * mirrors were removed, and nothing may be written back for the next person.
   */
  private mirror(draft: { language: Language; source: string; updated_at: number }): void {
    if (!mayMirror(this.owner)) return;
    writeMirror(this.storage, mirrorKey(this.owner, this.mirrorBase), draft, this.owner);
    writeMirror(this.storage, languageMirrorKey(this.owner, this.mirrorBase, draft.language), draft, this.owner);
  }
}
