import { useLayoutEffect, useRef, useState } from "react";

/**
 * useScrollRow keeps a row that scrolls sideways (Tabs, SectionNav on a
 * narrow window) honest: it scrolls the current item, `[aria-current]`,
 * into view when the row first hides it, and gives the mask that fades the edges the
 * row can still scroll towards. `key` is what changes the current item.
 */
export function useScrollRow<T extends HTMLElement>(key: unknown) {
  const ref = useRef<T>(null);
  const [edges, setEdges] = useState({ start: false, end: false });

  useLayoutEffect(() => {
    const row = ref.current;
    if (!row) return;
    // From the start each time, so running twice lands in the same place.
    row.style.paddingInlineEnd = "";
    row.scrollLeft = 0;
    const current = row.querySelector<HTMLElement>('[aria-current="page"]');
    if (current && row.scrollWidth > row.clientWidth) {
      // Only when it isn't fully in view, and then just past the nearest
      // edge, so the row starts at its start whenever it can.
      const inset = 16;
      const sliver = 40;
      const left = current.getBoundingClientRect().left - row.getBoundingClientRect().left;
      const right = left + current.offsetWidth;
      if (left < 0) row.scrollLeft += left - inset;
      else if (right > row.clientWidth) {
        // Past the end: scroll just far enough, then on past any item that
        // would be left as a sliver under the fade, so none shows as a stray glyph.
        const max = row.scrollWidth - row.clientWidth;
        let target = Math.min(row.scrollLeft + right - row.clientWidth + inset, max);
        const list = row.children.length === 1 ? row.firstElementChild! : row;
        const origin = row.getBoundingClientRect().left - row.scrollLeft;
        for (const item of Array.from(list.children)) {
          const { left: start, right: stop } = item.getBoundingClientRect();
          const [from, end] = [start - origin, stop - origin];
          // Less than half of it, or under the fade: not enough to read.
          if (from < target && end > target && end - target < Math.max(sliver, (end - from) / 2)) target = end;
        }
        // At the very end there may be no room to scroll a sliver away: make it.
        const short = target - max;
        if (short > 0) row.style.paddingInlineEnd = `${parseFloat(getComputedStyle(row).paddingRight) + short}px`;
        row.scrollLeft = target;
      }
    }
  }, [key]);

  useLayoutEffect(() => {
    const row = ref.current;
    if (!row) return;
    function measure() {
      if (!row) return;
      const max = row.scrollWidth - row.clientWidth;
      setEdges({ start: row.scrollLeft > 1, end: row.scrollLeft < max - 1 });
    }
    measure();
    row.addEventListener("scroll", measure, { passive: true });
    const resized = new ResizeObserver(measure);
    resized.observe(row);
    return () => {
      row.removeEventListener("scroll", measure);
      resized.disconnect();
    };
  }, []);

  const fade = 32;
  const mask =
    edges.start || edges.end
      ? `linear-gradient(to right, ${edges.start ? `transparent, black ${fade}px` : "black"}, ${edges.end ? `black calc(100% - ${fade}px), transparent` : "black"})`
      : undefined;
  return { ref, style: mask ? { maskImage: mask, WebkitMaskImage: mask } : undefined };
}
