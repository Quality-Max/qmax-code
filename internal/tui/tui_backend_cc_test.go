package tui

import (
	"testing"

	"github.com/Quality-Max/qmax-code/codexrunner"
	"github.com/Quality-Max/qmax-code/internal/api"
)

func TestPickerIncludesClaudeCodeFableSonnet5AndOpus55(t *testing.T) {
	m := newModelPickerModel("cc", "", "high", "", "", true, true, false, false, false, nil)

	seen := map[string]pickerEntry{}
	for _, e := range m.allEntries {
		if e.backend == "cc" {
			seen[e.modelID] = e
		}
	}

	fable, ok := seen[api.ModelFable51]
	if !ok {
		t.Fatalf("Claude Code picker missing %s", api.ModelFable51)
	}
	if fable.label != "Fable 5.1" {
		t.Errorf("Fable label = %q, want Fable 5.1", fable.label)
	}
	if fable.subLabel != "1M ctx · long agents" {
		t.Errorf("Fable subLabel = %q, want 1M ctx · long agents", fable.subLabel)
	}

	sonnet, ok := seen[api.ModelSonnet5]
	if !ok {
		t.Fatalf("Claude Code picker missing %s", api.ModelSonnet5)
	}
	if sonnet.label != "Sonnet 5" {
		t.Errorf("Sonnet label = %q, want Sonnet 5", sonnet.label)
	}
	if sonnet.isFav {
		t.Error("Sonnet 5 should no longer be the default Claude Code picker row")
	}

	opus55, ok := seen[api.ModelOpus55]
	if !ok {
		t.Fatalf("Claude Code picker missing %s", api.ModelOpus55)
	}
	if opus55.label != "Opus 5.5" {
		t.Errorf("Opus 5.5 label = %q, want Opus 5.5", opus55.label)
	}
	if !opus55.isFav {
		t.Error("Opus 5.5 should be the default Claude Code picker row")
	}
	if !opus55.isNew {
		t.Error("Opus 5.5 should carry the NEW badge")
	}
}

func TestPickerClaudeCodeDefaultCursorOnOpus55(t *testing.T) {
	m := newModelPickerModel("cc", "", "high", "", "", true, true, false, false, false, nil)
	cur := m.allEntries[m.cursor]
	if cur.backend != "cc" || cur.modelID != api.ModelOpus55 {
		t.Errorf("cursor on %s/%s, want cc/%s", cur.backend, cur.modelID, api.ModelOpus55)
	}
}

func TestPickerCodexDefaultAndExplicitModel(t *testing.T) {
	for _, model := range []string{"", "legacy-model", "gpt-6-astra"} {
		m := newModelPickerModel("codex", model, "high", "", "", true, true, false, false, false, nil)
		want := model
		if model == "legacy-model" {
			want = ""
		}
		cur := m.allEntries[m.cursor]
		if cur.backend != "codex" || cur.modelID != want {
			t.Fatalf("selection %q: cursor on %s/%s, want codex/%s", model, cur.backend, cur.modelID, want)
		}
	}
}

func TestPickerOffersEverySupportedCodexModel(t *testing.T) {
	offered := map[string]bool{}
	for _, e := range codexModels {
		if e.backend == "codex" && e.modelID != "" {
			offered[e.modelID] = true
		}
	}
	for _, m := range codexrunner.SupportedModels() {
		if !offered[m] {
			t.Errorf("picker is missing supported Codex model %q", m)
		}
	}
	for m := range offered {
		if codexrunner.ValidateModel(m) != nil {
			t.Errorf("picker offers Codex model %q outside the runner allowlist", m)
		}
	}
}

func TestPickerIncludesFable51AndOpus55ForDirectAPI(t *testing.T) {
	m := newModelPickerModel("", api.ModelFable51, "high", "", "", false, false, false, false, false, nil)

	seen := map[string]pickerEntry{}
	for _, e := range m.allEntries {
		if e.backend == "" {
			seen[e.modelID] = e
		}
	}

	fable, ok := seen[api.ModelFable51]
	if !ok {
		t.Fatalf("Direct API picker missing %s", api.ModelFable51)
	}
	if fable.label != "Fable 5.1" {
		t.Errorf("Fable label = %q, want Fable 5.1", fable.label)
	}

	opus55, ok := seen[api.ModelOpus55]
	if !ok {
		t.Fatalf("Direct API picker missing %s", api.ModelOpus55)
	}
	if opus55.label != "Opus 5.5" {
		t.Errorf("Opus 5.5 label = %q, want Opus 5.5", opus55.label)
	}
	if !opus55.isNew {
		t.Error("Opus 5.5 should carry the NEW badge")
	}
}

func TestPickerDirectAPICursorOnOpus55(t *testing.T) {
	m := newModelPickerModel("", api.ModelOpus55, "high", "", "", false, false, false, false, false, nil)
	cur := m.allEntries[m.cursor]
	if cur.backend != "" || cur.modelID != api.ModelOpus55 {
		t.Errorf("cursor on %s/%s, want direct-api/%s", cur.backend, cur.modelID, api.ModelOpus55)
	}
}

func TestClaudeCodePickerLeadsWithCurrentModels(t *testing.T) {
	want := []struct {
		id       string
		shortcut byte
	}{{api.ModelOpus55, '1'}, {api.ModelSonnet55, '2'}, {api.ModelHaiku55, '3'}}
	for i, w := range want {
		e := ccModels[i]
		if e.modelID != w.id || e.shortcut != w.shortcut || !e.isNew {
			t.Errorf("ccModels[%d] = (%q, %q, new=%v), want (%q, %q, new)", i, e.modelID, e.shortcut, e.isNew, w.id, w.shortcut)
		}
	}
	if !ccModels[0].isFav {
		t.Error("Opus 5.5 should be the Claude Code favourite")
	}
}
