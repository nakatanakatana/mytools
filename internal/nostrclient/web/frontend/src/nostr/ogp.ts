export interface OgpMetadata {
  url: string;
  title?: string;
  description?: string;
  image?: string;
  siteName?: string;
}

const cache = new Map<string, OgpMetadata | null>();
const inflight = new Map<string, Promise<OgpMetadata | null>>();

export function getCachedOgp(url: string): OgpMetadata | null | undefined {
  return cache.get(url);
}

export async function fetchOgp(url: string): Promise<OgpMetadata | null> {
  if (cache.has(url)) {
    return cache.get(url) ?? null;
  }
  const existing = inflight.get(url);
  if (existing) return existing;

  const promise = (async (): Promise<OgpMetadata | null> => {
    try {
      const res = await fetch(`/api/ogp?v=2&url=${encodeURIComponent(url)}`);
      if (!res.ok) {
        cache.set(url, null);
        return null;
      }
      const data = (await res.json()) as OgpMetadata;
      if (!data.title && !data.description && !data.image) {
        cache.set(url, null);
        return null;
      }
      cache.set(url, data);
      return data;
    } catch {
      cache.set(url, null);
      return null;
    } finally {
      inflight.delete(url);
    }
  })();

  inflight.set(url, promise);
  return promise;
}
