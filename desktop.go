package main

import (
	"app/commands"
	"app/models"
	"app/services"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"

	"go.laravel.com/model"
)

// Read the initial trust frames before startup queues the first server scans.
func initialTrust(ctx context.Context, reader io.Reader, count int) error {
	for range count {
		var header [12]byte
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			return err
		}
		if int64(binary.BigEndian.Uint64(header[:8])) != -1 || binary.BigEndian.Uint32(header[8:]) != 65 || !readTrust(ctx, reader) {
			return fmt.Errorf("invalid initial trust frame")
		}
	}
	return nil
}

func readTrust(ctx context.Context, reader io.Reader) bool {
	var frame [65]byte
	if _, err := io.ReadFull(reader, frame[:]); err != nil || frame[0] > 2 {
		return false
	}
	if _, err := hex.DecodeString(string(frame[1:])); err != nil {
		return false
	}
	services.From(ctx).Administrator.SetTrust(ctx, string(frame[1:]), map[byte]string{1: "trusted", 2: "paused"}[frame[0]])
	return true
}

// The first 32 bytes of the parent pipe authenticate WKWebView. Remaining
// frames are native-only, never decoded from an HTTP request.
func nativeInput(ctx context.Context, reader io.Reader, cancel context.CancelFunc) {
	defer cancel()
	session := services.From(ctx).Administrator
	defer session.Lock()
	for {
		var header [12]byte
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			return
		}
		id := int64(binary.BigEndian.Uint64(header[:8]))
		n := binary.BigEndian.Uint32(header[8:])
		if id == -1 && n == 65 {
			if !readTrust(ctx, reader) {
				return
			}
			continue
		}
		if id == 0 && n > 0 && n <= 4096 {
			data := make([]byte, n)
			if _, err := io.ReadFull(reader, data); err != nil {
				return
			}
			key, reply, ok := bytes.Cut(data, []byte{0})
			if !ok {
				return
			}
			services.Reply(string(key), reply)
			continue
		}
		if id == 0 && n == 0 {
			session.Lock()
			continue
		}
		if id < 1 || n == 0 || n > 1024 {
			return
		}
		var scope [64]byte
		if _, err := io.ReadFull(reader, scope[:]); err != nil {
			return
		}
		var attempt [16]byte
		if _, err := io.ReadFull(reader, attempt[:]); err != nil {
			return
		}
		receipt := hex.EncodeToString(attempt[:])
		secret := make([]byte, n)
		if _, err := io.ReadFull(reader, secret); err != nil {
			clear(secret)
			return
		}
		s, err := model.Find[models.Server](ctx, id)
		if err != nil || services.SessionScope(s) != string(scope[:]) {
			clear(secret)
			fmt.Fprintln(os.Stdout, "HARBOR_LOCKED "+receipt)
			continue
		}
		if session.Unlock(ctx, s, secret) == nil {
			fmt.Fprintln(os.Stdout, "HARBOR_UNLOCKED "+receipt)
		} else {
			fmt.Fprintln(os.Stdout, "HARBOR_LOCKED "+receipt)
		}
	}
}

func desktopListener(ctx context.Context) (func(), error) {
	dir, err := os.MkdirTemp("/tmp", "harbor-terminal-")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "review.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		os.Remove(dir)
		return nil, err
	}
	commands.TerminalSocket = path
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go commands.ServeTerminal(ctx, conn)
		}
	}()
	return func() { listener.Close(); os.Remove(dir); services.From(ctx).Administrator.Lock() }, nil
}
