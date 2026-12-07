package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

// The S3 gateway sits between the edge and Garage. S3 clients sign the Content-Length header,
// including "Content-Length: 0" on bodiless requests such as DeleteObject. Go's HTTP client
// (the edge's, and any Go proxy's) only sends that header for POST, PUT and PATCH, so Garage
// would reject those requests ("signed header content-length is not present"). The gateway puts
// the header back when the request's signature covers it.

func (s *Server) storageGateway() http.Handler {
	target := &url.URL{Scheme: "http", Host: s.cfg.StorageS3Addr}
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme, pr.Out.URL.Host = target.Scheme, target.Host
			pr.Out.Host = pr.In.Host // the signature covers the host the client used
		},
		Transport:     &contentLengthTransport{base: http.DefaultTransport, dialer: &net.Dialer{Timeout: 10 * time.Second}},
		FlushInterval: -1, // stream downloads as they come
	}
}

// contentLengthTransport sends bodiless requests whose signature covers content-length itself,
// with "Content-Length: 0": Go's own client cannot be made to write that header for DELETE.
type contentLengthTransport struct {
	base   http.RoundTripper
	dialer *net.Dialer
}

func (t *contentLengthTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch {
	case r.ContentLength != 0, len(r.TransferEncoding) > 0, !signsContentLength(r):
		return t.base.RoundTrip(r)
	case r.Method == http.MethodPost, r.Method == http.MethodPut, r.Method == http.MethodPatch:
		return t.base.RoundTrip(r) // Go sends "Content-Length: 0" for these
	}
	conn, err := t.dialer.DialContext(r.Context(), "tcp", r.URL.Host)
	if err != nil {
		return nil, err
	}
	if dl, ok := r.Context().Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	h := r.Header.Clone()
	h.Set("Content-Length", "0")
	h.Set("Connection", "close")
	bw := bufio.NewWriter(conn)
	fmt.Fprintf(bw, "%s %s HTTP/1.1\r\nHost: %s\r\n", r.Method, r.URL.RequestURI(), r.Host)
	if err := h.Write(bw); err == nil {
		_, err = bw.WriteString("\r\n")
	}
	if err := bw.Flush(); err != nil {
		conn.Close()
		return nil, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), r)
	if err != nil {
		conn.Close()
		return nil, err
	}
	resp.Body = &closeBoth{ReadCloser: resp.Body, conn: conn}
	return resp, nil
}

type closeBoth struct {
	io.ReadCloser
	conn net.Conn
}

func (c *closeBoth) Close() error {
	err := c.ReadCloser.Close()
	_ = c.conn.Close()
	return err
}

// signsContentLength reports whether an S3 request's SigV4 signature includes content-length,
// from the Authorization header or a presigned URL.
func signsContentLength(r *http.Request) bool {
	signed := r.URL.Query().Get("X-Amz-SignedHeaders")
	if auth := r.Header.Get("Authorization"); signed == "" && strings.HasPrefix(auth, "AWS4-") {
		for _, part := range strings.Split(auth, ",") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(part), "SignedHeaders="); ok {
				signed = v
			}
		}
		if i := strings.Index(auth, "SignedHeaders="); signed == "" && i >= 0 {
			signed, _, _ = strings.Cut(auth[i+len("SignedHeaders="):], ",")
		}
	}
	for _, h := range strings.Split(signed, ";") {
		if strings.EqualFold(strings.TrimSpace(h), "content-length") {
			return true
		}
	}
	return false
}

// serveStorageGateway runs the gateway until ctx ends.
func (s *Server) serveStorageGateway(ctx context.Context) {
	if !s.storageEnabled() || s.cfg.StorageGatewayListen == "" {
		return
	}
	srv := &http.Server{Addr: s.cfg.StorageGatewayListen, Handler: s.storageGateway(), ReadHeaderTimeout: 30 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		s.log.Error("storage gateway", "err", err)
	}
}
