package agent

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestVolumeArchiveRoundTrip(t *testing.T) {
	src := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "uploads", "2026"), 0o750))
	must(os.WriteFile(filepath.Join(src, "uploads", "2026", "a.png"), []byte("png-bytes"), 0o640))
	must(os.WriteFile(filepath.Join(src, "app.db"), bytes.Repeat([]byte("x"), 100_000), 0o600))
	must(os.Symlink("uploads/2026/a.png", filepath.Join(src, "latest.png")))
	var buf, errOut bytes.Buffer
	must(VolumeArchiveMain(src, &buf, &errOut))
	sum, err := parseArchiveSummary("some warning\n" + errOut.String())
	must(err)
	if sum.Files != 2 || sum.Bytes != 100_009 || len(sum.Changed) != 0 {
		t.Fatalf("summary %+v", sum)
	}

	dst := t.TempDir()
	must(os.WriteFile(filepath.Join(dst, "stale.txt"), []byte("old"), 0o600))
	must(VolumeExtractMain(dst, &buf))
	if _, err := os.Stat(filepath.Join(dst, "stale.txt")); !os.IsNotExist(err) {
		t.Fatal("the volume was not emptied before the restore")
	}
	got, err := os.ReadFile(filepath.Join(dst, "uploads", "2026", "a.png"))
	if err != nil || string(got) != "png-bytes" {
		t.Fatalf("file %q %v", got, err)
	}
	if fi, _ := os.Stat(filepath.Join(dst, "app.db")); fi == nil || fi.Mode().Perm() != 0o600 || fi.Size() != 100_000 {
		t.Fatalf("app.db %+v", fi)
	}
	if fi, _ := os.Stat(filepath.Join(dst, "uploads")); fi == nil || fi.Mode().Perm() != 0o750 {
		t.Fatalf("directory mode %+v", fi)
	}
	if l, err := os.Readlink(filepath.Join(dst, "latest.png")); err != nil || l != "uploads/2026/a.png" {
		t.Fatalf("symlink %q %v", l, err)
	}
}

// A crafted archive cannot write outside the volume.
func TestVolumeExtractRefusesEscapes(t *testing.T) {
	archive := func(entries ...tar.Header) *bytes.Buffer {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		for _, h := range entries {
			h := h
			if h.Typeflag == tar.TypeReg {
				h.Size = 1
			}
			if err := tw.WriteHeader(&h); err != nil {
				t.Fatal(err)
			}
			if h.Typeflag == tar.TypeReg {
				_, _ = tw.Write([]byte("x"))
			}
		}
		tw.Close()
		gz.Close()
		return &buf
	}
	outside := t.TempDir()
	cases := map[string]*bytes.Buffer{
		"dot-dot":  archive(tar.Header{Name: "../escaped", Typeflag: tar.TypeReg, Mode: 0o644}),
		"absolute": archive(tar.Header{Name: filepath.Join(outside, "escaped"), Typeflag: tar.TypeReg, Mode: 0o644}),
		"device":   archive(tar.Header{Name: "dev", Typeflag: tar.TypeChar, Mode: 0o644}),
	}
	for name, a := range cases {
		dir := t.TempDir()
		if err := VolumeExtractMain(dir, a); err == nil {
			t.Errorf("%s: extracted", name)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "escaped")); err == nil {
		t.Fatal("a file was written outside the volume")
	}
	// A symlink to outside, then a file through it: symlinks are made last, so the file lands in
	// a real directory inside the volume, and the link is only a link.
	dir := t.TempDir()
	err := VolumeExtractMain(dir, archive(
		tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: outside},
		tar.Header{Name: "link/escaped", Typeflag: tar.TypeReg, Mode: 0o644},
	))
	if _, serr := os.Stat(filepath.Join(outside, "escaped")); serr == nil {
		t.Fatal("a file was written through a symlink")
	}
	if err == nil {
		t.Fatal("an archive with a file and a symlink at the same place was extracted")
	}
}

func TestDumpBinlogPosition(t *testing.T) {
	for stderr, want := range map[string]string{
		"-- CHANGE REPLICATION SOURCE TO SOURCE_LOG_FILE='binlog.000002', SOURCE_LOG_POS=686;\n": "binlog.000002@686",
		"warning\n-- CHANGE MASTER TO MASTER_LOG_FILE='binlog.000014', MASTER_LOG_POS=715;\n":    "binlog.000014@715",
		"": "@0",
	} {
		f, p := dumpBinlogPosition(stderr)
		if got := f + "@" + strconv.FormatInt(p, 10); got != want {
			t.Errorf("%q: got %s, want %s", stderr, got, want)
		}
	}
}
