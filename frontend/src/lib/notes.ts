export type NoteLine = { item: boolean; parts: { text: string; bold: boolean }[] };

/**
 * What is new, from the text of a release on GitHub: paragraphs, list items and
 * bold words; links keep only their text. Everything from the "Установка"
 * paragraph on is about downloading by hand and is left out.
 */
export function noteLines(md: string): NoteLine[] {
  const out: NoteLine[] = [];
  for (const raw of (md ?? '').split(/\r?\n/)) {
    let s = raw.trim();
    if (/^(#+\s*|\*\*)?Установка/.test(s)) break;
    if (!s) continue;
    const heading = /^#+\s/.test(s);
    const item = /^[-*]\s/.test(s);
    s = s
      .replace(/^(#+|[-*])\s+/, '')
      .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
      .replace(/`([^`]*)`/g, '$1');
    const parts = s
      .split('**')
      .map((text, i) => ({ text, bold: heading || i % 2 === 1 }))
      .filter((p) => p.text);
    if (parts.length) out.push({ item, parts });
  }
  return out;
}
