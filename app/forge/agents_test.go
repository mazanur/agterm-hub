package forge

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/umputun/agterm-hub/app/config"
	"github.com/umputun/agterm-hub/app/forge/mocks"
	"github.com/umputun/agterm-hub/app/forge/program"
)

func TestAgent_StartsWithNoToolsInAnEmptyFolder(t *testing.T) {
	for _, tc := range []struct {
		name, out string
		has       []string
		input     string
	}{
		{judgeClaude, `{"type":"result","result":"","structured_output":{"a":1}}`, []string{"-p", "--safe-mode", "--tools", "", "--json-schema", "{}", "--model", "small"}, `{"b":2}`},
		{judgeCodex, "{\"type\":\"thread.started\"}\n{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"{\\\"a\\\":1}\"}}\n",
			[]string{"exec", "--ephemeral", "read-only", "shell_tool", "apps", `web_search="disabled"`, "-m", "small", "the prompt"}, `{"b":2}`},
		{judgeAgy, "{\"event\":\"init\"}\n{\"event\":\"result\",\"result\":{\"structured_output\":{\"a\":1}}}\n",
			[]string{"--sandbox", "--settings", "--json-schema", "{}", "--model", "small"},
			"{\"event\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"the prompt\\n\\nThe input as JSON:\\n{\\\"b\\\":2}\"}}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ran program.Command
			run := &mocks.RunnerMock{RunFunc: func(_ context.Context, cmd program.Command) ([]byte, error) {
				ran = cmd
				files, err := os.ReadDir(cmd.Dir)
				require.NoError(t, err)
				if tc.name == judgeCodex {
					files = slices.DeleteFunc(files, func(one os.DirEntry) bool { return one.Name() == "schema.json" })
				}
				assert.Empty(t, files)
				return []byte(tc.out), nil
			}}
			a := agent{run: run, name: tc.name, command: config.Account{Line: "my-" + tc.name + " --first", Folder: "/srv/own"}, model: "small", prompt: "the prompt", schema: "{}"}
			said, err := a.ask(t.Context(), []byte(`{"b":2}`))
			require.NoError(t, err)
			assert.JSONEq(t, `{"a":1}`, string(said))
			assert.Equal(t, config.Account{Line: "my-" + tc.name + " --first", Folder: "/srv/own"}, ran.Model)
			for _, one := range tc.has {
				assert.Contains(t, ran.Args, one)
			}
			if tc.name == judgeAgy {
				assert.Contains(t, ran.Args, `{"permissions":{"deny":["command(*)","read_file(*)","write_file(*)","read_url(*)","execute_url(*)","download_url(*)","mcp(*)"]}}`)
			}
			assert.Equal(t, tc.input, string(ran.Input))
			assert.NoDirExists(t, ran.Dir)
		})
	}
}

func TestAgent_WithoutAnAnswerItFailsAndQuotesNothing(t *testing.T) {
	for _, out := range []string{"", "Execution error", `{"result":"a secret"}`, `{"is_error":true,"structured_output":{"a":1}}`, `{"structured_output":null}`} {
		run := &mocks.RunnerMock{RunFunc: func(context.Context, program.Command) ([]byte, error) { return []byte(out), nil }}
		_, err := agent{run: run, name: judgeClaude, command: config.Account{Line: "claude"}}.ask(t.Context(), nil)
		require.Error(t, err, out)
		assert.NotContains(t, err.Error(), "secret")
	}
	_, err := agent{name: judgeAgy}.ask(t.Context(), nil)
	require.Error(t, err)
	assert.True(t, strings.HasSuffix(err.Error(), judgeAgy))
}
