const shortFormatter = new Intl.DateTimeFormat(undefined, {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
  timeZoneName: 'short',
});

const fullFormatter = new Intl.DateTimeFormat(undefined, {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hour12: false,
  timeZoneName: 'short',
});

export function formatLocalTime(iso: string | undefined | null, style: 'short' | 'full' = 'full'): string {
  if (!iso) return '-';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  try {
    return (style === 'short' ? shortFormatter : fullFormatter).format(d);
  } catch {
    return iso;
  }
}

export function isRunActive(status: string | undefined): boolean {
  return (
    status === 'queued' ||
    status === 'running' ||
    status === 'waiting_input' ||
    status === 'waiting_approval'
  );
}

const COMPLETED_STATUSES = new Set(['completed', 'resolved', 'cancelled']);

export function isRunCompleted(status: string | undefined): boolean {
  return COMPLETED_STATUSES.has((status ?? '').toLowerCase());
}
