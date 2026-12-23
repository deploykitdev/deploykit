import { Radio } from "@base-ui/react/radio";
import { RadioGroup } from "@base-ui/react/radio-group";
import { useId } from "react";
import { StatusLabel } from "../../components/StatusLabel";
import { cx } from "../../components/cx";
import type { Server } from "../data";
import { fitOn, formatGB, formatMemory } from "./data";
import { MemoryTrack } from "./parts";

const columns = "grid grid-cols-[16px_minmax(0,1fr)_240px_96px_132px] items-center gap-x-4 px-4";

export function ServerPicker({ label, servers, needsMB, value, onValueChange }: { label: string; servers: Server[]; needsMB: number; value: string; onValueChange: (value: string) => void }) {
  const id = useId();
  return (
    <div className="overflow-hidden rounded-md border border-line">
      <div aria-hidden className={cx(columns, "h-8 border-b border-line text-xs text-muted")}>
        <span className="col-start-2">Server</span>
        <span>Memory with Plausible</span>
        <span>Disk free</span>
      </div>
      <RadioGroup aria-label={label} value={value} onValueChange={(v) => onValueChange(v as string)}>
        {servers.map((server) => {
          const { fits, leftMB, diskFreeGB, diskUsed } = fitOn(server, needsMB);
          const afterMB = server.memoryUsedMB + needsMB;
          return (
            <Radio.Root
              key={server.name}
              value={server.name}
              disabled={!fits}
              aria-labelledby={`${id}-${server.name}`}
              aria-describedby={`${id}-${server.name}-fit`}
              className={cx(
                columns,
                "group h-16 cursor-pointer border-line text-left text-ui transition-colors duration-100 ease-out not-first:border-t",
                "focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus",
                "data-checked:bg-hover data-unchecked:not-data-disabled:hover:bg-row-hover data-disabled:cursor-not-allowed",
              )}
            >
              <span className="flex size-4 items-center justify-center rounded-full border border-check bg-surface group-data-checked:border-primary group-data-checked:bg-primary group-data-disabled:opacity-45">
                <span className="hidden size-1.5 rounded-full bg-on-primary group-data-checked:block" />
              </span>
              <span className="min-w-0">
                <span id={`${id}-${server.name}`} className="block truncate font-mono text-sm font-medium group-data-disabled:font-normal group-data-disabled:text-muted">
                  {server.name}
                </span>
                <span className="mt-0.5 block truncate text-xs text-muted">{server.size}</span>
              </span>
              <span>
                <span className="block">
                  {formatMemory(afterMB)} <span className="text-muted">of {formatMemory(server.memoryMB)}</span>
                </span>
                <MemoryTrack server={server} addMB={needsMB} className="mt-[7px] mb-[5px]" />
              </span>
              <span>
                {diskFreeGB} GB
                <span className="mt-0.5 block text-xs text-muted">{Math.round(diskUsed * 100)}% used</span>
              </span>
              <span id={`${id}-${server.name}-fit`}>
                <StatusLabel kind={fits ? "healthy" : "warning"} className="flex!">
                  {fits ? "Fits" : "Too full"}
                </StatusLabel>
                <span className="mt-0.5 block pl-[22px] text-xs text-muted">{formatGB(leftMB)} left</span>
              </span>
            </Radio.Root>
          );
        })}
      </RadioGroup>
    </div>
  );
}
