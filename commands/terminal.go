package commands

import (
	"app/services"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strings"
	"time"

	"go.laravel.com/console"
	"golang.org/x/term"
)

var TerminalSocket string

type message struct {
	Text                       string
	Ask, Hidden, Done, Success bool
}

type terminalWriter struct{ enc *json.Encoder }

func (w terminalWriter) Write(b []byte) (int, error) {
	return len(b), w.enc.Encode(message{Text: string(b)})
}

var ticketPattern = regexp.MustCompile("^[0-9a-f]{48}$")

// The socket accepts only an existing plan ticket. It cannot supply an executable,
// host, task name or script to the desktop process.
func ServeTerminal(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	ticket := make([]byte, 48)
	if _, err := io.ReadFull(conn, ticket); err != nil || !ticketPattern.Match(ticket) {
		return
	}
	conn.SetDeadline(time.Now().Add(20 * time.Minute))
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	out := terminalWriter{json.NewEncoder(conn)}
	input := json.NewDecoder(conn)
	prompt := func(text string, ask, hidden bool) ([]byte, error) {
		if err := out.enc.Encode(message{Text: text, Ask: ask, Hidden: hidden}); err != nil {
			return nil, err
		}
		if !ask {
			return nil, nil
		}
		var buf []byte
		err := input.Decode(&buf)
		return buf, err
	}
	task := AdminTask{ticket: string(ticket), prompt: prompt}
	err := task.Run(ctx, console.New(nil, out, out))
	result := message{Done: true, Success: err == nil, Text: "Completed. Refresh the server inventory.\n"}
	if err != nil {
		result.Text = "Task did not confirm success. Check Activity and verify the target before retrying.\n"
	}
	if errors.Is(err, services.ErrLocked) {
		result.Text = "Unlock sudo for this server in Harbor and prepare a new plan.\n"
	}
	_ = out.enc.Encode(result)
}

func OpenTerminal(path, ticket string) error {
	if !ticketPattern.MatchString(ticket) || !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("expected a reviewed plan in Terminal")
	}
	conn, err := net.DialTimeout("unix", path, 3*time.Second)
	if err != nil {
		return errors.New("reopen the desktop app and prepare a new plan")
	}
	defer conn.Close()
	if _, err = io.WriteString(conn, ticket); err != nil {
		return err
	}
	reader := bufio.NewReader(os.Stdin)
	in, out := json.NewDecoder(conn), json.NewEncoder(conn)
	for {
		var msg message
		if err := in.Decode(&msg); err != nil {
			return services.ErrSessionLost
		}
		fmt.Print(strings.Map(func(r rune) rune {
			if r < ' ' && r != '\n' && r != '\t' || r >= 127 && r < 160 {
				return -1
			}
			return r
		}, msg.Text))
		if msg.Done {
			if !msg.Success {
				return errors.New("task stopped")
			}
			return nil
		}
		if msg.Ask {
			var reply []byte
			if msg.Hidden {
				reply, err = term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Println()
			} else {
				var prefix bool
				reply, prefix, err = reader.ReadLine()
				if prefix {
					return errors.New("input too long")
				}
			}
			if err != nil || len(reply) > 4096 {
				return errors.New("input cancelled or too long")
			}
			err = out.Encode(reply)
			clear(reply)
			if err != nil {
				return err
			}
		}
	}
}
