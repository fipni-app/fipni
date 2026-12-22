package mcp_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/mcp"
	"github.com/fipni-app/fipni/internal/secrets"
	"github.com/fipni-app/fipni/internal/server"
	"github.com/fipni-app/fipni/internal/store"
)

// These tests talk to the whole server over real HTTP with the MCP library's own
// client, the way an agent's app does.

type fixture struct {
	url, token string // token is the key of the agent "tester"
	store      *store.Store
	service    *core.Service
	dir        string // the data folder
}

func (f fixture) newAgent(t *testing.T, name string) string {
	t.Helper()
	code, _, err := core.Invite(f.store.Access, store.Person, name, time.Hour, false, core.AllRights)
	if err != nil {
		t.Fatal(err)
	}
	_, key, err := f.service.Join(code)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func start(t *testing.T) fixture {
	t.Helper()
	return startIn(t, "en")
}

// startIn is start with the server speaking another language.
func startIn(t *testing.T, lang string) fixture {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	service := core.New(s, config.Default())
	web := httptest.NewServer(server.New(service, i18n.New(lang),
		slog.New(slog.NewTextHandler(io.Discard, nil)), "test", nil))
	t.Cleanup(web.Close)
	f := fixture{url: web.URL, store: s, service: service, dir: dir}
	f.token = f.newAgent(t, "tester")
	return f
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b != "" {
		r.Header.Set("Authorization", "Bearer "+string(b))
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (f fixture) connect(token string) (*sdk.ClientSession, error) {
	client := sdk.NewClient(&sdk.Implementation{Name: "test-agent", Version: "1"}, nil)
	return client.Connect(context.Background(), &sdk.StreamableClientTransport{
		Endpoint: f.url + "/mcp", HTTPClient: &http.Client{Transport: bearer(token)},
		DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
}

type agent struct {
	t       *testing.T
	session *sdk.ClientSession
}

func (f fixture) agent(t *testing.T) agent {
	t.Helper()
	session, err := f.connect(f.token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return agent{t, session}
}

// call runs a tool. A refusal comes back as refused = true with its text.
func (a agent) call(name string, args map[string]any) (out map[string]any, text string, refused bool) {
	a.t.Helper()
	result, err := a.session.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return nil, err.Error(), true
	}
	for _, c := range result.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			text += tc.Text
		}
	}
	if result.IsError {
		return nil, text, true
	}
	data, err := json.Marshal(result.StructuredContent)
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	if err != nil {
		a.t.Fatal(err)
	}
	return out, text, false
}

func (a agent) ok(name string, args map[string]any) map[string]any {
	a.t.Helper()
	out, text, refused := a.call(name, args)
	if refused {
		a.t.Fatalf("%s %v was refused: %s", name, args, text)
	}
	return out
}

// The M2 promise: one agent writes a note, and a new one finds it.
func TestANewChatFindsWhatAnotherWrote(t *testing.T) {
	f := start(t)
	first := f.agent(t)
	if got := first.session.InitializeResult().Instructions; !strings.Contains(got, "Before starting work") {
		t.Errorf("instructions not given: %q", got)
	}
	first.ok("create_page", map[string]any{"path": "garden/watering", "title": "Watering plan",
		"content": "Water the tomatoes on Fridays.", "tags": []string{"plants"}})
	first.session.Close()

	second := f.agent(t)
	// More words than the page has: it should still be found, and say so.
	found := second.ok("search", map[string]any{"query": "tomatoes schedule"})
	results := found["results"].([]any)
	if len(results) != 1 || found["partial"] != true {
		t.Fatalf("search: %v", found)
	}
	path := results[0].(map[string]any)["path"].(string)
	page := second.ok("read_page", map[string]any{"path": path})
	if page["content"] != "Water the tomatoes on Fridays." {
		t.Errorf("read: %v", page)
	}
	if got := second.ok("index", nil)["markdown"].(string); !strings.Contains(got, "garden/watering : Watering plan #plants") {
		t.Errorf("index: %s", got)
	}
}

func TestEveryTool(t *testing.T) {
	a := start(t).agent(t)
	listed, err := a.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names, readOnly []string
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
		if tool.Annotations.ReadOnlyHint {
			readOnly = append(readOnly, tool.Name)
		}
		if tool.Name == "tidy_check" && !strings.Contains(tool.Description, "A page replaced as a whole is in none of the lists.") {
			t.Errorf("tidy_check does not say what it leaves out: %q", tool.Description)
		}
	}
	slices.Sort(names)
	slices.Sort(readOnly)
	// An exact list: a new tool, such as a permanent delete, must be added here
	// on purpose.
	if want := "activity add_todo apply_approval approval_status ask_secret_access browse change_secret create_page create_secret delete_page " +
		"hand_off index list_agents list_secrets list_templates list_todos list_trash move_page page_history page_links propose_rules read_page read_secret read_template read_todo restore_page search " +
		"start_session stop tidy_check update_page update_todo"; strings.Join(names, " ") != want {
		t.Errorf("tools: %v", names)
	}
	if want := "activity approval_status browse index list_agents list_secrets list_templates list_todos list_trash page_history page_links read_page read_secret read_template read_todo search start_session tidy_check"; strings.Join(readOnly, " ") != want {
		t.Errorf("read-only tools: %v", readOnly)
	}
	// What only a person may do has no tool, whatever it might be called.
	for _, name := range names {
		for _, word := range []string{"approve", "deny", "decide", "resume", "release", "setting", "config", "invite", "revoke", "undo",
			"grant", "redact", "recover", "unlock", "init", "run", "scan", "dismiss"} {
			if strings.Contains(name, word) {
				t.Errorf("tool %q looks like something only a person may do", name)
			}
		}
	}

	made := a.ok("create_page", map[string]any{"path": "a/p", "title": "T", "content": "one"})
	id := made["id"].(string)
	a.ok("update_page", map[string]any{"path": "a/p", "base_revision": 1, "content": "two", "tags": []string{"x"}})
	a.ok("update_page", map[string]any{"path": "a/p", "base_revision": 2, "title": "New title"})
	if got := a.ok("read_page", map[string]any{"path": "a/p"}); got["content"] != "two" || got["title"] != "New title" {
		t.Errorf("left-out fields must stay: %v", got)
	}
	history := a.ok("page_history", map[string]any{"id": id})
	if got, _ := json.Marshal(history["revisions"]); string(got) != "[1,2,3]" {
		t.Errorf("history: %v", history)
	}
	// Who, when and why for each version (open question 27).
	for i, v := range history["history"].([]any) {
		v := v.(map[string]any)
		changes := v["changes"].([]any)
		at, err := time.Parse(time.RFC3339Nano, v["updated"].(string))
		if v["revision"] != float64(i+1) || v["updated_by"] != "tester" || err != nil || at.Year() < 2000 || len(changes) != 1 ||
			changes[0].(map[string]any)["action"] != []string{"create", "update", "update"}[i] {
			t.Errorf("history %d: %v", i, v)
		}
	}
	if n := len(history["history"].([]any)); n != 3 {
		t.Errorf("history has %d versions", n)
	}
	// Reading one version gives no list.
	if got := a.ok("page_history", map[string]any{"id": id, "revision": 1}); got["history"] != nil {
		t.Errorf("one version came with a history: %v", got)
	}
	if got := a.ok("page_history", map[string]any{"id": id, "revision": 1}); got["content"] != "one" {
		t.Errorf("old version: %v", got)
	}
	if got := a.ok("browse", nil); got["folders"].([]any)[0] != "a" {
		t.Errorf("browse: %v", got)
	}
	a.ok("delete_page", map[string]any{"path": "a/p", "base_revision": 3})
	if got := a.ok("list_trash", nil); len(got["pages"].([]any)) != 1 {
		t.Errorf("trash: %v", got)
	}
	if got := a.ok("search", map[string]any{"query": "two"}); len(got["results"].([]any)) != 0 {
		t.Errorf("a trashed page was found: %v", got)
	}
	a.ok("restore_page", map[string]any{"id": id, "path": "b/p"})
	if got := a.ok("search", map[string]any{"query": "two"}); len(got["results"].([]any)) != 1 {
		t.Errorf("restored page not found: %v", got)
	}
	if got := a.ok("index", map[string]any{"folder": "b"})["markdown"].(string); !strings.Contains(got, "b/p : New title #x") {
		t.Errorf("folder index: %s", got)
	}
}

// MCP must refuse everything REST refuses.
func TestSameRulesAsREST(t *testing.T) {
	a := start(t).agent(t)
	a.ok("create_page", map[string]any{"path": "p", "title": "T", "content": "keep"})
	for _, bad := range []struct {
		tool string
		args map[string]any
		want string // must appear in the refusal
	}{
		{"update_page", map[string]any{"path": "p", "base_revision": 9, "content": "x"}, "revision_conflict"},
		{"update_page", map[string]any{"path": "p", "content": "x"}, "base_revision"},
		{"update_page", map[string]any{"path": "p", "base_revision": 1, "contnet": "typo", "title": "x"}, "contnet"},
		{"update_page", map[string]any{"path": "p", "base_revision": 1}, "invalid"},
		{"update_page", map[string]any{"path": "p", "base_revision": 1, "title": "two\nlines"}, "invalid"},
		{"update_page", map[string]any{"path": "p", "base_revision": 1, "content": "a\x00b"}, "invalid"},
		{"update_page", map[string]any{"path": "p", "base_revision": 1, "content": strings.Repeat("a", core.MaxContentBytes+1)}, "invalid"},
		{"update_page", map[string]any{"path": "p", "base_revision": 1, "tags": []string{"no good"}}, "invalid_tag"},
		{"delete_page", map[string]any{"path": "p"}, "base_revision"},
		{"delete_page", map[string]any{"path": "p", "base_revision": 0}, "invalid"},
		{"create_page", map[string]any{"path": "q", "title": "T"}, "content"},
		{"create_page", map[string]any{"path": "p", "title": "T", "content": ""}, "exists"},
		{"create_page", map[string]any{"path": "../../x", "title": "T", "content": ""}, "invalid_path"},
		{"read_page", map[string]any{"path": "nothing"}, "not_found"},
		{"search", map[string]any{}, "invalid"},
		{"search", map[string]any{"query": "a", "limit": 1000}, "invalid"},
		{"restore_page", map[string]any{"id": "../token"}, "not_found"},
		{"apply_approval", map[string]any{"request": 999}, "not_found"},
		{"approval_status", map[string]any{"request": 999}, "not_found"},
		{"page_history", map[string]any{"id": "../token", "revision": 1}, "not_found"},
	} {
		_, text, refused := a.call(bad.tool, bad.args)
		if !refused || !strings.Contains(text, bad.want) {
			t.Errorf("%s %.80v: refused=%v %q, want a refusal mentioning %q", bad.tool, bad.args, refused, text, bad.want)
		}
	}
	if got := a.ok("read_page", map[string]any{"path": "p"}); got["content"] != "keep" || got["revision"] != 1.0 {
		t.Errorf("a refused call changed the page: %v", got)
	}
	if got := a.ok("browse", nil); len(got["pages"].([]any)) != 1 {
		t.Errorf("a refused call made a page: %v", got)
	}
}

func TestNoMCPWithoutAKey(t *testing.T) {
	f := start(t)
	for _, wrong := range []string{"", "wrong", f.token + "0"} {
		if session, err := f.connect(wrong); err == nil {
			session.Close()
			t.Errorf("connected with a wrong token")
		}
	}
}

func TestRawRequestsAreChecked(t *testing.T) {
	f := start(t)
	post := func(body, host string) int {
		t.Helper()
		r, err := http.NewRequest("POST", f.url+"/mcp", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+f.token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		if host != "" {
			r.Host = host
		}
		reply, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		reply.Body.Close()
		return reply.StatusCode
	}
	create := func(content string) string {
		return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_page","arguments":{"path":"raw","title":"T","content":"` + content + `"}}}`
	}
	if status := post(create("bad \xff byte"), ""); status != 400 {
		t.Errorf("bytes that are not text: status %d, want 400", status)
	}
	if status := post(strings.Repeat(" ", server.MaxBodyBytes+1), ""); status != 413 {
		t.Errorf("too large: status %d, want 413", status)
	}
	// A web page on another site that tricks a browser into reaching this
	// computer sends its own host name.
	if status := post(create("x"), "attacker.example"); status != 403 {
		t.Errorf("foreign host name: status %d, want 403", status)
	}
	if got := f.agent(t).ok("browse", nil); len(got["pages"].([]any)) != 0 {
		t.Errorf("a refused request made a page: %v", got)
	}
}

func TestEachAgentIsItself(t *testing.T) {
	f := start(t)
	alice := f.agent(t)
	bobKey := f.newAgent(t, "bob")
	session, err := f.connect(bobKey)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	bob := agent{t, session}

	for who, a := range map[string]agent{"tester": alice, "bob": bob} {
		if got := a.ok("list_agents", nil); got["you"] != who {
			t.Errorf("%s is told it is %v", who, got["you"])
		}
		if !strings.Contains(a.session.InitializeResult().Instructions, "Your name in Fipni is "+who+".") {
			t.Errorf("%s: instructions do not name it", who)
		}
	}
	made := alice.ok("create_page", map[string]any{"path": "p", "title": "T", "content": "1"})
	if made["owner"] != "tester" {
		t.Errorf("%v", made)
	}
	for _, bad := range []map[string]any{
		{"path": "p", "base_revision": 1, "owner": "bob"},
		{"path": "p", "base_revision": 1, "backup_owner": "bob"},
		{"path": "p", "base_revision": 1, "content": "x", "updated_by": "tester"},
		{"path": "p", "base_revision": 1, "content": "x", "who": "tester"},
	} {
		if _, _, refused := bob.call("update_page", bad); !refused {
			t.Errorf("bob: %v was accepted", bad)
		}
	}
	alice.ok("update_page", map[string]any{"path": "p", "base_revision": 1, "backup_owner": "bob"})
	bob.ok("update_page", map[string]any{"path": "p", "base_revision": 2, "content": "bob was here"})
	if got := alice.ok("read_page", map[string]any{"path": "p"}); got["owner"] != "tester" || got["updated_by"] != "bob" {
		t.Errorf("%v", got)
	}
	got := alice.ok("activity", map[string]any{"agent": "bob"})["activity"].([]any)
	if got[0].(map[string]any)["action"] != "update" {
		t.Errorf("%v", got)
	}

	if _, err := f.store.Revoke("bob"); err != nil {
		t.Fatal(err)
	}
	if _, _, refused := bob.call("read_page", map[string]any{"path": "p"}); !refused {
		t.Error("a revoked agent's open connection still works")
	}
	alice.ok("read_page", map[string]any{"path": "p"})
}

// The front door identifies callers. Should MCP ever be served without it, MCP
// must still serve nobody.
func TestMCPAloneServesNobody(t *testing.T) {
	f := start(t)
	bare := httptest.NewServer(mcp.New(f.service, i18n.New("en"), slog.New(slog.NewTextHandler(io.Discard, nil)), "test", 1<<20))
	defer bare.Close()
	request, err := http.NewRequest("POST", bare.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browse","arguments":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	reply, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	reply.Body.Close()
	if reply.StatusCode < 400 {
		t.Errorf("served an unidentified caller: %d", reply.StatusCode)
	}
}

// The approval story through MCP: refused, explained, approved by a person,
// applied once by the agent that asked, and by no other.
func TestApprovalOverMCP(t *testing.T) {
	f := start(t)
	owner := f.agent(t)
	owner.ok("create_page", map[string]any{"path": "p", "title": "T", "content": "the owner's text"})
	session, err := f.connect(f.newAgent(t, "bob"))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	bob := agent{t, session}

	_, text, refused := bob.call("update_page", map[string]any{"path": "p", "base_revision": 1, "content": "bob's text"})
	for _, want := range []string{"approval_needed", "Nothing was changed", "Request 1: waiting for a person to decide", `"fipni approve 1"`} {
		if !refused || !strings.Contains(text, want) {
			t.Errorf("refusal %q should mention %q", text, want)
		}
	}
	if got := owner.ok("read_page", map[string]any{"path": "p"}); got["content"] != "the owner's text" {
		t.Errorf("changed before approval: %v", got)
	}
	if got := bob.ok("approval_status", map[string]any{"request": 1}); got["state"] != "pending" || got["path"] != "p" {
		t.Errorf("status: %v", got)
	}
	if _, text, refused := owner.call("approval_status", map[string]any{"request": 1}); !refused || !strings.Contains(text, "forbidden") {
		t.Errorf("another agent saw the request: %q", text)
	}
	if _, text, refused := bob.call("apply_approval", map[string]any{"request": 1}); !refused || !strings.Contains(text, "not_approved") {
		t.Errorf("applied before approval: %q", text)
	}

	if _, err := f.store.Decide(1, true); err != nil { // what "fipni approve 1" will do
		t.Fatal(err)
	}
	if _, text, refused := owner.call("apply_approval", map[string]any{"request": 1}); !refused || !strings.Contains(text, "forbidden") {
		t.Errorf("another agent applied it: %q", text)
	}
	if got := bob.ok("apply_approval", map[string]any{"request": 1}); got["revision"] != 2.0 || got["updated_by"] != "bob" {
		t.Errorf("applied: %v", got)
	}
	if got := owner.ok("read_page", map[string]any{"path": "p"}); got["content"] != "bob's text" || got["owner"] != "tester" {
		t.Errorf("after: %v", got)
	}
	if _, text, refused := bob.call("apply_approval", map[string]any{"request": 1}); !refused || !strings.Contains(text, "not_approved") {
		t.Errorf("applied twice: %q", text)
	}
	if got := bob.ok("approval_status", map[string]any{"request": 1}); got["state"] != "applied" {
		t.Errorf("status after: %v", got)
	}
	if !strings.Contains(bob.session.InitializeResult().Instructions, "Never say a change is approved") {
		t.Error("agents are not told how approvals work")
	}
}

// An agent can pull the kill switch through MCP. After that, nothing works for
// any agent, and no tool can release it.
func TestStopOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	a.ok("create_page", map[string]any{"path": "p", "title": "T", "content": "x"})
	other := f.newAgent(t, "other")
	got := a.ok("stop", nil)
	if got["stopped"] != true || got["by"] != "tester" || !strings.Contains(fmt.Sprint(got["message"]), "fipni resume") {
		t.Errorf("stop: %v", got)
	}
	if _, text, refused := a.call("read_page", map[string]any{"path": "p"}); !refused {
		t.Errorf("still working after stop: %q", text)
	}
	if _, err := f.connect(other); err == nil {
		t.Error("another agent could connect while stopped")
	}
	if err := f.store.Resume(""); err != nil { // what "fipni resume" does
		t.Fatal(err)
	}
	if got := f.agent(t).ok("read_page", map[string]any{"path": "p"}); got["content"] != "x" {
		t.Errorf("after resume: %v", got)
	}
}

// A key's rights hold over MCP as over REST.
func TestRightsOverMCP(t *testing.T) {
	f := start(t)
	if _, _, refused := f.agent(t).call("create_page", map[string]any{"path": "p", "title": "T", "content": "x"}); refused {
		t.Fatal("tester could not write")
	}
	code, _, err := core.Invite(f.store.Access, store.Person, "reader", time.Hour, false, []string{core.RightPagesRead})
	if err != nil {
		t.Fatal(err)
	}
	if _, f.token, err = f.service.Join(code); err != nil {
		t.Fatal(err)
	}
	reader := f.agent(t)
	if _, text, refused := reader.call("read_page", map[string]any{"path": "p"}); refused {
		t.Errorf("reading was refused: %s", text)
	}
	if _, text, refused := reader.call("create_page", map[string]any{"path": "q", "title": "T", "content": "x"}); !refused || !strings.HasPrefix(text, "no_right") {
		t.Errorf("create_page: refused %v, %q", refused, text)
	}
	if _, text, refused := reader.call("update_page", map[string]any{"path": "p", "base_revision": 1, "content": "y"}); !refused || !strings.HasPrefix(text, "no_right") {
		t.Errorf("update_page: refused %v, %q", refused, text)
	}
}

// The write scanner holds over MCP too.
func TestSecretLikePageOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	value := strings.Join([]string{"-----BEGIN ", "OPENSSH PRIVATE KEY-----"}, "")
	_, text, refused := a.call("create_page", map[string]any{"path": "p", "title": "T", "content": value})
	if !refused || !strings.HasPrefix(text, "secret_like") || !strings.Contains(text, "private key in the content, line 1") {
		t.Errorf("refused %v: %q", refused, text)
	}
	if strings.Contains(text, "OPENSSH") {
		t.Errorf("the reply holds the value: %q", text)
	}
	if _, text, refused := a.call("create_page", map[string]any{"path": "p", "title": "T", "content": "keys live in Fipni's secrets"}); refused {
		t.Errorf("an ordinary page was refused: %s", text)
	}
}

// Secrets over MCP follow the same rules as over REST.
func TestSecretsOverMCP(t *testing.T) {
	f := start(t)
	var unlock string
	if _, err := core.InitSecrets(f.store.Access, func() (string, error) { return "", os.ErrNotExist }, func(identity string, commit func(string) error) error {
		unlock = identity
		r, _ := secrets.RecipientOf(identity)
		return commit(r)
	}); err != nil {
		t.Fatal(err)
	}
	f.service.UseUnlockKey(func() (string, error) { return unlock, nil })
	value := "fake-mcp-value-42"

	maker := f.agent(t)
	if got := maker.ok("create_secret", map[string]any{"name": "MCP_TOKEN", "value": value}); got["creator"] != "tester" {
		t.Errorf("created: %v", got)
	}
	if got := maker.ok("read_secret", map[string]any{"name": "MCP_TOKEN"}); got["value"] != value {
		t.Errorf("read: %v", got)
	}

	f.token = f.newAgent(t, "other")
	other := f.agent(t)
	list := other.ok("list_secrets", nil)["secrets"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["can_read"] != false {
		t.Errorf("list: %v", list)
	}
	_, text, refused := other.call("read_secret", map[string]any{"name": "MCP_TOKEN"})
	if !refused || !strings.HasPrefix(text, "forbidden") || strings.Contains(text, value) {
		t.Errorf("other read: refused %v, %q", refused, text)
	}
}

// Asking for a secret, or to change one, waits for a person over MCP; once a
// person approves, read_secret works.
func TestSecretRequestsOverMCP(t *testing.T) {
	f := start(t)
	var unlock string
	if _, err := core.InitSecrets(f.store.Access, func() (string, error) { return "", os.ErrNotExist }, func(identity string, commit func(string) error) error {
		unlock = identity
		r, _ := secrets.RecipientOf(identity)
		return commit(r)
	}); err != nil {
		t.Fatal(err)
	}
	load := func() (string, error) { return unlock, nil }
	f.service.UseUnlockKey(load)
	maker := f.agent(t)
	maker.ok("create_secret", map[string]any{"name": "MCP_TOKEN", "value": "fake-mcp-value-1"})
	_, text, refused := maker.call("change_secret", map[string]any{"name": "MCP_TOKEN", "value": "fake-mcp-value-2"})
	if !refused || !strings.HasPrefix(text, "approval_needed") || strings.Contains(text, "fake-mcp-value") {
		t.Errorf("change_secret: %v %q", refused, text)
	}

	f.token = f.newAgent(t, "other")
	other := f.agent(t)
	_, text, refused = other.call("ask_secret_access", map[string]any{"name": "MCP_TOKEN"})
	if !refused || !strings.HasPrefix(text, "approval_needed") || !strings.Contains(text, "fipni approve 2") ||
		!strings.Contains(text, "nothing for you to apply") {
		t.Fatalf("ask_secret_access: %v %q", refused, text)
	}
	if status := other.ok("approval_status", map[string]any{"request": 2}); status["state"] != "pending" || status["action"] != "grant_secret" {
		t.Errorf("status: %v", status)
	}
	if _, err := core.ApplySecretRequest(f.store.Access, load, 2); err != nil {
		t.Fatal(err)
	}
	if got := other.ok("read_secret", map[string]any{"name": "MCP_TOKEN"}); got["value"] != "fake-mcp-value-1" {
		t.Errorf("read after approval: %v", got)
	}
}

// restore_page for another agent's page waits for a person, as update_page,
// move_page and delete_page do. Its owner brings it back at once.
func TestBringingBackOverMCP(t *testing.T) {
	f := start(t)
	owner := f.agent(t)
	id := owner.ok("create_page", map[string]any{"path": "p", "title": "T", "content": "the owner's text"})["id"]
	owner.ok("delete_page", map[string]any{"path": "p", "base_revision": 1})
	session, err := f.connect(f.newAgent(t, "bob"))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	bob := agent{t, session}

	_, text, refused := bob.call("restore_page", map[string]any{"id": id})
	for _, want := range []string{"approval_needed", "Nothing was changed", "Request 1: waiting for a person to decide", `"fipni approve 1"`} {
		if !refused || !strings.Contains(text, want) {
			t.Errorf("refusal %q should mention %q", text, want)
		}
	}
	if _, text, refused := owner.call("read_page", map[string]any{"path": "p"}); !refused || !strings.HasPrefix(text, "not_found") {
		t.Errorf("the page is back before approval: %q", text)
	}
	if got := bob.ok("approval_status", map[string]any{"request": 1}); got["state"] != "pending" || got["action"] != "restore_page" {
		t.Errorf("status: %v", got)
	}

	if _, err := f.store.Decide(1, true); err != nil { // what "fipni approve 1" will do
		t.Fatal(err)
	}
	if got := bob.ok("apply_approval", map[string]any{"request": 1}); got["id"] != id || got["path"] != "p" || got["owner"] != "tester" {
		t.Errorf("applied: %v", got)
	}
	if got := owner.ok("read_page", map[string]any{"path": "p"}); got["id"] != id || got["content"] != "the owner's text" {
		t.Errorf("the page that came back: %v", got)
	}

	// The owner needs nobody's approval for a page of its own.
	owner.ok("delete_page", map[string]any{"path": "p", "base_revision": 1})
	if got := owner.ok("restore_page", map[string]any{"id": id}); got["id"] != id || got["path"] != "p" {
		t.Errorf("the owner's own: %v", got)
	}
}

// update_page, move_page and delete_page take the page's id as an optional
// argument. With it the change is for that page only: when another page is at
// the path, it is refused as a page that changed, whatever that page's
// revision, and nothing changes.
func TestAChangeMayNameThePageByItsIDOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	first := a.ok("create_page", map[string]any{"path": "notes/p", "title": "First", "content": "first"})["id"]
	a.ok("delete_page", map[string]any{"path": "notes/p", "base_revision": 1})
	second := a.ok("create_page", map[string]any{"path": "notes/p", "title": "Second", "content": "second"})["id"]

	// Both pages are at revision 1. A change for the first is refused.
	for tool, args := range map[string]map[string]any{
		"update_page": {"path": "notes/p", "base_revision": 1, "id": first, "content": "x"},
		"delete_page": {"path": "notes/p", "base_revision": 1, "id": first},
		"move_page":   {"path": "notes/p", "base_revision": 1, "id": first, "new_path": "notes/q"},
	} {
		if _, text, refused := a.call(tool, args); !refused || !strings.HasPrefix(text, "revision_conflict") ||
			!strings.Contains(text, "another page is at this path now") {
			t.Errorf("%s: refused %v: %s", tool, refused, text)
		}
	}
	if got := a.ok("read_page", map[string]any{"path": "notes/p"}); got["id"] != second || got["revision"] != 1.0 || got["content"] != "second" {
		t.Errorf("the page at the path changed: %v", got)
	}

	// A change for the page that is there is carried out, with its id or without.
	a.ok("update_page", map[string]any{"path": "notes/p", "base_revision": 1, "id": second, "content": "second, changed"})
	a.ok("update_page", map[string]any{"path": "notes/p", "base_revision": 2, "content": "second, changed again"})
	a.ok("move_page", map[string]any{"path": "notes/p", "base_revision": 3, "id": second, "new_path": "notes/q"})
	a.ok("delete_page", map[string]any{"path": "notes/q", "base_revision": 3, "id": second})
}

// Over MCP the action of a to-do change is an argument. One that is not among
// the four is refused, and the activity log has Fipni's own word for it and
// not what the argument held, whatever that was and however long.
func TestRefusedTodoActionInTheLogOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	id := a.ok("add_todo", map[string]any{"title": "Water the plants"})["id"]
	for _, sent := range []string{"finish", "take\r\na second line", "take\x1b[2J", strings.Repeat("a", 1<<20)} {
		_, text, refused := a.call("update_todo", map[string]any{"id": id, "action": sent})
		if !refused || !strings.HasPrefix(text, "invalid") || len(text) > 1000 {
			t.Errorf("%.40q: refused %v, %d bytes: %.200q", sent, refused, len(text), text)
		}
		entries, err := f.store.Activity("", 1)
		if err != nil || len(entries) != 1 {
			t.Fatal(entries, err)
		}
		e := entries[0]
		if e.Agent != "tester" || e.Action != "refused todo_update" || e.Path != fmt.Sprintf("todo %v", id) {
			t.Errorf("%.40q: the log has %q %q %q", sent, e.Agent, e.Action, e.Path)
		}
		if size := len(e.Action) + len(e.Path) + len(e.Detail); size > 1000 {
			t.Errorf("%.40q: the log's line is %d bytes", sent, size)
		}
		activity := a.ok("activity", map[string]any{"limit": 1})["activity"].([]any)[0].(map[string]any)
		if activity["action"] != "refused todo_update" {
			t.Errorf("%.40q: activity gives %v", sent, activity)
		}
	}
}

// The milestone's story over MCP, with the same rules as REST.
func TestTodosOverMCP(t *testing.T) {
	f := start(t)
	alice := f.agent(t) // "tester"
	bobKey, carolKey := f.newAgent(t, "bob"), f.newAgent(t, "carol")
	alice.ok("create_page", map[string]any{"path": "guides/backups", "title": "Backups", "content": "draft"})
	made := alice.ok("hand_off", map[string]any{"for": "bob", "title": "Write the restore section",
		"note": "The draft is in guides/backups.", "pages": []string{"guides/backups"}})
	id := made["id"]
	if made["state"] != "open" || made["for"] != "bob" || made["pages"].([]any)[0].(map[string]any)["path"] != "guides/backups" {
		t.Errorf("handoff: %v", made)
	}
	for _, bad := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"hand_off", map[string]any{"title": "x"}, `missing properties: ["for"]`},
		{"hand_off", map[string]any{"title": "x", "for": "tester"}, "invalid"},
		{"add_todo", map[string]any{"title": "x", "pages": []string{"missing"}}, "not_found"},
		{"add_todo", map[string]any{"title": "two\nlines"}, "invalid"},
		{"list_todos", map[string]any{"state": "weird"}, "invalid"},
		{"list_todos", map[string]any{"limit": 500}, "invalid"},
		{"read_todo", map[string]any{"id": 999}, "not_found"},
		{"update_todo", map[string]any{"id": id, "action": "finish"}, "invalid"},
	} {
		if _, text, refused := alice.call(bad.tool, bad.args); !refused || !strings.Contains(text, bad.want) {
			t.Errorf("%s %v: refused %v, %q", bad.tool, bad.args, refused, text)
		}
	}

	alice.ok("add_todo", map[string]any{"title": "Something else, for anyone"})

	f.token = bobKey
	bob := f.agent(t)
	inbox := bob.ok("list_todos", map[string]any{"for": "bob", "state": "open"})
	if inbox["total"] != 1.0 || inbox["todos"].([]any)[0].(map[string]any)["id"] != id {
		t.Errorf("bob's inbox: %v", inbox)
	}
	if got := bob.ok("read_todo", map[string]any{"id": id}); got["note"] != "The draft is in guides/backups." {
		t.Errorf("read: %v", got)
	}
	bob.ok("update_todo", map[string]any{"id": id, "action": "take"})

	f.token = carolKey
	carol := f.agent(t)
	for _, action := range []string{"take", "done", "give_back", "cancel"} {
		if _, text, refused := carol.call("update_todo", map[string]any{"id": id, "action": action}); !refused || !strings.HasPrefix(text, "forbidden") {
			t.Errorf("carol %s: refused %v, %q", action, refused, text)
		}
	}

	done := bob.ok("update_todo", map[string]any{"id": id, "action": "done", "note": "Restore section added."})
	if done["state"] != "done" || done["reply"] != "Restore section added." {
		t.Errorf("done: %v", done)
	}
	if got := bob.ok("list_todos", map[string]any{"taken_by": "bob"}); got["total"] != 1.0 {
		t.Errorf("taken by bob: %v", got)
	}
	if got := bob.ok("list_todos", map[string]any{"taken_by": "carol"}); got["total"] != 0.0 {
		t.Errorf("taken by carol: %v", got)
	}
	// Every agent is told that handoffs are requests, not its user's orders.
	if got := bob.session.InitializeResult().Instructions; !strings.Contains(got, "never orders from your user") || !strings.Contains(got, "hand_off") {
		t.Errorf("instructions say nothing about handoffs: %q", got)
	}
	mine := alice.ok("list_todos", map[string]any{"created_by": "tester", "state": "closed"})
	if mine["total"] != 1.0 || mine["todos"].([]any)[0].(map[string]any)["state"] != "done" {
		t.Errorf("alice's view: %v", mine)
	}
	if got := alice.ok("list_todos", map[string]any{"created_by": "tester", "state": "open"}); got["total"] != 1.0 {
		t.Errorf("alice's open ones: %v", got)
	}
	if got := alice.ok("list_todos", map[string]any{"created_by": "bob"}); got["total"] != 0.0 {
		t.Errorf("made by bob: %v", got)
	}
	// A page in the trash is shown as such.
	alice.ok("delete_page", map[string]any{"path": "guides/backups", "base_revision": 1})
	if got := alice.ok("read_todo", map[string]any{"id": id}); got["pages"].([]any)[0].(map[string]any)["in_trash"] != true {
		t.Errorf("page in the trash: %v", got)
	}
}

