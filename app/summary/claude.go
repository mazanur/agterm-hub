package summary

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/umputun/agterm-hub/app/forge/program"
)

const callTime = 20 * time.Second

// errOff is a call that was not made, since the user turned these texts off meanwhile.
var errOff = errors.New("turned off")

//go:generate moq -out mocks/runner.go -pkg mocks -skip-ensure -fmt goimports . Runner
//go:generate moq -out mocks/texts.go -pkg mocks -skip-ensure -fmt goimports . Texts

// Runner runs a headless agent to its end and gives what it wrote to stdout. A program.Exec is one.
type Runner interface {
	Run(ctx context.Context, cmd program.Command) ([]byte, error)
}

// writer is a headless agent that answers one prompt about a payload.
type writer struct {
	runner Runner
	texts  Texts
}

// ask has the agent answer the prompt of that name about an input, in one line of at most size runes.
func (c writer) ask(ctx context.Context, s Settings, name string, input any, size int) (string, error) {
	if !s.On {
		return "", errOff
	}
	if s.Account.Line == "" {
		return "", errors.New("no command for the summary agent is set")
	}
	prompt, err := c.texts.Text(name)
	if err != nil {
		return "", fmt.Errorf("read the prompt: %w", err)
	}
	if prompt = strings.TrimSpace(prompt); prompt == "" {
		return "", errors.New("the prompt is empty")
	}
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	enc.SetEscapeHTML(false)
	if err = enc.Encode(input); err != nil {
		return "", fmt.Errorf("encode the input: %w", err)
	}
	reply, err := c.answer(ctx, s, prompt, data.Bytes())
	if err != nil {
		return "", err
	}
	return cutTo(strings.Join(strings.Fields(strings.ReplaceAll(reply, "`", "")), " "), size), nil
}

// keep the existing plain-text prompt for Claude. The other agents return a single
// field through the same isolated commands as the judges, with their own default model.
func (c writer) answer(ctx context.Context, s Settings, prompt string, data []byte) (string, error) {
	if s.Agent == "claude" {
		out, err := c.runner.Run(ctx, program.Command{Model: s.Account, Args: headless(prompt, s.Model), Input: data, Limit: callTime})
		if err != nil {
			return "", fmt.Errorf("run claude: %w", err)
		}
		return replyIn(out)
	}
	const schema = `{"type":"object","properties":{"summary":{"type":"string"}},"required":["summary"],"additionalProperties":false}`
	q := program.Question{Agent: s.Agent, Account: s.Account, Limit: callTime, Schema: schema,
		Prompt: prompt + "\n\nPut that text in the summary field of the JSON response."}
	out, err := q.Ask(ctx, c.runner, data)
	if err != nil {
		return "", fmt.Errorf("ask for a summary: %w", err)
	}
	var reply struct {
		Summary string `json:"summary"`
	}
	if json.Unmarshal(out, &reply) != nil || strings.TrimSpace(reply.Summary) == "" {
		return "", errors.New("the agent gave no summary")
	}
	return reply.Summary, nil
}

// headless is the arguments that have Claude answer one prompt about the text on stdin.
func headless(prompt, model string) []string {
	// safe mode drops hooks, plugins, MCP and CLAUDE.md. Others can have written the text, so there are no tools either
	args := []string{"-p", "--safe-mode", "--effort", "low", "--tools", "", "--no-session-persistence",
		"--system-prompt", prompt, "--output-format", "json"}
	if model != "" {
		args = append(args, "--model", model)
	}
	return args
}

func replyIn(out []byte) (string, error) {
	var reply struct {
		IsError bool    `json:"is_error"`
		Result  *string `json:"result"`
	}
	if err := json.Unmarshal(out, &reply); err != nil {
		return "", fmt.Errorf("read the reply of claude: %w", err)
	}
	if reply.IsError {
		return "", errors.New("claude reported an error")
	}
	if reply.Result == nil {
		return "", errors.New("the reply of claude has no text")
	}
	return *reply.Result, nil
}

// cutTo shortens a text to a number of runes, at the end of a word where it has one.
func cutTo(text string, size int) string {
	if utf8.RuneCountInString(text) <= size {
		return text
	}
	res := head(text, size)
	if i := strings.LastIndexFunc(res, unicode.IsSpace); i >= 0 {
		res = strings.TrimRightFunc(res[:i], unicode.IsSpace)
	}
	return res + "\u2026"
}
