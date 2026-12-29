// Package sshtest is an SSH server for tests: the system's real ssh logs in to it over loopback.
package sshtest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"os"
	"strconv"
	"testing"

	"golang.org/x/crypto/ssh"
)

// Handler runs a command and returns its exit code. Reading ch gives the command's input.
type Handler func(command string, ch io.ReadWriteCloser, stderr io.Writer) int

// forward connects a tunnel (ssh -L) to its target.
func forward(nc ssh.NewChannel) {
	var to struct {
		Host       string
		Port       uint32
		OriginHost string
		OriginPort uint32
	}
	_ = ssh.Unmarshal(nc.ExtraData(), &to)
	target, err := net.Dial("tcp", net.JoinHostPort(to.Host, strconv.Itoa(int(to.Port))))
	if err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	defer target.Close()
	ch, reqs, err := nc.Accept()
	if err != nil {
		return
	}
	defer func() { _ = ch.Close() }()
	go ssh.DiscardRequests(reqs)
	go func() { _, _ = io.Copy(target, ch); target.Close() }()
	_, _ = io.Copy(ch, target)
}

// Serve starts a server on 127.0.0.1 that takes one password, and returns its port.
func Serve(t *testing.T, password string, run Handler) (port string) {
	t.Helper()
	return start(t, &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, got []byte) (*ssh.Permissions, error) {
		if string(got) != password {
			return nil, os.ErrPermission
		}
		return nil, nil
	}}, run)
}

// ServeKeys is Serve for logins with one of keys instead of a password.
func ServeKeys(t *testing.T, run Handler, keys ...ssh.PublicKey) (port string) {
	t.Helper()
	return start(t, &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, got ssh.PublicKey) (*ssh.Permissions, error) {
		for _, k := range keys {
			if bytes.Equal(k.Marshal(), got.Marshal()) {
				return nil, nil
			}
		}
		return nil, os.ErrPermission
	}}, run)
}

func start(t *testing.T, conf *ssh.ServerConfig, run Handler) (port string) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	conf.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(c, conf, run)
		}
	}()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
}

func serve(c net.Conn, conf *ssh.ServerConfig, run Handler) {
	defer c.Close()
	_, chans, reqs, err := ssh.NewServerConn(c, conf)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() == "direct-tcpip" {
			go forward(nc)
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			return
		}
		go func() {
			for r := range creqs {
				_ = r.Reply(true, nil)
				if r.Type != "exec" {
					continue
				}
				var cmd struct{ Command string }
				_ = ssh.Unmarshal(r.Payload, &cmd)
				go func() {
					code := run(cmd.Command, ch, ch.Stderr())
					_, _ = ch.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, uint32(code)))
					_ = ch.Close()
				}()
			}
		}()
	}
}
