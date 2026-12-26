import { createSignal } from 'solid-js';

export type ThemeMode = 'system' | 'light' | 'dark';

const STORAGE_KEY = 'nostr_client_theme';

function loadInitialMode(): ThemeMode {
  if (typeof localStorage === 'undefined') return 'system';
  const saved = localStorage.getItem(STORAGE_KEY);
  if (saved === 'light' || saved === 'dark' || saved === 'system') return saved;
  return 'system';
}

const [themeMode, setThemeModeSignal] = createSignal<ThemeMode>(loadInitialMode());

export function applyTheme(mode: ThemeMode): void {
  if (typeof window === 'undefined' || typeof document === 'undefined') return;
  const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
  const isDark = mode === 'dark' || (mode === 'system' && prefersDark);
  document.documentElement.classList.toggle('dark', isDark);

  const themeMeta = document.querySelector('meta[name="theme-color"]');
  if (themeMeta) {
    themeMeta.setAttribute('content', isDark ? '#000000' : '#ffffff');
  }
}

export function setThemeMode(mode: ThemeMode): void {
  setThemeModeSignal(mode);
  if (typeof localStorage !== 'undefined') {
    localStorage.setItem(STORAGE_KEY, mode);
  }
  applyTheme(mode);
}

let initialized = false;
export function initTheme(): void {
  if (initialized || typeof window === 'undefined') return;
  initialized = true;
  applyTheme(themeMode());
  const mq = window.matchMedia('(prefers-color-scheme: dark)');
  mq.addEventListener('change', () => {
    if (themeMode() === 'system') {
      applyTheme('system');
    }
  });
}

export { themeMode };
