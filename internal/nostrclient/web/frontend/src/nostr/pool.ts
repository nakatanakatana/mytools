import type { Event, EventTemplate, Filter, VerifiedEvent } from 'nostr-tools';
import { SimplePool, type SubCloser } from 'nostr-tools/pool';

export interface RelayHealth {
  failures: number;
  lastFailureAt: number;
}

export type RelayAuthSigner = (evt: EventTemplate) => Promise<VerifiedEvent>;

export interface ReconnectEvent {
  reason: 'visibility' | 'online';
  hiddenDurationMs: number;
}

const FAILURE_COOLDOWN_MS = 5 * 60 * 1000;
const FAILURE_THRESHOLD = 3;
const RESUBSCRIBE_BACKOFF_MS = [3_000, 6_000, 12_000, 30_000, 60_000];

export class RelayPoolManager {
  private pool: SimplePool;
  private health = new Map<string, RelayHealth>();
  private reconnectListeners = new Set<(ev: ReconnectEvent) => void>();
  private connectionListeners = new Set<() => void>();
  private authSigner: RelayAuthSigner | null = null;
  private inflightAuth = new Map<string, Promise<VerifiedEvent>>();
  private hiddenAt: number | null = null;

  constructor() {
    this.pool = new SimplePool({
      enableReconnect: true,
      enablePing: true,
    });
    this.pool.onRelayConnectionSuccess = () => this.notifyConnectionChange();
    this.pool.onRelayConnectionFailure = () => this.notifyConnectionChange();
    this.pool.automaticallyAuth = (url: string) => {
      if (!this.authSigner) return null;
      return (evt: EventTemplate) => this.signAuthForRelay(url, evt);
    };

    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', () => {
        if (document.visibilityState === 'hidden') {
          this.hiddenAt = Date.now();
        } else if (document.visibilityState === 'visible') {
          const hiddenDurationMs = this.hiddenAt !== null ? Date.now() - this.hiddenAt : 0;
          this.hiddenAt = null;
          this.notifyReconnect({ reason: 'visibility', hiddenDurationMs });
        }
      });
    }
    if (typeof window !== 'undefined') {
      window.addEventListener('online', () => {
        this.notifyReconnect({ reason: 'online', hiddenDurationMs: 0 });
      });
    }
  }

  setAuthSigner(signer: RelayAuthSigner | null): void {
    this.authSigner = signer;
    this.inflightAuth.clear();
  }

  private signAuthForRelay(relayUrl: string, evt: EventTemplate): Promise<VerifiedEvent> {
    if (!this.authSigner) {
      return Promise.reject(new Error('NIP-42 auth signer is not configured'));
    }
    const challenge = evt.tags.find((t) => t[0] === 'challenge')?.[1] ?? '';
    const key = `${relayUrl}|${challenge}`;
    const existing = this.inflightAuth.get(key);
    if (existing) return existing;

    const promise = this.authSigner(evt).finally(() => {
      this.inflightAuth.delete(key);
    });
    this.inflightAuth.set(key, promise);
    return promise;
  }

  private getOnAuth(): RelayAuthSigner | undefined {
    if (!this.authSigner) return undefined;
    return (evt: EventTemplate) => {
      const relayTag = evt.tags.find((t) => t[0] === 'relay')?.[1] ?? '';
      return this.signAuthForRelay(relayTag, evt);
    };
  }

  onReconnect(listener: (ev: ReconnectEvent) => void): () => void {
    this.reconnectListeners.add(listener);
    return () => this.reconnectListeners.delete(listener);
  }

  private notifyReconnect(ev: ReconnectEvent): void {
    for (const listener of this.reconnectListeners) {
      try {
        listener(ev);
      } catch {
        // ignore listener errors
      }
    }
  }

  getConnectionStatus(): Map<string, boolean> {
    return this.pool.listConnectionStatus();
  }

  onConnectionChange(listener: () => void): () => void {
    this.connectionListeners.add(listener);
    return () => this.connectionListeners.delete(listener);
  }

  private notifyConnectionChange(): void {
    for (const listener of this.connectionListeners) {
      try {
        listener();
      } catch {
        // ignore listener errors
      }
    }
  }

  getUnhealthyRelays(): Set<string> {
    const now = Date.now();
    const out = new Set<string>();
    for (const [url, h] of this.health) {
      if (h.failures >= FAILURE_THRESHOLD && now - h.lastFailureAt < FAILURE_COOLDOWN_MS) {
        out.add(url);
      }
    }
    return out;
  }

  markFailure(url: string): void {
    const prev = this.health.get(url) ?? { failures: 0, lastFailureAt: 0 };
    this.health.set(url, {
      failures: prev.failures + 1,
      lastFailureAt: Date.now(),
    });
  }

  markSuccess(url: string): void {
    this.health.delete(url);
  }

  subscribe(
    relays: string[],
    filter: Filter,
    handlers: {
      onevent: (event: Event) => void;
      oneose?: () => void;
    },
  ): SubCloser {
    const unique = Array.from(new Set(relays));
    if (unique.length === 0) {
      return { close: () => {} };
    }

    let closedByCaller = false;
    let currentSub: SubCloser | null = null;
    let retryTimer: ReturnType<typeof setTimeout> | null = null;
    let attempt = 0;
    let lastEventAt: number | null = null;
    let eoseDelivered = false;

    const open = () => {
      if (closedByCaller) return;
      const effectiveFilter: Filter =
        lastEventAt !== null
          ? {
              ...filter,
              since: Math.max(filter.since ?? 0, lastEventAt - 5),
            }
          : filter;

      currentSub = this.pool.subscribeMany(unique, effectiveFilter, {
        onevent: (ev) => {
          attempt = 0;
          if (lastEventAt === null || ev.created_at > lastEventAt) {
            lastEventAt = ev.created_at;
          }
          handlers.onevent(ev);
        },
        oneose: () => {
          attempt = 0;
          if (!eoseDelivered) {
            eoseDelivered = true;
            handlers.oneose?.();
          }
        },
        onclose: () => {
          this.notifyConnectionChange();
          if (closedByCaller) return;
          if (retryTimer) clearTimeout(retryTimer);
          const delay =
            RESUBSCRIBE_BACKOFF_MS[Math.min(attempt, RESUBSCRIBE_BACKOFF_MS.length - 1)];
          attempt++;
          retryTimer = setTimeout(() => {
            retryTimer = null;
            open();
          }, delay);
        },
        onauth: this.getOnAuth(),
      });
    };

    open();

    return {
      close: (reason?: string) => {
        closedByCaller = true;
        if (retryTimer) {
          clearTimeout(retryTimer);
          retryTimer = null;
        }
        currentSub?.close(reason);
        currentSub = null;
      },
    };
  }

  async query(relays: string[], filter: Filter, maxWaitMs = 5000): Promise<Event[]> {
    const unique = Array.from(new Set(relays));
    if (unique.length === 0) return [];
    return new Promise<Event[]>((resolve) => {
      const collected: Event[] = [];
      this.pool.subscribeEose(unique, filter, {
        maxWait: maxWaitMs,
        onauth: this.getOnAuth(),
        onevent: (ev) => {
          collected.push(ev);
        },
        onclose: () => {
          resolve(collected);
        },
      });
    });
  }

  async publish(relays: string[], event: Event): Promise<{ succeeded: string[]; failed: string[] }> {
    const unique = Array.from(new Set(relays));
    const promises = this.pool.publish(unique, event, {
      onauth: this.getOnAuth(),
    });
    const settled = await Promise.allSettled(promises);

    const succeeded: string[] = [];
    const failed: string[] = [];

    settled.forEach((result, idx) => {
      const url = unique[idx];
      if (result.status === 'fulfilled') {
        this.markSuccess(url);
        succeeded.push(url);
      } else {
        this.markFailure(url);
        failed.push(url);
      }
    });

    return { succeeded, failed };
  }

  close(relays: string[]): void {
    this.pool.close(relays);
  }
}

export const relayPool = new RelayPoolManager();
