// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

const { writeFileSync } = require('node:fs');
const { join } = require('node:path');

// Store the input as IEEE 754 bits so Go receives the exact value Node printed.
const word = Buffer.alloc(8);
const values = new Set();
function add(value) {
  word.writeDoubleBE(value);
  values.add(word.readBigUInt64BE());
}

function addNeighbors(value) {
  word.writeDoubleBE(value);
  const center = word.readBigUInt64BE();
  for (const bits of [center - 1n, center, center + 1n]) {
    word.writeBigUInt64BE(bits);
    const neighbor = word.readDoubleBE();
    if (Number.isFinite(neighbor)) {
      add(neighbor);
      add(-neighbor);
    }
  }
}

add(0);
add(-0);
for (let i = -128; i <= 128; i++) add(i);
for (const n of [2, 8, 16, 31, 32, 52, 53, 63, 64]) {
  addNeighbors(2 ** n);
}
for (const n of [Number.MIN_VALUE, 2 ** -1022, Number.MAX_VALUE,
                 1000000000000000128, 123456789012345680000]) {
  addNeighbors(n);
}

// Include the doubles on both sides of every representable decimal power.
for (let exp = -323; exp <= 308; exp++) {
  addNeighbors(Number('1e' + exp));
}

// Sample temperature, humidity, pressure and coordinates at 1–6 decimals.
for (const base of [-40, -12, 0, 23, 65, 139, 1013]) {
  for (let places = 1; places <= 6; places++) {
    for (let offset = 1; offset <= 19; offset += 2) {
      add((base * 10 ** places + offset) / 10 ** places);
    }
  }
}
add(0.1 + 0.2);

// Seeded xorshift64 samples bit patterns across the entire binary64 range.
let state = 0x9e3779b97f4a7c15n;
while (values.size < 10000) {
  state ^= BigInt.asUintN(64, state << 13n);
  state ^= state >> 7n;
  state ^= BigInt.asUintN(64, state << 17n);
  word.writeBigUInt64BE(state);
  if (Number.isFinite(word.readDoubleBE())) values.add(state);
}

const rows = [
  '# SPDX-License-Identifier: MIT OR Apache-2.0',
  '# Copyright (c) 2026 shunnag',
  '# IEEE 754 binary64 (hex)\tNumber.prototype.toString(10)',
];
for (const bits of values) {
  word.writeBigUInt64BE(bits);
  rows.push(bits.toString(16).padStart(16, '0') + '\t' + word.readDoubleBE().toString(10));
}
writeFileSync(join(__dirname, 'golden.tsv'), rows.join('\n') + '\n');
