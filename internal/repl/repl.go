// Package repl implements the interactive read-eval-print loop for qmax-code.
// It owns slash-command dispatch, prompt queueing, signal handling, live-feed
// auto-launch, and the bridge between the LLM agent (internal/agent) and the
// terminal UI (internal/tui).
package repl

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Quality-Max/qmax-code/internal/agent"
	"github.com/Quality-Max/qmax-code/internal/api"
	"github.com/Quality-Max/qmax-code/internal/gate"
	"github.com/Quality-Max/qmax-code/internal/session"
	"github.com/Quality-Max/qmax-code/internal/setup"
	"github.com/Quality-Max/qmax-code/internal/sysutil"
	"github.com/Quality-Max/qmax-code/internal/tui"
	"github.com/Quality-Max/qmax-code/internal/update"
	"github.com/Quality-Max/qmax-code/internal/vnc"
)

// Interactive and external entry points used by Run. Tests replace them to
// script the REPL without a TTY, network, or installed coding-agent CLIs.
var (
	readInput           = tui.ReadInput
	runTurnViewport     = tui.RunTurnViewport
	showModelPicker     = tui.ShowModelPicker
	showThemePicker     = tui.ShowThemePicker
	showSessionPicker   = tui.ShowSessionPicker
	showCloudSyncPicker = tui.ShowCloudSyncPicker
	showLiveFeedPicker  = tui.ShowLiveFeedPicker
	showSettingsPicker  = tui.ShowSettingsPicker
	showProviderPicker  = tui.ShowProviderPicker
	captureScreenshot   = tui.CaptureScreenshot
	pasteImage          = tui.PasteImageFromClipboard
	pasteText           = tui.PasteTextFromClipboard
	promptOrchConsent   = setup.PromptOrchConsent
	readSecret          = setup.ReadSecret
	promptAgyLogin      = setup.PromptAgyGoogleLogin
	promptChoice        = setup.PromptChoice
	loginViaBrowser     = setup.LoginViaBrowser
	checkUpdate         = update.Check
	maybeCheckUpdate    = update.MaybeCheck
	readConsent         = (*tui.Terminal).ReadConsent
	runGate             = gate.Run
	openBrowserFeed     = showBrowserFeed
	findClaudeCode      = agent.FindClaudeCode
	findCodex           = agent.FindCodex
	findAgy             = agent.FindAgy
	findOpenCode        = agent.FindOpenCode
)

