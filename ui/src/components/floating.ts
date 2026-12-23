export const floatingSurface = "rounded-lg border border-float-line bg-float text-fg shadow-e2 outline-none";

/**
 * Base UI sets data-side on the popup and the starting and ending attributes
 * around its transitions.
 */
export const floatingMotion =
  "transition-[opacity,translate] duration-150 ease-out data-starting-style:opacity-0 data-[side=bottom]:data-starting-style:-translate-y-1 data-[side=top]:data-starting-style:translate-y-1 data-[side=left]:data-starting-style:translate-x-1 data-[side=right]:data-starting-style:-translate-x-1 data-ending-style:opacity-0 data-ending-style:duration-100 data-ending-style:ease-in data-instant:transition-none";
