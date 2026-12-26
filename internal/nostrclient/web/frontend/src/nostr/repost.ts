import type { Event } from 'nostr-tools';

export function isRepostEvent(ev: Event): boolean {
  return ev.kind === 6 || ev.kind === 16;
}

export function getTargetEventId(ev: Event): string | undefined {
  const eTags = ev.tags.filter((t) => t[0] === 'e' && t[1]);
  if (eTags.length === 0) return undefined;
  const replyTag = eTags.find((t) => t[3] === 'reply');
  if (replyTag) return replyTag[1];
  return eTags[eTags.length - 1][1];
}

export function getTargetRelayHint(ev: Event, targetId: string): string | undefined {
  const eTag = ev.tags.find((t) => t[0] === 'e' && t[1] === targetId);
  return eTag?.[2];
}

export function extractEmbeddedRepost(ev: Event): Event | null {
  if (!isRepostEvent(ev) || !ev.content) return null;
  if (!ev.content.trim().startsWith('{')) return null;
  try {
    const parsed = JSON.parse(ev.content) as Event;
    if (parsed && typeof parsed.id === 'string' && typeof parsed.pubkey === 'string') {
      return parsed;
    }
  } catch {
    // ignore non-JSON repost content
  }
  return null;
}

export function resolveRepostEvent(
  ev: Event,
  lookup: (id: string) => Event | undefined,
): Event | null {
  if (!isRepostEvent(ev)) return null;
  const embedded = extractEmbeddedRepost(ev);
  if (embedded) return embedded;
  const tid = getTargetEventId(ev);
  if (!tid) return null;
  return lookup(tid) ?? null;
}
