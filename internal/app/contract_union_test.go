// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	apispec "github.com/shunnag/tomoshibi/api"
)

// notYetImplemented are the operations of api/openapi.yaml that no
// package serves yet; they answer 501 not_implemented.
var notYetImplemented = map[string]string{
	"deleteMe":          "DELETE /me",
	"changeEmail":       "POST /me/email",
	"getDiagnostics":    "GET /channels/1/diagnostics",
	"listPoints":        "GET /channels/1/points",
	"adminListChannels": "GET /admin/channels",
	"adminImportBoards": "POST /admin/import/boards",
}

// TestContractUnion checks the contract maps of the M3 packages together:
// every operation of the document is either listed as implemented by
// exactly one contract test (TestContract with its boards block,
// TestContractAdmin, TestContractMonitors) or listed in notYetImplemented
// and answered 501.
func TestContractUnion(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData(apispec.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	owners := map[string][]string{}
	for name, m := range map[string]map[string][]int{
		"implemented": implemented, "adminImplemented": adminImplemented, "implementedMonitors": implementedMonitors,
	} {
		for op := range m {
			owners[op] = append(owners[op], name)
		}
	}
	for op, names := range owners {
		if len(names) > 1 {
			slices.Sort(names)
			t.Errorf("%s is listed by %s", op, strings.Join(names, " and "))
		}
		if _, ok := notYetImplemented[op]; ok {
			t.Errorf("%s is listed as implemented and as not implemented", op)
		}
	}
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			if _, ok := owners[op.OperationID]; !ok {
				if _, ok := notYetImplemented[op.OperationID]; !ok {
					t.Errorf("%s is in api/openapi.yaml but in no contract map", op.OperationID)
				}
			}
		}
	}

	f := newMonitorsFixture(t)
	hc := &http.Client{Jar: f.admin.hc.Jar}
	for op, route := range notYetImplemented {
		method, path, _ := strings.Cut(route, " ")
		req, err := http.NewRequest(method, f.srv.URL+"/api/t1"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Tomoshibi-Request", "1")
		req.Header.Set("Origin", f.srv.URL)
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotImplemented {
			t.Errorf("%s (%s) = %d, want 501", op, route, resp.StatusCode)
		}
	}
}
