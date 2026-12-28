import * as nip19 from 'nostr-tools/nip19';
import { For, createMemo } from 'solid-js';
import { profiles, requestProfile } from '../stores/nostr';

interface RichTextProps {
  text: string;
  class?: string;
  emojis?: Record<string, string>;
}

type Token =
  | { kind: 'text'; value: string }
  | { kind: 'mention'; pubkey: string; npub: string }
  | { kind: 'link'; url: string }
  | { kind: 'emoji'; shortcode: string; url: string }
  | { kind: 'hashtag'; tag: string; raw: string };

const TOKEN_RE =
  /(https?:\/\/[^\s<>")]+|(?:nostr:)?(?:npub|nprofile)1[023456789acdefghjklmnpqrstuvwxyz]+|:[A-Za-z0-9_-]+:|#[^\s\u3000#.,!?;:()[\]{}"'<>]+)/gi;

function tokenize(text: string, emojis?: Record<string, string>): Token[] {
  const tokens: Token[] = [];
  let lastIndex = 0;

  for (const match of text.matchAll(TOKEN_RE)) {
    const start = match.index ?? 0;
    if (start > lastIndex) {
      tokens.push({ kind: 'text', value: text.slice(lastIndex, start) });
    }
    const raw = match[0];
    if (raw.startsWith('http://') || raw.startsWith('https://')) {
      const cleaned = raw.replace(/[.,!?;:)\]]+$/, '');
      const trailing = raw.slice(cleaned.length);
      tokens.push({ kind: 'link', url: cleaned });
      if (trailing) tokens.push({ kind: 'text', value: trailing });
    } else if (raw.startsWith(':') && raw.endsWith(':')) {
      const shortcode = raw.slice(1, -1);
      const url = emojis?.[shortcode];
      if (url) {
        tokens.push({ kind: 'emoji', shortcode, url });
      } else {
        tokens.push({ kind: 'text', value: raw });
      }
    } else if (raw.startsWith('#')) {
      const prevChar = start > 0 ? text[start - 1] : '';
      const isBoundary = start === 0 || /[\s\u3000]/.test(prevChar);
      const tag = raw.slice(1);
      if (isBoundary && tag.length > 0) {
        tokens.push({ kind: 'hashtag', tag: tag.toLowerCase(), raw });
      } else {
        tokens.push({ kind: 'text', value: raw });
      }
    } else {
      const bech32 = raw.replace(/^nostr:/i, '');
      try {
        const decoded = nip19.decode(bech32);
        if (decoded.type === 'npub') {
          requestProfile(decoded.data);
          tokens.push({ kind: 'mention', pubkey: decoded.data, npub: bech32 });
        } else if (decoded.type === 'nprofile') {
          requestProfile(decoded.data.pubkey);
          tokens.push({
            kind: 'mention',
            pubkey: decoded.data.pubkey,
            npub: nip19.npubEncode(decoded.data.pubkey),
          });
        } else {
          tokens.push({ kind: 'text', value: raw });
        }
      } catch {
        tokens.push({ kind: 'text', value: raw });
      }
    }
    lastIndex = start + raw.length;
  }

  if (lastIndex < text.length) {
    tokens.push({ kind: 'text', value: text.slice(lastIndex) });
  }
  return tokens;
}

export function RichText(props: RichTextProps) {
  const tokens = createMemo(() => tokenize(props.text, props.emojis));

  return (
    <p class={props.class}>
      <For each={tokens()}>
        {(tok) => {
          if (tok.kind === 'mention') {
            const label = () => {
              const p = profiles[tok.pubkey];
              return `@${p?.display_name || p?.name || `${tok.npub.slice(0, 10)}...`}`;
            };
            return (
              <a
                href={`/u/${tok.npub}`}
                class="text-violet-600 dark:text-violet-400 hover:underline font-medium"
              >
                {label()}
              </a>
            );
          }
          if (tok.kind === 'link') {
            return (
              <a
                href={tok.url}
                target="_blank"
                rel="noopener noreferrer"
                class="text-violet-600 dark:text-violet-400 hover:underline break-all"
              >
                {tok.url}
              </a>
            );
          }
          if (tok.kind === 'emoji') {
            return (
              <img
                src={tok.url}
                alt={`:${tok.shortcode}:`}
                title={`:${tok.shortcode}:`}
                loading="lazy"
                decoding="async"
                class="inline-block h-[1.25em] w-auto align-text-bottom mx-0.5"
              />
            );
          }
          if (tok.kind === 'hashtag') {
            return (
              <a
                href={`/t/${encodeURIComponent(tok.tag)}`}
                class="text-violet-600 dark:text-violet-400 hover:underline"
              >
                {tok.raw}
              </a>
            );
          }
          return tok.value;
        }}
      </For>
    </p>
  );
}