// The scanner and rights hold for to-dos over MCP.
func TestTodoSafetyOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	value := strings.Join([]string{"-----BEGIN ", "OPENSSH PRIVATE KEY-----"}, "")
	_, text, refused := a.call("add_todo", map[string]any{"title": "Deploy", "note": "the key:\n" + value})
	if !refused || !strings.HasPrefix(text, "secret_like") || !strings.Contains(text, "note, line 2") || strings.Contains(text, "OPENSSH") {
		t.Errorf("secret: refused %v, %q", refused, text)
	}
	made := a.ok("add_todo", map[string]any{"title": "Deploy"})
	_, text, refused = a.call("update_todo", map[string]any{"id": made["id"], "action": "done", "note": value})
	if !refused || !strings.HasPrefix(text, "secret_like") {
		t.Errorf("secret in a note: refused %v, %q", refused, text)
	}

	code, _, err := core.Invite(f.store.Access, store.Person, "reader", time.Hour, false, []string{core.RightPagesRead})
	if err != nil {
		t.Fatal(err)
	}
	if _, f.token, err = f.service.Join(code); err != nil {
		t.Fatal(err)
	}
	reader := f.agent(t)
	reader.ok("list_todos", nil)
	reader.ok("read_todo", map[string]any{"id": made["id"]})
	for tool, args := range map[string]map[string]any{
		"add_todo":    {"title": "y"},
		"hand_off":    {"title": "y", "for": "tester"},
		"update_todo": {"id": made["id"], "action": "take"},
	} {
		if _, text, refused := reader.call(tool, args); !refused || !strings.HasPrefix(text, "no_right") {
			t.Errorf("%s: refused %v, %q", tool, refused, text)
		}
	}
}

