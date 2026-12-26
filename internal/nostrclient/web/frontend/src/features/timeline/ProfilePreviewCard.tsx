import { Show, createEffect } from 'solid-js';
import { Avatar } from '../../components/Avatar';
import type { MentionedProfileRef } from '../../nostr/content';
import { profiles, requestProfile } from '../../stores/nostr';

interface ProfilePreviewCardProps {
  profileRef: MentionedProfileRef;
}

export function ProfilePreviewCard(props: ProfilePreviewCardProps) {
  const profile = () => profiles[props.profileRef.pubkey];

  createEffect(
    () => ({ pubkey: props.profileRef.pubkey, hasProfile: Boolean(profile()) }),
    ({ pubkey, hasProfile }) => {
      if (!hasProfile) {
        requestProfile(pubkey);
      }
    },
  );

  const displayName = () => {
    const p = profile();
    return p?.display_name || p?.name || `${props.profileRef.bech32.slice(0, 14)}...`;
  };

  return (
    <a
      href={`/u/${props.profileRef.bech32}`}
      class="mt-2.5 flex items-start gap-3 p-3 rounded-xl border border-zinc-200 dark:border-zinc-800 bg-zinc-50 dark:bg-zinc-950/80 hover:border-zinc-300 dark:hover:border-zinc-700 transition-colors"
    >
      <Avatar pubkey={props.profileRef.pubkey} profile={profile()} size="md" />
      <div class="min-w-0 flex-1">
        <div class="flex items-baseline gap-1.5">
          <span class="font-semibold text-sm text-zinc-900 dark:text-zinc-100 truncate">
            {displayName()}
          </span>
          <Show when={profile()?.nip05}>
            <span class="text-xs text-violet-600 dark:text-violet-400 truncate">
              {profile()!.nip05}
            </span>
          </Show>
        </div>
        <Show
          when={profile()?.about}
          fallback={
            <p class="mt-0.5 text-xs font-mono text-zinc-500 truncate">
              {props.profileRef.bech32.slice(0, 22)}...
            </p>
          }
        >
          <p class="mt-1 text-xs text-zinc-600 dark:text-zinc-400 line-clamp-2 leading-relaxed">
            {profile()!.about}
          </p>
        </Show>
      </div>
    </a>
  );
}
