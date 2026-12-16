//go:build !windows

package main

import (
	"fmt"
	"os"

	"github.com/npyrz/vm-it/internal/hub"
)

var show = hub.Window

func complain(err error) {
	fmt.Fprintln(os.Stderr, "vmit:", err)
	os.Exit(1)
}