// Run is the REPL entrypoint. version is the qmax-code build version,
// surfaced in the welcome banner. finalizeReceipt is called inside saveAndExit
// so that signal-based exits (Ctrl+C x2, SIGTERM — which call os.Exit and
// bypass main's deferred finalizer) still write the Exposure Receipt.
func Run(ag *agent.Agent, cliAgent agent.CLIAgent, quietMode bool, version string, finalizeReceipt func()) {
	defer ag.CleanupConversation()
	term := tui.NewTerminal()
	defer term.Close()
	defer func() {
		if cliAgent != nil {
			cliAgent.Cleanup()
		}
	}()

	// Prompt queue — collects prompts typed while the agent is running.
	pq := &session.PromptQueue{}

	sessionID := ag.SessionID
	if !session.IsValidSessionID(sessionID) {
		sessionID = session.GenerateSessionID()
	}
	ag.SessionID = sessionID

	// Initialize structured logger
	ag.Logger = sysutil.NewLogger(sessionID)
	defer ag.Logger.Close()

	// Cloud session tracking — created once when projectID is known.
	var tracker session.CloudSessionTracker
	startCloudSession := func() {
		api := ag.Cfg.Context.API
		projectID := ag.Cfg.Context.ProjectID
		if api == nil || projectID == 0 {
			return
		}
		cfg := ag.AppConfig
		// First eligible session: ask the user once and persist their choice.
		if cfg != nil && cfg.CloudSync == nil {
			session.PromptCloudSyncConsent(cfg, term.ReadConsent)
		}
		if cfg == nil || cfg.CloudSync == nil || !*cfg.CloudSync {
			return
		}
		tracker.StartWithHistory(api, projectID, ag.Cfg.Model, len(ag.History), ag.Usage.TotalTokens())
	}
	completeCloudSession := func() {
		cfg := ag.AppConfig
		if cfg == nil || cfg.CloudSync == nil || !*cfg.CloudSync {
			return
		}
		tracker.CompleteCurrent(ag.Cfg.Context.API, ag.Usage.TotalTokens(), ag.History)
	}
	stopCloudSession := func() {
		tracker.Stop()
	}
	reconcileCloudSession := func() {
		cfg := ag.AppConfig
		if cfg != nil && cfg.CloudSync != nil && !*cfg.CloudSync {
			stopCloudSession()
			return
		}
		startCloudSession()
	}
	switchCloudProject := func(projectID int) bool {
		cfg := ag.AppConfig
		if cfg == nil || cfg.CloudSync == nil || !*cfg.CloudSync {
			return false
		}
		return tracker.SwitchProject(
			ag.Cfg.Context.API, projectID, ag.Cfg.Model, ag.Usage.TotalTokens(), ag.History,
		)
	}

	// Graceful interrupt handling
	var (
		sigMu       sync.Mutex
		lastSigTime time.Time
	)

	// Nothing said yet means nothing to persist: writing here would leave an
	// empty session file behind for every launch and after every /clear.
	hasConversation := func() bool {
		return len(ag.History) > 0 || len(ag.Conversation.Transcript) > 0
	}

	autoSave := func() {
		if !hasConversation() {
			return
		}
		if ag.AppConfig == nil || ag.AppConfig.AutoSave {
			if err := session.SaveSession(sessionID, ag.History, ag.Cfg.Context.ProjectID, ag.Usage, ag.Cfg.Model, ag.Conversation); err != nil {
				term.PrintError("Could not save conversation: " + err.Error())
			}
		}
	}

	saveAndExit := func() {
		if hasConversation() && (ag.AppConfig == nil || ag.AppConfig.AutoSave) {
			if err := session.SaveSession(sessionID, ag.History, ag.Cfg.Context.ProjectID, ag.Usage, ag.Cfg.Model, ag.Conversation); err != nil {
				fmt.Fprintf(os.Stderr, "Could not save conversation: %v\n", err)
			} else {
				fmt.Fprintf(os.Stderr, "Session %s saved.\n", sessionID)
			}
		}
		// Signal exits call os.Exit and bypass Run's deferred cleanup, so the
		// temporary context archive has to be removed here too.
		ag.CleanupConversation()
		completeCloudSession()
		if finalizeReceipt != nil {
			finalizeReceipt()
		}
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		for sig := range sigCh {
			sigMu.Lock()
			now := time.Now()
			if sig == syscall.SIGINT {
				// If agent is streaming or executing tools, cancel it
				ag.CancelCurrent()

				// Double Ctrl+C within 1 second: exit
				if now.Sub(lastSigTime) < time.Second {
					sigMu.Unlock()
					saveAndExit()
					fmt.Println("Goodbye!")
					term.Close()
					os.Exit(0)
				}
				lastSigTime = now
			} else {
				// SIGTERM: exit
				sigMu.Unlock()
				saveAndExit()
				fmt.Println("Goodbye!")
				term.Close()
				os.Exit(0)
			}
			sigMu.Unlock()
		}
	}()

	// Welcome
	if !quietMode {
		term.PrintBanner(version, ag.Cfg.Context)
		fmt.Printf("  %sSession: %s%s\n", tui.ColorDim, sessionID, tui.ColorReset)

		// Hint about recent session if one exists
		if recent, err := session.ListSessions(1); err == nil && len(recent) > 0 {
			age := time.Since(recent[0].UpdatedAt)
			if age < 24*time.Hour {
				fmt.Printf("  %sRecent session: %s (%d turns, %s ago) — type /resume to continue%s\n",
					tui.ColorDim, recent[0].ID, recent[0].Turns, formatDuration(age), tui.ColorReset)
			}
		}

		// QUA-578: surface the 2026-06-15 Anthropic Agent SDK credit cutover
		// for cc-backend users. Shown at most once per local day to avoid
		// nagging. The two phrasings (pre/post cutover) reflect the actual
		// billing change documented at
		// https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan.
		if ag.Cfg.Context != nil && ag.Cfg.Context.Backend == "cc" {
			maybePrintSDKCreditBanner()
		}

		// Self-update proposal: when a newer release exists, offer to install
		// it (y/N). Rate-limited to once per day; a declined version is not
		// re-offered. Disable with QMAX_NO_UPDATE_CHECK=1.
		maybeProposeUpdate(term, version)

		fmt.Println()
	}
	term.SetSessionPrompt(sessionID)

	var inputHistory []string
	var lastCtrlC time.Time
	sessionStarted := time.Now()
	var lastTask string
	var lastTurnDur time.Duration
	var lastContextTokens int

	// Coding-plan usage windows — one tracker per subscription quota, so the
	// status bar and /plan can show how much of the rolling 5-hour limit is
	// spent and when it resets. /cc, /codex, and /opencode switch between
	// independent plans mid-session, so a single shared tracker would combine
	// turns and exhaustion state belonging to different subscriptions.
	// Non-plan backends never record, so their trackers stay inert.
	planWindows := map[string]*api.PlanWindow{}
	planWindowFor := func(backend string) *api.PlanWindow {
		key := planWindowKey(backend, ag.AppConfig)
		w, ok := planWindows[key]
		if !ok {
			w = api.PlanWindowFromConfig(ag.AppConfig)
			planWindows[key] = w
		}
		return w
	}

	inputStatus := func() *tui.StatusInfo {
		backend := "api"
		if ag.Cfg.Context != nil && ag.Cfg.Context.Backend != "" {
			backend = ag.Cfg.Context.Backend
		}
		model := ag.Cfg.Model
		effort, permissionMode := "", ""
		if ag.AppConfig != nil {
			if ag.AppConfig.ModelOverride != "" {
				model = ag.AppConfig.ModelOverride
			}
			effort = ag.AppConfig.Effort
			if backend != "api" {
				permissionMode = ag.AppConfig.OrchPermissionMode
			}
			if backend == "codex" {
				model = codexModelLabel(ag.AppConfig.CodexModel)
				permissionMode = "codex policy"
			}
		}
		// Report the window belonging to the backend that is actually active.
		planWindow := planWindowFor(backend)
		return &tui.StatusInfo{
			Backend:        backend,
			Model:          model,
			Effort:         effort,
			PermissionMode: permissionMode,
			OutputVerbose:  ag.Cfg.OutputVerbose,
			Task:           lastTask,
			TokensIn:       ag.Usage.TotalInputTokens(),
			TokensOut:      ag.Usage.OutputTokens,
			ContextUsed:    lastContextTokens,
			ContextWindow:  api.ContextWindow(model),
			LastTurnDur:    lastTurnDur,
			SessionStarted: sessionStarted,
			PlanActive:     isPlanBackend(backend) && planWindow.Active(time.Now()),
			PlanRemaining:  planWindow.Remaining(time.Now()),
			PlanTurns:      planWindow.Turns,
			PlanExhausted:  planWindow.Exhausted,
		}
	}

	// Prompt consent and open cloud session at startup (idempotent — safe to call again later).
	startCloudSession()

	// Checked once per prompt so every switch path (/orch, /cc, /gemma, …) gets
	// the same reminder without each one having to remember it.
	lastBackend := backendIdentity(ag, cliAgent)
	for {
		if current := backendIdentity(ag, cliAgent); current != lastBackend {
			lastBackend = current
			if hint := ag.HandoffSwitchHint(); hint != "" {
				term.PrintSystem(hint)
			}
		}
		var input string
		var turnImages []tui.ImageAttachment
		inputWasPasted := false

		// Drain the prompt queue before blocking on interactive input.
		// This processes prompts the user typed while the agent was running.
		if queued, ok := pq.Pop(); ok {
			input = queued
			remaining := pq.Len()
			fmt.Println()
			if remaining > 0 {
				term.PrintSystem(fmt.Sprintf("processing queued prompt  (%d more in queue)", remaining))
			} else {
				term.PrintSystem("processing queued prompt")
			}
			fmt.Println()
			inputHistory = append(inputHistory, redactSecretInput(input))
		} else {
			result := readInput(term.Prompt(), inputHistory, ag.Cfg.OutputVerbose, inputStatus())

			if result.OutputToggle {
				toggleOutputVerbose(ag, cliAgent, term)
				continue
			}

			// Handle Ctrl+C: double-tap within 1s exits
			if result.CtrlC {
				now := time.Now()
				if now.Sub(lastCtrlC) < time.Second {
					saveAndExit()
					fmt.Fprintf(os.Stderr, "Goodbye!\n")
					return
				}
				lastCtrlC = now
				continue
			}

			input = strings.TrimSpace(result.Text)
			if input == "" {
				continue
			}
			inputWasPasted = result.Pasted
			inputHistory = append(inputHistory, redactSecretInput(input))
		}

		// Built-in commands
		switch {
		case input == "/quit" || input == "/exit" || input == "/q":
			saveAndExit()
			fmt.Fprintf(os.Stderr, "Goodbye!\n")
			return
		case input == "/update":
			rel, err := checkUpdate(version)
			switch {
			case err != nil:
				fmt.Printf("  %s✗ %v%s\n", tui.ColorRed, err, tui.ColorReset)
			case rel == nil:
				fmt.Printf("  %s✓ qmax-code %s is up to date%s\n", tui.ColorGreen, version, tui.ColorReset)
			default:
				fmt.Printf("  Update available: %s (you have %s)\n", rel.Version, version)
				applyUpdate(term, rel)
			}

		case input == "/help":
			printHelp()
			continue
		case input == "/gate" || strings.HasPrefix(input, "/gate "):
			base, err := parseGateCommand(input)
			if err != nil {
				term.PrintError(err.Error())
				continue
			}
			result := runGate(context.Background(), gate.Options{
				Base: base,
				Dir:  ".",
				OnProgress: func(message string) {
					term.PrintSystem("Gate: " + message)
				},
			})
			gate.WriteText(os.Stdout, result)
			continue
		case input == "/clear":
			ag.ClearHistory()
			lastContextTokens = 0
			resetCLIConversation(cliAgent)
			// Rotate to a fresh ID instead of overwriting the saved file with an
			// empty one: /clear starts a new conversation, it does not delete the
			// previous one, which stays resumable via /sessions.
			sessionID = session.GenerateSessionID()
			ag.SessionID = sessionID
			term.PrintSystem("Conversation cleared.")
			continue
		case strings.HasPrefix(input, "/project "):
			if ag.Cfg.Context.LocalOnly {
				printStandaloneCloudUnavailable(term, "/project")
				continue
			}
			id := strings.TrimPrefix(input, "/project ")
			var pid int
			if _, err := fmt.Sscanf(id, "%d", &pid); err == nil {
				movedCloudSession := switchCloudProject(pid)
				ag.Cfg.Context.ProjectID = pid
				term.PrintSystem(fmt.Sprintf("Project set to #%d", pid))
				if movedCloudSession {
					term.PrintSystem(fmt.Sprintf("Cloud session moved to project #%d", pid))
				}
			} else {
				term.PrintError("Invalid project ID")
			}
			continue
		case input == "/context":
			printContext(ag.Cfg.Context, term)
			continue
		case strings.HasPrefix(input, "/handoff"):
			if handleHandoffCommand(input, ag, term) {
				autoSave()
			}
			continue
		case input == "/connect":
			handleConnect(ag, term)
			continue
		case input == "/disconnect":
			handleDisconnect(ag, term)
			continue
		case input == "/reconnect":
			reconnectMCPTransport(cliAgent, term)
			continue
		case input == "/status":
			term.PrintStatusInfo(ag.Cfg.Context, ag.Usage, ag.Cfg.Model, planWindowFor(currentBackend(ag)))
			continue
		case input == "/cost":
			term.PrintCostSummary(ag.Usage, ag.Cfg.Model, planWindowFor(currentBackend(ag)))
			continue
		case input == "/plan":
			if w := planWindowFor(currentBackend(ag)); !w.Started() {
				term.PrintSystem("No coding-plan window yet — run a turn on a cc/codex/opencode backend first.")
			} else {
				term.PrintPlanWindow(w)
			}
			continue
		case input == "/resume" || strings.HasPrefix(input, "/resume "):
			resumeTarget := strings.TrimPrefix(input, "/resume ")
			resumeTarget = strings.TrimSpace(resumeTarget)
			var sess *session.Session
			var loadErr error
			if resumeTarget == "" || resumeTarget == "/resume" || resumeTarget == "last" {
				sess, loadErr = session.LoadLastSession()
			} else if !session.IsValidSessionID(resumeTarget) {
				// Block path traversal (e.g. "../etc/passwd") at the call
				// site so the user input never reaches the filesystem layer.
				loadErr = fmt.Errorf("invalid session ID %q", resumeTarget)
			} else {
				sess, loadErr = session.LoadSession(resumeTarget)
			}
			if loadErr != nil {
				term.PrintError(fmt.Sprintf("Cannot resume: %v", loadErr))
				term.PrintSystem("Use /sessions to see available sessions")
			} else {
				session.SanitizeSessionMessages(sess.Messages)
				resetCLIConversation(cliAgent)
				ag.RestoreConversation(sess.Messages, sess.Conversation)
				ag.Usage = sess.Usage
				sessionID = sess.ID
				ag.SessionID = sess.ID
				lastContextTokens = 0
				if !ag.Cfg.Context.LocalOnly && sess.ProjectID > 0 {
					ag.Cfg.Context.ProjectID = sess.ProjectID
				}
				term.SetSessionPrompt(sessionID)
				term.PrintSystem(fmt.Sprintf("Resumed session %s (%d turns, project #%d)",
					sess.ID, sess.Turns, sess.ProjectID))
			}
			continue
		case input == "/sessions":
			sessions, err := session.ListSessions(10)
			if err != nil || len(sessions) == 0 {
				term.PrintSystem("No saved sessions.")
				continue
			}
			items := make([]tui.SessionPickerItem, len(sessions))
			for i, s := range sessions {
				items[i] = tui.SessionPickerItem{ID: s.ID, UpdatedAt: s.UpdatedAt, Turns: s.Turns, Tokens: s.Tokens, ProjectID: s.ProjectID, Model: s.Model}
			}
			chosenID, ok := showSessionPicker(items, sessionID)
			if !ok {
				continue
			}
			// Belt-and-suspenders: chosenID came from session.ListSessions()
			// (filenames we wrote ourselves) but validate before LoadSession
			// to make the no-traversal invariant visible to SAST.
			if !session.IsValidSessionID(chosenID) {
				term.PrintError(fmt.Sprintf("Invalid session ID %q", chosenID))
				continue
			}
			sess, loadErr := session.LoadSession(chosenID)
			if loadErr != nil {
				term.PrintError(fmt.Sprintf("Cannot resume: %v", loadErr))
			} else {
				session.SanitizeSessionMessages(sess.Messages)
				resetCLIConversation(cliAgent)
				ag.RestoreConversation(sess.Messages, sess.Conversation)
				ag.Usage = sess.Usage
				sessionID = sess.ID
				ag.SessionID = sess.ID
				lastContextTokens = 0
				if !ag.Cfg.Context.LocalOnly && sess.ProjectID > 0 {
					ag.Cfg.Context.ProjectID = sess.ProjectID
				}
				term.SetSessionPrompt(sessionID)
				term.PrintSystem(fmt.Sprintf("Resumed session %s (%d turns, project #%d)",
					sess.ID, sess.Turns, sess.ProjectID))
			}
			continue
		case input == "/save":
			if err := session.SaveSession(sessionID, ag.History, ag.Cfg.Context.ProjectID, ag.Usage, ag.Cfg.Model, ag.Conversation); err != nil {
				term.PrintError(fmt.Sprintf("Failed to save: %v", err))
			} else {
				term.PrintSystem(fmt.Sprintf("Session %s saved.", sessionID))
			}
			continue
		case input == "/config":
			printConfigInfo(ag.AppConfig, ag.Cfg.Context, term)
			continue
		case input == "/providers" || strings.HasPrefix(input, "/providers "):
			handleProviders(input, ag, term)
			continue
		case input == "/skills":
			setup.PrintSkillsStatus(term)
			continue
		case input == "/skills install":
			setup.InstallSkillsAll(term)
			continue
		case input == "/set":
			handleSetCommand(input, ag, term)
			reconcileCloudSession()
			continue
		case input == "/settings" || strings.HasPrefix(input, "/settings "):
			runSettingsPicker(ag, term)
			reconcileCloudSession()
			continue

		case input == "/queue":
			items := pq.Peek()
			if len(items) == 0 {
				term.PrintSystem("Queue is empty. Type /queue <prompt> to add, or just type while the agent is running.")
			} else {
				term.PrintSystem(fmt.Sprintf("%d prompt(s) queued:", len(items)))
				for i, it := range items {
					truncated := it
					if len(truncated) > 80 {
						truncated = truncated[:77] + "..."
					}
					fmt.Printf("  %s[%d]%s %s\n", tui.ColorDim, i+1, tui.ColorReset, truncated)
				}
			}
			continue

		case input == "/queue clear":
			n := pq.Clear()
			if n == 0 {
				term.PrintSystem("Queue was already empty.")
			} else {
				term.PrintSystem(fmt.Sprintf("Cleared %d queued prompt(s).", n))
			}
			continue

		case strings.HasPrefix(input, "/queue "):
			queued := strings.TrimSpace(strings.TrimPrefix(input, "/queue "))
			if queued != "" {
				pq.Push(queued)
				term.PrintSystem(fmt.Sprintf("queued [%d]: %s", pq.Len(), queued))
			}
			continue
		case input == "/orch":
			// Show the unified model + effort TUI picker and apply the selection instantly.
			cfg := ag.AppConfig
			if cfg == nil {
				term.PrintError("api.Config not loaded.")
				continue
			}

			// Determine the picker's "currentBackend" — include ollama as a backend value.
			currentBackend := cfg.Backend
			if ag.Mode == agent.OllamaModeFull {
				currentBackend = "ollama"
			}
			currentModelID := cfg.ModelOverride
			if currentBackend == "codex" {
				currentModelID = cfg.CodexModel
			}
			currentEffort := cfg.Effort
			if currentBackend == "cerebras" {
				currentModelID = api.ResolveCerebrasModel(cfg.CerebrasModel)
				currentEffort = api.NormalizeCerebrasReasoningEffort(cfg.CerebrasReasoningEffort)
				if currentEffort == "" || currentEffort == "none" {
					currentEffort = "low"
				}
			}
			if len(cfg.ActiveProviders()) > 0 && findOpenCode() != "" {
				term.PrintSystem("Querying opencode models for your enabled providers…")
			}
			ocModels, modelQueryWarnings := buildOpenCodeModelEntries(cfg, ag.Cfg.Context)
			for _, w := range modelQueryWarnings {
				term.PrintError(w)
			}
			if len(ocModels) == 0 {
				ocModels = openCodeSetupEntries()
			}
			result := showModelPicker(tui.ModelPickerOpts{
				CurrentBackend:    currentBackend,
				CurrentModelID:    currentModelID,
				Effort:            currentEffort,
				OllamaURL:         cfg.OllamaURL,
				OllamaModel:       cfg.OllamaModel,
				CCInstalled:       findClaudeCode() != "",
				CodexInstalled:    findCodex() != "",
				AgyInstalled:      findAgy() != "",
				CerebrasKeySet:    cfg.CerebrasKey != "",
				OpenCodeInstalled: findOpenCode() != "",
				OpenCodeModels:    ocModels,
			})
			if !result.Confirmed {
				continue
			}

			if result.Backend == "opencode-enable" {
				enableProvider(cfg, result.ModelID, ag, term)
				continue
			}

			// ── Ollama selected ───────────────────────────────────────────────
			if result.Backend == "ollama" {
				if cfg.OllamaURL == "" || cfg.OllamaModel == "" {
					term.PrintError("Ollama not configured. Set ollama_url and ollama_model first.")
					term.PrintSystem("  qmax-code config set ollama_url https://llm2.qualitymax.io")
					term.PrintSystem("  qmax-code config set ollama_model llama3.2:3b")
					continue
				}
				// Reject malformed/unsupported URL schemes (file://, javascript:, …)
				// before they reach the HTTP client.
				if err := agent.ValidateOllamaURL(cfg.OllamaURL); err != nil {
					term.PrintError(fmt.Sprintf("Ollama URL rejected: %v", err))
					continue
				}
				if ag.Ollama == nil {
					ag.Ollama = agent.NewOllamaClient(cfg)
				}
				if cliAgent != nil {
					cliAgent.Cleanup()
					cliAgent = nil
				}
				ag.Mode = agent.OllamaModeFull
				ag.Cerebras = nil
				cfg.Backend = ""
				ag.Cfg.Context.Backend = ""
				_ = cfg.Save()
				term.PrintSystem(fmt.Sprintf("Backend: Ollama  model: %s  endpoint: %s", cfg.OllamaModel, sysutil.MaskURL(cfg.OllamaURL)))
				continue
			}

			// ── Cerebras selected ─────────────────────────────────────────────
			if result.Backend == "cerebras" {
				// Prompt for the API key now if it isn't configured yet. Optional —
				// leaving it blank cancels the switch without changing anything.
				if cfg.CerebrasKey == "" {
					term.PrintSystem("Cerebras needs an API key (get one at https://cloud.cerebras.ai).")
					key := readSecret("  Paste your Cerebras key (blank to cancel): ")
					if key == "" {
						term.PrintSystem("No key entered — backend not changed.")
						continue
					}
					looks, verr := api.ValidateCerebrasKey(key)
					if verr != nil {
						term.PrintError(fmt.Sprintf("That doesn't look like an API key (%v). Backend not changed.", verr))
						continue
					}
					if !looks {
						term.PrintSystem("  Note: key doesn't start with \"csk-\" — saving anyway.")
					}
					if err := api.SaveCerebrasKey(key); err != nil {
						term.PrintError(fmt.Sprintf("Could not save key: %v", err))
						continue
					}
					cfg.CerebrasKey = key
					term.PrintSystem("  Saved to OS keychain.")
				}
				// Apply the chosen Cerebras model.
				if result.ModelID != "" {
					cfg.CerebrasModel = api.ResolveCerebrasModel(result.ModelID)
				}
				if api.IsCerebrasGemma4Model(cfg.CerebrasModel) {
					cfg.CerebrasReasoningEffort = api.NormalizeCerebrasReasoningEffort(result.Effort)
				}
				// Tear down any active CLI agent / Ollama mode.
				if cliAgent != nil {
					cliAgent.Cleanup()
					cliAgent = nil
				}
				ag.Mode = agent.OllamaModeOff
				ag.Cerebras = agent.NewCerebrasClient(cfg)
				cfg.Backend = "cerebras"
				ag.Cfg.Context.Backend = "cerebras"
				_ = cfg.Save()
				if api.IsCerebrasGemma4Model(cfg.CerebrasModel) {
					term.PrintSystem(fmt.Sprintf("Backend: Cerebras  model: %s  reasoning: %s", cfg.CerebrasModel, cfg.CerebrasReasoningEffort))
				} else {
					term.PrintSystem(fmt.Sprintf("Backend: Cerebras  model: %s", cfg.CerebrasModel))
				}
				continue
			}

			if result.Backend == "" && !anthropicBackendAvailable(ag, term) {
				continue
			}

			// ── Validate the chosen CLI is actually installed ─────────────────
			switch result.Backend {
			case "cc":
				if findClaudeCode() == "" {
					term.PrintError("Claude Code ('claude') not found. Install it first.")
					term.PrintSystem("  https://claude.ai/download")
					continue
				}
			case "codex":
				if findCodex() == "" {
					term.PrintError("Codex CLI ('codex') not found.")
					term.PrintSystem("  npm install -g @openai/codex")
					continue
				}
			case "agy":
				if findAgy() == "" {
					term.PrintError("Antigravity CLI ('agy') not found.")
					term.PrintSystem("  curl -fsSL https://antigravity.google/cli/install.sh | bash")
					term.PrintSystem("  Then run `agy` and sign in with Google")
					continue
				}
			case "opencode":
				if findOpenCode() == "" {
					term.PrintError("opencode CLI ('opencode') not found.")
					term.PrintSystem("  curl -fsSL https://opencode.ai/install | bash")
					continue
				}
			}

			// Consent gate: required before activating CC/Codex (autonomous shell + edits).
			if result.Backend != "" {
				consent := promptOrchConsent(cfg, result.Backend)
				if !consent.Proceed {
					term.PrintSystem("Backend not changed.")
					continue
				}
				cfg.OrchPermissionMode = consent.PermissionMode
				cfg.OrchGlobalInstall = consent.GlobalInstall
				if consent.GlobalInstall {
					if !setup.IsOrchInstalled(result.Backend) {
						setup.RunOrch(result.Backend, term)
					}
				}
				// opencode manages its config and skills directly: its consent flow
				// skips the global-install prompt and WriteOpenCodeConfig runs
				// unconditionally below, so its skills sync on activation regardless
				// of GlobalInstall — matching the unconditional startup sync in
				// main.go. cc/codex skills stay behind the explicit opt-in above.
				if consent.GlobalInstall || result.Backend == "opencode" {
					setup.InstallSkillsReport(result.Backend, term)
				}
				if result.Backend == "agy" {
					promptAgyLogin(findAgy())
				}
			}

			// Tear down current CLI agent and disable Ollama/Cerebras if switching away.
			if cliAgent != nil {
				cliAgent.Cleanup()
				cliAgent = nil
			}
			deactivateEmbeddedBackends(ag)

			// Spin up the new agent with selected model + effort.
			switch result.Backend {
			case "cc":
				cliAgent = agent.NewCCAgent(findClaudeCode(), result.ModelID, result.Effort, cfg.OrchPermissionMode, cfg.OutputVerbose, cfg.NarrateToolCalls, ag.Cfg.Context)
				term.PrintSystem(fmt.Sprintf("Backend: Claude Code  model: %s  effort: %s", result.ModelID, result.Effort))
			case "codex":
				ca := agent.NewCodexAgent(findCodex(), result.ModelID, result.Effort, cfg.OutputVerbose, cfg.NarrateToolCalls, ag.Cfg.Context)
				if err := ca.WriteMCPConfig(); err != nil {
					term.PrintSystem(fmt.Sprintf("Warning: Codex MCP config: %v", err))
				}
				cliAgent = ca
				term.PrintSystem(fmt.Sprintf("Backend: Codex  model: %s  policy: Codex config  prompt effort: %s", codexModelLabel(result.ModelID), result.Effort))
			case "agy":
				aa := agent.NewAgyAgent(findAgy(), result.ModelID, result.Effort, cfg.OrchPermissionMode, cfg.OutputVerbose, cfg.NarrateToolCalls, ag.Cfg.Context)
				if err := aa.WriteMCPConfig(); err != nil {
					term.PrintSystem(fmt.Sprintf("Warning: Antigravity MCP config: %v", err))
				}
				cliAgent = aa
				term.PrintSystem(fmt.Sprintf("Backend: Antigravity  model: %s  effort: %s  (Google OAuth)", agyModelLabel(result.ModelID), result.Effort))
			case "opencode":
				oc := agent.NewOpenCodeAgent(findOpenCode(), result.ModelID, result.Effort, cfg.OrchPermissionMode, cfg.OutputVerbose, cfg, ag.Cfg.Context)
				if _, err := agent.WriteOpenCodeConfig(cfg, ag.Cfg.Context, cfg.OrchPermissionMode); err != nil {
					term.PrintSystem(fmt.Sprintf("Warning: opencode config: %v", err))
				}
				cliAgent = oc
				term.PrintSystem(fmt.Sprintf("Backend: opencode  model: %s  effort: %s", result.ModelID, result.Effort))
			default:
				applyAPIModelSelection(ag, result.ModelID)
				term.PrintSystem(fmt.Sprintf("Backend: Anthropic API  model: %s", result.ModelID))
			}

			cfg.Backend = result.Backend
			persistOrchModelSelection(cfg, result.Backend, result.ModelID)
			cfg.Effort = result.Effort
			ag.Cfg.Context.Backend = result.Backend
			_ = cfg.Save()
			continue

		case input == "/theme":
			cfg := ag.AppConfig
			if cfg == nil {
				term.PrintError("api.Config not loaded.")
				continue
			}
			chosen, ok := showThemePicker(cfg.Theme)
			if !ok {
				continue
			}
			if err := tui.SaveTheme(cfg, chosen); err != nil {
				term.PrintError(fmt.Sprintf("Failed to save config: %v", err))
			} else {
				tui.ApplyTheme(tui.ThemeByName(chosen))
				term.PrintSystem(fmt.Sprintf("Theme set to: %s", chosen))
			}
			continue

		case input == "/cloudsync":
			if ag.Cfg.Context.LocalOnly {
				printStandaloneCloudUnavailable(term, "/cloudsync")
				continue
			}
			cfg := ag.AppConfig
			if cfg == nil {
				term.PrintError("api.Config not loaded.")
				continue
			}
			enabled, ok := showCloudSyncPicker(cfg.CloudSync)
			if !ok {
				continue
			}
			v := enabled
			cfg.CloudSync = &v
			if !enabled {
				// Withdraw consent before persisting the preference. If saving fails,
				// the in-memory opt-out still prevents the active session from ever
				// uploading pending history later in this run.
				stopCloudSession()
			}
			if err := cfg.Save(); err != nil {
				term.PrintError(fmt.Sprintf("Failed to save config: %v", err))
				continue
			}
			if enabled {
				term.PrintSystem("Cloud session sync enabled.")
				// Open the cloud session immediately so the rest of this run is tracked.
				startCloudSession()
			} else {
				term.PrintSystem("Cloud session sync disabled.")
			}
			continue

		case input == "/cc", input == "/codex", input == "/api", input == "/opencode", input == "/agy":
			// Instant backend switching — no restart needed.
			cfg := ag.AppConfig
			if cfg == nil {
				term.PrintError("api.Config not loaded.")
				continue
			}

			var wantBackend string
			switch input {
			case "/cc":
				wantBackend = "cc"
			case "/codex":
				wantBackend = "codex"
			case "/agy":
				wantBackend = "agy"
			case "/opencode":
				wantBackend = "opencode"
			case "/api":
				wantBackend = ""
			}

			// If same backend requested, turn it off (toggle behaviour).
			if cfg.Backend == wantBackend && wantBackend != "" {
				wantBackend = ""
			}
			if wantBackend == "" && !anthropicBackendAvailable(ag, term) {
				continue
			}

			// opencode pre-flight — validate BEFORE tearing down the active agent
			// so a failed switch leaves the current backend intact. Also resolves
			// a valid provider/model: the global ModelOverride may hold a model
			// from a different backend (e.g. gpt-5.6 from Codex), which must never
			// be passed to opencode.
			if wantBackend == "opencode" {
				if findOpenCode() == "" {
					term.PrintError("'opencode' CLI not found.")
					term.PrintSystem("  curl -fsSL https://opencode.ai/install | bash")
					continue
				}
				if len(cfg.ActiveProviders()) == 0 {
					term.PrintSystem("No opencode providers enabled yet. Turn one on with /providers, then pick a model in /orch.")
					continue
				}
				model, ok := resolveOpenCodeModelOverride(cfg, ag.Cfg.Context)
				if !ok {
					term.PrintError("No opencode models available for your enabled providers. Check keys with /providers or pick a model in /orch.")
					continue
				}
				consent := promptOrchConsent(cfg, "opencode")
				if !consent.Proceed {
					term.PrintSystem("Backend not changed.")
					continue
				}
				cfg.OrchPermissionMode = consent.PermissionMode
				cfg.ModelOverride = model
			}

			if wantBackend == "agy" {
				if findAgy() == "" {
					term.PrintError("'agy' CLI not found.")
					term.PrintSystem("  curl -fsSL https://antigravity.google/cli/install.sh | bash")
					term.PrintSystem("  Then run `agy` and sign in with Google")
					continue
				}
				consent := promptOrchConsent(cfg, "agy")
				if !consent.Proceed {
					term.PrintSystem("Backend not changed.")
					continue
				}
				cfg.OrchPermissionMode = consent.PermissionMode
				cfg.OrchGlobalInstall = consent.GlobalInstall
				if consent.GlobalInstall {
					if !setup.IsOrchInstalled("agy") {
						setup.RunOrch("agy", term)
					}
					setup.InstallSkillsReport("agy", term)
				}
				promptAgyLogin(findAgy())
			}

			// Tear down current CLI agent.
			if cliAgent != nil {
				cliAgent.Cleanup()
				cliAgent = nil
			}
			deactivateEmbeddedBackends(ag)

			switch wantBackend {
			case "cc":
				bin := findClaudeCode()
				if bin == "" {
					term.PrintError("'claude' CLI not found. Install Claude Code first.")
					term.PrintSystem("  https://claude.ai/download")
					continue
				}
				consent := promptOrchConsent(cfg, "cc")
				if !consent.Proceed {
					term.PrintSystem("Backend not changed.")
					continue
				}
				cfg.OrchPermissionMode = consent.PermissionMode
				cfg.OrchGlobalInstall = consent.GlobalInstall
				if consent.GlobalInstall {
					if !setup.IsOrchInstalled("cc") {
						setup.RunOrch("cc", term)
					}
					setup.InstallSkillsReport("cc", term)
				}
				cliAgent = agent.NewCCAgent(bin, cfg.ModelOverride, cfg.Effort, cfg.OrchPermissionMode, cfg.OutputVerbose, cfg.NarrateToolCalls, ag.Cfg.Context)
				cfg.Backend = "cc"
				_ = cfg.Save()
				term.PrintSystem(fmt.Sprintf("Backend → Claude Code (%s) · %s mode", bin, cfg.OrchPermissionMode))

			case "codex":
				bin := findCodex()
				if bin == "" {
					term.PrintError("'codex' CLI not found.")
					term.PrintSystem("  npm install -g @openai/codex")
					continue
				}
				consent := promptOrchConsent(cfg, "codex")
				if !consent.Proceed {
					term.PrintSystem("Backend not changed.")
					continue
				}
				cfg.OrchPermissionMode = consent.PermissionMode
				cfg.OrchGlobalInstall = consent.GlobalInstall
				if consent.GlobalInstall {
					if !setup.IsOrchInstalled("codex") {
						setup.RunOrch("codex", term)
					}
					setup.InstallSkillsReport("codex", term)
				}
				ca := agent.NewCodexAgent(bin, cfg.CodexModel, cfg.Effort, cfg.OutputVerbose, cfg.NarrateToolCalls, ag.Cfg.Context)
				if err := ca.WriteMCPConfig(); err != nil {
					term.PrintSystem(fmt.Sprintf("Warning: MCP config: %v", err))
				}
				cliAgent = ca
				cfg.Backend = "codex"
				_ = cfg.Save()
				term.PrintSystem(fmt.Sprintf("Backend → Codex (%s) · Codex config policy", bin))

			case "agy":
				bin := findAgy()
				aa := agent.NewAgyAgent(bin, cfg.ModelOverride, cfg.Effort, cfg.OrchPermissionMode, cfg.OutputVerbose, cfg.NarrateToolCalls, ag.Cfg.Context)
				if err := aa.WriteMCPConfig(); err != nil {
					term.PrintSystem(fmt.Sprintf("Warning: MCP config: %v", err))
				}
				cliAgent = aa
				cfg.Backend = "agy"
				_ = cfg.Save()
				term.PrintSystem(fmt.Sprintf("Backend → Antigravity (%s) · Google OAuth · %s mode", bin, cfg.OrchPermissionMode))

			case "opencode":
				// Pre-flight above already validated the CLI, providers, model, and
				// consent (and set cfg.ModelOverride / cfg.OrchPermissionMode).
				bin := findOpenCode()
				oc := agent.NewOpenCodeAgent(bin, cfg.ModelOverride, cfg.Effort, cfg.OrchPermissionMode, cfg.OutputVerbose, cfg, ag.Cfg.Context)
				if _, err := agent.WriteOpenCodeConfig(cfg, ag.Cfg.Context, cfg.OrchPermissionMode); err != nil {
					term.PrintSystem(fmt.Sprintf("Warning: opencode config: %v", err))
				}
				cliAgent = oc
				cfg.Backend = "opencode"
				_ = cfg.Save()
				term.PrintSystem(fmt.Sprintf("Backend → opencode (%s) · %s · model %s", bin, cfg.OrchPermissionMode, cfg.ModelOverride))

			default:
				cfg.Backend = ""
				_ = cfg.Save()
				term.PrintSystem("Backend → Anthropic API (direct)")
			}
			ag.Cfg.Context.Backend = cfg.Backend
			continue

		case input == "/gemma" || strings.HasPrefix(input, "/gemma "):
			// Activate Gemma 4 31B on Cerebras in one shot — the Cerebras +
			// Gemma 4 hackathon entrypoint. Selects the multimodal model,
			// sets reasoning_effort, and flips the live backend. Optional
			// argument: none|low|medium|high (default low). "/gemma off"
			// returns to the direct Anthropic API backend.
			cfg := ag.AppConfig
			if cfg == nil {
				term.PrintError("api.Config not loaded.")
				continue
			}
			arg := strings.TrimSpace(strings.TrimPrefix(input, "/gemma"))

			if strings.EqualFold(arg, "off") || strings.EqualFold(arg, "api") {
				if !anthropicBackendAvailable(ag, term) {
					continue
				}
				deactivateEmbeddedBackends(ag)
				if cliAgent != nil {
					cliAgent.Cleanup()
					cliAgent = nil
				}
				cfg.Backend = ""
				ag.Cfg.Context.Backend = ""
				_ = cfg.Save()
				term.PrintSystem("Gemma disabled → Anthropic API (direct)")
				continue
			}

			effort := "low" // default: thinking on, but fast
			if arg != "" {
				if !api.ValidCerebrasReasoningEffort(arg) {
					term.PrintError(fmt.Sprintf("Usage: /gemma [none|low|medium|high|off]; %q is invalid.", arg))
					continue
				}
				effort = api.NormalizeCerebrasReasoningEffort(arg)
			}

			if cfg.CerebrasKey == "" {
				term.PrintSystem("Cerebras needs an API key (get one at https://cloud.cerebras.ai).")
				key := readSecret("  Paste your Cerebras key (blank to cancel): ")
				if key == "" {
					term.PrintSystem("No key entered — Gemma not activated.")
					continue
				}
				looks, verr := api.ValidateCerebrasKey(key)
				if verr != nil {
					term.PrintError(fmt.Sprintf("That doesn't look like an API key (%v). Gemma not activated.", verr))
					continue
				}
				if !looks {
					term.PrintSystem("  Note: key doesn't start with \"csk-\" — saving anyway.")
				}
				if err := api.SaveCerebrasKey(key); err != nil {
					term.PrintError(fmt.Sprintf("Could not save key: %v", err))
					continue
				}
				cfg.CerebrasKey = key
				term.PrintSystem("  Saved to OS keychain.")
			}

			cfg.CerebrasModel = api.CerebrasGemma4Model
			cfg.CerebrasReasoningEffort = effort
			if cliAgent != nil {
				cliAgent.Cleanup()
				cliAgent = nil
			}
			ag.Mode = agent.OllamaModeOff
			ag.Cerebras = agent.NewCerebrasClient(cfg)
			cfg.Backend = "cerebras"
			ag.Cfg.Context.Backend = "cerebras"
			_ = cfg.Save()

			reasoningLabel := "reasoning off"
			if effort == "low" || effort == "medium" || effort == "high" {
				reasoningLabel = "reasoning: " + effort
			}
			term.PrintSystem(fmt.Sprintf("Backend: Cerebras · model: %s · %s", cfg.CerebrasModel, reasoningLabel))
			term.PrintSystem("Multimodal: /screenshot or /paste a page → Gemma 4 reads it and generates a Playwright test.")
			continue

		case input == "/ollama":
			// Cycle through modes: off → chat → full → off
			cfg := ag.AppConfig
			if cfg == nil || cfg.OllamaURL == "" || cfg.OllamaModel == "" {
				term.PrintError("Ollama not configured. Set it first:")
				term.PrintSystem("  qmax-code config set ollama_url https://user:pass@llm.example.com")
				term.PrintSystem("  qmax-code config set ollama_model gemma3:4b-it-q4_K_M")
				continue
			}
			if err := agent.ValidateOllamaURL(cfg.OllamaURL); err != nil {
				term.PrintError(fmt.Sprintf("Ollama URL rejected: %v", err))
				continue
			}
			if ag.Ollama == nil {
				ag.Ollama = agent.NewOllamaClient(cfg)
			}
			if cliAgent != nil {
				cliAgent.Cleanup()
				cliAgent = nil
			}
			ag.Cerebras = nil
			if ag.Cfg.AnthropicKey == "" {
				ag.Mode = agent.OllamaModeFull
				term.PrintSystem(fmt.Sprintf("Ollama remains in FULL mode (%s): no Anthropic fallback is configured.", ag.Ollama.AgentModel))
				continue
			}
			switch ag.Mode {
			case agent.OllamaModeOff:
				ag.Mode = agent.OllamaModeChat
				term.PrintSystem(fmt.Sprintf("Ollama: CHAT mode (%s) — chat via local model, tools via Claude", ag.Ollama.Model))
			case agent.OllamaModeChat:
				ag.Mode = agent.OllamaModeFull
				term.PrintSystem(fmt.Sprintf("Ollama: FULL mode (%s) — everything via local model (no Claude)", ag.Ollama.AgentModel))
			case agent.OllamaModeFull:
				ag.Mode = agent.OllamaModeOff
				term.PrintSystem("Ollama: OFF — all calls via Claude")
			}
			continue
		case strings.HasPrefix(input, "/set "):
			handleSetCommand(input, ag, term)
			reconcileCloudSession()
			continue
		case input == "/keys":
			handleKeys(ag, term)
			continue
		case input == "/browserfeed" || strings.HasPrefix(input, "/browserfeed "):
			if ag.Cfg.Context.LocalOnly {
				printStandaloneCloudUnavailable(term, "/browserfeed")
				continue
			}
			arg := strings.TrimSpace(strings.TrimPrefix(input, "/browserfeed"))
			mode := blockModeQuarter
			if strings.HasPrefix(arg, "--half ") || arg == "--half" {
				mode = blockModeHalf
				arg = strings.TrimSpace(strings.TrimPrefix(arg, "--half"))
			}
			if arg == "" {
				term.PrintSystem("Usage: /browserfeed [--half] <noVNC URL>")
				term.PrintSystem("  e.g. /browserfeed https://<host>/vnc.html?... (from a QM Cloud Sandbox run)")
				term.PrintSystem("  --half : use 2-pixel half-blocks (more portable, lower res)")
				continue
			}
			if err := openBrowserFeed(arg, mode); err != nil {
				term.PrintError(fmt.Sprintf("browserfeed: %v", err))
			}
			continue
		case input == "/live" || strings.HasPrefix(input, "/live "):
			if ag.Cfg.Context.LocalOnly {
				printStandaloneCloudUnavailable(term, "/live")
				continue
			}
			arg := strings.TrimSpace(strings.TrimPrefix(input, "/live"))
			cfg := ag.AppConfig
			if cfg == nil {
				term.PrintError("api.Config not loaded.")
				continue
			}
			applyLiveFeed := func(next bool) {
				cfg.LiveFeed = next
				ag.Cfg.Context.LiveFeed = next
				if err := cfg.Save(); err != nil {
					term.PrintError(fmt.Sprintf("Failed to save config: %v", err))
					return
				}
				if next {
					term.PrintSystem("Live feed enabled. Test runs and AI crawls will execute in QM Cloud Sandbox; the feed auto-opens at the end of each agent turn.")
				} else {
					term.PrintSystem("Live feed disabled. Future test runs and crawls will use the standard pooled runner.")
				}
			}
			switch strings.ToLower(arg) {
			case "":
				// No argument → open the TUI picker. Matches the /cloudsync
				// pattern so toggles feel consistent across the app.
				next, ok := showLiveFeedPicker(cfg.LiveFeed)
				if !ok {
					continue // user cancelled; leave current value alone
				}
				if next == cfg.LiveFeed {
					state := "off"
					if cfg.LiveFeed {
						state = "on"
					}
					term.PrintSystem(fmt.Sprintf("Live feed unchanged (%s).", state))
					continue
				}
				applyLiveFeed(next)
			case "on", "true", "1", "yes":
				applyLiveFeed(true)
			case "off", "false", "0", "no":
				applyLiveFeed(false)
			case "status", "show":
				state := "off"
				if cfg.LiveFeed {
					state = "on"
				}
				term.PrintSystem(fmt.Sprintf("Live feed is %s.", state))
			default:
				term.PrintError("Usage: /live (interactive) | /live on | /live off")
			}
			continue
		case input == "/feed":
			if ag.Cfg.Context.LocalOnly {
				printStandaloneCloudUnavailable(term, "/feed")
				continue
			}
			url := ag.Cfg.Context.LastLiveURL
			if url == "" {
				term.PrintSystem("No live feed URL captured yet.")
				if !ag.Cfg.Context.LiveFeed {
					term.PrintSystem("  Enable with: /live on  (then run a test or crawl)")
				} else {
					term.PrintSystem("  Run a test or crawl, then try /feed again.")
				}
				continue
			}
			if err := openBrowserFeed(url, blockModeQuarter); err != nil {
				term.PrintError(fmt.Sprintf("browserfeed: %v", err))
			}
			continue
		case input == "/screenshot":
			img, err := captureScreenshot()
			if err != nil {
				term.PrintError(err.Error())
				continue
			}
			term.PrintSystem(fmt.Sprintf("Screenshot captured (%s)", img.FileName))
			input = "Analyze this screenshot."
			turnImages = append(turnImages, *img)
		case input == "/paste":
			// Try image first, then text
			img, imgErr := pasteImage()
			if imgErr == nil {
				term.PrintSystem(fmt.Sprintf("Pasted image from clipboard (%s)", img.FileName))
				input = "Analyze this pasted image."
				turnImages = append(turnImages, *img)
				break
			}
			// Fall back to text paste
			text, textErr := pasteText()
			if textErr != nil || text == "" {
				term.PrintError("Nothing in clipboard")
				continue
			}
			term.PrintSystem(fmt.Sprintf("Pasted %d chars from clipboard", len(text)))
			input = text // fall through to normal processing
			inputWasPasted = true
		}

		if tui.IsLargePastedText(input, inputWasPasted) {
			path, err := tui.SavePastedTextFile(input)
			if err != nil {
				term.PrintError(fmt.Sprintf("Could not save pasted_file: %v", err))
				continue
			}
			term.PrintSystem(fmt.Sprintf("Large paste saved as pasted_file: %s (%d bytes)", path, len(input)))
			input = tui.PastedFilePrompt(path, len(input))
			if len(inputHistory) > 0 {
				inputHistory[len(inputHistory)-1] = input
			}
		}

		// Detect image file paths dragged/pasted into input
		cleanInput, detectedImages := tui.DetectAndLoadImages(input)
		images := append(turnImages, detectedImages...)
		// /screenshot and image /paste have historically used the embedded
		// multimodal backend even when a CLI backend is selected. Keep that
		// behaviour; dragged image paths still follow the CLI's unsupported-note
		// path as before.
		// Vision sidecar: when the active CLI model cannot see images (Z.AI
		// GLM via opencode in auto mode, any backend in always mode) and a
		// Cerebras key exists, Gemma 4 reads the attachments and the
		// description rides along in the CLI prompt — the capable text
		// model keeps the turn instead of losing it to the embedded
		// multimodal backend.
		useVisionSidecar := cliAgent != nil && len(images) > 0 && agent.ShouldUseVisionSidecar(ag.AppConfig, currentBackend(ag))
		runWithCLI := (cliAgent != nil && len(turnImages) == 0) || useVisionSidecar

		// A direct-API turn with no key configured can only fail mid-request
		// with a raw 401. Refuse it up front, with the exact commands that
		// fix it — the key is offered at startup, never demanded.
		if !runWithCLI && !embeddedInferenceAvailable(ag) {
			term.PrintError("No inference backend configured — nothing can run this turn.")
			term.PrintSystem("Add an Anthropic key with /keys, or switch backends: /orch (Claude Code, Codex, Antigravity, opencode), /cerebras, /ollama.")
			continue
		}

		// Ensure a cloud session exists for this conversation (no-op after first call).
		startCloudSession()

		// Reset turn-scoped diagnostic flags. captureLiveURL uses these so
		// we log "live URL captured" / "fell back to pooled runner" once
		// per turn rather than once per poll.
		if c := ag.Cfg.Context; c != nil {
			c.LiveURLLogged = false
			c.SandboxModeLogged = false
			c.SandboxFallbackSeen = false
		}

		// Run through the LLM agent with a persistent Bubble Tea viewport. It
		// owns stdin and the bottom input/status panel for the whole turn, while
		// Terminal routes streamed output into the region above it.
		var cancelCurrent func()
		if runWithCLI {
			cancelCurrent = cliAgent.Cancel
		} else {
			cancelCurrent = ag.CancelCurrent
		}
		// The vision sidecar runs before the CLI subprocess exists, so
		// cliAgent.Cancel can't reach it; Esc must cancel it explicitly.
		sidecarCtx, sidecarCancel := context.WithCancel(context.Background())
		if useVisionSidecar {
			cancelTurn := cancelCurrent
			cancelCurrent = func() {
				sidecarCancel()
				cancelTurn()
				// Covers the embedded fallback below; a no-op when idle.
				ag.CancelCurrent()
			}
		}
		// CC mode: delegate entirely to Claude Code subprocess. This does not
		// require a QM Anthropic API key, but `claude --print` usage draws from
		// the user's Agent SDK credit starting 2026-06-15.
		// Normal mode: use direct Anthropic API.
		var llmResult string
		var err error
		// Clear the UI's per-turn estimate before starting any backend. This also
		// covers CLI backends, whose usage is reported outside Agent.RunStreaming.
		lastContextTokens = 0
		ag.LastContextTokens = 0
		turnStarted := time.Now()

		// In CC/Codex mode, start a pre-connect goroutine that watches for a
		// live_browser_url in the side-channel file every second. When one
		// appears (mid-turn, while the test is still running), we immediately
		// dial VNC and hold the WebSocket open. An active connection prevents
		// the E2B sandbox from tearing down websockify, so the feed is still
		// available after the agent turn ends even without server-side keepalive.
		type preConnResult struct {
			url    string
			stream *vnc.VNCStream // nil on dial failure
		}
		preConnChan := make(chan preConnResult, 1)
		// watchCtx is only used to stop the polling ticker (abort a pending
		// drainLiveURLFromChild loop). It is intentionally NOT passed to
		// DialVNC — the stream needs a context that outlives the goroutine.
		watchCtx, watchCancel := context.WithCancel(context.Background())
		defer watchCancel() // ensures cancel on any return/continue path
		if runWithCLI {
			go func() {
				// Do NOT defer watchCancel here — it is called by the main
				// goroutine after the agent turn ends. If we cancelled it here
				// on exit, DialVNC (which uses context.Background()) is fine,
				// but stopping the ticker via Done() would still work.
				ticker := time.NewTicker(1 * time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-watchCtx.Done():
						return
					case <-ticker.C:
						url := sysutil.DrainLiveURLFromChild()
						if url == "" {
							continue
						}
						// Use context.Background() so the stream's lifetime is
						// NOT tied to watchCtx. Cancelling watchCtx (at end of
						// turn) must not kill an already-established connection.
						stream, dialErr := vnc.DialVNC(context.Background(), url, 10)
						res := preConnResult{url: url}
						if dialErr == nil {
							res.stream = stream
						}
						select {
						case preConnChan <- res:
						default:
							if dialErr == nil {
								stream.Close()
							}
						}
						return
					}
				}
			}()
		} else {
			watchCancel()
		}

		turnInput := runTurnViewport(term, term.Prompt(), inputStatus(), cancelCurrent, func() {
			if runWithCLI {
				cliPrompt := cleanInput
				if useVisionSidecar {
					names := make([]string, len(images))
					for i, img := range images {
						names[i] = img.FileName
					}
					term.PrintSystem(fmt.Sprintf("Reading %d image(s) with the Gemma 4 vision sidecar (%s)…", len(images), strings.Join(names, ", ")))
					desc, derr := agent.DescribeImagesWithGemma(sidecarCtx, ag.AppConfig, images, cleanInput)
					if sidecarCtx.Err() != nil {
						term.PrintSystem("Vision sidecar cancelled — turn skipped.")
						return
					}
					augmented := ""
					if derr == nil {
						augmented, derr = agent.BuildSidecarAugmentedPrompt(cleanInput, images, desc)
					}
					switch {
					case derr == nil:
						cliPrompt = augmented
					case len(turnImages) > 0 && embeddedInferenceAvailable(ag):
						// /screenshot and image /paste always reached the embedded
						// multimodal backend before the sidecar existed; don't
						// drop the image just because the sidecar failed.
						term.PrintError(fmt.Sprintf("Vision sidecar failed (%v) — falling back to the built-in multimodal backend.", derr))
						runWithCLI = false
						llmResult, err = ag.RunStreamingWithImages(cleanInput, images, term)
						return
					case len(turnImages) > 0:
						err = fmt.Errorf("vision sidecar failed (%v) and no multimodal backend is configured — image not sent; add an Anthropic key with /keys", derr)
						return
					default:
						term.PrintError(fmt.Sprintf("Vision sidecar failed (%v) — running the turn without image content.", derr))
					}
				} else if len(images) > 0 {
					term.PrintSystem("Note: image attachments are not supported in CLI backend mode.")
				}
				term.StartThinking()
				llmResult, err = ag.RunCLI(cliAgent, cliPrompt, term)
				term.StopThinking()

				turnIn, turnOut := 0, 0
				if err == nil {
					if stats, ok := cliAgent.(agent.TurnStatsProvider); ok {
						if inputTokens, outputTokens, reported := stats.LastTurnStats(); reported {
							ag.Usage.RecordRequest(ag.Cfg.Model, api.APIUsage{
								InputTokens: inputTokens, OutputTokens: outputTokens,
							})
							lastContextTokens = inputTokens
							ag.LastContextTokens = inputTokens
							turnIn, turnOut = inputTokens, outputTokens
						}
					}
				}

				if isPlanBackend(currentBackend(ag)) {
					recordPlanTurn(planWindowFor(currentBackend(ag)), time.Now(), err, turnIn, turnOut, cliAgent)
				}

			} else if len(images) > 0 {
				names := make([]string, len(images))
				for i, img := range images {
					names[i] = img.FileName
				}
				term.PrintSystem(fmt.Sprintf("Attached %d image(s): %s", len(images), strings.Join(names, ", ")))
				if cleanInput == "" {
					cleanInput = "Analyze these images."
				}
				llmResult, err = ag.RunStreamingWithImages(cleanInput, images, term)
			} else {
				llmResult, err = ag.RunStreaming(input, term)
			}
		})
		sidecarCancel()
		lastTurnDur = time.Since(turnStarted)
		if err == nil {
			lastTask = cleanInput
			if !runWithCLI {
				lastContextTokens = ag.LastContextTokens
			}
		}

		if turnInput.Text != "" {
			pq.Push(turnInput.Text)
			term.PrintSystem(fmt.Sprintf("✓ queued [%d]: %s", pq.Len(), turnInput.Text))
		}

		// If prompts were queued during this run, surface them.
		if n := pq.Len(); n > 0 {
			fmt.Println()
			term.PrintSystem(fmt.Sprintf("%d prompt(s) queued — processing next automatically", n))
		}
		if err != nil {
			term.PrintError(err.Error())
			// Telemetry policy: never capture prompt content, file content, or model
			// output. Only structural metadata that helps diagnose without revealing
			// what the user was working on.
			backendTag := "api"
			if runWithCLI {
				backendTag = ag.Cfg.Context.Backend
			}
			sysutil.CaptureError(err, map[string]interface{}{
				"backend":     backendTag,
				"input_len":   fmt.Sprintf("%d", len(input)),
				"image_count": fmt.Sprintf("%d", len(images)),
			})
			autoSave() // save even on error — preserves context
			continue
		}

		if llmResult != "" {
			fmt.Println()
		}

		// Auto-save after every exchange for crash safety
		autoSave()

		// Stop the pre-connect watcher (no-op if it already returned) and
		// collect any stream it established mid-turn.
		watchCancel()
		var preConn preConnResult
		select {
		case preConn = <-preConnChan:
		default:
		}

		// In CC/Codex mode, captureLiveURL ran inside a child `qmax-code
		// serve --mcp` subprocess; the URL it stored sits on that
		// process's sctx, not ours. Prefer the URL the pre-connect goroutine
		// already drained; fall back to a final drain for non-cliAgent runs.
		if runWithCLI {
			if preConn.url != "" {
				ag.Cfg.Context.LastLiveURL = preConn.url
				ag.Cfg.Context.SandboxModeLogged = true
			} else if url := sysutil.DrainLiveURLFromChild(); url != "" {
				ag.Cfg.Context.LastLiveURL = url
				ag.Cfg.Context.SandboxModeLogged = true
			}
		}

		// Check whether run_test returned early and wrote an execution_id for
		// us to poll directly (fast-return path, avoids 60–90s LLM block).
		pendingExecID := sysutil.DrainExecIDFromChild()

		// End-of-turn live-feed auto-launch. If a tool call surfaced a
		// live_browser_url during this turn (and the user opted in via
		// /live on), open the feed now — the agent has finished talking
		// so taking over the alt screen is safe. /feed remains as a
		// manual replay if the user dismisses it.
		maybeLaunchLiveFeed(ag.Cfg.Context, term, preConn.stream, pendingExecID)
	}
}

