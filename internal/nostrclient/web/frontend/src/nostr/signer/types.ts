import type { EventTemplate, VerifiedEvent } from 'nostr-tools';

export interface NostrSigner {
  readonly method: 'nip46' | 'readonly';
  getPublicKey(): Promise<string>;
  signEvent(template: EventTemplate): Promise<VerifiedEvent>;
  nip44?: {
    encrypt(pubkey: string, plaintext: string): Promise<string>;
    decrypt(pubkey: string, ciphertext: string): Promise<string>;
  };
  nip04?: {
    encrypt(pubkey: string, plaintext: string): Promise<string>;
    decrypt(pubkey: string, ciphertext: string): Promise<string>;
  };
  reconnect?(): Promise<void>;
  close?(): Promise<void>;
}

export interface Nip46Session {
  clientSecretKeyHex: string;
  remotePubkey: string;
  relays: string[];
  secret?: string;
  userPubkey: string;
}

export const DEFAULT_NIP46_PERMS = [
  'sign_event:1',
  'sign_event:5',
  'sign_event:6',
  'sign_event:7',
  'sign_event:10000',
  'sign_event:10002',
  'sign_event:22242',
  'sign_event:24242',
  'sign_event:27235',
  'nip04_encrypt',
  'nip04_decrypt',
  'nip44_encrypt',
  'nip44_decrypt',
];
