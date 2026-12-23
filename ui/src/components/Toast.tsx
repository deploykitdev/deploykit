import { Toast as BaseToast } from "@base-ui/react/toast";
import { useMemo, type ReactNode, type RefObject } from "react";
import { buttonClass, IconButton } from "./Button";
import { cx } from "./cx";
import { CloseIcon, ErrorIcon, SuccessIcon, UnreachableIcon } from "./icons";

export type ToastType = "success" | "error" | "unreachable";

export type ToastOptions = {
  /** success leaves after 5 seconds; error and unreachable stay until closed. */
  type?: ToastType;
  title: ReactNode;
  description?: ReactNode;
  action?: { label: string; onClick: () => void };
  /** Adding a toast with an id already shown updates it in place. */
  id?: string;
  /** How long a success toast stays, in ms; 0 keeps it until closed. */
  timeout?: number;
};

export function useToast() {
  const manager = BaseToast.useToastManager();
  const { add: addToast, close } = manager;
  return useMemo(
    () => ({
      add({ type = "success", title, description, action, id, timeout = 5000 }: ToastOptions) {
        return addToast({
          id,
          type,
          title,
          description,
          timeout: type === "success" ? timeout : 0,
          priority: type === "success" ? "low" : "high",
          actionProps: action && { children: action.label, onClick: action.onClick },
        });
      },
      close,
    }),
    [addToast, close],
  );
}

/**
 * Wrap the app in one; `container` mounts them in a box of their own instead of
 * over the page.
 */
export function ToastProvider({ children, container }: { children: ReactNode; container?: HTMLElement | RefObject<HTMLElement | null> | null }) {
  return (
    <BaseToast.Provider>
      {children}
      <BaseToast.Portal container={container}>
        <BaseToast.Viewport
          className={cx(
            "bottom-6 right-6 z-50 flex w-[360px] max-w-[calc(100%-2rem)] flex-col-reverse gap-3 outline-none",
            container ? "absolute" : "fixed",
          )}
        >
          <ToastList />
        </BaseToast.Viewport>
      </BaseToast.Portal>
    </BaseToast.Provider>
  );
}

const leads: Record<ToastType, { icon: typeof SuccessIcon; className: string }> = {
  success: { icon: SuccessIcon, className: "text-success" },
  error: { icon: ErrorIcon, className: "text-error" },
  unreachable: { icon: UnreachableIcon, className: "text-error" },
};

function ToastList() {
  const { toasts } = BaseToast.useToastManager();
  return toasts.map((toast) => {
    const lead = leads[(toast.type as ToastType) ?? "success"] ?? leads.success;
    return (
      <BaseToast.Root
        key={toast.id}
        toast={toast}
        className={cx(
          "rounded-lg border border-float-line bg-float shadow-e2 outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus",
          "[transform:translate(var(--toast-swipe-movement-x),var(--toast-swipe-movement-y))]",
          "transition-[opacity,translate] duration-200 ease-out data-starting-style:translate-y-2 data-starting-style:opacity-0 data-ending-style:opacity-0 data-ending-style:duration-100 data-ending-style:ease-in data-limited:hidden",
        )}
      >
        <BaseToast.Content className="flex items-start gap-2.5 py-3 pr-2.5 pl-3.5">
          <lead.icon aria-hidden className={cx("mt-0.5 size-4 shrink-0", lead.className)} />
          <div className="min-w-0 flex-1">
            <BaseToast.Title className="text-ui font-medium text-fg" />
            <BaseToast.Description className="truncate text-ui text-muted" />
            {toast.actionProps && <BaseToast.Action className={cx(buttonClass({ size: "sm", floating: true }), "mt-2.5")} />}
          </div>
          <BaseToast.Close render={<IconButton icon={CloseIcon} label="Dismiss" size="sm" className="-my-1" />} />
        </BaseToast.Content>
      </BaseToast.Root>
    );
  });
}
