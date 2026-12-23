import { useState } from "react";
import { cx } from "./cx";

function initials(name: string) {
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (words.length === 0) return "";
  const first = words[0][0];
  const last = words.length > 1 ? words[words.length - 1][0] : "";
  return (first + last).toUpperCase();
}

const sizes = {
  24: "size-6 text-xs",
  32: "size-8 text-ui",
  64: "size-16 text-2xl",
};

export function Avatar({ name, src = "", size = 24, className }: { name: string; src?: string; size?: keyof typeof sizes; className?: string }) {
  // The src that failed, so a new one is tried afresh.
  const [failed, setFailed] = useState("");
  const picture = src !== "" && src !== failed;
  return (
    <span
      role="img"
      aria-label={name}
      className={cx(
        "inline-flex shrink-0 select-none items-center justify-center rounded-full bg-control font-medium text-fg",
        sizes[size],
        className,
      )}
    >
      {picture ? (
        // The plain disc shows while it loads; the rim keeps a pale picture's
        // edge on either theme, drawn over the picture as an outline is.
        <img src={src} alt="" onError={() => setFailed(src)} className="size-full rounded-full object-cover outline -outline-offset-1 outline-fg/10" />
      ) : (
        <span aria-hidden>{initials(name)}</span>
      )}
    </span>
  );
}
