package server

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/npyrz/vm-it/internal/files"
	"github.com/npyrz/vm-it/internal/vitals"
)

// Agents pay for every word they read, so answers are short plain text with a
// limit, and say how to get the rest.
const (
	maxEntries = 500
	maxLines   = 2000
	maxText    = 64 << 10
	maxScan    = 256 << 20 // how far into a file to look for a line
	maxDecode  = 8 << 20
	maxPicture = 3 << 20
)

func (a *agent) lookTools(srv *mcp.Server) {
	addTool(a, srv, look("machine_info", "About this machine",
		"What this computer is, how busy it is, what you may do on it, and what its owner wants left alone."), a.machineInfo)
	addTool(a, srv, look("list_programs", "Running programs",
		"The programs running on this computer, busiest first."), a.listPrograms)
	addTool(a, srv, look("list_folder", "List a folder",
		fmt.Sprintf("What's in a folder on this computer. Without a path, it lists the places you can start from. Shows up to %d entries.", maxEntries)), a.listFolder)
	addTool(a, srv, look("read_file", "Read a file",
		fmt.Sprintf("Reads a text file on this computer, up to %d lines or %d KB at a time, or shows you a picture.", maxLines, maxText>>10)), a.readFile)
}

func (a *agent) machineInfo(_ context.Context, _ struct{}) (*mcp.CallToolResult, error) {
	c, v := a.s.Cfg.Get(), a.s.Vitals.Read()
	m := v.Machine
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	p("%s runs %s on %s, with vmit %s as the account %q.", c.DisplayName(), m.System, m.Arch, a.s.Version, account())
	p("Its clock says %s. It has been up since %s.", v.Time, m.Booted.Local().Format(time.RFC3339))
	p("Processor: %s, %d threads, %.0f%% busy.", m.CPU, m.Threads, v.Now.CPU)
	p("Memory: %s of %s in use.", human(int64(v.MemUsed)), human(int64(m.Memory)))
	for _, d := range v.Disks {
		p("Disk %s has %s free of %s.", d.Path, human(int64(d.Total-d.Used)), human(int64(d.Total)))
	}
	if v.Battery != nil {
		p("Battery: %d%%%s.", v.Battery.Percent, map[bool]string{true: ", plugged in"}[v.Battery.Plugged])
	}
	if v.TempC > 0 {
		p("Temperature: %.0f °C.", v.TempC)
	}

	p("\nWhat your key, %q, allows:", a.Label)
	if roots := c.Files.Roots; a.All && len(roots) > 0 {
		p("- Folders: %s, and nothing outside.", strings.Join(roots, ", "))
	} else if a.All {
		p("- Folders: all that this account can open, except vmit's own.")
	} else {
		p("- Folders: %s, and nothing outside.", cmp.Or(strings.Join(a.Folders, ", "), "none"))
	}
	p("- Changing files: %s.", yes(a.Change))
	run := a.Run && c.Terminal
	if run {
		p("- Running commands: yes, in %s. Nothing checks where a command goes, so it's up to you to keep to those folders.", shellName())
	} else {
		p("- Running commands: no.")
	}

	g := c.Guard
	if g.Power || len(g.Processes) > 0 || len(g.Paths) > 0 {
		p("\nThis machine has a job to do. Its owner wants these left alone:")
		if len(g.Paths) > 0 {
			p("- Don't change anything in: %s", strings.Join(g.Paths, ", "))
		}
		if len(g.Processes) > 0 {
			p("- Don't stop these programs: %s", strings.Join(g.Processes, ", "))
		}
		if g.Power {
			p("- Don't restart it, shut it down or put it to sleep.")
		}
		if run {
			p("Commands aren't checked against this list, so it's up to you to respect it.")
		}
	}
	return text(b.String()), nil
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

type programsIn struct {
	Name  string `json:"name,omitempty" jsonschema:"only programs with this in their name"`
	Limit int    `json:"limit,omitempty" jsonschema:"how many to show; 30 if left out"`
}

func (a *agent) listPrograms(_ context.Context, in programsIn) (*mcp.CallToolResult, error) {
	all, err := a.s.Vitals.Processes()
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(p vitals.Process) bool { return !has(p.Name, in.Name) })
	show := all[:min(len(all), clampTo(in.Limit, 30, maxEntries))]
	g := a.s.Cfg.Get().Guard
	var b strings.Builder
	fmt.Fprintf(&b, "%d programs, %d shown.\npid\tprocessor\tmemory\tname\n", len(all), len(show))
	for _, p := range show {
		note := ""
		if protected(g, p.PID, p.Name) {
			note = "\t(leave alone)"
		}
		fmt.Fprintf(&b, "%d\t%.1f%%\t%s\t%s%s\n", p.PID, p.CPU, human(int64(p.Memory)), p.Name, note)
	}
	return text(b.String()), nil
}

