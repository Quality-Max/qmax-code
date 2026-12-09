package codexrunner

import "errors"

const (
	// DefaultModel is the deterministic Codex model selected by QualityMax when
	// a product client chooses Auto or has no saved preference. Codex lists it
	// as its go-to model for coding and everyday work.
	DefaultModel = "gpt-6.2-sol"
)

var (
	// ErrInvalidModel means a caller supplied a model outside the exact product
	// allowlist. The value is never forwarded to the process boundary.
	ErrInvalidModel = errors.New("codex runner: invalid model")

	// supportedModels lists GPT-6 and later only, newest first.
	supportedModels = [...]string{
		DefaultModel,
		"gpt-6.2-astra",
		"gpt-6.1-terra",
		"gpt-6.1-sol",
		"gpt-6-astra",
		"gpt-6-sol",
		"gpt-6-luna",
	}

	// retiredModels maps Codex models qmax-code no longer offers to the
	// supported model that replaces them, so saved preferences and resumed
	// sessions keep working instead of failing validation.
	retiredModels = map[string]string{
		"gpt-5.6-sol":         DefaultModel,
		"gpt-5.6-terra":       DefaultModel,
		"gpt-5.6-luna":        "gpt-6-luna",
		"gpt-5.5":             DefaultModel,
		"gpt-5.4":             DefaultModel,
		"gpt-5.4-mini":        "gpt-6-luna",
		"gpt-5.3-codex-spark": "gpt-6-luna",
	}
)

// SupportedModels returns a defensive copy of the exact Codex model
// allowlist shared by the QualityMax coding-agent contract.
func SupportedModels() []string {
	models := make([]string, len(supportedModels))
	copy(models, supportedModels[:])
	return models
}

// ValidateModel accepts only exact allowlisted model IDs. Empty and "auto"
// are product-level choices that must be resolved before a durable handoff.
func ValidateModel(model string) error {
	for _, supported := range supportedModels {
		if model == supported {
			return nil
		}
	}
	return ErrInvalidModel
}

// ReplaceRetiredModel returns the supported replacement for a retired Codex
// model and true. Any other model is returned unchanged with false.
func ReplaceRetiredModel(model string) (string, bool) {
	if replacement, ok := retiredModels[model]; ok {
		return replacement, true
	}
	return model, false
}
