// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Pure layout arithmetic of the board editor (SPEC 4.5): a 12-column grid
// of square cells; per-tile left, top and width; one tile height per board.

/** Rect is the stored position of a tile in grid cells. */
export interface Rect {
  left: number;
  top: number;
  width: number;
}

export const gridColumns = 12;
export const minTileWidth = 2;
export const minChartHeight = 2;
export const maxChartHeight = 24;
export const maxTileTop = 1000;
export const defaultTileWidth = 4;

function clamp(v: number, lo: number, hi: number): number {
  return Math.min(Math.max(v, lo), hi);
}

/** clampRect keeps a tile on the grid: width 2..12, inside columns 1..12, top 0..1000. */
export function clampRect(r: Rect): Rect {
  const width = clamp(Math.round(r.width), minTileWidth, gridColumns);
  return {
    left: clamp(Math.round(r.left), 0, gridColumns - width),
    top: clamp(Math.round(r.top), 0, maxTileTop),
    width,
  };
}

/** clampHeight keeps the board's tile height in 2..24 cells. */
export function clampHeight(h: number): number {
  return clamp(Math.round(h), minChartHeight, maxChartHeight);
}

/** moveBy moves a tile by whole cells, stopping at the edges. */
export function moveBy(r: Rect, dx: number, dy: number): Rect {
  return clampRect({ left: r.left + dx, top: r.top + dy, width: r.width });
}

/**
 * resizeBy changes a tile's width (never past column 12) and the board's
 * tile height (SPEC 4.5: a resize sets the height of every tile).
 */
export function resizeBy(
  r: Rect,
  height: number,
  dw: number,
  dh: number,
): { rect: Rect; height: number } {
  return {
    rect: { ...r, width: clamp(r.width + dw, minTileWidth, gridColumns - r.left) },
    height: clampHeight(height + dh),
  };
}

/** cells converts a pointer movement in pixels to whole cells of size pitch. */
export function cells(px: number, pitch: number): number {
  if (!(pitch > 0)) {
    return 0;
  }
  const v = Math.round(px / pitch);
  return v === 0 ? 0 : v; // no -0
}

/**
 * pitchOf is the distance between the starts of two neighbouring cells of a
 * grid of the given width and gap (the cells are square).
 */
export function pitchOf(width: number, gap: number): number {
  return (width + gap) / gridColumns;
}

/**
 * firstFree returns the first position, row by row and left to right,
 * where a tile of width w fits without overlapping the tiles (all of
 * height h); below every tile when no gap fits. The server uses the same
 * rule when a chart is created without a position.
 */
export function firstFree(tiles: readonly Rect[], w: number, h: number): Rect {
  const width = clamp(w, minTileWidth, gridColumns);
  const bottom = tiles.reduce((m, t) => Math.max(m, t.top + h), 0);
  for (let top = 0; top < bottom; top++) {
    for (let left = 0; left + width <= gridColumns; left++) {
      const free = tiles.every(
        (t) =>
          !(left < t.left + t.width && t.left < left + width && top < t.top + h && t.top < top + h),
      );
      if (free) {
        return { left, top, width };
      }
    }
  }
  return { left: 0, top: bottom, width };
}

/** sameRect reports whether two positions are equal. */
export function sameRect(a: Rect, b: Rect): boolean {
  return a.left === b.left && a.top === b.top && a.width === b.width;
}

/**
 * keyGesture maps an arrow key on a tile handle to a gesture: arrows move by
 * one cell, Shift+arrows (or arrows on the resize handle) change the width
 * (left, right) and the board's tile height (up, down). Other keys: null.
 */
export function keyGesture(
  key: string,
  resize: boolean,
  r: Rect,
  height: number,
): { rect: Rect; height: number } | null {
  const d: Record<string, [number, number]> = {
    ArrowLeft: [-1, 0],
    ArrowRight: [1, 0],
    ArrowUp: [0, -1],
    ArrowDown: [0, 1],
  };
  const v = d[key];
  if (!v) {
    return null;
  }
  return resize ? resizeBy(r, height, v[0], v[1]) : { rect: moveBy(r, v[0], v[1]), height };
}
