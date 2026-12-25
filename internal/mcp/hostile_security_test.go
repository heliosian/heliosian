package mcp

import (
	"context"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAQueryOfOnlyBracketsIsRefused(t *testing.T) {
	f := setup(t)
	session := f.connect(t, f.token(t))
	text, failed := callTool(t, session, "helios_query", map[string]any{"query": strings.Repeat("(", 200_000)})
	if !failed || !strings.Contains(text, "brackets inside each other") {
		t.Errorf("answers %v %.200s", failed, text)
	}
	text, failed = callTool(t, session, "helios_query", map[string]any{"query": strings.Repeat("(", 4_190_000)})
	if !failed || !strings.Contains(text, "past the 262144 a tool reads") {
		t.Errorf("a query of 4 MB answers %v %.200s", failed, text)
	}
	if text, failed := callTool(t, session, "helios_whoami", nil); failed {
		t.Errorf("the next call answers %s", text)
	}
}

func TestACallThatPanicsFailsAlone(t *testing.T) {
	broken := answered(func(context.Context, string, sdk.Request) (sdk.Result, error) { panic("broken call") })
	if out, err := broken(t.Context(), "tools/call", nil); out != nil || err == nil {
		t.Errorf("answers %v %v", out, err)
	}
}