// handleConnect runs the browser-based auth flow from within the REPL.
func handleConnect(ag *agent.Agent, term *tui.Terminal) {
	ctx := ag.Cfg.Context
	if ctx.LocalOnly {
		printStandaloneCloudUnavailable(term, "/connect")
		return
	}

	// Already connected?
	if ctx.Auth != nil && ctx.Auth.IsAuthenticated() {
		term.PrintSystem(fmt.Sprintf("Already connected as %s", ctx.Auth.Email))
		term.PrintSystem("Run /disconnect first to switch accounts.")
		return
	}

	tui.AnimateMax(tui.MoodWaving, "Let's connect you to QualityMax!")
	fmt.Println()

	auth, err := loginViaBrowser()
	if err != nil {
		tui.AnimateMax(tui.MoodSad, "Connection failed: "+err.Error())
		fmt.Println()
		term.PrintSystem("You can also paste an API key:")
		term.PrintSystem("  /set apikey qm-YOUR-API-KEY")
		return
	}

	// Update session context in-place
	ctx.Auth = auth
	ctx.API = api.NewAPIClient(auth)

	tui.AnimateMax(tui.MoodHappy, fmt.Sprintf("Connected as %s", auth.Email))
	fmt.Println()
}

// handleDisconnect removes auth and API client from the session.
func handleDisconnect(ag *agent.Agent, term *tui.Terminal) {
	ctx := ag.Cfg.Context

	if ctx.Auth == nil || !ctx.Auth.IsAuthenticated() {
		term.PrintSystem("Not connected.")
		return
	}

	email := ctx.Auth.Email
	ctx.Auth = nil
	ctx.API = nil

	// Remove saved auth files (both new and legacy)
	home, _ := os.UserHomeDir()
	if home != "" {
		_ = os.Remove(filepath.Join(home, api.QmaxCodeConfigDir, "auth.json"))
		// Also clear legacy ~/.qamax/config.json token to prevent auto-reconnect
		legacyPath := filepath.Join(home, ".qamax", "config.json")
		if data, err := os.ReadFile(legacyPath); err == nil {
			var legacy map[string]interface{}
			if json.Unmarshal(data, &legacy) == nil {
				legacy["token"] = ""
				legacy["api_key"] = ""
				if updated, err := json.MarshalIndent(legacy, "", "  "); err == nil {
					_ = os.WriteFile(legacyPath, updated, 0600)
				}
			}
		}
	}

	tui.AnimateMax(tui.MoodNeutral, fmt.Sprintf("Disconnected from %s", email))
	fmt.Println()
	term.PrintSystem("Run /connect to log in again.")
}

