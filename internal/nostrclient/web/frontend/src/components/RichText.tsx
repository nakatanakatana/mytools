import { A } from '@solidjs/router';
import { nip19 } from 'nostr-tools';
import { For, createMemo } from 'solid-js';
import { profiles, requestProfile } from '../stores/nostr';

interface RichTextProps {
  text: string;
  class?: string;
}

type Token =
  | { kind: 'text'; value: string }
  | { kind: 'mention'; pubkey: string; npub: string }
  | { kind: 'link'; url: string };

const TOKEN_RE =
  /((?:nostr:)?(?:npub|nprofile)1[023456789acdefghjklmnpqrstuvwxyz]+|https?:\/\/[^\s<>")]+)/gi;

function tokenize(text: string): Token[] {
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
  const tokens = createMemo(() => tokenize(props.text));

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
              <A
                href={`/u/${tok.npub}`}
                class="text-violet-600 dark:text-violet-400 hover:underline font-medium"
              >
                {label()}
              </A>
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
          return tok.value;
        }}
      </For>
    </p>
  );
}
