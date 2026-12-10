# Changelog

All notable changes to qmax-code. Versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Changed
- Releases are no longer copied to the legacy `Quality-Max/qmax-code-releases`
  repository, which is now archived. Its existing releases stay downloadable;
  v1.42.0 and earlier need a manual update to v1.42.1 or later to keep
  receiving update notices.

## [1.42.2] - 2026-12-09

### Fixed
- Codex turns started outside a git repository or a folder trusted in Codex
  now say so, with how to fix it, instead of the generic "process failed".

## [1.42.1] - 2026-12-09

### Changed
- Releases are now published only in `Quality-Max/qmax-code`. Update checks
  and `install.sh` download from it instead of the separate
  `Quality-Max/qmax-code-releases` repository. The legacy repository still
  receives a copy of each release so v1.42.0 and earlier can find the update,
  but release binaries are no longer committed into its git history.

## [1.42.0] - 2026-12-09

### Changed
- Claude: added Sonnet 5.5 (`claude-sonnet-5-5`) and Fable 5.2
  (`claude-fable-5-2`, $8/$40, 1M context). The `fable`, `sonnet`, and `haiku`
  shorthands now resolve to Fable 5.2, Sonnet 5.5, and Haiku 5.5, and `auto`
  routes between Sonnet 5.5 and Haiku 5.5. `/orch` leads with Opus 5.5,
  Sonnet 5.5, Haiku 5.5, and Fable 5.2. Earlier Claude models stay selectable
  by full ID. Cost estimates use Opus 5.5's $4/$20 and Sonnet 5.5's $2/$10
  rates, and the status bar uses 1M context windows for these models.
- Codex: the model list now matches the current Codex catalog at GPT-6 and
  later (`gpt-6.2-sol`, `gpt-6.2-astra`, `gpt-6.1-terra`, `gpt-6.1-sol`,
  `gpt-6-astra`, `gpt-6-sol`, `gpt-6-luna`), with `gpt-6.2-sol` as the default.

### Removed
- Codex: retired the GPT-5.x models (`gpt-5.6-sol`, `gpt-5.6-terra`,
  `gpt-5.5`). A saved preference or resumed session that names a GPT-5.x model
  is upgraded to its GPT-6 replacement; passing one with `--model` fails and
  names the replacement.

## [1.41.0] - 2026-12-09

### Added
- `qmax-code zapier connect|status|disconnect`: an opt-in, read-only Zapier
  MCP connection for the Codex backend. It uses the Codex CLI for OAuth with
  keyring-only credential storage, exposes only Zapier's inspect and read-action
  tools, honors `CODEX_HOME`, and refuses conflicting custom configuration.
  Other backends are not yet qualified. See `docs/ZAPIER_MCP.md`.

### Fixed
- Cloud session sync now respects consent changes within a run. Opting out with
  `/cloudsync`, `/set cloud_sync`, or `/settings` drops the active cloud session
  without finalizing or uploading it, turns taken while opted out are never
  uploaded, and opting back in starts a new session that syncs only later
  messages. A failed consent prompt now leaves the setting unchanged.

## [1.40.2] - 2026-11-16

### Fixed
- Preserve other MCP servers and settings when updating the Codex qmax entry.
  Parse quoted and commented TOML headers correctly, reject invalid or
  unsupported layouts without changing the file, and update atomically while
  preserving existing symlinks and using owner-only file permissions.

## [1.40.1] - 2026-10-22

### Security
- Rebuild release binaries with Go 1.27.3 so `crypto/x509` rejects the
  compromised emSign root certificates covered by GO-2026-6809.

## [1.40.0] - 2026-10-17

### Changed
- Go module path is now `github.com/Quality-Max/qmax-code`, matching the
  GitHub repository. The old lowercase path stopped the Go proxy and
  pkg.go.dev from resolving the module. Install this release with
  `go install github.com/Quality-Max/qmax-code@v1.40.0`.

### Added
- Gemma 4 vision sidecar for CLI backends, with `auto`, `always`, and `off`
  modes. It sends images to Cerebras and passes descriptions to the selected
  CLI model; requires a Cerebras key. Includes image fallback and cancellation
  regression tests.
- `/handoff` keeps explicit, user-recorded rejected approaches and supporting
  evidence visible across backend switches, history compaction, and session
  restarts. Use `/handoff reject <approach> | <evidence>` to add a note and
  `/handoff forget <number>` to remove one; write `\|` for a literal pipe in
  the approach. The redacted checkpoint is bounded to 12 KiB, is part of every
  built-in provider prompt, and is sent to a native CLI session when that
  session is new, the checkpoint changed, or entries are being transferred, so
  it is not repeated into the CLI's history every turn. No extra model call is
  made. It instructs the destination to explain any justified retry; it does
  not enforce model behavior or infer decisions from failures.
- Switching backends after work not covered by the checkpoint prints a
  one-line `/handoff reject` reminder, noting interrupted turns and failed tool
  calls when the backend exposes them. It only suggests; nothing is recorded
  automatically.
- `eval/handoff` runs the live evaluation of rejected-approach handoffs:
  checkpoint vs. control arms across backends, a fixed fixture with hidden
  scoring tests, and per-run records summarized into `summary.md`.
- Haiku 5.5 as an explicit Anthropic API and Claude Code model option, with
  request settings and per-request cost estimates. The `haiku` shorthand and
  automatic chat routing continue to use Haiku 4.5 until verified.
- Regression coverage for CLI commands, agent loops, the REPL, terminal UI,
  authentication, sessions, setup, telemetry, and VNC frame handling.
- Package documentation for `pkg.go.dev` and a Go Reference badge.
- CI uploads test coverage to Codecov.

### Fixed
- Handing off a long history whose oldest entries must be dropped no longer
  re-encodes the history once per dropped entry; about 800 untransferred
  entries took ~13s before the backend started and now take under 2s.

## [1.38.0] - 2026-10-14

### Changed
- qmax-code is now licensed under Apache 2.0, effective immediately for this
  release. Replaces the previous source-available license, non-compete
  restriction, and two-year conversion period.
- README, contributor terms, and public source scope now reflect Apache 2.0.
  The hosted QualityMax backend remains separate and closed source.

### Added
- [Apache 2.0 launch announcement](docs/releases/v1.38.0.md).
- License, copyright notice, and third-party dependency licenses included in
  every platform release archive.
- Version-specific announcements included in GitHub release notes and mirrored
  to the public binary releases repository.

## [1.37.0] - 2026-09-27

