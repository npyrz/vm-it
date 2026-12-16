package hub

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// Window shows url in a window without tabs or an address bar, using a browser
// that can do that, and returns when it's closed. Without one it opens a normal
// tab and waits for ctx to end.
func Window(ctx context.Context, dir, url string) error {
	if path := appBrowser(); path != "" {
		// Its own profile keeps it apart from everyday browsing, and makes the
		// program last exactly as long as the window.
		c := exec.CommandContext(ctx, path, "--app="+url, "--user-data-dir="+filepath.Join(dir, "window"),
			"--no-first-run", "--no-default-browser-check", "--window-size=1280,820")
		began := time.Now()
		err := c.Run()
		if ctx.Err() != nil || err == nil || time.Since(began) > 5*time.Second {
			return nil
		}
		// It gave up at once. A normal tab still works.
	}
	return Tab(ctx, url, false)
}

// Tab shows url in the default browser, or only prints it, and waits for ctx
// to end.
func Tab(ctx context.Context, url string, print bool) error {
	if print || open(url) != nil {
		fmt.Printf("Open this within two minutes:\n  %s\n", url)
	} else {
		fmt.Println("Your machines are open in the browser.")
	}
	fmt.Println("Keep this running while you use it. Ctrl+C closes it.")
	<-ctx.Done()
	return nil
}

func open(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Run()
	case "darwin":
		return exec.Command("open", url).Run()
	}
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("no screen")
	}
	return exec.Command("xdg-open", url).Run()
}

// appBrowser finds a browser with an app mode.
func appBrowser() string {
	var paths, names []string
	switch runtime.GOOS {
	case "windows":
		for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
			if root != "" {
				paths = append(paths, filepath.Join(root, `Microsoft\Edge\Application\msedge.exe`), filepath.Join(root, `Google\Chrome\Application\chrome.exe`))
			}
		}
	case "darwin":
		for _, n := range []string{"Google Chrome", "Microsoft Edge", "Brave Browser", "Chromium"} {
			paths = append(paths, "/Applications/"+n+".app/Contents/MacOS/"+n)
		}
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return ""
		}
		names = []string{"google-chrome", "google-chrome-stable", "microsoft-edge", "brave-browser", "chromium", "chromium-browser"}
	}
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}
