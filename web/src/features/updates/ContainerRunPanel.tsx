// SPDX-License-Identifier: AGPL-3.0-only
import { CheckCircle2, CircleAlert, CircleCheck, CircleDashed, CircleMinus, X, XCircle } from "lucide-react";
import { cn } from "@/lib/cn";
import { Card, CardHeader } from "@/components/ui/card";
import { Button, IconButton } from "@/components/ui/button";
import { Meter, Spinner } from "@/components/ui/misc";
import { ContainerIcon } from "@/features/containers/ContainerIcon";
import { isActive, overallProgress, summarize, type ItemState, type RunItem } from "./containerRun";

const stateLabel: Record<ItemState, string> = {
  pending: "Waiting",
  running: "Updating",
  updated: "Updated",
  current: "Already up to date",
  failed: "Failed",
  skipped: "Skipped",
};

function StateIcon({ s }: { s: ItemState }) {
  switch (s) {
    case "running":
      return <Spinner className="text-accent" />;
    case "updated":
      return <CheckCircle2 className="size-4 text-ok" />;
    case "current":
      return <CheckCircle2 className="size-4 text-muted" />;
    case "failed":
      return <XCircle className="size-4 text-crit" />;
    case "skipped":
      return <CircleMinus className="size-4 text-subtle" />;
    default:
      return <CircleDashed className="size-4 text-subtle" />;
  }
}

/** Inline progress of a container update run, like RunPanel for packages. */
export function ContainerRunPanel({
  items,
  stopping,
  onStop,
  onDismiss,
}: {
  items: RunItem[];
  stopping: boolean;
  onStop: () => void;
  onDismiss: () => void;
}) {
  const live = isActive(items);
  const { failed } = summarize(items);
  const finished = items.filter((i) => i.state !== "pending" && i.state !== "running").length;
  const frac = live ? overallProgress(items) : 1;
  return (
    <Card className="mb-4 overflow-hidden" aria-label={live ? "Update progress" : "Update result"}>
      <CardHeader
        title={live ? "Updating containers" : failed ? "Some container updates failed" : "Container updates finished"}
        icon={live ? <Spinner className="text-accent" /> : failed ? <CircleAlert className="text-crit" /> : <CircleCheck className="text-ok" />}
        meta={`${finished} of ${items.length} done`}
        actions={
          live ? (
            <Button size="sm" onClick={onStop} disabled={stopping}>
              {stopping ? "Stopping after this one…" : "Stop after current"}
            </Button>
          ) : (
            <IconButton size="sm" label="Dismiss result" onClick={onDismiss}>
              <X />
            </IconButton>
          )
        }
      />
      <div className="flex flex-col gap-3 p-4">
        <div role="status" aria-live="polite">
          <Meter value={live ? Math.max(frac * 100, 3) : 100} tone={live ? "accent" : failed ? "crit" : "ok"} label="Overall progress" className="h-2" />
        </div>
        <ul className="divide-y divide-border rounded-md border border-border">
          {items.map((it) => (
            <li key={it.c.id} className="flex min-w-0 items-center gap-2.5 px-2.5 py-2">
              <ContainerIcon c={it.c} size="sm" />
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm font-medium">{it.c.name}</div>
                <div className={cn("truncate text-xs", it.state === "failed" ? "text-crit" : "text-muted")} title={it.error}>
                  {it.state === "running" ? it.stage || "Working…" : (it.error ?? stateLabel[it.state])}
                </div>
                {it.state === "running" && (it.progress ?? -1) >= 0 && (
                  <Meter value={(it.progress ?? 0) * 100} tone="accent" label={`${it.c.name} progress`} className="mt-1" />
                )}
              </div>
              <span className="flex shrink-0 items-center" aria-label={stateLabel[it.state]} title={stateLabel[it.state]}>
                <StateIcon s={it.state} />
              </span>
            </li>
          ))}
        </ul>
      </div>
    </Card>
  );
}
