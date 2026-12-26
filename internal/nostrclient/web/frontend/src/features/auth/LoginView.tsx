import * as nip19 from 'nostr-tools/nip19';
import { Show, createEffect, createSignal, onSettled } from 'solid-js';
import { Copy, ExternalLink, KeyRound, QrCode, Smartphone } from '../../components/Icons';
import { beginNostrConnectFlow, type NostrConnectFlow } from '../../nostr/signer/nip46';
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
    setStatusMessage('リレーに接続してサイナーの承認を待機中...');
    void flow
      .waitForConnection({
        onStatus: setStatusMessage,
        onAuthUrl: (authUrl) => {
          showToast('サイナー承認が必要です', 'info', {
            durationMs: 12000,
            actionLabel: '承認画面を開く',
            actionUrl: authUrl,
          });
        },
      })
      .then(async (adapter) => {
        await activateSigner(adapter);
        showToast('NIP-46 でログインしました', 'success');
      })
      .catch((err) => {
        if (activeFlow === flow) {
          const msg = err instanceof Error ? err.message : '接続に失敗しました';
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
    showToast('nostrconnect:// URI をコピーしました', 'success');
  }

  async function handleBunkerSubmit(e: SubmitEvent) {
    e.preventDefault();
    if (!bunkerInput().trim()) return;
    setConnecting(true);
    try {
      await loginWithBunker(bunkerInput());
      showToast('Bunker に接続しました', 'success');
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Bunker 接続に失敗しました', 'error');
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
        if (decoded.type !== 'npub') throw new Error('無効な npub です');
        hex = decoded.data;
      } else if (!/^[0-9a-f]{64}$/i.test(raw)) {
        throw new Error('npub1... または 64文字の hex 公開鍵を入力してください');
      }
      await loginReadOnly(hex);
      showToast('読み取り専用モードでログインしました', 'success');
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'ログインに失敗しました', 'error');
    } finally {
      setConnecting(false);
    }
  }

  return (
    <div class="min-h-[100dvh] flex flex-col justify-center px-5 py-8 max-w-md mx-auto">
      <div class="mb-6 text-center">
        <div class="w-14 h-14 mx-auto mb-3 rounded-2xl bg-violet-500/15 border border-violet-500/30 flex items-center justify-center text-violet-400">
          <KeyRound size={28} />
        </div>
        <h1 class="text-2xl font-bold tracking-tight">{runtimeConfig().appName}</h1>
        <p class="text-sm text-zinc-500 dark:text-zinc-400 mt-1">
          NIP-46 (Amber / Bunker) で安全にログイン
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
          Amber / QR
        </button>
        <button
          type="button"
          onClick={() => setTab('bunker')}
          class={`py-2 rounded-lg transition ${
            tab() === 'bunker' ? 'bg-violet-600 text-white' : 'text-zinc-600 dark:text-zinc-400'
          }`}
        >
          Bunker URI
        </button>
        <button
          type="button"
          onClick={() => setTab('readonly')}
          class={`py-2 rounded-lg transition ${
            tab() === 'readonly' ? 'bg-violet-600 text-white' : 'text-zinc-600 dark:text-zinc-400'
          }`}
        >
          閲覧のみ
        </button>
      </div>

      <Show when={tab() === 'amber'}>
        <div class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/80 border border-zinc-200 dark:border-zinc-800 p-5 flex flex-col items-center gap-4">
          <p class="text-xs text-zinc-500 dark:text-zinc-400 text-center leading-relaxed">
            Android 端末で Amber を使用している場合は下のボタンから直接接続できます。別端末のサイナーからは QR コードを読み取ってください。
          </p>

          <Show when={connectUri()}>
            <a
              href={connectUri()!}
              class="w-full py-3 px-4 rounded-xl bg-violet-600 hover:bg-violet-500 active:scale-[0.99] text-white font-semibold text-sm flex items-center justify-center gap-2 transition"
            >
              <Smartphone size={18} />
              <span>Amber / サイナーアプリで開く</span>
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
              <span>URI をコピー</span>
            </button>
            <button
              type="button"
              onClick={startAmberFlow}
              class="py-2.5 px-3 rounded-xl bg-zinc-200 dark:bg-zinc-800 hover:bg-zinc-300 dark:hover:bg-zinc-700 text-xs font-medium flex items-center justify-center gap-1.5"
            >
              <QrCode size={14} />
              <span>再生成</span>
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
            接続リレー: {runtimeConfig().nip46Relays.join(', ')}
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
              bunker:// URI または NIP-05 (nsec.app 等)
            </label>
            <textarea
              rows={3}
              value={bunkerInput()}
              onInput={(e) => setBunkerInput(e.currentTarget.value)}
              placeholder="bunker://... または name@nsec.app"
              class="w-full rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2.5 text-sm text-zinc-900 dark:text-zinc-100 placeholder:text-zinc-400 dark:placeholder:text-zinc-600 focus:outline-none focus:border-violet-500"
            />
          </div>
          <button
            type="submit"
            disabled={connecting()}
            class="w-full py-3 rounded-xl bg-violet-600 hover:bg-violet-500 disabled:opacity-50 text-white font-semibold text-sm transition"
          >
            {connecting() ? '接続中...' : 'Bunker に接続'}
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
              公開鍵 (npub1... または hex)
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
            読み取り専用で閲覧
          </button>
        </form>
      </Show>
    </div>
  );
}
