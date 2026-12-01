// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { beforeEach, describe, expect, it, vi } from "vitest";

const call = vi.fn();
vi.mock("../../api", () => ({ call }));

const { fetchSeries } = await import("./hooks");

describe("fetchSeries", () => {
  beforeEach(() => {
    call.mockReset();
    call.mockResolvedValue({ rows: [], lastSeq: 7 });
  });

  const chart = { tz: "Asia/Tokyo", bucket_min: 60, agg: "average", fields: "1,2" } as const;

  it("asks for the chart's zone, aggregation and fields in a window read", async () => {
    await fetchSeries(5, { n: 144, skip: 0, chart });
    expect(call).toHaveBeenCalledWith("get", "/charts/{id}/data", {
      path: { id: 5 },
      query: {
        n: 144,
        skip: undefined,
        date: undefined,
        tz: "Asia/Tokyo",
        after_seq: undefined,
        fields: "1,2",
        bucket_min: 60,
        agg: "average",
      },
    });
  });

  it("leaves the aggregation out of an incremental poll (the server answers 400)", async () => {
    await fetchSeries(5, { n: 144, afterSeq: 7, chart });
    const query = (call.mock.calls[0]?.[2] as { query: Record<string, unknown> }).query;
    expect(query).toMatchObject({ after_seq: 7, tz: "Asia/Tokyo", fields: "1,2" });
    expect(query.bucket_min).toBeUndefined();
    expect(query.agg).toBeUndefined();
  });
});
