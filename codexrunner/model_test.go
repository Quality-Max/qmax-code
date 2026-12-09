package codexrunner

import (
	"errors"
	"strings"
	"testing"
)

func TestSupportedModelsAreGPT6AndLaterOnly(t *testing.T) {
	models := SupportedModels()
	if len(models) == 0 || models[0] != DefaultModel {
		t.Fatalf("SupportedModels() = %v, want default %q first", models, DefaultModel)
	}
	for _, m := range models {
		if !strings.HasPrefix(m, "gpt-6") {
			t.Errorf("supported model %q is below GPT-6", m)
		}
	}
}

func TestRetiredModelsAreRejectedAndMapToSupportedReplacements(t *testing.T) {
	for retired := range retiredModels {
		if !errors.Is(ValidateModel(retired), ErrInvalidModel) {
			t.Errorf("retired model %q still validates", retired)
		}
		replacement, ok := ReplaceRetiredModel(retired)
		if !ok || ValidateModel(replacement) != nil {
			t.Errorf("ReplaceRetiredModel(%q) = (%q, %v), want a supported replacement", retired, replacement, ok)
		}
	}
	for _, m := range append(SupportedModels(), "", "gpt-unknown") {
		if got, ok := ReplaceRetiredModel(m); ok || got != m {
			t.Errorf("ReplaceRetiredModel(%q) = (%q, %v), want unchanged", m, got, ok)
		}
	}
}

func TestRestoreResumesRetiredCheckpointOnReplacement(t *testing.T) {
	continuity := NewContinuity(New(Options{Executor: &scriptedExecutor{}}))
	if err := continuity.Restore(Checkpoint{Model: "gpt-5.6-terra"}); err != nil {
		t.Fatalf("Restore(retired) = %v, want upgrade", err)
	}
	if got := continuity.Checkpoint().Model; got != DefaultModel {
		t.Fatalf("restored model = %q, want %q", got, DefaultModel)
	}
}
