package libraryimport

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// postBulk marshals an envelope and posts it to one bulk route.
func (h *harness) postBulk(t *testing.T, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal bulk body: %v", err)
	}
	return h.postJSON(t, path, string(raw))
}

func decodeBulkResponse(t *testing.T, rec *httptest.ResponseRecorder) bulkResponse {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk route = %d: %s", rec.Code, rec.Body.String())
	}
	var body bulkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode bulk response: %v (%s)", err, rec.Body.String())
	}
	return body
}

// sourcePath reads the row's source path, so a test can give one source a
// different probe than the rest.
func (h *harness) sourcePath(t *testing.T, id int64) string {
	t.Helper()
	var path string
	if err := h.db.QueryRow(`SELECT source_file_path FROM import_queue WHERE id = ?`, id).Scan(&path); err != nil {
		t.Fatalf("read source path of queue row %d: %v", id, err)
	}
	return path
}

// TestBulkApproveAppliesValidRowsAndReportsTheGuardMessage is P2's approve
// matrix: one ready row becomes extracting, and each refused row reads the exact
// sentence the single-row route answers, without aborting the rest.
func TestBulkApproveAppliesValidRowsAndReportsTheGuardMessage(t *testing.T) {
	h := newHarness(t)
	valid := h.seedCandidate(t, "Valid [ArcA310].mkv", "eligible", `["en"]`)
	untagged := h.seedCandidate(t, "Untagged [ArcA310].mkv", "eligible", `["en"]`)
	multi := h.seedCandidate(t, "Multi [ArcA310].mkv", "eligible", `["en"]`)
	extracting := h.seedCandidate(t, "Extracting [ArcA310].mkv", "eligible", `["en"]`)
	h.seedMultiEpisodeIdentity(t, multi)
	if _, err := h.db.Exec(
		`UPDATE import_queue SET status = 'extracting' WHERE id = ?`, extracting); err != nil {
		t.Fatalf("seed extracting row: %v", err)
	}
	// The untagged row's source is the only file that probes without a language
	// tag; its target still probes with audio.
	untaggedSource := h.sourcePath(t, untagged)
	h.setProbeJSONForPath(func(path string) string {
		if path == untaggedSource {
			return undProbeJSON
		}
		return harnessProbeJSON
	})

	rec := h.postBulk(t, "/api/library-import/bulk/approve", bulkApproveRequest{
		Rows: []bulkApproveRow{
			{ID: valid, Tracks: []approveTrack{{StreamIndex: 1, LangISO2: "pl"}}},
			{ID: untagged, Tracks: []approveTrack{{StreamIndex: 1}}},
			{ID: multi, Tracks: []approveTrack{{StreamIndex: 1, LangISO2: "pl"}}},
			{ID: extracting, Tracks: []approveTrack{{StreamIndex: 1, LangISO2: "pl"}}},
		},
	})
	body := decodeBulkResponse(t, rec)
	if len(body.Results) != 4 {
		t.Fatalf("results = %+v, want one per row", body.Results)
	}
	want := []bulkResult{
		{ID: valid, Outcome: bulkApplied, Status: "extracting"},
		{ID: untagged, Outcome: bulkSkipped, Status: "pending_approval",
			Reason: "source track 1 has no language tag; choose one"},
		{ID: multi, Outcome: bulkSkipped, Status: "pending_approval",
			Reason: multiEpisodeRefusal([]int{1}, []int{1, 2})},
		{ID: extracting, Outcome: bulkSkipped, Status: "extracting",
			Reason: "queue item is no longer pending approval"},
	}
	for i := range want {
		if body.Results[i] != want[i] {
			t.Errorf("result %d = %+v, want %+v", i, body.Results[i], want[i])
		}
	}
	if got := h.queueStatus(t, valid); got != "extracting" {
		t.Errorf("valid row status = %q, want extracting", got)
	}
	for _, id := range []int64{untagged, multi} {
		if got := h.queueStatus(t, id); got != "pending_approval" {
			t.Errorf("refused row %d status = %q, want pending_approval", id, got)
		}
	}
	if got := h.queueStatus(t, extracting); got != "extracting" {
		t.Errorf("already-extracting row status = %q, want extracting", got)
	}
}

