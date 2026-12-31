//go:build unix

package config

import "os"

// openLock opens what lockDir locks: the directory itself, which leaves no
// file behind.
func openLock(dir string) (*os.File, error) { return os.Open(dir) }
