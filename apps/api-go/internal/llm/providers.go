package llm

import (
	"regexp"
	"strings"
)

// ProviderConfig is loaded by the caller from its existing configured persistence;
// this package deliberately does not create a local file or share user secrets.
type ProviderConfig struct {
	OpenRouterAPIKey, NvidiaAPIKey, Provider, LegacyModel string
	Models                                                map[string]string
}
type Providers struct {
	Active     string
	Targets    map[string]Target
	Configured map[string]bool
}

func validKey(s string) bool {
	return strings.TrimSpace(s) != "" && !regexp.MustCompile(`(?i)your_.*_key_here`).MatchString(s)
}
func first(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}
func ResolveProviders(cfg ProviderConfig, env map[string]string, chatGPTReady bool) Providers {
	ids := []string{"openrouter", "nvidia", "chatgpt"}
	p := Providers{Active: "none", Targets: map[string]Target{}, Configured: map[string]bool{}}
	owner := first(cfg.Provider, "openrouter")
	model := func(id, envName string) string {
		m := cfg.Models[id]
		if m == "" && owner == id {
			m = cfg.LegacyModel
		}
		return first(m, env[envName])
	}
	okey := cfg.OpenRouterAPIKey
	if !validKey(okey) {
		okey = env["OPENROUTER_API_KEY"]
	}
	if !validKey(okey) {
		okey = ""
	}
	nkey := cfg.NvidiaAPIKey
	if !validKey(nkey) {
		nkey = env["NVIDIA_API_KEY"]
	}
	if !validKey(nkey) {
		nkey = ""
	}
	p.Targets["openrouter"] = Target{Provider: "openrouter", BaseURL: first(env["OPENROUTER_BASE_URL"], "https://openrouter.ai/api/v1"), APIKey: okey, Model: model("openrouter", "OPENROUTER_MODEL")}
	p.Targets["nvidia"] = Target{Provider: "nvidia", BaseURL: first(env["NVIDIA_BASE_URL"], "https://integrate.api.nvidia.com/v1"), APIKey: nkey, Model: model("nvidia", "NVIDIA_MODEL")}
	p.Targets["chatgpt"] = Target{Provider: "chatgpt", BaseURL: "https://api.openai.com/v1", Model: model("chatgpt", "")}
	p.Configured["openrouter"] = okey != ""
	p.Configured["nvidia"] = nkey != ""
	p.Configured["chatgpt"] = chatGPTReady
	if p.Configured[cfg.Provider] {
		p.Active = cfg.Provider
	} else {
		for _, id := range ids {
			if p.Configured[id] {
				p.Active = id
				break
			}
		}
	}
	defaults := map[string]string{"openrouter": "openai/gpt-oss-120b:free", "nvidia": "meta/llama-3.3-70b-instruct"}
	for _, id := range ids {
		t := p.Targets[id]
		if t.Model == "" && id == p.Active {
			t.Model = env["MODEL"]
		}
		if t.Model == "" {
			t.Model = defaults[id]
		}
		p.Targets[id] = t
	}
	return p
}