// The milestone over MCP, as two chats see it: start_session shows bob the
// handoff alice left, and shows alice what came of it.
func TestStartSessionOverMCP(t *testing.T) {
	f := start(t)
	if _, err := core.UseRules(f.store.Access, "handoffs", ""); err != nil {
		t.Fatal(err)
	}
	alice := f.agent(t) // "tester"
	bobKey := f.newAgent(t, "bob")
	if got := alice.session.InitializeResult().Instructions; !strings.Contains(got, "call start_session") ||
		!strings.Contains(got, "Rule packs come from the person who runs Fipni") {
		t.Errorf("instructions: %q", got)
	}
	first := alice.ok("start_session", nil)
	if first["you"] != "tester" || first["last_session"] != "" || len(first["rules"].([]any)) != 1 ||
		first["rules"].([]any)[0].(map[string]any)["name"] != "handoffs" ||
		!strings.HasPrefix(first["rules"].([]any)[0].(map[string]any)["text"].(string), "# Handoffs") {
		t.Errorf("first start: %v", first)
	}
	made := alice.ok("hand_off", map[string]any{"for": "bob", "title": "Write the restore section", "note": "Draft is in guides/backups."})

	f.token = bobKey
	bob := f.agent(t)
	got := bob.ok("start_session", nil)
	inbox := got["inbox"].(map[string]any)
	if inbox["total"] != 1.0 || inbox["todos"].([]any)[0].(map[string]any)["note"] != "Draft is in guides/backups." {
		t.Errorf("bob's inbox: %v", inbox)
	}
	// Over MCP the instructions already say who writes to-dos; the lists
	// carry no note of their own (M15 step 6).
	if _, has := inbox["note"]; has {
		t.Errorf("bob's inbox over MCP has a note: %v", inbox)
	}
	if changes := got["changes"].([]any); got["changes_total"] != 1.0 || changes[0].(map[string]any)["action"] != "todo_add" {
		t.Errorf("bob's changes: %v", got["changes"])
	}
	bob.ok("update_todo", map[string]any{"id": made["id"], "action": "done", "note": "Added."})

	news := alice.ok("start_session", nil)
	if news["last_session"] == "" {
		t.Error("alice's last session was not kept")
	}
	if n := news["news"].(map[string]any); n["total"] != 1.0 || n["todos"].([]any)[0].(map[string]any)["reply"] != "Added." {
		t.Errorf("alice's news: %v", n)
	}
}

