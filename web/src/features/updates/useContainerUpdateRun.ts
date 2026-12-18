// SPDX-License-Identifier: AGPL-3.0-only
import { useCallback, useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { api, ApiError } from "@/lib/api";
import { toast } from "@/components/ui/toast";
import type { Strategy } from "@/features/containers/actions";
import { containersKey, containerUpdatesKey } from "@/features/containers/api";
import type { Container, JobSnapshot } from "@/features/containers/types";
import { isActive, summarize, type RunItem } from "./containerRun";

const POLL_MS = 800;
/** Consecutive failed polls (about 12 s) after which the job is given up on. */
const MAX_POLL_ERRORS = 15;

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** Runs one container update job to completion, reporting progress. */
async function runOne(
  c: Container,
  strategy: Strategy,
  onProgress: (p: Partial<RunItem>) => void,
  alive: () => boolean,
): Promise<Partial<RunItem>> {
  let jobId: string;
  try {
    jobId = (await api.post<{ jobId: string }>(`/api/containers/${c.id}/update`, { strategy })).jobId;
  } catch (e) {
    if (e instanceof ApiError && e.code === "elevation_canceled") return { state: "skipped", error: "Approval canceled" };
    return { state: "failed", error: e instanceof Error ? e.message : String(e) };
  }
  onProgress({ state: "running", stage: "Starting…", progress: -1 });
  for (let errors = 0; ; ) {
    await sleep(POLL_MS);
    if (!alive()) return { state: "running" };
    let job: JobSnapshot;
    try {
      job = (await api.get<{ job: JobSnapshot }>(`/api/jobs/${jobId}`)).job;
      errors = 0;
    } catch {
      if (++errors >= MAX_POLL_ERRORS) return { state: "failed", error: "Lost track of the update" };
      continue;
    }
    if (job.state === "running") {
      onProgress({ stage: job.current || job.stage, progress: job.progress });
      continue;
    }
    if (job.state === "succeeded") {
      const updated = (job.result as { updated?: boolean } | undefined)?.updated;
      return { state: updated === false ? "current" : "updated", stage: undefined };
    }
    return { state: job.state === "canceled" ? "skipped" : "failed", error: job.error || "Update failed" };
  }
}

/** Updates containers one at a time and exposes the queue for ContainerRunPanel. Driven from the browser, so it ends with the page. */
export function useContainerUpdateRun() {
  const qc = useQueryClient();
  const [items, setItems] = useState<RunItem[] | null>(null);
  const [stopping, setStopping] = useState(false);
  const stopRef = useRef(false);
  const busyRef = useRef(false);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const start = useCallback(
    async (containers: Container[], strategy: Strategy = "auto") => {
      if (busyRef.current || containers.length === 0) return;
      busyRef.current = true;
      stopRef.current = false;
      setStopping(false);
      const results: RunItem[] = containers.map((c) => ({ c, state: "pending" }));
      setItems([...results]);
      try {
        for (let i = 0; i < results.length; i++) {
          if (!mounted.current) return;
          if (stopRef.current) {
            for (let j = i; j < results.length; j++) results[j] = { ...results[j], state: "skipped" };
            setItems([...results]);
            break;
          }
          results[i] = { ...results[i], state: "running", stage: "Starting…", progress: -1 };
          setItems([...results]);
          const patch = (p: Partial<RunItem>) => {
            results[i] = { ...results[i], ...p };
            if (mounted.current) setItems([...results]);
          };
          patch(await runOne(containers[i], strategy, patch, () => mounted.current));
          qc.invalidateQueries({ queryKey: containersKey, exact: true });
        }
        qc.invalidateQueries({ queryKey: containerUpdatesKey, exact: true });
        if (!mounted.current) return;
        const { ok, failed } = summarize(results);
        if (failed) toast.error(`${failed} container update${failed === 1 ? "" : "s"} failed`, `${ok} of ${results.length} succeeded`);
        else toast.ok(`Updated ${ok} container${ok === 1 ? "" : "s"}`);
      } finally {
        busyRef.current = false;
      }
    },
    [qc],
  );

  const stop = useCallback(() => {
    stopRef.current = true;
    setStopping(true);
  }, []);
  const dismiss = useCallback(() => {
    if (!busyRef.current) setItems(null);
  }, []);

  return { items, active: isActive(items), stopping, start, stop, dismiss };
}
