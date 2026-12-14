package services

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

type Event struct {
	At     time.Time `json:"at"`
	Stage  string    `json:"stage"`
	Status string    `json:"status"`
}
type Task struct {
	Background  bool `json:"background,omitempty"`
	record      int64
	pending     chan struct{}
	interrupt   context.CancelFunc
	Cancellable bool       `json:"cancellable,omitempty"`
	Next        string     `json:"nextAction,omitempty"`
	ID          string     `json:"id"`
	Server      int64      `json:"serverId"`
	Operation   int64      `json:"operationId"`
	Actor       string     `json:"actor"`
	Title       string     `json:"title"`
	Started     time.Time  `json:"started"`
	Finished    *time.Time `json:"finished,omitempty"`
	Events      []Event    `json:"events"`
}
type taskKey struct{}

var serverWork sync.Map

func ReserveServer(id int64) (release func(), ok bool) {
	if _, busy := serverWork.LoadOrStore(id, true); busy {
		return nil, false
	}
	return func() { serverWork.Delete(id) }, true
}

var feed struct {
	sync.Mutex
	tasks []*Task
	host  context.Context
}

// Keep only human-readable milestones. Never pass command output, arguments or prompt bodies.
func Begin(ctx context.Context, server, op int64, actor, title string) context.Context {
	return begin(ctx, server, op, actor, title, false)
}
func BeginScan(ctx context.Context, server, op int64, title string) context.Context {
	return begin(ctx, server, op, "Harbor", title, true)
}
func begin(ctx context.Context, server, op int64, actor, title string, background bool) context.Context {
	if prior, _ := ctx.Value(taskKey{}).(*Task); prior != nil && prior.Server == server && op == 0 {
		Stage(ctx, title)
		return ctx
	}
	feed.Lock()
	defer feed.Unlock()
	if op != 0 {
		for _, t := range feed.tasks {
			if t.Operation == op && t.Server == server && t.Finished == nil {
				return context.WithValue(ctx, taskKey{}, t)
			}
		}
	}
	now := time.Now()
	t := &Task{Background: background, ID: rand.Text(), Server: server, Operation: op, Actor: actor, Title: title, Started: now, Events: []Event{{now, "Queued", "queued"}}}
	feed.tasks = append(feed.tasks, t)
	saveTask(t)
	for len(feed.tasks) > 60 {
		i := slices.IndexFunc(feed.tasks, func(x *Task) bool { return x.Finished != nil })
		if i < 0 {
			break
		}
		feed.tasks = slices.Delete(feed.tasks, i, i+1)
	}
	return context.WithValue(ctx, taskKey{}, t)
}
func ActivityID(ctx context.Context) string {
	if t, _ := ctx.Value(taskKey{}).(*Task); t != nil {
		return t.ID
	}
	return ""
}

func Stage(ctx context.Context, label string) {
	status := "running"
	if strings.HasPrefix(label, "Verify") || strings.HasPrefix(label, "Testing restore") || strings.HasPrefix(label, "Checking HTTPS") {
		status = "verifying"
	}
	Milestone(ctx, status, label)
}
func Milestone(ctx context.Context, status, label string) {
	milestone(ctx, status, label, "")
}
func Blocked(ctx context.Context, label, next string) {
	milestone(ctx, "blocked", label, next)
}
func milestone(ctx context.Context, status, label, next string) {
	t, _ := ctx.Value(taskKey{}).(*Task)
	if t == nil {
		return
	}
	feed.Lock()
	defer feed.Unlock()
	if status == "done" && slices.ContainsFunc(t.Events, func(e Event) bool { return e.Status == "done" && e.Stage == label }) {
		return
	}
	last := t.Events[len(t.Events)-1]
	if t.Finished != nil || last.Stage == label && last.Status == status {
		return
	}
	now := time.Now()
	t.Events = append(t.Events, Event{now, label, status})
	if len(t.Events) > 100 {
		t.Events = slices.Clone(t.Events[1:])
	}
	switch status {
	case "blocked", "success", "failed", "warning", "unknown", "cancelled":
		t.Finished = &now
		t.Next = next
		if status == "failed" || status == "unknown" {
			t.Next = t.recovery()
		}
		if t.Operation == 0 && status == "failed" && now.Sub(t.Started) > 5*time.Second {
			Notify(t.Title + " · " + status)
		}
	}
	saveTask(t)
}
func Finish(ctx context.Context, err error) {
	if err != nil {
		Milestone(ctx, "failed", "Stopped · review the request and Activity before retrying")
		return
	}
	Milestone(ctx, "success", "Completed")
}
func Tasks(server, op int64, active bool) []Task {
	feed.Lock()
	defer feed.Unlock()
	out := []Task{}
	for _, t := range slices.Backward(feed.tasks) {
		if server != 0 && server != t.Server || op != 0 && op != t.Operation || active && t.Finished != nil {
			continue
		}
		x := *t
		x.Events = slices.Clone(t.Events)
		out = append(out, x)
	}
	return out
}
func Transfer(ctx context.Context, n int64) {
	Stage(ctx, fmt.Sprintf("Encrypting backup on this Mac · %d MiB received", n>>20))
}

