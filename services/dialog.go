package services

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

func Notify(title string) {
	if os.Getenv("HARBOR_DESKTOP") == "1" {
		b, _ := json.Marshal(title)
		fmt.Println("HARBOR_NOTICE " + string(b))
	}
}

var questions sync.Map

func Reply(key string, answer []byte) {
	if ch, ok := questions.LoadAndDelete(key); ok {
		ch.(chan []byte) <- answer
		return
	}
	clear(answer)
}

// Dialog uses only the native parent pipe. Web and MCP clients cannot answer.
func Dialog(ctx context.Context, title, body, kind string) ([]byte, error) {
	if os.Getenv("HARBOR_DESKTOP") != "1" {
		return nil, ErrLocked
	}
	if kind == "siteSecret" {
		Stage(ctx, "Preparing private credentials in Keychain")
	} else if kind == "credential" || kind == "bootstrapVerified" {
		Stage(ctx, "Connecting with saved administrator access")
	} else if kind == "secret" {
		Milestone(ctx, "authentication", "Waiting for secure input on this Mac")
	} else {
		Milestone(ctx, "waiting", "Waiting for your response in Harbor")
		if kind == "approve" {
			Notify("Review the pending request in Harbor")
		}
	}
	defer Stage(ctx, "Checking your response")
	key := rand.Text()
	ch := make(chan []byte, 1)
	questions.Store(key, ch)
	defer questions.Delete(key)
	msg, _ := json.Marshal(map[string]string{"key": key, "title": title, "body": body, "kind": kind})
	fmt.Println("HARBOR_DIALOG " + string(msg))
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(4 * time.Minute):
		return nil, errors.New("review expired")
	case reply := <-ch:
		if len(reply) == 0 {
			if kind == "siteSecret" {
				return nil, errors.New("Site credential unavailable. Check Keychain access on this Mac.")
			}
			if kind == "credential" {
				return nil, ErrLocked
			}
			Milestone(ctx, "cancelled", "Review cancelled · check completed steps before retrying")
			return nil, errors.New("review cancelled")
		}
		return reply, nil
	}
}
