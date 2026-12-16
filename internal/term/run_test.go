package term

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func either(windows, others string) string {
	if runtime.GOOS == "windows" {
		return windows
	}
	return others
}

func TestRun(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	run := func(line string) (string, int) {
		t.Helper()
		var out bytes.Buffer
		code, left, err := Run(context.Background(), line, dir, &out)
		if err != nil || left {
			t.Fatalf("%s: left %v, %v", line, left, err)
		}
		return strings.TrimSpace(out.String()), code
	}
	if out, code := run(either("(Get-Location).Path", "pwd -P")); out != dir || code != 0 {
		t.Errorf("folder: %q, code %d", out, code)
	}
	if out, _ := run("echo 'héllo \"wörld\" $x'"); out != `héllo "wörld" $x` {
		t.Errorf("quotes and accents: %q", out)
	}
	if _, code := run("exit 3"); code != 3 {
		t.Errorf("exit code: %d", code)
	}
	if out, _ := run(either("[Console]::Error.WriteLine('oops')", "echo oops >&2")); out != "oops" {
		t.Errorf("errors: %q", out)
	}
}

// The command here starts another program that would leave a file behind if it
// lived long enough.
func TestRunEndsTheWholeFamily(t *testing.T) {
	dir := t.TempDir()
	proof, up := filepath.Join(dir, "survived"), filepath.Join(dir, "up")
	line := either(
		`powershell -NoProfile -Command "New-Item '`+up+`' | Out-Null; Start-Sleep 4; New-Item '`+proof+`'"; 'no'`,
		`sh -c 'touch "`+up+`"; sleep 4; touch "`+proof+`"'; echo no`)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for range 200 {
			if _, err := os.Stat(up); err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		cancel()
	}()
	var out bytes.Buffer
	began := time.Now()
	if _, _, err := Run(ctx, line, dir, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(up); err != nil {
		t.Fatalf("the inner program never started: %s", out.String())
	}
	if took := time.Since(began); took > 12*time.Second || strings.Contains(out.String(), "no") {
		t.Errorf("it wasn't stopped: %s, %q", took, out.String())
	}
	time.Sleep(5 * time.Second)
	if _, err := os.Stat(proof); err == nil {
		t.Error("the program it started went on without it")
	}
}

func TestRunDoesNotWaitForWhatIsLeftBehind(t *testing.T) {
	dir := t.TempDir()
	proof := filepath.Join(dir, "done")
	line := either(
		`Start-Process -NoNewWindow powershell -ArgumentList '-NoProfile','-Command',"Start-Sleep 6; New-Item '`+proof+`'"; 'started'`,
		`(sleep 6; touch "`+proof+`") & echo started`)
	var out bytes.Buffer
	began := time.Now()
	code, left, err := Run(context.Background(), line, dir, &out)
	if err != nil || code != 0 || !left || !strings.Contains(out.String(), "started") {
		t.Fatalf("code %d, left %v, %v: %s", code, left, err, out.String())
	}
	if took := time.Since(began); took > 5900*time.Millisecond {
		t.Errorf("it waited %s", took)
	}
	for range 150 {
		if _, err := os.Stat(proof); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Error("what it left running was stopped")
}
