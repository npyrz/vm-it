package server

import (
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (s *Server) places(w http.ResponseWriter, _ *http.Request) { send(w, s.Files.Places()) }

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	l, err := s.Files.List(r.URL.Query().Get("path"))
	if err != nil {
		failed(w, err)
		return
	}
	send(w, l)
}

// viewable are the types a browser may show by itself. It's a fixed list, not
// the system's, which differs between machines. HTML and SVG are missing on
// purpose: they can run scripts, and this site can open a shell.
var viewable = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".bmp": "image/bmp", ".ico": "image/x-icon",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".wav": "audio/wav", ".flac": "audio/flac", ".ogg": "audio/ogg", ".opus": "audio/ogg",
}

func (s *Server) read(w http.ResponseWriter, r *http.Request) {
	f, info, err := s.Files.Open(r.URL.Query().Get("path"))
	if err != nil {
		failed(w, err)
		return
	}
	defer f.Close()
	serveFile(w, r, f, info.Name(), info.ModTime(), r.URL.Query().Get("view") != "1")
}

func serveFile(w http.ResponseWriter, r *http.Request, f io.ReadSeeker, name string, mod time.Time, download bool) {
	h := w.Header()
	// Even if something slips through, it can't run scripts or reach the API.
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
	ctype, how := viewable[strings.ToLower(filepath.Ext(name))], "inline"
	if ctype == "" {
		ctype, download = "application/octet-stream", true
	}
	if download {
		how = "attachment"
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Disposition", mime.FormatMediaType(how, map[string]string{"filename": name}))
	h.Set("X-Modified", mod.UTC().Format(time.RFC3339Nano))
	http.ServeContent(w, r, "", mod, f)
}

func (s *Server) save(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var unless time.Time
	if v := q.Get("unless"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			fail(w, http.StatusBadRequest, errors.New("that isn't a time"))
			return
		}
		unless = t
	}
	e, err := s.Files.Save(q.Get("path"), r.Body, q.Get("overwrite") == "1", unless)
	if err != nil {
		failed(w, err)
		return
	}
	s.note(r, "saved a file", e.Path)
	send(w, e)
}

