// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, apiUrl, call } from "./client";

function respond(status: number, body: unknown, headers: Record<string, string> = {}) {
  const init: ResponseInit = { status, headers };
  return new Response(body === undefined ? null : JSON.stringify(body), init);
}

describe("apiUrl", () => {
  it("fills path parameters and skips empty query values", () => {
    expect(
      apiUrl("/channels/{ch}/export.csv", { ch: 7 }, { start: "2026-11-30", end: "", time: "utc" }),
    ).toBe("/api/t1/channels/7/export.csv?start=2026-11-30&time=utc");
  });

  it("refuses a missing path parameter", () => {
    expect(() => apiUrl("/boards/{id}")).toThrow();
  });
});

describe("call", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("sends the CSRF header and JSON body on state-changing calls", async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(respond(200, { kind: "full", expires: "x", user: null })),
    );
    vi.stubGlobal("fetch", fetchMock);
    await call("post", "/session", { body: { email: "a@example.invalid", password: "pw" } });
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    const headers = init.headers as Record<string, string>;
    expect(url).toBe("/api/t1/session");
    expect(init.method).toBe("POST");
    expect(init.credentials).toBe("same-origin");
    expect(headers["X-Tomoshibi-Request"]).toBe("1");
    expect(headers["Content-Type"]).toBe("application/json");
    expect(init.body).toBe(JSON.stringify({ email: "a@example.invalid", password: "pw" }));
  });

  it("does not send the CSRF header on GET", async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(respond(200, [], { "Content-Type": "application/json" })),
    );
    vi.stubGlobal("fetch", fetchMock);
    await call("get", "/channels");
    const init = (fetchMock.mock.calls[0] as unknown as [string, RequestInit])[1];
    expect((init.headers as Record<string, string>)["X-Tomoshibi-Request"]).toBeUndefined();
  });

  it("turns problem documents into ApiError", async () => {
    vi.stubGlobal("fetch", () =>
      Promise.resolve(
        respond(
          409,
          {
            type: "about:blank",
            title: "Conflict",
            status: 409,
            code: "quota_exceeded",
            limit: "maxCh",
            max: 8,
          },
          { "Content-Type": "application/problem+json" },
        ),
      ),
    );
    const err = await call("post", "/channels").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    const api = err as ApiError;
    expect([api.status, api.code, api.limit, api.max]).toEqual([409, "quota_exceeded", "maxCh", 8]);
  });

  it("reads Retry-After and field errors", async () => {
    vi.stubGlobal("fetch", () =>
      Promise.resolve(
        respond(
          400,
          {
            type: "about:blank",
            title: "Bad Request",
            status: 400,
            code: "invalid_input",
            errors: [{ field: "email", code: "invalid" }],
          },
          { "Content-Type": "application/problem+json", "Retry-After": "3" },
        ),
      ),
    );
    const err = (await call("post", "/session", { body: { email: "x", password: "y" } }).catch(
      (e: unknown) => e,
    )) as ApiError;
    expect(err.fieldCodes()).toEqual({ email: "invalid" });
    expect(err.retryAfter).toBe(3);
  });

  it("reports network failures with status 0", async () => {
    vi.stubGlobal("fetch", () => Promise.reject(new TypeError("offline")));
    const err = (await call("get", "/meta").catch((e: unknown) => e)) as ApiError;
    expect([err.status, err.code]).toEqual([0, "network"]);
  });
});
