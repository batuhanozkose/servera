package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestStorageGatewayRestoresContentLength checks that a bodiless DELETE whose signature covers
// content-length reaches the backend with "Content-Length: 0", and others are left alone.
func TestStorageGatewayRestoresContentLength(t *testing.T) {
	var got []string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" cl="+r.Header.Get("Content-Length")+" host="+r.Host)
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	defer backend.Close()
	s := &Server{cfg: Config{StorageS3Addr: backend.Listener.Addr().String()}}
	gw := httptest.NewServer(s.storageGateway())
	defer gw.Close()

	signed := "AWS4-HMAC-SHA256 Credential=GK/20261207/servera/s3/aws4_request, SignedHeaders=content-length;host;x-amz-date, Signature=abc"
	unsigned := "AWS4-HMAC-SHA256 Credential=GK/20261207/servera/s3/aws4_request, SignedHeaders=host;x-amz-date, Signature=abc"
	for _, auth := range []string{signed, unsigned} {
		req, _ := http.NewRequest(http.MethodDelete, gw.URL+"/bucket/key", nil)
		req.Host = "s3.example.com"
		req.Header.Set("Authorization", auth)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	want := []string{"DELETE cl=0 host=s3.example.com", "DELETE cl= host=s3.example.com"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("backend saw %q, want %q", got, want)
	}
}
