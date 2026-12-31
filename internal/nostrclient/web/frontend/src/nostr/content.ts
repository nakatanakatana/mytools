import * as nip19 from 'nostr-tools/nip19';
import type { Event } from 'nostr-tools/pure';
import { t } from '../stores/i18n';

export interface ParsedImeta {
  url: string;
  dim?: { width: number; height: number };
  mimeType?: string;
  alt?: string;
  fallback?: string;
}

export interface ContentWarning {
  reason: string;
}

export interface ProxyInfo {
  id: string;
  protocol: string;
  url?: string;
}

export interface QuotedEventRef {
  id: string;
  relays: string[];
  rawMatch?: string;
  bech32?: string;
}

export interface MentionedProfileRef {
  pubkey: string;
  bech32: string;
  rawMatch: string;
}

export interface YouTubeVideoRef {
  videoId: string;
  url: string;
}

const IMAGE_URL_RE = /https?:\/\/[^\s<>"]+?\.(?:png|jpe?g|gif|webp|avif)(?:\?[^\s<>"]*)?/gi;
const VIDEO_URL_RE = /https?:\/\/[^\s<>"]+?\.(?:mp4|webm|mov|m4v|ogv)(?:\?[^\s<>"]*)?/gi;
const YOUTUBE_URL_RE =
  /https?:\/\/(?:(?:www|m|music)\.)?(?:youtube\.com\/(?:watch\?(?:[^\s<>"]*&)?v=|shorts\/|live\/|embed\/)|youtu\.be\/)([A-Za-z0-9_-]{11})(?:[^\s<>")]*)/gi;
const NOSTR_PROFILE_REF_RE =
  /(?:nostr:)?((?:npub|nprofile)1[023456789acdefghjklmnpqrstuvwxyz]+)/gi;
const HTTP_URL_RE = /https?:\/\/[^\s<>")]+/gi;
const HASHTAG_RE = /(?:^|[\s\u3000])#([^\s\u3000#.,!?;:()[\]{}"'<>]+)/g;
const EMOJI_SHORTCODE_RE = /^[A-Za-z0-9_-]+$/;
// Matches nostr:nevent1..., https://nostter.app/nevent1..., nostter.app/nevent1..., or bare nevent1.../note1...
const NOSTR_EVENT_REF_RE =
  /(?:https?:\/\/[^\s<>"]*?\/|(?:[a-z0-9-]+\.)+[a-z]{2,}\/[^\s<>"]*?|nostr:)?((?:nevent|note)1[023456789acdefghjklmnpqrstuvwxyz]+)/gi;

export function extractImetaMap(event: Event): Map<string, ParsedImeta> {
  const map = new Map<string, ParsedImeta>();
  for (const tag of event.tags) {
    if (tag[0] !== 'imeta') continue;
    let url = '';
    let mimeType: string | undefined;
    let dim: { width: number; height: number } | undefined;
    let alt: string | undefined;
    let fallback: string | undefined;

    for (const part of tag.slice(1)) {
      const idx = part.indexOf(' ');
      if (idx === -1) continue;
      const key = part.slice(0, idx);
      const val = part.slice(idx + 1).trim();
      if (key === 'url') url = val;
      else if (key === 'm') mimeType = val;
      else if (key === 'alt' && val) alt = val;
      else if (key === 'fallback' && (val.startsWith('https://') || val.startsWith('http://'))) {
        fallback = val;
      } else if (key === 'dim') {
        const [wStr, hStr] = val.split('x');
        const w = Number(wStr);
        const h = Number(hStr);
        if (Number.isFinite(w) && Number.isFinite(h) && w > 0 && h > 0) {
          dim = { width: w, height: h };
        }
      }
    }
    if (url) {
      map.set(url, { url, dim, mimeType, alt, fallback });
    }
  }
  return map;
}

export function extractMediaImages(event: Event): ParsedImeta[] {
  const imetaMap = extractImetaMap(event);
  const result = new Map<string, ParsedImeta>();

  for (const [url, meta] of imetaMap) {
    if (!meta.mimeType || meta.mimeType.startsWith('image/')) {
      if (!VIDEO_URL_RE.test(url)) {
        result.set(url, meta);
      }
      VIDEO_URL_RE.lastIndex = 0;
    }
  }

  const matches = event.content.match(IMAGE_URL_RE) ?? [];
  for (const url of matches) {
    if (!result.has(url)) {
      result.set(url, { url });
    }
  }

  return Array.from(result.values());
}

export function extractMediaVideos(event: Event): ParsedImeta[] {
  const imetaMap = extractImetaMap(event);
  const result = new Map<string, ParsedImeta>();

  for (const [url, meta] of imetaMap) {
    if (meta.mimeType?.startsWith('video/')) {
      result.set(url, meta);
    }
  }

  const matches = event.content.match(VIDEO_URL_RE) ?? [];
  for (const url of matches) {
    if (!result.has(url)) {
      result.set(url, { url });
    }
  }

  return Array.from(result.values());
}

export function extractQuotedEvents(event: Event): QuotedEventRef[] {
  const byId = new Map<string, QuotedEventRef>();

  // 1. Scan content for nostr:nevent1 / nostter.app/nevent1 / bare nevent1 / note1
  for (const match of event.content.matchAll(NOSTR_EVENT_REF_RE)) {
    const rawMatch = match[0];
    const bech32 = match[1];
    try {
      const decoded = nip19.decode(bech32);
      if (decoded.type === 'nevent') {
        const id = decoded.data.id;
        const relays = decoded.data.relays ?? [];
        const prev = byId.get(id);
        if (prev) {
          prev.relays = Array.from(new Set([...prev.relays, ...relays]));
        } else {
          byId.set(id, { id, relays, rawMatch, bech32 });
        }
      } else if (decoded.type === 'note') {
        const id = decoded.data;
        if (!byId.has(id)) {
          byId.set(id, { id, relays: [], rawMatch, bech32 });
        }
      }
    } catch {
      // ignore invalid bech32 strings
    }
  }

  // 2. NIP-18 `q` tags
  for (const tag of event.tags) {
    if (tag[0] !== 'q' || !tag[1]) continue;
    const id = tag[1];
    if (!/^[0-9a-f]{64}$/i.test(id)) continue;
    const relayHint = tag[2] && (tag[2].startsWith('wss://') || tag[2].startsWith('ws://')) ? [tag[2]] : [];
    const prev = byId.get(id);
    if (prev) {
      prev.relays = Array.from(new Set([...prev.relays, ...relayHint]));
    } else {
      byId.set(id, { id, relays: relayHint });
    }
  }

  // Exclude self-reference
  byId.delete(event.id);
  return Array.from(byId.values());
}

export function extractMentionedProfiles(content: string): MentionedProfileRef[] {
  const byPubkey = new Map<string, MentionedProfileRef>();
  // Exclude http(s) URLs so npub subdomains (e.g. Blossom URLs) are not treated as profile mentions.
  const withoutUrls = content.replace(HTTP_URL_RE, ' ');
  for (const match of withoutUrls.matchAll(NOSTR_PROFILE_REF_RE)) {
    const rawMatch = match[0];
    const bech32 = match[1];
    try {
      const decoded = nip19.decode(bech32);
      if (decoded.type === 'npub') {
        if (!byPubkey.has(decoded.data)) {
          byPubkey.set(decoded.data, { pubkey: decoded.data, bech32, rawMatch });
        }
      } else if (decoded.type === 'nprofile') {
        if (!byPubkey.has(decoded.data.pubkey)) {
          byPubkey.set(decoded.data.pubkey, {
            pubkey: decoded.data.pubkey,
            bech32: nip19.npubEncode(decoded.data.pubkey),
            rawMatch,
          });
        }
      }
    } catch {
      // ignore invalid bech32
    }
  }
  return Array.from(byPubkey.values());
}

export function extractYouTubeVideos(content: string): YouTubeVideoRef[] {
  const byId = new Map<string, YouTubeVideoRef>();
  for (const match of content.matchAll(YOUTUBE_URL_RE)) {
    const url = match[0].replace(/[.,!?;:)\]]+$/, '');
    const videoId = match[1];
    if (videoId && !byId.has(videoId)) {
      byId.set(videoId, { videoId, url });
    }
  }
  return Array.from(byId.values());
}

