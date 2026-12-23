import { useId, useLayoutEffect, useRef, useSyncExternalStore, type CSSProperties } from "react";

type Layer = { id: string; height: number };

let layers: readonly Layer[] = [];
const listeners = new Set<() => void>();

function set(next: readonly Layer[]) {
  layers = next;
  for (const l of listeners) l();
}

function subscribe(l: () => void) {
  listeners.add(l);
  return () => void listeners.delete(l);
}

export const peek = 44;
export const drop = 12;
export const scale = 0.94;

export function behindOffsetY(frontHeight: number) {
  return -((1 - scale) * frontHeight) / 2 + drop - peek;
}

/**
 * Stacks the open dialogs in the order they opened, whatever the React tree:
 * "Confirm it's you" is mounted by the shell, not inside the dialog whose
 * request it answers, so Base UI's own nesting never sees the two as a pair.
 */
export function useDialogLayer(open: boolean, popup: HTMLElement | null) {
  const id = useId();

  useLayoutEffect(() => {
    if (!open) return;
    set([...layers, { id, height: 0 }]);
    return () => set(layers.filter((l) => l.id !== id));
  }, [open, id]);

  useLayoutEffect(() => {
    const content = popup?.firstElementChild;
    if (!open || !popup || !(content instanceof HTMLElement)) return;
    const measure = () => {
      const height = naturalHeight(popup, content);
      if (layers.some((l) => l.id === id && l.height !== height)) set(layers.map((l) => (l.id === id ? { ...l, height } : l)));
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(content);
    return () => observer.disconnect();
  }, [open, popup, id]);

  const all = useSyncExternalStore(subscribe, () => layers);
  const i = all.findIndex((l) => l.id === id);
  const self = all[i];
  const front = all[i + 1];
  const behind = !!self?.height && !!front?.height;

  let style: CSSProperties | undefined;
  if (behind) {
    style = {
      translate: `-50% calc(-50% + ${behindOffsetY(front.height)}px)`,
      scale: `${scale}`,
      height: front.height,
    };
  } else if (i > 0) {
    style = { translate: `-50% calc(-50% + ${drop}px)` };
  }

  const heldWhileClosing = useRef({ stacked: false, behind, style });
  if (open) heldWhileClosing.current = { stacked: i > 0, behind, style };

  useShrink(popup, heldWhileClosing.current.behind, self?.height, front?.height);
  return heldWhileClosing.current;
}

function naturalHeight(popup: HTMLElement, content: HTMLElement) {
  const border = popup.offsetHeight - popup.clientHeight;
  return content.offsetHeight + border;
}

// CSS can't transition a height from or to auto (interpolate-size is Chromium's alone), so the shrink
// behind the front one and the growth back are animated from the measured heights, and started again
// from where they are when either dialog changes height on the way, as the form behind does on Cancel.
function useShrink(popup: HTMLElement | null, behind: boolean, height = 0, frontHeight = 0) {
  const last = useRef<{ behind: boolean; frontHeight: number; to: number; animation?: Animation }>({ behind, frontHeight, to: 0 });
  useLayoutEffect(() => {
    const before = last.current;
    const to = behind ? frontHeight : height;
    const running = before.animation?.playState === "running";
    last.current = { behind, frontHeight: behind ? frontHeight : before.frontHeight, to, animation: before.animation };
    if (!popup || !height || !to) return;
    if (behind === before.behind && !(running && to !== before.to)) return;
    const from = running ? parseFloat(getComputedStyle(popup).height) : behind ? height : before.frontHeight;
    before.animation?.cancel();
    if (!from || matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    last.current.animation = popup.animate({ height: [`${from}px`, `${to}px`] }, { duration: 200, easing: "cubic-bezier(0, 0, 0.2, 1)" });
  }, [popup, behind, height, frontHeight]);
}
