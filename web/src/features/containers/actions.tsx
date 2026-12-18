// SPDX-License-Identifier: AGPL-3.0-only
import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api, ApiError } from "@/lib/api";
import { useCapabilities } from "@/app/session";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Segmented } from "@/components/ui/form";
import { toast } from "@/components/ui/toast";
import { JobDialog } from "./JobDialog";
import { startSelfUpdate } from "./SelfUpdateDialog";
import type { Container } from "./types";

export type Action = "start" | "stop" | "restart" | "update";
export type Strategy = "auto" | "recreate" | "compose";

const verbs: Record<Action, string> = { start: "Start", stop: "Stop", restart: "Restart", update: "Update" };
const past: Record<Action, string> = { start: "Started", stop: "Stopped", restart: "Restarted", update: "Updated" };

function describe(action: Action, c: Container, selfUpdate: boolean): string {
  if (c.self) {
    if (action === "stop") return "This is Wargo's own container. Stopping it ends this session, and Wargo stays down until you start the container again from the host.";
    if (action === "restart") return "This is Wargo's own container. Restarting it disconnects you until Wargo is back, usually within a few seconds.";
    if (selfUpdate) return "Wargo downloads the new version, then restarts on it. This page reconnects by itself. If the new version doesn't start properly, the current one comes back.";
    return "Wargo can't update its own container here because it can't see its Docker socket. On the host, run docker compose pull && docker compose up -d in the folder of your Wargo compose file.";
  }
  if (action === "stop") return "The container stops and its services become unavailable until it is started again.";
  if (action === "restart") return "The container is stopped and started again; its services are briefly unavailable.";
  return "Pulls the latest image and, if it changed, recreates the container with the same configuration. It rolls back if the new container fails to start.";
}

/** State + dialogs for container actions. Render `element` once. */
export function useContainerActions(opts?: { runUpdate?: (c: Container, strategy: Strategy) => void }) {
  const qc = useQueryClient();
  const allCaps = useCapabilities().data;
  const caps = allCaps?.docker;
  const selfUpdate = !!caps?.selfUpdate;
  const [pending, setPending] = useState<{ action: Action; c: Container } | null>(null);
  const [strategy, setStrategy] = useState<Strategy>("auto");
  const [job, setJob] = useState<{ id: string; title: string } | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const mut = useMutation({
    mutationFn: async ({ action, c }: { action: Action; c: Container }) => {
      if (action === "update") return api.post<{ jobId: string; strategy: string }>(`/api/containers/${c.id}/update`, c.self ? {} : { strategy });
      // Wargo's own container: the dialog already showed the warning.
      return api.post(`/api/containers/${c.id}/${action}`, c.self ? { confirmSelf: true } : undefined);
    },
    onMutate: ({ c }) => setBusy(c.id),
    onSettled: () => setBusy(null),
    onSuccess: (res, { action, c }) => {
      setPending(null);
      if (action === "update") {
        const r = res as { jobId: string; strategy: string };
        if (r.strategy === "self") startSelfUpdate(r.jobId, allCaps?.version);
        else setJob({ id: r.jobId, title: `Update ${c.name}` });
      } else {
        toast.ok(`${past[action]} ${c.name}`);
      }
      qc.invalidateQueries({ queryKey: ["containers"] });
    },
    onError: (e, { action, c }) => {
      setPending(null);
      if (e instanceof ApiError && e.code === "elevation_canceled") return;
      toast.error(`Could not ${action} ${c.name}`, e);
    },
  });

  const request = (action: Action, c: Container) => {
    if (action === "start") return mut.mutate({ action, c });
    setStrategy("auto");
    setPending({ action, c });
  };

  const p = pending;
  // Wargo's own container: update through its updater, or explain why not.
  const selfUpd = !!p?.c.self && p.action === "update";
  const composeOk = !!caps?.compose && !!p?.c.compose;
  const element = (
    <>
      {p && (
        <ConfirmDialog
          open
          onOpenChange={(o) => !o && setPending(null)}
          title={selfUpd ? "Update Wargo" : `${verbs[p.action]} ${p.c.name}?`}
          confirmLabel={p.c.self ? (selfUpd ? (selfUpdate ? "Update Wargo" : "OK") : `${verbs[p.action]} Wargo`) : verbs[p.action]}
          danger={p.action === "stop" || (!!p.c.self && p.action === "restart")}
          loading={mut.isPending}
          onConfirm={() => {
            if (selfUpd && !selfUpdate) return setPending(null);
            // The Updates page shows progress itself instead of opening JobDialog.
            if (p.action === "update" && !p.c.self && opts?.runUpdate) {
              setPending(null);
              return opts.runUpdate(p.c, strategy);
            }
            mut.mutate(p);
          }}
          description={describe(p.action, p.c, selfUpdate)}
        >
          {p.action === "update" && !p.c.self && (
            <div className="space-y-2">
              <div className="text-2xs font-medium uppercase tracking-wider text-subtle">Method</div>
              <Segmented<Strategy>
                label="Update method"
                value={strategy}
                onChange={setStrategy}
                options={[
                  { value: "auto", label: "Automatic" },
                  { value: "recreate", label: "Recreate" },
                  ...(composeOk ? [{ value: "compose" as const, label: "Compose" }] : []),
                ]}
              />
              <p className="text-xs text-muted">
                {strategy === "compose"
                  ? `Runs docker compose pull and up -d for service ${p.c.compose?.service}.`
                  : strategy === "recreate"
                    ? "Recreates the container through the Docker API, keeping its config, mounts, networks and labels."
                    : composeOk
                      ? "Uses docker compose when the compose files are readable, otherwise recreates through the Docker API."
                      : "Recreates the container through the Docker API, keeping its config, mounts, networks and labels."}
              </p>
              {p.c.networkUsers?.length ? (
                <p className="text-xs text-warn">
                  {p.c.networkUsers.join(", ")} share{p.c.networkUsers.length === 1 ? "s" : ""} this container's network and will be recreated too.
                </p>
              ) : null}
            </div>
          )}
        </ConfirmDialog>
      )}
      <JobDialog jobId={job?.id ?? null} title={job?.title ?? ""} onClose={() => setJob(null)} />
    </>
  );
  return { request, element, busy };
}
