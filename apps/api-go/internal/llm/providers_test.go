package llm

import "testing"

func TestResolveProviderPrecedence(t *testing.T) {
	p := ResolveProviders(ProviderConfig{Provider: "nvidia", LegacyModel: "legacy", OpenRouterAPIKey: "stored", Models: map[string]string{"openrouter": "saved"}}, map[string]string{"OPENROUTER_API_KEY": "env", "NVIDIA_API_KEY": "nvidia-env", "MODEL": "fallback"}, false)
	if p.Active != "nvidia" || p.Targets["openrouter"].APIKey != "stored" || p.Targets["openrouter"].Model != "saved" || p.Targets["nvidia"].Model != "legacy" {
		t.Fatalf("%+v", p)
	}
}
