package transcript

import (
	"path/filepath"
	"regexp"
)

var rollout = regexp.MustCompile(`^rollout-.*-([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})\.jsonl$`)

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
	Item    struct {
		Type    string `json:"type"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"item"`
}

// a rollout contains the model input too. Only turn events belong on the page.
func (c codexEvent) event(at float64, off int64) (event, bool) {
	e := event{off: off, at: at}
	switch c.Type {
	case "task_started":
		e.starts = true
	case "task_complete":
		e.ended = true
		if c.Last != "" {
			e.claude, e.words = true, true
			e.parts = []part{{kind: partSaid, text: c.Last}}
		}
	case "turn_aborted":
		e.parts = []part{{kind: partCut}}
	case "error":
		msg := []rune(c.Message)
		e.parts = []part{{kind: partFailed, text: string(msg[:min(failureMax, len(msg))])}}
	case "item_completed":
		if c.Item.Type != "UserMessage" {
			return event{}, false
		}
		for _, block := range c.Item.Content {
			if block.Text != "" && block.Text != CodexSignal {
				e.typed = &Text{At: at, Text: block.Text}
				break
			}
		}
		return e, e.typed != nil
	default:
		return event{}, false
	}
	return e, true
}

// CodexSignal starts a turn without exposing a message on the command line.
const CodexSignal = "Read the pending task from the agterm-hub hook. If no message arrived, do nothing and say so."
