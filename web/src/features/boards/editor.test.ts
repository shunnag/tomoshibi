// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { cells, clampRect, firstFree, keyGesture, moveBy, pitchOf, resizeBy } from "./editor";

describe("board editor arithmetic", () => {
  it("keeps tiles on the 12-column grid", () => {
    expect(clampRect({ left: 11, top: -3, width: 4 })).toEqual({ left: 8, top: 0, width: 4 });
    expect(clampRect({ left: 0, top: 2, width: 1 })).toEqual({ left: 0, top: 2, width: 2 });
    expect(clampRect({ left: 3, top: 0, width: 20 })).toEqual({ left: 0, top: 0, width: 12 });
  });

  it("moves by whole cells and stops at the edges", () => {
    expect(moveBy({ left: 4, top: 1, width: 4 }, 1, 2)).toEqual({ left: 5, top: 3, width: 4 });
    expect(moveBy({ left: 8, top: 0, width: 4 }, 3, -1)).toEqual({ left: 8, top: 0, width: 4 });
  });

  it("resizes the width up to column 12 and the board height within 2..24", () => {
    expect(resizeBy({ left: 6, top: 0, width: 4 }, 3, 5, 1)).toEqual({
      rect: { left: 6, top: 0, width: 6 },
      height: 4,
    });
    expect(resizeBy({ left: 0, top: 0, width: 2 }, 2, -1, -1)).toEqual({
      rect: { left: 0, top: 0, width: 2 },
      height: 2,
    });
  });

  it("converts pixels to cells with the pitch of square cells", () => {
    const pitch = pitchOf(1192, 8); // 100 px per cell
    expect(pitch).toBe(100);
    expect(cells(149, pitch)).toBe(1);
    expect(cells(151, pitch)).toBe(2);
    expect(cells(-49, pitch)).toBe(0);
    expect(Object.is(cells(-10, pitch), -0)).toBe(false);
    expect(cells(10, 0)).toBe(0);
  });

  it("finds the first free area like the server", () => {
    const tiles = [
      { left: 0, top: 0, width: 4 },
      { left: 4, top: 0, width: 8 },
    ];
    expect(firstFree(tiles, 4, 3)).toEqual({ left: 0, top: 3, width: 4 });
    expect(firstFree([{ left: 0, top: 0, width: 4 }], 4, 3)).toEqual({ left: 4, top: 0, width: 4 });
    expect(firstFree([], 4, 3)).toEqual({ left: 0, top: 0, width: 4 });
  });

  it("maps arrow keys to moves and Shift+arrows to resizes", () => {
    const r = { left: 2, top: 2, width: 4 };
    expect(keyGesture("ArrowLeft", false, r, 3)).toEqual({
      rect: { left: 1, top: 2, width: 4 },
      height: 3,
    });
    expect(keyGesture("ArrowDown", true, r, 3)).toEqual({ rect: r, height: 4 });
    expect(keyGesture("ArrowRight", true, r, 3)).toEqual({ rect: { ...r, width: 5 }, height: 3 });
    expect(keyGesture("Enter", false, r, 3)).toBeNull();
  });
});
