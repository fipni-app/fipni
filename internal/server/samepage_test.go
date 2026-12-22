package server_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/server"
	"github.com/fipni-app/fipni/internal/store"
)

// Requests about one path, sent at once through the front door over real
// connections, many times over: alice edits her page and moves it away, while
// bob keeps asking to bring his own page back to that path. Whatever order they
// run in, each change is saved on the page its rules were checked on, so bob's
// page keeps his text and stays his. check.sh runs it under the race detector.
//
// By default it tries 30 times, in about a second. FIPNI_TEST_TRIES sets how
// many, as for the same test straight in the program (internal/core).
func TestRequestsAtOnceThroughTheDoorAreEachForTheirOwnPage(t *testing.T) {
	tries := 30
	if given := os.Getenv("FIPNI_TEST_TRIES"); given != "" {
		n, err := strconv.Atoi(given)
		if err != nil || n < 1 {
			t.Fatalf("FIPNI_TEST_TRIES=%q", given)
		}
		tries = n
	}
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	settings := config.Default()
	settings.BrakeWindow = "off"
	service := core.New(s, settings)
	keys := map[string]string{}
	for _, name := range []string{"alice", "bob"} {
		if _, keys[name], err = service.Join(invite(t, s, name)); err != nil {
			t.Fatal(err)
		}
	}
	door := httptest.NewServer(server.New(service, i18n.New("en"), slog.New(slog.NewTextHandler(io.Discard, nil)), "test", nil))
	t.Cleanup(door.Close)
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 8}, Timeout: 30 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	send := func(who, method, target, body string) int {
		r, err := http.NewRequest(method, door.URL+target, strings.NewReader(body))
		if err != nil {
			t.Error(err)
			return 0
		}
		r.Header.Set("Authorization", "Bearer "+keys[who])
		r.Header.Set("Content-Type", "application/json")
		reply, err := client.Do(r)
		if err != nil {
			t.Error(err)
			return 0
		}
		io.Copy(io.Discard, reply.Body)
		reply.Body.Close()
		return reply.StatusCode
	}

	arrived := 0
	for i := range tries {
		at := fmt.Sprintf("notes/p%d", i)
		if code := send("alice", "POST", "/api/v1/pages", fmt.Sprintf(`{"path":%q,"title":"T","content":"alice's text"}`, at)); code != http.StatusCreated {
			t.Fatalf("alice's page: %d", code)
		}
		bobs, err := service.Create("bob", core.NewPage{Path: fmt.Sprintf("bobs/p%d", i), Title: "T", Content: "bob's text"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Delete("bob", bobs.Path, 1); err != nil {
			t.Fatal(err)
		}
		var together sync.WaitGroup
		go1 := make(chan struct{})
		for _, request := range []func(){
			func() {
				send("alice", "PUT", "/api/v1/pages/"+at, `{"base_revision":1,"content":"alice's new text","owner":"alice"}`)
			},
			func() {
				send("alice", "POST", "/api/v1/move/"+at, fmt.Sprintf(`{"base_revision":1,"new_path":"away/p%d"}`, i))
			},
			func() {
				// bob keeps asking while a page is still at the path.
				for range 50 {
					if send("bob", "POST", "/api/v1/trash/"+bobs.ID+"/restore", fmt.Sprintf(`{"path":%q}`, at)) != http.StatusConflict {
						return
					}
				}
			},
		} {
			together.Add(1)
			go func() {
				defer together.Done()
				<-go1
				request()
			}()
		}
		close(go1)
		together.Wait()

		now, err := s.PageRecord(bobs.ID)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := s.Revision(bobs.ID, now.Revision)
		if err != nil {
			t.Fatal(err)
		}
		if now.Revision != 1 || now.Owner != "bob" || now.UpdatedBy != "bob" || saved.Content != "bob's text" {
			t.Fatalf("try %d: bob's page is now %+v with the text %q", i+1, now, saved.Content)
		}
		if !now.Deleted() && now.Path == at {
			arrived++
		}
	}
	t.Logf("%d tries; bob's page arrived at the path in %d of them", tries, arrived)
}