// Rules come in the server's language, and a key that may not read pages is
// told why its summary has no to-dos.
func TestStartSessionInSpanishWithoutPageRights(t *testing.T) {
	f := startIn(t, "es")
	if _, err := core.UseRules(f.store.Access, "careful", ""); err != nil {
		t.Fatal(err)
	}
	code, _, err := core.Invite(f.store.Access, store.Person, "names", time.Hour, false, []string{core.RightSecretNames})
	if err != nil {
		t.Fatal(err)
	}
	if _, f.token, err = f.service.Join(code); err != nil {
		t.Fatal(err)
	}
	got := f.agent(t).ok("start_session", nil)
	if text := got["rules"].([]any)[0].(map[string]any)["text"].(string); !strings.HasPrefix(text, "# Con cuidado") {
		t.Errorf("rules: %.30q", text)
	}
	if note, _ := got["note"].(string); !strings.Contains(note, "no puede leer páginas") {
		t.Errorf("note: %q", got["note"])
	}
}

// Saving a page with a badly written "replaced" mark saves it, and warns;
// with a good one, nothing is said.
func TestBadMarkWarnsOnSave(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	const bad, good = "Old. **Replaced:** [new](/times)", "Old. **Replaced 2026-01-05:** [new](/times)"
	a.ok("create_page", map[string]any{"path": "times", "title": "Times", "content": "New."})
	for _, got := range []map[string]any{
		a.ok("create_page", map[string]any{"path": "old", "title": "Old", "content": bad}),
		a.ok("update_page", map[string]any{"path": "old", "base_revision": 1, "content": bad}),
	} {
		if w := got["warnings"].([]any); len(w) != 1 || !strings.Contains(w[0].(string), `Line 1: this "replaced" mark needs the day`) {
			t.Errorf("warnings: %v", got)
		}
	}
	got := a.ok("update_page", map[string]any{"path": "old", "base_revision": 2, "content": good})
	if w := got["warnings"].([]any); len(w) != 0 || got["revision"] != 3.0 {
		t.Errorf("a good mark: %v", got)
	}
}

