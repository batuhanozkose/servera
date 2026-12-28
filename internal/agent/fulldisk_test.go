package agent

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
)

// Docker takes a built image with a 200 and says in the answer that its disk is full. The build must end
// with that, not with the pipe it closed: "io: read/write on closed pipe" tells nobody what to do.
func TestDockerSaysWhyItDidNotTakeTheImage(t *testing.T) {
	const full = "write /var/lib/docker/tmp/layer.tar: no space left on device"
	for name, answer := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"full":        {200, `{"stream":"Loading"}` + "\n" + `{"errorDetail":{"message":"` + full + `"},"error":"` + full + `"}`, full},
		"refused":     {500, `{"message":"` + full + `"}`, full},
		"taken whole": {200, `{"stream":"Loaded image: a:b"}`, ""},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.CopyN(io.Discard, r.Body, 1<<10)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(answer.status)
			_, _ = io.WriteString(w, answer.body)
		}))
		docker, err := client.New(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithHTTPClient(srv.Client()))
		if err != nil {
			t.Fatal(err)
		}
		err = loadBuilt(t.Context(), docker, strings.NewReader(strings.Repeat("x", 4<<10)))
		if got := ""; err != nil {
			got = err.Error()
			if answer.want == "" || !strings.Contains(got, answer.want) {
				t.Errorf("%s: %q, want %q", name, got, answer.want)
			}
		} else if answer.want != "" {
			t.Errorf("%s: no error, want %q", name, answer.want)
		}
		srv.Close()
	}
}

// The same with a real Docker whose disk is a few megabytes, and with a build that fills BuildKit's:
//
//	docker run -d --privileged --tmpfs /var/lib/docker:size=24m -p 127.0.0.1::2375 -e DOCKER_TLS_CERTDIR= docker:29-dind
//	docker run -d --privileged -p 127.0.0.1::1234 moby/buildkit:v0.35.2 --addr tcp://0.0.0.0:1234
//	SERVERA_TEST_SMALL_DOCKER=tcp://127.0.0.1:… SERVERA_TEST_BUILDKIT=tcp://127.0.0.1:… go test -run FullDisk ./internal/agent
func TestABuildOnAFullDisk(t *testing.T) {
	small, buildkit := os.Getenv("SERVERA_TEST_SMALL_DOCKER"), os.Getenv("SERVERA_TEST_BUILDKIT")
	if small == "" || buildkit == "" {
		t.Skip("set SERVERA_TEST_SMALL_DOCKER and SERVERA_TEST_BUILDKIT")
	}
	docker, err := client.New(client.WithHost(small))
	if err != nil {
		t.Fatal(err)
	}
	big := make([]byte, 48<<20)
	_, _ = rand.Read(big)
	var source bytes.Buffer
	gz := gzip.NewWriter(&source)
	tw := tar.NewWriter(gz)
	for name, data := range map[string][]byte{"big": big, "Dockerfile": []byte("FROM scratch\nCOPY big /big\n")} {
		_ = tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(data)), Mode: 0o600, Typeflag: tar.TypeReg})
		_, _ = tw.Write(data)
	}
	_, _ = tw.Close(), gz.Close()
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(source.Bytes()) }))
	defer control.Close()
	b := &Builder{BuildKitAddr: buildkit, WorkDir: t.TempDir(), Docker: docker, ServerHTTP: control.URL}
	_, err = b.Build(t.Context(), protocol.BuildRequest{ArchiveID: "a", Image: "servera/full:test", CacheID: "full"}, func(_, line string) { t.Log(line) })
	if err == nil || !diskFull(err.Error()) {
		t.Fatalf("the build ended with: %v", err)
	}
	t.Log(err)
}