### Added
- `/orch` picker: Opus 5.5 (`claude-opus-5-5`) is now the default (⭐)
  Claude Code entry on shortcut `3`, marked NEW. Also added to the
  Direct API section, again marked NEW. Sonnet 5 remains on shortcut
  `2` but is no longer the default; Opus 4.8 (1M and standard) shift
  to shortcuts `4`/`5`; Opus 4.7 remains selectable without a
  shortcut. Picker tests cover the new Direct API row and default
  cursor placement. (#209)
- `narrate_tool_calls` config knob controlling how much the CLI agent
  prefaces each tool call in the transcript. Values `off` / `brief`
  (default) / `full`; set via `qmax-code config set narrate_tool_calls
  <value>` (synonyms accepted: `none`/`silent` → `off`,
  `verbose`/`detailed` → `full`). Injected into the turn-1 system
  prompt for all four subprocess backends (cc/codex/agy/opencode) via
  the new `narrationDirective` helper, sibling of the existing
  `effortDirective` / `outputStyleDirective`. (#210)

### Security
- `narrationDirective` carries a mandatory redaction clause in every
  mode (off/brief/full). The subprocess agent is told to replace API
  keys, bearer/OAuth/session tokens, passwords, private keys,
  `Authorization:` / `Cookie:` header values, connection strings,
  `--token=`/`--api-key=`/`--password=`/`--secret=` flag values,
  `AWS_*` / `GITHUB_TOKEN` / `ANTHROPIC_API_KEY` / other `*_KEY` /
  `*_TOKEN` / `*_SECRET` env-var values, and webhook signing secrets
  with `<REDACTED>` before echoing commands, snippets, output lines,
  or errors into the narration channel. Raw `env` / `printenv` /
  `railway variables` output and `.env*` contents must not be quoted
  in narration. Subprocess agents (Codex, Antigravity, opencode) do
  not inherit qmax-code's own CLAUDE.md secret-handling rules, so the
  guard is spelled out in the injected system prompt. Guarded by
  `TestNarrationDirectiveCarriesRedactionClause`. (#211)

## [1.36.0] - 2026-09-25

### Added
- Anthropic API: `claude-opus-5-5` is now selectable, and the `opus`
  shorthand resolves to it. Prior Opus 4.8 (with its `[1m]` 1M-context
  variant) and Opus 4.7 remain selectable by full ID. Cost estimation
  reuses the existing Opus $5/$25 branch.
- Codex backend: added `gpt-6-sol` and `gpt-6-luna` alongside
  `gpt-6-astra`, surfaced in the model picker.
- Antigravity backend: Claude `claude-opus-4-6` ("Opus 4.6") and
  `claude-sonnet-4-6` ("Sonnet 4.6") are now offered in the picker
  alongside the Gemini options.

### Removed
- Codex backend: retired `gpt-5.6-luna`, `gpt-5.4`, `gpt-5.4-mini`, and
  `gpt-5.3-codex-spark` from the runner allowlist and picker. Sessions
  that had one of these persisted will fall back to Codex's default on
  next resolve.

## [1.35.3] - 2026-09-15

### Fixed
- The Anthropic API key is offered, never demanded. Previously, after a
  successful QualityMax login the startup flow asked for an Anthropic key and
  then hard-exited with no way to skip, dead-ending users of the Claude Code,
  Codex, Antigravity, opencode, Cerebras, and Ollama backends. Now both the
  first-run wizard and startup show a paste-or-skip choice (asked once, not
  twice), skipping enters the REPL, and an AI turn without any inference
  backend prints guidance (`/keys`, `/orch`, `/cerebras`, `/ollama`) instead
  of failing with a raw 401. Headless one-shot runs without any inference
  still fail fast with the backend alternatives listed.

## [1.35.2] - 2026-09-14

### Fixed
- Theme switching artifacts are now fixed durably: picker structural text
  (labels, selected rows, status bar, footers, dividers) uses the
  terminal's default foreground and background instead of explicit neutral
  colors frozen at startup. Previews stay readable when the terminal
  changes appearance while qmax is running, and nested styled spans can no
  longer punch background holes. Theme-colored accents keep theme identity;
  the reduced-contrast tradeoff when previewing an opposite-polarity theme
  is documented.
- Codex CLI 0.144 compatibility: `turn.failed` events are handled instead
  of surfacing as generic process failures. A plan-limit outcome is
  preserved even though Codex exits non-zero after `turn.failed`. Model
  and authentication failures classify to distinct errors with actionable
  hints (`codex login`, model picker).
- Codex process stderr is retained in a bounded 64 KiB buffer and reduced
  to fixed error categories; raw provider diagnostics never cross the
  process boundary.

### Added
- `codex-compat` CI workflow pinning the Codex CLI flag contract on 0.144.5
  and `latest`, with deterministic JSONL fixture replay (success, failure,
  plan-limit) captured from a real 0.144.5 stream.

## [1.35.1] - 2026-09-12

### Fixed
- Light↔dark theme switching no longer leaves gray/black "cutout" blocks:
  picker and input boxes no longer paint opaque backgrounds, which nested
  styled spans punched holes through via ANSI resets.
- Theme picker chrome (labels, headers, footers, dividers, hints) now follows
  the terminal's actual background polarity instead of the previewed theme's,
  so previewing a light theme on a dark terminal — or vice versa — stays
  readable instead of rendering near-invisible labels.
- `/theme` navigation no longer erases the visible transcript on every arrow
  key. Full-screen clears happen only when the preview actually flips
  polarity, and Escape clears only when the restore does.
- The markdown renderer is no longer rebuilt when the theme polarity is
  unchanged.

## [1.35.0] - 2026-09-11

### Changed
- Markdown rendering follows the selected theme's polarity instead of
  unreliable terminal auto-detection, and theme changes rebuild the renderer
  live without a restart.
- Picker selection contrast and status bar backgrounds raised across all ten
  themes.

### Fixed
- TUI menus and input boxes stay readable when a light theme runs on a
  mismatched terminal background.

## [1.34.0] - 2026-09-08

### Added
- One shared conversation now survives switching models, effort levels, and
  providers. A lossless portable transcript is retained separately from the
  model's compacted working context. Claude Code, Codex, Antigravity, and
  OpenCode reuse their native session when it is still valid and receive only
  the turns they missed; the built-in Anthropic, Cerebras, and Ollama loops
  receive the shared history including exposed CLI tool activity.
- `/save`, `/resume`, and `--resume` carry this state across restarts on every
  backend, one-shot `-p` runs included. Large conversations stay available
  through a private, searchable JSONL archive so a backend can retrieve older
  detail without spending its whole context window on it.

### Changed
- Retained content is redacted more conservatively than displayed content.
  Because a saved transcript is replayed as the conversation itself, an
  over-eager match would silently corrupt the only copy of your context, so
  only unambiguous credential shapes are rewritten. Structured credential
  fields are still redacted by key name.
- `/clear` starts a new session ID instead of overwriting the saved file, so
  the conversation you cleared stays listed by `/sessions` and resumable.
- Session storage is bounded: portable transcripts are reclaimed after 90 days,
  legacy sessions keep the existing 7-day cleanup. Session files no longer
  store the same conversation twice.
- Session writes are atomic and owner-only.

### Fixed
- Turn counts no longer include tool traffic, so a prompt with five tool calls
  reports one turn rather than six.
- The temporary context archive is removed on the `Ctrl+C` and `SIGTERM` exit
  paths, not only on deferred cleanup.
- A read-only or full temporary directory no longer fails an agent turn; the
  archive degrades instead of blocking compaction.
- OpenCode tool parts with a nested `state` object keep their top-level tool
  input, so file snapshots continue to resolve.

## [1.33.0] - 2026-09-07

### Added
- Antigravity CLI (`agy`) is a first-class `/orch` backend. It runs Google's
  native agent harness as a subprocess (`agy -p --output-format stream-json`),
  attaches qmax tools through `~/.gemini/config/mcp_config.json`, and authenticates
  with **Google OAuth** (interactive `agy` browser sign-in) using the same Google account as
  AI Studio. A Gemini API key is not required. Select it with `/agy`,
  `/orch`, or `--backend agy`.

## [1.32.0] - 2026-09-05

### Added
- `/orch` lists every supported Codex model — GPT 6 Astra, GPT 5.6 Sol,
  Terra, and Luna, GPT 5.5, GPT 5.4, GPT 5.4 Mini, and GPT 5.3 Codex Spark —
  alongside Codex default. A picker sync test keeps the list aligned with the
  Codex runner allowlist in both directions.
- Coming-soon Qwen 3.8 row in the `/orch` Cerebras section with `qwen-3.8`
  model ID and `qwen` / `qwen3.8` config aliases. The ID follows Cerebras
  naming conventions and must be confirmed against the live API at launch.

## [1.31.0] - 2026-09-05

### Added
- GPT 6 Astra is available through the native Codex harness in `/orch` and via
  `--backend codex --model gpt-6-astra`. Its selection is retained across
  Codex resumed turns and `/clear`; choosing Codex default continues to use
  the local Codex configuration.
- Claude Fable 5.1 (`claude-fable-5-1`) is selectable in `/orch` for Claude
  Code and the Anthropic API. The `fable` alias resolves to Fable 5.1 while
  the existing Fable 5 model remains available.
- Orchestration documentation now explains the Go subprocess integrations for
  Claude Code and Codex, Claude Code subscription authentication, API-key
  billing overrides, and Fable 5.1 plan requirements.

### Changed
- Go dependencies were refreshed and source builds now require Go 1.25.13 or
  later. CI builds the pinned linter with that same Go toolchain.

### Fixed
- Anthropic API tool continuations omit incomplete thinking blocks, avoiding
  invalid replay of provider-signed reasoning payloads.

## [1.30.0] - 2026-09-02

### Added
- Interactive `/settings` picker (bare `/set` opens it): toggles flip on
  Enter, enum settings (output mode, theme, Cerebras model/reasoning) cycle,
  numeric settings (project, budget) edit inline; `s` saves the changed rows
  through the same validation path as `/set`, Esc discards.
- `/set apikey` and `/set anthropic-key` without a value prompt hidden instead
  of requiring the secret on the visible input line.

### Fixed
- Typing a fully-typed slash command that the menu did not list submitted a
  description-matched menu row instead (typing `/update` ran `/set`, whose
  description is "Update config"). Command-name matches now rank ahead of
  description matches, Enter on an exactly-typed command submits it verbatim,
  and `/update`, `/context`, `/gemma`, `/plan`, `/settings` are in the menu.
- `/set project` and `/set budget` silently truncated malformed numbers
  (`1e3` → 1, `0x1f` → 0, `12abc` → 12); both now parse strictly.
- `/set project 0` explicitly clears the default project.
- `/set` usage lists `anthropic_key`, which the switch already accepted.
- Secret values (`/set apikey …`, `/set anthropic-key …`) are redacted from
  the in-session input history, including whitespace variations.
- `/set apikey` no longer panics when the session context is not initialized.

## [1.29.0] - 2026-09-02

### Added
- `codexrunner` checkpoints carry `RolloutPath`, the local Codex rollout
  backing the thread, so a session moved to a replacement sandbox can be
  resumed with its transcript instead of a thread ID that names nothing there.
  `Options.Rollouts` selects the locator; `CodexHomeLocator` reads
  `$CODEX_HOME`.

### Fixed
- `opencode models` queries no longer fail silently in `/orch`: a transient
  timeout or error is retried once and surfaced per provider, instead of the
  provider's models quietly missing from the picker.
- A failed opencode turn surfaces the real provider error (e.g. an entitlement
  refusal masked as "Unexpected server error") with a pointer to opencode's
  log, instead of a bare "exit status 1". Deterministic provider refusals are
  not retried.
- An opencode internal crash mid-turn (empty-result exit, no stream error) is
  retried once automatically; if both attempts die, the returned error carries
  a secret-redacted stderr tail.
- `Continuity.Run` and `Runner.Result` now carry the rollout reference the
  checkpoint sink already receives, instead of rebuilding a checkpoint from the
  thread ID and model alone and dropping it on every turn.
- `Continuity.Restore` refuses a checkpoint naming a rollout that is missing on
  this box (`ErrRolloutUnavailable`) or given as a relative path
  (`ErrInvalidRolloutPath`), rather than silently resuming into an empty
  thread.

## [1.28.0] - 2026-08-25

### Added
- A public, terminal-neutral `codexrunner` Go package provides runner,
  continuity, checkpoint, cancellation, structural-event, tool-execution, and
  presentation boundaries for embedding Codex sessions.

### Changed
- Codex orchestration now starts with `codex exec --json -` and continues with
  `codex exec resume --json <thread_id> -`, transports request input through
  stdin, preserves the exact emitted thread ID, and never relies on
  `resume --last`.
- `/clear` resets native CLI conversation continuity while preserving the
  existing REPL and TUI behavior across Claude Code, Codex, and OpenCode.

## [1.27.0] - 2026-08-22

### Added
- `/providers` is an interactive picker: ↑/↓ highlights Z.AI, Groq, or
  OpenRouter; Enter enables and saves (then the existing key prompt if needed).
- When no OpenCode provider is opted in, `/orch` still shows the OpenCode
  section with enable rows, so GLM/Groq/OpenRouter can be turned on from the
  model picker.
- README, AGENTS.md, and CLAUDE.md explain why qmax-code is written in Go:
  one-file install, cross-platform releases, instant startup, and cheap
  concurrency — not a smarter model.

### Fixed
- `/orch` Enter confirms the highlighted model even when Tab has focused the
  effort bar. Previously that Enter quit with no selection.

## [1.26.1] - 2026-08-22

### Fixed
- First-run onboarding no longer skips when a leftover `qmax` CLI is on PATH.
  A fresh qmax-code install with no credentials now always shows the chooser
  (browser login / signup / API key / standalone).
- Startup restores terminal newline handling if a previous session died in
  raw mode, so Max and the setup menu no longer staircase across the screen.
  The arrow-key chooser prints `\r\n` so the menu stays left-aligned.

## [1.26.0] - 2026-08-21

### Added
- First-run onboarding now has a standalone local-mode escape hatch, so you
  can skip account login entirely (`Skip — use standalone local mode`). The
  chooser is arrow-key navigable (↑/↓/j/k, or 1–9 to jump). An empty API-key
  paste offers retry-or-standalone instead of failing the whole setup, and
  headless `-p` runs with no credentials fall back to ephemeral standalone
  instead of hanging on a browser login (#169).
- Live-turn assistant text is glamour-rendered (bold, headers, inline code)
  instead of showing raw markdown syntax. Multi-part streams insert a
  paragraph break so consecutive parts no longer run together. Alt+↑/↓ jumps
  between live code-change diffs, landing on each diff's header (#170).

### Fixed
- Subprocess progress redraws that use bare `\r` (git clone, npm/pip install,
  docker, curl) no longer garble the live pane. The sanitizer is stateful
  across output chunks, so a progress frame split across `emit()` calls still
  collapses to its final line (#170).

## [1.25.0] - 2026-08-21

### Added
- Self-update with a startup proposal. When a newer release exists in the
  public releases repo, qmax-code offers to install it at startup
  ("Update now? [y/N]"); accepting downloads the platform archive, extracts
  the binary, and atomically replaces the running executable (a restart
  picks up the new version). Checks hit the GitHub API at most once per 24 h,
  a declined version is never re-offered, and dev builds skip the check
  entirely. Also available on demand via `/update`. Disable with
  `QMAX_NO_UPDATE_CHECK=1`.

## [1.24.0] - 2026-08-21

### Added
- Live code-change diffs in the TUI while the agent works. Every file-editing
  tool call — built-in `edit_file`/`write_file`, Claude Code's `Edit`/`Write`,
  and OpenCode's edit/write — now renders a compact colored diff (`path +N −M`
  header, capped +/- lines with ellipsized context) as soon as the edit lands,
  consistently across all backends. Context lines are collapsed and full-file
  rewrites are capped at 40 diff lines so the transcript stays readable.

## [1.23.0] - 2026-08-08

### Added
- Coding-plan usage-window tracking for the subscription orchestration backends
  (Claude Code, Codex, and OpenCode + Z.AI GLM). qmax-code now tracks the plan's
  rolling 5-hour limit — when it opens, how many turns/tokens it has used, and
  when it resets — and surfaces it in the input status bar and a new `/plan`
  command (also summarized in `/status` and `/cost`). The window length is
  configurable via `plan_window_hours` (default 5).
- OpenCode and Codex backends now report per-turn token usage (previously only
  Claude Code did), feeding both the session cost totals and the plan window.

### Fixed
- OpenCode error events (`{"type":"error", ...}`) were parsed and surfaced
  instead of being silently dropped. In particular, a `429` / usage-limit
  refusal — the exact signal that the coding-plan window is full — now prints a
  clear "coding-plan limit reached" message and marks the window exhausted,
  reading the provider's reset time from rate-limit headers when present.
  Provider errors carrying an HTTP status code (auth, quota, 5xx) are shown;
  benign status-code-less events that opencode 1.0.x emits even on successful
  turns are suppressed unless output is verbose, so they don't become noise.
- A coding-plan limit is now recorded even when the turn returns an error. A
  refusal that produces no assistant output exits non-zero, so reading the
  limit reporter only on success left the window un-exhausted — the exact
  state the feature exists to show.
- The usage window now rolls over at its effective reset time. When a provider
  reports an authoritative reset earlier than the local window length, the
  first accepted turn after it opens a fresh window instead of landing in the
  exhausted one and showing a limit that no longer applies.
- Usage windows are tracked per subscription quota. `/cc`, `/codex`, and
  `/opencode` switch between independent plans mid-session, so a single shared
  tracker combined turns and exhaustion state across separate subscriptions.
  OpenCode is keyed per provider, since its providers meter separately.
- OpenCode no longer undercounts multi-step turns. Usage was overwritten on
  every token-bearing event, keeping only the final step, while opencode emits
  usage on each `step-finish` — so a turn that called tools lost every earlier
  step. Usage now accumulates across steps.
- The egress recorder no longer races net/http's asynchronous request-body
  write. `RoundTrip` returns as soon as the response headers arrive, so reading
  the body-completion flag synchronously could snapshot mid-write and record a
  fully-sent request body as incomplete (`ReqBytes=0`, empty SHA-256) — the
  flake behind the red Go Tests run on v1.22.2. The recorder now waits for the
  transport to close the body before capturing its byte count and hash.

## [1.22.2] - 2026-08-04

## [1.22.1] - 2026-08-03

### Fixed
- `serve --mcp` now routes authenticated QualityMax tool calls through the
  cloud MCP endpoint instead of calling the REST API directly. Calls made via
  the local MCP server were previously invisible to the platform — they never
  set trace context, so they produced no session history — and they returned
  UI-shaped REST payloads carrying every script's full source, which no
  server-side response budget could reach. Local tools, standalone mode, and
  REST lifecycle traffic are unchanged (#158).
- Browser login now mints an MCP-compatible token, so the cloud routing above
  is actually usable straight after `qmax-code` sign-in rather than silently
  falling back (#159).

### Note
- These fixes merged on 2026-07-28 but were never released: the v1.22.0 tag
  points at the commit immediately before them, so no published build has
  contained them until now.

## [1.22.0] - 2026-07-24

### Added
- Added supported standalone local-only mode (`--local`,
  `qmax-code config set local_only true`, or `QMAX_LOCAL_ONLY=1`). It skips
  QualityMax onboarding and credential loading while retaining local
  repository work across built-in and CLI orchestration backends.
- Standalone tool catalogs now expose only planning/workspace file operations
  and allowlisted local commands. MCP children inherit the mode, and
  execution-time checks reject direct calls to hidden QualityMax tools.

### Documentation
- Updated the README and contributor/security documentation for the v1.21
  feature set, including current backends, QA skills, Exposure Receipts, live
  feeds, native test execution, sessions, and configuration.
- Added orchestration-mode and command references, and corrected the in-app
  `/help` and slash-menu descriptions to reflect the unified backend/model/
  effort picker.

## [1.21.2] - 2026-07-22

### Fixed
- Typing a new message while the agent is processing no longer drops spaces.
  Bubble Tea delivers the spacebar as `tea.KeySpace` (not `tea.KeyRunes`);
  the turn-running input viewport was missing that case so every space was
  silently discarded — messages appeared as a single run-on word (#154).

## [1.21.1] - 2026-07-18

### Fixed
- The input panel is no longer overwritten or displaced by streamed agent
  output while a turn is running (#153).

## [1.21.0] - 2026-07-18

### Added
- Exposure Receipt: a per-session log of every LLM and cloud-API egress
  (QUA-1316). Guards all egress paths and includes concurrent-body snapshot
  tests (#149, #150, #151).

### Changed
- Terminal input status layout improvements (#152).

## [1.20.9] - 2026-07-13

### Fixed
- Activating the OpenCode backend no longer aborts skill install with
  `skills: unknown backend "opencode"`. OpenCode is now a first-class skills
  backend: the QA skill catalog materializes into `~/.config/opencode/skills/`
  (name + description frontmatter, matching OpenCode's recognized schema) on
  activation and on every launch, alongside Claude Code and Codex. `/skills`
  status and `/skills install` now cover the OpenCode (`oc`) backend too.

## [1.20.8] - 2026-07-13

### Added
- Added the OpenCode backend. Enable a provider with `/providers enable <id>`,
  then select an enabled `provider/model` in `/orch` or switch directly with
  `/opencode`. OpenCode sessions resume natively and receive qmax tools through
  a managed MCP configuration.
- Added per-user, opt-in OpenCode providers for Z.AI Coding Plan, Groq, and
  OpenRouter. Provider keys are kept in the OS keychain; only providers the
  current user enables are shown in the model picker.

### Fixed
- OpenCode model discovery now receives the enabled provider's keychain-backed
  environment variables, so Groq and OpenRouter models appear in `/orch`.
- Switching to OpenCode now rejects model overrides from other backends and
  validates setup before replacing the active agent.
- OpenCode standard permissions now apply a managed policy, and enabling a
  provider warns when a literal API key remains in the user's OpenCode config.

## [1.20.7] - 2026-07-12

### Fixed
- `--save-session` (and a persisted `auto_save=true`) now also persists
  one-shot (`-p` / positional-arg) sessions to disk. Previously the flag
  only set an in-memory config field that the one-shot dispatch path never
  read, so scripted/CI single-prompt runs were silently never saved.
- MCP mode (`serve --mcp`) now redirects raw fd 1 writes, not just Go's
  `os.Stdout` variable, to stderr on Unix. Subprocess/library writes below
  the Go runtime could otherwise still corrupt the JSON-RPC stdout stream.
- `/set cloud_sync` (the documented key) now works; previously only the
  undocumented `cloudsync` alias was recognized.

## [1.20.6] - 2026-07-11

### Added
- Added GPT-5.6 Terra, Sol, and Luna to the Codex `/orch` model picker, ahead
  of GPT-5.5. Codex number shortcuts 6–0 now map to Terra, Sol, Luna, GPT-5.5,
  and o4-mini (o3, o3-mini, and GPT-4o remain selectable without shortcuts);
  o4-mini stays the default Codex row. Confirmed Claude Fable 5 and Sonnet 5
  (1M ctx) from #138 are already present in the Claude Code picker.

### Fixed
- Cerebras request failures now print their underlying error details instead of
  only the generic fallback message.

## [1.20.5] - 2026-07-02

### Added
- Added Claude Fable 5 and Claude Sonnet 5 to the Claude Code `/orch` model
  picker, with Sonnet 5 as the default Claude Code row. Direct API picker
  unchanged; CC number shortcuts 1–5 now map to Fable 5, Sonnet 5, and Opus
  variants (Sonnet 4.6 and Haiku 4.5 remain selectable without shortcuts).

### Changed
- `sonnet` shorthand and `-model claude-sonnet-5` / `claude-fable-5` now
  resolve through the shared model registry; Sonnet 5 intro pricing ($2/$10
  MTok through Aug 31, 2026) is reflected in `/cost` and `/status`.

## [1.20.4] - 2026-06-30

### Fixed
- Updated the installer flow to remove stale qmax CLI guidance, show the
  installed qmax-code version, and point users at standalone setup commands.

## [1.20.3] - 2026-06-30

### Fixed
- MCP server mode now reserves stdout exclusively for JSON-RPC responses,
  redirecting stray tool/TUI output to stderr so Codex and Claude Code rmcp
  transports are not killed by non-JSON output.
- MCP tool dispatch panics now return JSON-RPC internal errors instead of
  crashing the subprocess and closing the transport.

### Tests
- Added regression coverage for clean MCP JSON-RPC output and RunServer stdout
  redirection.

## [1.20.2] - 2026-06-29

### Added
- Gemma 4 31B is now a first-class Cerebras model with `reasoning_effort`
  support, a `/gemma` activation shortcut, and `/orch` picker routing for the
  existing Cerebras backend.
- Cerebras responses now surface live speed metrics from `time_info`, and Gemma
  vision turns include screenshot-to-Playwright-test guidance.

### Fixed
- QualityMax test-case tool calls now send numeric priorities expected by the
  API while still accepting model-friendly labels like `critical`, `high`,
  `medium`, and `low`.
- Replaced novelty thinking-spinner messages with neutral agent status text.

## [1.20.1] - 2026-06-29

### Fixed
- Cerebras/native backend can now perform real local coding work: the system
  prompt explicitly treats local code inspection, edits, PR review, and local
  tests as first-class workflows.
- Added a targeted `edit_file` local tool for exact text replacements, so the
  Cerebras backend no longer has to rely on blocked shell redirects/heredocs or
  risky whole-file rewrites for source edits.
- `run_command` now allows `gh` and `rg`, enabling GitHub PR inspection and
  fast repository search from the Cerebras tool loop while preserving the
  existing shell-control-token restrictions.

## [1.20.0] - 2026-06-28

### Added
- **Cerebras inference backend.** Select `backend=cerebras` to drive the native
  qmax agent loop through Cerebras's OpenAI-compatible API using native function
  calling against the full qmax tool set — fast and low-cost, no Anthropic key or
  external CLI required. Configure with `CEREBRAS_API_KEY` (stored in the OS
  keychain) plus optional `cerebras_model` (default `gpt-oss-120b`) and
  `cerebras_base_url` (default `https://api.cerebras.ai/v1`). Activate via
  `qmax-code config set backend cerebras`, `--backend cerebras`, or the
  `CEREBRAS_API_BASE` / `CEREBRAS_MODEL` env vars. Works in both interactive and
  one-shot modes.
- Cerebras is selectable in the `/orch` model picker (its own section with
  `gpt-oss-120b`, `zai-glm-4.7`, and `gemma-4-31b` (vision, preview), plus a
  key-status indicator). Choosing it prompts
  for the API key inline when one isn't configured yet (blank cancels), saving it
  to the OS keychain.
- Cerebras image input: image blocks are converted to OpenAI-style multimodal
  `image_url` content parts, so vision-capable models (e.g. `gemma-4-31b`) receive
  pasted images and screenshots instead of silently dropping them.

### Fixed
- `config set cerebras_key` no longer echoes the raw secret back to the terminal;
  it now prints `(set; stored in OS keychain)`.
- Switching backends with `/api`, `/cc`, `/codex`, or `/ollama` now clears the
  active Cerebras client, so live backend switches actually leave the Cerebras
  loop instead of continuing to route every turn through it.

## [1.18.3] - 2026-06-22

### Fixed
- Fixed Claude Code credential lookup on macOS by checking the correct Keychain service name `"Claude Code-credentials"` and added support for `.credentials.json` (leading dot) fallbacks.

## [1.18.2] - 2026-06-22

### Added
- `qmax-code cc connect` reads the local active Claude Code credentials (from macOS Keychain or fallback credentials.json file) and securely uploads them to the authenticated QualityMax user.

## [1.18.1] - 2026-06-15

### Added
- `qmax-code codex connect` performs a fresh Codex OAuth login and securely
  attaches it to the authenticated QualityMax user. It reuses the existing
  one-time browser login when QualityMax authentication is missing or expired,
  and never accepts or sends a target user ID.

## [1.18.0] - 2026-06-04

### Added
- Imported the 15 browser/runtime QA skills from [Quality-Max/free-qa-skills](https://github.com/Quality-Max/free-qa-skills): `accessibility-check`, `broken-link-scan`, `cold-load-waterfall`, `console-error-scan`, `cookie-privacy-scan`, `core-web-vitals`, `form-validation-scan`, `i18n-rtl-audit`, `mixed-content-scan`, `page-weight-budget`, `responsive-screenshots`, `security-headers-check`, `seo-check`, `third-party-bloat`, `ui-ux-scan`. Unlike the static-analysis skills, these drive a live page load and declare a Playwright MCP dependency (surfaced to Codex via `agents/openai.yaml`). The catalog now ships **27 skills** and fully mirrors free-qa-skills plus the qmax-specific ones.

## [1.17.1] - 2026-06-04

### Added
- `/skills` command surfaces the QA skill catalog from inside qmax-code: lists all 12 skills with their short description and a per-backend ✓/· install marker (Claude Code + Codex). `/skills install` (re)materializes the catalog into both `~/.claude/skills` and `~/.codex/skills` on demand. Previously the skills were only visible inside the spawned CLI sessions, with no way to see or manage them from qmax-code.

## [1.17.0] - 2026-06-04

### Added
- Eight pure-static-analysis review skills added to the orch catalog (#120): `diff-risk-review`, `secret-scan`, `dependency-audit`, `dead-code-scan`, `complexity-hotspots`, `error-handling-audit`, `test-quality-review`, `flaky-selector-scan`. Like `sast-presurgery`, they reason over the diff/source and declare no MCP dependency, so they work in both Claude Code and Codex sessions. The catalog now ships 12 skills, materialized into `~/.claude/skills` and `~/.codex/skills`.

## [1.16.18] - 2026-06-04

### Fixed
- Skill materialization (1.16.17) never ran for users who already had the qmax MCP installed: it was nested inside `RunOrch`, which the REPL and startup gate behind `!IsOrchInstalled(backend)`. Since the guard short-circuits once the MCP entry exists, every existing orch user was locked out of the QA skills. Decoupled skill install from the one-time MCP guard — it now runs on every backend activation and every launch (idempotent), so the catalog reaches existing users and refreshes on upgrade. New `setup.InstallSkills` / `setup.InstallSkillsReport`.

## [1.16.17] - 2026-06-04

### Added
- Orch now materializes the qmax QA skills (`migrate-to-playwright`, `qa-quality-gate`, `sast-presurgery`, `qa-triage`) as native `SKILL.md` folders into Claude Code (`~/.claude/skills`) and Codex (`~/.codex/skills`) during backend setup, so they auto-load in every CLI session — not just qmax-code (#117). Codex skills additionally get an `agents/openai.yaml` declaring their qmax MCP dependency. MCP prompts were not used as the bridge because Codex does not yet surface them as slash commands ([openai/codex#8342](https://github.com/openai/codex/issues/8342)); `SKILL.md` is consumed natively by both CLIs.

### Security
- Skill materialization writes owner-only files (`0600`) and directories (`0700`) deterministically regardless of umask, validates skill names to a single safe path segment, and rejects symlinked skills directories that resolve outside the user's home (#117).

## [1.16.16] - 2026-06-03

### Added
- Claude Opus 4.8 and Opus 4.8 (1M context) in the `/orch` model picker (#115). The `opus` shorthand and `auto` routing now resolve to Opus 4.8; Opus 4.7 stays selectable by full ID. The 1M variant uses the `claude-opus-4-8[1m]` selector on the Claude Code backend.

### Fixed
- `TokenUsage.EstimatedCost` used retired rates, making `/cost` and `/status` wrong by 3–4× (#115). Corrected to current standard per-MTok pricing: Opus 4.6/4.7/4.8 $5/$25 (was the Opus 4.1 $15/$75), Haiku 4.5 $1/$5 (was the Haiku 3 $0.25/$1.25); Sonnet 4.6 $3/$15 unchanged. The 1M window bills at these same standard rates (no >200K premium tier), so flat per-model pricing is correct.

## [1.16.15] - 2026-06-02

### Added
- `internal/security.IsSafePublicURL`: an SSRF host-validator for user-supplied outbound URLs (QUA-766, #113). Rejects non-http(s) schemes, `localhost`/`*.localhost`/`*.local`, every IPv6 literal, and every IPv4 literal in any resolver notation — closing the octal/hex/decimal/short-form/bare-32-bit bypasses (`0177.0.0.1`, `0x7f.0.0.1`, `2130706433`, `[::1]`, …) in one rule, which inherently covers loopback, cloud-metadata, and RFC-1918 ranges. Preparatory: no call site yet — wire it in when an outbound-URL surface (MCP client, "fetch this URL") lands.

### Changed
- Stop tracking `.claude/` session state in git (added to `.gitignore`).

## [1.16.14] - 2026-06-02

### Added
- Native `update_plan` planning tool for the Anthropic agent loop (QUA-764, #110). Multi-step flows (generate→run→heal, gap analysis, CI/CD setup) now surface a status-tracked checklist (`✓`/`▸`/`◦` + done/total) in the terminal. Full-replace semantics, 3-state status, ~20-step cap; side-effect-free (a compact `{total,done}` goes to the model, the checklist renders from the tool input). Native-agent only — excluded from the MCP server export so it doesn't collide with Claude Code's own TodoWrite.
- `internal/fastapply`: a backend-agnostic Fast Apply safety-guard harness (QUA-765, #111). Wraps "small model regenerates the whole file from an edit" with guards that turn any suspect result into a typed error instead of a corrupted write: pre-flight size rejection, truncation / abnormal-finish refusal, drastic-shrink guard (>50% line drop on files ≥40 lines), outer-fence stripping, and trailing-newline preservation. The model call is injected as a `Generator`, so the guards are pure and fully unit-tested. Not yet wired to a consumer (`write_file`/`update_script` are candidates).

## [1.16.5] - 2026-05-09

### Changed
- Phase 2 steps 4–7 of the package reorg, shipped together. Extracted four packages out of `package main`:
  - `internal/agent` (Phase 2 step 4, #89): `Agent`, `CCAgent`, `CodexAgent`, `OllamaClient`, tool dispatcher, MCP-config writers. Several `Agent` fields are now exported because the REPL drives session state from outside (history on resume, usage for `/cost`, etc.).
  - `internal/mcp` (Phase 2 step 5, #90): the stdin/stdout MCP server CC spawns via `qmax-code serve --mcp`. `Version` is plumbed in as a parameter rather than reaching into package main.
  - `internal/setup` (Phase 2 step 6, #91): first-run wizard, autonomy/global-install consent prompt, MCP installer for CC and Codex.
  - `internal/repl` (Phase 2 step 7, #92): the entire interactive REPL — slash commands, prompt queue, signal handling, live-feed auto-launch, `/browserfeed` VNC viewer. `main.go` now contains only flag parsing, subcommand routing, agent construction, and one-shot prompt handling (404 lines, down from 1960).

### Security
- `session.LoadSession` now rejects path-traversal IDs (e.g. `../etc/passwd`) via a new `IsValidSessionID` validator (alphanumeric + `_-`, ≤64 chars). Pre-existing in `main.go` since the `/resume` command first shipped; surfaced when the handler moved into `internal/repl` and triggered a fresh SAST scan.
- `agent.NewOllamaClient` now rejects URLs whose scheme isn't `http` or `https` via a new `agent.ValidateOllamaURL`. Same scheme check is run at the REPL call sites (`/orch`, `/ollama`, `/set ollama on`) so user-supplied config URLs can't escape into HTTP requests as `file://`, `gopher://`, etc.

## [1.16.4] - 2026-05-09

### Changed
- Phase 2 step 3 of the package reorg: extracted `internal/session` (session save/load, prompt queue, cloud-session tracker, platform stdin readers). Anthropic Messages API wire types (`Message`, `ContentBlock`, `ImageSource`, `APIRequest/Response/Usage`, `ToolDef`) moved to `internal/api/messages.go` so session, agent, mcp, and cloud upload all share one definition. No user-visible behavior change.

## [1.16.3] - 2026-05-09

### Changed
- Phase 2 step 2 of the package reorg: extracted `internal/tui` (terminal, theme, input, progress, term_*, max_ascii, media, tui_backend), and moved the runtime context types (`SessionContext`, `TokenUsage`, `QMaxConfig`, `GitInfo`) plus Anthropic model constants into `internal/api`. `maskURL` consolidated into `internal/sysutil.MaskURL`. `ShowModelPicker` now takes a `ModelPickerOpts` struct. No user-visible behavior change.

## [1.16.2] - 2026-05-08

### Changed
- Phase 2 of the package reorg: extracted `internal/api` (api client, auth, keychain, config). `UploadSessionMessages([]Message)` is now `UploadSessionEvents([]any)` — the api package no longer references `Message`. `LoginInteractive` / `LoginViaBrowser` moved to `interactive_setup.go` since they need TUI helpers. Defensively `url.QueryEscape` the server-supplied auth code in the cli-poll URL. No user-visible behavior change.

## [1.16.1] - 2026-05-07

### Changed
- Internal restructure: extracted `internal/security`, `internal/vnc`, and `internal/sysutil` out of the flat root `package main`. No user-visible behavior change. Sets up follow-up extractions (agent, tui, api, session, tools, mcp) once a shared `internal/core` package lands.

## [1.15.7] - 2026-05-04

### Fixed
- **Cloud session sync was silently dropping all conversation content.** `UploadSessionMessages` posted to `POST /api/agent-sessions/{id}/messages`, which the server doesn't expose (405). Every completed cloud session since 1.15.0 ended with `event_count: 0` and the auto-summary "No agent session events to summarize." Now posts to `/events` with the correct discriminated-union shape `{"events":[{"type":"message","payload":<msg>}, ...]}`. Verified live; server-generated summaries now reflect the actual conversation.

### Added
- `/cloudsync` slash command — native TUI toggle for cloud session sync (Enabled / Disabled), as an alternative to `/set cloudsync ...`. Persists to config and starts the cloud session immediately when enabled.

## [1.15.6] - 2026-05-04

### Fixed
- Write Codex MCP configuration as TOML so Codex CLI/cloud session uploads can read the generated MCP server setup correctly.

## [1.11.0] — 2026-04-16

### Added
- **Full Ollama agent mode** — Gemma handles everything including tool dispatch via prompt-based `<action>` blocks. 10 actions: list_projects, list_test_cases, list_scripts, run_test, start_crawl, review_repo, get_script, get_project_summary, check_test_status, create_pr.
- **Three switchable modes** — `/ollama` cycles: OFF → CHAT → FULL
- **Dual model support** — 4B for chat, 12B for tool dispatch (`ollama_agent_model`)
- **Tool intent detection** — `needsTools()` prevents hallucination in CHAT mode

### Fixed
- Version var for `-ldflags -X`, `/ollama` autocomplete, `/set` usage hint, context canceled on API calls, anti-hallucination prompt

## [1.10.0] — 2026-04-16

### Added
- **Ollama integration** — self-hosted LLM (Gemma 3 4B) as the cheap chat tier. When configured, conversational responses go to your GPU instead of Claude Haiku, saving API costs. Tool orchestration stays on Claude Sonnet.
- **Circuit breaker** — 3 consecutive failures trip a 120s cooldown, then transparent fallback to Claude
- **Runtime toggle** — `/set ollama on|off` to switch mid-session
- **Config support** — `ollama_url` and `ollama_model` via config file or env vars (`OLLAMA_BASE_URL`, `OLLAMA_MODEL`)

## [1.9.0] — 2026-04-16

### Added
- **Review preferences tools** — `get_review_preferences` and `set_review_preferences` now available as agent tools, letting users configure what the AI reviewer focuses on directly from the CLI
- **Capability lanes** — agent detects user persona (vibecoder, founder, pro dev, pro QA) and adapts tool suggestions and verbosity accordingly
- **Discovery nudges** — contextual hints that surface relevant QualityMax features based on what the user is doing

## [1.8.4] — 2026-04-15

### Fixed
- **Language-aware security scanner** (`scanCodeSecurity`) — the pre-fix
  version rejected any script not containing Playwright/Jest markers
  (`test(`, `describe(`, `it(`). This silently blocked every Go, Rust,
  and Python script update with "Security scan failed — No test() or
  describe() found". A live user hit this trying to heal Go tests in
  the Qmax Code project: every update attempt with valid Go (`func
  TestFoo(t *testing.T)`) returned the same error with no path forward.

  Now detects language (Go / Rust / Python / JS) from code shape and
  runs language-appropriate checks:
  - **Go**: `func Test|Benchmark|Fuzz|Example` as the test-declaration
    marker; blocks `os/exec`, `syscall`, `unsafe`, `exec.Command`.
  - **Rust**: `#[test]` / `#[tokio::test]` / `#[cfg(test)]` markers;
    blocks `std::process::Command`, `unsafe {}`.
  - **Python**: `def test_...` / `unittest.TestCase` / `pytest.fixture`
    markers; blocks `subprocess.*`, `eval()`, `exec()`, `os.system`,
    `__import__`.
  - **JS/Playwright**: unchanged — the original dangerous-patterns
    table only runs here now (it was already JS-specific, just wasn't
    scoped).

### Tests
- **13 new tests** in `security_language_test.go` covering:
  language detection for Go (package + testing.T/B/F, function
  prefixes), Rust (`#[test]` / `#[tokio::test]`), Python (pytest /
  unittest), JS (Playwright / Jest); regression tests that a valid
  Go/Rust/pytest file passes with zero violations; per-language
  dangerous patterns fire correctly (`os/exec`, `std::process::Command`,
  `subprocess`); cross-language false-positive guard (`process.env`
  in a Go comment doesn't trip the JS rule); `hasTestDeclaration`
  table covering every language's positive/negative shapes.

## [1.8.3] — 2026-04-14

### Added
- **`qmax-code config` subcommand** — `config show`, `config set KEY VALUE`, `config unset KEY`, `config reset`. Strict validation: rejects invalid frameworks, wrong int/bool types, unknown keys. Replaces the "hand-edit ~/.qmax-code/config.json" workflow called out in the PR #29 review.

### Changed
- **Enriched "framework not supported for local execution" error** — now explains *why* native frameworks run server-side (toolchain weight, `$GOPATH` / `$CARGO_HOME` pollution) so users understand the tradeoff without a support ticket.
- **`pruneToolUse` placeholder consolidation** — typed-vs-map placeholders now share a single `orphanPlaceholderText` constant via `orphanPlaceholderTyped()` / `orphanPlaceholderMap()` helpers. Closes the shape-drift risk flagged in the PR #29 review (adding a new `ContentBlock` field no longer risks the `[]interface{}` path diverging silently).
- **Added `empty-vs-missing framework` comment** in the `generate_test_code` dispatcher so future maintainers know the fallback-to-DefaultFramework semantics are intentional.

### Tests
- **5 new `stripOrphanedToolUse` tests** — empty history, multi-loop pairing, reverse orphan (tool_result without tool_use), nil content, trailing edge case.
- **4 new `detectProjectFramework` tests** — `go.sum` without `go.mod`, symlinked marker files, quadruple-framework priority, non-existent dir.
- **1 new forward-compat test** — loads a pre-1.8.0 config JSON (no `default_framework`) and verifies no crash + all legacy fields preserved + new field defaults to empty.
- **8 new `config set` tests** — happy path, bad value rejection, unset semantics, int parsing, bool forms (true/yes/1/on vs false/no/0/off/""), unknown-key rejection, disk persistence, `parseConfigBool` table.

### Docs
- **CHANGELOG.md added** — versioned changelog for the 1.7.0 → 1.8.x history.

## [1.8.2] — 2026-04-14

### Fixed (security + review findings from PR #29)
- **XSS in Console tab rendering** — `log.type` was unsanitized at 3 DOM sites; now whitelisted to `/^[a-z_-]{1,16}$/` with fallback to `"log"`. (Surfaces via qa-rag-app UI; client-side defense in depth.)
- **Error-code prefix round-trip** — `doRequest` now parses both FastAPI `{"detail": "..."}` and MCP `{"success": false, "error": "[CODE] ..."}` envelopes. `[NOT_FOUND]` / `[FORBIDDEN]` / `[BAD_REQUEST]` prefixes propagate intact so callers can parse intent when HTTP status alone isn't in scope.
- **Client-side framework allow-list** — `validateFramework` + `allowedFrameworks` whitelist. `GenerateTestCode` and `SetupCICD` short-circuit before posting if the framework value is invalid.
- **Wizard confirmation prompt** — first-run framework detection is no longer silently saved. Users explicitly pick "Yes, save it" vs "No, I'll pick per-call".
- **Fallback message on empty detection** — when the wizard can't identify a framework, it now says so and points at `--framework` / config.json instead of silently moving on.
- **Orphaned `tool_use` stripper** (`stripOrphanedToolUse`) — fixes the `API error 400: messages.N.content: Input should be a valid list` crash that hit live sessions when tools failed or users interrupted mid-loop. Detects assistant messages with `tool_use` blocks whose matching `tool_result` isn't in the next message, prunes them (keeping text), inserts a placeholder when stripping would leave the message empty.
- **`runLocalTest` doc comment** — clarifies the pytest/playwright=local vs rust_cargo/go_test=server dispatch semantics.

### Added
- **`run_native_test` MCP tool** — executes Rust (`cargo test`) / Go (`go test -json ./...`) automation scripts via `POST /api/automation/execute` and returns a normalized result (status, passed/failed/total, console_logs, test_output, test_errors).
- **`setup_cicd` MCP tool** — creates a GitHub Actions workflow PR on the linked repo. Auto-detects the framework from the repo's language analysis; for Rust, auto-detects apt packages from Cargo.lock.
- **`framework` param on `generate_test_code`** — previously hardcoded Playwright; now accepts `playwright / pytest / rust_cargo / go_test` and defaults to `DefaultFramework` from config when omitted.
- **First-run wizard framework detection** — `detectProjectFramework` checks cwd for `Cargo.toml`, `go.mod`, `playwright.config.*`, `pyproject.toml` / `pytest.ini` / `tox.ini`. Priority: Rust > Go > Playwright > pytest.
- **`qmax-code config` subcommand** — `config show`, `config set KEY VALUE`, `config unset KEY`, `config reset`. Edit `default_framework`, `default_project`, `default_model`, `professional`, `auto_save`, `max_token_budget` without hand-editing JSON.
- **Enriched "framework not supported for local execution" error** — now explains why native frameworks run server-side (toolchain weight + `$GOPATH` / `$CARGO_HOME` pollution avoidance) and points at `run_native_test`.

### Tests
- **11 new HTTP tests** (`api_client_native_test.go`) — httptest.Server-based coverage of `RunNativeTest`, `SetupCICD`, `GenerateTestCode(framework)` body shapes + error prefix round-trip.
- **6 + 5 new tests** for `stripOrphanedToolUse` (paired no-op, orphan strip, placeholder insertion, `[]interface{}` shape, partial match, trailing, empty history, multi-loop, reverse orphan, nil content).
- **14 + 4 new tests** for `detectProjectFramework` (every marker file, polyglot priority, triple priority, symlinked marker, `go.sum` without `go.mod`, non-existent dir).
- **Config round-trip forward-compat test** — loads a pre-1.8.0 config JSON (missing `default_framework`) and verifies upgrade doesn't crash or lose existing fields.

### Related
- Client-side counterpart of Quality-Max/qamax-rag-app#387 (server-side MCP tools).
- Follow-up on the diff-analysis prompt guards from Quality-Max/qamax-rag-app#385.

## [1.8.1] — 2026-04-14

Internal patch — subsumed by 1.8.2. Shipped only the orphaned `tool_use` stripper to unblock a live session; the full review fix cycle landed in 1.8.2.

## [1.8.0] — 2026-04-14

Internal patch — subsumed by 1.8.2. Shipped the initial Rust/Go support (new tools, API methods, wizard detection).

## [1.7.0] — 2026-04-09

Previous release. Session stability, batch arrays, project lookup, terminal fixes.
