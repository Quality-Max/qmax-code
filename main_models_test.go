package main

import (
	"strings"
	"testing"

	"github.com/Quality-Max/qmax-code/codexrunner"
	"github.com/Quality-Max/qmax-code/internal/api"
)

func TestResolveSessionModel(t *testing.T) {
	for _, tc := range []struct {
		name, backend, requested, savedCodex, wantModel, wantCodex, wantClaude string
		invalid                                                                bool
	}{
		{name: "Astra flag", backend: "codex", requested: "gpt-6-astra", wantModel: "auto", wantCodex: "gpt-6-astra", wantClaude: "saved-claude"},
		{name: "saved Astra", backend: "codex", savedCodex: "gpt-6-astra", wantModel: "auto", wantCodex: "gpt-6-astra", wantClaude: "saved-claude"},
		{name: "Codex config", backend: "codex", wantModel: "auto", wantClaude: "saved-claude"},
		{name: "reset Codex", backend: "codex", requested: "auto", savedCodex: "gpt-6-astra", wantModel: "auto", wantClaude: "saved-claude"},
		{name: "Codex typo", backend: "codex", requested: "gpt-6-astro", invalid: true},
		{name: "invalid saved Codex", backend: "codex", savedCodex: "gpt-unknown", invalid: true},
		{name: "wrong provider", backend: "api", requested: "gpt-6-astra", invalid: true},
		{name: "saved retired Codex upgrades", backend: "codex", savedCodex: "gpt-5.6-terra", wantModel: "auto", wantCodex: codexrunner.DefaultModel, wantClaude: "saved-claude"},
		{name: "saved retired Codex upgrades on other backend", savedCodex: "gpt-5.5", wantModel: "auto", wantCodex: codexrunner.DefaultModel, wantClaude: "saved-claude"},
		{name: "explicit retired Codex", backend: "codex", requested: "gpt-5.6-sol", invalid: true},
		{name: "Sonnet shorthand", requested: "sonnet", wantModel: api.ModelSonnet55, wantClaude: "saved-claude"},
		{name: "Haiku shorthand", requested: "haiku", wantModel: api.ModelHaiku55, wantClaude: "saved-claude"},
		{name: "Fable harness", backend: "cc", requested: "fable", wantModel: api.ModelFable51, wantClaude: api.ModelFable51},
		{name: "Fable API", requested: api.ModelFable51, wantModel: api.ModelFable51, wantClaude: "saved-claude"},
		{name: "Claude default", backend: "cc", requested: "auto", wantModel: "auto"},
		{name: "Agy default", backend: "agy", wantModel: "auto", wantClaude: "saved-claude"},
		{name: "Agy flash", backend: "agy", requested: "gemini-3.7-flash-high", wantModel: "auto", wantClaude: "gemini-3.7-flash-high"},
		{name: "Agy auto", backend: "agy", requested: "auto", wantModel: "auto", wantClaude: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &api.Config{Backend: tc.backend, CodexModel: tc.savedCodex, ModelOverride: "saved-claude"}
			got, err := resolveSessionModel(cfg, tc.requested)
			if (err != nil) != tc.invalid {
				t.Fatalf("error = %v, invalid = %v", err, tc.invalid)
			}
			if !tc.invalid && (got != tc.wantModel || cfg.CodexModel != tc.wantCodex || cfg.ModelOverride != tc.wantClaude) {
				t.Fatalf("models = (%q, %q, %q), want (%q, %q, %q)", got, cfg.CodexModel, cfg.ModelOverride, tc.wantModel, tc.wantCodex, tc.wantClaude)
			}
		})
	}
}

func TestResolveSessionModelNamesReplacementForRetiredCodexModel(t *testing.T) {
	cfg := &api.Config{Backend: "codex"}
	_, err := resolveSessionModel(cfg, "gpt-5.6-terra")
	if err == nil || !strings.Contains(err.Error(), codexrunner.DefaultModel) {
		t.Fatalf("error = %v, want it to name replacement %q", err, codexrunner.DefaultModel)
	}
}
