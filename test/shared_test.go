package test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type keyed string // an agent's key, sent with each request

func (k keyed) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(k))
	return http.DefaultTransport.RoundTrip(r)
}

// Both doors tell an agent the same folders at its session start, as they are
// at that moment: the person shares one with "fipni share" while the server
// runs, and takes it back. With none, the list is there and empty.
func TestBothDoorsListTheSharedFolders(t *testing.T) {
	fipni, dir := build(t), dataDir(t)
	server := start(t, fipni, dir)
	if _, err := join(fipni, server.url, invite(t, fipni, dir, "bob"), dir+".bob-key"); err != nil {
		t.Fatal(err)
	}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test-agent", Version: "1"}, nil).Connect(context.Background(),
		&sdk.StreamableClientTransport{Endpoint: server.url + "/mcp", HTTPClient: &http.Client{Transport: keyed(server.token)},
			DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	// The instructions say what the list is for, and what it does not open.
	for _, want := range []string{"start_session lists them in shared_folders", "Trashing, moving or bringing back another agent's page still needs approval there"} {
		if !strings.Contains(session.InitializeResult().Instructions, want) {
			t.Errorf("the instructions do not say %q", want)
		}
	}

	check := func(when, want string) {
		t.Helper()
		status, rest, err := server.request("GET", "/api/v1/start", nil)
		if err != nil || status != 200 {
			t.Fatalf("REST: %d %v", status, err)
		}
		result, err := session.CallTool(context.Background(), &sdk.CallToolParams{Name: "start_session"})
		if err != nil || result.IsError {
			t.Fatalf("MCP: %v %+v", err, result)
		}
		data, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var mcp map[string]any
		if err := json.Unmarshal(data, &mcp); err != nil {
			t.Fatal(err)
		}
		for door, reply := range map[string]map[string]any{"REST": rest, "MCP": mcp} {
			// An empty list prints as [], a missing or null one as <nil>.
			if got := fmt.Sprint(reply["shared_folders"]); got != want {
				t.Errorf("%s, %s: %s, want %s", door, when, got, want)
			}
		}
	}
	share := func(args ...string) {
		t.Helper()
		if out, err := command(fipni, append([]string{"share", "--data", dir}, args...)...); err != nil {
			t.Fatalf("share %v: %v %s", args, err, out)
		}
	}
	check("with none", "[]")
	share("on", "games/one", "tester")
	share("on", "garden/", "tester")
	share("on", "bobs", "bob")
	check("with two", "[games/one garden]")
	share("off", "games/one", "tester")
	check("after one is taken back", "[garden]")
}
