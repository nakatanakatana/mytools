import { useLocation } from '@solidjs/router';
import { Show } from 'solid-js';
import { t } from '../stores/i18n';
import { getUnreadNotificationCount } from '../stores/nostr';
import { Bell, Home, Settings, User } from './Icons';

export function BottomNav() {
  const location = useLocation();
  const isActive = (path: string) =>
    path === '/' ? location.pathname === '/' : location.pathname.startsWith(path);
  const unread = () => getUnreadNotificationCount();

  return (
    <nav class="fixed bottom-0 inset-x-0 z-30 bg-white/90 dark:bg-black/90 backdrop-blur-md border-t border-zinc-200 dark:border-zinc-800/80 safe-bottom">
      <div class="max-w-xl mx-auto grid grid-cols-4 h-14">
        <a
          href="/"
          class={`flex flex-col items-center justify-center gap-0.5 text-xs ${
            isActive('/') ? 'text-violet-600 dark:text-violet-400' : 'text-zinc-500 dark:text-zinc-400'
          }`}
        >
          <Home size={22} />
          <span>{t('nav.home')}</span>
        </a>

        <a
          href="/notifications"
          class={`relative flex flex-col items-center justify-center gap-0.5 text-xs ${
            isActive('/notifications') ? 'text-violet-600 dark:text-violet-400' : 'text-zinc-500 dark:text-zinc-400'
          }`}
        >
          <div class="relative">
            <Bell size={22} />
            <Show when={unread() > 0}>
              <span class="absolute -top-1.5 -right-2 min-w-[18px] h-[18px] px-1 rounded-full bg-violet-600 dark:bg-violet-500 text-white text-[10px] font-bold flex items-center justify-center">
                {unread() > 99 ? '99+' : unread()}
              </span>
            </Show>
          </div>
          <span>{t('nav.notifications')}</span>
        </a>

        <a
          href="/profile"
          class={`flex flex-col items-center justify-center gap-0.5 text-xs ${
            isActive('/profile') ? 'text-violet-600 dark:text-violet-400' : 'text-zinc-500 dark:text-zinc-400'
          }`}
        >
          <User size={22} />
          <span>{t('nav.profile')}</span>
        </a>

        <a
          href="/settings"
          class={`flex flex-col items-center justify-center gap-0.5 text-xs ${
            isActive('/settings') ? 'text-violet-600 dark:text-violet-400' : 'text-zinc-500 dark:text-zinc-400'
          }`}
        >
          <Settings size={22} />
          <span>{t('nav.settings')}</span>
        </a>
      </div>
    </nav>
  );
}
