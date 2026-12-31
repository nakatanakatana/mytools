import { createRouter, useNavigate, type RouteSectionProps } from '@solidjs/router';
import type { Event } from 'nostr-tools/pure';
import { Loading, Show, createSignal, lazy, onSettled } from 'solid-js';
import { BottomNav } from './components/BottomNav';
import { Feather } from './components/Icons';
import { ToastContainer } from './components/ToastContainer';
import { TimelineView } from './features/timeline/TimelineView';

const LoginView = lazy(() =>
  import('./features/auth/LoginView').then((m) => ({ default: m.LoginView })),
);
const ComposerModal = lazy(() =>
  import('./features/composer/ComposerModal').then((m) => ({ default: m.ComposerModal })),
);
const EventDetailView = lazy(() =>
  import('./features/event/EventDetailView').then((m) => ({ default: m.EventDetailView })),
);
const NotificationsView = lazy(() =>
  import('./features/notifications/NotificationsView').then((m) => ({
    default: m.NotificationsView,
  })),
);
const ProfileView = lazy(() =>
  import('./features/profile/ProfileView').then((m) => ({ default: m.ProfileView })),
);
const FollowListView = lazy(() =>
  import('./features/profile/FollowListView').then((m) => ({ default: m.FollowListView })),
);
const HashtagView = lazy(() =>
  import('./features/timeline/HashtagView').then((m) => ({ default: m.HashtagView })),
);
const SettingsView = lazy(() =>
  import('./features/settings/SettingsView').then((m) => ({ default: m.SettingsView })),
);
const ShortcutsHelpModal = lazy(() =>
  import('./features/shortcuts/ShortcutsHelpModal').then((m) => ({
    default: m.ShortcutsHelpModal,
  })),
);
import { authLoading, initApp, signer, userPubkey } from './stores/nostr';
import { initI18n, t } from './stores/i18n';
import { initTheme } from './stores/theme';
import { initClock } from './stores/clock';
import {
  isEditableTarget,
  setFeedTab,
  setShortcutsHelpOpen,
  shortcutsHelpOpen,
} from './stores/ui';

