package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
)

// fake is a stand-in model server. By default it answers like LM Studio:
// one list per text, each made from the text, in order; answer can change
// that for one test. It keeps every request. The question how much the model
// reads at once (/api/show) is kept apart, and answered by show, or with a 404
// as by most servers.
type fake struct {
	server   *httptest.Server
	mu       sync.Mutex
	requests []request
	answer   func(w http.ResponseWriter, model string, input []string)
	asked    []string // the bodies sent to /api/show
	show     http.HandlerFunc
}

type request struct {
	method, path, contentType string
	model                     string
	input                     []string
}

func newFake(t *testing.T) *fake {
	t.Helper()
	f := &fake{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		data, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/api/show" {
			f.mu.Lock()
			f.asked = append(f.asked, r.Method+" "+string(data))
			show := f.show
			f.mu.Unlock()
			if show == nil {
				show = http.NotFound
			}
			show(w, r)
			return
		}
		json.Unmarshal(data, &body)
		f.mu.Lock()
		f.requests = append(f.requests, request{r.Method, r.URL.Path, r.Header.Get("Content-Type"), body.Model, body.Input})
		answer := f.answer
		f.mu.Unlock()
		if answer != nil {
			answer(w, body.Model, body.Input)
			return
		}
		writeAnswer(w, body.Model, body.Input, nil)
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fake) sent() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]request(nil), f.requests...)
}

func (f *fake) questions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asked...)
}

// numbersFor makes a text's list: its length and a count of a few letters,
// so that texts differ and the same text always gives the same list.
func numbersFor(text string) []float64 {
	return []float64{float64(len(text)), float64(strings.Count(text, "a")), float64(strings.Count(text, "e")) + 1}
}

// writeAnswer answers in the OpenAI shape; order, if given, lists which
// text each item is for, in the order written.
func writeAnswer(w http.ResponseWriter, model string, input []string, order []int) {
	if order == nil {
		for i := range input {
			order = append(order, i)
		}
	}
	type item struct {
		Object    string    `json:"object"`
		Embedding []float64 `json:"embedding"`
		Index     int       `json:"index"`
	}
	items := []item{}
	for _, i := range order {
		items = append(items, item{"embedding", numbersFor(input[i]), i})
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": items, "model": model,
		"usage": map[string]int{"prompt_tokens": 0, "total_tokens": 0}})
}

func client(t *testing.T, address, model string) *Client {
	t.Helper()
	c := New(config.Config{AIURL: address, AIModel: model})
	if c == nil {
		t.Fatal("no client with the helper on")
	}
	return c
}

func TestOffMeansNoClient(t *testing.T) {
	if New(config.Default()) != nil {
		t.Error("a client with the helper off")
	}
	if New(config.Config{AIModel: "kept-but-off"}) != nil {
		t.Error("a client with only a model named")
	}
}

