// Package ai is the optional AI helper (M11): it asks a model server for
// embeddings, lists of numbers that stand for what a text is about, so that
// pages can be found by meaning. It is off unless the person sets ai_url in
// config.json, and nothing else in Fipni needs it to work.
//
// It speaks the OpenAI-style embeddings request (POST /v1/embeddings), which
// LM Studio answers. It sends only to the address the person gave: no proxy,
// no redirects. It never trusts the answer: the model must be the one asked
// for, with one list of numbers per text, all of the same length.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
)

// MaxText is the most characters sent as one text: one piece of a page, with
// its title. A longer page goes in several (chunk.go). A model cuts a text that
// is too long for it without saying so, so a piece has to be short enough for
// the smallest room nomic-embed-text is usually run with, 2,048 tokens;
// MaxTokens is there for text where this many characters is more than that.
const MaxText = 4000

// EnoughTokens is how many tokens a model has to read at once for every chunk
// to count to its end: MaxTokens, with the room that its comment names.
const EnoughTokens = 2048

// MaxBatch is the most texts sent in one request; more go in several.
const MaxBatch = 64

// maxAnswer is the most bytes read from one answer: 64 lists of 4096
// numbers, written out, fit with room to spare.
const maxAnswer = 32 << 20

// Timeout is how long one request may take. The first request can wait for
// the model server to load the model.
const Timeout = 2 * time.Minute

// limitTimeout is how long the question in ModelReads may take. A variable so
// that a test can shorten it.
var limitTimeout = 5 * time.Second

// The prefixes the nomic-embed-text models were trained with: pages are
// "documents", searches are "queries" (the maintainer's choice: added automatically).
const (
	nomicDocument = "search_document: "
	nomicQuery    = "search_query: "
)

// Errors a person may see, on the health page or in the log.
var (
	ErrTextEmpty  = i18n.Err("err_ai_text_empty")
	ErrNumbers    = i18n.Err("err_ai_numbers")
	ErrIndex      = i18n.Err("err_ai_index")
	ErrUnreadable = i18n.Err("err_ai_unreadable")
)

// Client asks the model server for embeddings.
type Client struct {
	address  string // ai_url without a closing "/"
	model    string // ai_model
	document string // what goes before a page's text
	query    string // what goes before a search
	http     *http.Client
}

// New returns a client for the settings, or nil when the helper is off.
func New(settings config.Config) *Client {
	if !settings.AIOn() {
		return nil
	}
	c := &Client{address: settings.AIAddress(), model: settings.AIModel}
	if strings.Contains(strings.ToLower(settings.AIModel), "nomic-embed-text") {
		c.document, c.query = nomicDocument, nomicQuery
	}
	c.http = &http.Client{
		Timeout: Timeout,
		// Page text goes only where the person said: never through a proxy
		// set in the environment, and never on to wherever a redirect
		// points (a redirect is answered as an error).
		Transport: &http.Transport{Proxy: nil, MaxIdleConns: 2, IdleConnTimeout: time.Minute},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return c
}

// Address is where the client sends.
func (c *Client) Address() string { return c.address }

// Name is the model's name, ai_model, without the prefixes.
func (c *Client) Name() string { return c.model }

// Model names what made the numbers: the model, and the prefixes if any.
// Numbers made under another name cannot be compared with these.
func (c *Client) Model() string {
	if c.document == "" {
		return c.model
	}
	return c.model + " (prefixes " + strings.TrimSpace(c.document) + " " + strings.TrimSpace(c.query) + ")"
}

// Prefixed says whether the client adds the model's prefixes.
func (c *Client) Prefixed() bool { return c.document != "" }

// Documents returns one list of numbers for each page text, in order.
func (c *Client) Documents(ctx context.Context, texts []string) ([][]float32, error) {
	return c.embed(ctx, c.document, texts)
}

// Query returns the list of numbers for a search.
func (c *Client) Query(ctx context.Context, text string) ([]float32, error) {
	numbers, err := c.embed(ctx, c.query, []string{text})
	if err != nil {
		return nil, err
	}
	return numbers[0], nil
}

func (c *Client) embed(ctx context.Context, prefix string, texts []string) ([][]float32, error) {
	// Every text is checked before anything is sent.
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			return nil, ErrTextEmpty
		}
		if n := utf8.RuneCountInString(text); n > MaxText {
			return nil, i18n.Err("err_ai_text_long", n, MaxText)
		}
	}
	all := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += MaxBatch {
		batch := texts[start:min(start+MaxBatch, len(texts))]
		input := make([]string, len(batch))
		for i, text := range batch {
			input[i] = prefix + text
		}
		numbers, err := c.request(ctx, input)
		if err != nil {
			return nil, err
		}
		if len(all) > 0 && len(numbers[0]) != len(all[0]) {
			return nil, ErrNumbers
		}
		all = append(all, numbers...)
	}
	return all, nil
}

// StatusError is a model server's answer that was not 200 OK. It keeps the
// status, so that the worker can tell a text the server refused from a server
// in trouble. Its text is the message it holds; Unwrap gives that message as a
// list of one, so that it is still shown in the person's language
// (i18n.Printer.Error shows such a list each in turn).
type StatusError struct {
	Code int
	err  error
}

func (e *StatusError) Error() string   { return e.err.Error() }
func (e *StatusError) Unwrap() []error { return []error{e.err} }

type answer struct {
	Model string `json:"model"`
	Data  []struct {
		Embedding []float64 `json:"embedding"`
		Index     *int      `json:"index"`
	} `json:"data"`
}

