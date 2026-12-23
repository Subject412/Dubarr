package syncjob

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/preview"
	"github.com/Subject412/dubarr/backend/internal/probe"
	"github.com/Subject412/dubarr/backend/internal/progress"
	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// previewTestStore satisfies preview.Store for a Manager that only ever calls
// Open in these tests; no generation runs.
type previewTestStore struct{}

func (previewTestStore) SyncJobByID(context.Context, int64) (store.SyncJobRecord, bool, error) {
	return store.SyncJobRecord{}, false, nil
}

func (previewTestStore) VaultTrackByID(context.Context, int64) (store.VaultTrackRecord, bool, error) {
	return store.VaultTrackRecord{}, false, nil
}

func (previewTestStore) VaultSetByID(context.Context, int64) (store.VaultSetRecord, bool, error) {
	return store.VaultSetRecord{}, false, nil
}

func (previewTestStore) SiblingVaultTracks(context.Context, int64, int64) ([]store.VaultTrackRecord, error) {
	return nil, nil
}

func (previewTestStore) LibraryCacheJobTargetByID(context.Context, int64) (store.LibraryCacheJobTarget, bool, error) {
	return store.LibraryCacheJobTarget{}, false, nil
}

// fakePreviewer drives the route state while delegating Open to the real
// manager, so path confinement is exercised rather than reimplemented. The
// scene maps override the job-level fallbacks per scene.
type fakePreviewer struct {
	manager     *preview.Manager
	state       preview.PreviewState
	manifest    *preview.Manifest
	failure     string
	ensureCalls []int64
	sceneCalls  []sceneCall

	sceneStates    map[int]preview.PreviewState
	sceneFailures  map[int]string
	sceneManifests map[int]*preview.Manifest

	mu          sync.Mutex
	deleteCalls []int64
	deleted     chan int64
}

// sceneCall is one POST .../preview/scene the fake was asked to queue.
type sceneCall struct {
	jobID int64
	scene int
}

func (f *fakePreviewer) Ensure(_ context.Context, jobID int64) {
	f.ensureCalls = append(f.ensureCalls, jobID)
}

func (f *fakePreviewer) EnsureScene(_ context.Context, jobID int64, scene int) {
	f.sceneCalls = append(f.sceneCalls, sceneCall{jobID: jobID, scene: scene})
}

// Delete is called off the HTTP path, so the channel is how a test waits for it
// and the mutex keeps the recorded calls race-free.
func (f *fakePreviewer) Delete(jobID int64) error {
	f.mu.Lock()
	f.deleteCalls = append(f.deleteCalls, jobID)
	f.mu.Unlock()
	if f.deleted != nil {
		select {
		case f.deleted <- jobID:
		default:
		}
	}
	return nil
}

func (f *fakePreviewer) waitDeleted(t *testing.T) int64 {
	t.Helper()
	select {
	case id := <-f.deleted:
		return id
	case <-time.After(5 * time.Second):
		t.Fatal("preview Delete was not called")
		return 0
	}
}

func (f *fakePreviewer) State(int64) preview.PreviewState { return f.state }

func (f *fakePreviewer) SceneState(_ int64, scene int) preview.PreviewState {
	if state, ok := f.sceneStates[scene]; ok {
		return state
	}
	return f.state
}

func (f *fakePreviewer) Manifest(jobID int64, scene int) (*preview.Manifest, error) {
	if f.sceneManifests != nil {
		if manifest, ok := f.sceneManifests[scene]; ok {
			return manifest, nil
		}
		return nil, fmt.Errorf("%w: job %d scene %d", fs.ErrNotExist, jobID, scene)
	}
	if f.manifest == nil {
		return nil, fmt.Errorf("%w: job %d scene %d", fs.ErrNotExist, jobID, scene)
	}
	return f.manifest, nil
}

func (f *fakePreviewer) Open(jobID int64, scene int, name string) (*os.File, string, time.Time, error) {
	return f.manager.Open(jobID, scene, name)
}

func (f *fakePreviewer) SceneFailure(_ int64, scene int) string {
	if sentence, ok := f.sceneFailures[scene]; ok {
		return sentence
	}
	return f.failure
}

type previewFixture struct {
	*queueFixture
	previewer *fakePreviewer
	mux       *http.ServeMux
	svc       *Service
	cacheDir  string
}