func toggleOutputVerbose(ag *agent.Agent, cliAgent agent.CLIAgent, term *tui.Terminal) {
	if ag == nil {
		return
	}
	cfg := ag.AppConfig
	if cfg == nil {
		cfg = api.DefaultConfig()
		ag.AppConfig = cfg
	}
	cfg.OutputVerbose = !cfg.OutputVerbose
	ag.Cfg.OutputVerbose = cfg.OutputVerbose
	if cliAgent != nil {
		cliAgent.SetOutputVerbose(cfg.OutputVerbose)
	}

	mode := "compact"
	if cfg.OutputVerbose {
		mode = "verbose"
	}
	if err := cfg.Save(); err != nil {
		term.PrintError(fmt.Sprintf("Output mode changed to %s but could not save config: %v", mode, err))
		return
	}
	term.PrintSystem(fmt.Sprintf("Output mode: %s (Ctrl+O toggles)", mode))
}

// handleKeys provides an interactive TUI for managing API keys.
func handleKeys(ag *agent.Agent, term *tui.Terminal) {
	fmt.Println()

	// Show current key status
	anthropicKey := ag.Cfg.AnthropicKey
	if anthropicKey == "" {
		anthropicKey = os.Getenv("ANTHROPIC_API_KEY")
	}
	qmaxConnected := ag.Cfg.Context.Auth != nil && ag.Cfg.Context.Auth.IsAuthenticated()

	fmt.Printf("  %s API Keys %s\n\n", "\033[1m", "\033[0m")

	if anthropicKey != "" {
		masked := anthropicKey[:7] + "..." + anthropicKey[len(anthropicKey)-4:]
		fmt.Printf("  Anthropic:   %s● Set%s (%s)\n", "\033[32m", "\033[0m", masked)
	} else {
		fmt.Printf("  Anthropic:   %s● Not set%s\n", "\033[33m", "\033[0m")
	}

	if qmaxConnected {
		fmt.Printf("  QualityMax:  %s● Connected%s (%s)\n", "\033[32m", "\033[0m", ag.Cfg.Context.Auth.Email)
	} else {
		fmt.Printf("  QualityMax:  %s● Not connected%s\n", "\033[33m", "\033[0m")
	}
	fmt.Println()

	choice := promptChoice("  What would you like to do?", []string{
		"Set Anthropic API key",
		"Connect to QualityMax (browser)",
		"Disconnect from QualityMax",
		"Cancel",
	})

	switch choice {
	case 0: // Anthropic key
		fmt.Println()
		fmt.Println("  Get your key at: https://console.anthropic.com/settings/keys")
		fmt.Println()
		key := readSecret("  Paste your Anthropic key: ")
		if key == "" {
			term.PrintSystem("Cancelled.")
			return
		}
		os.Setenv("ANTHROPIC_API_KEY", key)
		ag.Cfg.AnthropicKey = key
		if err := api.SaveAnthropicKey(key); err != nil {
			term.PrintSystem(fmt.Sprintf("Key set for this session (keychain unavailable: %s)", err))
		} else {
			tui.AnimateMax(tui.MoodHappy, "Key saved to OS keychain!")
			fmt.Println()
		}
	case 1: // QualityMax connect
		handleConnect(ag, term)
	case 2: // Disconnect
		handleDisconnect(ag, term)
	case 3: // Cancel
		return
	}
}

