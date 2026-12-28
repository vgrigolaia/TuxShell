package askpass

import (
	"errors"
	"net"
)

// supported is false for now: the caller of a named pipe has to be checked as the Unix socket's is. ssh asks for
// passwords in the terminal meanwhile.
const supported = false

func gone(int) bool { return false }

func peer(*net.UnixConn) (int, bool) { return 0, false }

func parentPID(int) int { return 0 }

func noEcho(int) (func(), error) { return nil, errors.ErrUnsupported }
