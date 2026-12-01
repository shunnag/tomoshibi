// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Feature folder "map": map chart, location and photo tiles (M3 U4e).
// Owner rule: one implementer per feature folder at a time. Shared code goes to
// src/app (shell), src/api (generated types, fetch helpers) or src/i18n.
// The components are loaded lazily by charts/ChartView (Leaflet is only
// downloaded when a map is shown); import them from their modules.
export { photoSrc } from "./photoUrl";