// isPlanBackend reports whether a backend runs on a subscription coding plan
// with a rolling usage window (Claude Code, Codex, or OpenCode + a provider
// plan like Z.AI GLM). The direct API, Cerebras, and Ollama backends bill
// per-token or run locally, so they have no such window.
func isPlanBackend(backend string) bool {
	switch backend {
	case "cc", "codex", "opencode", "agy":
		return true
	default:
		return false
	}
}

// recordPlanTurn folds one CLI-backend turn into its plan usage window.
//
// It runs whether or not the turn returned an error. A successful turn advances
// the window: even when the harness reported no token usage, the rolling clock
// still ticks. A limit hit is consumed either way, because a refusal that
// produces no assistant output makes the subprocess exit non-zero — reading the
// reporter only on success would set the agent's limit flag and never mark the
// window exhausted, which is the state the whole feature exists to show.
func recordPlanTurn(w *api.PlanWindow, now time.Time, runErr error, turnIn, turnOut int, cliAgent any) {
	if w == nil {
		return
	}
	if runErr == nil {
		w.Record(now, turnIn, turnOut)
	}
	if lim, ok := cliAgent.(agent.PlanLimitReporter); ok {
		if reset, hit := lim.LastPlanLimit(); hit {
			w.MarkExhausted(now, reset)
		}
	}
}

// planWindowKey identifies the subscription quota a backend draws on, so each
// plan gets its own usage window. OpenCode fronts several providers whose plans
// are metered separately, so its key carries the provider segment of the
// configured provider/model override.
func planWindowKey(backend string, cfg *api.Config) string {
	if backend == "opencode" && cfg != nil && cfg.ModelOverride != "" {
		if provider, _, found := strings.Cut(cfg.ModelOverride, "/"); found && provider != "" {
			return "opencode/" + provider
		}
	}
	return backend
}

// currentBackend returns the active backend id ("" for the direct API path).
func currentBackend(ag *agent.Agent) string {
	if ag != nil && ag.Cfg.Context != nil {
		return ag.Cfg.Context.Backend
	}
	return ""
}

func parseGateCommand(input string) (string, error) {
	fields := strings.Fields(input)
	if len(fields) == 0 || fields[0] != "/gate" {
		return "", fmt.Errorf("usage: /gate [base]")
	}
	if len(fields) > 2 {
		return "", fmt.Errorf("usage: /gate [base]")
	}
	if len(fields) == 1 {
		return gate.DefaultBase, nil
	}
	return fields[1], nil
}

