// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// Lab harness for node-red-contrib-ambient (compat-tests/lab): our own code.
// It loads the unmodified node module (version pinned in
// compat-tests/lab/clients.lock) into a minimal stand-in for the Node-RED
// runtime API that the module uses (RED.nodes.createNode, registerType, the
// node's "input" event, status() and error()), sends one message and
// checks what the server stored. The module keeps its built-in base URL,
// the legacy IP literal over http. It ignores the HTTP status by design, so
// the verdict comes from the read-back.
'use strict';

const EventEmitter = require('events');
const path = require('path');
const lab = require('./common');

const dir = path.join(__dirname, 'nodered', 'node_modules');
const pkg = (name) => require(path.join(dir, name, 'package.json')).version;
const VERSION = `${pkg('node-red-contrib-ambient')} (request ${pkg('request')})`;
const CLIENT = lab.ENV.LAB_CLIENT || 'node-red-contrib-ambient';

function loadNode() {
  const types = {};
  const events = new EventEmitter();
  const RED = {
    nodes: {
      createNode(node, config) {
        EventEmitter.call(node);
        for (const k of Object.getOwnPropertyNames(EventEmitter.prototype)) {
          if (k !== 'constructor' && typeof EventEmitter.prototype[k] === 'function') node[k] = EventEmitter.prototype[k];
        }
        node.id = config.id;
        node.type = config.type;
        node.name = config.name;
        node.status = (s) => events.emit('status', s);
        node.error = (e) => events.emit('error-call', e);
        node.warn = (w) => console.error('warn:', w);
        node.log = (l) => console.error('log:', l);
        node.send = () => {};
      },
      registerType(name, ctor) {
        types[name] = ctor;
      },
    },
    log: { info() {}, warn() {}, error() {} },
  };
  require(path.join(dir, 'node-red-contrib-ambient', 'ambient.js'))(RED);
  return { types, events };
}

async function send(r) {
  const c = lab.channel('NR', 'W');
  const { types, events } = loadNode();
  const Ctor = types.Ambient;
  if (!Ctor) {
    r.error('the module registered no "Ambient" node type');
    return;
  }
  const node = new Ctor({ id: 'lab1', type: 'Ambient', channelId: c.ch, writeKey: c.wk });
  const done = new Promise((resolve) => {
    events.once('status', (s) => resolve({ status: s }));
    events.once('error-call', (e) => resolve({ error: e }));
  });
  node.emit('input', { payload: { d1: 7, d2: '8.5' } });
  const out = await lab.withTimeout(done, 15000);
  if (out.timeout) {
    r.error('the node reported neither status nor error within 15 s');
    return;
  }
  if (out.error) {
    r.error(`node.error(${out.error && (out.error.code || out.error.message)})`);
    return;
  }
  r.note(`node.status(${JSON.stringify(out.status)})`);
  const rows = await lab.readBack(r, c, 'n=20');
  if (rows && !lab.hasRow(rows, (x) => x.d1 === 7 && x.d2 === 8.5)) r.fail(`read-back lacks d1=7, d2=8.5: ${JSON.stringify(rows).slice(0, 160)}`);
}

lab.run(CLIENT, VERSION, [
  ['preflight', lab.preflight],
  ['send', send],
]);