// request sends one batch and checks the answer.
func (c *Client) request(ctx context.Context, input []string) ([][]float32, error) {
	body, err := json.Marshal(map[string]any{"model": c.model, "input": input})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.address+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	reply, err := c.http.Do(req)
	if err != nil {
		// The error names the address and what went wrong; it holds no text
		// that was sent.
		return nil, i18n.Err("err_ai_no_answer", c.address, unwrapURL(err))
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		// The answer's text is not shown: a server may repeat what was sent.
		return nil, &StatusError{Code: reply.StatusCode, err: i18n.Err("err_ai_status", c.address, reply.StatusCode)}
	}
	data, err := io.ReadAll(io.LimitReader(reply.Body, maxAnswer+1))
	if err != nil {
		return nil, i18n.Err("err_ai_no_answer", c.address, err)
	}
	if len(data) > maxAnswer {
		return nil, i18n.Err("err_ai_too_big", maxAnswer>>20)
	}
	var got answer
	if err := json.Unmarshal(data, &got); err != nil {
		return nil, ErrUnreadable
	}
	// LM Studio answers a request for a model it does not have with the
	// model it has loaded, and says which in "model" (seen when testing it).
	if got.Model != c.model {
		return nil, i18n.Err("err_ai_wrong_model", short(got.Model), c.model)
	}
	if len(got.Data) != len(input) {
		return nil, i18n.Err("err_ai_count", len(got.Data), len(input))
	}
	numbers := make([][]float32, len(input))
	for _, item := range got.Data {
		if item.Index == nil || *item.Index < 0 || *item.Index >= len(input) {
			return nil, ErrIndex
		}
		list, ok := unit(item.Embedding)
		if !ok {
			return nil, ErrNumbers
		}
		numbers[*item.Index] = list
	}
	for _, list := range numbers {
		// As many results as texts, so an index given twice leaves one out.
		if list == nil {
			return nil, ErrIndex
		}
	}
	for _, list := range numbers {
		if len(list) != len(numbers[0]) {
			return nil, ErrNumbers
		}
	}
	return numbers, nil
}

// ModelReads asks the model server how many tokens the model reads at once.
// What is longer it may cut without saying so, and then the health page would
// claim more than is true. Only the model's name is sent,
// to Ollama's own address for this (/api/show); other servers do not have it.
// LM Studio has one too, but it said 2,048 when the true number was 8,192
// (measured), so it is not asked.
//
// tokens is 0 when the server does not say. answered is false when there was
// no answer at all, so it is worth asking again later.
func (c *Client) ModelReads(ctx context.Context) (tokens int, answered bool) {
	ctx, cancel := context.WithTimeout(ctx, limitTimeout)
	defer cancel()
	body, err := json.Marshal(map[string]string{"model": c.model})
	if err != nil {
		return 0, true
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.address+"/api/show", bytes.NewReader(body))
	if err != nil {
		return 0, true
	}
	req.Header.Set("Content-Type", "application/json")
	reply, err := c.http.Do(req)
	if err != nil {
		return 0, false
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		return 0, true
	}
	data, err := io.ReadAll(io.LimitReader(reply.Body, maxAnswer))
	if err != nil {
		return 0, false
	}
	return tokensIn(data), true
}

// tokensIn finds the limit in an answer from /api/show: the smaller of what
// the model was made for ("context_length") and what the server is set to give
// it ("num_ctx"), as either one cuts. 0 when it holds neither.
func tokensIn(data []byte) int {
	var got struct {
		// Lines such as "num_ctx 8192", as in Ollama's model files.
		Parameters any            `json:"parameters"`
		Info       map[string]any `json:"model_info"`
	}
	if json.Unmarshal(data, &got) != nil {
		return 0
	}
	tokens := 0
	smaller := func(n int) {
		if n > 0 && (tokens == 0 || n < tokens) {
			tokens = n
		}
	}
	kind, _ := got.Info["general.architecture"].(string)
	if made, _ := got.Info[kind+".context_length"].(float64); made >= 1 && made <= math.MaxInt32 {
		smaller(int(made))
	}
	parameters, _ := got.Parameters.(string)
	for line := range strings.Lines(parameters) {
		if words := strings.Fields(line); len(words) == 2 && words[0] == "num_ctx" {
			if n, err := strconv.Atoi(words[1]); err == nil {
				smaller(n)
			}
		}
	}
	return tokens
}

// unit scales a list of numbers to length 1, so that comparing two lists is
// one sum. An empty list, all zeros, or numbers too large are refused.
func unit(numbers []float64) ([]float32, bool) {
	if len(numbers) == 0 {
		return nil, false
	}
	var sum float64
	for _, x := range numbers {
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x) > math.MaxFloat32 {
			return nil, false
		}
		sum += x * x
	}
	length := math.Sqrt(sum)
	if length == 0 || math.IsInf(length, 0) {
		return nil, false
	}
	list := make([]float32, len(numbers))
	for i, x := range numbers {
		list[i] = float32(x / length)
	}
	return list, true
}

// Similarity is how alike two lists from the same model are, from -1 to 1
// (both are of length 1, so it is the sum of their products).
func Similarity(a, b []float32) float32 {
	if len(a) != len(b) {
		return 0
	}
	var sum float32
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}

// unwrapURL drops the "Post "address": " that Go puts before a connection
// error, since the message names the address already.
func unwrapURL(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

// maxName is how much of a name that the model's server sent goes in a message:
// it could be of any length, and messages are shown on the web page and logged.
const maxName = 200

// short cuts a name to maxName characters.
func short(name string) string {
	n := 0
	for i := range name {
		if n == maxName {
			return name[:i] + "…"
		}
		n++
	}
	return name
}
