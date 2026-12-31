package hooks

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/umputun/agterm-hub/app/store"
	"github.com/umputun/agterm-hub/app/transcript"
)

const (
	codexPrompt = "codex"
	// leave time inside the CLI hook timeout for a reconnect, a bind and the receipt.
	reconnectTime = 5 * time.Second
	collectTime   = 2 * time.Second
	bindTime      = 30 * time.Second
)

const promptOption = "hooks.UserPromptSubmit="
const codexCommand = " hook codex"

// CodexHook is the session option for the shell-quoted program of the hub.
func CodexHook(program string) string {
	return promptOption + `[{hooks=[{type="command",timeout=` + strconv.Itoa(transcript.CodexHookSeconds) + `,additionalContextLimit=16000,command=` + strconv.Quote(program+codexCommand) + `}]}]`
}

// HasCodexHook distinguishes a task from a fresh Codex started in the same pane.
func HasCodexHook(args []string) bool {
	previous := ""
	for _, arg := range args {
		if previous == "-c" && strings.HasPrefix(arg, promptOption) && strings.Contains(arg, codexCommand+`"`) {
			return true
		}
		previous = arg
	}
	return false
}

func (in payload) codexPrompt() bool {
	return in.Event == "UserPromptSubmit" && in.Agent == "" &&
		in.Conversation != "" && transcript.CodexThread(in.Log) == in.Conversation
}

// codex waits for the board to bind the new pane before handing over the first message.
// Only the prompt hook can acknowledge delivery. A successful queue command cannot.
func (b *Broker) codex(ctx context.Context, e Event, prompt string) (Reply, func(bool)) {
	if prompt != transcript.CodexSignal {
		return Reply{}, nil
	}
	limit := bindTime
	b.mu.Lock()
	if p := b.panes[e.PaneID]; p != nil && p.Queued != 0 {
		limit = collectTime
	}
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	reply, settle := b.wait(ctx, e)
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

// queue checks the record again under the same guard as offer. The round may
// have read the message before the hook committed it.
func (b *Broker) queue(p *pane, by store.Caller) {
	select {
	case p.hands <- struct{}{}:
	default:
		return
	}
	defer b.free(p)
	ctx, cancel := context.WithTimeout(context.Background(), commitTime)
	defer cancel()
	mail, err := b.Store.Claim(ctx, store.Address{Session: by.Session, Pane: by.Pane, Conversation: by.Conversation})
	if err != nil {
		warn("check the mail of Codex", err)
		return
	}
	defer mail.Release()
	if len(mail.Letters) == 0 {
		return
	}
	b.mu.Lock()
	if b.panes[by.Pane] != p || p.Session != by.Session || p.Conversation != by.Conversation || p.waiter != nil || p.Queued != 0 {
		b.mu.Unlock()
		return
	}
	if id := mail.Letters[0].ID; id != p.WakeID {
		p.WakeID, p.Attempts = id, 0
	}
	p.Queued = b.now()
	p.Attempts++
	b.mu.Unlock()
	b.save()
	go b.signal(by)
}

// restoreWakes checks the gap between committing delivery and saving the pane.
func (b *Broker) restoreWakes() {
	ctx, cancel := context.WithTimeout(context.Background(), commitTime)
	defer cancel()
	for _, p := range b.panes {
		if p.WakeID == "" {
			continue
		}
		pending, err := b.Store.Pending(ctx, p.WakeID)
		if err != nil {
			warn("check a saved Codex wake", err)
			continue
		}
		if !pending {
			p.Queued, p.Attempts, p.WakeID = 0, 0, ""
		}
	}
}