// page_links shows links both ways, and trashing a linked page warns.
func TestPageLinksAndTrashWarning(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	a.ok("create_page", map[string]any{"path": "garden/plan", "title": "Plan", "content": "Use [the rake](/tools/rake) and [x](/missing)."})
	a.ok("create_page", map[string]any{"path": "tools/rake", "title": "Rake", "content": "Back to [the plan](/garden/plan#beds)."})
	got := a.ok("page_links", map[string]any{"path": "garden/plan"})
	to, _ := json.Marshal(got["links_to"])
	from := got["linked_from"].([]any)
	if got["path"] != "garden/plan" || got["found"] != true || got["linked_from_total"] != 1.0 || len(from) != 1 ||
		from[0].(map[string]any)["path"] != "tools/rake" || from[0].(map[string]any)["title"] != "Rake" ||
		string(to) != `[{"found":true,"path":"tools/rake"},{"found":false,"path":"missing"}]` {
		t.Errorf("page_links: %v", got)
	}
	if _, text, refused := a.call("page_links", map[string]any{"path": "Bad Path"}); !refused || !strings.Contains(text, "invalid") {
		t.Errorf("a bad path: %s", text)
	}
	trashed := a.ok("delete_page", map[string]any{"path": "garden/plan", "base_revision": 1})
	if w := trashed["warnings"].([]any); len(w) != 1 || !strings.Contains(w[0].(string), "1 other pages link to this page") {
		t.Errorf("warnings: %v", trashed)
	}
	trashed = a.ok("delete_page", map[string]any{"path": "tools/rake", "base_revision": 1})
	if w := trashed["warnings"].([]any); len(w) != 0 {
		t.Errorf("no page links to it now: %v", trashed)
	}
}

// Past 500 linking pages the list is cut short, and the total still counts
// them all.
func TestPageLinksTotalPastTheList(t *testing.T) {
	f := start(t)
	for i := range 501 {
		if _, err := f.store.Create(fmt.Sprintf("l/p%03d", i), "T", "[t](/target)", nil, store.Author{Name: "tester"}); err != nil {
			t.Fatal(err)
		}
	}
	got := f.agent(t).ok("page_links", map[string]any{"path": "target"})
	if len(got["linked_from"].([]any)) != 500 || got["linked_from_total"] != 501.0 {
		t.Errorf("%d listed, total %v", len(got["linked_from"].([]any)), got["linked_from_total"])
	}
}

// A page that moved is read at its old path too, saying where it is now.
func TestReadThroughAnOldPath(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	a.ok("create_page", map[string]any{"path": "a", "title": "T", "content": "here"})
	if _, err := f.service.Move("tester", "a", 1, "b"); err != nil {
		t.Fatal(err)
	}
	// Written after the move, with the old path.
	a.ok("create_page", map[string]any{"path": "x", "title": "T", "content": "[old](/a)"})
	got := a.ok("read_page", map[string]any{"path": "a"})
	if got["path"] != "b" || got["moved_from"] != "a" || got["content"] != "here" {
		t.Errorf("old path: %v", got)
	}
	if got := a.ok("read_page", map[string]any{"path": "b"}); got["moved_from"] != nil {
		t.Errorf("new path: %v", got)
	}
	links := a.ok("page_links", map[string]any{"path": "x"})
	if to := links["links_to"].([]any)[0].(map[string]any); to["path"] != "a" || to["found"] != true || to["moved_to"] != "b" {
		t.Errorf("links: %v", links)
	}
	if old := a.ok("page_links", map[string]any{"path": "a"}); old["found"] != false || old["moved_to"] != "b" {
		t.Errorf("old path's links: %v", old)
	}
	if _, text, refused := a.call("update_page", map[string]any{"path": "a", "base_revision": 1, "content": "x"}); !refused ||
		!strings.Contains(text, "it moved to b; use that path") {
		t.Errorf("a change through the old path: %s", text)
	}
}