// The request is the OpenAI-style one, with nomic's prefixes for a nomic
// model and none for others; the answer comes back in the texts' order.
func TestRequestAndPrefixes(t *testing.T) {
	f := newFake(t)
	ctx := context.Background()
	const nomic = "text-embedding-nomic-embed-text-v1.5@q8_0"
	c := client(t, f.server.URL+"/", nomic)
	if !c.Prefixed() || c.Model() != nomic+" (prefixes search_document: search_query:)" || c.Address() != f.server.URL || c.Name() != nomic {
		t.Errorf("prefixed %v, model %q, address %q", c.Prefixed(), c.Model(), c.Address())
	}
	got, err := c.Documents(ctx, []string{"a page about backups", "another page"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Query(ctx, "restart the backup"); err != nil {
		t.Fatal(err)
	}
	sent := f.sent()
	if len(sent) != 2 {
		t.Fatalf("%d requests", len(sent))
	}
	if r := sent[0]; r.method != "POST" || r.path != "/v1/embeddings" || r.contentType != "application/json" || r.model != nomic ||
		strings.Join(r.input, "|") != "search_document: a page about backups|search_document: another page" {
		t.Errorf("documents request: %+v", r)
	}
	if r := sent[1]; strings.Join(r.input, "|") != "search_query: restart the backup" {
		t.Errorf("query request: %+v", r)
	}
	want, _ := unit(numbersFor("search_document: a page about backups"))
	if len(got) != 2 || fmt.Sprint(got[0]) != fmt.Sprint(want) {
		t.Errorf("numbers: %v, want first %v", got, want)
	}

	other := client(t, f.server.URL, "some-other-embedder")
	if other.Prefixed() || other.Model() != "some-other-embedder" {
		t.Errorf("other model: prefixed %v, %q", other.Prefixed(), other.Model())
	}
	if _, err := other.Documents(ctx, []string{"plain"}); err != nil {
		t.Fatal(err)
	}
	if r := f.sent()[2]; strings.Join(r.input, "|") != "plain" {
		t.Errorf("a prefix for another model: %q", r.input)
	}
}

// Answers in another order are put back in the texts' order, and many texts
// go in batches of MaxBatch.
func TestOrderAndBatches(t *testing.T) {
	f := newFake(t)
	f.answer = func(w http.ResponseWriter, model string, input []string) {
		order := []int{}
		for i := len(input) - 1; i >= 0; i-- {
			order = append(order, i)
		}
		writeAnswer(w, model, input, order)
	}
	c := client(t, f.server.URL, "m")
	texts := []string{}
	for i := range 130 {
		texts = append(texts, strings.Repeat("a", i+1))
	}
	got, err := c.Documents(context.Background(), texts)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 130 {
		t.Fatalf("%d lists", len(got))
	}
	for i, text := range texts {
		if want, _ := unit(numbersFor(text)); fmt.Sprint(got[i]) != fmt.Sprint(want) {
			t.Fatalf("text %d got another text's numbers", i)
		}
	}
	if sizes := fmt.Sprint(len(f.sent()[0].input), len(f.sent()[1].input), len(f.sent()[2].input)); len(f.sent()) != 3 || sizes != "64 64 2" {
		t.Errorf("%d requests, sizes %s", len(f.sent()), sizes)
	}
}

// Nothing is sent when a text is empty or too long: Fipni never lets the
// model cut a text without saying so.
func TestTextsCheckedBeforeSending(t *testing.T) {
	f := newFake(t)
	c := client(t, f.server.URL, "m")
	ctx := context.Background()
	if _, err := c.Documents(ctx, []string{"fine", "  \n"}); !errors.Is(err, ErrTextEmpty) {
		t.Errorf("empty: %v", err)
	}
	if _, err := c.Query(ctx, ""); !errors.Is(err, ErrTextEmpty) {
		t.Errorf("empty query: %v", err)
	}
	long := strings.Repeat("é", MaxText+1) // characters, not bytes
	if _, err := c.Documents(ctx, []string{"fine", long}); err == nil || !strings.Contains(err.Error(), "4001 characters") {
		t.Errorf("too long: %v", err)
	}
	if len(f.sent()) != 0 {
		t.Errorf("%d requests sent", len(f.sent()))
	}
	if _, err := c.Documents(ctx, []string{strings.Repeat("é", MaxText)}); err != nil {
		t.Errorf("exactly MaxText characters: %v", err)
	}
}

// A model's name from the server goes into the message only up to a point: it
// could be of any length.
func TestALongModelNameIsCut(t *testing.T) {
	f := newFake(t)
	for name, want := range map[string]string{
		strings.Repeat("é", 200):                strings.Repeat("é", 200),
		strings.Repeat("é", 201):                strings.Repeat("é", 200) + "…",
		strings.Repeat("a very long name", 1e5): strings.Repeat("a very long name", 13)[:200] + "…",
	} {
		f.answer = func(w http.ResponseWriter, _ string, input []string) { writeAnswer(w, name, input, nil) }
		_, err := client(t, f.server.URL, "the model").Documents(context.Background(), []string{"a page"})
		if err == nil || !strings.Contains(err.Error(), `answered with the model "`+want+`", not "the model"`) {
			t.Errorf("a name of %d bytes: a message of %d", len(name), len(fmt.Sprint(err)))
		}
	}
}

// LM Studio answers a wrong model name with the model it has loaded: those
// numbers are refused.
func TestWrongModelRefused(t *testing.T) {
	f := newFake(t)
	f.answer = func(w http.ResponseWriter, _ string, input []string) {
		writeAnswer(w, "text-embedding-nomic-embed-text-v1.5@q4_k_m", input, nil)
	}
	c := client(t, f.server.URL, "text-embedding-nomic-embed-text-v1.5@q8_0")
	_, err := c.Documents(context.Background(), []string{"a page"})
	if err == nil || !strings.Contains(err.Error(), `answered with the model "text-embedding-nomic-embed-text-v1.5@q4_k_m", not "text-embedding-nomic-embed-text-v1.5@q8_0"`) {
		t.Errorf("wrong model: %v", err)
	}
	if es := i18n.New(i18n.Spanish).Error(err); !strings.Contains(es, "respondió con el modelo") {
		t.Errorf("in Spanish: %s", es)
	}
}

// Every way an answer can be wrong is refused with its own error, never
// used in part. Each case checks which error, so that one check standing in
// for another (with a misleading message) is noticed.
func TestBadAnswersRefused(t *testing.T) {
	type item map[string]any
	one := func(index any, numbers ...float64) item {
		if index == nil {
			return item{"embedding": numbers}
		}
		return item{"embedding": numbers, "index": index}
	}
	answers := []struct {
		name  string
		items []item
		want  string
	}{
		{"none at all", []item{}, "sent 0 results for 2 texts"},
		{"one too few", []item{one(0, 1, 2)}, "sent 1 results for 2 texts"},
		{"one too many", []item{one(0, 1), one(1, 1), one(2, 1)}, "sent 3 results for 2 texts"},
		{"an index twice", []item{one(0, 1), one(0, 1)}, ErrIndex.Error()},
		{"an index out of range", []item{one(0, 1), one(2, 1)}, ErrIndex.Error()},
		{"a negative index", []item{one(0, 1), one(-1, 1)}, ErrIndex.Error()},
		{"no index", []item{one(0, 1), one(nil, 1)}, ErrIndex.Error()},
		{"an empty list", []item{one(0, 1), one(1)}, ErrNumbers.Error()},
		{"all zeros", []item{one(0, 1, 1), one(1, 0, 0)}, ErrNumbers.Error()},
		{"different lengths", []item{one(0, 1, 1), one(1, 1, 1, 1)}, ErrNumbers.Error()},
		{"too large for float32", []item{one(0, 1), one(1, 1e300)}, ErrNumbers.Error()},
	}
	for _, a := range answers {
		f := newFake(t)
		f.answer = func(w http.ResponseWriter, model string, input []string) {
			json.NewEncoder(w).Encode(map[string]any{"model": model, "data": a.items})
		}
		got, err := client(t, f.server.URL, "m").Documents(context.Background(), []string{"one", "two"})
		if err == nil || !strings.Contains(err.Error(), a.want) {
			t.Errorf("%s: got %v, %v; want %q", a.name, got, err, a.want)
		}
	}

	for _, a := range []struct {
		name  string
		write func(w http.ResponseWriter)
		want  string
	}{
		{"not JSON", func(w http.ResponseWriter) { io.WriteString(w, "<html>hello</html>") }, ErrUnreadable.Error()},
		{"server error", func(w http.ResponseWriter) { http.Error(w, "the model said: a page about backups", 500) }, "status 500"},
		{"model not loaded", func(w http.ResponseWriter) { http.Error(w, `{"error":"no model"}`, 404) }, "status 404"},
		{"too big", func(w http.ResponseWriter) {
			io.WriteString(w, `{"model":"m","data":[{"index":0,"embedding":[`)
			io.WriteString(w, strings.Repeat("0.1,", maxAnswer/4))
			io.WriteString(w, `1]}]}`)
		}, "sent more than 32 MB"},
	} {
		f := newFake(t)
		f.answer = func(w http.ResponseWriter, _ string, _ []string) { a.write(w) }
		_, err := client(t, f.server.URL, "m").Documents(context.Background(), []string{"one"})
		if err == nil || !strings.Contains(err.Error(), a.want) {
			t.Errorf("%s: %v; want %q", a.name, err, a.want)
		} else if strings.Contains(err.Error(), "a page about backups") {
			t.Errorf("%s: the server's answer text was repeated: %v", a.name, err)
		}
	}
}

// A redirect is not followed: page text goes only to ai_url.
func TestNoRedirects(t *testing.T) {
	elsewhere := newFake(t)
	f := newFake(t)
	f.answer = func(w http.ResponseWriter, _ string, _ []string) {
		w.Header().Set("Location", elsewhere.server.URL+"/v1/embeddings")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}
	_, err := client(t, f.server.URL, "m").Documents(context.Background(), []string{"a private page"})
	if err == nil || !strings.Contains(err.Error(), "status 307") {
		t.Errorf("redirect: %v", err)
	}
	if n := len(elsewhere.sent()); n != 0 {
		t.Errorf("the redirect was followed: %d requests elsewhere", n)
	}
}

// No proxy from the environment is used. Go never proxies requests to this
// computer, so the test looks at the client itself.
func TestNoProxy(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	c := client(t, "http://192.0.2.10:1234", "m")
	transport, ok := c.http.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil {
		t.Errorf("transport %T with a proxy function", c.http.Transport)
	}
}

// A server that does not answer in time, or is not there, gives an error
// that names the address.
func TestNoAnswer(t *testing.T) {
	f := newFake(t)
	release := make(chan struct{})
	f.answer = func(w http.ResponseWriter, _ string, _ []string) { <-release }
	defer close(release)
	c := client(t, f.server.URL, "m")
	c.http.Timeout = 200 * time.Millisecond
	start := time.Now()
	_, err := c.Documents(context.Background(), []string{"one"})
	if err == nil || !strings.Contains(err.Error(), "at "+f.server.URL+" did not answer") || time.Since(start) > 5*time.Second {
		t.Errorf("slow: %v after %v", err, time.Since(start))
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	address := closed.URL
	closed.Close()
	if _, err := client(t, address, "m").Query(context.Background(), "q"); err == nil ||
		!strings.Contains(err.Error(), "at "+address+" did not answer") || strings.Contains(err.Error(), "Post ") {
		t.Errorf("closed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client(t, f.server.URL, "m").Query(ctx, "q"); err == nil {
		t.Error("a cancelled request succeeded")
	}
}

func TestUnitAndSimilarity(t *testing.T) {
	list, ok := unit([]float64{3, 4})
	if !ok || list[0] != 0.6 || list[1] != 0.8 {
		t.Errorf("unit: %v %v", list, ok)
	}
	for _, bad := range [][]float64{nil, {0, 0}, {math.Inf(1)}, {math.NaN()}, {1e39}} {
		if _, ok := unit(bad); ok {
			t.Errorf("%v accepted", bad)
		}
	}
	a, _ := unit([]float64{1, 0})
	b, _ := unit([]float64{1, 1})
	if s := Similarity(a, a); s < 0.9999 {
		t.Errorf("same: %v", s)
	}
	if s := Similarity(a, b); math.Abs(float64(s)-math.Sqrt(0.5)) > 1e-6 {
		t.Errorf("45 degrees: %v", s)
	}
	if s := Similarity(a, []float32{1, 0, 0}); s != 0 {
		t.Errorf("different lengths: %v", s)
	}
}

// ollamaAnswer is the part of an answer from /api/show that counts.
func ollamaAnswer(parameters string, info map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"license": "a long text", "parameters": parameters, "model_info": info})
	}
}

func answers(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, text) }
}