// TestBulkApproveManualRowsRequireConfirm pins the P4 bulk confirm flag: a mixed
// envelope without confirm applies the automatic row and skips the manual row
// with code confirm_required and the exact sentence, writing nothing for it;
// confirm:true applies both; an all-automatic envelope is unchanged.
func TestBulkApproveManualRowsRequireConfirm(t *testing.T) {
	const wantSentence = "confirm must be true: approving a manually assigned row requires an explicit operator confirmation"
	seedPair := func(t *testing.T) (h *harness, auto, manual int64) {
		t.Helper()
		h = newHarness(t)
		auto = h.seedCandidate(t, "Auto [ArcA310].mkv", "eligible", `["en"]`)
		manual = h.seedCandidate(t, "Manual [ArcA310].mkv", "eligible", `["en"]`)
		if _, err := h.db.Exec(
			`UPDATE import_queue SET parse_confidence = 'exact' WHERE id = ?`, auto); err != nil {
			t.Fatalf("seed automatic assignment: %v", err)
		}
		if _, err := h.db.Exec(
			`UPDATE import_queue SET parse_confidence = 'manual' WHERE id = ?`, manual); err != nil {
			t.Fatalf("seed manual assignment: %v", err)
		}
		return h, auto, manual
	}
	tracks := []approveTrack{{StreamIndex: 1, LangISO2: "pl"}}

	t.Run("mixed without confirm skips only the manual row", func(t *testing.T) {
		h, auto, manual := seedPair(t)
		body := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/approve",
			bulkApproveRequest{Rows: []bulkApproveRow{
				{ID: auto, Tracks: tracks},
				{ID: manual, Tracks: tracks},
			}}))
		want := []bulkResult{
			{ID: auto, Outcome: bulkApplied, Status: "extracting"},
			{ID: manual, Outcome: bulkSkipped, Status: "pending_approval",
				Code: "confirm_required", Reason: wantSentence},
		}
		if len(body.Results) != len(want) {
			t.Fatalf("results = %+v, want one per row", body.Results)
		}
		for i := range want {
			if body.Results[i] != want[i] {
				t.Errorf("result %d = %+v, want %+v", i, body.Results[i], want[i])
			}
		}
		if got := h.queueStatus(t, auto); got != "extracting" {
			t.Errorf("automatic row status = %q, want extracting", got)
		}
		if got := h.queueStatus(t, manual); got != "pending_approval" {
			t.Errorf("manual row status = %q, want pending_approval", got)
		}
		var selected string
		if err := h.db.QueryRow(
			`SELECT COALESCE(selected_exports_json, '') FROM import_queue WHERE id = ?`,
			manual).Scan(&selected); err != nil {
			t.Fatalf("read manual row: %v", err)
		}
		if selected != "[]" {
			t.Errorf("manual selected_exports_json = %q, want no write (schema default [])", selected)
		}
	})

	t.Run("mixed with confirm applies both", func(t *testing.T) {
		h, auto, manual := seedPair(t)
		body := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/approve",
			bulkApproveRequest{
				Confirm: true,
				Rows: []bulkApproveRow{
					{ID: auto, Tracks: tracks},
					{ID: manual, Tracks: tracks},
				},
			}))
		for i, result := range body.Results {
			if result.Outcome != bulkApplied || result.Status != "extracting" {
				t.Errorf("result %d = %+v, want applied extracting", i, result)
			}
		}
		for _, id := range []int64{auto, manual} {
			if got := h.queueStatus(t, id); got != "extracting" {
				t.Errorf("row %d status = %q, want extracting", id, got)
			}
		}
	})

	t.Run("all automatic without confirm is unchanged", func(t *testing.T) {
		h, auto, manual := seedPair(t)
		if _, err := h.db.Exec(
			`UPDATE import_queue SET parse_confidence = 'exact' WHERE id = ?`, manual); err != nil {
			t.Fatalf("make second row automatic: %v", err)
		}
		body := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/approve",
			bulkApproveRequest{Rows: []bulkApproveRow{
				{ID: auto, Tracks: tracks},
				{ID: manual, Tracks: tracks},
			}}))
		for i, result := range body.Results {
			if result.Outcome != bulkApplied || result.Status != "extracting" {
				t.Errorf("result %d = %+v, want applied extracting", i, result)
			}
		}
	})

	seedOverrideOnlyPair := func(t *testing.T) (h *harness, auto, overrideOnly int64) {
		t.Helper()
		h = newHarness(t)
		auto = h.seedCandidate(t, "Auto [ArcA310].mkv", "eligible", `["en"]`)
		overrideOnly = h.seedCandidate(t, "Override [ArcA310].mkv", "eligible", `["en"]`)
		if _, err := h.db.Exec(
			`UPDATE import_queue SET parse_confidence = 'exact' WHERE id = ?`, auto); err != nil {
			t.Fatalf("seed automatic assignment: %v", err)
		}
		if _, err := h.db.Exec(
			`UPDATE import_queue SET parse_confidence = 'exact', override_series_id = 264 WHERE id = ?`,
			overrideOnly); err != nil {
			t.Fatalf("seed override-only assignment: %v", err)
		}
		return h, auto, overrideOnly
	}

	t.Run("override-only mixed without confirm skips only the override row", func(t *testing.T) {
		h, auto, overrideOnly := seedOverrideOnlyPair(t)
		body := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/approve",
			bulkApproveRequest{Rows: []bulkApproveRow{
				{ID: auto, Tracks: tracks},
				{ID: overrideOnly, Tracks: tracks},
			}}))
		want := []bulkResult{
			{ID: auto, Outcome: bulkApplied, Status: "extracting"},
			{ID: overrideOnly, Outcome: bulkSkipped, Status: "pending_approval",
				Code: "confirm_required", Reason: wantSentence},
		}
		if len(body.Results) != len(want) {
			t.Fatalf("results = %+v, want one per row", body.Results)
		}
		for i := range want {
			if body.Results[i] != want[i] {
				t.Errorf("result %d = %+v, want %+v", i, body.Results[i], want[i])
			}
		}
		if got := h.queueStatus(t, auto); got != "extracting" {
			t.Errorf("automatic row status = %q, want extracting", got)
		}
		if got := h.queueStatus(t, overrideOnly); got != "pending_approval" {
			t.Errorf("override row status = %q, want pending_approval", got)
		}
		var selected string
		if err := h.db.QueryRow(
			`SELECT COALESCE(selected_exports_json, '') FROM import_queue WHERE id = ?`,
			overrideOnly).Scan(&selected); err != nil {
			t.Fatalf("read override row: %v", err)
		}
		if selected != "[]" {
			t.Errorf("override selected_exports_json = %q, want no write (schema default [])", selected)
		}
	})

	t.Run("override-only mixed with confirm applies both", func(t *testing.T) {
		h, auto, overrideOnly := seedOverrideOnlyPair(t)
		body := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/approve",
			bulkApproveRequest{
				Confirm: true,
				Rows: []bulkApproveRow{
					{ID: auto, Tracks: tracks},
					{ID: overrideOnly, Tracks: tracks},
				},
			}))
		for i, result := range body.Results {
			if result.Outcome != bulkApplied || result.Status != "extracting" {
				t.Errorf("result %d = %+v, want applied extracting", i, result)
			}
		}
		for _, id := range []int64{auto, overrideOnly} {
			if got := h.queueStatus(t, id); got != "extracting" {
				t.Errorf("row %d status = %q, want extracting", id, got)
			}
		}
	})
}

