import { cx } from "./cx";
import { CopyButton } from "./CopyField";

type CodeBlockProps = {
  value: string;
  copyLabel: string;
  maxLines?: number;
  className?: string;
};

export function CodeBlock({ value, copyLabel, maxLines = 8, className }: CodeBlockProps) {
  return (
    <div className={cx("relative rounded-md border border-line bg-inset", className)}>
      <pre
        tabIndex={0}
        style={{ maxHeight: `calc(${maxLines * 20}px + 1.5rem)` }}
        className="focus-ring overflow-y-auto rounded-md py-3 pr-10 pl-3 font-mono text-xs leading-5 break-all whitespace-pre-wrap text-fg"
      >
        {value}
      </pre>
      <div className="absolute top-1.5 right-1.5">
        <CopyButton value={value} label={copyLabel} className="bg-inset" />
      </div>
    </div>
  );
}
