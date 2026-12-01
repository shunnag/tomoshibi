// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Prepends the SPDX header to generated files (src/api/schema.d.ts).
import { readFileSync, writeFileSync } from "node:fs";

const header =
  "// SPDX-License-Identifier: MIT OR Apache-2.0\n// Generated from api/openapi.yaml by openapi-typescript; do not edit.\n";
for (const file of process.argv.slice(2)) {
  const text = readFileSync(file, "utf8");
  if (!text.startsWith("// SPDX-License-Identifier:")) {
    writeFileSync(file, header + text);
  }
}
