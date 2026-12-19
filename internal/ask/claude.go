package ask

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/shared/constant"

	"heliosian/internal/claude"
	"heliosian/internal/parallel"
)

const (
	maxTokens = 16000
	maxRounds = 8
	refused   = "I can't help with that one here."
)

type Emitter func(kind string, data any)

type Request struct {
	System   []anthropic.BetaTextBlockParam
	Messages []anthropic.BetaMessageParam
	Tools    []anthropic.BetaToolUnionParam
	Run      func(ctx context.Context, name string, input json.RawMessage) (string, error)
	Label    func(name string) string
}

type Reply struct {
	Messages []anthropic.BetaMessageParam
	Text     string
	Tools    []string
	Usage    Usage
}

type Usage struct {
	Input  int64 `json:"input"`
	Cached int64 `json:"cached"`
	Output int64 `json:"output"`
	Rounds int   `json:"rounds"`
}

func (u *Usage) add(usage anthropic.BetaUsage) {
	u.Input += usage.InputTokens + usage.CacheCreationInputTokens + usage.CacheReadInputTokens
	u.Cached += usage.CacheReadInputTokens
	u.Output += usage.OutputTokens
	u.Rounds++
}

type Claude struct {
	client anthropic.Client
}

func NewClaude(key string) *Claude {
	return &Claude{client: anthropic.NewClient(option.WithAPIKey(key))}
}

func (c *Claude) Respond(ctx context.Context, req Request, emit Emitter) (Reply, error) {
	reply := Reply{Messages: req.Messages, Tools: []string{}}
	text := &strings.Builder{}
	for round := 0; round < maxRounds; round++ {
		params := anthropic.BetaMessageNewParams{
			Model:        claude.AskModel,
			MaxTokens:    maxTokens,
			Betas:        []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
			Fallbacks:    anthropic.BetaFallbacksParamUnion{OfDefault: constant.ValueOf[constant.Default]()},
			System:       req.System,
			Messages:     reply.Messages,
			Tools:        req.Tools,
			OutputConfig: anthropic.BetaOutputConfigParam{Effort: claude.AskEffort},
			CacheControl: anthropic.NewBetaCacheControlEphemeralParam(),
		}
		if round == maxRounds-1 {
			params.ToolChoice = anthropic.BetaToolChoiceUnionParam{OfNone: &anthropic.BetaToolChoiceNoneParam{}}
		}
		stream := c.client.Beta.Messages.NewStreaming(ctx, params)
		msg := anthropic.BetaMessage{}
		first := true
		for stream.Next() {
			event := stream.Current()
			if err := msg.Accumulate(event); err != nil {
				reply.Text = text.String()
				return reply, err
			}
			if delta, ok := event.AsAny().(anthropic.BetaRawContentBlockDeltaEvent); ok {
				if t, ok := delta.Delta.AsAny().(anthropic.BetaTextDelta); ok && t.Text != "" {
					if first && text.Len() > 0 {
						text.WriteString("\n\n")
					}
					first = false
					text.WriteString(t.Text)
					emit("text", t.Text)
				}
			}
		}
		if err := stream.Err(); err != nil {
			reply.Text = text.String()
			return reply, err
		}
		reply.Usage.add(msg.Usage)
		if msg.StopReason == anthropic.BetaStopReasonRefusal {
			text.WriteString(refused)
			emit("text", refused)
			reply.Messages = append(reply.Messages, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(refused)}}})
			break
		}
		reply.Messages = append(reply.Messages, msg.ToParam())
		if msg.StopReason != anthropic.BetaStopReasonToolUse {
			break
		}
		calls := []anthropic.BetaToolUseBlock{}
		for _, block := range msg.Content {
			use, ok := block.AsAny().(anthropic.BetaToolUseBlock)
			if !ok {
				continue
			}
			words := req.Label(use.Name)
			if !slices.Contains(reply.Tools, words) {
				reply.Tools = append(reply.Tools, words)
				emit("tool", words)
			}
			calls = append(calls, use)
		}
		answers := parallel.Run(calls, len(calls), func(use anthropic.BetaToolUseBlock) (string, error) {
			return req.Run(ctx, use.Name, json.RawMessage(use.JSON.Input.Raw()))
		})
		results := []anthropic.BetaContentBlockParamUnion{}
		for _, answer := range answers {
			if answer.Err != nil {
				results = append(results, anthropic.NewBetaToolResultBlock(answer.Input.ID, answer.Err.Error(), true))
				continue
			}
			results = append(results, anthropic.NewBetaToolResultBlock(answer.Input.ID, answer.Value, false))
		}
		reply.Messages = append(reply.Messages, anthropic.NewBetaUserMessage(results...))
	}
	reply.Text = text.String()
	return reply, nil
}
