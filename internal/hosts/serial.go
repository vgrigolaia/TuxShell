package hosts

import (
	"fmt"
	"regexp"
	"strings"
)

// ProtocolSerial is a device's console on a serial port of this computer: a switch, a router, a board.
const ProtocolSerial = "serial"

// Serial holds a serial console's options. The zero value (SSH and RDP hosts) isn't written to JSON, so what those
// sync stays the same as before.
type Serial struct {
	// Port is a device ("/dev/ttyUSB0", "COM3"), or "" for the USB adapter that is plugged in. Port names differ
	// between computers, so "" is what also works after a sync.
	Port     string `json:"port"`
	Baud     int    `json:"baud"`
	DataBits int    `json:"dataBits"`
	// Parity is "none", "odd" or "even".
	Parity   string `json:"parity"`
	StopBits int    `json:"stopBits"`
	// LineDelay is the pause after each pasted line, in milliseconds: many devices lose text that arrives while they
	// work on the line before. 0 is none.
	LineDelay int `json:"lineDelay,omitempty"`
}

// DefaultSerial is what most network devices use: 9600 8N1.
func DefaultSerial() Serial {
	return Serial{Baud: 9600, DataBits: 8, Parity: "none", StopBits: 1, LineDelay: 50}
}

var serialPortRe = regexp.MustCompile(`^(?:/dev/[A-Za-z0-9._:+-]+(?:/[A-Za-z0-9._:+-]+)*|COM[0-9]{1,3})$`)

func (s *Serial) normalize() {
	d := DefaultSerial()
	s.Port = strings.TrimSpace(s.Port)
	if up := strings.ToUpper(s.Port); strings.HasPrefix(up, "COM") {
		s.Port = up
	}
	if *s == (Serial{Port: s.Port}) { // no options given
		s.LineDelay = d.LineDelay
	}
	if s.Baud == 0 {
		s.Baud = d.Baud
	}
	if s.DataBits == 0 {
		s.DataBits = d.DataBits
	}
	if s.StopBits == 0 {
		s.StopBits = d.StopBits
	}
	oneOf(&s.Parity, d.Parity, "none", "odd", "even")
}

func (s Serial) validate() error {
	invalid := func(field, msg string) error { return &ValidationError{Field: "serial." + field, Message: msg} }
	switch {
	case s.Port != "" && (!serialPortRe.MatchString(s.Port) || strings.Contains(s.Port, "..")):
		return invalid("port", "Use a port like /dev/ttyUSB0 or COM3")
	case s.Baud < 50 || s.Baud > 4_000_000:
		return invalid("baud", "Speed must be between 50 and 4000000")
	case s.DataBits != 7 && s.DataBits != 8:
		return invalid("dataBits", "Data bits must be 7 or 8")
	case s.StopBits != 1 && s.StopBits != 2:
		return invalid("stopBits", "Stop bits must be 1 or 2")
	case s.LineDelay < 0 || s.LineDelay > 5000:
		return invalid("lineDelay", "The pause must be between 0 and 5000 milliseconds")
	}
	return nil
}

// String is for display: "/dev/ttyUSB0 · 9600 8N1".
func (s Serial) String() string {
	port := s.Port
	if port == "" {
		port = "USB"
	}
	parity := "N"
	if s.Parity != "" {
		parity = strings.ToUpper(s.Parity[:1])
	}
	return fmt.Sprintf("%s · %d %d%s%d", port, s.Baud, s.DataBits, parity, s.StopBits)
}
