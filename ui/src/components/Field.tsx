import { createContext, useContext, useId, type MouseEvent, type ReactNode } from "react";
import { cx } from "./cx";
import { ErrorIcon } from "./icons";

type FieldControl = {
  id: string;
  labelId: string;
  /** The id of the hint or error line, when there is one. */
  describedBy?: string;
  invalid: boolean;
};

const FieldContext = createContext<FieldControl | null>(null);

/**
 * useFieldControl gives a control the ids and state of the Field around it, or
 * null outside one.
 */
export function useFieldControl() {
  return useContext(FieldContext);
}

type FieldProps = {
  label: ReactNode;
  hint?: ReactNode;
  /** How to fix the value. It replaces the hint and marks the control invalid. */
  error?: ReactNode;
  /** Marks the label "(optional)"; required fields carry no mark. */
  optional?: boolean;
  /** The control's id; one is made when left out. */
  id?: string;
  /** lg suits a 40px control: a 14px label and a 13px hint or error. */
  size?: "md" | "lg";
  className?: string;
  children: ReactNode;
};

export function Field({ label, hint, error, optional, id, size = "md", className, children }: FieldProps) {
  const made = useId();
  const controlId = id ?? made;
  const message = error ?? hint;
  const control: FieldControl = {
    id: controlId,
    labelId: `${controlId}-label`,
    describedBy: message ? `${controlId}-message` : undefined,
    invalid: Boolean(error),
  };
  // A label clicks the button it names, which would open a Select; like a
  // native select's label, it only focuses it.
  function focusOnly(e: MouseEvent<HTMLLabelElement>) {
    const target = document.getElementById(controlId);
    if (target instanceof HTMLButtonElement) {
      e.preventDefault();
      target.focus();
    }
  }
  return (
    <div className={cx("flex flex-col gap-1.5", className)}>
      <label id={control.labelId} htmlFor={controlId} onClick={focusOnly} className={cx("font-medium", size === "lg" ? "text-sm" : "text-ui")}>
        {label}
        {optional && <span className="font-normal text-muted"> (optional)</span>}
      </label>
      <FieldContext.Provider value={control}>{children}</FieldContext.Provider>
      {message && (
        <p id={control.describedBy} className={cx("flex items-start gap-1", size === "lg" ? "text-ui" : "text-xs", error ? "text-error" : "text-muted")}>
          {error && <ErrorIcon aria-hidden className={cx("size-3.5 shrink-0", size === "lg" ? "mt-[3px]" : "mt-px")} />}
          <span>{message}</span>
        </p>
      )}
    </div>
  );
}