func has(name, part string) bool {
	return strings.Contains(strings.ToLower(name), strings.ToLower(part))
}

func clampTo(n, usual, most int) int {
	if n <= 0 {
		return usual
	}
	return min(n, most)
}

type listIn struct {
	Path string `json:"path,omitempty" jsonschema:"full path of the folder; leave it out to see where you can start"`
	Name string `json:"name,omitempty" jsonschema:"only entries with this in their name"`
}

func (a *agent) listFolder(_ context.Context, in listIn) (*mcp.CallToolResult, error) {
	var b strings.Builder
	if in.Path == "" {
		b.WriteString("Places to start:\n")
		for _, p := range a.files.Places() {
			fmt.Fprintf(&b, "%s", p.Path)
			if p.Total > 0 {
				fmt.Fprintf(&b, "\t(%s free of %s)", human(int64(p.Free)), human(int64(p.Total)))
			}
			b.WriteByte('\n')
		}
		return text(b.String()), nil
	}
	l, err := a.files.List(in.Path)
	if err != nil {
		return nil, err
	}
	l.Entries = slices.DeleteFunc(l.Entries, func(e files.Entry) bool { return !has(e.Name, in.Name) })
	slices.SortFunc(l.Entries, func(x, y files.Entry) int {
		if x.Dir != y.Dir {
			return map[bool]int{true: -1, false: 1}[x.Dir]
		}
		return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	count := "nothing"
	if n := len(l.Entries); n == 1 {
		count = "1 entry"
	} else if n > 1 {
		count = fmt.Sprintf("%d entries", n)
	}
	fmt.Fprintf(&b, "%s has %s", l.Path, count)
	if in.Name != "" {
		fmt.Fprintf(&b, " with %q in the name", in.Name)
	}
	if len(l.Entries) > maxEntries {
		fmt.Fprintf(&b, ". These are the first %d; use name to narrow it down", maxEntries)
		l.Entries = l.Entries[:maxEntries]
	}
	b.WriteString(".\n")
	if l.Guarded {
		b.WriteString("Its owner wants this folder left alone, so it's read-only here.\n")
	}
	for _, e := range l.Entries {
		size, end := human(e.Size), ""
		if e.Dir {
			size, end = "folder", string(filepath.Separator)
		}
		if e.Guarded && !l.Guarded {
			end += "\t(read-only)"
		}
		fmt.Fprintf(&b, "%s\t%s\t%s%s\n", e.Modified.Local().Format("2006-01-02 15:04"), size, e.Name, end)
	}
	return text(b.String()), nil
}

type readIn struct {
	Path  string `json:"path" jsonschema:"full path of the file"`
	Start int    `json:"start,omitempty" jsonschema:"first line to read, counting from 1"`
	Lines int    `json:"lines,omitempty" jsonschema:"how many lines to read"`
	End   bool   `json:"end,omitempty" jsonschema:"read the last lines instead, which is quick even in a huge log"`
}

var pictures = []string{".png", ".jpg", ".jpeg", ".gif", ".webp"}

func (a *agent) readFile(_ context.Context, in readIn) (*mcp.CallToolResult, error) {
	f, info, err := a.files.Open(in.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if ext := strings.ToLower(filepath.Ext(in.Path)); slices.Contains(pictures, ext) {
		if info.Size() > maxPicture {
			return nil, fmt.Errorf("that picture is %s, and the most you can be shown is %s", human(info.Size()), human(maxPicture))
		}
		raw, err := io.ReadAll(io.LimitReader(f, maxPicture))
		if err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: raw, MIMEType: viewable[ext]}}}, nil
	}
	body, note, err := readText(f, info.Size(), in.Start, clampTo(in.Lines, maxLines, maxLines), in.End)
	if err != nil {
		return nil, err
	}
	return text(body, note), nil
}

