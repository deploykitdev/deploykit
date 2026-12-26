import type { Network, PeerState, Server } from "../../api.ts";
import type { StatusKind } from "../../components/StatusLabel.tsx";
import { t } from "../../lang/index.ts";

export type NetworkRow = { id: string; name: string; status: { kind: StatusKind; label: string } };

const problemsFirst: Record<PeerState, number> = { unreachable: 0, connecting: 1, connected: 2 };

export function networkRows(network: Network | undefined, servers: Pick<Server, "id" | "name">[]): NetworkRow[] {
  const names = new Map(servers.map((s) => [s.id, s.name]));
  return (network?.peers ?? [])
    .flatMap((peer) => {
      const name = names.get(peer.serverId);
      return name === undefined ? [] : [{ peer, name }];
    })
    .sort((a, b) => problemsFirst[a.peer.state] - problemsFirst[b.peer.state] || a.name.localeCompare(b.name))
    .map(({ peer, name }) => ({ id: peer.serverId, name, status: statusOf(peer.state) }));
}

export function knowsEveryPeer(network: Network | undefined, servers: Pick<Server, "id">[]): boolean {
  return (network?.peers ?? []).every((peer) => servers.some((s) => s.id === peer.serverId));
}

function statusOf(state: PeerState): NetworkRow["status"] {
  switch (state) {
    case "connected":
      return { kind: "healthy", label: t("Connected") };
    case "connecting":
      return { kind: "running", label: t("Connecting") };
    case "unreachable":
      return { kind: "unreachable", label: t("Unreachable") };
  }
}
