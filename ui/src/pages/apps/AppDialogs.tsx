import { useState } from "react";
import type { App } from "../../api";
import { Checkbox } from "../../components/Checkbox";
import { DestructiveDialog, Dialog } from "../../components/Dialog";
import { t } from "../../lang";

export type AppAction = "stop" | "address" | "remove" | "forget";

type AppDialogsProps = {
  app: App;
  serverName: string;
  confirming?: AppAction | null;
  busy?: boolean;
  onStop?: () => void;
  onRemove?: (deleteData: boolean) => void;
  onForget?: () => void;
  onCancel?: () => void;
};

export function AppDialogs({ app, serverName: server, confirming, busy, onStop, onRemove, onForget, onCancel }: AppDialogsProps) {
  const [deleteData, setDeleteData] = useState(false);
  const { name } = app;
  const onOpenChange = (open: boolean) => !open && onCancel?.();
  return (
    <>
      <Dialog
        open={confirming === "stop"}
        onOpenChange={onOpenChange}
        title={t("Stop {name}?", { name })}
        description={t("Nobody can reach it until you start it again. Its data is kept.")}
        actionLabel={t("Stop app")}
        onAction={onStop}
        busy={busy}
      />
      <DestructiveDialog
        open={confirming === "remove"}
        onOpenChange={onOpenChange}
        name={name}
        title={t("Remove {name}?", { name })}
        description={t("It stops and is deleted from {server}, with its settings and passwords. This can't be undone.", { server })}
        actionLabel={t("Remove app")}
        onConfirm={() => onRemove?.(deleteData)}
        busy={busy}
      >
        <Checkbox
          label={t("Delete its data too")}
          hint={
            deleteData
              ? t("Everything it stored on {server} is lost for good.", { server })
              : t("Its data stays on {server}, but installing the app again starts without it.", { server })
          }
          checked={deleteData}
          onCheckedChange={setDeleteData}
        />
      </DestructiveDialog>
      <Dialog
        open={confirming === "forget"}
        onOpenChange={onOpenChange}
        title={t("Forget {name}?", { name })}
        description={t("deploykit stops waiting for {server} and drops the app from its records. Whatever is left of it there stays, and may still be running. Do this only if the server can't remove it.", { server })}
        actionLabel={t("Forget app")}
        onAction={onForget}
        busy={busy}
      />
    </>
  );
}
