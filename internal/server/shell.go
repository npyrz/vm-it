package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/npyrz/vm-it/internal/auth"
	"github.com/npyrz/vm-it/internal/term"
)

var errNoShell = errors.New("shells are turned off on this machine")

// How often an open shell checks that its browser is still signed in.
var recheck = 20 * time.Second

func (s *Server) shells(w http.ResponseWriter, _ *http.Request) { send(w, s.Term.List()) }

func (s *Server) closeShell(w http.ResponseWriter, r *http.Request) {
	sess, err := s.Term.Get(r.PathValue("id"))
	if err != nil {
		failed(w, err)
		return
	}
	sess.Close()
	s.note(r, "closed a shell", "")
	send(w, ok)
}

// viewer queues output for one browser. If the browser can't keep up it's cut
// off instead of slowing the shell down; it reconnects and gets a replay.
type viewer struct {
	out  chan []byte
	end  chan int
	drop context.CancelFunc
}

func (v *viewer) Output(b []byte) {
	select {
	case v.out <- b:
	default:
		v.drop()
	}
}

func (v *viewer) Ended(code int) { v.end <- code }

// shell connects a browser to a new shell, or to a running one given ?id=.
// Binary messages are terminal data; text messages are JSON about the session.
func (s *Server) shell(w http.ResponseWriter, r *http.Request) {
	if !s.Cfg.Get().Terminal {
		fail(w, http.StatusForbidden, errNoShell)
		return
	}
	q := r.URL.Query()
	num := func(k string) int { n, _ := strconv.Atoi(q.Get(k)); return n }
	var sess *term.Session
	var err error
	again := q.Get("id") != ""
	if again {
		if sess, err = s.Term.Get(q.Get("id")); err != nil && !errors.Is(err, term.ErrGone) {
			failed(w, err)
			return
		}
	}
	// Accept refuses pages from other origins, so another website can't use a
	// signed-in browser to reach a shell.
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	// Browsers can't see why a WebSocket was refused, so reasons travel inside it.
	bye := func(v map[string]any) {
		say(ctx, c, v)
		c.Close(websocket.StatusNormalClosure, "")
	}
	if sess == nil {
		if again {
			bye(map[string]any{"ended": -1})
			return
		}
		if sess, err = s.Term.Start(num("cols"), num("rows")); err != nil {
			bye(map[string]any{"error": err.Error()})
			return
		}
		s.note(r, "opened a shell", sess.Shell)
	}
	// "again" tells the browser the first output is a replay, so its terminal
	// doesn't answer old questions and type nonsense into the shell.
	if say(ctx, c, map[string]any{"id": sess.ID, "shell": sess.Shell, "again": again}) != nil {
		return
	}
	v := &viewer{out: make(chan []byte, 512), end: make(chan int, 1), drop: cancel}
	detach, err := sess.Attach(v)
	if err != nil {
		bye(map[string]any{"ended": -1})
		return
	}
	defer detach()

	go func() {
		defer cancel()
		for {
			kind, b, err := c.Read(ctx)
			if err != nil {
				return
			}
			if kind == websocket.MessageBinary {
				if sess.Write(b) != nil {
					return
				}
				continue
			}
			var m struct{ Cols, Rows int }
			if json.Unmarshal(b, &m) == nil && m.Cols > 0 && m.Rows > 0 {
				sess.Resize(m.Cols, m.Rows)
			}
		}
	}()

	tok, _ := r.Context().Value(ctxKey{}).(auth.Token)
	check := time.NewTicker(recheck)
	defer check.Stop()
	for {
		select {
		case b := <-v.out:
			if write(ctx, c, websocket.MessageBinary, b) != nil {
				return
			}
		case code := <-v.end:
			for len(v.out) > 0 {
				if write(ctx, c, websocket.MessageBinary, <-v.out) != nil {
					return
				}
			}
			bye(map[string]any{"ended": code})
			return
		case <-check.C:
			// Signing a device out must also cut off the shells it has open.
			if !s.Auth.Valid(tok.ID) {
				c.Close(websocket.StatusPolicyViolation, "signed out")
				return
			}
			if c.Ping(ctx) != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

func write(ctx context.Context, c *websocket.Conn, kind websocket.MessageType, b []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return c.Write(ctx, kind, b)
}

func say(ctx context.Context, c *websocket.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return write(ctx, c, websocket.MessageText, b)
}