func printHelp() {
	fmt.Println(`
Commands:
  /gate [base]      Run the local PR quality gate (default: origin/main)
  /orch             Pick backend, model, and effort
  /api              Switch to direct Anthropic API
  /cc               Switch to Claude Code (Agent SDK credit)
  /codex            Switch to Codex CLI
  /agy              Switch to Antigravity CLI (Google OAuth)
  /opencode         Switch to OpenCode (opt-in providers)
  /gemma [none|low|medium|high|off]
                    Activate Gemma 4 on Cerebras, or return to API
  /ollama           Toggle the configured Ollama backend
  /providers        Pick and enable an OpenCode provider
  /providers enable|disable <id>
                    Manage Z.AI, Groq, or OpenRouter
  /reconnect        Restore the active CC/Codex MCP transport
  /skills           List 27 qmax QA skills + install status
  /skills install   Refresh skills for CC, Codex, OpenCode, and Antigravity

  /connect          Log in to QualityMax (opens browser)
  /disconnect       Log out and clear saved credentials
  /status           Connection, session, model, and usage info
  /project <id>     Set the active QualityMax project
  /context          Show current session context
  /handoff          Show user-recorded rejected approaches and evidence
  /handoff reject <approach> | <evidence>
                    Record an approach to avoid across backend switches
  /handoff forget <number>
                    Remove an outdated rejection (numbers from /handoff)
  /cost             Show token usage and estimated cost
  /plan             Show coding-plan usage window (5h limit, resets in)

  /live [on|off]    Toggle live browser feed for tests/crawls
  /feed             Open the most recent live browser feed
  /browserfeed URL  Open a compatible sandbox noVNC feed
  /screenshot       Capture and analyze a screenshot
  /paste            Paste clipboard image or text

  /sessions         Pick a saved session
  /resume [id]      Resume a session (default: last)
  /save             Save the current session
  /queue            Show queued prompts
  /queue <prompt>   Add a queued prompt
  /queue clear      Clear queued prompts
  /clear            Clear conversation history

  /theme            Live-preview color scheme picker
  /cloudsync        Toggle cloud session sync
  /config           Show current configuration
  /keys             Set API keys (interactive)
  /set <key> <val>  Update a setting
  /help             Show this help
  /quit             Exit

Configuration examples:
  /set model sonnet
  /set project 42
  /set local_only true
  /set professional true
  /set autosave false
  /set output_verbose true
  /set budget 100000
  /set cloud_sync true
  /set live_feed true
  /set backend codex
  /set cerebras_model gemma
  /set cerebras_reasoning_effort high
  /set theme ocean

Queue:
  /queue                    Show pending queue
  /queue <prompt>           Add a prompt to the queue immediately
  /queue clear              Discard all queued prompts
  (type while agent runs)   Prompts entered during processing are auto-queued

Shortcuts:
  Ctrl+C         Cancel current operation (double-tap to exit)
  Ctrl+O         Toggle compact/verbose agent output
  Ctrl+X x3      Clear the whole input line
  Ctrl+←/→       Move by word

Models (--model flag):
  auto            Smart routing: haiku for chat, sonnet for tools (default)
  sonnet          Claude Sonnet (all direct-API requests)
  opus            Claude Opus (all direct-API requests)
  haiku           Claude Haiku (cheapest, all requests)

Flags:
  -p "prompt"     Run once and exit
  --local         Standalone mode: no QualityMax login or cloud tools
  --backend NAME  Override backend: api, cc, codex, agy, cerebras, opencode
  --resume ID     Resume a saved session (or "last")
  --save-session  Force saving this run (built-in backends)
  --professional  Disable cat personality for this session
  --verbose       Show tool calls and raw responses

Other CLI commands:
  qmax-code login [--api-key KEY]
  qmax-code config [show|set|unset|reset]
  qmax-code receipt [list|show|verify] [id|latest]
  qmax-code cc connect
  qmax-code codex connect

Docs:
  README.md
  docs/ORCHESTRATION.md
  docs/COMMANDS.md

Examples:
  "test the login flow"
  "what's our test coverage?"
  "crawl staging.myapp.com and generate tests"
  "run all tests and show failures"
  "import https://github.com/user/repo and review it"
  "create a PR with the generated tests"`)
}

func reconnectMCPTransport(cliAgent agent.CLIAgent, term *tui.Terminal) {
	switch a := cliAgent.(type) {
	case *agent.CCAgent:
		if err := a.WriteMCPConfig(); err != nil {
			term.PrintError(fmt.Sprintf("Could not restore Claude Code MCP transport: %v", err))
			return
		}
		term.PrintSystem("QMax MCP transport restored for Claude Code.")
	case *agent.CodexAgent:
		if err := a.WriteMCPConfig(); err != nil {
			term.PrintError(fmt.Sprintf("Could not restore Codex MCP transport: %v", err))
			return
		}
		term.PrintSystem("QMax MCP transport restored for Codex.")
	case *agent.AgyAgent:
		if err := a.WriteMCPConfig(); err != nil {
			term.PrintError(fmt.Sprintf("Could not restore Antigravity MCP transport: %v", err))
			return
		}
		term.PrintSystem("QMax MCP transport restored for Antigravity.")
	default:
		term.PrintSystem("No CC/Codex/Antigravity MCP transport is active. Use /cc, /codex, or /agy first.")
	}
}

func resetCLIConversation(cliAgent agent.CLIAgent) {
	if resetter, ok := cliAgent.(agent.ConversationResetter); ok {
		resetter.ResetConversation()
	}
}

// applyAPIModelSelection updates both routing and the persisted startup model.
func applyAPIModelSelection(ag *agent.Agent, model string) {
	ag.Cfg.AutoRoute = model == "auto"
	ag.Cfg.Model, ag.Cfg.ChatModel = model, model
	if ag.Cfg.AutoRoute {
		ag.Cfg.Model, ag.Cfg.ChatModel = api.ModelSonnet55, api.ModelHaiku55
	}
	ag.AppConfig.DefaultModel = model
}

func codexModelLabel(model string) string {
	if model == "" {
		return "Codex config"
	}
	return model
}

func agyModelLabel(model string) string {
	if model == "" {
		return "Antigravity config"
	}
	return model
}

func persistOrchModelSelection(cfg *api.Config, backend, modelID string) {
	if backend == "codex" {
		cfg.CodexModel = modelID
	} else {
		cfg.ModelOverride = modelID
	}
}

func printConfigInfo(cfg *api.Config, ctx *api.SessionContext, term *tui.Terminal) {
	if cfg == nil {
		term.PrintSystem("No config loaded (using defaults).")
		return
	}
	fmt.Println()
	fmt.Printf("  %s\n", "qmax-code api.Config (~/.qmax-code/config.json)")
	activeMode := "connected"
	if ctx != nil && ctx.LocalOnly {
		activeMode = "standalone local-only"
	}
	fmt.Printf("  %-20s %s\n", "Active mode:", activeMode)
	fmt.Printf("  %-20s %v\n", "Local-only default:", cfg.LocalOnly)
	fmt.Printf("  %-20s %s\n", "Default model:", cfg.DefaultModel)
	fmt.Printf("  %-20s %d\n", "Default project:", cfg.DefaultProject)
	fmt.Printf("  %-20s %v\n", "Professional:", cfg.Professional)
	fmt.Printf("  %-20s %v\n", "Auto-save:", cfg.AutoSave)
	outputMode := "compact"
	if cfg.OutputVerbose {
		outputMode = "verbose"
	}
	fmt.Printf("  %-20s %s\n", "Output mode:", outputMode)
	cloudSyncVal := "not set (will prompt)"
	if cfg.CloudSync != nil {
		if *cfg.CloudSync {
			cloudSyncVal = "enabled"
		} else {
			cloudSyncVal = "disabled"
		}
	}
	fmt.Printf("  %-20s %s\n", "Cloud sync:", cloudSyncVal)
	liveFeedVal := "off"
	if cfg.LiveFeed {
		liveFeedVal = "on (test/crawl runs in QM Cloud Sandbox with live feed)"
	}
	fmt.Printf("  %-20s %s\n", "Live feed:", liveFeedVal)
	fmt.Printf("  %-20s %d\n", "Token budget:", cfg.MaxTokenBudget)
	if cfg.OllamaURL != "" {
		fmt.Printf("  %-20s %s\n", "Ollama URL:", sysutil.MaskURL(cfg.OllamaURL))
		fmt.Printf("  %-20s %s\n", "Ollama model:", cfg.OllamaModel)
	} else {
		fmt.Printf("  %-20s %s\n", "Ollama:", "(not configured)")
	}
	fmt.Println()
}

// settingResult tells the caller what to do after applySettingValue runs.
type settingResult int

const (
	settingInvalid       settingResult = iota // validation failed; error already printed
	settingApplied                            // applied; caller should persist via cfg.Save()
	settingAppliedNoSave                      // applied; persistence handled elsewhere (keychain/auth.json/runtime)
)

const setUsageKeys = "Keys: model, project, local_only, professional, autosave, cloud_sync, live_feed, output_verbose, budget, apikey, anthropic_key, ollama, backend, cerebras_model, cerebras_reasoning_effort, vision_sidecar, theme"

// handleSetCommand implements /set. Bare `/set` opens the interactive
// settings picker (the keyboard-friendly form of this command); `/set <key>`
// for the secret keys prompts hidden instead of echoing the value into the
// terminal; `/set <key> <value>` applies one setting directly.
func handleSetCommand(input string, ag *agent.Agent, term *tui.Terminal) {
	parts := strings.Fields(input)
	if len(parts) <= 1 {
		runSettingsPicker(ag, term)
		return
	}
	key := strings.ToLower(parts[1])

	if len(parts) == 2 {
		switch key {
		case "apikey", "anthropic-key", "anthropic_key":
			// Prompt hidden rather than making the user paste a secret into the
			// visible input line (and its history).
			value := readSecret("  Paste the value (blank to cancel): ")
			if value == "" {
				term.PrintSystem("No value entered — nothing changed.")
				return
			}
			applyAndSaveSetting(key, value, ag, term)
			return
		}
		term.PrintError("Usage: /set <key> <value>")
		term.PrintSystem(setUsageKeys)
		return
	}

	applyAndSaveSetting(key, parts[2], ag, term)
}

// applyAndSaveSetting applies one key/value pair and persists when the apply
// path asks for it.
func applyAndSaveSetting(key, value string, ag *agent.Agent, term *tui.Terminal) {
	cfg := ag.AppConfig
	if cfg == nil {
		cfg = api.DefaultConfig()
		ag.AppConfig = cfg
	}
	if applySettingValue(key, value, ag, term) == settingApplied {
		if err := cfg.Save(); err != nil {
			term.PrintError(fmt.Sprintf("api.Config updated in memory but failed to save: %v", err))
		} else {
			term.PrintSystem("api.Config saved to ~/.qmax-code/config.json")
		}
	}
}