func newPreviewFixture(t *testing.T) *previewFixture {
	t.Helper()
	q := newQueueFixture(t)
	cacheDir := t.TempDir()
	manager, err := preview.New(preview.Dependencies{CacheDir: cacheDir, Store: previewTestStore{}})
	if err != nil {
		t.Fatalf("preview.New: %v", err)
	}
	pv := &fakePreviewer{manager: manager, state: preview.StateNone}
	mux := http.NewServeMux()
	svc := RegisterRoutes(mux, Dependencies{
		DB:               q.db.DB,
		Settings:         q.settings,
		MuxWorkerPresent: q.presence,
		RequireAdmin:     func(h http.Handler) http.Handler { return h },
		WorkDir:          q.workDir,
		Previewer:        pv,
	})
	return &previewFixture{queueFixture: q, previewer: pv, mux: mux, svc: svc, cacheDir: cacheDir}
}

func (f *previewFixture) writeSample(t *testing.T, jobID int64, scene int, name string, body []byte) {
	t.Helper()
	dir := filepath.Join(f.cacheDir, strconv.FormatInt(jobID, 10), "scene"+strconv.Itoa(scene))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir scene: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), body, 0o600); err != nil {
		t.Fatalf("write sample %q: %v", name, err)
	}
}

func previewGet(t *testing.T, mux *http.ServeMux, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func previewPost(t *testing.T, mux *http.ServeMux, jobID int64, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost,
		fmt.Sprintf("/api/sync/jobs/%d/preview/scene", jobID), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	return rec
}

// TestPreviewManifestFollowsTheCacheState pins the 200/202/409 contract and
// that Ensure is only asked for when there is nothing in the cache.
func TestPreviewManifestFollowsTheCacheState(t *testing.T) {
	f := newPreviewFixture(t)
	review := f.seed(t, store.SyncJobNeedsReview)
	manifest := &preview.Manifest{SchemaVersion: preview.SchemaVersion, JobID: review, Scene: 0}
	f.previewer.manifest = manifest

	f.previewer.state = preview.StateReady
	rec := previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=0", review))
	if rec.Code != http.StatusOK {
		t.Fatalf("ready preview = %d, body %s, want 200", rec.Code, rec.Body.String())
	}
	var got preview.Manifest
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if got.JobID != review || got.SchemaVersion != preview.SchemaVersion {
		t.Errorf("manifest = %+v, want the cached scene", got)
	}
	if len(f.previewer.ensureCalls) != 0 {
		t.Errorf("ready preview called Ensure %v", f.previewer.ensureCalls)
	}

	empty := f.seed(t, store.SyncJobNeedsReview)
	f.previewer.state = preview.StateNone
	f.previewer.manifest = nil
	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview", empty))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("none preview = %d, want 202", rec.Code)
	}
	if body := strings.TrimSpace(rec.Body.String()); body != `{"state":"generating"}` {
		t.Errorf("none preview body = %s, want the generating state", body)
	}
	if len(f.previewer.ensureCalls) != 1 || f.previewer.ensureCalls[0] != empty {
		t.Errorf("Ensure calls = %v, want [%d]", f.previewer.ensureCalls, empty)
	}

	generating := f.seed(t, store.SyncJobNeedsReview)
	f.previewer.state = preview.StateGenerating
	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview", generating))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("generating preview = %d, want 202", rec.Code)
	}
	if len(f.previewer.ensureCalls) != 1 {
		t.Errorf("generating preview queued another Ensure: %v", f.previewer.ensureCalls)
	}

	f.previewer.state = preview.StateFailed
	f.previewer.failure = "ffmpeg: encoder missing"
	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview", review))
	if rec.Code != http.StatusConflict {
		t.Fatalf("failed preview = %d, want 409", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "encoder missing") {
		t.Errorf("failed preview body = %s, want the recorded sentence", rec.Body.String())
	}

	queued := f.seed(t, store.SyncJobQueued)
	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview", queued))
	if rec.Code != http.StatusConflict {
		t.Errorf("preview of a queued job = %d, want 409", rec.Code)
	}

	rec = previewGet(t, f.mux, "/api/sync/jobs/999999/preview")
	if rec.Code != http.StatusNotFound {
		t.Errorf("preview of an unknown job = %d, want 404", rec.Code)
	}

	f.previewer.state = preview.StateReady
	f.previewer.manifest = nil
	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=3", review))
	if rec.Code != http.StatusNotFound {
		t.Errorf("preview of an ungenerated scene = %d, want 404", rec.Code)
	}
}