// readText reads some lines of a text file, and says in note what was left out.
func readText(f io.ReadSeeker, size int64, start, count int, end bool) (body, note string, err error) {
	head := make([]byte, 8<<10)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", "", err
	}
	head = head[:n]
	switch {
	case n == 0:
		return "", "The file is empty.", nil
	case bytes.HasPrefix(head, []byte{0xFF, 0xFE}), bytes.HasPrefix(head, []byte{0xFE, 0xFF}):
		// Windows PowerShell writes its output like this.
		if size > maxDecode {
			return "", "", fmt.Errorf("that file is UTF-16 and %s, which is too big to convert", human(size))
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return "", "", err
		}
		raw, err := io.ReadAll(io.LimitReader(f, maxDecode))
		if err != nil {
			return "", "", err
		}
		decoded := fromUTF16(raw)
		f, size = strings.NewReader(decoded), int64(len(decoded))
	case bytes.IndexByte(head, 0) >= 0:
		return "", "", fmt.Errorf("that isn't a text file (%s)", human(size))
	}
	if end {
		return lastLines(f, size, count)
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", "", err
	}
	start = max(start, 1)
	scan := io.LimitReader(f, maxScan)
	in := bufio.NewReaderSize(scan, 64<<10)
	var b strings.Builder
	line, whole := 1, true
	for line < start+count && b.Len() < maxText {
		part, more, err := in.ReadLine()
		if err != nil {
			if scan.(*io.LimitedReader).N == 0 {
				return "", "", fmt.Errorf("line %d is too far into this file (%s) to read from the start; set end to read its last lines", start, human(size))
			}
			if line <= start && b.Len() == 0 {
				return "", fmt.Sprintf("The file has only %d lines.", line-1), nil
			}
			return b.String(), "", nil
		}
		if line >= start {
			room := maxText - b.Len()
			b.Write(part[:min(len(part), room)])
			whole = !more && len(part) <= room
			if !more {
				b.WriteByte('\n')
			}
		}
		if !more {
			line++
		}
	}
	if !whole {
		return b.String(), fmt.Sprintf("Cut off in line %d, which is very long.", line), nil
	}
	if _, err := in.Peek(1); err != nil {
		return b.String(), "", nil
	}
	return b.String(), fmt.Sprintf("That was lines %d to %d. There's more: go on with start=%d.", start, line-1, line), nil
}

func lastLines(f io.ReadSeeker, size int64, count int) (body, note string, err error) {
	from := max(size-maxText, 0)
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return "", "", err
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxText))
	if err != nil {
		return "", "", err
	}
	if _, rest, found := bytes.Cut(raw, []byte("\n")); from > 0 && found {
		raw = rest // the first line is only half there
	}
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n"), "\n")
	cut := from > 0 || len(lines) > count
	lines = lines[max(len(lines)-count, 0):]
	if cut {
		note = fmt.Sprintf("Those were the last %d lines.", len(lines))
	}
	return strings.Join(lines, "\n") + "\n", note, nil
}

func fromUTF16(raw []byte) string {
	var order binary.ByteOrder = binary.LittleEndian
	if raw[0] == 0xFE {
		order = binary.BigEndian
	}
	raw = raw[2:]
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = order.Uint16(raw[2*i:])
	}
	return string(utf16.Decode(units))
}
