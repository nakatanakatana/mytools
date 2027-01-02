import { generateSecretKey, getPublicKey } from 'nostr-tools/pure';
import * as nip04 from 'nostr-tools/nip04';
import * as nip44 from 'nostr-tools/nip44';
import { describe, expect, it } from 'vitest';
import { decryptNip46Payload, isValidConnectResponse } from './nip46';

describe('NIP-46 handshake helpers', () => {
  it('requires exact expectedSecret match in result or connect method responses', () => {
    expect(isValidConnectResponse({ id: '1', result: 'mysecret' }, 'mysecret')).toBe(true);
    expect(
      isValidConnectResponse({ id: '1', method: 'connect', params: ['pk', 'mysecret'] }, 'mysecret'),
    ).toBe(true);
    expect(isValidConnectResponse({ id: '1', result: 'ack' }, 'mysecret')).toBe(false);
    expect(
      isValidConnectResponse({ id: '1', method: 'connect', params: ['pk'] }, 'mysecret'),
    ).toBe(false);
    expect(
      isValidConnectResponse({ id: '1', method: 'connect', params: ['pk', ''] }, 'mysecret'),
    ).toBe(false);
    expect(isValidConnectResponse({ id: '1', result: 'mysecret' }, '')).toBe(false);
    expect(isValidConnectResponse({ id: '1', result: 'wrong' }, 'mysecret')).toBe(false);
    expect(isValidConnectResponse(null, 'mysecret')).toBe(false);
  });

  it('decrypts both NIP-44 and NIP-04 payloads', async () => {
    const clientSk = generateSecretKey();
    const clientPk = getPublicKey(clientSk);
    const bunkerSk = generateSecretKey();
    const bunkerPk = getPublicKey(bunkerSk);

    const payload = JSON.stringify({ id: '1', result: 'secret123' });

    const convKey = nip44.v2.utils.getConversationKey(bunkerSk, clientPk);
    const enc44 = nip44.v2.encrypt(payload, convKey);
    expect(await decryptNip46Payload(clientSk, bunkerPk, enc44)).toBe(payload);

    const enc04 = await nip04.encrypt(bunkerSk, clientPk, payload);
    expect(await decryptNip46Payload(clientSk, bunkerPk, enc04)).toBe(payload);
  });
});
