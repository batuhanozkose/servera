package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCompareFilesAndWatchPaths(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/shop/compare/aaa...bbb" || r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "unexpected "+r.URL.Path, http.StatusNotFound)
			return
		}
		fmt.Fprint(w, `{"files":[{"filename":"apps/web/page.tsx"},{"filename":"docs/new.md","previous_filename":"apps/api/old.md"}]}`)
	}))
	defer srv.Close()
	old := githubCompareURL
	githubCompareURL = srv.URL + "/repos/%s/%s/compare/%s...%s"
	defer func() { githubCompareURL = old }()

	files, ok := compareFiles(context.Background(), srv.Client(), "acme/shop", "tok", "aaa", "bbb")
	if !ok || len(files) != 3 {
		t.Fatalf("files = %v, ok = %v", files, ok)
	}
	if watchPathsMatch([]string{"/apps/api/src/**"}, "", files) {
		t.Error("apps/api/src/** should not match web and docs changes")
	}
	// A rename out of a watched folder counts as a change there.
	if !watchPathsMatch([]string{"/apps/api/**"}, "", files) {
		t.Error("apps/api/** should match the renamed file")
	}
	if _, ok := compareFiles(context.Background(), srv.Client(), "https://gitlab.com/acme/shop", "", "aaa", "bbb"); ok {
		t.Error("a non-GitHub repository cannot be compared")
	}
	if _, ok := compareFiles(context.Background(), srv.Client(), "acme/shop", "wrong", "aaa", "bbb"); ok {
		t.Error("an API error must report unknown")
	}
}
