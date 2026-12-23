// Package dashboard exposes the read-only home-page summary endpoint
// (GET /api/dashboard). It aggregates library coverage from the arr mirror,
// Audio Vault set/file facts and the vault root's free space in one admin-only
// response so the Dashboard page does not have to page through thousands of
// rows or stat the vault per set. It performs no writes and never calls an arr
// over the network.
package dashboard

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"sort"
	"strings"

	"github.com/Subject412/dubarr/backend/internal/arr"
	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// StatFSResult is the filesystem capacity the vault root health reports.
type StatFSResult struct {
	FreeBytes  int64
	TotalBytes int64
}

// StatFSFunc resolves a directory's free and total bytes. Production uses
// syscall.Statfs; tests may inject a deterministic seam through Dependencies.
type StatFSFunc func(path string) (StatFSResult, error)

// Dependencies are the collaborators the dashboard API needs.
type Dependencies struct {
	DB *sql.DB
	// Settings supplies languages.policy, the per-product visibility toggles,
	// storage.paths and arr.connections. Nil degrades to the shipped defaults
	// (default languages policy, hide unmonitored, no vault root, no
	// configured connections).
	Settings *settings.Store
	// RequireAdmin wraps every route. When nil the API answers 503 rather than
	// running unauthenticated (same contract as the other feature packages).
	RequireAdmin func(http.Handler) http.Handler
	// StatFS is an optional test seam for the vault root filesystem check.
	// Nil uses syscall.Statfs.
	StatFS StatFSFunc
}

// Service holds the resolved dependencies for the registered handlers.
type Service struct {
	store        *store.Store
	settings     *settings.Store
	requireAdmin func(http.Handler) http.Handler
	statFS       StatFSFunc
}

// Response is the fixed GET /api/dashboard contract.
type Response struct {
	Library LibrarySummary `json:"library"`
	Vault   VaultSummary   `json:"vault"`
	Health  HealthSummary  `json:"health"`
}

// LibrarySummary is the per-arr coverage block and the normalized configured
// target languages.
type LibrarySummary struct {
	Instances       []InstanceCoverage `json:"instances"`
	TargetLanguages []string           `json:"target_languages"`
}

// InstanceCoverage is one arr instance's health, coverage and missing-language
// breakdown. LastSyncAt/LastAttemptAt/LastOK stay null when the event never
// happened, matching /api/library/health.
type InstanceCoverage struct {
	Kind              string          `json:"kind"`
	Name              string          `json:"name"`
	Configured        bool            `json:"configured"`
	Enabled           bool            `json:"enabled"`
	LastSyncAt        *string         `json:"last_sync_at"`
	LastAttemptAt     *string         `json:"last_attempt_at"`
	LastOK            *bool           `json:"last_ok"`
	LastError         string          `json:"last_error"`
	ItemsSeen         int64           `json:"items_seen"`
	Titles            int             `json:"titles"`
	WithDub           int             `json:"with_dub"`
	MissingWanted     int             `json:"missing_wanted"`
	MissingByLanguage []LanguageCount `json:"missing_by_language"`
}

// LanguageCount is one missing-language breakdown entry.
type LanguageCount struct {
	Language string `json:"language"`
	Titles   int    `json:"titles"`
}

// VaultSummary is the Audio Vault totals block. SizeBytes is null when the
// vault directory is unconfigured or unavailable.
type VaultSummary struct {
	Tracks         int    `json:"tracks"`
	CompleteSets   int    `json:"complete_sets"`
	IncompleteSets int    `json:"incomplete_sets"`
	SizeBytes      *int64 `json:"size_bytes"`
	MissingFiles   int    `json:"missing_files"`
}

// HealthSummary wraps the health strip facts this endpoint owns.
type HealthSummary struct {
	VaultRoot VaultRootHealth `json:"vault_root"`
}

// RegisterRoutes mounts:
//
//	GET /api/dashboard   read-only dashboard summary, admin-wrapped, no-store
func RegisterRoutes(mux *http.ServeMux, deps Dependencies) *Service {
	statFS := deps.StatFS
	if statFS == nil {
		statFS = defaultStatFS
	}
	svc := &Service{
		store:        &store.Store{DB: deps.DB},
		settings:     deps.Settings,
		requireAdmin: deps.RequireAdmin,
		statFS:       statFS,
	}
	admin := func(h http.HandlerFunc) http.Handler {
		if svc.requireAdmin == nil {
			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeError(w, http.StatusServiceUnavailable, "authorization is not configured")
			})
		}
		return svc.requireAdmin(h)
	}
	mux.Handle("GET /api/dashboard", admin(svc.handleDashboard))
	return svc
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (s *Service) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if s.store == nil || s.store.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard store is not configured")
		return
	}
	ctx := r.Context()

	arrRows, err := s.store.DashboardArrInstances(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read dashboard data")
		return
	}
	coverageRows, err := s.store.DashboardCoverageRows(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read dashboard data")
		return
	}
	targetLanguages := s.targetLanguages(ctx)
	coverage := aggregateCoverage(coverageRows, targetLanguages, s.settings.ArrVisibility(ctx))
	instances := s.buildInstances(ctx, arrRows, coverage)

	trackPaths, err := s.store.DashboardVaultTrackPaths(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read dashboard data")
		return
	}
	listings, err := s.store.ListVaultSetListings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read dashboard data")
		return
	}
	vaultDir := strings.TrimSpace(s.storagePaths(ctx).VaultDir)
	rootHealth := vaultRootHealth(vaultDir, s.statFS)
	vaultSummary := summarizeVault(trackPaths, listings, vaultDir,
		rootHealth.Configured && rootHealth.Available)

	writeJSON(w, http.StatusOK, Response{
		Library: LibrarySummary{
			Instances:       instances,
			TargetLanguages: targetLanguages,
		},
		Vault: vaultSummary,
		Health: HealthSummary{
			VaultRoot: rootHealth,
		},
	})
}

