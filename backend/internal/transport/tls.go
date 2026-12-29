package transport

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"os"
	"time"
)

// Browsers open the microphone only on HTTPS pages (or localhost), so one port
// answers both http:// and https://. split tells them apart by the first byte:
// a TLS handshake starts with 0x16, no HTTP method does.
func split(l net.Listener) (plain, secure net.Listener) {
	done := make(chan struct{})
	p := &half{Listener: l, conns: make(chan net.Conn), done: done}
	s := &half{Listener: l, conns: make(chan net.Conn), done: done}
	go func() {
		defer close(done)
		for {
			c, err := l.Accept()
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			if err != nil {
				p.err, s.err = err, err
				return
			}
			go func() {
				b := bufio.NewReaderSize(c, 16)
				c.SetReadDeadline(time.Now().Add(10 * time.Second))
				first, err := b.Peek(1)
				if err != nil {
					c.Close()
					return
				}
				c.SetReadDeadline(time.Time{})
				to := p
				if first[0] == 0x16 {
					to = s
				}
				select {
				case to.conns <- peeked{c, b}:
				case <-done:
					c.Close()
				}
			}()
		}
	}()
	return p, s
}

func tlsConfig(cert tls.Certificate) *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		// Without the explicit list net/http sets HTTP/2 up only if ServeTLS
		// happens to start before Serve, yet offers it to browsers either way.
		NextProtos: []string{"h2", "http/1.1"},
	}
}

// Serve answers both schemes on one port until the server is shut down.
func Serve(srv *http.Server, l net.Listener, cert tls.Certificate) error {
	srv.TLSConfig = tlsConfig(cert)
	plain, secure := split(l)
	failed := make(chan error, 2)
	go func() { failed <- srv.Serve(plain) }()
	go func() { failed <- srv.ServeTLS(secure, "", "") }()
	return <-failed
}

type half struct {
	net.Listener
	conns chan net.Conn
	done  chan struct{}
	err   error // set before done is closed
}

// Close is called for both halves, but there is only one socket to close.
func (h *half) Close() error {
	if err := h.Listener.Close(); !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}

func (h *half) Accept() (net.Conn, error) {
	select {
	case c := <-h.conns:
		return c, nil
	case <-h.done:
		return nil, h.err
	}
}

type peeked struct {
	net.Conn
	r *bufio.Reader
}

func (p peeked) Read(b []byte) (int, error) { return p.r.Read(b) }

// Certificate returns a self-signed certificate for this computer. It is kept
// in a file, because browsers remember the user's consent per certificate; an
// empty path keeps it in memory.
func Certificate(path string) (tls.Certificate, error) {
	ips := []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.IsPrivate() {
			ips = append(ips, n.IP)
		}
	}
	if path != "" {
		if c, err := tls.LoadX509KeyPair(path, path); err == nil && fits(c.Leaf, ips) {
			return c, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, err
	}
	t := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "Tweaks (this computer)"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, DNSNames: []string{"localhost"}, IPAddresses: ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return tls.Certificate{}, err
	}
	pk, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	b := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk})...)
	if path != "" {
		if err := os.WriteFile(path, b, 0o600); err != nil {
			return tls.Certificate{}, err
		}
	}
	return tls.X509KeyPair(b, b)
}

func fits(c *x509.Certificate, ips []net.IP) bool {
	if c == nil || time.Until(c.NotAfter) < 7*24*time.Hour {
		return false
	}
	for _, ip := range ips {
		if c.VerifyHostname(ip.String()) != nil {
			return false
		}
	}
	return true
}
