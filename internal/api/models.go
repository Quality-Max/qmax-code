package api

import (
	"strings"
	"time"
)

// sonnet5StandardPricingStart is when Claude Sonnet 5 intro pricing ($2/$10
// MTok) ends and standard pricing ($3/$15) begins.
var sonnet5StandardPricingStart = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)

// ResolveClaudeModel expands user-facing shorthand names to concrete
// Anthropic model IDs. "auto" is preserved as qmax-code's smart-routing
// sentinel.
func ResolveClaudeModel(m string) string {
	switch strings.ToLower(m) {
	case "fable":
		return ModelFable52
	case "sonnet":
		return ModelSonnet55
	case "opus":
		return ModelOpus55
	case "haiku":
		return ModelHaiku55
	default:
		return strings.ToLower(m)
	}
}

// IsValidClaudeModelName reports whether m is a model name qmax-code knows
// how to route. Validation is intentionally strict so typos fail locally
// instead of being forwarded to the Anthropic API or Claude Code.
func IsValidClaudeModelName(m string) bool {
	switch ResolveClaudeModel(m) {
	case "auto", ModelFable52, ModelFable51, ModelFable, ModelSonnet55, ModelSonnet5, ModelSonnet, ModelOpus55, ModelOpus, ModelOpus1M, ModelOpus47, ModelHaiku, ModelHaiku55:
		return true
	default:
		return false
	}
}

func ValidClaudeModelsHelp() string {
	return "auto, fable, sonnet, opus, haiku, " + ModelFable52 + ", " + ModelFable51 + ", " + ModelFable + ", " + ModelSonnet55 + ", " + ModelSonnet5 + ", " + ModelSonnet + ", " + ModelOpus55 + ", " + ModelOpus + ", " + ModelOpus1M + ", " + ModelOpus47 + ", " + ModelHaiku + ", " + ModelHaiku55
}

// ContextWindow returns the assumed context-window size in tokens for a model
// ID across all backends. It feeds the status-bar fill estimate only, so a
// conservative 200k default for unknown (non-Anthropic) models is acceptable.
func ContextWindow(model string) int {
	m := strings.ToLower(model)
	switch {
	case strings.Contains(m, "[1m]"):
		return 1_000_000
	case m == ModelFable52, m == ModelFable51, m == ModelFable, m == ModelSonnet5,
		m == ModelOpus55, m == ModelSonnet55, m == ModelHaiku55:
		return 1_000_000
	default:
		return 200_000
	}
}
