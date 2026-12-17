// What OS the app runs on, for shortcut labels and OS-specific wording.
// WebKit (macOS) and WebView2 (Windows) both report it in the user agent.
const ua = `${navigator.userAgent} ${(navigator as { platform?: string }).platform ?? ''}`;

export const os: 'mac' | 'windows' | 'linux' = /Mac|iPhone|iPad/i.test(ua) ? 'mac' : /Win/i.test(ua) ? 'windows' : 'linux';
export const isMac = os === 'mac';

/** Modifier for shortcuts: "⌘" on macOS, "Ctrl+" elsewhere. Use as `${mod}K`. */
export const mod = isMac ? '⌘' : 'Ctrl+';

/** "из Finder" / "из Проводника" */
export const fromFileManager = isMac ? 'из Finder' : os === 'windows' ? 'из Проводника' : 'из файлового менеджера';

/** Where remembered passwords live, prepositional / genitive case. */
export const keychainIn = isMac ? 'в связке ключей macOS' : os === 'windows' ? 'в диспетчере учётных данных Windows' : 'в системном хранилище паролей';
export const keychainFrom = isMac ? 'из связки ключей macOS' : os === 'windows' ? 'из диспетчера учётных данных Windows' : 'из системного хранилища паролей';

const calm = window.matchMedia('(prefers-reduced-motion: reduce)');
/** Duration for a scripted animation: 0 when the system asks for no motion. */
export const motion = (ms: number) => (calm.matches ? 0 : ms);

/** Primary modifier pressed: ⌘ on macOS, Ctrl elsewhere (Ctrl on a Mac is accepted too). */
export function modKey(e: KeyboardEvent | MouseEvent): boolean {
  return e.metaKey || e.ctrlKey;
}
