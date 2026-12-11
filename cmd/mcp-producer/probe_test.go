package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestHTTPClientForBearer(t *testing.T) {
	if c, err := httpClientFor("", ""); c != nil || err != nil {
		t.Fatalf("no files: %v %v", c, err)
	}
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte("sha256~abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.Header.Get("Authorization") }))
	defer srv.Close()
	c, err := httpClientFor(tokenFile, "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got != "Bearer sha256~abc" {
		t.Errorf("Authorization = %q", got)
	}
	if _, err := httpClientFor("", filepath.Join(dir, "missing.pem")); err == nil {
		t.Error("missing CA file accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.pem"), []byte("not pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := httpClientFor("", filepath.Join(dir, "bad.pem")); err == nil {
		t.Error("CA file without a certificate accepted")
	}
}
