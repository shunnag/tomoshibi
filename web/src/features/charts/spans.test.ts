// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { onSpans, stateSpans } from "./spans";

describe("onSpans (timeline)", () => {
  it("starts at the first sample at or above the threshold and ends at the next one below", () => {
    expect(
      onSpans(
        [
          [1, 0],
          [2, 1],
          [3, 1],
          [4, 0],
          [5, 0.5],
          [6, 0.4],
        ],
        0.5,
      ),
    ).toEqual([
      [2, 4],
      [5, 6],
    ]);
  });

  it("ends a span that is still on at the last sample", () => {
    expect(
      onSpans(
        [
          [1, 1],
          [2, 1],
        ],
        0.5,
      ),
    ).toEqual([[1, 2]]);
    expect(onSpans([[1, 3]], 2)).toEqual([[1, 1]]);
    expect(onSpans([], 0.5)).toEqual([]);
  });
});

describe("stateSpans (state)", () => {
  it("lasts from a sample until the state changes; 0 draws nothing", () => {
    expect(
      stateSpans([
        [1, 9],
        [2, 9.7],
        [3, 10],
        [4, 0],
        [5, 0],
        [6, 65],
        [7, 65],
      ]),
    ).toEqual([
      [1, 3, 9],
      [3, 4, 10],
      [6, 7, 65],
    ]);
  });

  it("draws nothing for values below 1 or not finite", () => {
    expect(
      stateSpans([
        [1, 0.5],
        [2, -1],
        [3, Number.NaN],
      ]),
    ).toEqual([]);
  });
});
