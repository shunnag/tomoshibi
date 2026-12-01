// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// A small typed client for the native API /api/t1. Paths, parameters,
// bodies and results are typed from the generated schema (schema.d.ts,
// openapi-typescript); errors arrive as ApiError built from the RFC 9457
// problem documents of the server.
import type { components, paths } from "./schema";

export const API_BASE = "/api/t1";

export type Schemas = components["schemas"];

/** One member of Problem.errors. */
export interface FieldProblem {
  field?: string;
  code: string;
  message?: string;
}

/** ApiError is a failed call: an HTTP status with the problem document. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly detail: string | undefined;
  readonly errors: FieldProblem[];
  readonly limit: string | undefined;
  readonly max: number | undefined;
  /** Seconds from the Retry-After header of a 429. */
  readonly retryAfter: number | undefined;

  constructor(status: number, problem: Partial<Schemas["Problem"]>, retryAfter?: number) {
    super(problem.detail ?? problem.title ?? "HTTP " + String(status));
    this.name = "ApiError";
    this.status = status;
    this.code = problem.code ?? (status === 0 ? "network" : "http_" + String(status));
    this.detail = problem.detail;
    this.errors = problem.errors ?? [];
    this.limit = problem.limit;
    this.max = problem.max;
    this.retryAfter = retryAfter;
  }

  /** fieldCodes maps member names to their error codes. */
  fieldCodes(): Record<string, string> {
    const out: Record<string, string> = {};
    for (const e of this.errors) {
      if (e.field !== undefined && !(e.field in out)) {
        out[e.field] = e.code;
      }
    }
    return out;
  }
}

export type Method = "get" | "post" | "put" | "patch" | "delete";

/** Operation of a path and method (never when the path lacks it). */
export type Op<P extends keyof paths, M extends Method> =
  paths[P] extends Record<M, infer O> ? O : never;

type ParamsOf<O> = O extends { parameters: infer PP } ? PP : never;
export type PathParams<O> = ParamsOf<O> extends { path: infer X } ? X : never;
export type QueryParams<O> = ParamsOf<O> extends { query?: infer Q } ? Q : never;
export type Body<O> = O extends { requestBody?: { content: { "application/json": infer B } } }
  ? B
  : never;
type JsonOf<X> = X extends { content: { "application/json": infer B } } ? B : undefined;
/** Result of a successful call (the 200 or 201 body; undefined for 204). */
export type Result<O> = O extends { responses: infer R }
  ? R extends { 200: infer X }
    ? JsonOf<X>
    : R extends { 201: infer X }
      ? JsonOf<X>
      : undefined
  : never;

export interface CallOptions<O> {
  path?: PathParams<O>;
  query?: QueryParams<O>;
  body?: Body<O>;
  signal?: AbortSignal;
}

type Scalar = string | number | boolean;

/** apiUrl builds the URL of a path template with its parameters. */
export function apiUrl(
  template: string,
  path?: Record<string, Scalar>,
  query?: Record<string, Scalar | undefined>,
): string {
  const p = template.replace(/\{(\w+)\}/g, (_, name: string) => {
    const v = path?.[name];
    if (v === undefined) {
      throw new Error("missing path parameter " + name);
    }
    return encodeURIComponent(String(v));
  });
  const qs = new URLSearchParams();
  for (const [k, v] of Object.entries(query ?? {})) {
    if (v !== undefined && v !== "") {
      qs.set(k, String(v));
    }
  }
  const s = qs.toString();
  return API_BASE + p + (s ? "?" + s : "");
}

function retryAfterSeconds(h: string | null): number | undefined {
  if (h === null) {
    return undefined;
  }
  const n = Number.parseInt(h, 10);
  return Number.isFinite(n) ? n : undefined;
}

/**
 * call performs one request. State-changing methods send the header
 * X-Tomoshibi-Request: 1 that the server requires (DESIGN 10.2); bodies are
 * JSON. The session travels in its HttpOnly cookie.
 */
export async function call<P extends keyof paths, M extends Method>(
  method: M,
  path: P,
  opts: CallOptions<Op<P, M>> = {},
): Promise<Result<Op<P, M>>> {
  const url = apiUrl(
    path,
    opts.path as Record<string, Scalar> | undefined,
    opts.query as Record<string, Scalar | undefined> | undefined,
  );
  const headers: Record<string, string> = { Accept: "application/json" };
  const init: RequestInit = { method: method.toUpperCase(), credentials: "same-origin", headers };
  if (method !== "get") {
    headers["X-Tomoshibi-Request"] = "1";
  }
  if (opts.body !== undefined) {
    headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(opts.body);
  }
  if (opts.signal) {
    init.signal = opts.signal;
  }
  let resp: Response;
  try {
    resp = await fetch(url, init);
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
    throw new ApiError(resp.status, problem, retryAfterSeconds(resp.headers.get("Retry-After")));
  }
  if (resp.status === 204 || !type.includes("json")) {
    return undefined as Result<Op<P, M>>;
  }
  return (await resp.json()) as Result<Op<P, M>>;
}

/** isStatus reports whether err is an ApiError with one of the statuses. */
export function isStatus(err: unknown, ...statuses: number[]): err is ApiError {
  return err instanceof ApiError && statuses.includes(err.status);
}