// applySettingValue validates and applies a single setting. It is the one
// shared path for /set, the /settings picker, and future callers, so
// validation and messaging can never drift between them.
func applySettingValue(key, value string, ag *agent.Agent, term *tui.Terminal) settingResult {
	cfg := ag.AppConfig
	if cfg == nil {
		cfg = api.DefaultConfig()
		ag.AppConfig = cfg
	}

	switch key {
	case "local_only", "local-only", "local":
		switch strings.ToLower(value) {
		case "true", "1", "yes", "on":
			cfg.LocalOnly = true
			term.PrintSystem("Standalone local-only mode will be enabled after restart.")
		case "false", "0", "no", "off":
			cfg.LocalOnly = false
			term.PrintSystem("Standalone local-only mode will be disabled after restart.")
		default:
			term.PrintError("Value must be true or false.")
			return settingInvalid
		}

	case "model":
		if !api.IsValidClaudeModelName(value) {
			term.PrintError("Valid models: " + api.ValidClaudeModelsHelp())
			return settingInvalid
		}
		cfg.DefaultModel = api.ResolveClaudeModel(value)
		term.PrintSystem(fmt.Sprintf("Default model set to: %s", cfg.DefaultModel))

	case "project":
		if ag.Cfg.Context != nil && ag.Cfg.Context.LocalOnly {
			printStandaloneCloudUnavailable(term, "/set project")
			return settingInvalid
		}
		pid, err := strconv.Atoi(value)
		if err != nil || pid < 0 {
			term.PrintError("Project ID must be a positive integer (0 clears it).")
			return settingInvalid
		}
		if pid == 0 {
			cfg.DefaultProject = 0
			if ag.Cfg.Context != nil {
				ag.Cfg.Context.ProjectID = 0
			}
			term.PrintSystem("Default project cleared.")
			return settingApplied
		}
		cfg.DefaultProject = pid
		if ag.Cfg.Context != nil {
			ag.Cfg.Context.ProjectID = pid
		}
		term.PrintSystem(fmt.Sprintf("Default project set to: #%d", pid))

	case "professional":
		switch strings.ToLower(value) {
		case "true", "1", "yes", "on":
			cfg.Professional = true
			ag.Cfg.Professional = true
			term.PrintSystem("Professional mode enabled. Cat personality disabled.")
		case "false", "0", "no", "off":
			cfg.Professional = false
			ag.Cfg.Professional = false
			term.PrintSystem("Professional mode disabled. Cat personality restored.")
		default:
			term.PrintError("Value must be true or false.")
			return settingInvalid
		}

	case "autosave":
		switch strings.ToLower(value) {
		case "true", "1", "yes", "on":
			cfg.AutoSave = true
			term.PrintSystem("Auto-save enabled.")
		case "false", "0", "no", "off":
			cfg.AutoSave = false
			term.PrintSystem("Auto-save disabled.")
		default:
			term.PrintError("Value must be true or false.")
			return settingInvalid
		}

	case "output_verbose", "output-verbose", "output":
		switch strings.ToLower(value) {
		case "true", "1", "yes", "on", "verbose":
			cfg.OutputVerbose = true
			ag.Cfg.OutputVerbose = true
			term.PrintSystem("Output mode set to verbose.")
		case "false", "0", "no", "off", "compact":
			cfg.OutputVerbose = false
			ag.Cfg.OutputVerbose = false
			term.PrintSystem("Output mode set to compact.")
		default:
			term.PrintError("Value must be compact/verbose or true/false.")
			return settingInvalid
		}

	case "cloud_sync", "cloudsync":
		if ag.Cfg.Context != nil && ag.Cfg.Context.LocalOnly {
			printStandaloneCloudUnavailable(term, "/set cloud_sync")
			return settingInvalid
		}
		switch strings.ToLower(value) {
		case "true", "1", "yes", "on":
			v := true
			cfg.CloudSync = &v
			term.PrintSystem("Cloud session sync enabled.")
		case "false", "0", "no", "off":
			v := false
			cfg.CloudSync = &v
			term.PrintSystem("Cloud session sync disabled.")
		default:
			term.PrintError("Value must be true or false.")
			return settingInvalid
		}

	case "live_feed", "live-feed", "livefeed":
		if ag.Cfg.Context != nil && ag.Cfg.Context.LocalOnly {
			printStandaloneCloudUnavailable(term, "/set live_feed")
			return settingInvalid
		}
		switch strings.ToLower(value) {
		case "true", "1", "yes", "on":
			cfg.LiveFeed = true
			if ag.Cfg.Context != nil {
				ag.Cfg.Context.LiveFeed = true
			}
			term.PrintSystem("Live feed enabled — test runs and AI crawls will stream in QM Cloud Sandbox.")
		case "false", "0", "no", "off":
			cfg.LiveFeed = false
			if ag.Cfg.Context != nil {
				ag.Cfg.Context.LiveFeed = false
			}
			term.PrintSystem("Live feed disabled.")
		default:
			term.PrintError("Value must be true or false.")
			return settingInvalid
		}

	case "budget":
		budget, err := strconv.Atoi(value)
		if err != nil || budget < 0 {
			term.PrintError("Budget must be a non-negative integer (token count).")
			return settingInvalid
		}
		cfg.MaxTokenBudget = budget
		term.PrintSystem(fmt.Sprintf("Token budget set to: %d", budget))

	case "apikey":
		if ag.Cfg.Context != nil && ag.Cfg.Context.LocalOnly {
			printStandaloneCloudUnavailable(term, "/set apikey")
			return settingInvalid
		}
		// The auth update below writes through Context; guarantee it exists
		// (a zero-value Agent in tests or early startup has it nil).
		if ag.Cfg.Context == nil {
			ag.Cfg.Context = &api.SessionContext{}
		}
		// Allow pasting API key directly: /set apikey qm-...
		auth, err := api.LoginWithAPIKey(value)
		if err != nil {
			term.PrintError(fmt.Sprintf("Invalid API key: %v", err))
			return settingInvalid
		}
		ag.Cfg.Context.Auth = auth
		ag.Cfg.Context.API = api.NewAPIClient(auth)
		tui.AnimateMax(tui.MoodHappy, fmt.Sprintf("Connected as %s", auth.Email))
		fmt.Println()
		return settingAppliedNoSave // auth.json handles persistence

	case "ollama":
		switch strings.ToLower(value) {
		case "true", "1", "yes", "on", "enabled":
			if cfg.OllamaURL == "" {
				term.PrintError("No Ollama URL configured. Set it first:")
				term.PrintSystem("  qmax-code config set ollama_url https://user:pass@llm.example.com")
				term.PrintSystem("  qmax-code config set ollama_model gemma3:4b-it-q4_K_M")
				return settingInvalid
			}
			if err := agent.ValidateOllamaURL(cfg.OllamaURL); err != nil {
				term.PrintError(fmt.Sprintf("Ollama URL rejected: %v", err))
				return settingInvalid
			}
			ag.Ollama = agent.NewOllamaClient(cfg)
			term.PrintSystem(fmt.Sprintf("Ollama enabled: %s (%s)", sysutil.MaskURL(cfg.OllamaURL), cfg.OllamaModel))
		case "false", "0", "no", "off", "disabled":
			if ag.Cfg.Context != nil && ag.Cfg.Context.LocalOnly && ag.Cfg.Context.Backend == "" && ag.Cfg.AnthropicKey == "" {
				term.PrintError("Cannot disable Ollama: no Anthropic API key or CLI backend is active.")
				return settingInvalid
			}
			ag.Ollama = nil
			term.PrintSystem("Ollama disabled. Using Claude for all calls.")
		default:
			term.PrintError("Value must be true/false (or enabled/disabled).")
			return settingInvalid
		}
		return settingAppliedNoSave // runtime toggle — no config persistence needed

	case "backend":
		// /set backend cc|codex|api — persist backend choice.
		// For live switching use /cc, /codex, or /api instead.
		switch strings.ToLower(value) {
		case "cc":
			if findClaudeCode() == "" {
				term.PrintError("'claude' CLI not found. Install Claude Code first.")
				term.PrintSystem("  https://claude.ai/download")
				return settingInvalid
			}
			cfg.Backend = "cc"
			term.PrintSystem("Backend set to CC. Use /cc to switch live, or restart to apply.")
		case "codex":
			if findCodex() == "" {
				term.PrintError("'codex' CLI not found.")
				term.PrintSystem("  npm install -g @openai/codex")
				return settingInvalid
			}
			cfg.Backend = "codex"
			term.PrintSystem("Backend set to Codex. Use /codex to switch live, or restart to apply.")
		case "agy":
			if findAgy() == "" {
				term.PrintError("'agy' CLI not found.")
				term.PrintSystem("  curl -fsSL https://antigravity.google/cli/install.sh | bash")
				term.PrintSystem("  Then run `agy` and sign in with Google")
				return settingInvalid
			}
			cfg.Backend = "agy"
			term.PrintSystem("Backend set to Antigravity. Use /agy to switch live, or restart to apply.")
		case "", "api":
			cfg.Backend = ""
			term.PrintSystem("Backend set to Anthropic API. Restart or use /api to switch live.")
		default:
			term.PrintError("Valid backends: cc, codex, agy, api (use /gemma for cerebras)")
			return settingInvalid
		}

	case "cerebras_model", "cerebras-model":
		cfg.CerebrasModel = api.ResolveCerebrasModel(value)
		// Apply live if Cerebras is the active backend.
		if ag.Cerebras != nil {
			ag.Cerebras.Model = api.ResolveCerebrasModel(value)
		}
		term.PrintSystem(fmt.Sprintf("Cerebras model set to: %s", cfg.CerebrasModel))

	case "cerebras_reasoning_effort", "cerebras-reasoning-effort":
		if value == "" {
			cfg.CerebrasReasoningEffort = ""
		} else {
			if !api.ValidCerebrasReasoningEffort(value) {
				term.PrintError(fmt.Sprintf("Invalid value %q; allowed: none, low, medium, high", value))
				return settingInvalid
			}
			cfg.CerebrasReasoningEffort = api.NormalizeCerebrasReasoningEffort(value)
		}
		if ag.Cerebras != nil {
			ag.Cerebras.ReasoningEffort = cfg.CerebrasReasoningEffort
		}
		label := cfg.CerebrasReasoningEffort
		if label == "" {
			label = "none (off)"
		}
		term.PrintSystem(fmt.Sprintf("Cerebras reasoning_effort set to: %s", label))

	case "theme":
		valid := tui.ThemeNames()
		found := false
		for _, n := range valid {
			if n == strings.ToLower(value) {
				found = true
				break
			}
		}
		if !found {
			term.PrintError(fmt.Sprintf("Unknown theme %q. Available: %s", value, strings.Join(valid, ", ")))
			return settingInvalid
		}
		cfg.Theme = strings.ToLower(value)
		tui.ApplyTheme(tui.ThemeByName(cfg.Theme))
		term.PrintSystem(fmt.Sprintf("Theme set to: %s", cfg.Theme))

	case "vision_sidecar", "vision-sidecar":
		if !api.ValidVisionSidecarMode(value) {
			term.PrintError(fmt.Sprintf("Value must be auto, always, or off; %q is invalid.", value))
			return settingInvalid
		}
		cfg.VisionSidecar = strings.ToLower(strings.TrimSpace(value))
		term.PrintSystem(fmt.Sprintf("Vision sidecar set to: %s (auto = only for known text-only models like Z.AI GLM; always = every CLI backend; off = never).", cfg.VisionSidecarMode()))
		term.PrintSystem("Images on CLI-backend turns are read by Gemma 4 on Cerebras and injected as text; requires a Cerebras API key.")

	case "anthropic-key", "anthropic_key":
		// Save Anthropic API key to OS keychain
		os.Setenv("ANTHROPIC_API_KEY", value)
		ag.Cfg.AnthropicKey = value
		if err := api.SaveAnthropicKey(value); err != nil {
			term.PrintSystem(fmt.Sprintf("Key set for this session (keychain: %s)", err))
		} else {
			term.PrintSystem("Anthropic API key saved to OS keychain.")
		}
		return settingAppliedNoSave // keychain handles persistence

	default:
		term.PrintError(fmt.Sprintf("Unknown config key: %s", key))
		term.PrintSystem(setUsageKeys)
		return settingInvalid
	}

	return settingApplied
}

// secretSetRe matches any /set form that carries a secret value, tolerating
// the whitespace variations strings.Fields accepts ("/set  apikey  k",
// tabs, ...) so none of them can slip past the redaction into history.
var secretSetRe = regexp.MustCompile(`(?i)^/set[\s\p{Zs}]+(apikey|anthropic[-_]key)[\s\p{Zs}]+\S`)

// backendIdentity names the runtime that owns the next turn. Model changes
// within a backend resume the same native session, so they are not switches.
func backendIdentity(ag *agent.Agent, cliAgent agent.CLIAgent) string {
	switch {
	case cliAgent != nil:
		return fmt.Sprintf("%T", cliAgent)
	case ag.Cerebras != nil:
		return "cerebras"
	case ag.Mode != agent.OllamaModeOff:
		return "ollama"
	}
	return "api"
}

// redactSecretInput rewrites secret-carrying inputs to a redacted form before
// they enter the recallable history; anything else passes through unchanged.
func redactSecretInput(input string) string {
	if m := secretSetRe.FindStringSubmatch(input); m != nil {
		return "/set " + m[1] + " <redacted>"
	}
	// Evidence can contain pasted tool output. Keep only the inspection command
	// in recall history; the checkpoint holds the sanitized note.
	fields := strings.Fields(input)
	if len(fields) >= 2 && fields[0] == "/handoff" && fields[1] == "reject" {
		return "/handoff"
	}
	return input
}

// buildSettingsRows snapshots the config into picker rows.
func buildSettingsRows(cfg *api.Config) []tui.SettingsRow {
	cloudSync := cfg.CloudSync != nil && *cfg.CloudSync
	boolStr := func(b bool) string {
		if b {
			return "true"
		}
		return "false"
	}
	return []tui.SettingsRow{
		{Key: "project", Label: "Default project", Kind: tui.SettingsText,
			Value: strconv.Itoa(cfg.DefaultProject), Hint: "0 = unset"},
		{Key: "budget", Label: "Token budget", Kind: tui.SettingsText,
			Value: strconv.Itoa(cfg.MaxTokenBudget), Hint: "0 = unlimited"},
		{Key: "output_verbose", Label: "Output mode", Kind: tui.SettingsCycle,
			Value: boolStr(cfg.OutputVerbose), Options: []string{"compact", "verbose"},
			Display: func(v string) string {
				if v == "true" || v == "verbose" {
					return "verbose"
				}
				return "compact"
			}},
		{Key: "professional", Label: "Professional mode", Kind: tui.SettingsToggle,
			Value: boolStr(cfg.Professional)},
		{Key: "autosave", Label: "Auto-save sessions", Kind: tui.SettingsToggle,
			Value: boolStr(cfg.AutoSave)},
		{Key: "cloud_sync", Label: "Cloud session sync", Kind: tui.SettingsToggle,
			Value: boolStr(cloudSync)},
		{Key: "live_feed", Label: "Live browser feed", Kind: tui.SettingsToggle,
			Value: boolStr(cfg.LiveFeed)},
		{Key: "local_only", Label: "Local-only mode", Kind: tui.SettingsToggle,
			Value: boolStr(cfg.LocalOnly), Hint: "restart applies"},
		{Key: "theme", Label: "Theme", Kind: tui.SettingsCycle,
			Value: cfg.Theme, Options: tui.ThemeNames(),
			Display: func(v string) string {
				if v == "" {
					return "(default)"
				}
				return v
			}},
		{Key: "cerebras_model", Label: "Cerebras model", Kind: tui.SettingsCycle,
			Value: cfg.CerebrasModel, Options: []string{api.CerebrasDefaultModel, api.CerebrasGemma4Model},
			Display: func(v string) string {
				if v == "" {
					return api.CerebrasDefaultModel
				}
				return v
			}},
		{Key: "cerebras_reasoning_effort", Label: "Cerebras reasoning", Kind: tui.SettingsCycle,
			Value: cfg.CerebrasReasoningEffort, Options: []string{"", "low", "medium", "high"},
			Display: func(v string) string {
				if v == "" {
					return "none (off)"
				}
				return v
			}},
		{Key: "vision_sidecar", Label: "Gemma vision sidecar", Kind: tui.SettingsCycle,
			Value: cfg.VisionSidecarMode(), Options: []string{api.VisionSidecarAuto, api.VisionSidecarAlways, api.VisionSidecarOff},
			Hint: "reads images for text-only models (needs Cerebras key)"},
	}
}

// runSettingsPicker opens the interactive settings editor and applies every
// changed row through applySettingValue — the same validation and messaging
// path /set uses.
func runSettingsPicker(ag *agent.Agent, term *tui.Terminal) {
	cfg := ag.AppConfig
	if cfg == nil {
		cfg = api.DefaultConfig()
		ag.AppConfig = cfg
	}
	res := showSettingsPicker(buildSettingsRows(cfg))
	if !res.Confirmed {
		term.PrintSystem("Settings unchanged.")
		return
	}
	keys := make([]string, 0, len(res.Changes))
	for k := range res.Changes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	needSave := false
	for _, k := range keys {
		if applySettingValue(k, res.Changes[k], ag, term) == settingApplied {
			needSave = true
		}
	}
	if needSave {
		if err := cfg.Save(); err != nil {
			term.PrintError(fmt.Sprintf("api.Config updated in memory but failed to save: %v", err))
		} else {
			term.PrintSystem("api.Config saved to ~/.qmax-code/config.json")
		}
	}
}

func printStandaloneCloudUnavailable(term *tui.Terminal, command string) {
	term.PrintSystem(fmt.Sprintf("%s is unavailable in standalone local-only mode.", command))
	term.PrintSystem("Restart without --local, or run `qmax-code config set local_only false` and restart, to enable QualityMax services.")
}

func printContext(ctx *api.SessionContext, term *tui.Terminal) {
	if ctx.LocalOnly {
		term.PrintSystem("Mode: standalone local-only (QualityMax services disabled)")
	} else {
		term.PrintSystem("Mode: connected")
		term.PrintSystem(fmt.Sprintf("Project: #%d", ctx.ProjectID))
		if ctx.ProjectFile != "" {
			term.PrintSystem(fmt.Sprintf("Detected from: %s", ctx.ProjectFile))
		}
		if ctx.QMaxCfg.CloudURL != "" {
			term.PrintSystem(fmt.Sprintf("Cloud: %s", ctx.QMaxCfg.CloudURL))
		}
		if ctx.QMaxBin != "" {
			term.PrintSystem(fmt.Sprintf("qmax binary: %s", ctx.QMaxBin))
		}
		term.PrintSystem(fmt.Sprintf("Authenticated: %v", ctx.QMaxCfg.Token != ""))
	}
	if gi := ctx.GitInfo; gi != nil {
		if gi.Branch != "" {
			term.PrintSystem(fmt.Sprintf("Git branch: %s", gi.Branch))
		}
		if gi.RemoteURL != "" {
			term.PrintSystem(fmt.Sprintf("Git remote: %s", gi.RemoteURL))
		}
		if len(gi.ChangedFiles) > 0 {
			term.PrintSystem(fmt.Sprintf("Changed files: %d", len(gi.ChangedFiles)))
		}
	}
}

