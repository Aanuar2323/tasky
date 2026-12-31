package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

type Model struct {
	ID, Name, Provider, Source string
	ContextLength              int
	Profile                    Profile
	Vision, IsFree             bool
	DefaultReasoningLevel      string
}
type catalogEntry struct {
	ID, Name  string
	Context   int      `json:"context_length"`
	Supported []string `json:"supported_parameters"`
	Top       struct {
		Context int `json:"context_length"`
		Max     int `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Architecture struct {
		Input []string `json:"input_modalities"`
	} `json:"architecture"`
	Pricing   struct{ Prompt, Completion string } `json:"pricing"`
	Reasoning struct{ Mandatory bool }            `json:"reasoning"`
}

func contains(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}
func boolp(b bool) *bool           { return &b }
func match(pattern, s string) bool { return regexp.MustCompile(pattern).MatchString(s) }
func HeuristicModel(provider, id string) Model {
	s := strings.ToLower(id)
	ctx := 32768
	switch {
	case match(`128k|131k`, s):
		ctx = 128000
	case strings.Contains(s, "32k"):
		ctx = 32768
	case match(`\b8k\b`, s):
		ctx = 8192
	case match(`gemma-3|llama-3\.[1-3]|llama3\.[1-3]|llama-4|nemotron|mistral-(large|medium|small|nemo)|mixtral-8x22|codestral|ministral|magistral|pixtral|deepseek|kimi|moonshot|glm-4|glm-5|gpt-oss|command-r|jamba|phi-3\.5|granite-3|minimax`, s):
		ctx = 128000
	case match(`mixtral-8x7b|qwen|qwq`, s):
		ctx = 32768
	case match(`gemma|llama-2|llama2|codellama|phi-3|starcoder|falcon`, s):
		ctx = 8192
	}
	cap := 16384
	if provider == "nvidia" {
		cap = 8192
	}
	if provider == "chatgpt" {
		ctx = 128000
	}
	max := ctx / 4
	if max > cap {
		max = cap
	}
	var tools *bool
	if match(`gemma-2|gemma-7b|gemma-2b|codellama|llama-2|llama2|starcoder|embed|rerank|guard|reward|paligemma`, s) || (strings.Contains(s, "phi-3") && !strings.Contains(s, "phi-3.5")) {
		tools = boolp(false)
	} else if match(`llama-3\.[1-3]|llama3\.[1-3]|llama-4|nemotron|mistral|mixtral-8x22|ministral|magistral|codestral|qwen2\.5|qwen3|qwq|deepseek-v3|deepseek-chat|kimi|glm-4\.[5-9]|glm-5|gpt-oss|granite-3|command-r|hermes|minimax`, s) {
		tools = boolp(true)
	}
	temp := !match(`(^|/)(o1|o3|o4)(-|$)|gpt-5`, s)
	if provider == "chatgpt" {
		tools = boolp(true)
		temp = false
	}
	reason := match(`(^|[-/_])r1([-_.]|$)|reason|think|qwq|magistral|gpt-oss|deepseek-v3\.[1-9]|nemotron.*(super|ultra)`, s)
	levels := []string(nil)
	def := ""
	if provider == "nvidia" {
		switch id {
		case "openai/gpt-oss-20b", "openai/gpt-oss-120b":
			levels = []string{"low", "medium", "high"}
			def = "medium"
		case "nvidia/nemotron-3-super-120b-a12b", "nvidia/nemotron-3.5-super-vl-120b-a12b":
			levels = []string{"none", "low", "high"}
			def = "high"
		case "meta/muse-glimmer-30b":
			levels = []string{"none", "minimal", "low", "medium", "high", "max"}
			def = "high"
		}
		if len(levels) > 0 {
			reason = true
		}
	}
	return Model{ID: id, Name: id, Provider: provider, Source: "heuristic", ContextLength: ctx, Profile: Profile{MaxOutput: max, Tools: tools, Temperature: boolp(temp), Reasoning: reason, ReasoningLevels: levels}, Vision: match(`vision|[-_/]vl[-_]|[-_]vl$|-vl\b|llava|pixtral|gemma-3|llama-4|phi-4-multimodal|kosmos|neva|vila|internvl|molmo`, s), IsFree: strings.HasSuffix(s, ":free"), DefaultReasoningLevel: def}
}
func catalogModel(e catalogEntry) Model {
	ctx := e.Top.Context
	if ctx == 0 {
		ctx = e.Context
	}
	if ctx == 0 {
		ctx = 32768
	}
	max := e.Top.Max
	if max <= 0 {
		max = ctx / 4
	}
	if max > 16384 {
		max = 16384
	}
	var tools *bool
	temp := true
	if len(e.Supported) > 0 {
		tools = boolp(contains(e.Supported, "tools"))
		temp = contains(e.Supported, "temperature")
	}
	reason := contains(e.Supported, "reasoning") || contains(e.Supported, "include_reasoning") || e.Reasoning.Mandatory
	var levels []string
	if contains(e.Supported, "reasoning") || contains(e.Supported, "reasoning_effort") {
		levels = []string{"low", "medium", "high"}
	}
	name := e.Name
	if name == "" {
		name = e.ID
	}
	return Model{ID: e.ID, Name: name, Provider: "openrouter", Source: "catalog", ContextLength: ctx, Profile: Profile{MaxOutput: max, Tools: tools, Temperature: boolp(temp), Reasoning: reason, ReasoningLevels: levels}, Vision: contains(e.Architecture.Input, "image"), IsFree: strings.HasSuffix(e.ID, ":free") || (e.Pricing.Prompt == "0" && e.Pricing.Completion == "0")}
}

// ListModels makes no persistent cache or config writes. A caller can scope caching by account.
func ListModels(ctx context.Context, client *http.Client, target Target) ([]Model, error) {
	if target.Provider != "openrouter" && target.Provider != "nvidia" {
		return nil, &Error{Kind: "not_configured", Message: "Proveedor no compatible"}
	}
	if target.APIKey == "" || target.BaseURL == "" {
		return nil, &Error{Kind: "unauthorized", Status: 401, Message: "Proveedor no configurado"}
	}
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(target.BaseURL, "/")+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+target.APIKey)
	res, err := client.Do(req)
	if err != nil {
		return nil, &Error{Kind: "network", Message: "No se pudo obtener catálogo", Retriable: true}
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, &Error{Kind: classify(res.StatusCode, ""), Status: res.StatusCode, Message: fmt.Sprintf("[%d] catálogo no disponible", res.StatusCode)}
	}
	var body struct {
		Data []catalogEntry `json:"data"`
	}
	if err = json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	models := make([]Model, 0, len(body.Data))
	for _, e := range body.Data {
		if e.ID == "" {
			continue
		}
		if target.Provider == "openrouter" {
			models = append(models, catalogModel(e))
		} else if !match(`embed|rerank|reward|guard|nv-clip|parse|ocr|asr|tts|whisper|riva|detector|safety|retriever|sdxl|stable-diffusion|flux|cosmos|deplot`, strings.ToLower(e.ID)) {
			models = append(models, HeuristicModel(target.Provider, e.ID))
		}
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].IsFree != models[j].IsFree {
			return models[i].IsFree
		}
		return models[i].ID < models[j].ID
	})
	return models, nil
}

// ProfileFor resolves the selected model; ChatGPT capabilities come from the
// active local account's catalog rather than assumptions about its plan.
func (c *Client) ProfileFor(ctx context.Context, target Target) (Model, error) {
	if strings.TrimSpace(target.Model) == "" {
		return Model{}, &Error{Kind: "not_configured", Status: 400, Message: "Elegí un modelo"}
	}
	switch target.Provider {
	case "chatgpt":
		if c.OAuth == nil {
			return Model{}, &Error{Kind: "chatgpt_not_signed_in", Status: 401, Message: "Sesión requerida"}
		}
		models, err := c.OAuth.Models(ctx)
		if err != nil {
			return Model{}, err
		}
		for _, m := range models {
			if m.ID == target.Model {
				return m, nil
			}
		}
		return Model{}, &Error{Kind: "model_not_found", Status: 404, Message: "Modelo no disponible"}
	case "openrouter":
		models, err := ListModels(ctx, c.HTTP, target)
		if err == nil {
			for _, m := range models {
				if m.ID == target.Model {
					return m, nil
				}
			}
		}
		return HeuristicModel(target.Provider, target.Model), nil
	case "nvidia":
		return HeuristicModel(target.Provider, target.Model), nil
	default:
		return Model{}, &Error{Kind: "not_configured", Status: 400, Message: "Proveedor no configurado"}
	}
}
