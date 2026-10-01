package fakeapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func do(t *testing.T, s *Server, method, path, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer t")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestCreateDedupesOnIdempotencyKey(t *testing.T) {
	s := New()
	a := do(t, s, "POST", "/v1/vpcs", "k1", `{"name":"a"}`)
	b := do(t, s, "POST", "/v1/vpcs", "k1", `{"name":"a"}`)
	if a.Code != http.StatusCreated || b.Code != http.StatusCreated {
		t.Fatalf("codes = %d, %d", a.Code, b.Code)
	}
	if a.Body.String() != b.Body.String() {
		t.Errorf("same key produced different VPCs:\n%s\n%s", a.Body, b.Body)
	}
	if n := len(s.VPCIDs()); n != 1 {
		t.Errorf("VPC count = %d, want 1", n)
	}
	do(t, s, "POST", "/v1/vpcs", "k2", `{"name":"a"}`)
	if n := len(s.VPCIDs()); n != 2 {
		t.Errorf("VPC count after new key = %d, want 2", n)
	}
}

func TestCreateRequiresKeyAndToken(t *testing.T) {
	s := New()
	if rec := do(t, s, "POST", "/v1/vpcs", "", `{"name":"a"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("no key: %d", rec.Code)
	}
	req := httptest.NewRequest("GET", "/v1/vpcs", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("no token: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestDeleteHooks(t *testing.T) {
	s := New()
	do(t, s, "POST", "/v1/vpcs", "k", `{"name":"a"}`)
	s.LeaseVPC("vpc-1")
	if rec := do(t, s, "DELETE", "/v1/vpcs/vpc-1", "", ""); rec.Code != http.StatusConflict {
		t.Errorf("leased delete = %d", rec.Code)
	}
	s.ReleaseVPC("vpc-1")
	s.FailNextVPCDeleteWith404("vpc-1")
	if rec := do(t, s, "DELETE", "/v1/vpcs/vpc-1", "", ""); rec.Code != http.StatusNotFound {
		t.Errorf("ghost delete = %d", rec.Code)
	}
	if len(s.VPCIDs()) != 1 {
		t.Fatal("ghost 404 removed the VPC")
	}
	if rec := do(t, s, "DELETE", "/v1/vpcs/vpc-1", "", ""); rec.Code != http.StatusNoContent {
		t.Errorf("delete = %d", rec.Code)
	}
	if rec := do(t, s, "GET", "/v1/vpcs/vpc-1", "", ""); rec.Code != http.StatusNotFound {
		t.Errorf("get after delete = %d", rec.Code)
	}
}
