import { createSignal } from 'solid-js';

export type FeedTab = 'following' | 'global';

const [feedTab, setFeedTab] = createSignal<FeedTab>('following');
const [shortcutsHelpOpen, setShortcutsHelpOpen] = createSignal(false);

export function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
  if (target.isContentEditable) return true;
  return false;
}

export { feedTab, setFeedTab, setShortcutsHelpOpen, shortcutsHelpOpen };