export function App() {
  const [composerOpen, setComposerOpen] = createSignal(false);
  const [replyTarget, setReplyTarget] = createSignal<Event | null>(null);

  onSettled(() => {
    initTheme();
    initI18n();
    const stopClock = initClock();
    void initApp();
    return () => stopClock();
  });

  function openNewPost() {
    if (signer()?.method !== 'nip46') return;
    setReplyTarget(null);
    setComposerOpen(true);
  }

  function openReply(event: Event) {
    setReplyTarget(event);
    setComposerOpen(true);
  }

  const anyModalOpen = () => composerOpen() || shortcutsHelpOpen();

  const AuthenticatedShell = (props: RouteSectionProps) => {
    const navigate = useNavigate();

    onSettled(() => {
      let awaitingG = false;
      let gTimer: ReturnType<typeof setTimeout> | null = null;

      const clearG = () => {
        awaitingG = false;
        if (gTimer) {
          clearTimeout(gTimer);
          gTimer = null;
        }
      };

      const onKeyDown = (e: KeyboardEvent) => {
        if (!userPubkey()) return;
        if (e.ctrlKey || e.metaKey) return;
        if (e.altKey && e.key !== '?') return;

        if (e.key === 'Escape') {
          clearG();
          if (shortcutsHelpOpen()) {
            e.preventDefault();
            setShortcutsHelpOpen(false);
          } else if (composerOpen()) {
            e.preventDefault();
            setComposerOpen(false);
          }
          return;
        }

        if (isEditableTarget(e.target)) return;

        if (e.key === '?') {
          e.preventDefault();
          clearG();
          setShortcutsHelpOpen((prev) => !prev);
          return;
        }

        if (anyModalOpen()) return;

        if (awaitingG) {
          clearG();
          if (e.key === 'h') {
            e.preventDefault();
            setFeedTab('following');
            navigate('/');
          } else if (e.key === 'n') {
            e.preventDefault();
            navigate('/notifications');
          } else if (e.key === 'p') {
            e.preventDefault();
            navigate('/profile');
          } else if (e.key === 's') {
            e.preventDefault();
            navigate('/settings');
          } else if (e.key === 'a') {
            e.preventDefault();
            setFeedTab((prev) => (prev === 'following' ? 'global' : 'following'));
            navigate('/');
          }
          return;
        }

        if (e.key === 'g') {
          awaitingG = true;
          gTimer = setTimeout(clearG, 800);
          return;
        }

        if (e.key === 'n') {
          e.preventDefault();
          openNewPost();
        }
      };

      window.addEventListener('keydown', onKeyDown);
      return () => {
        clearG();
        window.removeEventListener('keydown', onKeyDown);
      };
    });

    return (
      <Show
        when={!authLoading()}
        fallback={
          <div class="min-h-[100dvh] flex items-center justify-center text-sm text-zinc-500 dark:text-zinc-400">
            {t('common.loading')}
          </div>
        }
      >
        <Show
          when={userPubkey()}
          fallback={
            <Loading
              fallback={
                <div class="min-h-[100dvh] flex items-center justify-center text-sm text-zinc-500 dark:text-zinc-400">
                  {t('common.loading')}
                </div>
              }
            >
              <LoginView />
            </Loading>
          }
        >
          <div class="min-h-[100dvh] bg-white text-zinc-900 dark:bg-black dark:text-zinc-100">
            <Loading
              fallback={
                <div class="py-16 text-center text-sm text-zinc-500 dark:text-zinc-400">
                  {t('common.loading')}
                </div>
              }
            >
              {props.children}
            </Loading>

            <Show when={signer()?.method === 'nip46'}>
              <button
                type="button"
                onClick={openNewPost}
                aria-label={t('nav.newPost')}
                class="fixed right-4 bottom-20 z-30 w-14 h-14 rounded-full bg-violet-600 hover:bg-violet-500 active:scale-95 text-white shadow-xl shadow-violet-950/60 flex items-center justify-center transition"
              >
                <Feather size={24} />
              </button>
            </Show>

            <BottomNav />
            <Show when={composerOpen()}>
              <Loading fallback={null}>
                <ComposerModal
                  open={composerOpen()}
                  replyTo={replyTarget()}
                  onClose={() => setComposerOpen(false)}
                />
              </Loading>
            </Show>
            <Show when={shortcutsHelpOpen()}>
              <Loading fallback={null}>
                <ShortcutsHelpModal />
              </Loading>
            </Show>
          </div>
        </Show>
      </Show>
    );
  };

  const Router = createRouter({
    routes: [
      {
        path: '/',
        component: () => <TimelineView onReply={openReply} modalOpen={anyModalOpen} />,
      },
      {
        path: '/notifications',
        component: () => <NotificationsView onReply={openReply} />,
      },
      {
        path: '/profile',
        component: () => <ProfileView onReply={openReply} />,
      },
      {
        path: '/u/:id',
        component: () => <ProfileView onReply={openReply} />,
      },
      {
        path: '/u/:id/following',
        component: () => <FollowListView mode="following" />,
      },
      {
        path: '/u/:id/followers',
        component: () => <FollowListView mode="followers" />,
      },
      {
        path: '/e/:id',
        component: () => <EventDetailView onReply={openReply} />,
      },
      {
        path: '/t/:tag',
        component: () => <HashtagView onReply={openReply} />,
      },
      {
        path: '/settings',
        component: SettingsView,
      },
      {
        path: '*404',
        component: () => <TimelineView onReply={openReply} modalOpen={anyModalOpen} />,
      },
    ],
  });

  return (
    <>
      <ToastContainer />
      <Router>{(props) => <AuthenticatedShell {...props} />}</Router>
    </>
  );
}
