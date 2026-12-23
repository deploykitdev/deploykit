import { useRef } from "react";
import type { Server } from "../../api";
import { Alert } from "../../components/Alert";
import { CodeBlock } from "../../components/CodeBlock";
import { DestructiveDialog, Dialog } from "../../components/Dialog";
import { t } from "../../lang";
import { brought, enrolled, uninstallCommand } from "./agent";

export type Confirming = { server: Server; action: "delete" | "forget" | "reissue" };

export function ServerDialogs({
  confirming,
  providerOf,
  agentUrl,
  busy,
  onConfirm,
  onCancel,
}: {
  confirming?: Confirming | null;
  providerOf?: (server: Server) => string | undefined;
  agentUrl?: string;
  busy?: boolean;
  onConfirm?: () => void;
  onCancel?: () => void;
}) {
  const keptWhileFadingOut = useRef<Confirming | null>(null);
  if (confirming) keptWhileFadingOut.current = confirming;
  const shown = confirming ?? keptWhileFadingOut.current;
  if (!shown) return null;
  const s = shown.server;
  const provider = providerOf?.(s);
  const open = Boolean(confirming);
  const onOpenChange = (o: boolean) => !o && onCancel?.();
  if (shown.action === "reissue") {
    return (
      <Dialog
        key={s.id}
        open={open}
        onOpenChange={onOpenChange}
        title={t("Reissue the join for {name}?", { name: s.name })}
        description={
          enrolled(s)
            ? t("Its current agent stops being trusted at once and disconnects. The server can't run anything for deploykit until you run the new install command on it.")
            : brought(s)
              ? t("The install command shown before stops working. Run the new one on the server instead.")
              : t("The join cloud-init was given stops working. Run the new install command on the server instead.")
        }
        actionLabel={t("Reissue join")}
        onAction={onConfirm}
        busy={busy}
      />
    );
  }
  if (shown.action === "delete" && brought(s)) {
    return (
      <DestructiveDialog
        key={s.id}
        open={open}
        onOpenChange={onOpenChange}
        name={s.name}
        title={t("Remove {name} from deploykit?", { name: s.name })}
        description={t("deploykit forgets the server and stops trusting its agent. The machine and everything on it stay as they are.")}
        actionLabel={t("Remove server")}
        busy={busy}
        onConfirm={onConfirm}
      >
        <div className="flex flex-col gap-1.5">
          <p className="text-ui font-medium">{t("To remove the agent too, run this on the server")}</p>
          <CodeBlock value={uninstallCommand(agentUrl, location.origin)} copyLabel={t("Copy uninstall command")} maxLines={3} />
        </div>
      </DestructiveDialog>
    );
  }
  if (shown.action === "delete") {
    return (
      <DestructiveDialog
        key={s.id}
        open={open}
        onOpenChange={onOpenChange}
        name={s.name}
        title={t("Delete {name}?", { name: s.name })}
        description={
          provider
            ? t("This deletes the server and its disks at {provider}. Nothing on them can be recovered.", { provider })
            : t("This deletes the server and its disks at its provider. Nothing on them can be recovered.")
        }
        actionLabel={t("Delete server")}
        busy={busy}
        onConfirm={onConfirm}
      />
    );
  }
  return (
    <DestructiveDialog
      key={s.id}
      open={open}
      onOpenChange={onOpenChange}
      name={s.name}
      title={t("Remove {name} from deploykit?", { name: s.name })}
      description={
        provider
          ? t("deploykit forgets the server without asking {provider} to delete it. Do this only once it's gone there, or after deleting it there yourself.", {
              provider,
            })
          : t("deploykit forgets the server without asking its provider to delete it. Do this only once it's gone there, or after deleting it there yourself.")
      }
      actionLabel={t("Remove from deploykit")}
      busy={busy}
      onConfirm={onConfirm}
    >
      <Alert
        status="warning"
        title={provider ? t("{provider} keeps billing for it if it still exists", { provider }) : t("Its provider keeps billing for it if it still exists")}
      >
        {provider
          ? t("Nothing in deploykit can delete it afterwards. Check your account at {provider} first.", { provider })
          : t("Nothing in deploykit can delete it afterwards. Check your account at its provider first.")}
      </Alert>
    </DestructiveDialog>
  );
}
