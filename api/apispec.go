// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package apispec

import _ "embed"

// OpenAPI is the YAML text of api/openapi.yaml.
//
//go:embed openapi.yaml
var OpenAPI []byte
