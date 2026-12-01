// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Multipart upload beside call(): the data import sends its file as
// multipart/form-data (the only native-API request that is not JSON). The
// header X-Tomoshibi-Request: 1 is sent as on every state-changing call.
import { API_BASE, ApiError, type Schemas } from "./client";

/** postForm posts form to an /api/t1 path and returns the JSON answer. */
export async function postForm<T>(path: string, form: FormData, signal?: AbortSignal): Promise<T> {
  const init: RequestInit = {
    method: "POST",
    credentials: "same-origin",
    headers: { Accept: "application/json", "X-Tomoshibi-Request": "1" },
    body: form,
  };
  if (signal) {
    init.signal = signal;
  }
  let resp: Response;
  try {
    resp = await fetch(API_BASE + path, init);
  } catch (err) {
    if (err instanceof DOMException && err.name === "AbortError") {
      throw err;
    }
    throw new ApiError(0, { code: "network" });
  }
  const type = resp.headers.get("Content-Type") ?? "";
  if (!resp.ok) {
    let problem: Partial<Schemas["Problem"]> = {};
    if (type.includes("json")) {
      try {
        problem = (await resp.json()) as Partial<Schemas["Problem"]>;
      } catch {
        problem = {};
      }
    }
    const ra = Number.parseInt(resp.headers.get("Retry-After") ?? "", 10);
    throw new ApiError(resp.status, problem, Number.isFinite(ra) ? ra : undefined);
  }
  return (await resp.json()) as T;
}
