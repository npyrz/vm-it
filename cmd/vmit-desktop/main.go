// Command vmit-desktop is the desktop app: all your machines in one window.
// On Windows the window is its own; elsewhere it borrows a browser's, the same
// as `vmit desk`.
package main

import (
	"context"
	"path/filepath"

	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/hub"
	"github.com/npyrz/vm-it/web"
)

//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.json --arch amd64,arm64,386

func main() {
	dir := filepath.Join(config.DefaultDir(), "desk")
	err := hub.Run(context.Background(), dir, web.Assets(), func(ctx context.Context, url string) error {
		return show(ctx, dir, url)
	})
	if err != nil {
		complain(err)
	}
}
