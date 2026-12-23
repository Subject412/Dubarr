package dashboard

import (
	"errors"
	"io/fs"
	"os"
	"syscall"

	"github.com/Subject412/dubarr/backend/internal/store"
	"github.com/Subject412/dubarr/backend/internal/vaultpath"
)

// vaultRootUnavailableError is the only error text the vault root health ever
// exposes: a short fixed sentence, never a raw Go error or path.
const vaultRootUnavailableError = "the vault directory is unavailable"

// VaultRootHealth is the D1/D4 vault root free-space block.
type VaultRootHealth struct {
	Configured bool   `json:"configured"`
	Available  bool   `json:"available"`
	FreeBytes  int64  `json:"free_bytes"`
	TotalBytes int64  `json:"total_bytes"`
	Error      string `json:"error"`
}

// defaultStatFS is the production syscall.Statfs wrapper.
func defaultStatFS(path string) (StatFSResult, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return StatFSResult{}, err
	}
	return StatFSResult{
		FreeBytes:  int64(st.Bavail) * int64(st.Bsize),
		TotalBytes: int64(st.Blocks) * int64(st.Bsize),
	}, nil
}

// vaultRootHealth reports whether the vault root is configured and readable.
// A blank path is unconfigured (no statfs call, no error). A failed statfs
// reports unavailable with the fixed sentence and never leaks the raw error.
func vaultRootHealth(vaultDir string, statFS StatFSFunc) VaultRootHealth {
	if vaultDir == "" {
		return VaultRootHealth{}
	}
	out := VaultRootHealth{Configured: true}
	if statFS == nil {
		statFS = defaultStatFS
	}
	result, err := statFS(vaultDir)
	if err != nil {
		out.Error = vaultRootUnavailableError
		return out
	}
	out.Available = true
	out.FreeBytes = result.FreeBytes
	out.TotalBytes = result.TotalBytes
	return out
}

// vaultFileInfo is the Lstat result for one resolved track path. The missing
// rule matches vaultapi.vaultFileStat: only fs.ErrNotExist or a non-regular
// file is proven missing; an empty/unresolvable path or another stat failure
// is not a proven loss and reports unknown size.
type vaultFileInfo struct {
	size      int64
	sizeKnown bool
	missing   bool
}

func statVaultFile(path string) vaultFileInfo {
	if path == "" {
		return vaultFileInfo{}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return vaultFileInfo{missing: errors.Is(err, fs.ErrNotExist)}
	}
	if !info.Mode().IsRegular() {
		return vaultFileInfo{missing: true}
	}
	return vaultFileInfo{size: info.Size(), sizeKnown: true}
}

// buildVaultStatMap performs one Lstat per unique resolved path across every
// audio_tracks.file_path and returns the results keyed by resolved path.
func buildVaultStatMap(vaultDir string, trackPaths []string) map[string]vaultFileInfo {
	stats := make(map[string]vaultFileInfo, len(trackPaths))
	for _, stored := range trackPaths {
		resolved := vaultpath.Resolve(vaultDir, stored)
		if _, ok := stats[resolved]; ok {
			continue
		}
		stats[resolved] = statVaultFile(resolved)
	}
	return stats
}

// summarizeVault computes the D4 vault summary from the track path list and the
// set listings, reusing one stat map for the size pass and every set
// membership check. sizeAvailable is false when the vault directory is blank or
// unavailable, which makes size_bytes null.
func summarizeVault(trackPaths []string, listings []store.VaultSetListing, vaultDir string, sizeAvailable bool) VaultSummary {
	stats := buildVaultStatMap(vaultDir, trackPaths)
	summary := VaultSummary{Tracks: len(trackPaths)}

	var total int64
	for _, stored := range trackPaths {
		info := stats[vaultpath.Resolve(vaultDir, stored)]
		if info.missing {
			summary.MissingFiles++
		}
		if info.sizeKnown {
			total += info.size
		}
	}
	if sizeAvailable {
		size := total
		summary.SizeBytes = &size
	}

	for _, listing := range listings {
		if listing.Set.State == store.VaultSetSuperseded {
			continue
		}
		if vaultSetComplete(listing, stats, vaultDir) {
			summary.CompleteSets++
		} else {
			summary.IncompleteSets++
		}
	}
	return summary
}

// vaultSetComplete implements the D4 complete-set rule: a live set is complete
// only when it is active, has at least one member, is not mixed (no differing
// dimensions and no unresolved mixed_group conflict), and every member's
// resolved file exists as a regular file.
func vaultSetComplete(listing store.VaultSetListing, stats map[string]vaultFileInfo, vaultDir string) bool {
	if listing.Set.State != store.VaultSetActive {
		return false
	}
	if len(listing.Members) == 0 {
		return false
	}
	if len(listing.MixedDimensions) > 0 || listing.MixedGroupConflict {
		return false
	}
	for _, member := range listing.Members {
		info, ok := stats[vaultpath.Resolve(vaultDir, member.FilePath)]
		if !ok || !info.sizeKnown {
			return false
		}
	}
	return true
}
