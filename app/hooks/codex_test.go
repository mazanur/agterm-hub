package hooks

import (
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
	e.listens(false)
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
	for _, changed := range []fields{{"agent_id": "child"}, {"transcript_path": nil}, {"session_id": "other"}, {"hook_event_name": "Stop"}} {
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
	e.listens(false)
	e.postTo(thread, "next")
	assertSignal(t, signals)
	steer := event(codexPrompt, now, fields{"hook_event_name": "UserPromptSubmit", "session_id": thread, "transcript_path": "/logs/rollout-date-" + thread + ".jsonl", "prompt": "continue"})
	assert.Empty(t, e.tell(steer))
	e.Deliver("P1", false)
	e.mu.Lock()
	assert.NotZero(t, e.panes["P1"].Queued)
	e.mu.Unlock()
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
	assertSignal(t, signals)
	now += 31
	assert.False(t, e.Takes("P1", idle))
	assert.True(t, e.Takes("P1", idle))
	e.postTo(thread, "another")
	assertSignal(t, signals)
	e.restart()
	e.Signal = func(by store.Caller) error { signals <- by.Conversation; return nil }
	e.Deliver("P1", false)
	assert.Empty(t, signals)
	assert.True(t, e.Takes("P1", transcript.Turn{Started: now + 1, State: transcript.Running}))
	e.mu.Lock()
	assert.NotZero(t, e.panes["P1"].Queued)
	e.mu.Unlock()
	assert.True(t, e.Takes("P1", transcript.Turn{Started: now + 1, Ended: now + 2, State: transcript.Ended}))
	e.mu.Lock()
	assert.Zero(t, e.panes["P1"].Queued)
	assert.Equal(t, 1, e.panes["P1"].Attempts)
	e.mu.Unlock()
}

func TestBroker_AnOrdinaryPromptMovesThePaneWithoutTakingMail(t *testing.T) {
	e := newEnv(t)
	for _, id := range []string{thread, "00000000-1234-7000-8000-abcdef123456"} {
		path := "/logs/rollout-date-" + id + ".jsonl"
		in := fields{"hook_event_name": "UserPromptSubmit", "session_id": id, "transcript_path": path, "prompt": "a private question"}
		assert.Empty(t, e.tell(event(codexPrompt, 0, in)))
		assert.Equal(t, path, e.Log("P1"))
	}
	assert.Less(t, bindTime+reconnectTime+handTime, time.Duration(transcript.CodexHookSeconds)*time.Second)
}

func assertSignal(t *testing.T, signals <-chan string) {
	t.Helper()
	select {
	case got := <-signals:
		assert.Equal(t, thread, got)
	case <-time.After(5 * time.Second):
		t.Fatal("no signal")
	}
}

func TestBroker_CodexCollectsANoteOnlyOnce(t *testing.T) {
	e := newEnv(t)
	e.Signal = func(store.Caller) error { return nil }
	ev := event(codexPrompt, 0, fields{"hook_event_name": "UserPromptSubmit", "session_id": thread, "transcript_path": "/logs/rollout-date-" + thread + ".jsonl", "prompt": transcript.CodexSignal})
	l := e.open(ev)
	defer l.Close()
	e.listens(true)
	_, err := e.record.Post(t.Context(), store.Message{Kind: store.MailTell, Text: "the note", Session: "S1", Pane: "P1", Conversation: thread, Out: true})
	require.NoError(t, err)
	e.Deliver("P1", false)
	assert.Contains(t, l.reply().Stdout, transcript.CodexNotice)
	e.Deliver("P1", false)
	l.got()
	e.Deliver("P1", false)
	e.mu.Lock()
	assert.Zero(t, e.panes["P1"].Queued)
	e.mu.Unlock()
}

func TestBroker_AnEmptyTurnDoesNotAcknowledgeAMessage(t *testing.T) {
	e := newEnv(t)
	now := store.Now()
	e.Now = func() float64 { return now }
	signals := make(chan string, 3)
	e.Signal = func(by store.Caller) error { signals <- by.Conversation; return nil }
	e.tell(event(codexPrompt, now, fields{"hook_event_name": "UserPromptSubmit", "session_id": thread, "transcript_path": "rollout-date-" + thread + ".jsonl", "prompt": "hello"}))
	assert.False(t, e.Listens("P1"))
	e.postTo(thread, "waiting")
	for attempt := 1; attempt <= 2; attempt++ {
		assertSignal(t, signals)
		now += 32
		turn := transcript.Turn{State: transcript.Ended, Started: now - 31, Ended: now - 29}
		assert.Equal(t, attempt == 1, e.Takes("P1", turn))
		if attempt == 1 {
			e.Deliver("P1", false)
		}
	}
}

func TestBroker_CodexLaunchAndListenerAreSeparate(t *testing.T) {
	e := newEnv(t)
	ev := func(id, text string) Event {
		return event(codexPrompt, 0, fields{"hook_event_name": "UserPromptSubmit", "session_id": id, "transcript_path": "rollout-date-" + id + ".jsonl", "prompt": text})
	}
	l := e.open(ev(thread, transcript.CodexSignal))
	defer l.Close()
	e.listens(true)
	require.True(t, e.CodexStarted("P1", thread))
	const other = "00000000-1234-7000-8000-000000000002"
	e.tell(ev(other, "ordinary question"))
	assert.Equal(t, other, transcript.CodexThread(e.Log("P1")))
	assert.False(t, e.Listens("P1"))
	assert.False(t, e.CodexStarted("P1", thread))
	assert.False(t, e.CodexStarted("P1", other))
}

func TestBroker_CodexCanBindAfterRestartButHasNoLiveWaiter(t *testing.T) {
	e := newEnv(t)
	ev := event(codexPrompt, 0, fields{"hook_event_name": "UserPromptSubmit", "session_id": thread, "transcript_path": "rollout-date-" + thread + ".jsonl", "prompt": transcript.CodexSignal})
	l := e.open(ev)
	e.listens(true)
	require.NoError(t, l.Close())
	e.listens(false)
	e.restart()
	assert.True(t, e.CodexStarted("P1", thread))
	assert.False(t, e.Listens("P1"))
}
