import type { Event, EventTemplate } from 'nostr-tools';
import { t } from '../stores/i18n';
import type { NostrSigner } from './signer/types';

export interface MuteList {
  pubkeys: string[];
  events: string[];
  hashtags: string[];
  words: string[];
  publicTags: string[][];
  privateTags: string[][];
  legacyNip04: boolean;
  /** True if the remote event had encrypted content that could not be decrypted. */
  hasUndecryptedPrivateContent?: boolean;
  updated_at: number;
}

export const EMPTY_MUTE_LIST: MuteList = {
  pubkeys: [],
  events: [],
  hashtags: [],
  words: [],
  publicTags: [],
  privateTags: [],
  legacyNip04: false,
  updated_at: 0,
};

export function isLegacyNip04Content(content: string): boolean {
  return content.includes('?iv=');
}

export function extractMuteFields(tags: string[][]): {
  pubkeys: string[];
  events: string[];
  hashtags: string[];
  words: string[];
} {
  const pubkeys = new Set<string>();
  const events = new Set<string>();
  const hashtags = new Set<string>();
  const words = new Set<string>();

  for (const tag of tags) {
    if (!Array.isArray(tag)) continue;
    const [kind, val] = tag;
    if (typeof kind !== 'string' || typeof val !== 'string') continue;
    const trimmed = val.trim();
    if (!trimmed) continue;

    switch (kind) {
      case 'p':
        if (/^[0-9a-f]{64}$/i.test(trimmed)) pubkeys.add(trimmed.toLowerCase());
        break;
      case 'e':
        if (/^[0-9a-f]{64}$/i.test(trimmed)) events.add(trimmed.toLowerCase());
        break;
      case 't':
        hashtags.add(trimmed.replace(/^#/, '').toLowerCase());
        break;
      case 'word':
        words.add(trimmed.toLowerCase());
        break;
    }
  }

  return {
    pubkeys: Array.from(pubkeys),
    events: Array.from(events),
    hashtags: Array.from(hashtags),
    words: Array.from(words),
  };
}

export function parseMuteListEvent(
  event: Event,
  privateTags: string[][] = [],
  legacyNip04 = false,
  hasUndecryptedPrivateContent = false,
): MuteList {
  const publicTags = event.tags.map((t) => [...t]);
  const combined = [...publicTags, ...privateTags];
  const fields = extractMuteFields(combined);

  return {
    ...fields,
    publicTags,
    privateTags: privateTags.map((t) => [...t]),
    legacyNip04,
    hasUndecryptedPrivateContent,
    updated_at: event.created_at,
  };
}

export async function decryptMuteListEvent(
  event: Event,
  accountPubkey: string,
  signer: NostrSigner | null,
): Promise<MuteList> {
  const rawContent = event.content.trim();
  if (!rawContent) {
    return parseMuteListEvent(event, [], false, false);
  }

  const legacy = isLegacyNip04Content(rawContent);
  if (!signer) {
    return parseMuteListEvent(event, [], legacy, true);
  }

  try {
    let plaintext: string;
    if (legacy) {
      if (!signer.nip04) throw new Error('nip04 decrypt not supported');
      plaintext = await signer.nip04.decrypt(accountPubkey, rawContent);
    } else {
      if (!signer.nip44) throw new Error('nip44 decrypt not supported');
      plaintext = await signer.nip44.decrypt(accountPubkey, rawContent);
    }

    const parsed: unknown = JSON.parse(plaintext);
    const privateTags: string[][] = Array.isArray(parsed)
      ? parsed.filter(
          (item): item is string[] =>
            Array.isArray(item) && item.every((el) => typeof el === 'string'),
        )
      : [];

    return parseMuteListEvent(event, privateTags, legacy, false);
  } catch (err) {
    console.warn('failed to decrypt private mute list content', err);
    return parseMuteListEvent(event, [], legacy, true);
  }
}

export async function buildEncryptedMuteListTemplate(
  list: MuteList,
  accountPubkey: string,
  signer: NostrSigner,
): Promise<EventTemplate> {
  if (list.hasUndecryptedPrivateContent) {
    throw new Error(
      t('mute.undecryptedAbort'),
    );
  }

  let content = '';
  if (list.privateTags.length > 0) {
    const payload = JSON.stringify(list.privateTags);
    if (list.legacyNip04 && signer.nip04) {
      content = await signer.nip04.encrypt(accountPubkey, payload);
    } else if (signer.nip44) {
      content = await signer.nip44.encrypt(accountPubkey, payload);
    } else if (signer.nip04) {
      content = await signer.nip04.encrypt(accountPubkey, payload);
    } else {
      throw new Error(t('mute.encryptionRequired'));
    }
  }

  return {
    kind: 10000,
    created_at: Math.floor(Date.now() / 1000),
    tags: list.publicTags.map((t) => [...t]),
    content,
  };
}

export type MuteVisibility = 'private' | 'public';

export function withAddedMuteTag(
  list: MuteList,
  tagName: 'p' | 'e' | 't' | 'word',
  rawValue: string,
  visibility: MuteVisibility = 'private',
): MuteList {
  const normalized =
    tagName === 't' ? rawValue.trim().replace(/^#/, '').toLowerCase() : rawValue.trim().toLowerCase();
  if (!normalized) return list;

  const alreadyExists = [...list.publicTags, ...list.privateTags].some(
    ([k, v]) =>
      k === tagName &&
      (tagName === 't' ? v?.replace(/^#/, '').toLowerCase() : v?.toLowerCase()) === normalized,
  );
  if (alreadyExists) return list;

  const nextPublic =
    visibility === 'public' ? [...list.publicTags, [tagName, normalized]] : list.publicTags;
  const nextPrivate =
    visibility === 'private' ? [...list.privateTags, [tagName, normalized]] : list.privateTags;
  const fields = extractMuteFields([...nextPublic, ...nextPrivate]);
  return {
    ...list,
    ...fields,
    publicTags: nextPublic,
    privateTags: nextPrivate,
  };
}

export function withAddedPrivateMuteTag(
  list: MuteList,
  tagName: 'p' | 'e' | 't' | 'word',
  rawValue: string,
): MuteList {
  return withAddedMuteTag(list, tagName, rawValue, 'private');
}

export function getMuteTagVisibility(
  list: MuteList,
  tagName: 'p' | 'e' | 't' | 'word',
  rawValue: string,
): MuteVisibility | 'both' | null {
  const normalized =
    tagName === 't' ? rawValue.trim().replace(/^#/, '').toLowerCase() : rawValue.trim().toLowerCase();
  const matches = ([k, v]: string[]) =>
    k === tagName &&
    (tagName === 't' ? v?.replace(/^#/, '').toLowerCase() : v?.toLowerCase()) === normalized;
  const inPub = list.publicTags.some(matches);
  const inPriv = list.privateTags.some(matches);
  if (inPub && inPriv) return 'both';
  if (inPriv) return 'private';
  if (inPub) return 'public';
  return null;
}

export function withRemovedMuteTag(
  list: MuteList,
  tagName: 'p' | 'e' | 't' | 'word',
  rawValue: string,
): MuteList {
  const normalized =
    tagName === 't' ? rawValue.trim().replace(/^#/, '').toLowerCase() : rawValue.trim().toLowerCase();
  const matches = ([k, v]: string[]) =>
    k === tagName &&
    (tagName === 't' ? v?.replace(/^#/, '').toLowerCase() : v?.toLowerCase()) === normalized;

  const nextPublic = list.publicTags.filter((t) => !matches(t));
  const nextPrivate = list.privateTags.filter((t) => !matches(t));
  const fields = extractMuteFields([...nextPublic, ...nextPrivate]);
  return {
    ...list,
    ...fields,
    publicTags: nextPublic,
    privateTags: nextPrivate,
  };
}

export function isEventMuted(
  event: Event,
  mute: MuteList,
  innerEvent?: Event | null,
): boolean {
  if (
    mute.pubkeys.length === 0 &&
    mute.events.length === 0 &&
    mute.hashtags.length === 0 &&
    mute.words.length === 0
  ) {
    return false;
  }

  const checkSingle = (ev: Event): boolean => {
    if (mute.pubkeys.includes(ev.pubkey.toLowerCase())) return true;
    if (mute.events.includes(ev.id.toLowerCase())) return true;

    for (const tag of ev.tags) {
      if (tag[0] === 'e' && tag[1] && mute.events.includes(tag[1].toLowerCase())) {
        return true;
      }
      if (tag[0] === 't' && tag[1] && mute.hashtags.includes(tag[1].replace(/^#/, '').toLowerCase())) {
        return true;
      }
    }

    if (mute.words.length > 0 || mute.hashtags.length > 0) {
      const lower = ev.content.toLowerCase();
      for (const w of mute.words) {
        if (w && lower.includes(w)) return true;
      }
      for (const h of mute.hashtags) {
        if (h && lower.includes(`#${h}`)) return true;
      }
    }
    return false;
  };

  if (checkSingle(event)) return true;
  if (innerEvent && checkSingle(innerEvent)) return true;
  return false;
}
