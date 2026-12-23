import { useState } from "react";
import { IconButton } from "./Button";
import { cx } from "./cx";
import { boxClass, Input } from "./Input";
import { CloseIcon, HideIcon, SecretIcon, ShowIcon } from "./icons";
import { Tooltip } from "./Tooltip";

type EnvRowProps = {
  name: string;
  /** The value; left out once a secret is saved, since it never comes back. */
  value?: string;
  onNameChange?: (name: string) => void;
  onValueChange?: (value: string) => void;
  onRemove?: () => void;
  secret?: boolean;
  saved?: boolean;
  defaultRevealed?: boolean;
  invalid?: boolean;
  className?: string;
};

export const envColumns = "grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)_32px_32px] items-center gap-2";

export function EnvRow({ name, value = "", onNameChange, onValueChange, onRemove, secret, saved, defaultRevealed, invalid, className }: EnvRowProps) {
  const [revealed, setRevealed] = useState(defaultRevealed ?? false);
  const valueLabel = name ? `Value of ${name}` : "Value";
  return (
    <div className={cx(envColumns, className)}>
      <Input
        mono
        aria-label="Name"
        placeholder="DATABASE_URL"
        value={name}
        invalid={invalid}
        onChange={(e) => onNameChange?.(e.target.value)}
        spellCheck={false}
        autoComplete="off"
      />
      {secret && saved ? (
        <div role="textbox" aria-readonly aria-label={`${valueLabel}, saved and hidden`} className={cx(boxClass({ disabled: true }), "flex h-8 items-center px-2.5 font-mono tracking-widest select-none")}>
          <span aria-hidden>••••••••••••</span>
        </div>
      ) : (
        <Input
          mono
          aria-label={valueLabel}
          type={secret && !revealed ? "password" : "text"}
          value={value}
          onChange={(e) => onValueChange?.(e.target.value)}
          spellCheck={false}
          autoComplete="off"
        />
      )}
      <span className="flex justify-center">
        {secret &&
          (saved ? (
            <Tooltip content="Saved. The value can't be shown again.">
              <span tabIndex={0} role="img" aria-label="Saved. The value can't be shown again." className="focus-ring flex size-8 items-center justify-center rounded-md">
                <SecretIcon aria-hidden className="size-4 text-muted" />
              </span>
            </Tooltip>
          ) : (
            <IconButton icon={revealed ? HideIcon : ShowIcon} label={revealed ? "Hide value" : "Show value"} aria-pressed={revealed} onClick={() => setRevealed(!revealed)} />
          ))}
      </span>
      <IconButton icon={CloseIcon} label={name ? `Remove ${name}` : "Remove variable"} onClick={onRemove} />
    </div>
  );
}