func (s *Server) zip(w http.ResponseWriter, r *http.Request) {
	paths := r.URL.Query()["path"]
	if len(paths) == 0 {
		fail(w, http.StatusBadRequest, errors.New("nothing to zip"))
		return
	}
	// Check up front: once the download has started there's no way to say no.
	for _, p := range paths {
		if err := s.Files.Check(p); err != nil {
			failed(w, err)
			return
		}
	}
	name := "files"
	if b := filepath.Base(paths[0]); len(paths) == 1 && !strings.ContainsAny(b, `/\`) {
		name = b
	}
	zipTo(w, name, func(out io.Writer) error { return s.Files.Zip(out, paths) })
}

func zipTo(w http.ResponseWriter, name string, write func(io.Writer) error) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ".zip"}))
	if err := write(w); err != nil {
		slog.Warn("zip stopped early", "error", err)
		// Drop the connection, so the browser shows a failed download rather
		// than handing over a zip with files missing.
		panic(http.ErrAbortHandler)
	}
}

func (s *Server) fileAction(w http.ResponseWriter, r *http.Request) {
	var in struct{ Do, Path, To string }
	if !take(w, r, &in) {
		return
	}
	var err error
	var what string
	note, out := in.Path, any(ok)
	switch in.Do {
	case "mkdir":
		what, err = "made a folder", s.Files.Mkdir(in.Path)
	case "move":
		what, note, err = "moved", in.Path+" → "+in.To, s.Files.Move(in.Path, in.To)
	case "copy":
		what, note, err = "copied", in.Path+" → "+in.To, s.Files.Copy(in.Path, in.To)
	case "trash":
		what = "moved to the bin"
		out, err = s.Files.Trash(in.Path)
	case "delete":
		what, err = "deleted for good", s.Files.Delete(in.Path)
	default:
		fail(w, http.StatusBadRequest, fmt.Errorf("%q isn't something files can do", in.Do))
		return
	}
	if err != nil {
		failed(w, err)
		return
	}
	s.note(r, what, note)
	send(w, out)
}

func (s *Server) bin(w http.ResponseWriter, _ *http.Request) {
	list, err := s.Files.Bin()
	if err != nil {
		failed(w, err)
		return
	}
	send(w, list)
}

func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID string }
	if !take(w, r, &in) {
		return
	}
	b, err := s.Files.Restore(in.ID)
	if err != nil {
		failed(w, err)
		return
	}
	s.note(r, "restored from the bin", b.From)
	send(w, b)
}

func (s *Server) purge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID  string
		All bool
	}
	if !take(w, r, &in) {
		return
	}
	// An empty ID means everything, so that has to be said out loud.
	if (in.ID == "") != in.All {
		fail(w, http.StatusBadRequest, errors.New("say what to remove"))
		return
	}
	if err := s.Files.Purge(in.ID); err != nil {
		failed(w, err)
		return
	}
	if in.All {
		s.note(r, "emptied the bin", "")
	} else {
		s.note(r, "removed something from the bin for good", "")
	}
	send(w, ok)
}

// ---- share links ----

func (s *Server) shares(w http.ResponseWriter, _ *http.Request) {
	list, err := s.Files.Shares()
	if err != nil {
		failed(w, err)
		return
	}
	send(w, list)
}

func (s *Server) share(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path  string
		Hours float64 // 0 means until it's turned off
		Limit int
	}
	if !take(w, r, &in) {
		return
	}
	if in.Hours < 0 || in.Hours > 24*366 || in.Limit < 0 {
		fail(w, http.StatusBadRequest, errors.New("pick a time of up to a year"))
		return
	}
	sh, err := s.Files.Share(in.Path, time.Duration(in.Hours*float64(time.Hour)), in.Limit)
	if err != nil {
		failed(w, err)
		return
	}
	s.note(r, "made a share link", sh.Path)
	send(w, sh)
}

func (s *Server) unshare(w http.ResponseWriter, r *http.Request) {
	if err := s.Files.Unshare(r.PathValue("id")); err != nil {
		failed(w, err)
		return
	}
	s.note(r, "turned off a share link", "")
	send(w, ok)
}

//go:embed share.html
var shareHTML string

var shareTmpl = template.Must(template.New("share").Parse(shareHTML))

func (s *Server) sharePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	page := map[string]any{"Machine": s.Cfg.Get().DisplayName()}
	if sh, err := s.Files.Shared(r.PathValue("key"), false); err != nil {
		w.WriteHeader(http.StatusNotFound)
	} else {
		page["Share"], page["Size"] = sh, human(sh.Size)
		if !sh.Expires.IsZero() {
			page["Left"] = left(time.Until(sh.Expires))
		}
	}
	if err := shareTmpl.Execute(w, page); err != nil {
		slog.Debug("share page cut short", "error", err)
	}
}

func (s *Server) shareGet(w http.ResponseWriter, r *http.Request) {
	// Each request counts, so partial requests can't stretch a limited link.
	r.Header.Del("Range")
	sh, err := s.Files.Shared(r.PathValue("key"), r.Method == http.MethodGet)
	if err != nil {
		http.Redirect(w, r, "/s/"+r.PathValue("key"), http.StatusSeeOther)
		return
	}
	s.note(r, "downloaded a shared file", sh.Path)
	if sh.Dir {
		zipTo(w, sh.Name, func(out io.Writer) error { return s.Files.Zip(out, []string{sh.Path}) })
		return
	}
	f, info, err := s.Files.Open(sh.Path)
	if err != nil {
		failed(w, err)
		return
	}
	defer f.Close()
	serveFile(w, r, f, info.Name(), info.ModTime(), true)
}

func human(n int64) string {
	f, unit := float64(n), 0
	for f >= 1000 && unit < 4 {
		f, unit = f/1000, unit+1
	}
	if unit == 0 {
		return strconv.FormatInt(n, 10) + " bytes"
	}
	return strconv.FormatFloat(f, 'f', 1, 64) + " " + []string{"", "KB", "MB", "GB", "TB"}[unit]
}

func left(d time.Duration) string {
	switch {
	case d > 48*time.Hour:
		return fmt.Sprintf("%d days", int(d.Hours()/24))
	case d > 2*time.Hour:
		return fmt.Sprintf("%d hours", int(d.Hours()))
	}
	return fmt.Sprintf("%d minutes", int(d.Minutes())+1)
}
