package netx

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/npyrz/vm-it/internal/config"
)

// Cert returns this machine's own certificate, making one the first time.
// Browsers warn about it once because no company has signed it; the desktop
// app remembers its fingerprint instead and refuses if it ever changes.
func Cert(dir string) (tls.Certificate, error) {
	path := filepath.Join(dir, "tls.pem")
	if raw, err := os.ReadFile(path); err == nil {
		if c, err := tls.X509KeyPair(raw, raw); err == nil {
			return c, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return tls.Certificate{}, err
	}
	t := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "vmit"},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(10, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames: []string{"vmit.local"}, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	kb, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	raw := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb})...)
	if err := config.WriteFile(path, raw); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(raw, raw)
}

func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// UpgradeListener serves HTTPS, and sends anyone who typed http:// to https://
// rather than showing them a wall of nonsense.
type UpgradeListener struct {
	net.Listener
	conns chan net.Conn
	done  chan struct{}
}

func Upgrade(l net.Listener, cfg *tls.Config) *UpgradeListener {
	u := &UpgradeListener{Listener: l, conns: make(chan net.Conn), done: make(chan struct{})}
	go func() {
		defer close(u.done)
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go u.sniff(c, cfg)
		}
	}()
	return u
}

func (u *UpgradeListener) Accept() (net.Conn, error) {
	select {
	case c := <-u.conns:
		return c, nil
	case <-u.done:
		return nil, net.ErrClosed
	}
}

type peeked struct {
	net.Conn
	r *bufio.Reader
}

func (p peeked) Read(b []byte) (int, error) { return p.r.Read(b) }

func (u *UpgradeListener) sniff(c net.Conn, cfg *tls.Config) {
	c.SetDeadline(time.Now().Add(10 * time.Second))
	p := peeked{c, bufio.NewReader(c)}
	first, err := p.r.Peek(1)
	if err != nil {
		c.Close()
		return
	}
	if first[0] != 0x16 { // not a TLS handshake
		defer c.Close()
		r, err := http.ReadRequest(p.r)
		if err != nil || r.Host == "" {
			return
		}
		res := http.Response{StatusCode: http.StatusTemporaryRedirect, ProtoMajor: 1, ProtoMinor: 1, Close: true,
			Header: http.Header{"Location": {"https://" + r.Host + r.URL.RequestURI()}}}
		res.Write(c)
		return
	}
	c.SetDeadline(time.Time{})
	select {
	case u.conns <- tls.Server(p, cfg):
	case <-u.done:
		c.Close()
	}
}
