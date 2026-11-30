// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { photoSrc } from "./photoUrl";

describe("photoSrc", () => {
  it("turns Google Drive file links into the image URL of the file", () => {
    expect(photoSrc("https://drive.google.com/file/d/AbC-12_x/view?usp=sharing")).toBe(
      "https://drive.google.com/thumbnail?id=AbC-12_x&sz=w2000",
    );
    expect(photoSrc("https://drive.google.com/open?id=AbC-12_x")).toBe(
      "https://drive.google.com/thumbnail?id=AbC-12_x&sz=w2000",
    );
  });

  it("asks Dropbox for the raw file", () => {
    expect(photoSrc("https://www.dropbox.com/s/abc/garden.jpg?dl=0")).toBe(
      "https://www.dropbox.com/s/abc/garden.jpg?raw=1",
    );
    expect(photoSrc("https://www.dropbox.com/scl/fi/abc/garden.jpg?rlkey=k1&dl=0")).toBe(
      "https://www.dropbox.com/scl/fi/abc/garden.jpg?rlkey=k1&raw=1",
    );
  });

  it("takes the image out of Flickr embed code", () => {
    const embed =
      '<a data-flickr-embed="true" href="https://www.flickr.com/photos/example/1/" title="garden">' +
      '<img src="https://live.staticflickr.com/1/1_example_c.jpg" width="800" height="600" alt="garden"/></a>' +
      '<script async src="//embedr.flickr.com/assets/client-code.js" charset="utf-8"></script>';
    expect(photoSrc(embed)).toBe("https://live.staticflickr.com/1/1_example_c.jpg");
  });

  it("keeps direct https URLs and paths of this instance", () => {
    expect(photoSrc(" https://example.invalid/p.png ")).toBe("https://example.invalid/p.png");
    expect(photoSrc("/assets/photo.svg")).toBe("/assets/photo.svg");
  });

  it("refuses everything else", () => {
    for (const bad of [
      "",
      "http://example.invalid/p.png",
      "javascript:alert(1)",
      "data:image/png;base64,AAAA",
      "//example.invalid/p.png",
      "not a link",
      '<img src="http://example.invalid/p.png">',
    ]) {
      expect(photoSrc(bad), bad).toBeNull();
    }
    expect(photoSrc(undefined)).toBeNull();
  });
});
