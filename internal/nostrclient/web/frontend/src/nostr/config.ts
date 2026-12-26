export interface RuntimeConfig {
  appName: string;
  bootstrapRelays: string[];
  defaultRelays: string[];
  nip46Relays: string[];
  blossomServers: string[];
  defaultNip96Url: string;
  maxOutboxRelays: number;
}

const FALLBACK_CONFIG: RuntimeConfig = {
  appName: 'Nostr Client',
  bootstrapRelays: [
    'wss://purplepag.es',
    'wss://indexer.coracle.social',
    'wss://relay.damus.io',
    'wss://nos.lol',
  ],
  defaultRelays: [
    'wss://relay.damus.io',
    'wss://nos.lol',
    'wss://relay.nostr.band',
    'wss://yabu.me',
  ],
  nip46Relays: ['wss://relay.nsec.app', 'wss://relay.damus.io', 'wss://nos.lol'],
  blossomServers: ['https://blossom.primal.net', 'https://cdn.satellite.earth'],
  defaultNip96Url: 'https://nostr.build/api/v2/nip96/upload',
  maxOutboxRelays: 12,
};

let cachedConfig: RuntimeConfig | null = null;

export async function loadRuntimeConfig(): Promise<RuntimeConfig> {
  if (cachedConfig) return cachedConfig;
  try {
    const res = await fetch('/api/config', { cache: 'no-store' });
    if (res.ok) {
      const data = (await res.json()) as Partial<RuntimeConfig>;
      cachedConfig = {
        ...FALLBACK_CONFIG,
        ...data,
      };
      return cachedConfig;
    }
  } catch {
    // Fallback for standalone preview/tests without Go backend
  }
  cachedConfig = FALLBACK_CONFIG;
  return cachedConfig;
}

export function getRuntimeConfig(): RuntimeConfig {
  return cachedConfig ?? FALLBACK_CONFIG;
}
