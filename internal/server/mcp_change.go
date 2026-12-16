package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/npyrz/vm-it/internal/files"
)

const maxEdit = 4 << 20

// changeTools has nothing that deletes for good: what an agent throws away
// waits in the recycle bin for its person.
func (a *agent) changeTools(srv *mcp.Server) {
	addTool(a, srv, change("write_file", "Write a file", true,
		"Writes a text file on this computer. The folder has to exist already. To change part of a file, edit_file is safer."), a.writeFile)
	addTool(a, srv, change("edit_file", "Edit a file", true,
		"Replaces some text in a file on this computer, and leaves the rest as it is. The old text has to match exactly and appear only once, unless you set all."), a.editFile)
	addTool(a, srv, change("make_folder", "Make a folder", false,
		"Makes a folder on this computer, inside one that exists already."), a.makeFolder)
	addTool(a, srv, change("move", "Move or rename", true,
		"Moves or renames a file or folder on this computer. It never replaces something that's already there."), a.move)
	addTool(a, srv, change("move_to_bin", "Move to the recycle bin", true,
		"Moves a file or folder on this computer to vmit's recycle bin, where its owner can get it back."), a.moveToBin)
}

func change(name, title string, destructive bool, what string) *mcp.Tool {
	no := false
	return &mcp.Tool{Name: name, Title: title, Description: what, Annotations: &mcp.ToolAnnotations{Title: title, DestructiveHint: &destructive, OpenWorldHint: &no}}
}

type writeIn struct {
	Path    string `json:"path" jsonschema:"full path of the file"`
	Text    string `json:"text" jsonschema:"everything the file should contain"`
	Replace bool   `json:"replace,omitempty" jsonschema:"write over the file if there is one already"`
}

func (a *agent) writeFile(_ context.Context, in writeIn) (*mcp.CallToolResult, error) {
	e, err := a.files.Save(in.Path, strings.NewReader(in.Text), in.Replace, time.Time{})
	if errors.Is(err, files.ErrExists) && !in.Replace {
		return nil, errors.New("there's already something with that name; set replace if it's a file you mean to write over")
	}
	if err != nil {
		return nil, err
	}
	a.did("saved a file", e.Path)
	return text(fmt.Sprintf("Saved %s (%s).", e.Path, human(e.Size))), nil
}

type editIn struct {
	Path string `json:"path" jsonschema:"full path of the file"`
	Old  string `json:"old" jsonschema:"the text to replace, exactly as it is in the file"`
	New  string `json:"new" jsonschema:"what to put there instead"`
	All  bool   `json:"all,omitempty" jsonschema:"replace it everywhere it appears"`
}

func (a *agent) editFile(_ context.Context, in editIn) (*mcp.CallToolResult, error) {
	if in.Old == "" || in.Old == in.New {
		return nil, errors.New("say what to replace, and with what")
	}
	f, info, err := a.files.Open(in.Path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxEdit {
		f.Close()
		return nil, fmt.Errorf("that file is %s, and the most you can edit is %s", human(info.Size()), human(maxEdit))
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxEdit))
	f.Close() // now, because Windows won't replace a file that's open
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return nil, errors.New("that isn't a plain UTF-8 text file, so editing it here could damage it")
	}
	body := string(raw)
	n := strings.Count(body, in.Old)
	if n == 0 && strings.Contains(body, "\r\n") {
		// read_file doesn't show how lines end, so the agent can't know.
		crlf := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n") }
		in.Old, in.New = crlf(in.Old), crlf(in.New)
		n = strings.Count(body, in.Old)
	}
	switch {
	case n == 0:
		return nil, errors.New("the old text isn't in that file; read it again and copy the text exactly")
	case n > 1 && !in.All:
		return nil, fmt.Errorf("the old text is in that file %d times; include more around it, or set all", n)
	}
	// Refused if somebody else changed the file since it was opened above.
	e, err := a.files.Save(in.Path, strings.NewReader(strings.ReplaceAll(body, in.Old, in.New)), true, info.ModTime())
	if err != nil {
		return nil, err
	}
	a.did("edited a file", e.Path)
	if n == 1 {
		return text("Replaced it in " + e.Path + "."), nil
	}
	return text(fmt.Sprintf("Replaced it %d times in %s.", n, e.Path)), nil
}

type pathIn struct {
	Path string `json:"path" jsonschema:"full path"`
}

func (a *agent) makeFolder(_ context.Context, in pathIn) (*mcp.CallToolResult, error) {
	if err := a.files.Mkdir(in.Path); err != nil {
		return nil, err
	}
	a.did("made a folder", in.Path)
	return text("Made " + in.Path + "."), nil
}

type moveIn struct {
	From string `json:"from" jsonschema:"full path of what to move"`
	To   string `json:"to" jsonschema:"full path it should have afterwards, with its name"`
}

func (a *agent) move(_ context.Context, in moveIn) (*mcp.CallToolResult, error) {
	if err := a.files.Move(in.From, in.To); err != nil {
		return nil, err
	}
	a.did("moved", in.From+" → "+in.To)
	return text("Moved it to " + in.To + "."), nil
}

func (a *agent) moveToBin(_ context.Context, in pathIn) (*mcp.CallToolResult, error) {
	b, err := a.files.Trash(in.Path)
	if err != nil {
		return nil, err
	}
	a.did("moved to the bin", b.From)
	return text(b.Name + " is in the recycle bin now. Its owner can put it back, under Recycle bin on this machine's desktop."), nil
}
