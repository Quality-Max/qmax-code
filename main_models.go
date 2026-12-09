package main

import (
	"fmt"

	"github.com/Quality-Max/qmax-code/codexrunner"
	"github.com/Quality-Max/qmax-code/internal/api"
)

// resolveSessionModel applies CLI selection to the active harness and returns
// the Claude model for the built-in loop. OpenAI IDs must never reach that loop.
func resolveSessionModel(cfg *api.Config, requested string) (string, error) {
	// Upgrade a saved Codex model that has since been retired, whatever the
	// active backend, so a later /codex switch does not start on a stale ID.
	if replacement, retired := codexrunner.ReplaceRetiredModel(cfg.CodexModel); retired {
		cfg.CodexModel = replacement
	}
	if cfg.Backend == "codex" {
		model := cfg.CodexModel
		if requested != "" {
			model = requested
			if model == "auto" {
				model = ""
			}
		}
		if replacement, retired := codexrunner.ReplaceRetiredModel(model); retired && requested != "" {
			return "", fmt.Errorf("retired Codex model %q; use %q, auto, or one of %v", model, replacement, codexrunner.SupportedModels())
		}
		if model != "" && codexrunner.ValidateModel(model) != nil {
			return "", fmt.Errorf("unrecognized Codex model %q; use auto or one of %v", model, codexrunner.SupportedModels())
		}
		cfg.CodexModel = model
		return "auto", nil
	}
	if cfg.Backend == "agy" {
		model := cfg.ModelOverride
		if requested != "" {
			model = requested
			if model == "auto" {
				model = ""
			}
		}
		cfg.ModelOverride = model
		return "auto", nil
	}

	model := requested
	if model == "" {
		model = cfg.DefaultModel
	}
	if model == "" {
		model = "auto"
	}
	model = api.ResolveClaudeModel(model)
	if !api.IsValidClaudeModelName(model) {
		return "", fmt.Errorf("unrecognized Claude model %q; valid: %s", model, api.ValidClaudeModelsHelp())
	}
	if cfg.Backend == "cc" && requested != "" {
		cfg.ModelOverride = model
		if model == "auto" {
			cfg.ModelOverride = ""
		}
	}
	return model, nil
}