func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh", int(d.Hours()))
}

func deactivateEmbeddedBackends(ag *agent.Agent) {
	ag.Mode = agent.OllamaModeOff
	ag.Cerebras = nil
}

func anthropicBackendAvailable(ag *agent.Agent, term *tui.Terminal) bool {
	if ag != nil && ag.Cfg.AnthropicKey != "" {
		return true
	}
	term.PrintError("Anthropic API is not configured.")
	term.PrintSystem("Set an Anthropic key with /keys, or keep/select another inference backend.")
	return false
}

// embeddedInferenceAvailable reports whether any non-CLI backend can run a
// turn right now: an Anthropic key (agent config or env), an active Ollama
// mode, or Cerebras. CLI backends are evaluated separately via cliAgent —
// the REPL may run with no embedded inference at all while a CLI backend is
// selected, and equally with none of either after the user skips the
// startup key offer (skipping must stay a supported state, not a crash).
func embeddedInferenceAvailable(ag *agent.Agent) bool {
	if ag == nil {
		return false
	}
	if ag.Cerebras != nil {
		return true
	}
	if ag.Ollama != nil && ag.Mode != agent.OllamaModeOff {
		return true
	}
	return ag.Cfg.AnthropicKey != "" || os.Getenv("ANTHROPIC_API_KEY") != ""
}

// buildOpenCodeModelEntries resolves the picker rows for the opencode backend:
// one per model exposed by each provider the user enabled AND is entitled to.
// It queries `opencode models <provider>` at call time so the list is live
// (models.dev-backed for Groq/OpenRouter, seeded config for custom providers).
// Returns nil when opencode isn't installed or no providers are active.
//
// A provider whose model query fails (timeout, opencode error) previously made
// its models silently vanish from the picker. The failure is now returned as a
// warning string so the caller can tell the user why rows are missing.
func buildOpenCodeModelEntries(cfg *api.Config, sctx *api.SessionContext) ([]tui.OpenCodeModelEntry, []string) {
	bin := findOpenCode()
	if bin == "" {
		return nil, nil
	}
	active := cfg.ActiveProviders()
	if len(active) == 0 {
		return nil, nil
	}
	path, err := agent.WriteOpenCodeConfig(cfg, sctx, cfg.OrchPermissionMode)
	if err != nil {
		return nil, []string{fmt.Sprintf("Model list unavailable — opencode config write failed: %v", err)}
	}
	// Provider keys must be present in the env or `opencode models <provider>`
	// reports "Provider not found" for known providers (groq/openrouter).
	env := agent.OpenCodeProviderEnv(cfg)
	var entries []tui.OpenCodeModelEntry
	var warnings []string
	for _, p := range active {
		models, err := agent.OpenCodeModels(bin, path, env, p.ID)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("Model list for %s unavailable (%v) — re-run /orch to retry", p.DisplayName, err))
			continue
		}
		for _, full := range models {
			label := full
			if i := strings.Index(full, "/"); i >= 0 {
				label = full[i+1:]
			}
			entries = append(entries, tui.OpenCodeModelEntry{
				ProviderID:   p.ID,
				ProviderName: p.DisplayName,
				ModelID:      full,
				Label:        label,
			})
		}
	}
	return entries, warnings
}

// resolveOpenCodeModelOverride returns a valid "provider/model" for the current
// enabled providers. It keeps the existing ModelOverride if it's a real opencode
// model for an active provider; otherwise it falls back to the first available
// model (so a stale override from another backend is never sent to opencode).
// Returns false when no models are available at all.
func resolveOpenCodeModelOverride(cfg *api.Config, sctx *api.SessionContext) (string, bool) {
	entries, _ := buildOpenCodeModelEntries(cfg, sctx)
	if len(entries) == 0 {
		return "", false
	}
	for _, e := range entries {
		if e.ModelID == cfg.ModelOverride {
			return cfg.ModelOverride, true
		}
	}
	return entries[0].ModelID, true
}

// openCodeSetupEntries are /orch rows shown when no provider is opted in yet.
// Selecting one runs enableProvider so GLM/Groq/OpenRouter can be chosen
// from the picker instead of requiring a typed /providers enable command.
func openCodeSetupEntries() []tui.OpenCodeModelEntry {
	providers := api.BuiltinProviders()
	out := make([]tui.OpenCodeModelEntry, 0, len(providers))
	for _, p := range providers {
		out = append(out, tui.OpenCodeModelEntry{
			ProviderID:   p.ID,
			ProviderName: "Enter to enable",
			ModelID:      "enable:" + p.ID,
			Label:        p.DisplayName,
		})
	}
	return out
}

// handleProviders implements the /providers command: an arrow-key picker to
// enable an opt-in opencode provider, or typed enable/disable. Enabling
// prompts for the key (stored in the OS keychain) and regenerates the managed
// opencode config so the provider's models appear in /orch.
func handleProviders(input string, ag *agent.Agent, term *tui.Terminal) {
	cfg := ag.AppConfig
	if cfg == nil {
		term.PrintError("api.Config not loaded.")
		return
	}
	fields := strings.Fields(strings.TrimSpace(strings.TrimPrefix(input, "/providers")))
	if len(fields) == 0 {
		pickAndEnableProvider(cfg, ag, term)
		return
	}
	switch fields[0] {
	case "enable", "on", "add":
		if len(fields) < 2 {
			term.PrintError("Usage: /providers enable <id>  (e.g. /providers enable groq)")
			return
		}
		enableProvider(cfg, fields[1], ag, term)
	case "disable", "off", "remove", "rm":
		if len(fields) < 2 {
			term.PrintError("Usage: /providers disable <id>")
			return
		}
		disableProvider(cfg, fields[1], ag, term)
	default:
		term.PrintError(fmt.Sprintf("Unknown subcommand %q. Use /providers, /providers enable <id>, or /providers disable <id>.", fields[0]))
	}
}

func pickAndEnableProvider(cfg *api.Config, ag *agent.Agent, term *tui.Terminal) {
	providers := api.BuiltinProviders()
	items := make([]tui.ProviderPickerItem, 0, len(providers))
	for _, p := range providers {
		item := tui.ProviderPickerItem{
			ID:          p.ID,
			DisplayName: p.DisplayName,
			Allowed:     api.ProviderAllowed(p.ID),
			Enabled:     cfg.IsProviderEnabled(p.ID),
		}
		switch {
		case !item.Allowed:
			item.Status = "not entitled"
		case item.Enabled && api.ProviderKeySet(p.ID):
			item.Status = "enabled"
		case item.Enabled:
			item.Status = "enabled (no key)"
		default:
			item.Status = "available"
		}
		items = append(items, item)
	}
	result := showProviderPicker(items)
	if !result.Confirmed {
		return
	}
	enableProvider(cfg, result.ID, ag, term)
}

func enableProvider(cfg *api.Config, id string, ag *agent.Agent, term *tui.Terminal) {
	p, ok := api.ProviderByID(id)
	if !ok {
		term.PrintError(fmt.Sprintf("Unknown provider %q. See /providers for the list.", id))
		return
	}
	if !api.ProviderAllowed(id) {
		term.PrintError(fmt.Sprintf("Provider %q is not available to your account.", id))
		return
	}
	if !api.ProviderKeySet(id) {
		term.PrintSystem(fmt.Sprintf("%s needs an API key (%s).", p.DisplayName, p.SignupURL))
		key := readSecret(fmt.Sprintf("  Paste your %s key (blank to cancel): ", p.DisplayName))
		if key == "" {
			term.PrintSystem("No key entered — provider not enabled.")
			return
		}
		looks, verr := api.ValidateProviderKey(id, key)
		if verr != nil {
			term.PrintError(fmt.Sprintf("That doesn't look like an API key (%v). Not enabled.", verr))
			return
		}
		if !looks && p.KeyPrefix != "" {
			term.PrintSystem(fmt.Sprintf("  Note: key doesn't start with %q — saving anyway.", p.KeyPrefix))
		}
		if err := api.SaveProviderKey(id, key); err != nil {
			term.PrintError(fmt.Sprintf("Could not save key: %v", err))
			return
		}
		term.PrintSystem("  Saved to OS keychain.")
	}
	cfg.EnableProviderID(id)
	if err := cfg.Save(); err != nil {
		term.PrintError(fmt.Sprintf("Could not save config: %v", err))
		return
	}
	if _, err := agent.WriteOpenCodeConfig(cfg, ag.Cfg.Context, cfg.OrchPermissionMode); err != nil {
		term.PrintSystem(fmt.Sprintf("Warning: opencode config: %v", err))
	}
	term.PrintSystem(fmt.Sprintf("Enabled %s. Pick a model in /orch (opencode section).", p.DisplayName))
	if findOpenCode() == "" {
		term.PrintSystem("  Heads-up: the opencode CLI isn't installed yet — curl -fsSL https://opencode.ai/install | bash")
	}
	// qmax now holds this provider's key in the OS keychain and injects it at
	// launch. If the user's own opencode config still has a plaintext key, it's
	// live and redundant — flag it so they can rotate/remove it.
	if path, found := agent.PlaintextKeyInUserOpenCodeConfig(); found {
		term.PrintSystem(fmt.Sprintf("  Security: a plaintext API key is still in %s.", path))
		term.PrintSystem("    qmax keeps provider keys in your OS keychain — consider rotating that key and removing the literal value (use \"{env:...}\" instead).")
	}
}

func disableProvider(cfg *api.Config, id string, ag *agent.Agent, term *tui.Terminal) {
	if _, ok := api.ProviderByID(id); !ok {
		term.PrintError(fmt.Sprintf("Unknown provider %q.", id))
		return
	}
	cfg.DisableProviderID(id)
	if err := cfg.Save(); err != nil {
		term.PrintError(fmt.Sprintf("Could not save config: %v", err))
		return
	}
	if _, err := agent.WriteOpenCodeConfig(cfg, ag.Cfg.Context, cfg.OrchPermissionMode); err != nil {
		term.PrintSystem(fmt.Sprintf("Warning: opencode config: %v", err))
	}
	term.PrintSystem(fmt.Sprintf("Disabled %s. (Its key stays in the keychain; re-enable to reuse.)", id))
}

// sdkCreditCutover is the date Anthropic moves `claude --print` /
// Agent SDK calls off the regular Pro/Max subscription pool onto a
// separate per-user monthly credit. Reference:
// https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan
var sdkCreditCutover = time.Date(2026, time.June, 15, 0, 0, 0, 0, time.Local)

// maybePrintSDKCreditBanner emits a one-line notice — at most once per
// local day — explaining that the cc backend's `claude --print` traffic
// is metered against the new Anthropic Agent SDK monthly credit. Before
// the cutover the message is a heads-up; after, it's a reminder that the
// session is drawing from that credit (and falls through to API rates
// once exhausted if extra-usage is enabled).
//
// Persistence lives in ~/.qmax-code/sdk_credit_banner_seen. The file holds
// the YYYY-MM-DD of the last shown banner; if it matches today we stay
// silent. Best-effort: any read/write failure simply re-shows.
// maybeProposeUpdate offers a self-update when a newer release exists.
func maybeProposeUpdate(term *tui.Terminal, current string) {
	rel := maybeCheckUpdate(current)
	if rel == nil {
		return
	}
	fmt.Printf("  %sUpdate available: %s%s (you have %s)\n",
		tui.ColorYellow, rel.Version, tui.ColorReset, current)
	fmt.Printf("  %sUpdate now? [y/N] %s", tui.ColorBold, tui.ColorReset)
	answer, err := readConsent(term)
	if err != nil {
		update.MarkSkipped(rel.Version) // non-interactive stdin: don't loop
		return
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer != "y" && answer != "yes" {
		update.MarkSkipped(rel.Version)
		fmt.Printf("  %sSkipped — /update checks again anytime.%s\n", tui.ColorDim, tui.ColorReset)
		return
	}
	applyUpdate(term, rel)
}

// applyUpdate installs a release over the running binary and reports the
// outcome. The current process keeps running; the new version is used after
// the next start.
func applyUpdate(term *tui.Terminal, rel *update.Release) {
	exe, err := os.Executable()
	if err != nil {
		fmt.Printf("  %s✗ Update failed: %v%s\n", tui.ColorRed, err, tui.ColorReset)
		return
	}
	if err := rel.Apply(exe); err != nil {
		fmt.Printf("  %s✗ Update failed: %v%s\n", tui.ColorRed, err, tui.ColorReset)
		return
	}
	fmt.Printf("  %s✓ Updated to %s — restart qmax-code to use it%s\n",
		tui.ColorGreen, rel.Version, tui.ColorReset)
}

func maybePrintSDKCreditBanner() {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return // can't track state; skip rather than nag every session
	}
	markerPath := filepath.Join(home, ".qmax-code", "sdk_credit_banner_seen")
	today := time.Now().Format("2006-01-02")

	if data, err := os.ReadFile(markerPath); err == nil {
		if strings.TrimSpace(string(data)) == today {
			return
		}
	}

	if time.Now().Before(sdkCreditCutover) {
		fmt.Printf("  %s↪ Heads-up: starting 2026-06-15, the cc backend will draw from your monthly Claude Agent SDK credit (Pro $20 / Max 5x $100 / Max 20x $200), then API rates if extra-usage is enabled.%s\n",
			tui.ColorDim, tui.ColorReset)
	} else {
		fmt.Printf("  %s↪ This session uses your Claude Agent SDK monthly credit (Pro $20 / Max 5x $100 / Max 20x $200), then API rates if extra-usage is enabled. /backend api to switch.%s\n",
			tui.ColorDim, tui.ColorReset)
	}

	// Best-effort marker write — silent failure means a re-show, which is
	// strictly better than a missed disclosure.
	_ = os.MkdirAll(filepath.Dir(markerPath), 0o755)
	_ = os.WriteFile(markerPath, []byte(today), 0o644)
}
