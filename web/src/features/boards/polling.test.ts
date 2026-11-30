// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { mergeSeries, nextPollDelay, type Row } from "./polling";

const s = 1000;

describe("nextPollDelay", () => {
  it("uses the slow bound without rows", () => {
    expect(nextPollDelay([], 0, 5, 300)).toBe(300 * s);
  });

  it("without an estimate, waits as long as the newest row is old", () => {
    // A first point that just arrived: poll soon for the second one.
    expect(nextPollDelay([1000], 2000, 5, 300)).toBe(5 * s);
    expect(nextPollDelay([0, 0], 40 * s, 5, 300)).toBe(40 * s);
    expect(nextPollDelay([0], 4000 * s, 5, 300)).toBe(300 * s);
  });

  it("polls shortly after the next expected arrival", () => {
    const ts = [0, 60 * s, 120 * s, 180 * s];
    expect(nextPollDelay(ts, 190 * s, 5, 300)).toBe(51 * s);
  });

  it("uses the median, so one late point does not skew it", () => {
    const ts = [0, 60 * s, 120 * s, 400 * s, 460 * s];
    expect(nextPollDelay(ts, 460 * s, 5, 300)).toBe(61 * s);
  });

  it("never goes below the fast bound", () => {
    expect(nextPollDelay([0, 1 * s, 2 * s, 3 * s], 3 * s, 5, 300)).toBe(5 * s);
  });

  it("backs off while the sender is overdue, up to the slow bound", () => {
    const ts = [0, 10 * s, 20 * s];
    expect(nextPollDelay(ts, 40 * s, 5, 300)).toBe(10 * s);
    expect(nextPollDelay(ts, 130 * s, 5, 300)).toBe(100 * s);
    expect(nextPollDelay(ts, 9999 * s, 5, 300)).toBe(300 * s);
  });
});

function row(ts: number, seq: number, v = 0): Row {
  return { ts, seq, created: new Date(ts).toISOString(), values: { d1: v } };
}

describe("mergeSeries", () => {
  it("adds new rows, keeps the newest n and the highest lastSeq", () => {
    const prev = { rows: [row(30, 3), row(20, 2), row(10, 1)], lastSeq: 3 };
    const inc = { rows: [row(40, 4)], lastSeq: 4 };
    const m = mergeSeries(prev, inc, 3, 99);
    expect(m.rows?.map((r) => r.seq)).toEqual([4, 3, 2]);
    expect(m.lastSeq).toBe(4);
    expect(m.fetchedAt).toBe(99);
  });

  it("places late rows by time and drops duplicates", () => {
    const prev = { rows: [row(30, 3), row(10, 1)], lastSeq: 3 };
    const inc = { rows: [row(20, 5), row(30, 3)], lastSeq: 5 };
    expect(mergeSeries(prev, inc, 10).rows?.map((r) => r.seq)).toEqual([3, 5, 1]);
  });

  it("keeps what the window read carried besides rows", () => {
    const prev = {
      rows: [row(10, 1)],
      lastSeq: 1,
      thresholds: { d1: 2.5 },
      location: [139.7, 35.6],
      photo: "https://example.invalid/p.jpg",
    };
    const m = mergeSeries(prev, { rows: [row(20, 2)], lastSeq: 2 }, 10);
    expect(m.thresholds).toEqual({ d1: 2.5 });
    expect(m.location).toEqual([139.7, 35.6]);
    expect(m.photo).toBe("https://example.invalid/p.jpg");
    expect(m.rows?.map((r) => r.seq)).toEqual([2, 1]);
  });

  it("returns a new object even without new rows", () => {
    const prev = { rows: [row(10, 1)], lastSeq: 1 };
    const m = mergeSeries(prev, { rows: [], lastSeq: 1 }, 10);
    expect(m).not.toBe(prev);
    expect(m.rows).toEqual(prev.rows);
  });
});
