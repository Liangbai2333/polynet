//go:build !darwin

package osnet

import "os"

// DeviceName returns this device's name.
func DeviceName() (string, error) { return os.Hostname() }
