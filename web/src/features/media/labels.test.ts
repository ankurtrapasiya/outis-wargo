// SPDX-License-Identifier: AGPL-3.0-only
// Run: cd web && node --test src/features/media/labels.test.ts
import { test } from "node:test";
import assert from "node:assert/strict";
import { addedDetail, mediaEpisode, mediaLabel, groupWatched, newestFirst, providerName } from "./labels.ts";

test("mediaEpisode formats season and episode, empty when a number is missing", () => {
  assert.equal(mediaEpisode({ parentIndex: 2, index: 4 }), "S2 E4");
  assert.equal(mediaEpisode({ index: 4 }), "");
});

test("mediaLabel covers movie, episode and track", () => {
  assert.equal(mediaLabel({ type: "movie", title: "Heat", year: 1995 }), "Heat (1995)");
  assert.equal(mediaLabel({ type: "episode", title: "Hello", grandparentTitle: "Severance", parentIndex: 2, index: 3 }), "Severance · S2 E3");
  assert.equal(mediaLabel({ type: "track", title: "Intro", grandparentTitle: "The xx" }), "The xx · Intro");
});

test("providerName maps known ids and falls back to the id", () => {
  assert.equal(providerName("plex"), "Plex");
  assert.equal(providerName("jellyfin"), "Jellyfin");
  assert.equal(providerName("other"), "other");
});

test("newestFirst merges providers and groupWatched keeps providers apart", () => {
  const ep = (provider: string, key: string, at: number) => ({ provider, key, type: "episode", title: key, grandparentTitle: "Severance", user: "a", at });
  const merged = newestFirst([ep("plex", "plex:1", 100), ep("jellyfin", "jellyfin:1", 90), ep("plex", "plex:2", 80), ep("plex", "plex:3", 95)]);
  assert.deepEqual(merged.map((m) => m.key), ["plex:1", "plex:3", "jellyfin:1", "plex:2"]);
  const groups = groupWatched(merged);
  assert.deepEqual(groups.map((g) => g.episodes.map((e) => e.key)), [["plex:1", "plex:3"], ["jellyfin:1"], ["plex:2"]]);
});

test("addedDetail counts a grouped show's new episodes, Plex labels unchanged", () => {
  const show = (provider: string, leafCount?: number) => ({ provider, key: "k", type: "show", title: "Andor", at: 1, leafCount });
  assert.equal(addedDetail(show("jellyfin", 3)), "3 new episodes");
  assert.equal(addedDetail(show("jellyfin", 1)), "1 new episode");
  assert.equal(addedDetail(show("jellyfin")), "New show");
  // Plex's leafCount on a show is every episode it has, not the new ones.
  assert.equal(addedDetail(show("plex", 30)), "New show");
  assert.equal(addedDetail({ provider: "plex", key: "k", type: "season", title: "Season 2", at: 1, leafCount: 1 }), "New season · 1 episode");
  assert.equal(addedDetail({ provider: "plex", key: "k", type: "movie", title: "Heat", at: 1 }), "Movie");
});

