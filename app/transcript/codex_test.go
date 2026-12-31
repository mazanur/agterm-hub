package transcript

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReader_CodexTurns(t *testing.T) {
	const id = "00000000-1234-7000-8000-123456789abc"
	assert.Equal(t, id, CodexThread("/logs/rollout-date-"+id+".jsonl"))
	assert.Empty(t, CodexThread("/logs/"+id+".jsonl"))
	r := New(Labels{}, nil)
	path := t.TempDir() + "/rollout-date-" + id + ".jsonl"
	read := func(rows string) Turn {
		t.Helper()
		require.NoError(t, os.WriteFile(path, []byte(rows), 0o600))
		turn, err := r.Turn(path, Look{})
		require.NoError(t, err)
		return turn
	}
	const start = `{"type":"event_msg","timestamp":1,"payload":{"type":"task_started"}}
{"type":"event_msg","timestamp":2,"payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"text":"check the page"}]}}}
`
	assert.Equal(t, Running, read(start).State)
	turn := read(start + `{"type":"event_msg","timestamp":3,"payload":{"type":"task_complete","last_agent_message":"fixed"}}` + "\n")
	assert.Equal(t, Ended, turn.State)
	assert.Equal(t, "fixed", turn.Reply)
	assert.Equal(t, "fixed", turn.Said)
	assert.Equal(t, "check the page", turn.LastTyped().Text)
	assert.Equal(t, Stopped, read(start+`{"type":"event_msg","timestamp":4,"payload":{"type":"turn_aborted"}}`+"\n").State)
}
