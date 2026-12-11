package server

import "testing"

func TestPreviewRules(t *testing.T) {
	var pr pullRequest
	pr.Base.Repo.FullName = "acme/app"
	if !pr.fork() {
		t.Error("a pull request whose head repository is gone is treated as a fork")
	}
	pr.Head.Repo = &struct {
		FullName string `json:"full_name"`
	}{FullName: "Acme/App"}
	if pr.fork() {
		t.Error("a branch of the same repository (any case) is not a fork")
	}
	pr.Head.Repo.FullName = "someone/app"
	if !pr.fork() {
		t.Error("another repository is a fork")
	}
	for _, c := range []struct {
		branch, base, def string
		want              bool
	}{{"main", "main", "main", true}, {"", "main", "main", true}, {"", "dev", "main", false}, {"dev", "main", "main", false}} {
		if got := sameBranch(c.branch, c.base, c.def); got != c.want {
			t.Errorf("sameBranch(%q, %q, %q) = %v", c.branch, c.base, c.def, got)
		}
	}
	if (PreviewSettings{}).limit() != 5 || (PreviewSettings{Limit: 50}).limit() != 20 || (PreviewSettings{Limit: 2}).limit() != 2 {
		t.Error("limits")
	}
}
