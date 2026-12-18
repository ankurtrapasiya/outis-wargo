// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { test } from "node:test";
import { isActive, overallProgress, summarize, type RunItem } from "./containerRun.ts";

const it = (state: RunItem["state"], progress?: number): RunItem => ({ c: {} as RunItem["c"], state, progress });

test("overallProgress", () => {
  assert.equal(overallProgress([]), 0);
  assert.equal(overallProgress([it("updated"), it("pending")]), 0.5);
  assert.equal(overallProgress([it("updated"), it("running", 0.5)]), 0.75);
  assert.equal(overallProgress([it("running", -1), it("pending")]), 0);
});

test("isActive", () => {
  assert.equal(isActive(null), false);
  assert.equal(isActive([it("updated"), it("failed")]), false);
  assert.equal(isActive([it("updated"), it("pending")]), true);
});

test("summarize", () => {
  assert.deepEqual(summarize([it("updated"), it("current"), it("failed"), it("skipped")]), { ok: 2, failed: 1 });
});