// TestBulkApproveDeduplicatesIDs pins that a repeated id is one result and one
// write, not a row error.
func TestBulkApproveDeduplicatesIDs(t *testing.T) {
	h := newHarness(t)
	id := h.seedCandidate(t, "Duplicate [ArcA310].mkv", "eligible", `["en"]`)
	row := bulkApproveRow{ID: id, Tracks: []approveTrack{{StreamIndex: 1, LangISO2: "pl"}}}

	body := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/approve", bulkApproveRequest{
		Rows: []bulkApproveRow{row, row},
	}))
	if len(body.Results) != 1 {
		t.Fatalf("results = %+v, want one result per unique id", body.Results)
	}
	if body.Results[0].Outcome != bulkApplied {
		t.Errorf("outcome = %q, want applied", body.Results[0].Outcome)
	}
	if got := h.queueStatus(t, id); got != "extracting" {
		t.Errorf("status = %q, want extracting", got)
	}
}

// TestBulkApproveDoesNotAbortOnUnknownRow pins that an unknown id is a per-row
// skip and the rest of the selection still applies.
func TestBulkApproveDoesNotAbortOnUnknownRow(t *testing.T) {
	h := newHarness(t)
	first := h.seedCandidate(t, "First [ArcA310].mkv", "eligible", `["en"]`)
	second := h.seedCandidate(t, "Second [ArcA310].mkv", "eligible", `["en"]`)

	body := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/approve", bulkApproveRequest{
		Rows: []bulkApproveRow{
			{ID: 4242, Tracks: []approveTrack{{StreamIndex: 1, LangISO2: "pl"}}},
			{ID: first, Tracks: []approveTrack{{StreamIndex: 1, LangISO2: "pl"}}},
			{ID: second, Tracks: []approveTrack{{StreamIndex: 1, LangISO2: "pl"}}},
		},
	}))
	if len(body.Results) != 3 {
		t.Fatalf("results = %+v, want three", body.Results)
	}
	if got := body.Results[0]; got.Outcome != bulkSkipped || got.Reason != "queue item not found" {
		t.Errorf("unknown row = %+v, want skipped queue item not found", got)
	}
	for _, result := range body.Results[1:] {
		if result.Outcome != bulkApplied {
			t.Errorf("row %d = %+v, want applied", result.ID, result)
		}
	}
}

