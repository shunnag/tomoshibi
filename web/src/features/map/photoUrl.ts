// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

/**
 * photoSrc turns a stored channel photo link into the URL an <img> loads
 * (SPEC 4.10): a Google Drive file link (".../file/d/<id>/view..." or
 * "...open?id=<id>") becomes Drive's image URL for that id, Flickr embed
 * code becomes the image URL inside it, a Dropbox share link with "dl=0"
 * gets "raw=1" instead; any other https URL and a path of this instance
 * ("/...", local uploads) are used as they are. Anything else (other
 * schemes, malformed links) is refused with null.
 */
export function photoSrc(link: string | undefined): string | null {
  const s = (link ?? "").trim();
  if (s === "") {
    return null;
  }
  if (s.startsWith("<")) {
    // Embed code (Flickr): the https image URL of its <img>.
    const m = /<img\b[^>]*\bsrc\s*=\s*["'](https:\/\/[^"'\s<>]+)["']/i.exec(s);
    return m?.[1] ? photoSrc(m[1].replace(/&amp;/g, "&")) : null;
  }
  if (s.startsWith("/") && !s.startsWith("//") && !s.startsWith("/\\")) {
    return s;
  }
  let u: URL;
  try {
    u = new URL(s);
  } catch {
    return null;
  }
  if (u.protocol !== "https:") {
    return null;
  }
  const host = u.hostname.toLowerCase();
  if (host === "drive.google.com" || host === "docs.google.com") {
    const id = /\/file\/d\/([\w-]+)/.exec(u.pathname)?.[1] ?? u.searchParams.get("id");
    if (id && /^[\w-]+$/.test(id)) {
      return "https://drive.google.com/thumbnail?id=" + id + "&sz=w2000";
    }
    return u.toString();
  }
  if ((host === "www.dropbox.com" || host === "dropbox.com") && u.searchParams.get("dl") === "0") {
    u.search = u.search.replace(/([?&])dl=0(?=&|$)/, "$1raw=1");
    return u.toString();
  }
  return u.toString();
}
