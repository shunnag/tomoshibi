// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect, useRef } from "react";
import { echarts, type ChartOption } from "./echarts";
import styles from "./EChart.module.css";

/**
 * EChart owns one ECharts instance on a canvas: created on mount, resized
 * with its container, updated when option changes (replacing the previous
 * option), disposed on unmount. The element is an image for assistive
 * technology; ariaLabel must summarise what it shows.
 */
export function EChart({ option, ariaLabel }: { option: ChartOption; ariaLabel: string }) {
  const el = useRef<HTMLDivElement>(null);
  const chart = useRef<ReturnType<typeof echarts.init> | null>(null);
  useEffect(() => {
    const node = el.current;
    if (!node) {
      return;
    }
    const c = echarts.init(node, undefined, { renderer: "canvas" });
    chart.current = c;
    // When the last drawing finished (performance.now()): the speed check
    // of the samples page and the end-to-end test wait for it.
    c.on("finished", () => {
      node.dataset.renderedAt = String(Math.round(performance.now()));
    });
    const ro = new ResizeObserver(() => {
      c.resize();
    });
    ro.observe(node);
    return () => {
      ro.disconnect();
      c.dispose();
      chart.current = null;
    };
  }, []);
  useEffect(() => {
    chart.current?.setOption(option, { notMerge: true, lazyUpdate: true });
  }, [option]);
  return <div ref={el} className={styles.chart} role="img" aria-label={ariaLabel} />;
}