// TestPreviewSceneStateIsSceneAware pins the scene-aware read: while scene 1
// encodes, scene 0 still answers 200 and the queue row still reports ready; a
// queued-but-not-started scene answers 202; a failed scene answers 409 with its
// own sentence and leaves scene 0 servable.
func TestPreviewSceneStateIsSceneAware(t *testing.T) {
	f := newPreviewFixture(t)
	review := f.seed(t, store.SyncJobNeedsReview)
	f.previewer.sceneManifests = map[int]*preview.Manifest{
		0: {
			SchemaVersion: preview.SchemaVersion,
			JobID:         review,
			Scene:         0,
			Scenes:        []preview.Scene{{StartMS: 0}, {StartMS: 300_000}},
		},
	}
	f.previewer.state = preview.StateReady
	f.previewer.sceneStates = map[int]preview.PreviewState{
		0: preview.StateReady,
		1: preview.StateGenerating,
	}

	rec := previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=0", review))
	if rec.Code != http.StatusOK {
		t.Fatalf("scene 0 while scene 1 generates = %d, body %s, want 200", rec.Code, rec.Body.String())
	}
	var served preview.Manifest
	if err := json.Unmarshal(rec.Body.Bytes(), &served); err != nil || served.Scene != 0 {
		t.Errorf("served scene = %+v (%v), want scene 0", served, err)
	}
	if len(f.previewer.sceneCalls) != 0 {
		t.Errorf("a published scene queued another generation: %+v", f.previewer.sceneCalls)
	}

	payload := getQueue(t, f.mux)
	for _, item := range payload.Items {
		if item.ID == review && item.PreviewState != string(preview.StateReady) {
			t.Errorf("queue preview_state = %q, want job-level ready", item.PreviewState)
		}
	}

	// Queued but not started: still generating, and not requested again.
	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=1", review))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("queued scene 1 = %d, body %s, want 202", rec.Code, rec.Body.String())
	}
	if len(f.previewer.sceneCalls) != 0 {
		t.Errorf("a queued scene was requested again: %+v", f.previewer.sceneCalls)
	}

	// Absent: the route asks for the scene the bench has not requested yet.
	f.previewer.sceneStates[1] = preview.StateNone
	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=1", review))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("absent scene 1 = %d, want 202", rec.Code)
	}
	if len(f.previewer.sceneCalls) != 1 ||
		f.previewer.sceneCalls[0] != (sceneCall{jobID: review, scene: 1}) {
		t.Errorf("EnsureScene calls = %+v, want [{job %d scene 1}]", f.previewer.sceneCalls, review)
	}

	// Failed: its own sentence, with scene 0 still servable.
	f.previewer.sceneStates[1] = preview.StateFailed
	f.previewer.sceneFailures = map[int]string{1: "scene 1: encoder missing"}
	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=1", review))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "encoder missing") {
		t.Errorf("failed scene 1 = %d, body %s, want 409 with its sentence", rec.Code, rec.Body.String())
	}
	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=0", review))
	if rec.Code != http.StatusOK {
		t.Errorf("scene 0 after a scene-1 failure = %d, want 200", rec.Code)
	}
}

