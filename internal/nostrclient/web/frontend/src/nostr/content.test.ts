import * as nip19 from 'nostr-tools/nip19';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { setLanguageMode } from '../stores/i18n';
import {
  extractClientName,
  extractContentWarning,
  extractCustomEmojis,
  extractExternalUrls,
  extractHashtags,
  extractImetaMap,
  extractMediaVideos,
  extractMentionedProfiles,
  extractProxyInfo,
  extractQuotedEvents,
  extractSubject,
  extractYouTubeVideos,
  formatProxyProtocol,
  formatRelativeTime,
} from './content';

describe('content quote, video & URL extraction', () => {
  it('extracts nevent1 from nostter.app URL with relay hints', () => {
    const sample =
      'nostter.app/nevent1qyxhwumn8ghj7mn0wvhxcmmvqyxhwumn8ghj77tpvf6jumt9qywhwumn8ghj7un9d3shjtnwdaehgu3wwa5hyetydejhgtn2wqqjqamnwvaz7tmjv4kxz7fddfczumn0wd68ytnhd9ex2erwv46zu6nsqqst9pj9329pxlg8t5d2upkjjgm3y66wr8kchhlkrdqstt0m8hyx7eqgkaw9f';
    const refs = extractQuotedEvents({
      id: '0'.repeat(64),
      pubkey: '1'.repeat(64),
      created_at: 1,
      kind: 1,
      sig: '2'.repeat(128),
      tags: [],
      content: `これ見て ${sample}`,
    });

    expect(refs).toHaveLength(1);
    expect(refs[0].id).toMatch(/^[0-9a-f]{64}$/);
    expect(refs[0].relays.length).toBeGreaterThan(0);
    expect(refs[0].rawMatch).toBe(sample);
  });

  it('extracts mp4 video URLs and excludes them from OGP URLs', () => {
    const videoUrl =
      'https://video.nostr.build/711aa55ffd825ab7bd777cc7c447bf7b318e493ae2ebeba2f8bb831a04d4a5c5.mp4';
    const videos = extractMediaVideos({
      id: '0'.repeat(64),
      pubkey: '1'.repeat(64),
      created_at: 1,
      kind: 1,
      sig: '2'.repeat(128),
      tags: [],
      content: `動画テスト ${videoUrl}`,
    });
    expect(videos).toEqual([{ url: videoUrl }]);
    expect(extractExternalUrls(`動画テスト ${videoUrl}`, [])).toEqual([]);
  });

  it('extracts nostr:npub1 profile mentions', () => {
    const sample =
      'おすすめユーザー nostr:npub1nl5772lf0jlwe3mwgwu05mf2p6yf6nvqunj69thvjkw8juhad6ys4c64gx';
    const profiles = extractMentionedProfiles(sample);
    expect(profiles).toHaveLength(1);
    expect(profiles[0].pubkey).toMatch(/^[0-9a-f]{64}$/);
    expect(profiles[0].bech32).toBe(
      'npub1nl5772lf0jlwe3mwgwu05mf2p6yf6nvqunj69thvjkw8juhad6ys4c64gx',
    );
  });

  it('ignores npub1 embedded in HTTP URLs such as Blossom subdomains', () => {
    const dummyNpub = nip19.npubEncode('a'.repeat(64));
    const sample = `dummy post\nhttps://${dummyNpub}.blossom.example/0123456789abcdef.png`;
    expect(extractMentionedProfiles(sample)).toEqual([]);
  });

  it('extracts YouTube video IDs and excludes them from OGP URLs', () => {
    const yt = 'https://youtu.be/CLFzT_vXawU';
    const videos = extractYouTubeVideos(`これ面白い ${yt}`);
    expect(videos).toEqual([{ videoId: 'CLFzT_vXawU', url: yt }]);
    expect(extractExternalUrls(`これ面白い ${yt}`, [])).toEqual([]);
  });

  it('excludes image and quote URLs from external OGP URLs', () => {
    const content =
      '記事: https://example.com/post/1 画像: https://example.com/a.png 引用: https://nostter.app/nevent1qyxhwumn8ghj7mn0wvhxcmmvqyxhwumn8ghj77tpvf6jumt9qywhwumn8ghj7un9d3shjtnwdaehgu3wwa5hyetydejhgtn2wqqjqamnwvaz7tmjv4kxz7fddfczumn0wd68ytnhd9ex2erwv46zu6nsqqst9pj9329pxlg8t5d2upkjjgm3y66wr8kchhlkrdqstt0m8hyx7eqgkaw9f';
    const urls = extractExternalUrls(content, ['https://example.com/a.png']);
    expect(urls).toEqual(['https://example.com/post/1']);
  });

  it('extracts NIP-30 custom emojis, NIP-36 CW, NIP-89 client, NIP-14 subject, and NIP-92 imeta alt/fallback', () => {
    const ev = {
      id: '0'.repeat(64),
      pubkey: '1'.repeat(64),
      created_at: 1,
      kind: 1,
      sig: '2'.repeat(128),
      content: 'Hello :wave: https://img.example/a.png',
      tags: [
        ['emoji', 'wave', 'https://emoji.example/wave.png'],
        ['emoji', 'bad_url', 'javascript:alert(1)'],
        ['content-warning', 'Spoiler alert'],
        ['client', 'example-client', '31990:111:app'],
        ['subject', 'Weekly update'],
        [
          'imeta',
          'url https://img.example/a.png',
          'm image/png',
          'dim 800x600',
          'alt A sunset photo',
          'fallback https://cdn.example/a.png',
        ],
      ],
    };

    expect(extractCustomEmojis(ev)).toEqual({ wave: 'https://emoji.example/wave.png' });
    expect(extractContentWarning(ev)).toEqual({ reason: 'Spoiler alert' });
    expect(extractClientName(ev)).toBe('example-client');
    expect(extractSubject(ev)).toBe('Weekly update');
    expect(extractImetaMap(ev).get('https://img.example/a.png')).toEqual({
      url: 'https://img.example/a.png',
      mimeType: 'image/png',
      dim: { width: 800, height: 600 },
      alt: 'A sunset photo',
      fallback: 'https://cdn.example/a.png',
    });
  });

  it('extracts hashtags from content while ignoring URL fragments', () => {
    const content = 'Hello #Nostr and #テスト!\nhttps://example.com/page#anchor #nostr';
    expect(extractHashtags(content)).toEqual(['nostr', 'テスト']);
  });

  it('extracts NIP-48 proxy info for atproto and activitypub events', () => {
    const base = {
      id: '0'.repeat(64),
      pubkey: '1'.repeat(64),
      created_at: 1,
      kind: 1,
      sig: '2'.repeat(128),
      content: 'dummy post',
    };

    expect(
      extractProxyInfo({
        ...base,
        tags: [
          ['r', 'https://bsky.app/profile/did:plc:alice/post/3k'],
          ['proxy', 'at://did:plc:alice/app.bsky.feed.post/3k', 'atproto'],
        ],
      }),
    ).toEqual({
      id: 'at://did:plc:alice/app.bsky.feed.post/3k',
      protocol: 'atproto',
      url: 'https://bsky.app/profile/did:plc:alice/post/3k',
    });

    expect(
      extractProxyInfo({
        ...base,
        tags: [['proxy', 'at://did:plc:alice/app.bsky.feed.post/3k', 'atproto']],
      }),
    ).toEqual({
      id: 'at://did:plc:alice/app.bsky.feed.post/3k',
      protocol: 'atproto',
      url: 'https://bsky.app/profile/did:plc:alice/post/3k',
    });

    expect(
      extractProxyInfo({
        ...base,
        kind: 0,
        tags: [['proxy', 'at://did:plc:alice/app.bsky.actor.profile/self', 'atproto']],
      }),
    ).toEqual({
      id: 'at://did:plc:alice/app.bsky.actor.profile/self',
      protocol: 'atproto',
      url: 'https://bsky.app/profile/did:plc:alice',
    });

    expect(
      extractProxyInfo({
        ...base,
        tags: [
          ['r', 'https://social.example/@alice/42'],
          ['proxy', 'https://social.example/users/alice/statuses/42', 'activitypub'],
        ],
      }),
    ).toEqual({
      id: 'https://social.example/users/alice/statuses/42',
      protocol: 'activitypub',
      url: 'https://social.example/@alice/42',
    });

    expect(
      extractProxyInfo({
        ...base,
        tags: [['proxy', 'javascript:alert(1)', 'web']],
      }),
    ).toEqual({
      id: 'javascript:alert(1)',
      protocol: 'web',
      url: undefined,
    });

    expect(formatProxyProtocol('atproto')).toBe('Bluesky');
    expect(formatProxyProtocol('activitypub')).toBe('ActivityPub');
    expect(formatProxyProtocol('rss')).toBe('RSS');
    expect(formatProxyProtocol('web')).toBe('Web');
  });
});

