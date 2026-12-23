import { useState, type ComponentProps } from "react";
import { IconButton } from "./Button";
import { HideIcon, ShowIcon } from "./icons";
import { Input } from "./Input";

type PasswordInputProps = Omit<ComponentProps<typeof Input>, "type" | "suffix"> & {
  /** The eye button's names, for a secret that isn't a password, such as a token. */
  showLabel?: string;
  hideLabel?: string;
};

export function PasswordInput({ showLabel = "Show password", hideLabel = "Hide password", ...props }: PasswordInputProps) {
  const [shown, setShown] = useState(false);
  return (
    <Input
      {...props}
      type={shown ? "text" : "password"}
      suffix={
        <IconButton
          icon={shown ? HideIcon : ShowIcon}
          label={shown ? hideLabel : showLabel}
          size="sm"
          className="-mr-1"
          onClick={() => setShown(!shown)}
        />
      }
    />
  );
}
