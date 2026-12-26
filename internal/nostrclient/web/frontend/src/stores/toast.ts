import { createSignal } from 'solid-js';

export interface ToastItem {
  id: number;
  message: string;
  tone: 'info' | 'success' | 'error';
  actionLabel?: string;
  actionUrl?: string;
}

const [toasts, setToasts] = createSignal<ToastItem[]>([]);
let nextId = 1;

export function showToast(
  message: string,
  tone: ToastItem['tone'] = 'info',
  opts?: { durationMs?: number; actionLabel?: string; actionUrl?: string },
): void {
  const id = nextId++;
  setToasts((prev) => [...prev, { id, message, tone, ...opts }]);
  const duration = opts?.durationMs ?? (tone === 'error' ? 5000 : 3000);
  if (duration > 0) {
    setTimeout(() => dismissToast(id), duration);
  }
}

export function dismissToast(id: number): void {
  setToasts((prev) => prev.filter((t) => t.id !== id));
}

export { toasts };
