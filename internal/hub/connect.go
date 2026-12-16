package hub

import (
	"bytes"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/npyrz/vm-it/internal/netx"
	"github.com/npyrz/vm-it/internal/server"
)

const defaultPort = "8420"

// errOpen guards passwords and keys: plain HTTP is only used where the
// connection is already private.
var errOpen = errors.New("this connection isn't private, so nothing was sent")

// trustError means the machine vouches for itself, and either nobody has said
// that's fine yet, or it isn't the same certificate as last time.
type trustError struct {
	fingerprint string
	changed     bool
}

func (e *trustError) Error() string {
	if e.changed {
		return "this machine's certificate isn't the one you trusted. If you reinstalled vmit on it, remove it here and add it again; if not, something may be pretending to be it"
	}
	return "nobody has vouched for this machine's certificate yet"
}

// transport connects to the machine at base. Over plain HTTP, only private
// connections will do. With a pin, only the certificate with that fingerprint
// will; without one, the normal rules for HTTPS apply.
func transport(base, pin string) *http.Transport {
	plain := !strings.HasPrefix(base, "https://")
	dial := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 15 * time.Second}
	conf := &tls.Config{MinVersion: tls.VersionTLS12}
	if pin != "" {
		conf.InsecureSkipVerify = true // replaced by the check below
		conf.VerifyConnection = func(cs tls.ConnectionState) error {
			got := netx.Fingerprint(cs.PeerCertificates[0].Raw)
			if subtle.ConstantTimeCompare([]byte(got), []byte(pin)) != 1 {
				return &trustError{got, true}
			}
			return nil
		}
	}
	return &http.Transport{
		// No proxies: these are your own machines, and the key goes with every request.
		TLSClientConfig: conf, TLSHandshakeTimeout: 5 * time.Second, IdleConnTimeout: time.Minute, MaxIdleConnsPerHost: 4,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := dial.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			if plain && !private(c) {
				c.Close()
				return nil, errOpen
			}
			return c, nil
		},
	}
}

func private(c net.Conn) bool {
	from, err1 := netip.ParseAddrPort(c.LocalAddr().String())
	to, err2 := netip.ParseAddrPort(c.RemoteAddr().String())
	return err1 == nil && err2 == nil && netx.Private(from.Addr(), to.Addr())
}

type hello struct {
	VMIT       int
	Name       string
	NeedsSetup bool
	SignedIn   bool
	MACs       []string
}

// call makes one JSON request and reads the reply into out.
func call(ctx context.Context, rt *http.Transport, method, to, token string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	q, err := http.NewRequestWithContext(ctx, method, to, body)
	if err != nil {
		return err
	}
	if in != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		q.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := rt.RoundTrip(q)
	if err != nil {
		return explain(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var e struct{ Error string }
		json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&e)
		if e.Error == "" {
			e.Error = fmt.Sprintf("it answered, but not like vmit does (%s)", res.Status)
		}
		return &answerError{res.StatusCode, e.Error}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out); err != nil {
		return errors.New("it answered, but not like vmit does")
	}
	return nil
}

type answerError struct {
	code int
	msg  string
}

func (e *answerError) Error() string { return e.msg }

func explain(err error) error {
	var t *trustError
	var dns *net.DNSError
	var timeout net.Error
	switch {
	case errors.As(err, &t):
		return t
	case errors.Is(err, errOpen):
		return errOpen
	case errors.As(err, &dns):
		return fmt.Errorf("there's no machine called %s on your networks", dns.Name)
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return errors.New("it didn't answer. Check that it's on, and that you're both on the same network or Tailscale")
	}
	return errors.New("couldn't reach it. Run vmit status on it to see its address and whether it's running")
}

// find works out how to talk to whatever somebody typed into the address box.
// The password isn't involved: it's only sent once this has succeeded.
func find(ctx context.Context, typed, trusted string) (Machine, error) {
	host, port, scheme, err := parse(typed)
	if err != nil {
		return Machine{}, err
	}
	addr := net.JoinHostPort(host, port)
	var plainErr error
	if scheme != "https" {
		u := "http://" + addr
		rt := transport(u, "")
		defer rt.CloseIdleConnections()
		if plainErr = greet(ctx, rt, u); plainErr == nil {
			return Machine{URL: u}, nil
		}
		// HTTPS is worth a try if this connection isn't private, or if it
		// answered but wouldn't talk. vmit sends people there itself.
		var a *answerError
		if !errors.Is(plainErr, errOpen) && !errors.As(plainErr, &a) {
			return Machine{}, plainErr
		}
	}

	u := "https://" + addr
	c, err := (&tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", addr)
	if err != nil {
		if plainErr != nil && !errors.Is(plainErr, errOpen) {
			return Machine{}, plainErr
		}
		return Machine{}, explain(err)
	}
	chain := c.(*tls.Conn).ConnectionState().PeerCertificates
	c.Close()
	others := x509.NewCertPool()
	for _, x := range chain[1:] {
		others.AddCert(x)
	}
	pin := ""
	if _, err := chain[0].Verify(x509.VerifyOptions{DNSName: host, Intermediates: others}); err != nil {
		pin = netx.Fingerprint(chain[0].Raw)
		if trusted == "" || subtle.ConstantTimeCompare([]byte(pin), []byte(trusted)) != 1 {
			return Machine{}, &trustError{pin, false}
		}
	}
	rt := transport(u, pin)
	defer rt.CloseIdleConnections()
	if err := greet(ctx, rt, u); err != nil {
		return Machine{}, err
	}
	return Machine{URL: u, Fingerprint: pin}, nil
}

// greet checks that there's a vmit this app understands, ready for use.
func greet(ctx context.Context, rt *http.Transport, u string) error {
	var hi hello
	if err := call(ctx, rt, "GET", u+"/api/hello", "", nil, &hi); err != nil {
		return err
	}
	switch {
	case hi.VMIT == 0:
		return errors.New("something answered there, but it isn't vmit")
	case hi.VMIT > server.API:
		return errors.New("that machine runs a newer vmit than this app. Update the app first")
	case hi.NeedsSetup:
		return fmt.Errorf("it has no password yet. Open %s in a browser and set one, then come back", u)
	}
	return nil
}

func parse(typed string) (host, port, scheme string, err error) {
	bad := errors.New("that doesn't look like an address. Try something like 100.101.102.103 or old-laptop")
	s := strings.TrimSpace(typed)
	if ip, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		return ip.String(), defaultPort, "", nil
	}
	if !strings.Contains(s, "://") {
		s = "//" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(u.Hostname(), " \t") {
		return "", "", "", bad
	}
	switch u.Scheme {
	case "", "http", "https":
	default:
		return "", "", "", bad
	}
	port = u.Port()
	if port == "" {
		port = defaultPort
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return u.Hostname(), port, u.Scheme, nil
}
