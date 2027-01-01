// The looks Bastion can wear. The colours live in style.css under
// [data-theme], [data-skin] and [data-accent].
export type Base = 'dark' | 'light';
export type Look = {
  mode: 'auto' | Base; // auto: follow the system
  dark: string; // the skin used when it is dark…
  light: string; // …and when it is light
  accent: string; // '' keeps the skin's own
};

// like: the accent that looks the same as the skin's own, so it is not offered twice.
export const SKINS: { id: string; base: Base; name: string; like?: string }[] = [
  { id: 'obsidian', base: 'dark', name: 'Обсидиан', like: 'teal' },
  { id: 'graphite', base: 'dark', name: 'Графит' },
  { id: 'pine', base: 'dark', name: 'Хвоя', like: 'lime' },
  { id: 'plum', base: 'dark', name: 'Слива', like: 'pink' },
  { id: 'day', base: 'light', name: 'День', like: 'teal' },
  { id: 'paper', base: 'light', name: 'Бумага' },
  { id: 'frost', base: 'light', name: 'Иней', like: 'blue' },
  { id: 'sage', base: 'light', name: 'Шалфей' },
];

export const ACCENTS: { id: string; name: string }[] = [
  { id: '', name: 'Цвет темы' },
  { id: 'teal', name: 'Бирюзовый' },
  { id: 'blue', name: 'Синий' },
  { id: 'lime', name: 'Лайм' },
  { id: 'copper', name: 'Медный' },
  { id: 'pink', name: 'Розовый' },
];

const KEY = 'bastion.look';
const OLD_KEY = 'bastion.theme'; // 'dark' | 'light', before there were skins

export function readLook(): { look: Look; chosen: boolean } {
  const look: Look = { mode: 'dark', dark: 'obsidian', light: 'day', accent: '' };
  let chosen = false;
  try {
    const old = localStorage.getItem(OLD_KEY);
    if (old === 'dark' || old === 'light') {
      look.mode = old;
      chosen = true;
    }
    const v = JSON.parse(localStorage.getItem(KEY) ?? 'null');
    if (v && typeof v === 'object') {
      chosen = true;
      if (['auto', 'dark', 'light'].includes(v.mode)) look.mode = v.mode;
      for (const base of ['dark', 'light'] as const) if (SKINS.some((s) => s.id === v[base] && s.base === base)) look[base] = v[base];
      if (ACCENTS.some((a) => a.id === v.accent)) look.accent = v.accent;
    }
  } catch {
    /* no storage, or not ours */
  }
  return { look, chosen };
}

export function writeLook(look: Look) {
  try {
    localStorage.setItem(KEY, JSON.stringify(look));
  } catch {
    /* no storage */
  }
}