// TestBulkQueueEnvelopeErrors pins the envelope refusals: a bad body, an empty
// set and a non-positive id are 400s with the routes' sentences, and none of
// them runs a row.
func TestBulkQueueEnvelopeErrors(t *testing.T) {
	h := newHarness(t)
	rowID := h.insertCandidate(t, "/watch/envelope.mkv", "pending_approval", 1)
	before := readQueueRowSnapshot(t, h.db, rowID)
	idJSON := itoa(rowID)

	cases := []struct {
		name string
		path string
		body string
		want string
	}{
		{"empty approve rows", "/api/library-import/bulk/approve", `{"rows":[]}`, "select at least one queue item"},
		{"empty reject ids", "/api/library-import/bulk/reject", `{"ids":[]}`, "select at least one queue item"},
		{"empty requeue ids", "/api/library-import/bulk/requeue", `{}`, "select at least one queue item"},
		{"non-positive id", "/api/library-import/bulk/dismiss", `{"ids":[0]}`, "invalid queue id"},
		{"malformed body", "/api/library-import/bulk/reject", `{`, "invalid request body"},
	}

	// Every bulk route must reject a valid decodable prefix followed by
	// trailing garbage or a second JSON value, before any row write.
	validBodies := []struct {
		name string
		path string
		body string
	}{
		{"approve", "/api/library-import/bulk/approve",
			`{"rows":[{"id":` + idJSON + `,"tracks":[{"stream_index":1,"lang_iso2":"pl"}]}]}`},
		{"reject", "/api/library-import/bulk/reject", `{"ids":[` + idJSON + `]}`},
		{"requeue", "/api/library-import/bulk/requeue", `{"ids":[` + idJSON + `]}`},
		{"dismiss", "/api/library-import/bulk/dismiss", `{"ids":[` + idJSON + `]}`},
		{"clear-overrides", "/api/library-import/bulk/clear-overrides", `{"ids":[` + idJSON + `]}`},
		{"language preview", "/api/library-import/bulk/language/preview",
			`{"ids":[` + idJSON + `],"stream_index":1,"language":"pl"}`},
		{"language apply", "/api/library-import/bulk/language/apply",
			`{"plan_id":"bl-missing","plan_hash":"sha256:deadbeef","confirm":true}`},
	}
	trailers := []struct {
		name   string
		suffix string
	}{
		{"trailing garbage", " garbage"},
		{"second JSON object", ` {"ids":[1]}`},
		{"second JSON array", ` [1]`},
	}
	for _, route := range validBodies {
		for _, trailer := range trailers {
			cases = append(cases, struct {
				name string
				path string
				body string
				want string
			}{
				name: route.name + " " + trailer.name,
				path: route.path,
				body: route.body + trailer.suffix,
				want: "invalid request body",
			})
		}
	}
	cases = append(cases, struct {
		name string
		path string
		body string
		want string
	}{
		name: "approve force override trailing garbage",
		path: "/api/library-import/bulk/approve",
		body: `{"rows":[{"id":` + idJSON + `,"tracks":[{"stream_index":1,"lang_iso2":"pl"}]}],` +
			`"force_ignore_tag_filter":true} garbage`,
		want: "invalid request body",
	})

	for _, tc := range cases {
		rec := h.postJSON(t, tc.path, tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", tc.name, rec.Code)
			continue
		}
		var payload map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("%s: decode error body: %v", tc.name, err)
		}
		if payload["error"] != tc.want {
			t.Errorf("%s error = %q, want %q", tc.name, payload["error"], tc.want)
		}
	}
	if after := readQueueRowSnapshot(t, h.db, rowID); after != before {
		t.Errorf("envelope error wrote the row: before %+v after %+v", before, after)
	}
}

