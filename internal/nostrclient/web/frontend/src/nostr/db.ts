import Dexie, { type EntityTable } from 'dexie';
import type { Event } from 'nostr-tools';

export interface ProfileMetadata {
  name?: string;
  display_name?: string;
  about?: string;
  picture?: string;
  banner?: string;
  nip05?: string;
  lud16?: string;
}

export interface StoredProfile {
  pubkey: string;
  updated_at: number;
  metadata: ProfileMetadata;
}

export interface StoredRelayList {
  pubkey: string;
  updated_at: number;
  read: string[];
  write: string[];
}

export interface StoredBlossomList {
  pubkey: string;
  updated_at: number;
  servers: string[];
}

export interface StoredAppState {
  key: string;
  value: unknown;
}

class NostrClientDB extends Dexie {
  events!: EntityTable<Event, 'id'>;
  profiles!: EntityTable<StoredProfile, 'pubkey'>;
  relayLists!: EntityTable<StoredRelayList, 'pubkey'>;
  blossomLists!: EntityTable<StoredBlossomList, 'pubkey'>;
  appState!: EntityTable<StoredAppState, 'key'>;

  constructor() {
    super('nostr-client-db');
    this.version(1).stores({
      events: 'id, pubkey, kind, created_at',
      profiles: 'pubkey, updated_at',
      relayLists: 'pubkey, updated_at',
      blossomLists: 'pubkey, updated_at',
      appState: 'key',
    });
  }
}

export const db = new NostrClientDB();

export async function getAppState<T>(key: string): Promise<T | undefined> {
  const row = await db.appState.get(key);
  return row?.value as T | undefined;
}

export async function setAppState<T>(key: string, value: T): Promise<void> {
  await db.appState.put({ key, value });
}

export async function deleteAppState(key: string): Promise<void> {
  await db.appState.delete(key);
}

export async function pruneOldEvents(maxCount = 2000): Promise<void> {
  const count = await db.events.count();
  if (count <= maxCount) return;
  const oldest = await db.events
    .orderBy('created_at')
    .limit(count - maxCount)
    .primaryKeys();
  await db.events.bulkDelete(oldest);
}
