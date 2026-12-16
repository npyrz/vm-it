package main

import "github.com/npyrz/vm-it/internal/config"

// On Windows vmit runs as the same account that installs it, so there's only
// ever one settings folder to think about.
func serviceData() (string, bool)          { return "", false }
func installData(_ string) (string, error) { return config.DefaultDir(), nil }
func handOver(_, _ string) error           { return nil }
