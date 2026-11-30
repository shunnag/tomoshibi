// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// Lab harness for npm ambient-lib 1.0.x (compat-tests/lab): our own code.
// The library is installed unmodified at the version pinned in
// compat-tests/lab/clients.lock. Its built-in host is https://ambidata.io;
// the lab uses the library's documented host property (SPEC B.2 "JS: assign
// host") and points it at http://ambidata.io. No certificate for that name
// is created (CLEANROOM.md rule 6).
'use strict';

const path = require('path');
const lab = require('./common');

const dir = path.join(__dirname, 'lib1', 'node_modules');
const Ambient = require(path.join(dir, 'ambient-lib'));
const pkg = (name) => require(path.join(dir, name, 'package.json')).version;
const VERSION = `${pkg('ambient-lib')} (axios ${pkg('axios')}, qs ${pkg('qs')})`;
const CLIENT = lab.ENV.LAB_CLIENT || 'node-ambient-lib1';
const BASE = 'http://' + lab.HOST;

function make(c) {
  const am = new Ambient(c.ch, c.wk, c.rk);
  am.host = BASE;
  return am;
}

// call runs one library method. The library hands the response to the
// callback on success and only logs failures (console.log), so failures are
// taken from that log output; a call that does neither times out.
async function call(fn) {
  const orig = console.log;
  let fromLog;
  const logged = new Promise((resolve) => {
    fromLog = resolve;
  });
  console.log = (...args) => {
    for (const a of args) {
      const err = a && (a.error || a);
      if (err && (err.isAxiosError || err.response || err.code)) {
        fromLog({ error: err });
        return;
      }
    }
    orig(...args);
  };
  try {
    const cb = new Promise((resolve) => fn((response) => resolve({ response })));
    return await lab.withTimeout(Promise.race([cb, logged]), 15000);
  } finally {
    console.log = orig;
  }
}

// outcome records the HTTP status the library reported; it returns the
// response on 200.
function outcome(r, res, label) {
  if (res.timeout) {
    r.error(`${label}: neither callback nor error within 15 s`);
    return null;
  }
  if (res.error) {
    const st = res.error.response && res.error.response.status;
    if (st) {
      r.saw(st);
      r.fail(`${label}: library reported HTTP ${st}`);
    } else {
      r.error(`${label}: ${res.error.code || res.error.message}`);
    }
    return null;
  }
  r.saw(res.response.status);
  if (res.response.status !== 200) r.fail(`${label}: status ${res.response.status}`);
  return res.response;
}

async function send(r) {
  const c = lab.channel('JS1', 'W');
  outcome(r, await call((cb) => make(c).send({ d1: 3.5, d2: 4 }, cb)), 'send({..})');
  const rows = await lab.readBack(r, c, 'n=20');
  if (rows && !lab.hasRow(rows, (x) => x.d1 === 3.5 && x.d2 === 4)) r.fail(`read-back lacks d1=3.5, d2=4: ${JSON.stringify(rows).slice(0, 160)}`);
}

async function bulkSend(r) {
  const c = lab.channel('JS1', 'W');
  const data = [
    { created: '2026-11-30 12:00:00', d1: 41 },
    { created: '2026-11-30 12:01:00', d1: 42 },
  ];
  outcome(r, await call((cb) => make(c).send(data, cb)), 'send([..])');
  const rows = await lab.readBack(r, c, 'n=20');
  if (!rows) return;
  for (const [created, d1] of [
    ['2026-11-30T03:00:00.000Z', 41],
    ['2026-11-30T03:01:00.000Z', 42],
  ]) {
    if (!lab.hasRow(rows, (x) => x.created === created && x.d1 === d1)) r.fail(`read-back lacks d1=${d1} at ${created}`);
  }
}

async function readMode(r, opts, key) {
  const c = lab.channel('JS1', 'R');
  if (lab.ENV.LAB_SEEDED !== '1') r.note('fixture points were not seeded (store not ready)');
  const res = outcome(r, await call((cb) => make(c).read(opts, cb)), `read(${JSON.stringify(opts)})`);
  if (res) lab.expectRows(r, res.data, lab.expected(key, false), `read(${JSON.stringify(opts)})`); // not reversed (SPEC 1.7)
}

lab.run(CLIENT, VERSION, [
  ['preflight', lab.preflight],
  ['send', send],
  ['bulk_send', bulkSend],
  ['read_n', (r) => readMode(r, { n: Number(lab.ENV.LAB_Q_N) }, 'LAB_Q_N_EXPECT')],
  ['read_date', (r) => readMode(r, { date: lab.ENV.LAB_Q_DATE }, 'LAB_Q_DATE_EXPECT')],
  ['read_range', (r) => readMode(r, { start: lab.ENV.LAB_Q_START, end: lab.ENV.LAB_Q_END }, 'LAB_Q_RANGE_EXPECT')],
]);
