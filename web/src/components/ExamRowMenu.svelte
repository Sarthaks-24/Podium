<!--
  ExamRowMenu: a compact "More" action menu for a table row on the staff Exam
  page. Unlike ActionMenu (whose panel is position: absolute), this panel uses
  position: fixed anchored to the button's viewport rect so a scrollable
  .table-wrap never clips the last row's menu and narrow screens never overflow
  horizontally. Escape, clicking outside, tabbing out, or scrolling closes it.

  Props: `id` (unique DOM id), `items` (`{ label, onselect, danger? }[]`),
  `label` (default "More"), and `srSuffix` (visually hidden suffix such as
  " for Asha Rao" so each row's menu trigger has a unique accessible name).
-->
<script lang="ts">
  import { tick } from 'svelte';
  import { dismissable } from '../lib/dismissable';
  import Icon from './Icon.svelte';

  export interface RowMenuItem {
    label: string;
    onselect: () => void;
    danger?: boolean;
  }

  interface Props {
    id: string;
    items: RowMenuItem[];
    label?: string;
    srSuffix?: string;
  }

  let { id, items, label = 'More', srSuffix = '' }: Props = $props();

  let open = $state(false);
  let button: HTMLButtonElement | undefined = $state();
  let panel: HTMLUListElement | undefined = $state();
  let coords = $state<{ top: number; left: number } | null>(null);

  function position() {
    if (!button || !panel) return;
    const rect = button.getBoundingClientRect();
    const gap = 6;
    const margin = 12;
    const pw = panel.offsetWidth || 192;
    const ph = panel.offsetHeight || items.length * 36 + 16;
    let left = rect.right - pw;
    if (left < margin) left = margin;
    if (left + pw > window.innerWidth - margin) left = Math.max(margin, window.innerWidth - margin - pw);
    let top = rect.bottom + gap;
    if (top + ph > window.innerHeight - margin && rect.top - gap - ph >= margin) {
      top = rect.top - gap - ph;
    }
    coords = { top, left };
  }

  async function toggle() {
    open = !open;
    if (open) {
      await tick();
      position();
    } else {
      coords = null;
    }
  }

  function close() {
    open = false;
    coords = null;
  }

  function choose(item: RowMenuItem) {
    close();
    button?.focus();
    item.onselect();
  }

  $effect(() => {
    if (!open) return;
    const onScrollOrResize = () => {
      if (!button) return;
      const rect = button.getBoundingClientRect();
      if (rect.bottom < 0 || rect.top > window.innerHeight) {
        close();
        return;
      }
      position();
    };
    window.addEventListener('scroll', onScrollOrResize, true);
    window.addEventListener('resize', onScrollOrResize);
    return () => {
      window.removeEventListener('scroll', onScrollOrResize, true);
      window.removeEventListener('resize', onScrollOrResize);
    };
  });
</script>

<div class="row-menu" use:dismissable={{ open, onclose: close, trigger: button }}>
  <button
    type="button"
    class="btn btn-quiet btn-compact trigger"
    aria-expanded={open}
    aria-controls={id}
    bind:this={button}
    onclick={toggle}
  >
    {label}{#if srSuffix} <span class="visually-hidden">{srSuffix.trim()}</span>{/if}
    <Icon name="chevron-down" />
  </button>
  <ul
    {id}
    class="panel"
    bind:this={panel}
    hidden={!open}
    style={coords ? `top:${coords.top}px;left:${coords.left}px;` : undefined}
  >
    {#each items as item (item.label)}
      <li>
        <button type="button" class="item" class:danger={item.danger} onclick={() => choose(item)}>
          {item.label}
        </button>
      </li>
    {/each}
  </ul>
</div>

<style>
  .row-menu {
    display: inline-block;
  }

  .trigger {
    gap: var(--space-1);
  }

  .trigger[aria-expanded='true'] {
    background: var(--surface-2);
    color: var(--ink);
  }

  .panel {
    position: fixed;
    z-index: var(--z-bar);
    display: grid;
    width: max-content;
    min-width: 12rem;
    max-width: calc(100vw - 2 * var(--gutter));
    margin: 0;
    padding: var(--space-2);
    border: var(--rule) solid var(--line);
    border-radius: var(--radius);
    background: var(--surface);
    box-shadow: var(--shadow-menu);
    list-style: none;
  }

  .panel[hidden] {
    display: none;
  }

  .item {
    display: flex;
    align-items: center;
    width: 100%;
    min-height: var(--control-h);
    padding-inline: var(--space-2);
    border: 0;
    border-radius: var(--radius);
    background: transparent;
    color: var(--ink);
    font: inherit;
    font-size: var(--fs-0);
    font-weight: 500;
    text-align: start;
  }

  .item:hover {
    background: var(--surface-2);
  }

  .item.danger {
    color: var(--bad);
  }
</style>
