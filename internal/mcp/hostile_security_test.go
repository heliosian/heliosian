package mcp

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"heliosian/internal/access"
	"heliosian/internal/db"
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

func TestACallOfTooManyValuesIsRefusedBeforeItIsUnpacked(t *testing.T) {
	f := setup(t)
	token := f.token(t)
	values := `"_meta":{"x":[` + strings.Repeat(`{"":0},`, 60_000) + `{}]}`
	call := func(extra string) (int, map[string]any) {
		return f.post(t, "/mcp", "application/json", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"helios_whoami","arguments":{}`+extra+`}}`, map[string]string{"Authorization": "Bearer " + token, "Accept": "application/json, text/event-stream"})
	}
	if status, _ := call("," + values); status != http.StatusBadRequest {
		t.Errorf("60000 values in a field no tool reads answer %d", status)
	}
	if status, _ := call(`,"_meta":{"x":"` + strings.Repeat("x", 4<<20) + `"}`); status != http.StatusRequestEntityTooLarge {
		t.Errorf("a call over 4 MB answers %d", status)
	}
	if status, out := call(""); status != http.StatusOK || out["result"] == nil {
		t.Errorf("an ordinary call answers %d %v", status, out)
	}
	f.promote(t)
	if status, out := call("," + values); status != http.StatusOK || out["result"] == nil {
		t.Errorf("a super admin's large call answers %d %v", status, out)
	}
}

func (f fixture) promote(t *testing.T) {
	t.Helper()
	admins, ok := f.data.Model().Table("GROUP").Distinct("slug", "super-admins")
	if !ok {
		t.Fatal("no super admins group")
	}
	edits := []db.Edit{{Insert: "MEMBER", Row: map[string]any{"group": admins["id"], "person": rowanID, "member": "yes"}}}
	if _, err := db.Write(t.Context(), f.data, access.System("test"), db.Env{System: "test", Whole: true, Now: time.Now()}, db.Batch{Batch: edits}); err != nil {
		t.Fatal(err)
	}
}
