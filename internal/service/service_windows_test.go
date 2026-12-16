package service

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestLastResult(t *testing.T) {
	row := func(result string) []byte {
		return []byte(`"PC","\vmit","N/A","Ready","Interactive/Background","12/14/2026 6:23:39 PM","` + result + `","sam","C:\vmit.exe serve --data "C:\x y" --log","N/A"` + "\r\n")
	}
	for in, want := range map[string]windows.Errno{
		"-2147020345": windows.ERROR_SYSTEM_INTEGRITY_POLICY_VIOLATION, // 0x800711C7, as Smart App Control leaves it
		"0x800711C7":  windows.ERROR_SYSTEM_INTEGRITY_POLICY_VIOLATION,
		"-2147023636": windows.ERROR_ACCESS_DISABLED_BY_POLICY,
		"-2147024671": windows.ERROR_VIRUS_INFECTED,
		"0":           0,
		"1":           0, // vmit's own exit code, not a Windows error
		"225":         0,
		"267009":      0, // still running
		"":            0,
	} {
		if got := lastResult(row(in)); got != want {
			t.Errorf("%q: got %d, want %d", in, got, want)
		}
	}
	if got := lastResult([]byte("ERROR: no such task\r\n")); got != 0 {
		t.Errorf("not a table: got %d", got)
	}
}
