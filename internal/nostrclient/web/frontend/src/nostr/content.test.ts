import * as nip19 from 'nostr-tools/nip19';
import { describe, expect, it } from 'vitest';
import {
  extractExternalUrls,
  extractMediaVideos,
  extractMentionedProfiles,
  extractQuotedEvents,
  extractYouTubeVideos,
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
});
