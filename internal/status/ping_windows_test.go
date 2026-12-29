package status

import "testing"

func TestParseWindowsPing(t *testing.T) {
	for out, want := range map[string]float64{
		"Reply from 10.0.0.1: bytes=32 time=12ms TTL=54":              12,
		"Reply from 10.0.0.1: bytes=32 time<1ms TTL=64":               1,
		"Antwort von 10.0.0.1: Bytes=32 Zeit=7ms TTL=54":              7,
		"R\x82ponse de 10.0.0.1 : octets=32 temps=30 ms TTL=54":       30,
		"10.0.0.1: \xe7\xa8=32 \xa2\xe0=9\xac\xe1 TTL=54":             9,
		"Reply from ::1: time<1ms":                                    1,
		"Reply from 192.168.1.1: Destination host unreachable.":       -1,
		"Request timed out.\r\nPackets: Sent = 1, Received = 0, Lost": -1,
	} {
		got, ok := parsePing(out)
		if ok != (want >= 0) || ok && got != want {
			t.Errorf("%q: got %v %v, want %v", out, got, ok, want)
		}
	}
}
