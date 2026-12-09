package repl

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Quality-Max/qmax-code/internal/agent"
	"github.com/Quality-Max/qmax-code/internal/api"
	"github.com/Quality-Max/qmax-code/internal/tui"
)

// cloudSyncRecorder is a fake QualityMax agent-sessions API that records every
// create, finalize, and event-upload request the REPL makes during one Run.
type cloudSyncRecorder struct {
	mu        sync.Mutex
	created   []int               // project_id of each created session, in order
	completed []string            // cloud IDs finalized via PATCH
	uploads   map[string][]string // cloud ID -> raw event-upload bodies
}

func newCloudSyncRecorder(t *testing.T) (*cloudSyncRecorder, *api.APIClient) {
	t.Helper()
	rec := &cloudSyncRecorder{uploads: map[string][]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec.mu.Lock()
		defer rec.mu.Unlock()
		path := r.URL.Path
		switch {
		case r.Method == http.MethodPost && path == "/api/agent-sessions":
			var req struct {
				ProjectID int `json:"project_id"`
			}
			_ = json.Unmarshal(body, &req)
			rec.created = append(rec.created, req.ProjectID)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"session_id": "cloud-" + strconv.Itoa(len(rec.created)),
			})
		case r.Method == http.MethodPatch && strings.HasPrefix(path, "/api/agent-sessions/"):
			rec.completed = append(rec.completed, strings.TrimPrefix(path, "/api/agent-sessions/"))
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodPost && strings.HasSuffix(path, "/events"):
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/agent-sessions/"), "/events")
			rec.uploads[id] = append(rec.uploads[id], string(body))
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	return rec, &api.APIClient{BaseURL: srv.URL, APIKey: "qm-test-key", HTTP: srv.Client()}
}

func (rec *cloudSyncRecorder) allUploads() string {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	var all []string
	for _, bodies := range rec.uploads {
		all = append(all, bodies...)
	}
	return strings.Join(all, "\n")
}

// newCloudSyncAgent returns a connected agent with cloud sync already opted in.
func newCloudSyncAgent(client *api.APIClient, projectID int) *agent.Agent {
	cfg := api.DefaultConfig()
	on := true
	cfg.CloudSync = &on
	return newTestAgent(cfg, &api.SessionContext{API: client, ProjectID: projectID})
}

// scriptCloudSyncPicker answers successive /cloudsync pickers with choices.
func scriptCloudSyncPicker(choices ...bool) {
	var mu sync.Mutex
	i := 0
	showCloudSyncPicker = func(*bool) (bool, bool) {
		mu.Lock()
		defer mu.Unlock()
		if i >= len(choices) {
			return false, false
		}
		c := choices[i]
		i++
		return c, true
	}
}

// scriptSettingsCloudSync answers successive /settings pickers by setting
// cloud_sync to each value in turn.
func scriptSettingsCloudSync(values ...string) {
	var mu sync.Mutex
	i := 0
	showSettingsPicker = func([]tui.SettingsRow) tui.SettingsPickerResult {
		mu.Lock()
		defer mu.Unlock()
		if i >= len(values) {
			return tui.SettingsPickerResult{}
		}
		v := values[i]
		i++
		return tui.SettingsPickerResult{Confirmed: true, Changes: map[string]string{"cloud_sync": v}}
	}
}

// assertConsentBoundary checks the invariant shared by every opt-out/opt-in
// path: the session abandoned at opt-out is never finalized or uploaded, the
// turn typed while sync was off never leaves the machine, and the session
// opened at re-opt-in uploads only the turn that followed it.
func assertConsentBoundary(t *testing.T, rec *cloudSyncRecorder, wantProjects []int) {
	t.Helper()
	rec.mu.Lock()
	created := append([]int(nil), rec.created...)
	completed := append([]string(nil), rec.completed...)
	abandoned := rec.uploads["cloud-1"]
	resumed := strings.Join(rec.uploads["cloud-2"], "\n")
	rec.mu.Unlock()

	if len(created) != len(wantProjects) {
		t.Fatalf("created sessions for projects %v, want %v", created, wantProjects)
	}
	for i := range wantProjects {
		if created[i] != wantProjects[i] {
			t.Fatalf("created sessions for projects %v, want %v", created, wantProjects)
		}
	}
	for _, id := range completed {
		if id == "cloud-1" {
			t.Errorf("abandoned session cloud-1 was finalized after opt-out (completed=%v)", completed)
		}
	}
	if len(abandoned) != 0 {
		t.Errorf("abandoned session cloud-1 uploaded events after opt-out: %v", abandoned)
	}
	all := rec.allUploads()
	for _, secret := range []string{"before-opt-out", "private-turn"} {
		if strings.Contains(all, secret) {
			t.Errorf("upload contains %q, which was not consented for the new session:\n%s", secret, all)
		}
	}
	if !strings.Contains(resumed, "after-opt-in") {
		t.Errorf("new session cloud-2 did not upload the post-opt-in turn; uploads:\n%s", resumed)
	}
	if !strings.Contains(strings.Join(completed, ","), "cloud-2") {
		t.Errorf("new session cloud-2 was not finalized on exit (completed=%v)", completed)
	}
}

func TestRunCloudSyncPickerOptOutIsolatesPrivateTurn(t *testing.T) {
	replEnv(t)
	stubSeams(t)
	rec, client := newCloudSyncRecorder(t)
	ag := newCloudSyncAgent(client, 7)
	cli := &fakeCLI{response: "ok"}
	scriptCloudSyncPicker(false, true)

	runREPL(t, ag, cli,
		"before-opt-out",
		"/cloudsync", // opt out
		"private-turn",
		"/cloudsync", // opt back in
		"after-opt-in",
	)

	assertConsentBoundary(t, rec, []int{7, 7})
}

func TestRunSetCloudSyncOptOutIsolatesPrivateTurn(t *testing.T) {
	replEnv(t)
	stubSeams(t)
	rec, client := newCloudSyncRecorder(t)
	ag := newCloudSyncAgent(client, 7)
	cli := &fakeCLI{response: "ok"}

	runREPL(t, ag, cli,
		"before-opt-out",
		"/set cloud_sync false",
		"private-turn",
		"/set cloud_sync true",
		"after-opt-in",
	)

	assertConsentBoundary(t, rec, []int{7, 7})
}

func TestRunSettingsCloudSyncOptOutIsolatesPrivateTurn(t *testing.T) {
	replEnv(t)
	stubSeams(t)
	rec, client := newCloudSyncRecorder(t)
	ag := newCloudSyncAgent(client, 7)
	cli := &fakeCLI{response: "ok"}
	scriptSettingsCloudSync("false", "true")

	runREPL(t, ag, cli,
		"before-opt-out",
		"/settings",
		"private-turn",
		"/settings",
		"after-opt-in",
	)

	assertConsentBoundary(t, rec, []int{7, 7})
}

// A project switch while sync is off must not resurrect the abandoned
// session, and re-opting in must open a fresh session under the new project.
func TestRunCloudSyncProjectSwitchWhileOptedOut(t *testing.T) {
	replEnv(t)
	stubSeams(t)
	rec, client := newCloudSyncRecorder(t)
	ag := newCloudSyncAgent(client, 7)
	cli := &fakeCLI{response: "ok"}
	scriptCloudSyncPicker(false, true)

	runREPL(t, ag, cli,
		"before-opt-out",
		"/cloudsync", // opt out
		"private-turn",
		"/project 9",
		"/cloudsync", // opt back in under project 9
		"after-opt-in",
	)

	assertConsentBoundary(t, rec, []int{7, 9})
}
