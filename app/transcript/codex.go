package transcript

import (
	"path/filepath"
	"regexp"
	"strings"
)

const threadID = `[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}`

var (
	rollout    = regexp.MustCompile(`^rollout-.*-(` + threadID + `)\.jsonl$`)
	threadName = regexp.MustCompile(`^` + threadID + `$`)
)

// CodexThread is the id at the end of a Codex rollout name, empty for another log.
func CodexThread(path string) string {
	if m := rollout.FindStringSubmatch(filepath.Base(path)); m != nil {
		return m[1]
	}
	return ""
}

type codexEvent struct {
	Type    string `json:"type"`
	Last    string `json:"last_agent_message"`
	Message string `json:"message"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
	Role    string `json:"role"`
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	Item struct {
		Exit    *int     `json:"exit_code"`
		Output  string   `json:"aggregated_output"`
		Command []string `json:"command"`
		Type    string   `json:"type"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"item"`
}

// a rollout contains the model input too. Only turn events belong on the page.
func (c codexEvent) event(at float64, off int64, m marks) (event, bool) {
	e := event{off: off, at: at}
	switch c.Type {
	case "task_started":
		e.starts = true
	case "task_complete":
		if c.Error != nil {
			e.parts = []part{{kind: partFailed, text: failureLine(c.Error.Message)}}
			break
		}
		e.ended = true
		if c.Last != "" {
			e.claude, e.words = true, true
			e.parts = []part{{kind: partSaid, text: c.Last}}
		}
	case "turn_aborted":
		e.parts = []part{{kind: partCut}}
	case "error":
		e.parts = []part{{kind: partFailed, text: failureLine(c.Message)}}
	case "item_completed":
		if c.Item.Type == "CommandExecution" {
			e.work = m.reported != nil && m.reported.MatchString(strings.Join(c.Item.Command, " "))
			return e, e.work
		}
		if c.Item.Type != "UserMessage" {
			return event{}, false
		}
		for _, block := range c.Item.Content {
			if block.Text == CodexSignal {
				e.signal = true
				continue
			}
			if block.Text != "" {
				e.work = true
				e.typed = &Text{At: at, Text: block.Text}
				break
			}
		}
		return e, e.signal || e.typed != nil
	default:
		return event{}, false
	}
	return e, true
}

// CodexHookSeconds covers the reconnect and bind waits of the hook and its receipt.
const CodexHookSeconds = 45

// CodexSignal starts a turn without exposing a message on the command line.
const CodexSignal = "Read the pending task from the agterm-hub hook. If no message arrived, do nothing and say so."

// CodexMail marks work delivered by the hook, which the fixed prompt alone cannot prove.
const CodexMail = "agterm-hub task mail:"

// CodexNotice labels hook context made entirely of notes, including a tell.
const CodexNotice = "agterm-hub notices only:"

// the prompt hook adds a developer message after task_started, before the reply.
func (c codexEvent) context(at float64, off int64) (event, bool) {
	if c.Type == "message" && c.Role == "developer" {
		for _, block := range c.Content {
			if strings.HasPrefix(block.Text, CodexNotice+"\n") {
				return event{at: at, off: off, noted: true, onlyFor: true}, true
			}
			if strings.HasPrefix(block.Text, CodexMail+"\n") {
				return event{at: at, off: off, work: true}, true
			}
		}
	}
	return event{}, false
}

func (c *codexEvent) interrupted() bool {
	return c.Type == "turn_aborted" || c.Type == "error" || c.Type == "task_complete" && c.Error != nil
}
