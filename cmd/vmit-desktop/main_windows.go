package main

import (
	"context"
	"path/filepath"
	"runtime"

	webview "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"

	"github.com/npyrz/vm-it/internal/hub"
)

const icon = 1 // its number in winres.json

// show opens the app's window and returns when it's closed.
func show(ctx context.Context, dir, url string) error {
	// Part of Windows 11 and of any Windows 10 that gets updates.
	if v, err := webviewloader.GetInstalledVersion(); err != nil || v == "" {
		return hub.Window(ctx, dir, url)
	}
	runtime.LockOSThread() // Windows ties a window to the thread that made it
	w := webview.NewWithOptions(webview.WebViewOptions{
		DataPath: filepath.Join(dir, "webview"), AutoFocus: true,
		WindowOptions: webview.WindowOptions{Title: "vmit", Width: scaled(1280), Height: scaled(840), IconId: icon, Center: true},
	})
	if w == nil {
		return hub.Window(ctx, dir, url)
	}
	defer w.Destroy()
	w.SetSize(int(scaled(760)), int(scaled(520)), webview.HintMin)
	w.Navigate(url)
	w.Run()
	return nil
}

var user32 = windows.NewLazySystemDLL("user32.dll")

// scaled turns a size into pixels for this screen's zoom setting.
func scaled(n uint) uint {
	p := user32.NewProc("GetDpiForSystem")
	if p.Find() != nil {
		return n
	}
	dpi, _, _ := p.Call()
	return n * uint(dpi) / 96
}

func complain(err error) {
	text, _ := windows.UTF16PtrFromString("vmit couldn't start: " + err.Error())
	title, _ := windows.UTF16PtrFromString("vmit")
	windows.MessageBox(0, text, title, windows.MB_ICONERROR)
}
