/**
 * Browser-only helpers that are safe to call while pages are prerendered at build time.
 *
 * During prerendering the app runs in Node.js, where `window`, `localStorage` and
 * `sessionStorage` do not exist. These wrappers read nothing and write nothing there, and in the
 * browser they also survive storage being blocked (private mode, disabled site data).
 */

export const IS_BROWSER = typeof window !== 'undefined' && typeof document !== 'undefined';

export interface SafeStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

function safeStorage(get: () => Storage): SafeStorage {
  return {
    getItem(key) {
      if (!IS_BROWSER) {
        return null;
      }
      try {
        return get().getItem(key);
      } catch {
        return null;
      }
    },
    setItem(key, value) {
      if (!IS_BROWSER) {
        return;
      }
      try {
        get().setItem(key, value);
      } catch {
        // Storage full or blocked: the app keeps working without remembering this value.
      }
    },
    removeItem(key) {
      if (!IS_BROWSER) {
        return;
      }
      try {
        get().removeItem(key);
      } catch {
        // Ignore blocked storage.
      }
    },
  };
}

/** localStorage (kept across visits). */
export const browserLocal = safeStorage(() => localStorage);
/** sessionStorage (this tab only). */
export const browserSession = safeStorage(() => sessionStorage);
