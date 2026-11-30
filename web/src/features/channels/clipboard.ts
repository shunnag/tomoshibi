// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
/**
 * copyText copies text to the clipboard. The asynchronous Clipboard API
 * exists only in secure contexts (HTTPS or localhost); on a plain-HTTP LAN
 * address, the documented quick start, it falls back to a hidden text
 * area and the copy command. Returns false when neither works.
 */
export async function copyText(text: string): Promise<boolean> {
  if (window.isSecureContext && "clipboard" in navigator) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // fall through to the legacy path
    }
  }
  const area = document.createElement("textarea");
  area.value = text;
  area.setAttribute("readonly", "");
  area.className = "visually-hidden";
  const previous = document.activeElement;
  document.body.appendChild(area);
  area.focus();
  area.select();
  let ok: boolean;
  try {
    // eslint-disable-next-line @typescript-eslint/no-deprecated -- the only option outside secure contexts
    ok = document.execCommand("copy");
  } catch {
    ok = false;
  }
  area.remove();
  // Give the focus back to the control that asked (keyboard users).
  if (previous instanceof HTMLElement) {
    previous.focus();
  }
  return ok;
}
