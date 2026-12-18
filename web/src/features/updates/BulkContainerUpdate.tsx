// SPDX-License-Identifier: AGPL-3.0-only
import { ArrowUpCircle, TriangleAlert } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Notice } from "@/components/ui/misc";
import { ContainerIcon } from "@/features/containers/ContainerIcon";
import type { Container } from "@/features/containers/types";

/** Confirmation before "Update all". Progress shows inline (ContainerRunPanel). */
export function BulkContainerUpdate({
  open,
  containers,
  onClose,
  onConfirm,
}: {
  open: boolean;
  containers: Container[];
  onClose: () => void;
  onConfirm: () => void;
}) {
  const n = containers.length;
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      title={`Update ${n} container${n === 1 ? "" : "s"}?`}
      description="Each container's image is pulled and the container is recreated with the same configuration, one at a time."
      size="md"
      footer={
        <>
          <Button autoFocus onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" icon={<ArrowUpCircle />} onClick={onConfirm}>
            Update all
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <Notice tone="warn" icon={<TriangleAlert />}>
          Containers <span className="font-medium text-fg">restart</span> while they update, so their services are briefly unavailable. A
          container that fails to start is rolled back to its previous version.
        </Notice>
        <ul className="divide-y divide-border rounded-md border border-border">
          {containers.map((c) => (
            <li key={c.id} className="flex min-w-0 items-center gap-2.5 px-2.5 py-2">
              <ContainerIcon c={c} size="sm" />
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm font-medium">{c.name}</div>
                <div className="truncate text-xs text-muted">
                  {c.imageRef}
                  {c.tag ? `:${c.tag}` : ""}
                </div>
              </div>
            </li>
          ))}
        </ul>
      </div>
    </Dialog>
  );
}