// TestBulkLanguageApplyTrailingGarbageKeepsPlan proves the strict decoder runs
// before plan lookup: trailing bytes must not consume or drop a cached plan.
func TestBulkLanguageApplyTrailingGarbageKeepsPlan(t *testing.T) {
	h := newHarness(t)
	id := h.seedCandidate(t, "Plan.mkv", "eligible", `["en"]`)
	h.setProbeJSON(undProbeJSON)

	preview := decodeBulkLanguagePreview(t, h.postBulk(t, "/api/library-import/bulk/language/preview",
		bulkLanguagePreviewRequest{IDs: []int64{id}, StreamIndex: 1, Language: "pl"}))
	if preview.Apply != 1 || preview.PlanID == "" || preview.PlanHash == "" {
		t.Fatalf("preview = %+v, want one applicable row and a cached plan", preview)
	}

	rec := h.postJSON(t, "/api/library-import/bulk/language/apply",
		fmt.Sprintf(`{"plan_id":%q,"plan_hash":%q,"confirm":true} garbage`,
			preview.PlanID, preview.PlanHash))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid request body") {
		t.Fatalf("apply with trailing garbage = %d %s, want 400 invalid request body",
			rec.Code, rec.Body.String())
	}
	if got := h.languageAssignments(t, id); len(got) != 0 {
		t.Errorf("apply with trailing garbage wrote assignments %v", got)
	}

	body := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/language/apply",
		bulkLanguageApplyRequest{PlanID: preview.PlanID, PlanHash: preview.PlanHash, Confirm: true}))
	if len(body.Results) != 1 || body.Results[0].Outcome != bulkApplied {
		t.Fatalf("clean apply after rejected trailing garbage = %+v, want the cached plan applied", body.Results)
	}
	if got := h.languageAssignments(t, id); got[1] != "pl" {
		t.Errorf("assignments = %v, want {1: pl}", got)
	}
}

