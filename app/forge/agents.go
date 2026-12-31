package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/umputun/agterm-hub/app/config"
	"github.com/umputun/agterm-hub/app/forge/program"
)

const agentLimit = 3 * time.Minute

// agent is a headless Claude, codex or Antigravity on the user's own account. It gets no tools and answers by a schema.
type agent struct {
	run     Runner
	name    string
	command config.Account
	model   string // "" for its default
	prompt  string
	schema  string
}

func (a agent) goesBy() string {
	return strings.Join([]string{a.name, a.model, a.prompt, a.schema}, "\x00")
}

func (a agent) ask(ctx context.Context, payload []byte) (json.RawMessage, error) {
	q := program.Question{Agent: a.name, Account: a.command, Model: a.model, Prompt: a.prompt, Schema: a.schema, Limit: agentLimit}
	out, err := q.Ask(ctx, a.run, payload)
	if err != nil {
		return nil, fmt.Errorf("ask the judge: %w", err)
	}
	return out, nil
}
