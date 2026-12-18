// SPDX-License-Identifier: AGPL-3.0-only
import type { Container } from "@/features/containers/types";

export type ItemState = "pending" | "running" | "updated" | "current" | "failed" | "skipped";

export interface RunItem {
  c: Container;
  state: ItemState;
  stage?: string;
  progress?: number;
  error?: string;
}

/** Combined progress of a queue, 0 to 1: finished items plus the running one's share. */
export function overallProgress(items: RunItem[]): number {
  if (items.length === 0) return 0;
  const finished = items.filter((i) => i.state !== "pending" && i.state !== "running").length;
  const cur = items.find((i) => i.state === "running");
  const part = cur && (cur.progress ?? -1) >= 0 ? cur.progress! : 0;
  return (finished + part) / items.length;
}

/** Whether any item still waits or runs. */
export function isActive(items: RunItem[] | null): boolean {
  return !!items && items.some((i) => i.state === "pending" || i.state === "running");
}

export function summarize(items: RunItem[]): { ok: number; failed: number } {
  return {
    ok: items.filter((i) => i.state === "updated" || i.state === "current").length,
    failed: items.filter((i) => i.state === "failed").length,
  };
}
