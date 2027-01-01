// Shared movement. Everything here animates only transform and opacity, which
// the GPU moves without laying the page out again: smooth in WebView2 and in
// WebKit, even while a screen is still being built.
import { motion } from './platform';

const EASE = 'cubic-bezier(0.2, 0.8, 0.2, 1)';

/**
 * Lets an element fade away after Svelte has removed it. The node itself is put
 * back for a moment, inert, so no component has to stay alive for it.
 */
export function ghost(node: HTMLElement, panel?: string) {
  return {
    destroy() {
      const ms = motion(150);
      const scrolled = [...node.querySelectorAll<HTMLElement>('*')].filter((e) => e.scrollTop > 0).map((e) => [e, e.scrollTop] as const);
      queueMicrotask(() => {
        node.remove();
        if (!ms || !node.animate) return;
        node.inert = true;
        node.style.pointerEvents = 'none';
        document.body.append(node);
        for (const [e, top] of scrolled) e.scrollTop = top;
        const opts = { duration: ms, easing: 'ease-in', fill: 'forwards' } as const;
        const inner = panel ? node.querySelector<HTMLElement>(panel) : null;
        inner?.animate({ transform: ['none', 'translateY(6px) scale(0.98)'] }, opts);
        const a = node.animate({ opacity: [1, 0] }, opts);
        a.onfinish = a.oncancel = () => node.remove();
      });
    },
  };
}

/**
 * Moves an overlay to the end of the page. Inside a screen that is sliding in,
 * "fixed" would mean fixed to that screen and not to the window.
 * The element needs a parent of its own: Svelte removes that parent.
 */
export function overlay(node: HTMLElement, panel?: string) {
  document.body.append(node);
  // Moving a field takes the focus from it.
  queueMicrotask(() => node.querySelector<HTMLElement>('[autofocus]')?.focus({ preventScroll: true }));
  return ghost(node, panel);
}

/** Distance of an element from `box`, through positioned elements between them. */
function offset(el: HTMLElement, box: HTMLElement, side: 'offsetLeft' | 'offsetTop'): number {
  let n = 0;
  for (let e: HTMLElement | null = el; e && e !== box; e = e.offsetParent as HTMLElement | null) n += e[side];
  return n;
}

/**
 * A highlight that glides to the active item of a row or list. The item that
 * counts is the one with class "active"; `kind` says how the highlight looks.
 */
export function glide(box: HTMLElement, kind: 'line' | 'pill' | 'row' = 'pill') {
  const ink = document.createElement('span');
  ink.className = `ink ink-${kind}`;
  ink.setAttribute('aria-hidden', 'true');
  box.classList.add('has-ink');
  box.append(ink);
  let current: Element | null = null;
  let at = '';

  function place(move: boolean) {
    const to = box.querySelector<HTMLElement>('.active');
    const from = current && ink.getBoundingClientRect(); // where it is now, also halfway
    current = to;
    ink.hidden = !to;
    if (!to) return;
    // Layout sizes, not what is on screen now: the box itself may be sliding in.
    const css = `left:${offset(to, box, 'offsetLeft')}px;top:${offset(to, box, 'offsetTop')}px;width:${to.offsetWidth}px;height:${to.offsetHeight}px`;
    if (css === at) return; // nothing moved: let a running glide finish
    at = css;
    ink.getAnimations().forEach((a) => a.cancel());
    ink.style.cssText = css;
    const r = ink.getBoundingClientRect();
    const ms = motion(260);
    if (!move || !from || !from.width || !r.width || !ms) return;
    ink.animate(
      { transform: [`translate(${from.left - r.left}px, ${from.top - r.top}px) scale(${from.width / r.width}, ${from.height / r.height})`, 'none'] },
      { duration: ms, easing: EASE },
    );
  }

  const seen = new MutationObserver((list) => {
    if (box.querySelector('.active') !== current) place(true);
    if (list.some((m) => m.type === 'childList')) watch();
  });
  // Items change width when a font arrives, a counter appears or the window is resized.
  const sizes = new ResizeObserver(() => place(false));
  function watch() {
    sizes.disconnect();
    sizes.observe(box);
    for (const e of box.children) if (e !== ink) sizes.observe(e);
  }
  seen.observe(box, { subtree: true, childList: true, attributes: true, attributeFilter: ['class'] });
  watch();
  place(false);
  return {
    destroy() {
      seen.disconnect();
      sizes.disconnect();
      ink.remove();
    },
  };
}

/** Changes the look of the whole window as one soft cross-fade, where the engine can. */
export function crossfade(change: () => void) {
  const doc = document as Document & { startViewTransition?: (f: () => void) => { ready: Promise<void>; finished: Promise<void> } };
  if (!doc.startViewTransition || document.hidden || !motion(1)) return change();
  const t = doc.startViewTransition(change);
  // Skipped (another one began, the window was hidden): the change is made anyway.
  t.ready.catch(() => {});
  t.finished.catch(() => {});
}
