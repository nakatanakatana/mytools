import {
  generateSecretKey,
  getPublicKey,
  type Event,
  type EventTemplate,
  type VerifiedEvent,
} from 'nostr-tools/pure';
import * as nip04 from 'nostr-tools/nip04';
import * as nip44 from 'nostr-tools/nip44';
import {
  BunkerSigner,
  createNostrConnectURI,
  parseBunkerInput,
  type BunkerPointer,
} from 'nostr-tools/nip46';
import { SimplePool, type SubCloser } from 'nostr-tools/pool';
import { bytesToHex, hexToBytes } from 'nostr-tools/utils';
import { deleteAppState, getAppState, setAppState } from '../db';
import { t } from '../../stores/i18n';
import { DEFAULT_NIP46_PERMS, type Nip46Session, type NostrSigner } from './types';

const SESSION_KEY = 'nip46_session';
const KIND_NOSTR_CONNECT = 24133;

export interface NostrConnectFlow {
  uri: string;
  clientSecretKey: Uint8Array;
  secret: string;
  relays: string[];
  waitForConnection: (opts?: {
    onAuthUrl?: (url: string) => void;
    onStatus?: (status: string) => void;
    timeoutMs?: number;
  }) => Promise<Nip46SignerAdapter>;
  abort: () => void;
}

function randomSecretHex(bytes = 16): string {
  const buf = new Uint8Array(bytes);
  crypto.getRandomValues(buf);
  return bytesToHex(buf);
}

export async function decryptNip46Payload(
  clientSecretKey: Uint8Array,
  senderPubkey: string,
  ciphertext: string,
): Promise<string> {
  if (ciphertext.includes('?iv=')) {
    return nip04.decrypt(clientSecretKey, senderPubkey, ciphertext);
  }
  const convKey = nip44.v2.utils.getConversationKey(clientSecretKey, senderPubkey);
  return nip44.v2.decrypt(ciphertext, convKey);
}

export function isValidConnectResponse(
  payload: unknown,
  expectedSecret: string,
): boolean {
  if (!payload || typeof payload !== 'object') return false;
  const obj = payload as Record<string, unknown>;
  if (typeof obj.result === 'string') {
    if (obj.result === expectedSecret || obj.result === 'ack') {
      return true;
    }
  }
  if (obj.method === 'connect' && Array.isArray(obj.params)) {
    const remoteSecret = obj.params[1];
    if (!remoteSecret || remoteSecret === expectedSecret) {
      return true;
    }
  }
  return false;
}

export function beginNostrConnectFlow(
  relays: string[],
  appName: string,
  appUrl = window.location.origin,
): NostrConnectFlow {
  const clientSecretKey = generateSecretKey();
  const clientPubkey = getPublicKey(clientSecretKey);
  const secret = randomSecretHex(12);
  const cleanRelays = Array.from(new Set(relays.map((r) => r.trim()).filter(Boolean)));

  const uri = createNostrConnectURI({
    clientPubkey,
    relays: cleanRelays,
    secret,
    perms: DEFAULT_NIP46_PERMS,
    name: appName,
    url: appUrl,
  });

  let aborted = false;
  let activeCleanup: (() => void) | null = null;

  return {
    uri,
    clientSecretKey,
    secret,
    relays: cleanRelays,
    abort: () => {
      aborted = true;
      activeCleanup?.();
      activeCleanup = null;
    },
    waitForConnection: async (opts) => {
      const timeoutMs = opts?.timeoutMs ?? 180_000;
      const startedAt = Math.floor(Date.now() / 1000);
      const pool = new SimplePool();

      opts?.onStatus?.(t('login.waitingApproval'));

      const remotePubkey = await new Promise<string>((resolve, reject) => {
        let settled = false;
        let sub: SubCloser | null = null;

        const finish = (fn: () => void) => {
          if (settled) return;
          settled = true;
          cleanup();
          fn();
        };

        const timer = setTimeout(() => {
          finish(() => reject(new Error(t('signer.timeout'))));
        }, timeoutMs);

        const handleEvent = async (event: Event) => {
          if (settled || aborted) return;
          try {
            const decrypted = await decryptNip46Payload(
              clientSecretKey,
              event.pubkey,
              event.content,
            );
            const parsed: unknown = JSON.parse(decrypted);
            if (isValidConnectResponse(parsed, secret)) {
              finish(() => resolve(event.pubkey));
            }
          } catch (err) {
            console.warn('failed to decrypt/parse NIP-46 connect event', err);
          }
        };

        const openSub = () => {
          if (settled || aborted) return;
          sub?.close();
          sub = pool.subscribeMany(
            cleanRelays,
            {
              kinds: [KIND_NOSTR_CONNECT],
              '#p': [clientPubkey],
              since: startedAt - 30,
            },
            {
              onevent: (ev) => {
                void handleEvent(ev);
              },
            },
          );
        };

        const onVisibilityChange = () => {
          if (document.visibilityState === 'visible' && !settled && !aborted) {
            openSub();
          }
        };

        const cleanup = () => {
          clearTimeout(timer);
          sub?.close();
          sub = null;
          if (typeof document !== 'undefined') {
            document.removeEventListener('visibilitychange', onVisibilityChange);
          }
        };

        activeCleanup = () => {
          finish(() => reject(new Error(t('signer.cancelled'))));
        };

        if (aborted) {
          finish(() => reject(new Error(t('signer.cancelled'))));
          return;
        }

        if (typeof document !== 'undefined') {
          document.addEventListener('visibilitychange', onVisibilityChange);
        }
        openSub();
      });

      if (aborted) {
        throw new Error(t('signer.cancelled'));
      }

      opts?.onStatus?.(t('signer.approvedFetchingKey'));

      const bp: BunkerPointer = {
        pubkey: remotePubkey,
        relays: cleanRelays,
        secret,
      };
      const bunker = BunkerSigner.fromBunker(clientSecretKey, bp, {
        pool,
        onauth: (url: string) => {
          opts?.onAuthUrl?.(url);
        },
      });

      let userPubkey: string;
      try {
        userPubkey = await bunker.getPublicKey();
      } catch (err) {
        console.warn('get_public_key failed after connect, falling back to remote pubkey', err);
        userPubkey = remotePubkey;
      }

      const session: Nip46Session = {
        clientSecretKeyHex: bytesToHex(clientSecretKey),
        remotePubkey,
        relays: cleanRelays,
        secret,
        userPubkey,
      };
      await saveNip46Session(session);
      return new Nip46SignerAdapter(bunker, session, pool, opts?.onAuthUrl);
    },
  };
}

