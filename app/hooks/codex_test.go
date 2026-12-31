package hooks

import (
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/umputun/agterm-hub/app/store"
	"github.com/umputun/agterm-hub/app/transcript"
)

const thread = "00000000-1234-7000-8000-123456789abc"

func TestBroker_CodexTakesWorkOnlyOnItsOwnPrompt(t *testing.T) {
	e := newEnv(t)
	signals := make(chan string, 3)
	e.Signal = func(by store.Caller) error { signals <- by.Conversation; return nil }
	data := fields{"hook_event_name": "UserPromptSubmit", "session_id": thread, "transcript_path": "/logs/rollout-date-" + thread + ".jsonl", "prompt": transcript.CodexSignal}
	ev := event(codexPrompt, 0, data)
	l := e.open(ev)
	defer l.Close()
	e.listens(true)
	e.postTo(thread, "first task")
	reply := l.reply()
	assert.Contains(t, reply.Stdout, "first task")
	assert.Contains(t, reply.Stdout, "UserPromptSubmit")
	assert.Empty(t, reply.Stderr)
	assert.Empty(t, e.after)
	l.got()
	assert.Equal(t, "first task", (<-e.after).Text)
	e.postTo(thread, "follow up")
	e.Deliver("P1", false)
	select {
	case id := <-signals:
		assert.Equal(t, thread, id)
	case <-time.After(5 * time.Second):
		t.Fatal("no signal")
	}
	assert.Empty(t, e.after)
	assert.Empty(t, signals)
	assert.Contains(t, e.tell(ev).Stdout, "follow up")
	assert.Equal(t, "follow up", (<-e.after).Text)
}

func TestBroker_AnUnrelatedTurnCannotTakeOverACodexTask(t *testing.T) {
	e := newEnv(t)
	for _, changed := range []fields{{"agent_id": "child"}, {"transcript_path": nil}, {"session_id": "other"}, {"prompt": "some text"}, {"hook_event_name": "Stop"}} {
		in := fields{"hook_event_name": "UserPromptSubmit", "session_id": thread, "transcript_path": "/logs/rollout-date-" + thread + ".jsonl", "prompt": transcript.CodexSignal}
		maps.Copy(in, changed)
		assert.Empty(t, e.tell(event(codexPrompt, 0, in)))
		assert.Empty(t, e.Log("P1"))
	}
}

func TestBroker_CodexRetriesOnlyAnIdleThreadAndStops(t *testing.T) {
	e := newEnv(t)
	signals := make(chan string, 3)
	e.Signal = func(by store.Caller) error { signals <- by.Conversation; return nil }
	now := store.Now()
	e.Now = func() float64 { return now }
	ev := event(codexPrompt, now, fields{"hook_event_name": "UserPromptSubmit", "session_id": thread, "transcript_path": "/logs/rollout-date-" + thread + ".jsonl", "prompt": transcript.CodexSignal})
	l := e.open(ev)
	defer l.Close()
	e.listens(true)
	e.postTo(thread, "first")
	l.reply()
	l.got()
	e.postTo(thread, "next")
	assert.Equal(t, thread, <-signals)
	now += 3600
	assert.True(t, e.Takes("P1", transcript.Turn{State: transcript.Running}))
	e.Deliver("P1", false)
	assert.Empty(t, signals)
	idle := transcript.Turn{State: transcript.Ended, Ended: now}
	assert.True(t, e.Takes("P1", idle))
	e.Deliver("P1", false)
	assert.Empty(t, signals)
	now += 31
	assert.True(t, e.Takes("P1", idle))
	e.Deliver("P1", false)
	assert.Equal(t, thread, <-signals)
	now += 31
	assert.False(t, e.Takes("P1", idle))
}
