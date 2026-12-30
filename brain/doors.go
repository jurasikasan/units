package brain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

// The three doors out of the brain, each spoken in its owner's own terms:
// the model by OpenAI's chat completions, frames by artifact_store's read by
// sha256, memory by threads' REST API. Nothing else crosses.

// Model is an OpenAI-shaped chat door (a router such as LiteLLM, or one
// engine), spoken through OpenAI's own SDK: its base (…/v1), its bearer,
// and the model to ask.
type Model struct {
	URL, Key, Name string
	Client         *http.Client
}

// Answer is the first choice of a completion: its words, and the tool calls
// it made, as the model gave them.
type Answer struct {
	Text  string
	Calls []openai.ChatCompletionMessageToolCallUnion
	// Usage is the tokens as the model returned them (prompt_tokens,
	// completion_tokens, total_tokens, and cached_tokens, the prompt's
	// tokens taken from a prefix cache), each only when given; nil: none.
	Usage map[string]int64
}

// Think asks for one chat completion and gives the first choice. With tools,
// the model is offered them and no tool_choice is sent (auto): not every
// model takes "required" (some hang on it, some ignore it), so a model's
// words without a call are read by the brain instead (CONTRACT §2.5). The
// SDK does not retry: a thought that failed is the tick's to report.
func (m Model) Think(ctx context.Context, msgs []openai.ChatCompletionMessageParamUnion, tools []openai.ChatCompletionToolUnionParam) (Answer, error) {
	return m.think(ctx, m.params(msgs, tools))
}

// Standing is what a request to a realtime seat says of itself beside
// OpenAI's fields, as `realtime` (seat CONTRACT §1.1): of the requests with
// one ID the seat holds the one with the highest N. IDs names each message,
// for whoever keeps a feed; the seat passes them on.
type Standing struct {
	ID  string   `json:"id"`
	N   int64    `json:"n"`
	IDs []string `json:"ids"`
}

// ThinkStanding is Think for a realtime seat.
func (m Model) ThinkStanding(ctx context.Context, msgs []openai.ChatCompletionMessageParamUnion, tools []openai.ChatCompletionToolUnionParam, s Standing) (Answer, error) {
	params := m.params(msgs, tools)
	params.SetExtraFields(map[string]any{"realtime": s})
	return m.think(ctx, params)
}

// replaced: the seat held a later request in this one's place; nobody
// answered it.
func replaced(err error) bool {
	var e *openai.Error
	return errors.As(err, &e) && e.StatusCode == http.StatusConflict && e.Type == "replaced"
}

// heldOut: the seat let the turn go, its time run out.
func heldOut(err error) bool {
	var e *openai.Error
	return errors.As(err, &e) && e.StatusCode == http.StatusGatewayTimeout
}

func (m Model) think(ctx context.Context, params openai.ChatCompletionNewParams) (Answer, error) {
	client := openai.NewClient(m.options()...)
	resp, err := client.Chat.Completions.New(ctx, params)
	if err != nil {
		return Answer{}, fmt.Errorf("model %s: %w", m.Name, err)
	}
	return m.answerOf(resp, resp.JSON.Usage.Valid())
}

// ThinkStream is Think with the completion streamed (UNIT-243): each chunk
// goes to on as it comes, and the answer is the chunks put together. A door
// that answers a streamed request with a whole JSON completion is read as
// Think reads one, and on sees nothing. A stream that fails midway gives the
// answer as far as it came, with the error.
func (m Model) ThinkStream(ctx context.Context, msgs []openai.ChatCompletionMessageParamUnion, tools []openai.ChatCompletionToolUnionParam,
	on func(openai.ChatCompletionChunk)) (Answer, error) {
	var plain []byte
	opts := append(m.options(), option.WithMiddleware(func(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
		resp, err := next(req)
		if err != nil || resp == nil || resp.StatusCode >= 300 {
			return resp, err
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
			body, rerr := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
			_ = resp.Body.Close()
			if rerr != nil {
				return nil, rerr
			}
			plain = body
			resp.Body = io.NopCloser(strings.NewReader(""))
		}
		return resp, nil
	}))
	client := openai.NewClient(opts...)
	params := m.params(msgs, tools)
	params.StreamOptions = openai.ChatCompletionStreamOptionsParam{IncludeUsage: openai.Bool(true)}
	stream := client.Chat.Completions.NewStreaming(ctx, params)
	defer func() { _ = stream.Close() }()
	acc := openai.ChatCompletionAccumulator{}
	chunks, cachedTold := 0, false
	for stream.Next() {
		ch := stream.Current()
		acc.AddChunk(ch)
		chunks++
		// The accumulator adds up what was told, and forgets that a 0 was.
		cachedTold = cachedTold || ch.Usage.PromptTokensDetails.JSON.CachedTokens.Valid()
		on(ch)
	}
	if err := stream.Err(); err != nil {
		a, _ := m.answerOf(&acc.ChatCompletion, acc.Usage.TotalTokens > 0)
		return a, fmt.Errorf("model %s: %w", m.Name, err)
	}
	if chunks == 0 && plain != nil {
		var resp openai.ChatCompletion
		if err := json.Unmarshal(plain, &resp); err != nil {
			return Answer{}, fmt.Errorf("model %s: neither a stream nor a completion: %s", m.Name, truncate(string(plain), 200))
		}
		return m.answerOf(&resp, resp.JSON.Usage.Valid())
	}
	a, err := m.answerOf(&acc.ChatCompletion, acc.Usage.TotalTokens > 0)
	if cachedTold && a.Usage != nil {
		a.Usage["cached_tokens"] = acc.Usage.PromptTokensDetails.CachedTokens
	}
	return a, err
}