// TestPreviewSceneRouteGuards pins POST .../preview/scene: the index is bounded
// by the published scene list, the job must be in review, the answer is an
// asynchronous 202, and a refused request queues nothing.
func TestPreviewSceneRouteGuards(t *testing.T) {
	f := newPreviewFixture(t)
	review := f.seed(t, store.SyncJobNeedsReview)
	f.previewer.state = preview.StateReady
	f.previewer.manifest = &preview.Manifest{
		SchemaVersion: preview.SchemaVersion,
		JobID:         review,
		Scenes:        []preview.Scene{{StartMS: 0}, {StartMS: 300_000}},
	}

	rec := previewPost(t, f.mux, review, `{"index":1}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("scene request = %d, body %s, want 202", rec.Code, rec.Body.String())
	}
	var body struct {
		State string `json:"state"`
		Scene int    `json:"scene"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode scene response: %v", err)
	}
	if body.State != string(preview.StateGenerating) || body.Scene != 1 {
		t.Errorf("scene response = %+v, want generating scene 1", body)
	}
	if len(f.previewer.sceneCalls) != 1 ||
		f.previewer.sceneCalls[0] != (sceneCall{jobID: review, scene: 1}) {
		t.Errorf("EnsureScene calls = %+v, want [{job %d scene 1}]", f.previewer.sceneCalls, review)
	}

	rec = previewPost(t, f.mux, 999999, `{"index":0}`)
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown job scene = %d, want 404", rec.Code)
	}

	queued := f.seed(t, store.SyncJobQueued)
	rec = previewPost(t, f.mux, queued, `{"index":0}`)
	if rec.Code != http.StatusConflict {
		t.Errorf("scene of a queued job = %d, want 409", rec.Code)
	}

	rec = previewPost(t, f.mux, review, `{"index":2}`)
	if rec.Code != http.StatusNotFound {
		t.Errorf("scene outside the manifest = %d, want 404", rec.Code)
	}

	for _, bad := range []string{`{"index":-1}`, `{"index":"one"}`, `not json`, `{}`} {
		rec = previewPost(t, f.mux, review, bad)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %q = %d, want 400", bad, rec.Code)
		}
	}

	f.previewer.manifest = nil
	rec = previewPost(t, f.mux, review, `{"index":0}`)
	if rec.Code != http.StatusNotFound {
		t.Errorf("scene without a published manifest = %d, want 404", rec.Code)
	}

	if len(f.previewer.sceneCalls) != 1 {
		t.Errorf("refused requests queued generations: %+v", f.previewer.sceneCalls)
	}

	// The bench's scene read is the existing route; a generated preview-1.json
	// must reach it unchanged while scene 0's ranking names it.
	f.previewer.sceneManifests = map[int]*preview.Manifest{
		0: {
			SchemaVersion: preview.SchemaVersion,
			JobID:         review,
			Scene:         0,
			Scenes:        []preview.Scene{{StartMS: 0}, {StartMS: 300_000}},
		},
		1: {SchemaVersion: preview.SchemaVersion, JobID: review, Scene: 1},
	}
	got := previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=1", review))
	if got.Code != http.StatusOK {
		t.Fatalf("scene 1 preview = %d, body %s, want 200", got.Code, got.Body.String())
	}
	var manifest preview.Manifest
	if err := json.Unmarshal(got.Body.Bytes(), &manifest); err != nil {
		t.Fatalf("decode scene 1 manifest: %v", err)
	}
	if manifest.Scene != 1 {
		t.Errorf("served scene = %d, want 1", manifest.Scene)
	}
}

