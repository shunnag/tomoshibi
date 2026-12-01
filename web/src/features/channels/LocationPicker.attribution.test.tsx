// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { LocationPicker } from "./LocationPicker";

describe("location picker map", () => {
  afterEach(cleanup);

  it("shows map.attribution as text, never as markup", () => {
    const { container } = render(
      <LocationPicker
        lat={null}
        lng={null}
        label="map"
        center={null}
        onPick={() => undefined}
        settings={{
          tiles: "custom",
          tileUrl: "https://tiles.example.invalid/{z}/{x}/{y}.png",
          attribution: '<img src="x" data-injected="1"> <b>bold</b>',
          maxZoom: 19,
          defaultCenter: "",
        }}
      />,
    );
    const attribution = container.querySelector(".leaflet-control-attribution");
    expect(attribution).not.toBeNull();
    expect(attribution?.querySelector("img, b, [data-injected]")).toBeNull();
    expect(attribution?.textContent).toContain('<img src="x" data-injected="1"> <b>bold</b>');
  });
});
