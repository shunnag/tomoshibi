// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// Lab harness for npm ambient-lib 0.1.x (compat-tests/lab): our own code.
// The library is installed unmodified at the version pinned in
// compat-tests/lab/clients.lock and keeps its built-in base URL, the legacy
// IP literal over http, which the lab network routes to the server.
'use strict';

const path = require('path');
const lab = require('./common');

const dir = path.join(__dirname, 'lib0', 'node_modules');
const am = require(path.join(dir, 'ambient-lib'));
const pkg = (name) => require(path.join(dir, name, 'package.json')).version;
const VERSION = `${pkg('ambient-lib')} (request ${pkg('request')})`;
const CLIENT = lab.ENV.LAB_CLIENT || 'node-ambient-lib0';

function connect(c) {
  if (!am.connect(c.ch, c.wk, c.rk, lab.ENV.LAB_USER_KEY)) throw new Error('connect() returned false');
}

// call adapts the library's (err, res, body) callbacks.
function call(fn) {
  return lab.withTimeout(new Promise((resolve) => fn((err, res, body) => resolve({ err, res, body }))), 15000);
}

function outcome(r, out, label) {
  if (out.timeout) {
    r.error(`${label}: no callback within 15 s`);
    return false;
  }
  if (out.err) {
    r.error(`${label}: ${out.err.code || out.err.message}`);
    return false;
  }
  r.saw(out.res.statusCode);
  if (out.res.statusCode !== 200) {
    r.fail(`${label}: library reported HTTP ${out.res.statusCode}`);
    return false;
  }
  return true;
}

async function send(r) {
  const c = lab.channel('JS0', 'W');
  connect(c);
  outcome(r, await call((cb) => am.send({ d1: 5.5, d2: 6 }, cb)), 'send({..})');
  const rows = await lab.readBack(r, c, 'n=20');
  if (rows && !lab.hasRow(rows, (x) => x.d1 === 5.5 && x.d2 === 6)) r.fail(`read-back lacks d1=5.5, d2=6: ${JSON.stringify(rows).slice(0, 160)}`);
}

async function bulkSend(r) {
  const c = lab.channel('JS0', 'W');
  connect(c);
  const t = Date.UTC(2026, 10, 30, 4, 0, 0); // epoch ms (SPEC C2)
  const data = [
    { created: t, d1: 51 },
    { created: t + 60000, d1: 52 },
  ];
  outcome(r, await call((cb) => am.bulk_send(data, cb)), 'bulk_send([..])');
  const rows = await lab.readBack(r, c, 'n=20');
  if (!rows) return;
  for (const [created, d1] of [
    ['2026-11-30T04:00:00.000Z', 51],
    ['2026-11-30T04:01:00.000Z', 52],
  ]) {
    if (!lab.hasRow(rows, (x) => x.created === created && x.d1 === d1)) r.fail(`read-back lacks d1=${d1} at ${created}`);
  }
}

async function readMode(r, opts, key) {
  const c = lab.channel('JS0', 'R');
  connect(c);
  if (lab.ENV.LAB_SEEDED !== '1') r.note('fixture points were not seeded (store not ready)');
  const out = await call((cb) => am.read(opts, cb));
  if (outcome(r, out, `read(${JSON.stringify(opts)})`)) {
    lab.expectRows(r, out.body, lab.expected(key, true), `read(${JSON.stringify(opts)})`); // the library reverses (SPEC 1.7)
  }
}

lab.run(CLIENT, VERSION, [
  ['preflight', lab.preflight],
  ['send', send],
  ['bulk_send', bulkSend],
  ['read_n', (r) => readMode(r, { n: Number(lab.ENV.LAB_Q_N) }, 'LAB_Q_N_EXPECT')],
  ['read_date', (r) => readMode(r, { date: lab.ENV.LAB_Q_DATE }, 'LAB_Q_DATE_EXPECT')],
  ['read_range', (r) => readMode(r, { start: lab.ENV.LAB_Q_START, end: lab.ENV.LAB_Q_END }, 'LAB_Q_RANGE_EXPECT')],
]);
