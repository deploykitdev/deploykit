import { Dialog as BaseDialog } from "@base-ui/react/dialog";
import { useCallback, useRef, useState, type FormEvent, type ReactElement, type ReactNode, type RefObject } from "react";
import { Button } from "./Button";
import { cx } from "./cx";
import { useDialogLayer } from "./dialogStack";
import { Field } from "./Field";
import { Input } from "./Input";

type OpenProps = {
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** The button that opens it; pass the element, which must spread its props. */
  trigger?: ReactElement;
  /**
   * Mounts the dialog inside this box, without trapping focus or locking
   * the page: for previews such as the design gallery.
   */
  container?: HTMLElement | null;
};

type DialogProps = OpenProps & {
  title: ReactNode;
  description?: ReactNode;
  children?: ReactNode;
  actionLabel: string;
  /** Runs on the primary action, or Enter in a field. */
  onAction?: () => void;
  busy?: boolean;
  actionDisabled?: boolean;
  /** A destructive confirmation: the solid red action, and focus starts on Cancel when there is no field. */
  destructive?: boolean;
  /** Where focus goes on closing, for a dialog no button opened, such as one a chosen file opens. */
  finalFocus?: RefObject<HTMLElement | null>;
  /** Shows what an action made, such as a secret shown once: the action is the only button, and a click outside doesn't close it, so a stray click can't lose it. Escape still does. */
  result?: boolean;
};

const fadeChildren = "*:transition-opacity *:duration-100 *:ease-out";
const hiddenBehindFront = { body: "*:not-first:opacity-0", heading: "*:first:opacity-45 *:not-first:opacity-0", footer: "opacity-0" };
const backAfterFrontFades = { body: "*:delay-75", heading: "*:delay-75", footer: "delay-75" };

export function Dialog({
  open,
  defaultOpen,
  onOpenChange,
  trigger,
  container,
  title,
  description,
  children,
  actionLabel,
  onAction,
  busy,
  actionDisabled,
  destructive,
  finalFocus,
  result,
}: DialogProps) {
  const popup = useRef<HTMLDivElement>(null);
  const [popupEl, setPopupEl] = useState<HTMLDivElement | null>(null);
  const popupRef = useCallback((el: HTMLDivElement | null) => {
    popup.current = el;
    setPopupEl(el);
  }, []);
  const inPlace = container !== undefined;
  const [openUncontrolled, setOpenUncontrolled] = useState(defaultOpen ?? false);
  const layer = useDialogLayer(!inPlace && (open ?? openUncontrolled), popupEl);

  function initialFocus() {
    if (inPlace) return false;
    const el = popup.current;
    // data-dialog-field marks a field that is no form control, such as a picture to crop.
    const field = el?.querySelector<HTMLElement>("input:not([type=checkbox]):not([disabled]):not([hidden]), textarea:not([disabled]), select:not([disabled]), [data-dialog-field]");
    return field ?? el?.querySelector<HTMLElement>(destructive ? "[data-dialog-cancel]" : "[data-dialog-action]") ?? true;
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!busy && !actionDisabled) onAction?.();
  }

  return (
    <BaseDialog.Root
      open={open}
      defaultOpen={defaultOpen}
      onOpenChange={(o) => {
        setOpenUncontrolled(o);
        onOpenChange?.(o);
      }}
      modal={inPlace ? false : true}
      disablePointerDismissal={result}
    >
      {trigger && <BaseDialog.Trigger render={trigger} />}
      <BaseDialog.Portal container={container}>
        <BaseDialog.Backdrop
          forceRender={inPlace}
          className={cx(
            "inset-0 z-50 transition-opacity duration-200 ease-out data-starting-style:opacity-0 data-ending-style:opacity-0 data-ending-style:duration-100 data-ending-style:ease-in",
            inPlace ? "absolute rounded-lg" : "fixed",
            // One scrim under the whole stack; a dialog above another keeps its backdrop only to catch a click outside.
            !layer.stacked && "bg-(--scrim)",
          )}
        />
        <BaseDialog.Popup
          ref={popupRef}
          style={layer.style}
          initialFocus={initialFocus}
          finalFocus={finalFocus}
          className={cx(
            "top-1/2 left-1/2 z-50 w-[440px] max-w-[calc(100%-2rem)] -translate-x-1/2 -translate-y-1/2 overflow-hidden rounded-xl border border-float-line bg-float text-fg shadow-e3 outline-none",
            "transition-[opacity,scale,translate] duration-200 ease-out data-starting-style:scale-[0.98] data-starting-style:opacity-0 data-ending-style:opacity-0 data-ending-style:duration-100 data-ending-style:ease-in",
            inPlace ? "absolute" : "fixed",
          )}
        >
          <form onSubmit={submit} noValidate>
            <div className={cx("flex flex-col gap-4 p-5", fadeChildren, layer.behind ? hiddenBehindFront.body : backAfterFrontFades.body)}>
              <div className={cx("flex flex-col gap-1.5", fadeChildren, layer.behind ? hiddenBehindFront.heading : backAfterFrontFades.heading)}>
                <BaseDialog.Title className="text-base font-semibold">{title}</BaseDialog.Title>
                {description && <BaseDialog.Description className="text-ui text-muted">{description}</BaseDialog.Description>}
              </div>
              {children}
            </div>
            <div className={cx("flex items-center justify-end gap-2 border-t border-float-line bg-float-footer px-5 py-3 transition-opacity duration-100 ease-out", layer.behind ? hiddenBehindFront.footer : backAfterFrontFades.footer)}>
              {!result && <BaseDialog.Close render={<Button variant="ghost" data-dialog-cancel="" />}>Cancel</BaseDialog.Close>}
              <Button type="submit" variant={destructive ? "destructive" : "primary"} busy={busy} disabled={actionDisabled} data-dialog-action="">
                {actionLabel}
              </Button>
            </div>
          </form>
        </BaseDialog.Popup>
      </BaseDialog.Portal>
    </BaseDialog.Root>
  );
}

type DestructiveDialogProps = OpenProps & {
  name: string;
  title: ReactNode;
  description: ReactNode;
  /** Shown above the field, such as a warning. */
  children?: ReactNode;
  actionLabel: string;
  onConfirm?: () => void;
  busy?: boolean;
  defaultTyped?: string;
};

export function DestructiveDialog({ name, title, description, children, actionLabel, onConfirm, busy, defaultTyped = "", ...open }: DestructiveDialogProps) {
  const [typed, setTyped] = useState(defaultTyped);
  return (
    <Dialog
      {...open}
      onOpenChange={(o) => {
        if (!o) setTyped("");
        open.onOpenChange?.(o);
      }}
      title={title}
      description={description}
      actionLabel={actionLabel}
      onAction={onConfirm}
      busy={busy}
      actionDisabled={typed !== name}
      destructive
    >
      {children}
      <Field
        label={
          <>
            Type <span className="font-mono">{name}</span> to confirm
          </>
        }
      >
        <Input mono value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} placeholder={name} />
      </Field>
    </Dialog>
  );
}