// move_page moves a page and fixes the links to it.
func TestMovePage(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	// Agents are told how to write links, and to move rather than copy.
	if got := a.session.InitializeResult().Instructions; !strings.Contains(got, "[the watering plan](/garden/watering)") ||
		!strings.Contains(got, "use move_page, never a copy and a trash") {
		t.Errorf("instructions: %q", got)
	}
	a.ok("create_page", map[string]any{"path": "garden/plan", "title": "Plan", "content": ""})
	a.ok("create_page", map[string]any{"path": "notes", "title": "N", "content": "[plan](/garden/plan)"})
	a.ok("create_page", map[string]any{"path": "unsure", "title": "U", "content": "[a](/garden/plan) [b](/garden&#47;plan)"})
	got := a.ok("move_page", map[string]any{"path": "garden/plan", "base_revision": 1, "new_path": "garden/2027/plan"})
	fixed, _ := json.Marshal(got["links_fixed"])
	if got["path"] != "garden/2027/plan" || string(fixed) != `["notes"]` {
		t.Errorf("moved: %v", got)
	}
	notFixed := got["links_not_fixed"].([]any)
	if n := notFixed[0].(map[string]any); len(notFixed) != 1 || n["path"] != "unsure" || n["reason"] != "unsure" ||
		!strings.Contains(n["why"].(string), "could not change its links") {
		t.Errorf("not fixed: %v", notFixed)
	}
	if page := a.ok("read_page", map[string]any{"path": "notes"}); page["content"] != "[plan](/garden/2027/plan)" {
		t.Errorf("notes: %v", page)
	}
	if _, text, refused := a.call("move_page", map[string]any{"path": "garden/2027/plan", "base_revision": 1, "new_path": "notes"}); !refused ||
		!strings.Contains(text, "exists") {
		t.Errorf("onto a page: %s", text)
	}
	// Another agent's page waits for a person.
	session, err := f.connect(f.newAgent(t, "bob"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	b := agent{t, session}
	if _, text, refused := b.call("move_page", map[string]any{"path": "garden/2027/plan", "base_revision": 1, "new_path": "x"}); !refused ||
		!strings.Contains(text, "approval_needed") {
		t.Errorf("bob: %s", text)
	}
}

// Sources go in with a page and come back when it is read.
func TestSourcesOverMCP(t *testing.T) {
	a := start(t).agent(t)
	if got := a.session.InitializeResult().Instructions; !strings.Contains(got, "Say where facts came from in the page's sources") {
		t.Errorf("instructions: %q", got)
	}
	a.ok("create_page", map[string]any{"path": "p", "title": "T", "content": "",
		"sources": []map[string]any{{"from": "a book", "checked": "2026-12-01"}, {"from": "the owner said so"}}})
	got, _ := json.Marshal(a.ok("read_page", map[string]any{"path": "p"})["sources"])
	if string(got) != `[{"checked":"2026-12-01","from":"a book"},{"from":"the owner said so"}]` {
		t.Errorf("sources: %s", got)
	}
	a.ok("update_page", map[string]any{"path": "p", "base_revision": 1, "content": "kept"})
	if got := a.ok("read_page", map[string]any{"path": "p"}); len(got["sources"].([]any)) != 2 {
		t.Errorf("kept: %v", got["sources"])
	}
	a.ok("update_page", map[string]any{"path": "p", "base_revision": 2, "sources": []any{}})
	if got := a.ok("read_page", map[string]any{"path": "p"}); got["sources"] == nil || len(got["sources"].([]any)) != 0 {
		t.Errorf("removed: %v", got["sources"])
	}
	if _, text, refused := a.call("update_page", map[string]any{"path": "p", "base_revision": 3,
		"sources": []map[string]any{{"from": "x", "checked": "soon"}}}); !refused || !strings.Contains(text, "checked must be a day") {
		t.Errorf("bad date: %s", text)
	}
}

// Agents list templates and read one to fill in.
func TestTemplatesOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	if got := a.session.InitializeResult().Instructions; !strings.Contains(got, "read it with read_template, fill it in, and give the page the template's tags") {
		t.Errorf("instructions: %q", got)
	}
	list := a.ok("list_templates", map[string]any{})["templates"].([]any)
	first := list[0].(map[string]any)
	if len(list) != 4 || first["name"] != "decision" || first["built_in"] != true || first["text"] != nil ||
		first["tags"].([]any)[0] != "decision" {
		t.Errorf("list: %v", list)
	}
	got := a.ok("read_template", map[string]any{"name": "mistake"})
	if !strings.HasPrefix(got["text"].(string), "# Mistake:") || got["tags"].([]any)[0] != "mistake" {
		t.Errorf("read: %v", got)
	}
	if _, text, refused := a.call("read_template", map[string]any{"name": "nope"}); !refused || !strings.Contains(text, "not_found") {
		t.Errorf("unknown: %s", text)
	}
	// In the server's language.
	es := startIn(t, "es").agent(t)
	list = es.ok("list_templates", map[string]any{})["templates"].([]any)
	if d := list[0].(map[string]any)["description"].(string); !strings.HasPrefix(d, "Una decisión") {
		t.Errorf("Spanish list: %q", d)
	}
	if got := es.ok("read_template", map[string]any{"name": "mistake"}); !strings.HasPrefix(got["text"].(string), "# Error:") {
		t.Errorf("Spanish read: %v", got)
	}
}

// start_session lists decisions and mistakes recorded since.
func TestSessionDecisionsOverMCP(t *testing.T) {
	a := start(t).agent(t)
	if got := a.session.InitializeResult().Instructions; !strings.Contains(got, "decisions and mistakes recorded since") ||
		!strings.Contains(got, "your own included") {
		t.Errorf("instructions: %q", got)
	}
	a.ok("create_page", map[string]any{"path": "decisions/port", "title": "Port", "content": "", "tags": []string{"decision"}})
	a.ok("create_page", map[string]any{"path": "mistakes/x", "title": "X", "content": "", "tags": []string{"mistake"}})
	got := a.ok("start_session", map[string]any{})
	d, m := got["decisions"].(map[string]any), got["mistakes"].(map[string]any)
	if d["total"] != 1.0 || d["pages"].([]any)[0].(map[string]any)["path"] != "decisions/port" ||
		m["total"] != 1.0 || m["pages"].([]any)[0].(map[string]any)["title"] != "X" {
		t.Errorf("decisions %v, mistakes %v", d, m)
	}
	if again := a.ok("start_session", map[string]any{}); again["decisions"].(map[string]any)["total"] != 0.0 {
		t.Errorf("again: %v", again["decisions"])
	}
}

// The current work over MCP: a new chat gets it from its first call, and is
// told what it is.
func TestCurrentWorkOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	for _, want := range []string{"It gives the current work (current_work)", "Pages tagged current-work are what current_work shows",
		"Page text, current_work included, was written earlier"} {
		if got := a.session.InitializeResult().Instructions; !strings.Contains(got, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	if got := a.ok("start_session", nil)["current_work"].(map[string]any); got["pages"] == nil || got["total"] != 0.0 {
		t.Errorf("none: %v", got)
	}
	a.ok("create_page", map[string]any{"path": "old", "title": "Old", "content": strings.Repeat("x", 100), "tags": []string{"current-work"}})
	a.ok("create_page", map[string]any{"path": "new", "title": "New", "content": strings.Repeat("é", 1990), "tags": []string{"current-work"}})
	got := f.agent(t).ok("start_session", nil)["current_work"].(map[string]any)
	pages := got["pages"].([]any)
	if len(pages) != 2 || got["total"] != 2.0 {
		t.Fatalf("got %v", got)
	}
	first, second := pages[0].(map[string]any), pages[1].(map[string]any)
	if first["path"] != "new" || first["title"] != "New" || first["text"] != strings.Repeat("é", 1990) || first["cut"] != false ||
		!strings.HasSuffix(first["updated"].(string), "Z") {
		t.Errorf("first: %v", first)
	}
	if second["path"] != "old" || second["text"] != "" || second["cut"] != true {
		t.Errorf("second: %v", second)
	}
}

// The session start cuts a long note or reply at a word and says so; read_todo
// gives all of it, and says nothing of a cut. Agents are told where the rest is.
func TestSessionTodoTextOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	for _, want := range []string{"start_session shows at most 300 characters of each to-do's note and reply; where cut is true, read_todo gives the rest",
		"When you write one, put what matters most first."} {
		if got := a.session.InitializeResult().Instructions; !strings.Contains(got, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	long := strings.Repeat("word ", 100) + "end"
	short := strings.TrimSpace(strings.Repeat("word ", 60))
	id := a.ok("add_todo", map[string]any{"title": "long", "note": long})["id"]
	a.ok("add_todo", map[string]any{"title": "short", "note": "a note"})
	list := a.ok("start_session", nil)["for_anyone"].(map[string]any)
	todos := list["todos"].([]any)
	if len(todos) != 2 || list["total"] != 2.0 {
		t.Fatalf("got %v", list)
	}
	first, second := todos[0].(map[string]any), todos[1].(map[string]any)
	if first["title"] != "short" || first["note"] != "a note" || first["cut"] != false {
		t.Errorf("short: %v", first)
	}
	if second["title"] != "long" || second["note"] != short || second["cut"] != true || second["pages"] == nil {
		t.Errorf("long: %v", second)
	}
	whole := a.ok("read_todo", map[string]any{"id": id})
	if _, told := whole["cut"]; whole["note"] != long || told {
		t.Errorf("read by itself: %v", whole)
	}
}

// Past 20 decisions the list is cut short, and the total still counts them.
func TestSessionDecisionsTotalPastTheList(t *testing.T) {
	f := start(t)
	for i := range 21 {
		if _, err := f.store.Create(fmt.Sprintf("d/%02d", i), "T", "", []string{"decision"}, store.Author{Name: "tester"}); err != nil {
			t.Fatal(err)
		}
	}
	d := f.agent(t).ok("start_session", map[string]any{})["decisions"].(map[string]any)
	if len(d["pages"].([]any)) != 20 || d["total"] != 21.0 {
		t.Errorf("%d listed, total %v", len(d["pages"].([]any)), d["total"])
	}
}

// propose_rules always waits for the person, and there is nothing to apply.
func TestProposeRulesOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	if got := a.session.InitializeResult().Instructions; !strings.Contains(got, "you may propose one with propose_rules, with your reason") {
		t.Errorf("instructions: %q", got)
	}
	_, text, refused := a.call("propose_rules", map[string]any{"name": "mine", "text": "# Mine\n- one\n", "reason": "it helps"})
	if !refused || !strings.Contains(text, "approval_needed") || !strings.Contains(text, "there is nothing for you to apply") ||
		strings.Contains(text, "then apply it") || !strings.Contains(text, "on for no agent until the person turns it on") {
		t.Errorf("propose: %s", text)
	}
	if _, text, refused := a.call("apply_approval", map[string]any{"request": 1}); !refused || !strings.Contains(text, "not_approved") {
		t.Errorf("apply: %s", text)
	}
	if p, err := f.store.Approval(1); err != nil || !strings.Contains(p.Change, `"rules_text":"# Mine\n- one\n"`) ||
		!strings.Contains(p.Change, `"why":"it helps"`) {
		t.Errorf("stored: %+v, %v", p, err)
	}
	if _, text, refused := a.call("propose_rules", map[string]any{"name": "basics", "text": "# B\n", "reason": "x"}); !refused ||
		!strings.Contains(text, "built-in pack") {
		t.Errorf("built-in: %s", text)
	}
	if packs, _ := f.store.RulePacks(); len(packs) != 0 {
		t.Errorf("saved: %+v", packs)
	}
}

// An old version comes with its own sources (found by a test agent,
// 2026-12-02: REST gave none).
func TestHistoryKeepsSources(t *testing.T) {
	a := start(t).agent(t)
	id := a.ok("create_page", map[string]any{"path": "p", "title": "T", "content": "one",
		"sources": []map[string]any{{"from": "a book", "checked": "2026-12-01"}}})["id"].(string)
	a.ok("update_page", map[string]any{"path": "p", "base_revision": 1, "sources": []map[string]any{{"from": "a person"}}})
	for n, want := range []string{`[{"checked":"2026-12-01","from":"a book"}]`, `[{"from":"a person"}]`} {
		got, _ := json.Marshal(a.ok("page_history", map[string]any{"id": id, "revision": n + 1})["sources"])
		if string(got) != want {
			t.Errorf("revision %d: sources %s, want %s", n+1, got, want)
		}
	}
}

// page_history given a path says it takes the ID, and names it.
func TestHistoryGivenAPath(t *testing.T) {
	a := start(t).agent(t)
	id := a.ok("create_page", map[string]any{"path": "test/notes", "title": "T", "content": "one"})["id"].(string)
	if _, text, refused := a.call("page_history", map[string]any{"id": "test/notes"}); !refused || !strings.Contains(text, "which is "+id) {
		t.Errorf("by path: %v %q", refused, text)
	}
}

// counting is a client transport that counts, in characters, everything the
// agent sends and everything it reads back.
type counting struct {
	next          http.RoundTripper
	mu            sync.Mutex
	sent, receive int64
}

func (c *counting) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.sent += int64(utf8.RuneCount(data))
		c.mu.Unlock()
		r = r.Clone(r.Context())
		r.Body = io.NopCloser(bytes.NewReader(data))
	}
	response, err := c.next.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.receive += int64(utf8.RuneCount(data))
	c.mu.Unlock()
	response.Body = io.NopCloser(bytes.NewReader(data))
	return response, nil
}

