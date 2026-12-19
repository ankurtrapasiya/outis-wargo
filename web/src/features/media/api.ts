// SPDX-License-Identifier: AGPL-3.0-only
import { useQuery } from "@tanstack/react-query";
import { api, qs } from "@/lib/api";

export interface MediaSession {
  /** Media server id: "plex", "jellyfin". */
  provider: string;
  sessionKey?: string;
  /** Namespaced, like "plex:123". */
  itemKey?: string;
  showKey?: string;
  type: string;
  title: string;
  parentTitle?: string;
  grandparentTitle?: string;
  parentIndex?: number;
  index?: number;
  year?: number;
  /** Milliseconds. */
  viewOffset: number;
  duration: number;
  user?: string;
  player?: string;
  product?: string;
  state: "playing" | "paused" | "buffering" | string;
  local: boolean;
  decision: "transcode" | "directstream" | "directplay";
  thumb?: string;
}

export interface MediaItem {
  provider: string;
  /** Namespaced, like "plex:123". */
  key: string;
  type: string;
  title: string;
  parentTitle?: string;
  grandparentTitle?: string;
  parentIndex?: number;
  index?: number;
  year?: number;
  leafCount?: number;
  /** viewedAt (history) or addedAt (recent), unix seconds. */
  at: number;
  user?: string;
  thumb?: string;
}

export interface MediaActivity {
  sessions: MediaSession[];
  history: MediaItem[];
  recent: MediaItem[];
  /** Per-section errors when only part of the data could be loaded, keyed "<provider>.<section>" (sections: sessions, history, recent). */
  errors?: Record<string, string>;
  /** What a section that loaded leaves out (not a failure), keyed like errors. */
  notes?: Record<string, string>;
  /** Each provider's web app, when its configured address is not a loopback one. */
  webUrls?: Record<string, string>;
  /** Providers whose recent additions may be missing older ones. */
  recentTruncated?: Record<string, boolean>;
  updatedAt: string;
}

export const mediaActivityKey = ["media", "activity"] as const;

/** GET /api/media/activity: polled every 15 s while something plays, else every minute. */
export function useMediaActivity({ enabled = true }: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: mediaActivityKey,
    queryFn: () => api.get<MediaActivity>("/api/media/activity"),
    enabled,
    refetchInterval: (q) => (q.state.data?.sessions.length ? 15_000 : 60_000),
    retry: false,
  });
}

/** Poster proxied (and resized) by Wargo; the browser never sees the token. */
export function mediaThumb(provider: string, path: string, width = 80): string {
  return `/api/media/thumb${qs({ provider, path, w: width })}`;
}

export const mediaDecision: Record<MediaSession["decision"], string> = {
  transcode: "Transcoding",
  directstream: "Direct stream",
  directplay: "Direct play",
};
