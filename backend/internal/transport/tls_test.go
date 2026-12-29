package transport

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOnePortServesBothSchemes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tls.pem")
	cert, err := Certificate(path)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Certificate(path)
	if err != nil || !bytes.Equal(cert.Certificate[0], again.Certificate[0]) {
		t.Fatal("the certificate must survive a restart:", err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatal("key is readable by others:", st.Mode())
	}

	pool := x509.NewCertPool()
	pool.AddCert(cert.Leaf)
	serveBoth(t, cert, pool, Serve)
	// The halves start in any order; this one used to break HTTP/2.
	serveBoth(t, cert, pool, func(srv *http.Server, l net.Listener, cert tls.Certificate) error {
		srv.TLSConfig = tlsConfig(cert)
		plain, secure := split(l)
		go srv.Serve(plain)
		time.Sleep(100 * time.Millisecond)
		return srv.ServeTLS(secure, "", "")
	})
}

func serveBoth(t *testing.T, cert tls.Certificate, pool *x509.CertPool, serve func(*http.Server, net.Listener, tls.Certificate) error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			io.WriteString(w, "https "+r.Proto)
		} else {
			io.WriteString(w, "http "+r.Proto)
		}
	})}
	ended := make(chan error, 1)
	go func() { ended <- serve(srv, l, cert) }()

	// A silent client must not hold up the others.
	idle, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()

	// Browsers use HTTP/2 for pages and HTTP/1.1 for sockets.
	for _, c := range []struct {
		scheme, want string
		h2           bool
	}{{"http", "http HTTP/1.1", false}, {"https", "https HTTP/2.0", true}, {"https", "https HTTP/1.1", false}} {
		tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}, ForceAttemptHTTP2: c.h2}
		res, err := (&http.Client{Timeout: 5 * time.Second, Transport: tr}).Get(c.scheme + "://" + l.Addr().String())
		if err != nil {
			t.Fatal(c.want, err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		tr.CloseIdleConnections()
		if string(b) != c.want {
			t.Fatalf("got %s, want %s", b, c.want)
		}
	}
	if err := srv.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not stop")
	}
}
