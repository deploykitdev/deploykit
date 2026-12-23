import type { ComponentProps, ReactNode } from "react";
import { Link as RouterLink } from "react-router";
import { cx } from "./cx";
import { OpenIcon } from "./icons";

export type LinkVariant = "inline" | "card" | "fix";

const variants: Record<LinkVariant, string> = {
  inline: "font-medium text-fg underline-offset-2 hover:underline active:underline",
  card: "inline-flex items-center gap-0.5 text-ui text-muted hover:text-fg",
  fix: "inline-flex items-center gap-0.5 text-ui font-medium text-fg underline-offset-2 hover:underline",
};

function linkClass(variant: LinkVariant, className?: string) {
  return cx(
    "focus-visible:rounded focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus transition-colors duration-100 ease-out disabled:cursor-not-allowed disabled:text-subtle disabled:no-underline",
    variants[variant],
    className,
  );
}

type LinkProps = Omit<ComponentProps<"a">, "href"> & {
  variant?: LinkVariant;
  children: ReactNode;
} & ({ to: string; href?: never } | { href: string; to?: never });

/**
 * Give `to` for a page in the app and `href` for anywhere else.
 */
export function Link({ variant = "inline", to, href, className, children, ...props }: LinkProps) {
  const classes = linkClass(variant, className);
  const content = (
    <>
      {children}
      {variant !== "inline" && <OpenIcon className="size-3.5" aria-hidden />}
    </>
  );
  if (to !== undefined) {
    return (
      <RouterLink to={to} className={classes} {...props}>
        {content}
      </RouterLink>
    );
  }
  return (
    <a href={href} className={classes} {...props}>
      {content}
    </a>
  );
}

export function LinkButton({ variant = "inline", className, children, type = "button", ...props }: ComponentProps<"button"> & { variant?: LinkVariant }) {
  return (
    <button type={type} className={linkClass(variant, className)} {...props}>
      {children}
    </button>
  );
}
