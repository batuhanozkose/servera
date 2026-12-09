package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// The archive can contain anything, including a line that looks like the trailer; only the last
// line is the trailer.
func TestSplitTrailer(t *testing.T) {
	archive := "binary\x00data\nSHA256 not-the-trailer 12\nmore\x00\n"
	stream := archive + "\nSHA256 abc123 " + "47" + "\n"
	path := filepath.Join(t.TempDir(), "s")
	if err := os.WriteFile(path, []byte(stream), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	trailer, n, err := splitTrailer(f, int64(len(stream)))
	if err != nil {
		t.Fatal(err)
	}
	if trailer != "SHA256 abc123 47\n" {
		t.Errorf("trailer = %q", trailer)
	}
	if n != int64(len(archive)) {
		t.Errorf("archive length = %d, want %d", n, len(archive))
	}
}

func TestSplitTrailerRefusesATruncatedStream(t *testing.T) {
	for _, stream := range []string{"", "archive without trailer", "archive\nSHA256 abc 1"} {
		path := filepath.Join(t.TempDir(), "s")
		_ = os.WriteFile(path, []byte(stream), 0o600)
		f, _ := os.Open(path)
		if _, _, err := splitTrailer(f, int64(len(stream))); err == nil {
			t.Errorf("%q: want an error", stream)
		}
		f.Close()
	}
}
