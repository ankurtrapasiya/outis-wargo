// SPDX-License-Identifier: AGPL-3.0-only
import type { MediaItem } from "./api";

/** Display names for provider ids; an unknown id is shown as is. */
const providerNames: Record<string, string> = { plex: "Plex", jellyfin: "Jellyfin" };
export const providerName = (id: string) => providerNames[id] ?? id;

/** "S2 E3", or "" when the season or episode number is unknown. */
export function mediaEpisode(m: { parentIndex?: number; index?: number }): string {
  return m.parentIndex != null && m.index != null ? `S${m.parentIndex} E${m.index}` : "";
}

/** "Severance · S2 E3", "Heat (1995)", "Carrie · Season 1". */
export function mediaLabel(m: { type: string; title: string; parentTitle?: string; grandparentTitle?: string; parentIndex?: number; index?: number; year?: number }): string {
  switch (m.type) {
    case "episode":
      return [m.grandparentTitle || m.title, mediaEpisode(m)].filter(Boolean).join(" · ");
    case "season":
      return [m.parentTitle, m.title].filter(Boolean).join(" · ");
    case "track":
      return [m.grandparentTitle, m.title].filter(Boolean).join(" · ");
    case "album":
      return [m.parentTitle, m.title].filter(Boolean).join(" · ");
    case "movie":
      return m.year ? `${m.title} (${m.year})` : m.title;
  }
  return m.title || m.grandparentTitle || "Untitled";
}

/**
 * The detail line of a recently added item. A show grouped with a count of
 * leaves (Jellyfin) is its new episodes; Plex's count on a show is every
 * episode it has, so a Plex show stays "New show".
 */
export function addedDetail(r: MediaItem): string {
  switch (r.type) {
    case "movie":
      return "Movie";
    case "season":
      return r.leafCount ? `New season · ${r.leafCount} episode${r.leafCount === 1 ? "" : "s"}` : "New season";
    case "show":
      return r.leafCount && r.provider !== "plex" ? `${r.leafCount} new episode${r.leafCount === 1 ? "" : "s"}` : "New show";
    case "episode":
      return r.title ? `Episode · ${r.title}` : "Episode";
    case "album":
      return "Album";
    case "track":
      return "Track";
  }
  return r.type;
}

/** Items from every provider, newest first (stable for equal times). */
export const newestFirst = (items: MediaItem[]): MediaItem[] => [...items].sort((a, b) => b.at - a.at);

/** Recently watched, with back-to-back episodes of one show (same viewer, same server) as one entry. */
export interface Watched {
  item: MediaItem;
  /** Episodes in this entry, newest first. */
  episodes: MediaItem[];
}

export function groupWatched(history: MediaItem[]): Watched[] {
  const out: Watched[] = [];
  for (const h of history) {
    const prev = out[out.length - 1];
    if (
      prev &&
      h.type === "episode" &&
      prev.item.type === "episode" &&
      h.provider === prev.item.provider &&
      h.grandparentTitle &&
      h.grandparentTitle === prev.item.grandparentTitle &&
      h.user === prev.item.user
    ) {
      prev.episodes.push(h);
    } else {
      out.push({ item: h, episodes: [h] });
    }
  }
  return out;
}
