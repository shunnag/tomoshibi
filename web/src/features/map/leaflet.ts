// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Leaflet set-up shared by the map chart and the location tile: the tile
// layer of the instance settings (GET /meta map), or, with map.tiles =
// "none", a blank background with a latitude/longitude grid (DESIGN
// 12.5); a scale bar; markers drawn as our own DOM elements, so that they
// take keyboard focus and need no image files. Nothing here writes inline
// style attributes: positions and colours go through the CSSOM, which the
// Content Security Policy allows.
import L from "leaflet";
import "leaflet/dist/leaflet.css";
import type { Schemas } from "../../api";

export type MapSettings = Schemas["Meta"]["map"];

const osmUrl = "https://tile.openstreetmap.org/{z}/{x}/{y}.png";

/** escapeHtml makes a setting safe for Leaflet's attribution (written as HTML). */
export function escapeHtml(s: string): string {
  return s
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

/** offline reports whether maps are drawn without background tiles. */
export function offline(m: MapSettings | undefined): boolean {
  return !m || m.tiles === "none";
}

/** defaultCenter parses map.default_center ("lat,lng"); undefined when unset or malformed. */
export function defaultCenter(m: MapSettings | undefined): [number, number] | undefined {
  const parts = (m?.defaultCenter ?? "").split(",").map((x) => Number(x.trim()));
  const [lat, lng] = parts;
  if (parts.length !== 2 || lat === undefined || lng === undefined) {
    return undefined;
  }
  if (!Number.isFinite(lat) || !Number.isFinite(lng) || Math.abs(lat) > 90 || Math.abs(lng) > 180) {
    return undefined;
  }
  return [lat, lng];
}

const steps = [
  45, 30, 20, 10, 5, 2, 1, 0.5, 0.2, 0.1, 0.05, 0.02, 0.01, 0.005, 0.002, 0.001, 0.0005, 0.0002,
  0.0001,
];

/** gridStep picks a grid spacing in degrees that draws three to eight lines over a span. */
export function gridStep(spanDeg: number): number {
  for (const s of steps) {
    if (spanDeg / s >= 3) {
      return s;
    }
  }
  return steps[steps.length - 1] ?? 0.0001;
}

function decimals(step: number): number {
  return Math.max(0, Math.ceil(-Math.log10(step) - 1e-9));
}

/**
 * Graticule draws latitude and longitude lines with labels for the
 * offline mode; it is redrawn when the view changes.
 */
class Graticule {
  private readonly group = L.layerGroup();
  private readonly map: L.Map;

  constructor(map: L.Map) {
    this.map = map;
    this.group.addTo(map);
    map.on("moveend zoomend resize", this.draw);
    map.whenReady(this.draw);
  }

  private readonly draw = () => {
    this.group.clearLayers();
    const b = this.map.getBounds();
    if (!b.isValid()) {
      return;
    }
    const south = Math.max(-85, b.getSouth());
    const north = Math.min(85, b.getNorth());
    const west = b.getWest();
    const east = b.getEast();
    const step = gridStep(Math.min(north - south, east - west));
    const d = decimals(step);
    const line = {
      color: "currentColor",
      weight: 1,
      opacity: 0.35,
      interactive: false,
      className: "tm-grid",
    };
    for (let lat = Math.ceil(south / step) * step; lat <= north; lat += step) {
      L.polyline(
        [
          [lat, west],
          [lat, east],
        ],
        line,
      ).addTo(this.group);
      this.label(
        [lat, east],
        lat.toFixed(d) + "°",
        "tm-grid-label tm-grid-lat",
        [64, 14],
        [60, 14],
      );
    }
    for (let lng = Math.ceil(west / step) * step; lng <= east; lng += step) {
      L.polyline(
        [
          [south, lng],
          [north, lng],
        ],
        line,
      ).addTo(this.group);
      this.label(
        [north, lng],
        lng.toFixed(d) + "°",
        "tm-grid-label tm-grid-lng",
        [-3, -2],
        [60, 14],
      );
    }
  };

  private label(
    at: L.LatLngExpression,
    text: string,
    className: string,
    anchor: L.PointTuple,
    size: L.PointTuple,
  ) {
    L.marker(at, {
      interactive: false,
      keyboard: false,
      icon: L.divIcon({ className, html: escapeHtml(text), iconSize: size, iconAnchor: anchor }),
    }).addTo(this.group);
  }

  remove() {
    this.map.off("moveend zoomend resize", this.draw);
    this.group.remove();
  }
}

/**
 * createMap makes a Leaflet map in el with the instance's tiles or the
 * offline grid, a scale bar and no Leaflet logo prefix. The returned
 * function removes it.
 */
export function createMap(
  el: HTMLElement,
  settings: MapSettings | undefined,
  label: string,
): { map: L.Map; dispose: () => void } {
  const map = L.map(el, {
    zoomControl: true,
    attributionControl: true,
    keyboard: true,
    worldCopyJump: true,
  });
  map.attributionControl.setPrefix(false);
  const maxZoom = settings?.maxZoom && settings.maxZoom > 0 ? settings.maxZoom : 19;
  let grid: Graticule | undefined;
  if (offline(settings)) {
    el.classList.add("tm-offline");
    map.setMaxZoom(maxZoom);
    grid = new Graticule(map);
  } else {
    const url =
      settings?.tileUrl === undefined || settings.tileUrl === "" ? osmUrl : settings.tileUrl;
    L.tileLayer(url, {
      maxZoom,
      attribution: escapeHtml(settings?.attribution ?? ""),
      referrerPolicy: "no-referrer",
    }).addTo(map);
  }
  L.control.scale({ imperial: false }).addTo(map);
  el.setAttribute("aria-label", label);
  const ro = new ResizeObserver(() => {
    map.invalidateSize();
  });
  ro.observe(el);
  return {
    map,
    dispose: () => {
      ro.disconnect();
      grid?.remove();
      map.remove();
    },
  };
}

/** dotIcon is our marker: a round DOM element whose colour is set through the CSSOM. */
export function dotIcon(className: string): L.DivIcon {
  return L.divIcon({ className, iconSize: [16, 16], iconAnchor: [8, 8], popupAnchor: [0, -8] });
}

/** paint sets a marker's colour once its element exists. */
export function paint(m: L.Marker, color: string) {
  m.getElement()?.style.setProperty("--dot", color);
}

export { L };
