// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package deps

import (
	"testing"

	// Test-only: OpenAPI contract tests (M2) validate /api/t1 traffic against
	// api/openapi.yaml.
	_ "github.com/getkin/kin-openapi/openapi3"
	_ "github.com/getkin/kin-openapi/openapi3filter"
	_ "github.com/getkin/kin-openapi/routers/gorillamux"
)

func TestDepsCompile(t *testing.T) {}
