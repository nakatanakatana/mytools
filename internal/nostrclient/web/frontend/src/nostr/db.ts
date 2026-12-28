import type { Event } from 'nostr-tools/pure';
import type { ProxyInfo } from './content';

export interface ProfileMetadata {
  name?: string;
  display_name?: string;
  about?: string;
  picture?: string;
  banner?: string;
  nip05?: string;
  lud16?: string;
  website?: string;
  proxy?: ProxyInfo;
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

const DB_NAME = 'nostr-client-db';
// Dexie stores version(1) as IndexedDB version 10; keep 10 for seamless migration.
const DB_VERSION = 10;

let dbPromise: Promise<IDBDatabase> | null = null;

function openDB(): Promise<IDBDatabase> {
  if (dbPromise) return dbPromise;
  dbPromise = new Promise<IDBDatabase>((resolve, reject) => {
    if (typeof indexedDB === 'undefined') {
      reject(new Error('IndexedDB is not available'));
      return;
    }
    const req = indexedDB.open(DB_NAME, DB_VERSION);
    req.onupgradeneeded = () => {
      const database = req.result;
      if (!database.objectStoreNames.contains('events')) {
        const s = database.createObjectStore('events', { keyPath: 'id' });
        s.createIndex('pubkey', 'pubkey', { unique: false });
        s.createIndex('kind', 'kind', { unique: false });
        s.createIndex('created_at', 'created_at', { unique: false });
      }
      if (!database.objectStoreNames.contains('profiles')) {
        const s = database.createObjectStore('profiles', { keyPath: 'pubkey' });
        s.createIndex('updated_at', 'updated_at', { unique: false });
      }
      if (!database.objectStoreNames.contains('relayLists')) {
        const s = database.createObjectStore('relayLists', { keyPath: 'pubkey' });
        s.createIndex('updated_at', 'updated_at', { unique: false });
      }
      if (!database.objectStoreNames.contains('blossomLists')) {
        const s = database.createObjectStore('blossomLists', { keyPath: 'pubkey' });
        s.createIndex('updated_at', 'updated_at', { unique: false });
      }
      if (!database.objectStoreNames.contains('appState')) {
        database.createObjectStore('appState', { keyPath: 'key' });
      }
    };
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => {
      dbPromise = null;
      reject(req.error ?? new Error('Failed to open IndexedDB'));
    };
  });
  return dbPromise;
}

function reqToPromise<T>(req: IDBRequest<T>): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error ?? new Error('IndexedDB request failed'));
  });
}

function txDone(tx: IDBTransaction): Promise<void> {
  return new Promise<void>((resolve, reject) => {
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error ?? new Error('IndexedDB transaction failed'));
    tx.onabort = () => reject(tx.error ?? new Error('IndexedDB transaction aborted'));
  });
}

interface TableHelper<T, K extends IDBValidKey> {
  get(key: K): Promise<T | undefined>;
  put(item: T): Promise<void>;
  bulkPut(items: T[]): Promise<void>;
  delete(key: K): Promise<void>;
  bulkDelete(keys: K[]): Promise<void>;
  toArray(): Promise<T[]>;
  count(): Promise<number>;
}

function createTable<T, K extends IDBValidKey>(storeName: string): TableHelper<T, K> {
  return {
    async get(key: K): Promise<T | undefined> {
      const database = await openDB();
      const tx = database.transaction(storeName, 'readonly');
      return reqToPromise<T | undefined>(tx.objectStore(storeName).get(key));
    },
    async put(item: T): Promise<void> {
      const database = await openDB();
      const tx = database.transaction(storeName, 'readwrite');
      tx.objectStore(storeName).put(item);
      await txDone(tx);
    },
    async bulkPut(items: T[]): Promise<void> {
      if (items.length === 0) return;
      const database = await openDB();
      const tx = database.transaction(storeName, 'readwrite');
      const store = tx.objectStore(storeName);
      for (const item of items) store.put(item);
      await txDone(tx);
    },
    async delete(key: K): Promise<void> {
      const database = await openDB();
      const tx = database.transaction(storeName, 'readwrite');
      tx.objectStore(storeName).delete(key);
      await txDone(tx);
    },
    async bulkDelete(keys: K[]): Promise<void> {
      if (keys.length === 0) return;
      const database = await openDB();
      const tx = database.transaction(storeName, 'readwrite');
      const store = tx.objectStore(storeName);
      for (const key of keys) store.delete(key);
      await txDone(tx);
    },
    async toArray(): Promise<T[]> {
      const database = await openDB();
      const tx = database.transaction(storeName, 'readonly');
      return reqToPromise<T[]>(tx.objectStore(storeName).getAll());
    },
    async count(): Promise<number> {
      const database = await openDB();
      const tx = database.transaction(storeName, 'readonly');
      return reqToPromise<number>(tx.objectStore(storeName).count());
    },
  };
}

export const db = {
  events: createTable<Event, string>('events'),
  profiles: createTable<StoredProfile, string>('profiles'),
  relayLists: createTable<StoredRelayList, string>('relayLists'),
  blossomLists: createTable<StoredBlossomList, string>('blossomLists'),
  appState: createTable<StoredAppState, string>('appState'),
};

export async function getRecentEvents(limit: number): Promise<Event[]> {
  const database = await openDB();
  return new Promise<Event[]>((resolve, reject) => {
    const tx = database.transaction('events', 'readonly');
    const index = tx.objectStore('events').index('created_at');
    const results: Event[] = [];
    const req = index.openCursor(null, 'prev');
    req.onsuccess = () => {
      const cursor = req.result;
      if (!cursor || results.length >= limit) {
        resolve(results);
        return;
      }
      results.push(cursor.value as Event);
      cursor.continue();
    };
    req.onerror = () => reject(req.error ?? new Error('Cursor failed'));
  });
}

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
  const toDelete = count - maxCount;
  const database = await openDB();
  const oldestKeys = await new Promise<string[]>((resolve, reject) => {
    const tx = database.transaction('events', 'readonly');
    const index = tx.objectStore('events').index('created_at');
    const keys: string[] = [];
    const req = index.openKeyCursor(null, 'next');
    req.onsuccess = () => {
      const cursor = req.result;
      if (!cursor || keys.length >= toDelete) {
        resolve(keys);
        return;
      }
      keys.push(String(cursor.primaryKey));
      cursor.continue();
    };
    req.onerror = () => reject(req.error ?? new Error('Key cursor failed'));
  });
  await db.events.bulkDelete(oldestKeys);
}