func (m Model) options() []option.RequestOption {
	opts := []option.RequestOption{option.WithBaseURL(strings.TrimRight(m.URL, "/") + "/"), option.WithMaxRetries(0)}
	if m.Key != "" {
		opts = append(opts, option.WithAPIKey(m.Key))
	} else {
		opts = append(opts, option.WithAPIKey(""), option.WithHeaderDel("Authorization"))
	}
	if m.Client != nil {
		opts = append(opts, option.WithHTTPClient(m.Client))
	}
	return opts
}

func (m Model) params(msgs []openai.ChatCompletionMessageParamUnion, tools []openai.ChatCompletionToolUnionParam) openai.ChatCompletionNewParams {
	params := openai.ChatCompletionNewParams{
		Model:    openai.ChatModel(m.Name),
		Messages: msgs,
	}
	if len(tools) > 0 {
		params.Tools = tools
	}
	return params
}

// answerOf is a completion's first choice as the brain reads it.
func (m Model) answerOf(resp *openai.ChatCompletion, usage bool) (Answer, error) {
	if len(resp.Choices) == 0 {
		return Answer{}, fmt.Errorf("model %s: no choices", m.Name)
	}
	msg := resp.Choices[0].Message
	a := Answer{Text: strings.TrimSpace(msg.Content), Calls: msg.ToolCalls}
	if u := resp.Usage; usage {
		a.Usage = map[string]int64{}
		if u.PromptTokens > 0 || u.JSON.PromptTokens.Valid() {
			a.Usage["prompt_tokens"] = u.PromptTokens
		}
		if u.CompletionTokens > 0 || u.JSON.CompletionTokens.Valid() {
			a.Usage["completion_tokens"] = u.CompletionTokens
		}
		if u.TotalTokens > 0 || u.JSON.TotalTokens.Valid() {
			a.Usage["total_tokens"] = u.TotalTokens
		}
		if d := u.PromptTokensDetails; d.CachedTokens > 0 || d.JSON.CachedTokens.Valid() {
			a.Usage["cached_tokens"] = d.CachedTokens
		}
		if len(a.Usage) == 0 {
			a.Usage = nil
		}
	}
	return a, nil
}

// modelInfo is LiteLLM's GET /model/info, as much as the brain reads: one
// item per deployment, a group's deployments sharing its model_name;
// supports_vision null when the router does not know (CONTRACT §2.3).
type modelInfo struct {
	Data []struct {
		ModelName string `json:"model_name"`
		ModelInfo struct {
			SupportsVision *bool `json:"supports_vision"`
		} `json:"model_info"`
	} `json:"data"`
}

// Vision asks the router whether the group m.Name takes pictures:
// GET {URL}/model/info with the key. LiteLLM's /model_group/info would
// answer in one call, but it calls a group seeing when any deployment does,
// and the router may pick any: the brain reads every deployment. known is
// false when the door is not LiteLLM, refuses the key, has no such group,
// or leaves a deployment's supports_vision unset with none set false.
func (m Model) Vision(ctx context.Context) (sees, known bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(m.URL, "/")+"/model/info", nil)
	if err != nil {
		return false, false, err
	}
	if m.Key != "" {
		req.Header.Set("Authorization", "Bearer "+m.Key)
	}
	raw, err := do(m.Client, req, 4<<20)
	if err != nil {
		return false, false, fmt.Errorf("model info: %w", err)
	}
	var info modelInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return false, false, fmt.Errorf("model info: not LiteLLM's answer: %w", err)
	}
	found, unset := 0, false
	for _, d := range info.Data {
		if d.ModelName != m.Name {
			continue
		}
		found++
		switch v := d.ModelInfo.SupportsVision; {
		case v == nil:
			unset = true
		case !*v:
			return false, true, nil // one deployment that does not see is enough
		}
	}
	if found == 0 || unset {
		return false, false, nil
	}
	return true, true, nil
}

// Store is artifact_store, read by content only.
type Store struct {
	URL    string
	Client *http.Client
}

// maxFrame bounds what one frame may weigh in memory: a frame is a still,
// not a file.
const maxFrame = 16 << 20

// RefURL is the content-addressed url of a frame, as written into memory:
// immutable, the bytes' own digest in it.
func (s Store) RefURL(sha string) string {
	return strings.TrimRight(s.URL, "/") + "/v1/_sha256/" + sha
}

// Fetch reads GET {URL}/v1/_sha256/{sha} and checks the bytes are the ones
// the digest names.
func (s Store) Fetch(ctx context.Context, sha string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.RefURL(sha), nil)
	if err != nil {
		return nil, err
	}
	raw, err := do(s.Client, req, maxFrame)
	if err != nil {
		return nil, fmt.Errorf("artifact_store %s: %w", sha, err)
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != sha {
		return nil, fmt.Errorf("artifact_store %s: the bytes answered are not the ones named", sha)
	}
	return raw, nil
}

// do sends req and gives a 2xx body of at most max bytes.
func do(client *http.Client, req *http.Request, max int64) ([]byte, error) {
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > max {
		return nil, fmt.Errorf("answer over %d bytes", max)
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("status %d: %s", resp.StatusCode, truncate(strings.TrimSpace(string(raw)), 200))
	}
	return raw, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
