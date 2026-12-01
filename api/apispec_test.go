// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package apispec

import (
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// TestOpenAPIValid loads and validates the contract with kin-openapi, the
// library the M2 contract tests use.
func TestOpenAPIValid(t *testing.T) {
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(OpenAPI)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := doc.Validate(t.Context()); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.1") {
		t.Fatalf("openapi = %s, want 3.1.x", doc.OpenAPI)
	}
	if doc.Paths.Len() < 50 {
		t.Fatalf("only %d paths", doc.Paths.Len())
	}
}

// TestDeferredAbsent guards the M0 scope (docs/ROADMAP.md "Deferred").
func TestDeferredAbsent(t *testing.T) {
	for _, s := range []string{"/uploads", "/admin/unclaimed", "/admin/audit", "/events", "kiosk_view", "api-tokens"} {
		if strings.Contains(string(OpenAPI), s) {
			t.Errorf("deferred item %q appears in openapi.yaml", s)
		}
	}
}

// TestEveryOperationHasMilestone keeps the x-tomoshibi-milestone marker on
// every operation.
func TestEveryOperationHasMilestone(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData(OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if _, ok := op.Extensions["x-tomoshibi-milestone"]; !ok {
				t.Errorf("%s %s lacks x-tomoshibi-milestone", method, path)
			}
			if op.OperationID == "" {
				t.Errorf("%s %s lacks operationId", method, path)
			}
		}
	}
}