export async function connectWithBunkerInput(
  input: string,
  onAuthUrl?: (url: string) => void,
): Promise<Nip46SignerAdapter> {
  const bp = await parseBunkerInput(input.trim());
  if (!bp) {
    throw new Error(t('signer.invalidBunkerInput'));
  }
  const clientSecretKey = generateSecretKey();
  const pool = new SimplePool();
  const bunker = BunkerSigner.fromBunker(clientSecretKey, bp, {
    pool,
    onauth: (url: string) => {
      onAuthUrl?.(url);
    },
  });

  await bunker.connect();
  const userPubkey = await bunker.getPublicKey();
  const session: Nip46Session = {
    clientSecretKeyHex: bytesToHex(clientSecretKey),
    remotePubkey: bp.pubkey,
    relays: bp.relays,
    secret: bp.secret ?? undefined,
    userPubkey,
  };
  await saveNip46Session(session);
  return new Nip46SignerAdapter(bunker, session, pool, onAuthUrl);
}

export async function restoreNip46Session(
  onAuthUrl?: (url: string) => void,
): Promise<Nip46SignerAdapter | null> {
  const session = await getAppState<Nip46Session>(SESSION_KEY);
  if (!session) return null;
  const pool = new SimplePool();
  const bp: BunkerPointer = {
    pubkey: session.remotePubkey,
    relays: session.relays,
    secret: session.secret ?? null,
  };
  const bunker = BunkerSigner.fromBunker(hexToBytes(session.clientSecretKeyHex), bp, {
    pool,
    onauth: (url: string) => {
      onAuthUrl?.(url);
    },
  });
  return new Nip46SignerAdapter(bunker, session, pool, onAuthUrl);
}

export async function saveNip46Session(session: Nip46Session): Promise<void> {
  await setAppState(SESSION_KEY, session);
}

export async function clearNip46Session(): Promise<void> {
  await deleteAppState(SESSION_KEY);
}

export class Nip46SignerAdapter implements NostrSigner {
  readonly method = 'nip46' as const;
  private bunker: BunkerSigner;
  private pool: SimplePool;
  readonly session: Nip46Session;
  private onAuthUrl?: (url: string) => void;

  constructor(
    bunker: BunkerSigner,
    session: Nip46Session,
    pool: SimplePool,
    onAuthUrl?: (url: string) => void,
  ) {
    this.bunker = bunker;
    this.session = session;
    this.pool = pool;
    this.onAuthUrl = onAuthUrl;
  }

  async getPublicKey(): Promise<string> {
    if (this.session.userPubkey) return this.session.userPubkey;
    return this.bunker.getPublicKey();
  }

  async signEvent(template: EventTemplate): Promise<VerifiedEvent> {
    return this.bunker.signEvent(template);
  }

  readonly nip44 = {
    encrypt: (pubkey: string, plaintext: string): Promise<string> =>
      this.bunker.nip44Encrypt(pubkey, plaintext),
    decrypt: (pubkey: string, ciphertext: string): Promise<string> =>
      this.bunker.nip44Decrypt(pubkey, ciphertext),
  };

  readonly nip04 = {
    encrypt: (pubkey: string, plaintext: string): Promise<string> =>
      this.bunker.nip04Encrypt(pubkey, plaintext),
    decrypt: (pubkey: string, ciphertext: string): Promise<string> =>
      this.bunker.nip04Decrypt(pubkey, ciphertext),
  };

  async reconnect(): Promise<void> {
    try {
      await this.bunker.close();
    } catch {
      // ignore close errors when reconnecting after mobile sleep
    }
    this.pool = new SimplePool();
    const bp: BunkerPointer = {
      pubkey: this.session.remotePubkey,
      relays: this.session.relays,
      secret: this.session.secret ?? null,
    };
    this.bunker = BunkerSigner.fromBunker(hexToBytes(this.session.clientSecretKeyHex), bp, {
      pool: this.pool,
      onauth: (url: string) => {
        this.onAuthUrl?.(url);
      },
    });
  }

  async close(): Promise<void> {
    try {
      await this.bunker.close();
    } catch {
      // ignore
    }
  }
}

export class ReadOnlySigner implements NostrSigner {
  readonly method = 'readonly' as const;
  private readonly pubkey: string;

  constructor(pubkey: string) {
    this.pubkey = pubkey;
  }

  async getPublicKey(): Promise<string> {
    return this.pubkey;
  }

  async signEvent(): Promise<VerifiedEvent> {
    throw new Error(t('signer.readOnlyCannotSign'));
  }
}
