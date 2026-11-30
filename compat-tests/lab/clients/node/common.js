// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// Shared helpers of the Node lab harnesses (compat-tests/lab): our own code.
// Result lines: "@@LAB {json}" on standard output (lab README).
'use strict';

const dns = require('dns');
const http = require('http');

const ENV = process.env;
const HOST = ENV.LAB_HOST || 'ambidata.io';
const IP = ENV.LAB_IP || '';
const POINTS = new Map(JSON.parse(ENV.LAB_POINTS || '[]').map((p) => [p.created, p]));

function emit(obj) {
  process.stdout.write('@@LAB ' + JSON.stringify(obj) + '\n');
}

class Result {
  constructor(scenario) {
    this.scenario = scenario;
    this.result = 'PASS';
    this.http = 0;
    this.replied = false;
    this.notes = [];
    this.ms = -1;
  }
  fail(why) {
    if (this.result === 'PASS') this.result = 'FAIL';
    this.notes.push(why);
  }
  error(why) {
    this.result = 'ERROR';
    this.notes.push(why);
  }
  skip(why) {
    this.result = 'SKIP';
    this.notes.push(why);
  }
  note(n) {
    this.notes.push(n);
  }
  saw(status) {
    this.replied = true;
    if (status !== 200 && !this.http) this.http = status;
  }
}

// run executes the scenarios in order and prints the plan and one result
// line per scenario.
async function run(client, version, scenarios) {
  emit({ client, version, plan: scenarios.map(([name]) => name) });
  for (const [name, fn] of scenarios) {
    const r = new Result(name);
    const t0 = Date.now();
    try {
      await fn(r);
    } catch (e) {
      r.error(`${e && e.name}: ${e && e.message}`);
      console.error(e);
    }
    r.ms = Date.now() - t0;
    emit({
      client,
      version,
      scenario: name,
      result: r.result,
      http: r.http || (r.replied ? 200 : 0),
      ms: r.ms,
      detail: r.notes.join('; '),
    });
  }
}

function channel(prefix, role) {
  const p = `${prefix}_${role}_`;
  return { ch: ENV[p + 'CH'], wk: ENV[p + 'WK'], rk: ENV[p + 'RK'] };
}

// get performs a GET over a plain connection to the server (not through
// the library under test).
function get(path, addr = IP) {
  return new Promise((resolve, reject) => {
    const req = http.request({ host: addr, port: 80, path, method: 'GET', headers: { Host: HOST }, timeout: 10000 }, (res) => {
      let body = '';
      res.setEncoding('utf8');
      res.on('data', (d) => (body += d));
      res.on('end', () => resolve({ status: res.statusCode, body }));
    });
    req.on('timeout', () => req.destroy(new Error('timeout')));
    req.on('error', reject);
    req.end();
  });
}

async function readBack(r, c, query) {
  const { status, body } = await get(`/api/v2/channels/${c.ch}/data?readKey=${c.rk}&${query}`);
  r.saw(status);
  if (status !== 200) {
    r.fail(`read-back HTTP ${status} ${body.slice(0, 40)}`);
    return null;
  }
  try {
    return JSON.parse(body);
  } catch (e) {
    r.fail(`read-back is not JSON: ${body.slice(0, 80)}`);
    return null;
  }
}

async function preflight(r) {
  const { address } = await dns.promises.lookup(HOST, { family: 4 });
  if (address !== IP) r.error(`${HOST} resolves to ${address}, want ${IP}`);
  for (const target of [HOST, IP]) {
    const { status } = await get('/healthz', target);
    r.saw(status);
    if (status !== 200) r.error(`GET http://${target}/healthz: ${status}`);
  }
  if (r.result === 'PASS') r.note(`${HOST} = ${IP}, /healthz answers by name and by address`);
}

function expected(key, reversed) {
  const list = (ENV[key] || '').split(',').filter(Boolean);
  return reversed ? list.reverse() : list;
}

// expectRows compares rows as the library delivered them with the expected
// created list (in the library's order) and the fixture values.
function expectRows(r, rows, want, label) {
  if (!Array.isArray(rows)) {
    r.fail(`${label}: library delivered ${JSON.stringify(rows).slice(0, 80)}`);
    return;
  }
  const got = rows.map((x) => x.created);
  if (JSON.stringify(got) !== JSON.stringify(want)) {
    r.fail(`${label}: created ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
    return;
  }
  for (const row of rows) {
    const p = POINTS.get(row.created) || {};
    for (const f of ['d1', 'd2']) {
      if (row[f] !== p[f]) r.fail(`${label}: ${f} of ${row.created} = ${row[f]}, want ${p[f]}`);
    }
  }
}

function hasRow(rows, pred) {
  return Array.isArray(rows) && rows.some(pred);
}

// withTimeout resolves with {timeout: true} when p does not settle in ms.
function withTimeout(p, ms) {
  let timer;
  return Promise.race([p, new Promise((resolve) => (timer = setTimeout(() => resolve({ timeout: true }), ms)))]).finally(() =>
    clearTimeout(timer),
  );
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

module.exports = { ENV, HOST, IP, Result, run, channel, get, readBack, preflight, expected, expectRows, hasRow, withTimeout, sleep };
