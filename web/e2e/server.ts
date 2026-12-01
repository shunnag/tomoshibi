// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Starts the real tomoshibi binary on a free port and a temporary data
// directory, and reads the one-time setup code from its log.
import { spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import path from "node:path";

export interface Server {
  url: string;
  dataDir: string;
  setupCode: string;
  log: () => string;
  stop: () => Promise<void>;
}

function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const s = createServer();
    s.once("error", reject);
    s.listen(0, "127.0.0.1", () => {
      const addr = s.address();
      s.close(() => {
        if (addr && typeof addr === "object") {
          resolve(addr.port);
        } else {
          reject(new Error("no port"));
        }
      });
    });
  });
}

/** Options of startServer; env adds variables to the server's environment. */
export interface ServerOptions {
  env?: Record<string, string>;
}

export async function startServer(opts: ServerOptions = {}): Promise<Server> {
  // "make e2e" builds bin/tomoshibi-e2e (build tag e2e: the test hooks).
  const bin =
    process.env.TOMOSHIBI_BIN ?? path.resolve(import.meta.dirname, "../../bin/tomoshibi-e2e");
  const dataDir = mkdtempSync(path.join(tmpdir(), "tomoshibi-e2e-"));
  const port = await freePort();
  const child = spawn(bin, ["serve", "--listen", "127.0.0.1:" + String(port), "--data", dataDir], {
    stdio: ["ignore", "pipe", "pipe"],
    env: { ...process.env, ...opts.env },
  });
  let out = "";
  const append = (d: Buffer) => {
    out += d.toString();
  };
  child.stdout.on("data", append);
  child.stderr.on("data", append);
  const state = { alive: true };
  const exited = new Promise<void>((resolve) => {
    child.once("exit", () => {
      state.alive = false;
      resolve();
    });
  });
  const stop = async () => {
    if (state.alive) {
      child.kill("SIGTERM");
      const timer = setTimeout(() => child.kill("SIGKILL"), 10_000);
      await exited;
      clearTimeout(timer);
    }
    rmSync(dataDir, { recursive: true, force: true });
  };
  try {
    const deadline = Date.now() + 30_000;
    let code: string | undefined;
    while (!code) {
      code = /setup_code=([0-9A-Z-]+)/.exec(out)?.[1];
      if (code) {
        break;
      }
      if (!state.alive) {
        throw new Error("the server exited:\n" + out);
      }
      if (Date.now() > deadline) {
        throw new Error("no setup code in the server log:\n" + out);
      }
      await new Promise((r) => setTimeout(r, 100));
    }
    return {
      url: "http://127.0.0.1:" + String(port),
      dataDir,
      setupCode: code,
      log: () => out,
      stop,
    };
  } catch (err) {
    await stop();
    throw err;
  }
}
