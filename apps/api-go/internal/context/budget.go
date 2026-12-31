package context

import (
	"math"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"
)

const truncationMark = "\n…[recortado]"

func jsLen(s string) int          { return len(utf16.Encode([]rune(s))) }
func EstimateTokens(s string) int { return int(math.Ceil(float64(jsLen(s)) / 3.5)) }

type Message struct {
	Role      string     `json:"role"`
	Content   any        `json:"content"`
	ID        any        `json:"id,omitempty"`
	TS        any        `json:"ts,omitempty"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
}
type ToolCall struct {
	Function struct {
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func EstimateMessagesTokens(messages []Message) int {
	total := 0
	for _, m := range messages {
		total += 4
		switch c := m.Content.(type) {
		case string:
			total += EstimateTokens(c)
		case []any:
			for _, p := range c {
				if v, ok := p.(map[string]any); ok {
					if v["type"] == "image_url" {
						total += 1000
					} else if t, ok := v["text"].(string); ok {
						total += EstimateTokens(t)
					}
				}
			}
		}
		for _, tc := range m.ToolCalls {
			total += EstimateTokens(tc.Function.Arguments) + 8
		}
	}
	return total
}

type Sections struct{ Rules, Generated, Attachments, Retrieval, History int }
type Budget struct {
	Input, Output, Core int
	Sections            Sections
}

func PlanBudget(contextLength, maxOutput, maxInput, coreTokens int) Budget {
	if contextLength == 0 {
		contextLength = 32768
	}
	if contextLength < 2048 {
		contextLength = 2048
	}
	if maxOutput == 0 {
		maxOutput = 4096
	}
	if maxInput == 0 {
		maxInput = 100000
		if n, e := strconv.Atoi(os.Getenv("TASKY_MAX_INPUT_TOKENS")); e == nil {
			maxInput = n
		}
	}
	if coreTokens == 0 {
		coreTokens = 3500
	}
	output := min(maxOutput, int(math.Floor(float64(contextLength)*.35)))
	output = max(output, min(1024, contextLength/4))
	safety := max(256, int(math.Floor(float64(contextLength)*.03)))
	input := max(1024, min(contextLength-output-safety, maxInput))
	rem := max(0, input-coreTokens)
	rules := min(2500, int(float64(rem)*.1))
	gen := min(1200, int(float64(rem)*.04))
	attachments := int(float64(rem) * .3)
	retrieval := int(float64(rem) * .22)
	return Budget{input, output, coreTokens, Sections{rules, gen, attachments, retrieval, max(0, rem-rules-gen-attachments-retrieval)}}
}
func TruncateToTokens(s string, tokens int) string {
	if EstimateTokens(s) <= tokens {
		return s
	}
	n := max(0, int(math.Floor(float64(tokens)*3.5))-jsLen(truncationMark))
	units := utf16.Encode([]rune(s))
	if n > len(units) {
		n = len(units)
	}
	cut := string(utf16.Decode(units[:n]))
	boundary := max(strings.LastIndex(cut, "\n"), strings.LastIndex(cut, " "))
	if boundary >= 0 && float64(jsLen(cut[:boundary])) > float64(n)*.6 {
		cut = cut[:boundary]
	}
	return strings.TrimRight(cut, " \t\n\r") + truncationMark
}
func FitHistory(messages []Message, budgetTokens int) ([]Message, int) {
	kept := []Message{}
	used := 0
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		cost := EstimateMessagesTokens([]Message{m})
		if used+cost > budgetTokens {
			if len(kept) == 0 {
				if s, ok := m.Content.(string); ok {
					m.Content = TruncateToTokens(s, max(64, budgetTokens-8))
					kept = append([]Message{m}, kept...)
				}
			}
			break
		}
		kept = append([]Message{m}, kept...)
		used += cost
	}
	for len(kept) > 0 && kept[0].Role != "user" {
		kept = kept[1:]
	}
	dropped := len(messages) - len(kept)
	merged := []Message{}
	for _, m := range kept {
		if len(merged) > 0 && merged[len(merged)-1].Role == m.Role {
			a, aok := merged[len(merged)-1].Content.(string)
			b, bok := m.Content.(string)
			if aok && bok {
				merged[len(merged)-1].Content = a + "\n\n" + b
				continue
			}
		}
		merged = append(merged, m)
	}
	return merged, dropped
}