// TestBulkApproveRefusesDisabledForceOverride pins the single handler's
// precedence: the flag is refused for the whole request before any row, and the
// row is left pending.
func TestBulkApproveRefusesDisabledForceOverride(t *testing.T) {
	h := newHarness(t)
	id := h.seedCandidate(t, "Force [ArcA310].mkv", "eligible", `["en"]`)

	rec := h.postBulk(t, "/api/library-import/bulk/approve", bulkApproveRequest{
		ForceIgnoreTagFilter: true,
		Rows: []bulkApproveRow{
			{ID: id, Tracks: []approveTrack{{StreamIndex: 1, LangISO2: "pl"}}},
		},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("force override = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "force override disabled") {
		t.Errorf("body = %s, want the force override sentence", rec.Body.String())
	}
	if got := h.queueStatus(t, id); got != "pending_approval" {
		t.Errorf("status = %q, want pending_approval", got)
	}
}

// TestBulkRejectRequeueDismissPerRow is the immediate-transition matrix: each
// action reports the single route's status and sentence per row.
func TestBulkRejectRequeueDismissPerRow(t *testing.T) {
	t.Run("reject", func(t *testing.T) {
		h := newHarness(t)
		pending := h.insertCandidate(t, "/watch/reject-pending.mkv", "pending_approval", 1)
		ignored := h.insertCandidate(t, "/watch/reject-ignored.mkv", "ignored", 1)

		body := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/reject",
			bulkIDsRequest{IDs: []int64{pending, ignored, 4242}}))
		want := []bulkResult{
			{ID: pending, Outcome: bulkApplied, Status: "ignored"},
			{ID: ignored, Outcome: bulkSkipped, Reason: "queue item is no longer pending approval"},
			{ID: 4242, Outcome: bulkSkipped, Reason: "queue item not found"},
		}
		for i := range want {
			if body.Results[i] != want[i] {
				t.Errorf("result %d = %+v, want %+v", i, body.Results[i], want[i])
			}
		}
		if got := h.queueStatus(t, pending); got != "ignored" {
			t.Errorf("rejected status = %q, want ignored", got)
		}
	})

	t.Run("requeue", func(t *testing.T) {
		h := newHarness(t)
		pending := h.insertCandidate(t, "/watch/requeue-pending.mkv", "pending_approval", 1)
		ignored := h.insertCandidate(t, "/watch/requeue-ignored.mkv", "ignored", 1)
		extracting := h.insertCandidate(t, "/watch/requeue-extracting.mkv", "extracting", 1)
		completed := h.insertCandidate(t, "/watch/requeue-completed.mkv", "completed", 1)
		failed := h.insertCandidate(t, "/watch/requeue-failed.mkv", "failed", 1)

		body := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/requeue",
			bulkIDsRequest{IDs: []int64{pending, ignored, extracting, completed, failed, 4242}}))
		want := []bulkResult{
			{ID: pending, Outcome: bulkApplied, Status: "pending_approval"},
			{ID: ignored, Outcome: bulkApplied, Status: "pending_approval"},
			{ID: extracting, Outcome: bulkApplied, Status: "pending_approval"},
			{ID: completed, Outcome: bulkSkipped, Status: "completed",
				Reason: "queue item has already finished extracting"},
			{ID: failed, Outcome: bulkSkipped, Status: "failed",
				Reason: "queue item has already finished extracting"},
			{ID: 4242, Outcome: bulkSkipped, Reason: "queue item not found"},
		}
		for i := range want {
			if body.Results[i] != want[i] {
				t.Errorf("result %d = %+v, want %+v", i, body.Results[i], want[i])
			}
		}
		for _, id := range []int64{pending, ignored, extracting} {
			if got := h.queueStatus(t, id); got != "pending_approval" {
				t.Errorf("row %d status = %q, want pending_approval", id, got)
			}
		}
		if got := h.queueStatus(t, completed); got != "completed" {
			t.Errorf("completed row status = %q, want completed", got)
		}
	})

	t.Run("dismiss", func(t *testing.T) {
		h := newHarness(t)
		failed := h.insertCandidate(t, "/watch/dismiss-failed.mkv", "failed", 1)
		pending := h.insertCandidate(t, "/watch/dismiss-pending.mkv", "pending_approval", 1)
		completed := h.insertCandidate(t, "/watch/dismiss-completed.mkv", "completed", 1)

		body := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/dismiss",
			bulkIDsRequest{IDs: []int64{failed, pending, completed, 4242}}))
		want := []bulkResult{
			{ID: failed, Outcome: bulkApplied, Status: "failed"},
			{ID: pending, Outcome: bulkSkipped, Reason: "only a failed queue item can be dismissed"},
			{ID: completed, Outcome: bulkSkipped, Reason: "only a failed queue item can be dismissed"},
			{ID: 4242, Outcome: bulkSkipped, Reason: "queue item not found"},
		}
		for i := range want {
			if body.Results[i] != want[i] {
				t.Errorf("result %d = %+v, want %+v", i, body.Results[i], want[i])
			}
		}
		var marker *string
		if err := h.db.QueryRow(`SELECT dismissed_at FROM import_queue WHERE id = ?`, failed).Scan(&marker); err != nil {
			t.Fatalf("read dismissed_at: %v", err)
		}
		if marker == nil {
			t.Error("failed row got no dismissed_at")
		}

		again := decodeBulkResponse(t, h.postBulk(t, "/api/library-import/bulk/dismiss",
			bulkIDsRequest{IDs: []int64{failed}}))
		if got := again.Results[0]; got.Outcome != bulkSkipped ||
			got.Reason != "only a failed queue item can be dismissed" {
			t.Errorf("second dismiss = %+v, want the not-failed skip", got)
		}
	})
}

