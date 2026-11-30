// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import L from "leaflet";
import "leaflet/dist/leaflet.css";
import { useEffect, useRef } from "react";
import type { Schemas } from "../../api";
import styles from "./ChannelSettingsPage.module.css";

type MapSettings = NonNullable<Schemas["Meta"]["map"]>;

/** parseCenter reads map.default_center ("lat,lng"); null when unset or malformed. */
export function parseCenter(s: string | undefined): [number, number] | null {
  const m = /^\s*(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)\s*$/.exec(s ?? "");
  if (!m) {
    return null;
  }
  const lat = Number(m[1]);
  const lng = Number(m[2]);
  return Math.abs(lat) <= 90 && Math.abs(lng) <= 180 ? [lat, lng] : null;
}

/**
 * escapeHtml makes a stored text safe for Leaflet's attribution control,
 * which inserts it as markup (DESIGN 11.4: no stored value is rendered as
 * HTML).
 */
export function escapeHtml(s: string): string {
  return s.replace(/[&<>"']/g, (c) => "&#" + String(c.charCodeAt(0)) + ";");
}

/** graticuleStep is the spacing in degrees of the coordinate grid for a span of degrees. */
export function graticuleStep(span: number): number {
  const steps = [30, 10, 5, 2, 1, 0.5, 0.2, 0.1, 0.05, 0.02, 0.01, 0.005, 0.002, 0.001];
  return steps.find((s) => span / s >= 4) ?? 0.001;
}

/**
 * LocationPicker is the map of the channel settings (SPEC 4.4): a click
 * places the marker, the marker can be dragged, and both fill the
 * latitude and longitude inputs (the keyboard way to set the location).
 * Tiles follow the instance settings; without tiles (map.tiles = none) the
 * map shows a coordinate grid and a scale bar.
 */
export function LocationPicker({
  lat,
  lng,
  settings,
  label,
  onPick,
  center,
}: {
  lat: number | null;
  lng: number | null;
  settings: MapSettings | undefined;
  label: string;
  onPick: (lat: number, lng: number) => void;
  /** a position to show (geolocation), without choosing it */
  center: [number, number] | null;
}) {
  const el = useRef<HTMLDivElement>(null);
  const map = useRef<L.Map | null>(null);
  const marker = useRef<L.Marker | null>(null);
  const pick = useRef(onPick);
  useEffect(() => {
    pick.current = onPick;
  });
  const initial = useRef({ lat, lng, settings });

  useEffect(() => {
    const node = el.current;
    if (!node) {
      return;
    }
    const s = initial.current.settings;
    const tiles = s?.tiles ?? "none";
    const start = initial.current;
    const home = parseCenter(s?.defaultCenter);
    const m = L.map(node, {
      attributionControl: tiles !== "none",
      zoomControl: true,
      keyboard: true,
    });
    if (start.lat !== null && start.lng !== null) {
      m.setView([start.lat, start.lng], 12);
    } else if (home) {
      m.setView(home, 12);
    } else {
      m.setView([20, 0], 2);
    }
    if (tiles !== "none" && s?.tileUrl) {
      L.tileLayer(s.tileUrl, {
        maxZoom: s.maxZoom ?? 19,
        attribution: escapeHtml(s.attribution ?? ""),
      }).addTo(m);
    } else {
      const grid = L.layerGroup().addTo(m);
      const draw = () => {
        grid.clearLayers();
        const b = m.getBounds();
        const step = graticuleStep(Math.max(b.getNorth() - b.getSouth(), 1e-6));
        const opts = { className: styles.graticule, interactive: false, weight: 1 };
        for (let y = Math.ceil(b.getSouth() / step) * step; y <= b.getNorth(); y += step) {
          L.polyline(
            [
              [y, b.getWest()],
              [y, b.getEast()],
            ],
            opts,
          ).addTo(grid);
        }
        for (let x = Math.ceil(b.getWest() / step) * step; x <= b.getEast(); x += step) {
          L.polyline(
            [
              [b.getSouth(), x],
              [b.getNorth(), x],
            ],
            opts,
          ).addTo(grid);
        }
      };
      m.on("moveend zoomend", draw);
      draw();
    }
    L.control.scale().addTo(m);
    m.on("click", (e: L.LeafletMouseEvent) => {
      pick.current(e.latlng.lat, e.latlng.lng);
    });
    map.current = m;
    return () => {
      m.remove();
      map.current = null;
      marker.current = null;
    };
  }, []);

  useEffect(() => {
    const m = map.current;
    if (!m) {
      return;
    }
    if (lat === null || lng === null) {
      marker.current?.remove();
      marker.current = null;
      return;
    }
    if (marker.current) {
      marker.current.setLatLng([lat, lng]);
      return;
    }
    const mk = L.marker([lat, lng], {
      draggable: true,
      keyboard: false,
      icon: L.divIcon({ className: styles.marker, iconSize: [18, 18], iconAnchor: [9, 9] }),
    }).addTo(m);
    mk.on("dragend", () => {
      const p = mk.getLatLng();
      pick.current(p.lat, p.lng);
    });
    marker.current = mk;
    if (!m.getBounds().contains([lat, lng])) {
      m.setView([lat, lng], Math.max(m.getZoom(), 10));
    }
  }, [lat, lng]);

  useEffect(() => {
    if (center) {
      map.current?.setView(center, 13);
    }
  }, [center]);

  return (
    <div
      ref={el}
      className={styles.map}
      role="group"
      aria-label={label}
      data-testid="location-map"
    />
  );
}
