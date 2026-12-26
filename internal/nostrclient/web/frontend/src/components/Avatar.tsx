import { Show, createSignal } from 'solid-js';
import type { ProfileMetadata } from '../nostr/db';

interface AvatarProps {
  pubkey: string;
  profile?: ProfileMetadata;
  size?: 'sm' | 'md' | 'lg';
}

const SIZE_CLASSES = {
  sm: 'w-8 h-8 text-xs',
  md: 'w-10 h-10 text-sm',
  lg: 'w-16 h-16 text-xl',
};

export function Avatar(props: AvatarProps) {
  const [failed, setFailed] = createSignal(false);
  const label = () =>
    (props.profile?.display_name || props.profile?.name || props.pubkey.slice(0, 2)).slice(0, 2).toUpperCase();

  return (
    <div
      class={`${SIZE_CLASSES[props.size ?? 'md']} shrink-0 rounded-full bg-zinc-200 dark:bg-zinc-800 overflow-hidden flex items-center justify-center font-semibold text-violet-700 dark:text-violet-300 ring-1 ring-zinc-300/70 dark:ring-zinc-700/60`}
    >
      <Show
        when={props.profile?.picture && !failed()}
        fallback={<span>{label()}</span>}
      >
        <img
          src={props.profile!.picture}
          alt={label()}
          loading="lazy"
          decoding="async"
          class="w-full h-full object-cover"
          onError={() => setFailed(true)}
        />
      </Show>
    </div>
  );
}
