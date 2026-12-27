import * as nip19 from 'nostr-tools/nip19';
import { Show, createEffect, createSignal, onSettled } from 'solid-js';
import { Copy, ExternalLink, KeyRound, QrCode, Smartphone } from '../../components/Icons';
import { beginNostrConnectFlow, type NostrConnectFlow } from '../../nostr/signer/nip46';
import { resolveLocale, setLanguageMode, t } from '../../stores/i18n';
import {
  activateSigner,
  loginReadOnly,
  loginWithBunker,
  runtimeConfig,
} from '../../stores/nostr';
import { showToast } from '../../stores/toast';

type LoginTab = 'amber' | 'bunker' | 'readonly';

export function LoginView() {
  const [tab, setTab] = createSignal<LoginTab>('amber');
  const [bunkerInput, setBunkerInput] = createSignal('');
  const [npubInput, setNpubInput] = createSignal('');
  const [connecting, setConnecting] = createSignal(false);
  const [statusMessage, setStatusMessage] = createSignal('');
  const [errorMessage, setErrorMessage] = createSignal<string | null>(null);
  const [qrDataUrl, setQrDataUrl] = createSignal<string | null>(null);
  const [connectUri, setConnectUri] = createSignal<string | null>(null);

  let activeFlow: NostrConnectFlow | null = null;

  onSettled(() => () => {
    activeFlow?.abort();
  });

  createEffect(
    () => tab() === 'amber' && !connectUri(),
    (shouldStart) => {
      if (shouldStart) {
        startAmberFlow();
      }
    },
  );

  function startAmberFlow() {
    activeFlow?.abort();
    setErrorMessage(null);
    const cfg = runtimeConfig();
    const flow = beginNostrConnectFlow(cfg.nip46Relays, cfg.appName);
    activeFlow = flow;
    setConnectUri(flow.uri);

    void import('qrcode')
      .then((mod) =>
        mod.default.toDataURL(flow.uri, {
          width: 280,
          margin: 4,
          errorCorrectionLevel: 'M',
          color: { dark: '#000000', light: '#ffffff' },
        }),
      )
      .then(setQrDataUrl);

    setConnecting(true);
    setStatusMessage(t('login.waitingApproval'));
    void flow
      .waitForConnection({
        onStatus: setStatusMessage,
        onAuthUrl: (authUrl) => {
          showToast(t('login.authRequired'), 'info', {
            durationMs: 12000,
            actionLabel: t('login.openAuthScreen'),
            actionUrl: authUrl,
          });
        },
      })
      .then(async (adapter) => {
        await activateSigner(adapter);
        showToast(t('login.nip46LoggedIn'), 'success');
      })
      .catch((err) => {
        if (activeFlow === flow) {
          const msg = err instanceof Error ? err.message : t('login.connectFailed');
          console.warn('nostrconnect error', err);
          setConnecting(false);
          setStatusMessage('');
          setErrorMessage(msg);
          showToast(msg, 'error');
        }
      });
  }

  async function handleCopyUri() {
    const uri = connectUri();
    if (!uri) return;
    await navigator.clipboard.writeText(uri);
    showToast(t('login.uriCopied'), 'success');
  }

  async function handleBunkerSubmit(e: SubmitEvent) {
    e.preventDefault();
    if (!bunkerInput().trim()) return;
    setConnecting(true);
    try {
      await loginWithBunker(bunkerInput());
      showToast(t('login.bunkerConnected'), 'success');
    } catch (err) {
      showToast(err instanceof Error ? err.message : t('login.bunkerFailed'), 'error');
    } finally {
      setConnecting(false);
    }
  }

  async function handleReadOnlySubmit(e: SubmitEvent) {
    e.preventDefault();
    const raw = npubInput().trim();
    if (!raw) return;
    setConnecting(true);
    try {
      let hex = raw;
      if (raw.startsWith('npub1')) {
        const decoded = nip19.decode(raw);
        if (decoded.type !== 'npub') throw new Error(t('login.invalidNpub'));
        hex = decoded.data;
      } else if (!/^[0-9a-f]{64}$/i.test(raw)) {
        throw new Error(t('login.invalidPubkeyFormat'));
      }
      await loginReadOnly(hex);
      showToast(t('login.readOnlyLoggedIn'), 'success');
    } catch (err) {
      showToast(err instanceof Error ? err.message : t('login.loginFailed'), 'error');
    } finally {
      setConnecting(false);
    }
  }

  return (
    <div class="min-h-[100dvh] flex flex-col justify-center px-5 py-8 max-w-md mx-auto">
      <div class="flex justify-end mb-2">
        <button
          type="button"
          onClick={() => setLanguageMode(resolveLocale() === 'ja' ? 'en' : 'ja')}
          class="px-2.5 py-1 rounded-lg text-xs font-medium bg-zinc-100 dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 text-zinc-600 dark:text-zinc-300 hover:bg-zinc-200 dark:hover:bg-zinc-800 transition"
        >
          {resolveLocale() === 'ja' ? 'English' : '日本語'}
        </button>
      </div>
      <div class="mb-6 text-center">
        <div class="w-14 h-14 mx-auto mb-3 rounded-2xl bg-violet-500/15 border border-violet-500/30 flex items-center justify-center text-violet-400">
          <KeyRound size={28} />
        </div>
        <h1 class="text-2xl font-bold tracking-tight">{runtimeConfig().appName}</h1>
        <p class="text-sm text-zinc-500 dark:text-zinc-400 mt-1">
          {t('login.subtitle')}
        </p>
      </div>

      <div class="grid grid-cols-3 gap-1 p-1 rounded-xl bg-zinc-100 dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 mb-5 text-xs font-medium">
        <button
          type="button"
          onClick={() => setTab('amber')}
          class={`py-2 rounded-lg transition ${
            tab() === 'amber' ? 'bg-violet-600 text-white' : 'text-zinc-600 dark:text-zinc-400'
          }`}
        >
          {t('login.tabAmber')}
        </button>
        <button
          type="button"
          onClick={() => setTab('bunker')}
          class={`py-2 rounded-lg transition ${
            tab() === 'bunker' ? 'bg-violet-600 text-white' : 'text-zinc-600 dark:text-zinc-400'
          }`}
        >
          {t('login.tabBunker')}
        </button>
        <button
          type="button"
          onClick={() => setTab('readonly')}
          class={`py-2 rounded-lg transition ${
            tab() === 'readonly' ? 'bg-violet-600 text-white' : 'text-zinc-600 dark:text-zinc-400'
          }`}
        >
          {t('login.tabReadOnly')}
        </button>
      </div>

      <Show when={tab() === 'amber'}>
        <div class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/80 border border-zinc-200 dark:border-zinc-800 p-5 flex flex-col items-center gap-4">
          <p class="text-xs text-zinc-500 dark:text-zinc-400 text-center leading-relaxed">
            {t('login.amberDesc')}
          </p>

          <Show when={connectUri()}>
            <a
              href={connectUri()!}
              class="w-full py-3 px-4 rounded-xl bg-violet-600 hover:bg-violet-500 active:scale-[0.99] text-white font-semibold text-sm flex items-center justify-center gap-2 transition"
            >
              <Smartphone size={18} />
              <span>{t('login.openAmber')}</span>
              <ExternalLink size={14} />
            </a>
          </Show>

          <Show when={qrDataUrl()}>
            <div class="p-3 rounded-xl bg-white shadow-inner">
              <img src={qrDataUrl()!} alt="Nostr Connect QR" class="w-56 h-56 block" />
            </div>
          </Show>

          <div class="flex items-center gap-2 w-full">
            <button
              type="button"
              onClick={handleCopyUri}
              class="flex-1 py-2.5 px-3 rounded-xl bg-zinc-200 dark:bg-zinc-800 hover:bg-zinc-300 dark:hover:bg-zinc-700 text-xs font-medium flex items-center justify-center gap-1.5"
            >
              <Copy size={14} />
              <span>{t('login.copyUri')}</span>
            </button>
            <button
              type="button"
              onClick={startAmberFlow}
              class="py-2.5 px-3 rounded-xl bg-zinc-200 dark:bg-zinc-800 hover:bg-zinc-300 dark:hover:bg-zinc-700 text-xs font-medium flex items-center justify-center gap-1.5"
            >
              <QrCode size={14} />
              <span>{t('login.regenerate')}</span>
            </button>
          </div>

          <Show when={connecting() && statusMessage()}>
            <p class="text-xs text-violet-600 dark:text-violet-300 animate-pulse text-center">
              {statusMessage()}
            </p>
          </Show>

          <Show when={errorMessage()}>
            <p class="text-xs text-rose-600 dark:text-rose-400 text-center">{errorMessage()}</p>
          </Show>

          <p class="text-[11px] text-zinc-500 text-center break-all">
            {t('login.connectRelays', { relays: runtimeConfig().nip46Relays.join(', ') })}
          </p>
        </div>
      </Show>

      <Show when={tab() === 'bunker'}>
        <form
          onSubmit={handleBunkerSubmit}
          class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/80 border border-zinc-200 dark:border-zinc-800 p-5 flex flex-col gap-4"
        >
          <div>
            <label class="block text-xs font-medium text-zinc-700 dark:text-zinc-300 mb-1.5">
              {t('login.bunkerLabel')}
            </label>
            <textarea
              rows={3}
              value={bunkerInput()}
              onInput={(e) => setBunkerInput(e.currentTarget.value)}
              placeholder={t('login.bunkerPlaceholder')}
              class="w-full rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2.5 text-sm text-zinc-900 dark:text-zinc-100 placeholder:text-zinc-400 dark:placeholder:text-zinc-600 focus:outline-none focus:border-violet-500"
            />
          </div>
          <button
            type="submit"
            disabled={connecting()}
            class="w-full py-3 rounded-xl bg-violet-600 hover:bg-violet-500 disabled:opacity-50 text-white font-semibold text-sm transition"
          >
            {connecting() ? t('login.connecting') : t('login.connectBunker')}
          </button>
        </form>
      </Show>

      <Show when={tab() === 'readonly'}>
        <form
          onSubmit={handleReadOnlySubmit}
          class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/80 border border-zinc-200 dark:border-zinc-800 p-5 flex flex-col gap-4"
        >
          <div>
            <label class="block text-xs font-medium text-zinc-700 dark:text-zinc-300 mb-1.5">
              {t('login.pubkeyLabel')}
            </label>
            <input
              type="text"
              value={npubInput()}
              onInput={(e) => setNpubInput(e.currentTarget.value)}
              placeholder="npub1..."
              class="w-full rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2.5 text-sm text-zinc-900 dark:text-zinc-100 placeholder:text-zinc-400 dark:placeholder:text-zinc-600 focus:outline-none focus:border-violet-500"
            />
          </div>
          <button
            type="submit"
            disabled={connecting()}
            class="w-full py-3 rounded-xl bg-zinc-800 hover:bg-zinc-700 disabled:opacity-50 text-white font-semibold text-sm transition"
          >
            {t('login.viewReadOnly')}
          </button>
        </form>
      </Show>
    </div>
  );
}