// buildInstances unions enabled arr_instances rows with arr.connections entries
// that have no enabled row of that kind. A configured but disabled connection
// still appears with enabled:false; disabled/removed store rows are not listed.
func (s *Service) buildInstances(ctx context.Context, rows []store.DashboardArrInstance, coverage map[int64]Coverage) []InstanceCoverage {
	conns := s.configuredConnections(ctx)
	configuredKinds := make(map[string]bool, len(conns))
	for _, conn := range conns {
		configuredKinds[conn.Kind] = true
	}

	instances := make([]InstanceCoverage, 0, len(rows)+len(conns))
	seenKinds := make(map[string]bool, len(rows)+len(conns))
	for _, row := range rows {
		if !row.Enabled {
			continue
		}
		seenKinds[row.Kind] = true
		cov := coverage[row.ID]
		entry := InstanceCoverage{
			Kind:              row.Kind,
			Name:              row.Name,
			Configured:        configuredKinds[row.Kind],
			Enabled:           true,
			LastError:         row.LastError.String,
			ItemsSeen:         row.ItemsSeen,
			Titles:            cov.Titles,
			WithDub:           cov.WithDub,
			MissingWanted:     cov.MissingWanted,
			MissingByLanguage: nonNilLanguageCounts(cov.MissingByLanguage),
		}
		if row.LastSyncAt.Valid {
			ts := row.LastSyncAt.String
			entry.LastSyncAt = &ts
		}
		if row.LastAttemptAt.Valid {
			ts := row.LastAttemptAt.String
			entry.LastAttemptAt = &ts
		}
		if row.LastOK.Valid {
			ok := row.LastOK.Bool
			entry.LastOK = &ok
		}
		instances = append(instances, entry)
	}
	for _, conn := range conns {
		if seenKinds[conn.Kind] {
			continue
		}
		seenKinds[conn.Kind] = true
		instances = append(instances, InstanceCoverage{
			Kind:              conn.Kind,
			Name:              connectionDisplayName(conn.Kind),
			Configured:        true,
			Enabled:           conn.Enabled,
			MissingByLanguage: []LanguageCount{},
		})
	}
	// Store rows already arrive ordered by kind, lower(name), id; the stable
	// sort keeps that tie order while placing connection entries beside their
	// kind.
	sort.SliceStable(instances, func(i, j int) bool {
		if instances[i].Kind != instances[j].Kind {
			return instances[i].Kind < instances[j].Kind
		}
		return strings.ToLower(instances[i].Name) < strings.ToLower(instances[j].Name)
	})
	return instances
}

func (s *Service) configuredConnections(ctx context.Context) []settings.ArrConnection {
	conns, err := arr.ConfiguredConnections(ctx, s.settings)
	if err != nil {
		slog.Default().Warn("dashboard: read arr connections",
			"component", "dashboard", "error", err)
	}
	return conns
}

// connectionDisplayName mirrors health's display name for a configured
// connection that has no arr_instances row yet ("Radarr" / "Sonarr").
func connectionDisplayName(kind string) string {
	if kind == "" {
		return ""
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}

// targetLanguages reads languages.policy.target_languages and normalizes it.
// A nil settings store, an absent row, an omitted field or malformed JSON falls
// back to the shipped default policy; an explicit empty list stays empty.
func (s *Service) targetLanguages(ctx context.Context) []string {
	policy := settings.DefaultLanguagesPolicy()
	if s.settings != nil {
		if raw, found, err := s.settings.Get(ctx, settings.KeyLanguagesPolicy); err == nil && found {
			var decoded settings.LanguagesPolicy
			if err := json.Unmarshal(raw, &decoded); err == nil && decoded.TargetLanguages != nil {
				policy = decoded
			}
		}
	}
	return normalizeTargetLanguages(policy.TargetLanguages)
}

// storagePaths reads storage.paths, degrading to the zero value when settings
// are absent or unreadable so the read-only dashboard still renders.
func (s *Service) storagePaths(ctx context.Context) settings.StoragePaths {
	if s.settings == nil {
		return settings.StoragePaths{}
	}
	raw, found, err := s.settings.Get(ctx, settings.KeyStoragePaths)
	if err != nil || !found {
		return settings.StoragePaths{}
	}
	var paths settings.StoragePaths
	if json.Unmarshal(raw, &paths) != nil {
		return settings.StoragePaths{}
	}
	return paths
}

func nonNilLanguageCounts(counts []LanguageCount) []LanguageCount {
	if counts == nil {
		return []LanguageCount{}
	}
	return counts
}