describe('formatRelativeTime', () => {
  beforeEach(() => {
    setLanguageMode('ja');
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('formats seconds, minutes, hours and days from an injected nowSec', () => {
    expect(formatRelativeTime(1000, 1042)).toBe('42秒');
    expect(formatRelativeTime(1000, 1000 + 5 * 60)).toBe('5分');
    expect(formatRelativeTime(1000, 1000 + 3 * 3600)).toBe('3時間');
    expect(formatRelativeTime(1000, 1000 + 2 * 86400)).toBe('2日');
  });

  it('clamps future timestamps to 0秒', () => {
    expect(formatRelativeTime(2000, 1000)).toBe('0秒');
  });

  it('falls back to M/D for timestamps older than a week', () => {
    const base = 1_000_000_000;
    const d = new Date(base * 1000);
    expect(formatRelativeTime(base, base + 8 * 86400)).toBe(`${d.getMonth() + 1}/${d.getDate()}`);
  });

  it('uses the injected nowSec rather than the wall clock', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2030, 0, 1, 0, 0, 0));
    // The wall clock is 2030, but the injected now (1042) must win.
    expect(formatRelativeTime(1000, 1042)).toBe('42秒');
  });

  it('defaults nowSec to the current wall clock when omitted', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2030, 0, 1, 0, 0, 0));
    const now = Math.floor(Date.now() / 1000);
    expect(formatRelativeTime(now - 42)).toBe('42秒');
  });
});
