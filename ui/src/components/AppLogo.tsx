import type { CSSProperties } from "react";
import { logos, serviceLogos } from "./appLogos";
import { cx } from "./cx";

const sizes = {
  xs: { tile: "size-5 rounded", glyph: "size-3", letters: "text-xs" },
  sm: { tile: "size-8 rounded-md shadow-e1", glyph: "size-[18px]", letters: "text-ui" },
  lg: { tile: "size-10 rounded-lg shadow-e1", glyph: "size-[22px]", letters: "text-sm" },
  // Its corners keep the deploykit tile's 64:12 proportion.
  wall: { tile: "size-18 rounded-[13.5px] shadow-e1 xl:size-22 xl:rounded-[16.5px]", glyph: "size-9 xl:size-11", letters: "text-lg" },
};

/**
 * template names the catalog app when the display name differs ("Stats" is a
 * Plausible).
 */
export function AppLogo({
  name,
  template,
  src,
  srcDark,
  size = "sm",
  scale,
  className,
}: {
  name: string;
  template?: string;
  src?: string;
  srcDark?: string;
  size?: keyof typeof sizes;
  /** Evens out a mark that looks too heavy or too light in its box. */
  scale?: number;
  className?: string;
}) {
  const key = template ?? name.toLowerCase().replace(/\s+/g, "-");
  const logo = logos[key] ?? serviceLogos[key];
  const s = sizes[size];
  const tile = cx("inline-flex shrink-0 select-none items-center justify-center border border-line bg-surface", s.tile, className);
  if (src) {
    return (
      <span aria-hidden className={tile}>
        <img src={src} alt="" className={cx(s.glyph, "object-contain", srcDark && "dark:hidden")} />
        {srcDark && <img src={srcDark} alt="" loading="lazy" className={cx(s.glyph, "hidden object-contain dark:block")} />}
      </span>
    );
  }
  if (!logo) {
    return (
      <span aria-hidden className={cx(tile, s.letters, "font-semibold tracking-[-0.02em] text-fg")}>
        {name.charAt(0).toUpperCase() + name.charAt(1).toLowerCase()}
      </span>
    );
  }
  const colours = { "--logo-light": logo.light ?? "var(--fg)", "--logo-dark": logo.dark ?? "var(--fg)" } as CSSProperties;
  return (
    <span aria-hidden className={cx(tile, "text-(color:--logo-light) dark:text-(color:--logo-dark)")} style={colours}>
      <svg viewBox="0 0 24 24" className={s.glyph} fill="currentColor" style={scale ? { scale } : undefined}>
        <path d={logo.path} />
      </svg>
    </span>
  );
}