export function extractExternalUrls(content: string, excludeUrls: string[]): string[] {
  const excluded = new Set(excludeUrls);
  const matches = content.match(HTTP_URL_RE) ?? [];
  const out: string[] = [];
  const seen = new Set<string>();

  for (const raw of matches) {
    const cleaned = raw.replace(/[.,!?;:)\]]+$/, '');
    if (excluded.has(cleaned) || excluded.has(raw)) continue;
    if (IMAGE_URL_RE.test(cleaned)) {
      IMAGE_URL_RE.lastIndex = 0;
      continue;
    }
    IMAGE_URL_RE.lastIndex = 0;
    if (VIDEO_URL_RE.test(cleaned)) {
      VIDEO_URL_RE.lastIndex = 0;
      continue;
    }
    VIDEO_URL_RE.lastIndex = 0;
    if (YOUTUBE_URL_RE.test(cleaned)) {
      YOUTUBE_URL_RE.lastIndex = 0;
      continue;
    }
    YOUTUBE_URL_RE.lastIndex = 0;
    // Skip URLs that contain a Nostr event reference (already rendered as quote card)
    if (/(?:nevent|note)1[023456789acdefghjklmnpqrstuvwxyz]{20,}/i.test(cleaned)) continue;
    if (!seen.has(cleaned)) {
      seen.add(cleaned);
      out.push(cleaned);
    }
  }
  return out;
}