// TestPreviewStaleManifestRegeneratesOverHTTP pins #563 at the route: a cached
// manifest from an older schema is treated as missing, so scene 0 queues a
// generation and answers 202 until the v2 manifest is published, and the scene
// POST answers its existing 404 instead of a 500.
func TestPreviewStaleManifestRegeneratesOverHTTP(t *testing.T) {
	f := newPreviewFixture(t)
	jobID := f.seed(t, store.SyncJobNeedsReview)

	dir := t.TempDir()
	targetPath := filepath.Join(dir, "film.mkv")
	if err := os.WriteFile(targetPath, []byte("target"), 0o600); err != nil {
		t.Fatalf("write target: %v", err)
	}
	vaultDir := filepath.Join(dir, "vault")
	trackPath := filepath.Join(vaultDir, "movies/Test/target.pol.mka")
	if err := os.MkdirAll(filepath.Dir(trackPath), 0o700); err != nil {
		t.Fatalf("mkdir vault track: %v", err)
	}
	if err := os.WriteFile(trackPath, []byte("vault"), 0o600); err != nil {
		t.Fatalf("write vault track: %v", err)
	}
	raw, err := json.Marshal(settings.StoragePaths{VaultDir: vaultDir})
	if err != nil {
		t.Fatalf("marshal storage paths: %v", err)
	}

	silence := make([]byte, 2*preview.ActivitySampleRate)
	manager, err := preview.New(preview.Dependencies{
		CacheDir: f.cacheDir,
		Store: previewRouteStore{
			job: store.SyncJobRecord{
				ID:                   jobID,
				TargetTrackID:        7,
				TargetLibraryCacheID: 9,
				TargetVideoPath:      targetPath,
				Status:               store.SyncJobNeedsReview,
				CalculatedOffsetMS:   1234,
			},
			track: store.VaultTrackRecord{
				ID: 7, SetID: 3, FilePath: "movies/Test/target.pol.mka",
				LangISO2: "pl", LangISO3: "pol",
			},
			set: store.VaultSetRecord{ID: 3, State: store.VaultSetActive},
			lib: store.LibraryCacheJobTarget{
				ID: 9, TargetFilePath: targetPath, OriginalLanguageISO2: "en",
			},
		},
		Settings: previewRouteSettings{raw: raw},
		Probe: func(context.Context, string) (probe.MediaInfo, error) {
			return probe.MediaInfo{
				Duration: 60 * time.Second,
				Tracks: []probe.AudioTrack{
					{Index: 1, Language: "pol", LanguageISO1: "pl", LanguageISO2B: "pol"},
				},
			}, nil
		},
		Run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if len(args) == 0 {
				return nil, fmt.Errorf("ffmpeg called without an output path")
			}
			if err := os.WriteFile(args[len(args)-1], []byte("dummy"), 0o600); err != nil {
				return nil, err
			}
			return nil, nil
		},
		Stream: func(context.Context, string, ...string) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(silence)), nil
		},
	})
	if err != nil {
		t.Fatalf("preview.New: %v", err)
	}
	f.svc.previewer = manager
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		manager.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	jobDir := filepath.Join(f.cacheDir, strconv.FormatInt(jobID, 10))
	if err := os.MkdirAll(jobDir, 0o700); err != nil {
		t.Fatalf("mkdir job cache: %v", err)
	}
	stale := fmt.Sprintf(`{"schema_version":1,"job_id":%d,"scene":0}`, jobID)
	if err := os.WriteFile(filepath.Join(jobDir, "preview-0.json"), []byte(stale), 0o600); err != nil {
		t.Fatalf("write stale manifest: %v", err)
	}

	rec := previewPost(t, f.mux, jobID, `{"index":0}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("scene POST with a stale manifest = %d, body %s, want 404", rec.Code, rec.Body.String())
	}

	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=0", jobID))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("stale preview = %d, body %s, want 202", rec.Code, rec.Body.String())
	}
	if body := strings.TrimSpace(rec.Body.String()); body != `{"state":"generating"}` {
		t.Errorf("stale preview body = %s, want the generating state", body)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=0", jobID))
		if rec.Code == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("stale preview never regenerated: last = %d, body %s", rec.Code, rec.Body.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	var mf preview.Manifest
	if err := json.Unmarshal(rec.Body.Bytes(), &mf); err != nil {
		t.Fatalf("decode regenerated manifest: %v", err)
	}
	if mf.SchemaVersion != preview.SchemaVersion || mf.JobID != jobID {
		t.Errorf("regenerated manifest = schema %d job %d, want schema %d job %d",
			mf.SchemaVersion, mf.JobID, preview.SchemaVersion, jobID)
	}
}

// previewRouteStore is the read-only slice a real Manager needs for one job.
type previewRouteStore struct {
	job   store.SyncJobRecord
	track store.VaultTrackRecord
	set   store.VaultSetRecord
	lib   store.LibraryCacheJobTarget
}

func (s previewRouteStore) SyncJobByID(_ context.Context, id int64) (store.SyncJobRecord, bool, error) {
	if id != s.job.ID {
		return store.SyncJobRecord{}, false, nil
	}
	return s.job, true, nil
}

func (s previewRouteStore) VaultTrackByID(_ context.Context, id int64) (store.VaultTrackRecord, bool, error) {
	if id != s.track.ID {
		return store.VaultTrackRecord{}, false, nil
	}
	return s.track, true, nil
}

func (s previewRouteStore) VaultSetByID(_ context.Context, id int64) (store.VaultSetRecord, bool, error) {
	if id != s.set.ID {
		return store.VaultSetRecord{}, false, nil
	}
	return s.set, true, nil
}

func (s previewRouteStore) SiblingVaultTracks(context.Context, int64, int64) ([]store.VaultTrackRecord, error) {
	return nil, nil
}

func (s previewRouteStore) LibraryCacheJobTargetByID(_ context.Context, id int64) (store.LibraryCacheJobTarget, bool, error) {
	if id != s.lib.ID {
		return store.LibraryCacheJobTarget{}, false, nil
	}
	return s.lib, true, nil
}

// previewRouteSettings serves the one storage setting the Manager reads.
type previewRouteSettings struct {
	raw json.RawMessage
}

func (s previewRouteSettings) Get(_ context.Context, key string) (json.RawMessage, bool, error) {
	if key != settings.KeyStoragePaths {
		return nil, false, nil
	}
	return s.raw, true, nil
}

// TestPreviewMediaServesByteRanges pins http.ServeContent's contract: 206 with
// Content-Range and the exact bytes, the right MIME, no caching, and 416 on an
// unsatisfiable range.
func TestPreviewMediaServesByteRanges(t *testing.T) {
	f := newPreviewFixture(t)
	jobID := f.seed(t, store.SyncJobNeedsReview)
	body := make([]byte, 1000)
	for i := range body {
		body[i] = byte(i)
	}
	f.writeSample(t, jobID, 0, "video.mp4", body)
	f.writeSample(t, jobID, 0, "target-2.m4a", body)
	f.previewer.state = preview.StateReady

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/sync/jobs/%d/preview/0/video.mp4", jobID), nil)
	req.Header.Set("Range", "bytes=10-19")
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("ranged media = %d, want 206", rec.Code)
	}
	if got := rec.Header().Get("Content-Range"); got != "bytes 10-19/1000" {
		t.Errorf("Content-Range = %q, want bytes 10-19/1000", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "video/mp4" {
		t.Errorf("Content-Type = %q, want video/mp4", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("Cache-Control = %q, want private, no-store", got)
	}
	if want := body[10:20]; string(rec.Body.Bytes()) != string(want) {
		t.Errorf("ranged body = %v, want %v", rec.Body.Bytes(), want)
	}

	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview/0/target-2.m4a", jobID))
	if rec.Code != http.StatusOK {
		t.Fatalf("audio media = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "audio/mp4" {
		t.Errorf("audio Content-Type = %q, want audio/mp4", got)
	}

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/sync/jobs/%d/preview/0/video.mp4", jobID), nil)
	req.Header.Set("Range", "bytes=1000-2000")
	rec = httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("out-of-range request = %d, want 416", rec.Code)
	}
}

// TestPreviewMediaRefusesPathsOutsideTheScene calls the handler with path
// values a router would decode, so traversal is not laundered by path cleaning.
func TestPreviewMediaRefusesPathsOutsideTheScene(t *testing.T) {
	f := newPreviewFixture(t)
	jobID := f.seed(t, store.SyncJobNeedsReview)
	f.writeSample(t, jobID, 0, "video.mp4", []byte("video"))
	// A sibling at the cache root would be reachable if the scene dir were
	// not the confinement boundary.
	if err := os.WriteFile(filepath.Join(f.cacheDir, "secret.mp4"), []byte("secret"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	f.previewer.state = preview.StateReady

	cases := []struct {
		label string
		scene string
		file  string
	}{
		{"parent traversal", "0", "../secret.mp4"},
		{"nested traversal", "0", "scene1/video.mp4"},
		{"absolute", "0", "/etc/passwd"},
		{"unknown name", "0", "target-0.txt"},
		{"unknown scene", "1", "video.mp4"},
		{"negative scene", "-1", "video.mp4"},
		{"non-numeric scene", "x", "video.mp4"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/api/sync/jobs/preview", nil)
		req.SetPathValue("id", strconv.FormatInt(jobID, 10))
		req.SetPathValue("scene", tc.scene)
		req.SetPathValue("file", tc.file)
		rec := httptest.NewRecorder()
		f.svc.handlePreviewMedia(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: media = %d, body %s, want 404", tc.label, rec.Code, rec.Body.String())
		}
	}

	queued := f.seed(t, store.SyncJobQueued)
	req := httptest.NewRequest(http.MethodGet, "/api/sync/jobs/preview", nil)
	req.SetPathValue("id", strconv.FormatInt(queued, 10))
	req.SetPathValue("scene", "0")
	req.SetPathValue("file", "video.mp4")
	rec := httptest.NewRecorder()
	f.svc.handlePreviewMedia(rec, req)
	if rec.Code != http.StatusConflict {
		t.Errorf("media of a queued job = %d, want 409", rec.Code)
	}
}

// TestPreviewRoutesNeedAPreviewer is the un-wired composition root: both
// routes answer 503 rather than dereferencing a nil manager.
func TestPreviewRoutesNeedAPreviewer(t *testing.T) {
	f := newFixture(t)
	for _, path := range []string{
		"/api/sync/jobs/1/preview",
		"/api/sync/jobs/1/preview/0/video.mp4",
	} {
		rec := previewGet(t, f.mux, path)
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("GET %s without a previewer = %d, want 503", path, rec.Code)
		}
	}
	if rec := previewPost(t, f.mux, 1, `{"index":0}`); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("scene POST without a previewer = %d, want 503", rec.Code)
	}
}

// TestQueueCarriesPreviewStateForReviewRows pins the poll field: only a review
// row reports a cache state, and an un-wired manager reports "none".
func TestQueueCarriesPreviewStateForReviewRows(t *testing.T) {
	f := newPreviewFixture(t)
	review := f.seed(t, store.SyncJobNeedsReview)
	queued := f.seed(t, store.SyncJobQueued)
	f.previewer.state = preview.StateReady

	payload := getQueue(t, f.mux)
	byID := map[int64]string{}
	for _, item := range payload.Items {
		byID[item.ID] = item.PreviewState
	}
	if got := byID[review]; got != string(preview.StateReady) {
		t.Errorf("review preview_state = %q, want ready", got)
	}
	if got := byID[queued]; got != "" {
		t.Errorf("queued preview_state = %q, want empty", got)
	}

	unwired := newQueueFixture(t)
	reviewOnly := unwired.seed(t, store.SyncJobNeedsReview)
	payload = getQueue(t, unwired.mux)
	for _, item := range payload.Items {
		if item.ID == reviewOnly && item.PreviewState != string(preview.StateNone) {
			t.Errorf("preview_state without a previewer = %q, want none", item.PreviewState)
		}
	}
}

// TestPreviewRejectsCrossSite pins #489 at the route: the same-origin gate runs
// before auth and before the previewer, so a cross-site browser caller gets 403
// without queuing an encode. Same-origin and no-header callers keep the old
// 202 + Ensure behaviour.
func TestPreviewRejectsCrossSite(t *testing.T) {
	f := newPreviewFixture(t)
	review := f.seed(t, store.SyncJobNeedsReview)
	path := fmt.Sprintf("/api/sync/jobs/%d/preview", review)

	cases := []struct {
		name    string
		headers map[string]string
		status  int
		ensure  int
	}{
		{"cross-site", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden, 0},
		{"same-site", map[string]string{"Sec-Fetch-Site": "same-site"}, http.StatusForbidden, 0},
		{"foreign origin", map[string]string{"Origin": "https://evil.test"}, http.StatusForbidden, 0},
		{"same-origin", map[string]string{"Sec-Fetch-Site": "same-origin"}, http.StatusAccepted, 1},
		{"absent", nil, http.StatusAccepted, 1},
		{"bearer", map[string]string{"Authorization": "Bearer token", "Sec-Fetch-Site": "cross-site"}, http.StatusAccepted, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f.previewer.ensureCalls = nil
			req := httptest.NewRequest(http.MethodGet, path, nil)
			for key, value := range tc.headers {
				req.Header.Set(key, value)
			}
			rec := httptest.NewRecorder()
			f.mux.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, body %s, want %d", rec.Code, rec.Body.String(), tc.status)
			}
			if len(f.previewer.ensureCalls) != tc.ensure {
				t.Fatalf("Ensure calls = %v, want %d", f.previewer.ensureCalls, tc.ensure)
			}
			if tc.status == http.StatusForbidden &&
				rec.Body.String() != "{\"error\":\"cross-origin request blocked\"}" {
				t.Errorf("403 body = %q", rec.Body.String())
			}
		})
	}
}

// TestPreviewGeneratingCarriesFreshProgress pins the 202 response shape: a
// live generation attaches its Snapshot for that scene, and clearing it omits
// progress so the bench falls back to its spinner.
func TestPreviewGeneratingCarriesFreshProgress(t *testing.T) {
	f := newPreviewFixture(t)
	review := f.seed(t, store.SyncJobNeedsReview)
	f.previewer.state = preview.StateGenerating

	handle := progress.Default().Begin(progress.KindPreview, review, 0)
	defer progress.Default().Clear(progress.KindPreview, review, 0)
	handle.Phase("preview", "Encoding preview video")

	rec := previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=0", review))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("generating preview with progress = %d, body %s, want 202", rec.Code, rec.Body.String())
	}
	var body struct {
		State    string             `json:"state"`
		Progress *progress.Snapshot `json:"progress"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode generating response: %v", err)
	}
	if body.State != string(preview.StateGenerating) {
		t.Errorf("state = %q, want generating", body.State)
	}
	if body.Progress == nil {
		t.Fatalf("progress omitted from fresh generating response: %s", rec.Body.String())
	}
	if body.Progress.Phase != "preview" || body.Progress.Label != "Encoding preview video" {
		t.Errorf("progress = %+v, want preview/Encoding preview video", body.Progress)
	}

	progress.Default().Clear(progress.KindPreview, review, 0)
	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=0", review))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("cleared generating preview = %d, want 202", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"state":"generating"}` {
		t.Errorf("cleared preview body = %s, want the bare generating state", got)
	}
}

