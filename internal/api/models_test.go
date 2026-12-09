package api

import "testing"

func TestResolveClaudeModelSonnetShorthandUsesSonnet55(t *testing.T) {
	if got := ResolveClaudeModel("sonnet"); got != ModelSonnet55 {
		t.Errorf("ResolveClaudeModel(sonnet) = %q, want %q", got, ModelSonnet55)
	}
}

func TestIsValidClaudeModelNameIncludesFableAndSonnet5(t *testing.T) {
	for _, model := range []string{"fable", ModelFable51, "sonnet", ModelFable, ModelSonnet55, ModelSonnet5, ModelOpus1M} {
		if !IsValidClaudeModelName(model) {
			t.Errorf("IsValidClaudeModelName(%q) = false, want true", model)
		}
	}
}

func TestContextWindow(t *testing.T) {
	for _, tc := range []struct {
		model string
		want  int
	}{
		{ModelSonnet5, 1_000_000},
		{ModelFable51, 1_000_000},
		{"claude-opus-4-6[1m]", 1_000_000},
		{"unknown-model", 200_000},
	} {
		if got := ContextWindow(tc.model); got != tc.want {
			t.Errorf("ContextWindow(%q) = %d, want %d", tc.model, got, tc.want)
		}
	}
}

func TestResolveClaudeModelFableShorthand(t *testing.T) {
	if got := ResolveClaudeModel("FABLE"); got != ModelFable52 {
		t.Fatalf("fable alias = %q, want %q", got, ModelFable52)
	}
}

func TestContextWindowForCurrentClaudeModels(t *testing.T) {
	for _, model := range []string{ModelFable52, ModelOpus55, ModelSonnet55, ModelHaiku55} {
		if got := ContextWindow(model); got != 1_000_000 {
			t.Errorf("ContextWindow(%q) = %d, want 1M", model, got)
		}
	}
}