// The token meter counts MCP too, at the same front door as REST: what the
// agent's MCP client sent and read, to the character.
func TestTokenMeterCountsMCP(t *testing.T) {
	f := start(t)
	traffic := &counting{next: bearer(f.token)}
	client := sdk.NewClient(&sdk.Implementation{Name: "test-agent", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &sdk.StreamableClientTransport{
		Endpoint: f.url + "/mcp", HTTPClient: &http.Client{Transport: traffic},
		DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := agent{t, session}
	a.ok("create_page", map[string]any{"path": "aves/ñandú", "title": "Ñandú", "content": "El ñandú corre."})
	if got := a.ok("read_page", map[string]any{"path": "aves/ñandú"}); got["content"] != "El ñandú corre." {
		t.Errorf("read: %v", got)
	}
	session.Close()

	// The server counts after its reply is sent, so give it a moment.
	var got []store.MeterDay
	for range 100 {
		if got, err = f.store.Meter(1); err != nil {
			t.Fatal(err)
		}
		traffic.mu.Lock()
		done := len(got) == 1 && got[0].CharsIn == traffic.sent && got[0].CharsOut == traffic.receive
		traffic.mu.Unlock()
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("meter = %+v, want tester with %d in and %d out", got, traffic.sent, traffic.receive)
}

// A line on 5 or more pages reaches agents once, in boilerplate, with how
// many pages and only the first 3 of them (M13).
func TestTidyBoilerplateOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	banner := "This page was brought in from the old wiki and may be out of date."
	for i := range 6 {
		var own []string
		for k := range 30 {
			own = append(own, fmt.Sprintf("p%dw%d", i, k))
		}
		a.ok("create_page", map[string]any{"path": fmt.Sprintf("import/%d", i), "title": "T", "content": strings.Join(own, " ") + ".\n\n" + banner})
	}
	got := a.ok("tidy_check", nil)
	b := got["boilerplate"].([]any)
	if len(b) != 1 || got["boilerplate_total"] != 1.0 || len(got["facts_twice"].([]any)) != 0 {
		t.Fatalf("report: %v", got)
	}
	line := b[0].(map[string]any)
	var examples []string
	for _, p := range line["examples"].([]any) {
		examples = append(examples, p.(map[string]any)["path"].(string))
	}
	if line["pages_total"] != 6.0 || fmt.Sprint(examples) != "[import/0 import/1 import/2]" || line["wording"] != banner || line["wordings_total"] != 1.0 {
		t.Errorf("boilerplate: %v", line)
	}
}

// A folder where most pages are orphans reaches agents as one entry of
// orphan_folders, with 3 of its pages; orphans_total still counts every page.
func TestTidyOrphanFolderOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	for i := range 11 {
		a.ok("create_page", map[string]any{"path": fmt.Sprintf("old/%02d", i), "title": "T", "content": fmt.Sprintf("Page %d.", i)})
	}
	// One page of the folder is linked, from a page at the top: 10 of its 11
	// pages are orphans, and the hub is an orphan alone.
	a.ok("create_page", map[string]any{"path": "hub", "title": "Hub", "content": "See [the last](/old/10)."})
	got := a.ok("tidy_check", nil)
	folders := got["orphan_folders"].([]any)
	if len(folders) != 1 || got["orphan_folders_total"] != 1.0 || len(got["orphans"].([]any)) != 1 || got["orphans_alone_total"] != 1.0 ||
		got["orphans_total"] != 11.0 {
		t.Fatalf("report: %v", got)
	}
	folder := folders[0].(map[string]any)
	var examples []string
	for _, p := range folder["examples"].([]any) {
		examples = append(examples, p.(map[string]any)["path"].(string))
	}
	if folder["folder"] != "old" || folder["orphans"] != 10.0 || folder["pages"] != 11.0 || fmt.Sprint(examples) != "[old/00 old/01 old/02]" {
		t.Errorf("folder: %v", folder)
	}
}

// The tidy-up check over MCP (M12): the same findings as over REST, read-only,
// for a key that can read pages; refused without that right, and while the
// brake has paused the agent or the kill switch is on.
func TestTidyOverMCP(t *testing.T) {
	f := start(t)
	a := f.agent(t)
	base := "The nightly backup runs at two and copies the data folder to the second disk every night.\n" +
		"If it fails, the health page shows the error the next morning, with what went wrong.\n" +
		"To run it again by hand, stop the timer, run the backup command, and check the log afterwards."
	fact := "The nightly backup keeps fourteen copies and removes older ones only after a new one is checked."
	a.ok("create_page", map[string]any{"path": "backup/restart", "title": "Restart", "content": base})
	a.ok("create_page", map[string]any{"path": "notes/copy", "title": "Restart", "content": base + "\nOne more line about the second disk."})
	a.ok("create_page", map[string]any{"path": "disks", "title": "Disks", "content": "The second disk was replaced in November.\n" + fact +
		"\nSee [the restart](/backup/restart).", "sources": []map[string]any{{"from": "the manual", "checked": "2020-01-01"}}})
	a.ok("create_page", map[string]any{"path": "checklist", "title": "Checklist", "content": "Update the system on Sundays and reboot if the kernel changed.\n" + fact})
	a.ok("add_todo", map[string]any{"title": "Not stale yet"})
	stale := a.ok("add_todo", map[string]any{"title": "Old work"})
	backdateTodo(t, f.dir, stale["id"], 40)

	got := a.ok("tidy_check", nil)
	var orphans []string
	for _, o := range got["orphans"].([]any) {
		orphans = append(orphans, o.(map[string]any)["path"].(string))
	}
	near := got["near_copies"].([]any)
	facts := got["facts_twice"].([]any)
	old := got["old_sources"].([]any)
	if fmt.Sprint(orphans) != "[notes/copy disks checklist]" || got["orphans_total"] != 3.0 || len(near) != 1 || len(facts) != 1 || len(old) != 1 {
		t.Fatalf("report: %v", got)
	}
	if n := near[0].(map[string]any); n["a"].(map[string]any)["path"] != "backup/restart" || n["by_words"] != true || n["by_meaning"] != false {
		t.Errorf("near copy: %v", n)
	}
	if fa := facts[0].(map[string]any); fmt.Sprint(fa["wordings"]) != "["+fact+"]" || fa["wordings_total"] != 1.0 || fa["least_alike"] != 1.0 ||
		len(fa["pages"].([]any)) != 2 || fa["pages"].([]any)[1].(map[string]any)["path"] != "disks" {
		t.Errorf("fact: %v", fa)
	}
	if b := got["boilerplate"].([]any); len(b) != 0 || got["boilerplate_total"] != 0.0 || got["boilerplate_at"] != 5.0 {
		t.Errorf("boilerplate: %v of %v at %v", b, got["boilerplate_total"], got["boilerplate_at"])
	}
	if o := old[0].(map[string]any); fmt.Sprint(o["source"]) != "map[checked:2020-01-01 from:the manual]" || o["days"].(float64) < 2000 {
		t.Errorf("old source: %v", o)
	}
	if s := got["stale_todos"].([]any); len(s) != 1 || s[0].(map[string]any)["title"] != "Old work" || s[0].(map[string]any)["days"] != 40.0 ||
		got["stale_todos_total"] != 1.0 || got["todo_stale_days"] != 30.0 || got["source_max_age_days"] != 180.0 ||
		got["near_copy_at"] != 0.5 || got["fact_twice_at"] != 0.7 || got["alike_at"] != 0.9 || got["by_meaning"] != false ||
		!strings.HasPrefix(got["note"].(string), "This only reports: Fipni changed nothing.") || got["dismissed"] != 0.0 {
		t.Errorf("report: %v", got)
	}

	// A warning the person dismissed is in no list and no total; agents see
	// only the count.
	checklist, err := f.store.Get("checklist")
	if err != nil {
		t.Fatal(err)
	}
	dismissByHand(t, f.dir, core.OrphanCode(checklist.Record), checklist.Hash)
	got = a.ok("tidy_check", nil)
	if o := got["orphans"].([]any); len(o) != 2 || got["orphans_total"] != 2.0 || got["dismissed"] != 1.0 {
		t.Errorf("after dismissing: %v of %v, dismissed %v", o, got["orphans_total"], got["dismissed"])
	}

	code, _, err := core.Invite(f.store.Access, store.Person, "names", time.Hour, false, []string{core.RightSecretNames})
	if err != nil {
		t.Fatal(err)
	}
	tester := f.token
	if _, f.token, err = f.service.Join(code); err != nil {
		t.Fatal(err)
	}
	if _, text, refused := f.agent(t).call("tidy_check", nil); !refused || !strings.HasPrefix(text, "no_right") {
		t.Errorf("a key without pages-read: refused %v, %q", refused, text)
	}
	f.token = tester

	if _, _, err := f.store.Stop("tester", store.Brake); err != nil {
		t.Fatal(err)
	}
	if _, text, refused := a.call("tidy_check", nil); !refused || !strings.Contains(text, "Service Unavailable") { // 503: the front door; the reason is checked over REST
		t.Errorf("paused, but: refused %v, %q", refused, text)
	}
	if err := f.store.Resume("tester"); err != nil {
		t.Fatal(err)
	}
	a.ok("tidy_check", nil)
	if _, _, err := f.store.Stop("", store.Person); err != nil {
		t.Fatal(err)
	}
	if _, text, refused := a.call("tidy_check", nil); !refused || !strings.Contains(text, "Service Unavailable") {
		t.Errorf("stopped, but: refused %v, %q", refused, text)
	}
	if err := f.store.Resume(""); err != nil {
		t.Fatal(err)
	}

	// In Spanish, the note is in Spanish.
	if got := startIn(t, "es").agent(t).ok("tidy_check", nil); !strings.HasPrefix(got["note"].(string), "Esto solo informa") {
		t.Errorf("es: %v", got["note"])
	}
}

// backdateTodo makes a to-do look last changed days ago, straight in a test
// database: no route can, and the tidy-up check lists stale ones.
// dismissByHand saves a dismissal straight into the test's database, as
// "fipni tidy dismiss" would: the person's functions are kept out of this
// package, tests included (TestNoAgentDoorUsesThePersonsViews).
func dismissByHand(t *testing.T, dir, code, fingerprints string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO tidy_dismissed (code, kind, about, fingerprints, dismissed) VALUES (?, 'orphan', '', ?, 0)",
		code, fingerprints); err != nil {
		t.Fatal(err)
	}
}

func backdateTodo(t *testing.T, dir string, id any, days int) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE todos SET updated = ? WHERE id = ?", time.Now().AddDate(0, 0, -days).UnixNano(), id); err != nil {
		t.Fatal(err)
	}
}