export function extractCustomEmojis(event: Event): Record<string, string> {
  const emojis: Record<string, string> = {};
  for (const tag of event.tags) {
    if (tag[0] !== 'emoji' || !tag[1] || !tag[2]) continue;
    const shortcode = tag[1].trim();
    const url = tag[2].trim();
    if (!EMOJI_SHORTCODE_RE.test(shortcode)) continue;
    if (!url.startsWith('https://') && !url.startsWith('http://')) continue;
    if (!emojis[shortcode]) {
      emojis[shortcode] = url;
    }
  }
  return emojis;
}

export function extractContentWarning(event: Event): ContentWarning | null {
  const tag = event.tags.find((t) => t[0] === 'content-warning');
  if (!tag) return null;
  return { reason: (tag[1] ?? '').trim() };
}

export function extractClientName(event: Event): string | undefined {
  const tag = event.tags.find((t) => t[0] === 'client' && Boolean(t[1]?.trim()));
  return tag?.[1]?.trim();
}

export function extractSubject(event: Event): string | undefined {
  const tag = event.tags.find((t) => t[0] === 'subject' && Boolean(t[1]?.trim()));
  return tag?.[1]?.trim();
}

function isHttpUrl(value: string | undefined): value is string {
  return Boolean(value && (value.startsWith('https://') || value.startsWith('http://')));
}

function deriveAtprotoWebUrl(id: string): string | undefined {
  const postMatch = id.match(/^at:\/\/([^/]+)\/app\.bsky\.feed\.post\/([^/]+)$/);
  if (postMatch) {
    return `https://bsky.app/profile/${postMatch[1]}/post/${postMatch[2]}`;
  }
  const profileMatch = id.match(/^at:\/\/([^/]+)(?:\/app\.bsky\.actor\.profile\/self)?$/);
  if (profileMatch) {
    return `https://bsky.app/profile/${profileMatch[1]}`;
  }
  return undefined;
}

export function extractProxyInfo(event: Event): ProxyInfo | null {
  const tag = event.tags.find((t) => t[0] === 'proxy' && Boolean(t[1]?.trim()) && Boolean(t[2]?.trim()));
  if (!tag) return null;
  const id = tag[1].trim();
  const protocol = tag[2].trim().toLowerCase();

  let url: string | undefined;
  const rTag = event.tags.find((t) => t[0] === 'r' && isHttpUrl(t[1]?.trim()));
  if (rTag) {
    url = rTag[1].trim();
  } else if (isHttpUrl(id)) {
    url = id;
  } else if (protocol === 'atproto') {
    url = deriveAtprotoWebUrl(id);
  }

  return { id, protocol, url };
}

export function formatProxyProtocol(protocol: string): string {
  switch (protocol.toLowerCase()) {
    case 'atproto':
      return 'Bluesky';
    case 'activitypub':
      return 'ActivityPub';
    case 'rss':
      return 'RSS';
    case 'web':
      return 'Web';
    default:
      return protocol;
  }
}

export function extractHashtags(content: string): string[] {
  const withoutUrls = content.replace(HTTP_URL_RE, ' ');
  const seen = new Set<string>();
  const out: string[] = [];
  for (const match of withoutUrls.matchAll(HASHTAG_RE)) {
    const raw = match[1]?.trim();
    if (!raw) continue;
    const lower = raw.toLowerCase();
    if (!seen.has(lower)) {
      seen.add(lower);
      out.push(lower);
    }
  }
  return out;
}

export function stripImageUrlsFromText(content: string, imageUrls: string[]): string {
  let out = content;
  for (const url of imageUrls) {
    out = out.split(url).join('');
  }
  return out.replace(/\n{3,}/g, '\n\n').trim();
}

/**
 * Formats a unix timestamp as a relative label. `nowSec` is injectable so that
 * Solid's reactivity can re-run callers when the shared clock ticks.
 */
export function formatRelativeTime(
  unixSec: number,
  nowSec: number = Math.floor(Date.now() / 1000),
): string {
  const diff = Math.max(0, nowSec - unixSec);
  if (diff < 60) return t('time.seconds', { count: diff });
  if (diff < 3600) return t('time.minutes', { count: Math.floor(diff / 60) });
  if (diff < 86400) return t('time.hours', { count: Math.floor(diff / 3600) });
  if (diff < 86400 * 7) return t('time.days', { count: Math.floor(diff / 86400) });
  const d = new Date(unixSec * 1000);
  return `${d.getMonth() + 1}/${d.getDate()}`;
}

export function formatFullDateTime(unixSec: number): string {
  const d = new Date(unixSec * 1000);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}/${pad(d.getMonth() + 1)}/${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