// TestPreviewSceneRoutesCarryProgressForTheirScene pins the scene-scoped
// reader on GET ?scene=N and POST .../preview/scene: only the matching scene's
// fresh progress is attached, ready manifests are unchanged, and clearing the
// entry returns the bare generating body.
func TestPreviewSceneRoutesCarryProgressForTheirScene(t *testing.T) {
	f := newPreviewFixture(t)
	review := f.seed(t, store.SyncJobNeedsReview)
	f.previewer.sceneManifests = map[int]*preview.Manifest{
		0: {
			SchemaVersion: preview.SchemaVersion,
			JobID:         review,
			Scene:         0,
			Scenes:        []preview.Scene{{StartMS: 0}, {StartMS: 300_000}},
		},
	}
	f.previewer.state = preview.StateReady
	f.previewer.sceneStates = map[int]preview.PreviewState{1: preview.StateGenerating}

	// A scene-0 entry must not leak into the scene-1 generating response.
	h0 := progress.Default().Begin(progress.KindPreview, review, 0)
	h0.Phase("preview", "Preparing sample")
	rec := previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=1", review))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("scene 1 generating = %d, body %s, want 202", rec.Code, rec.Body.String())
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"state":"generating"}` {
		t.Errorf("scene 1 body with only scene 0 progress = %s, want bare generating", got)
	}
	progress.Default().Clear(progress.KindPreview, review, 0)

	h1 := progress.Default().Begin(progress.KindPreview, review, 1)
	defer progress.Default().Clear(progress.KindPreview, review, 1)
	h1.Phase("preview", "Encoding preview audio")

	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=1", review))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("scene 1 generating with progress = %d, want 202", rec.Code)
	}
	var got struct {
		State    string             `json:"state"`
		Progress *progress.Snapshot `json:"progress"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode scene 1 response: %v", err)
	}
	if got.Progress == nil || got.Progress.Phase != "preview" || got.Progress.Label != "Encoding preview audio" {
		t.Errorf("scene 1 progress = %+v, want preview/Encoding preview audio", got.Progress)
	}

	// Ready manifest responses stay unchanged and carry no progress key.
	ready := previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=0", review))
	if ready.Code != http.StatusOK {
		t.Fatalf("ready scene 0 = %d, want 200", ready.Code)
	}
	var readyMap map[string]any
	if err := json.Unmarshal(ready.Body.Bytes(), &readyMap); err != nil {
		t.Fatalf("decode ready manifest: %v", err)
	}
	if _, ok := readyMap["progress"]; ok {
		t.Error("ready manifest response gained a progress key")
	}

	post := previewPost(t, f.mux, review, `{"index":1}`)
	if post.Code != http.StatusAccepted {
		t.Fatalf("scene POST = %d, body %s, want 202", post.Code, post.Body.String())
	}
	var postBody struct {
		State    string             `json:"state"`
		Scene    int                `json:"scene"`
		Progress *progress.Snapshot `json:"progress"`
	}
	if err := json.Unmarshal(post.Body.Bytes(), &postBody); err != nil {
		t.Fatalf("decode scene POST response: %v", err)
	}
	if postBody.State != string(preview.StateGenerating) || postBody.Scene != 1 {
		t.Errorf("scene POST = %+v, want generating scene 1", postBody)
	}
	if postBody.Progress == nil || postBody.Progress.Label != "Encoding preview audio" {
		t.Errorf("scene POST progress = %+v, want scene 1 progress", postBody.Progress)
	}

	progress.Default().Clear(progress.KindPreview, review, 1)
	rec = previewGet(t, f.mux, fmt.Sprintf("/api/sync/jobs/%d/preview?scene=1", review))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("cleared scene 1 generating = %d, want 202", rec.Code)
	}
	if body := strings.TrimSpace(rec.Body.String()); body != `{"state":"generating"}` {
		t.Errorf("cleared scene 1 body = %s, want bare generating", body)
	}
	post = previewPost(t, f.mux, review, `{"index":1}`)
	if post.Code != http.StatusAccepted {
		t.Fatalf("cleared scene POST = %d, want 202", post.Code)
	}
	var clearedPost struct {
		State    string             `json:"state"`
		Scene    int                `json:"scene"`
		Progress *progress.Snapshot `json:"progress"`
	}
	if err := json.Unmarshal(post.Body.Bytes(), &clearedPost); err != nil {
		t.Fatalf("decode cleared scene POST: %v", err)
	}
	if clearedPost.State != string(preview.StateGenerating) || clearedPost.Scene != 1 {
		t.Errorf("cleared scene POST = %+v, want generating scene 1", clearedPost)
	}
	if clearedPost.Progress != nil {
		t.Errorf("cleared scene POST progress = %+v, want omitted", clearedPost.Progress)
	}
}