func (t Task) recovery() string {
	title := strings.ToLower(t.Title)
	if t.Background {
		return "Check server access and refresh inventory."
	}
	if strings.Contains(title, "ssh command") {
		return "Check the recorded exit status and remote state. Do not repeat an uncertain command."
	}
	switch {
	case strings.Contains(title, "backup") || strings.Contains(title, "back up") || strings.Contains(title, "restore"):
		return "Check the snapshot and recovery key, then test the restore on this Mac."
	case strings.Contains(title, "server setup"):
		return "Verify SSH access and the last completed step in Software before reviewing recovery."
	case strings.Contains(title, "provision") || strings.Contains(title, "setup"):
		return "Inspect completed steps before resuming the saved website setup."
	case strings.Contains(title, "deploy") || strings.Contains(title, "rollback"):
		return "Verify the live revision and website health before retrying or rolling back."
	}
	return "Refresh the server and verify the last completed step before retrying."
}

// The same lock decides whether cancellation or the handoff to execution wins.
func AwaitStart(ctx context.Context, wait time.Duration) bool {
	t := ctx.Value(taskKey{}).(*Task)
	feed.Lock()
	ch := make(chan struct{})
	t.pending = ch
	t.Cancellable = true
	saveTask(t)
	feed.Unlock()
	select {
	case <-ctx.Done():
	case <-time.After(wait):
	case <-ch:
	}
	feed.Lock()
	start := t.Cancellable && ctx.Err() == nil
	t.pending = nil
	t.Cancellable = false
	feed.Unlock()
	if !start {
		Milestone(ctx, "cancelled", "Cancelled before execution")
	} else {
		Stage(ctx, "Checking requirements")
	}
	return start
}

// Interrupting the local SSH client cannot establish a remote rollback.
func InterruptibleCommand(ctx context.Context, cancel context.CancelFunc) func() {
	t := ctx.Value(taskKey{}).(*Task)
	feed.Lock()
	t.interrupt = cancel
	t.Cancellable = true
	saveTask(t)
	feed.Unlock()
	return func() { feed.Lock(); defer feed.Unlock(); t.interrupt = nil; t.Cancellable = false }
}
func CancelQueued(id string) bool {
	feed.Lock()
	defer feed.Unlock()
	for _, t := range feed.tasks {
		if t.ID == id && t.Cancellable && t.Finished == nil && t.interrupt != nil {
			t.Cancellable = false
			t.interrupt()
			return true
		}
		if t.ID == id && t.Cancellable && t.Finished == nil && t.pending != nil {
			t.Cancellable = false
			close(t.pending)
			return true
		}
	}
	return false
}

// Associate the queued request with its durable operation once it is allocated.
func LinkOperation(ctx context.Context, id int64) {
	if id <= 0 {
		return
	}
	t, _ := ctx.Value(taskKey{}).(*Task)
	feed.Lock()
	defer feed.Unlock()
	if t != nil && t.Finished == nil && t.Operation == 0 {
		t.Operation = id
		saveTask(t)
	}
}