// TestBulkRoutesDoNotShadowQueueIDs pins ServeMux's precedence: the literal
// /bulk/... segment is the bulk envelope, never queue id "bulk".
func TestBulkRoutesDoNotShadowQueueIDs(t *testing.T) {
	h := newHarness(t)
	id := h.insertCandidate(t, "/watch/shadow.mkv", "pending_approval", 1)

	rec := h.postJSON(t, "/api/library-import/bulk/reject", `{"ids":[`+itoa(id)+`]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk reject = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "invalid queue id") {
		t.Fatalf("/bulk/... was parsed as {id}=bulk: %s", rec.Body.String())
	}
	body := decodeBulkResponse(t, rec)
	if len(body.Results) != 1 || body.Results[0].ID != id || body.Results[0].Outcome != bulkApplied {
		t.Errorf("bulk envelope = %+v, want one applied result for %d", body.Results, id)
	}

	// The approve route must answer its own empty-set sentence, not the
	// single route's id parser.
	rec = h.postJSON(t, "/api/library-import/bulk/approve", `{"rows":[]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "select at least one queue item") {
		t.Errorf("bulk approve empty rows = %d %s, want the bulk sentence", rec.Code, rec.Body.String())
	}

	// The literal language route is a bulk envelope too: an empty id set gets
	// the bulk sentence, not "invalid queue id" from {id}.
	rec = h.postJSON(t, "/api/library-import/bulk/language/preview", `{"ids":[],"stream_index":1,"language":"pl"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "select at least one queue item") {
		t.Errorf("bulk language preview empty ids = %d %s, want the bulk sentence", rec.Code, rec.Body.String())
	}
}
