package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/hub"
	"github.com/npyrz/vm-it/web"
)

// desk shows all your machines in one place.
func desk(args []string) error {
	f, data := flags("desk")
	tab := f.Bool("tab", false, "use a normal browser tab instead of a window of its own")
	print := f.Bool("print", false, "open nothing, just print the address")
	if err := f.Parse(args); err != nil {
		return err
	}
	dir := *data
	if dir == "" {
		dir = config.DefaultDir()
	}
	dir, err := filepath.Abs(filepath.Join(dir, "desk"))
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return hub.Run(ctx, dir, web.Assets(), func(ctx context.Context, url string) error {
		if *tab || *print {
			return hub.Tab(ctx, url, *print)
		}
		return hub.Window(ctx, dir, url)
	})
}
