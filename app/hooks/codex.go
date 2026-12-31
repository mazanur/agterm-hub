package hooks

import (
	"context"
	"time"

	"github.com/umputun/agterm-hub/app/store"
	"github.com/umputun/agterm-hub/app/transcript"
)

const codexPrompt = "codex"

func (in payload) signal() bool {
	return in.Event == "UserPromptSubmit" && in.Prompt == transcript.CodexSignal && in.Agent == "" &&
		in.Conversation != "" && transcript.CodexThread(in.Log) == in.Conversation
}

// codex waits for the board to bind the new pane before handing over the first message.
// Only the prompt hook can acknowledge delivery. A successful queue command cannot.
func (b *Broker) codex(ctx context.Context, e Event) (Reply, func(bool)) {
	limit := 30 * time.Second
	b.mu.Lock()
	if p := b.panes[e.PaneID]; p != nil && p.queued != 0 {
		limit = 2 * time.Second
	}
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	reply, settle := b.wait(ctx, e)
	b.mu.Lock()
	if p := b.panes[e.PaneID]; p != nil && p.Session == e.Session && p.Turned <= e.At {
		p.queued, p.attempts = 0, 0
	}
	b.mu.Unlock()
	if settle == nil {
		return Reply{}, nil
	}
	text, err := output("UserPromptSubmit", map[string]any{"additionalContext": reply.Stderr})
	if err != nil {
		settle(false)
		return Reply{}, nil
	}
	return Reply{Stdout: text}, settle
}

func (b *Broker) signal(by store.Caller) {
	if err := b.Signal(by); err != nil {
		warn("wake Codex", err)
	}
}