// How much the model reads at once: the smaller of what it was made for and
// what the server gives it. Anything else a server may answer means it does
// not say, and is no error.
func TestModelReads(t *testing.T) {
	nomic := map[string]any{"general.architecture": "nomic-bert", "nomic-bert.context_length": 2048, "other.context_length": 5}
	for _, c := range []struct {
		name string
		show http.HandlerFunc
		want int
	}{
		{"made for less than it is given", ollamaAnswer("num_ctx                        8192", nomic), 2048},
		{"given less than it is made for", ollamaAnswer("temperature 1\nnum_ctx 512\nstop \"num_ctx 9\"", nomic), 512},
		{"only what it is made for", ollamaAnswer("", nomic), 2048},
		{"only what it is given", ollamaAnswer("num_ctx 4096", nil), 4096},
		{"neither", ollamaAnswer("temperature 1", map[string]any{"general.architecture": "x"}), 0},
		{"404", nil, 0},
		{"an error of its own", func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{"model_info":{}}`, 500) }, 0},
		{"a 200 that is an error, as LM Studio gives", answers(`{"error":"Unexpected endpoint or method. (POST /api/show)"}`), 0},
		{"a web page", answers("<!doctype html><p>hello"), 0},
		{"a list", answers(`[1,2]`), 0},
		{"nothing", answers(""), 0},
		{"other kinds of values", answers(`{"parameters":{"num_ctx":7},"model_info":{"general.architecture":7,"7.context_length":7}}`), 0},
		{"a word for a number", answers(`{"parameters":"num_ctx lots","model_info":{"general.architecture":"x","x.context_length":"2048"}}`), 0},
		{"numbers that cannot be", answers(`{"parameters":"num_ctx -1","model_info":{"general.architecture":"x","x.context_length":1e300}}`), 0},
		{"zero and less", answers(`{"parameters":"num_ctx 0","model_info":{"general.architecture":"x","x.context_length":-5}}`), 0},
	} {
		f := newFake(t)
		f.show = c.show
		if got, answered := client(t, f.server.URL, "m").ModelReads(context.Background()); got != c.want || !answered {
			t.Errorf("%s: %d, answered %v; want %d", c.name, got, answered, c.want)
		}
		// Only the model's name is sent, and no text.
		if q := f.questions(); len(q) != 1 || q[0] != `POST {"model":"m"}` || len(f.sent()) != 0 {
			t.Errorf("%s: sent %q and %d other requests", c.name, q, len(f.sent()))
		}
	}

	// A redirect is not followed: the question goes only where the person said.
	elsewhere := newFake(t)
	elsewhere.show = ollamaAnswer("num_ctx 4096", nil)
	f := newFake(t)
	f.show = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.server.URL+"/api/show", http.StatusTemporaryRedirect)
	}
	if got, answered := client(t, f.server.URL, "m").ModelReads(context.Background()); got != 0 || !answered || len(elsewhere.questions()) != 0 {
		t.Errorf("redirect: %d, %v, %d questions elsewhere", got, answered, len(elsewhere.questions()))
	}
}

// No answer at all, or none in time, is not "the server does not say": it is
// worth asking again.
func TestModelReadsWithoutAnAnswer(t *testing.T) {
	old := limitTimeout
	if old > 5*time.Second {
		t.Errorf("the question may take %v", old)
	}
	limitTimeout = 100 * time.Millisecond
	t.Cleanup(func() { limitTimeout = old })
	f := newFake(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	f.show = func(w http.ResponseWriter, r *http.Request) { <-release }
	begin := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second) // so that a failure here is quick
	defer cancel()
	if got, answered := client(t, f.server.URL, "m").ModelReads(ctx); got != 0 || answered {
		t.Errorf("slow: %d, answered %v", got, answered)
	}
	if took := time.Since(begin); took > 3*time.Second {
		t.Errorf("waited %v", took)
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	address := gone.URL
	gone.Close()
	if got, answered := client(t, address, "m").ModelReads(context.Background()); got != 0 || answered {
		t.Errorf("nothing there: %d, answered %v", got, answered)
	}
}
