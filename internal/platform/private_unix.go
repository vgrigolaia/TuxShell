//go:build !windows

package platform

import "errors"

// PrivateDir is only for Windows: elsewhere sockets go into the folder of ssh's shared connections.
func PrivateDir() (string, error) { return "", errors.ErrUnsupported }
