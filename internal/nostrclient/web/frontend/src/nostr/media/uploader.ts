import { t } from '../../stores/i18n';
import type { NostrSigner } from '../signer/types';
import type { ProcessedImage } from './processor';

export type UploadProvider = 'blossom' | 'nip96';

export interface UploadConfig {
  provider: UploadProvider;
  blossomServer: string;
  nip96Endpoint: string;
}

export interface UploadResult {
  url: string;
  sha256: string;
  mimeType: string;
  width: number;
  height: number;
  size: number;
}

function base64EncodeUtf8(str: string): string {
  const bytes = new TextEncoder().encode(str);
  let binary = '';
  for (const b of bytes) binary += String.fromCharCode(b);
  return btoa(binary);
}

/**
 * Uploads an image to a Blossom (BUD-02) server with a NIP-46 signed kind:24242 auth event.
 */
export async function uploadToBlossom(
  serverUrl: string,
  img: ProcessedImage,
  signer: NostrSigner,
): Promise<UploadResult> {
  const base = serverUrl.replace(/\/+$/, '');
  const now = Math.floor(Date.now() / 1000);
  const authEvent = await signer.signEvent({
    kind: 24242,
    created_at: now,
    content: 'Upload image',
    tags: [
      ['t', 'upload'],
      ['x', img.sha256],
      ['expiration', String(now + 300)],
    ],
  });

  const authHeader = `Nostr ${base64EncodeUtf8(JSON.stringify(authEvent))}`;
  const res = await fetch(`${base}/upload`, {
    method: 'PUT',
    headers: {
      Authorization: authHeader,
      'Content-Type': img.mimeType,
    },
    body: img.blob,
  });

  if (!res.ok) {
    const text = await res.text().catch(() => '');
    throw new Error(
      t('media.blossomUploadFailed', { status: res.status, detail: text || res.statusText }),
    );
  }

  const data = (await res.json()) as { url?: string };
  if (!data.url) {
    throw new Error(t('media.blossomNoUrl'));
  }

  return {
    url: data.url,
    sha256: img.sha256,
    mimeType: img.mimeType,
    width: img.width,
    height: img.height,
    size: img.size,
  };
}

/**
 * Uploads an image to a NIP-96 server with a NIP-98 (kind:27235) HTTP auth event.
 */
export async function uploadToNip96(
  endpointUrl: string,
  img: ProcessedImage,
  signer: NostrSigner,
): Promise<UploadResult> {
  const now = Math.floor(Date.now() / 1000);
  const authEvent = await signer.signEvent({
    kind: 27235,
    created_at: now,
    content: '',
    tags: [
      ['u', endpointUrl],
      ['method', 'POST'],
    ],
  });

  const authHeader = `Nostr ${base64EncodeUtf8(JSON.stringify(authEvent))}`;
  const form = new FormData();
  form.append('file', img.blob, img.filename);
  form.append('content_type', img.mimeType);

  const res = await fetch(endpointUrl, {
    method: 'POST',
    headers: {
      Authorization: authHeader,
    },
    body: form,
  });

  if (!res.ok) {
    const text = await res.text().catch(() => '');
    throw new Error(
      t('media.nip96UploadFailed', { status: res.status, detail: text || res.statusText }),
    );
  }

  const json = (await res.json()) as {
    status?: string;
    message?: string;
    nip94_event?: { tags?: string[][] };
  };

  const urlTag = json.nip94_event?.tags?.find((t) => t[0] === 'url');
  const url = urlTag?.[1];
  if (!url) {
    throw new Error(json.message || t('media.nip96NoUrl'));
  }

  return {
    url,
    sha256: img.sha256,
    mimeType: img.mimeType,
    width: img.width,
    height: img.height,
    size: img.size,
  };
}

export async function uploadImage(
  config: UploadConfig,
  img: ProcessedImage,
  signer: NostrSigner,
): Promise<UploadResult> {
  if (config.provider === 'nip96') {
    return uploadToNip96(config.nip96Endpoint, img, signer);
  }
  return uploadToBlossom(config.blossomServer, img, signer);
}