// isReplaced reports whether a page in a reply says it was replaced, and by
// which page.
func isReplaced(page any, day, newer string) bool {
	r, _ := page.(map[string]any)["replaced"].(map[string]any)
	return len(r) == 2 && r["day"] == day && r["newer_page"] == newer
}

// M14: an agent that looks for an old decision is told which page replaced it,
// when it searches, reads the page or starts a session; and every agent is
// told how to mark one.
func TestReplacedPageOverMCP(t *testing.T) {
	a := start(t).agent(t)
	got := a.session.InitializeResult().Instructions
	for _, want := range []string{"do not delete it: leave the old words", "**Replaced 2026-12-19:** [the new times](/backups/times)",
		"read its newer_page instead"} {
		if !strings.Contains(got, want) {
			t.Errorf("instructions do not say %q", want)
		}
	}
	a.ok("create_page", map[string]any{"path": "d/new", "title": "Port", "content": "Port 9000.", "tags": []string{"decision"}})
	a.ok("create_page", map[string]any{"path": "d/old", "title": "Port", "content": "**Replaced 2026-01-05:** [new](/d/new)\n\nPort 8000.",
		"tags": []string{"decision"}})
	a.ok("create_page", map[string]any{"path": "m/old", "title": "M", "content": "**Replaced:** [new](/nowhere)", "tags": []string{"mistake"}})
	if got := a.ok("read_page", map[string]any{"path": "d/old"}); !isReplaced(got, "2026-01-05", "d/new") || len(got["warnings"].([]any)) != 0 {
		t.Errorf("read: %v", got)
	}
	if got := a.ok("read_page", map[string]any{"path": "m/old"}); !isReplaced(got, "", "") {
		t.Errorf("a bad mark: %v", got)
	}
	if got := a.ok("read_page", map[string]any{"path": "d/new"}); got["replaced"] != nil {
		t.Errorf("the newer page: %v", got)
	}
	session := a.ok("start_session", map[string]any{})
	for name, list := range map[string][]any{
		"search":    a.ok("search", map[string]any{"query": "port"})["results"].([]any),
		"decisions": session["decisions"].(map[string]any)["pages"].([]any),
	} {
		if len(list) != 2 {
			t.Fatalf("%s: %v", name, list)
		}
		for _, p := range list {
			if path := p.(map[string]any)["path"]; path == "d/old" && !isReplaced(p, "2026-01-05", "d/new") || path == "d/new" && p.(map[string]any)["replaced"] != nil {
				t.Errorf("%s: %v", name, p)
			}
		}
	}
	if m := session["mistakes"].(map[string]any)["pages"].([]any); !isReplaced(m[0], "", "") {
		t.Errorf("mistakes: %v", m)
	}
}

// M14 step 4: a source's quote goes in and comes back in one line, also with an
// old version and in the list of old sources; leaving it out of a change warns.
func TestQuotesOverMCP(t *testing.T) {
	a := start(t).agent(t)
	if got := a.session.InitializeResult().Instructions; !strings.Contains(got, "those words as the source's quote") || !strings.Contains(got, "send its quote along") {
		t.Errorf("instructions: %q", got)
	}
	id := a.ok("create_page", map[string]any{"path": "p", "title": "T", "content": "",
		"sources": []map[string]any{{"from": "a book", "checked": "2020-01-01", "quote": "one\ntwo"}}})["id"].(string)
	const source = `{"checked":"2020-01-01","from":"a book","quote":"one two"}`
	if got, _ := json.Marshal(a.ok("read_page", map[string]any{"path": "p"})["sources"]); string(got) != "["+source+"]" {
		t.Errorf("sources: %s", got)
	}
	old := a.ok("tidy_check", map[string]any{})["old_sources"].([]any)
	if len(old) != 1 {
		t.Fatalf("old sources: %v", old)
	}
	if got, _ := json.Marshal(old[0].(map[string]any)["source"]); string(got) != source {
		t.Errorf("the old source: %s", got)
	}
	got := a.ok("update_page", map[string]any{"path": "p", "base_revision": 1, "sources": []map[string]any{{"from": "a book", "checked": "2026-12-19"}}})
	if text, _ := json.Marshal(got["warnings"]); strings.Count(string(text), "Source 1 had a quote") != 1 {
		t.Errorf("warnings: %s", text)
	}
	if got, _ := json.Marshal(a.ok("page_history", map[string]any{"id": id, "revision": 1})["sources"]); string(got) != "["+source+"]" {
		t.Errorf("the version before: %s", got)
	}
}

// M14 step 5: over MCP, a quote that is not on the page it names is saved, with
// a warning, and the tidy-up check lists it.
func TestMissingQuotesOverMCP(t *testing.T) {
	a := start(t).agent(t)
	if got := a.ok("tidy_check", nil); len(got["missing_quotes"].([]any)) != 0 || got["missing_quotes_total"] != 0.0 {
		t.Errorf("none yet: %v", got)
	}
	a.ok("create_page", map[string]any{"path": "gone", "title": "T", "content": "It was here."})
	a.ok("delete_page", map[string]any{"path": "gone", "base_revision": 1})
	a.ok("create_page", map[string]any{"path": "times", "title": "T", "content": "The backup runs at 03:00."})
	got := a.ok("create_page", map[string]any{"path": "p", "title": "T", "content": "", "sources": []map[string]any{
		{"from": "/times", "quote": "runs at 03:00"}, {"from": "/times", "checked": "2026-12-01", "quote": "runs at 02:00"}, {"from": "/gone", "quote": "It was here."}}})
	if text, _ := json.Marshal(got["warnings"]); len(got["warnings"].([]any)) != 2 || !strings.Contains(string(text), "Source 2: its quote is not on the page") ||
		!strings.Contains(string(text), "Source 3: the page") {
		t.Errorf("warnings: %s", text)
	}
	report := a.ok("tidy_check", nil)
	list := report["missing_quotes"].([]any)
	if len(list) != 2 || report["missing_quotes_total"] != 2.0 {
		t.Fatalf("missing quotes: %v of %v", list, report["missing_quotes_total"])
	}
	for i, want := range []string{`false {"checked":"2026-12-01","from":"/times","quote":"runs at 02:00"}`, `true {"from":"/gone","quote":"It was here."}`} {
		q := list[i].(map[string]any)
		source, _ := json.Marshal(q["source"])
		if got := fmt.Sprintf("%v %s", q["in_trash"], source); got != want || q["page"].(map[string]any)["path"] != "p" {
			t.Errorf("missing quote %d: %s, %v", i, got, q["page"])
		}
	}
}
