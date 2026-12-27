import { bytesToHex } from 'nostr-tools/utils';

import { t } from '../../stores/i18n';

export interface ProcessedImage {
  blob: Blob;
  mimeType: string;
  width: number;
  height: number;
  sha256: string;
  size: number;
  filename: string;
}

/**
 * Strips EXIF metadata, resizes if larger than maxDimension, and computes
 * SHA-256 + dimensions for NIP-92 imeta tags.
 */
export async function processImageForUpload(
  file: File,
  maxDimension = 2048,
  quality = 0.86,
): Promise<ProcessedImage> {
  const bitmap = await createImageBitmap(file);
  try {
    let targetW = bitmap.width;
    let targetH = bitmap.height;

    if (targetW > maxDimension || targetH > maxDimension) {
      const ratio = Math.min(maxDimension / targetW, maxDimension / targetH);
      targetW = Math.max(1, Math.round(targetW * ratio));
      targetH = Math.max(1, Math.round(targetH * ratio));
    }

    const canvas = document.createElement('canvas');
    canvas.width = targetW;
    canvas.height = targetH;
    const ctx = canvas.getContext('2d');
    if (!ctx) {
      throw new Error(t('media.canvasError'));
    }
    ctx.drawImage(bitmap, 0, 0, targetW, targetH);

    const mimeType = file.type === 'image/png' ? 'image/png' : 'image/webp';
    const blob = await new Promise<Blob>((resolve, reject) => {
      canvas.toBlob(
        (b) => (b ? resolve(b) : reject(new Error(t('media.convertFailed')))),
        mimeType,
        mimeType === 'image/png' ? undefined : quality,
      );
    });

    const buf = await blob.arrayBuffer();
    const digest = await crypto.subtle.digest('SHA-256', buf);
    const sha256 = bytesToHex(new Uint8Array(digest));
    const ext = mimeType === 'image/png' ? 'png' : 'webp';

    return {
      blob,
      mimeType,
      width: targetW,
      height: targetH,
      sha256,
      size: blob.size,
      filename: `upload-${sha256.slice(0, 12)}.${ext}`,
    };
  } finally {
    bitmap.close();
  }
}

export function buildImetaTag(url: string, img: ProcessedImage): string[] {
  return [
    'imeta',
    `url ${url}`,
    `m ${img.mimeType}`,
    `x ${img.sha256}`,
    `size ${img.size}`,
    `dim ${img.width}x${img.height}`,
  ];
}
