package arrsync

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"sort"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arr"
	"github.com/Subject412/dubarr/backend/internal/probe"
)

// Incremental Sonarr sync planning constants. History paging is bounded so a
// large delta degrades to one full reconcile instead of an unbounded scan; the
// full reconcile interval is a code constant, not a setting.
const (
	sonarrHistoryPageSize       = 100
	sonarrHistoryMaxPages       = 10
	sonarrFullReconcileInterval = 24 * time.Hour
)

// sonarrHistorySource is the one history operation planning needs. The real
// *arr.SonarrClient satisfies it; tests script pages without HTTP.
type sonarrHistorySource interface {
	History(ctx context.Context, page, pageSize int) (arr.HistoryPage, error)
}

// sonarrHistoryDelta is what one bounded history scan learned since cursor.
type sonarrHistoryDelta struct {
	SeriesIDs map[int64]struct{} // series ids from records with id > cursor and seriesId > 0
	Cursor    int64              // max(cursor, highest record id seen)
	Truncated bool               // max pages reached before cursor/end
}

// scanSonarrHistory pages Sonarr history newest-first up to
// sonarrHistoryMaxPages and collects the series ids of records newer than
// cursor. It never retries internally: an error returns at once so the caller
// can decide between a bounded full fallback and cancellation, and a delta too
// large for the page budget is reported as Truncated instead of followed
// forever.
func scanSonarrHistory(ctx context.Context, src sonarrHistorySource, cursor int64) (sonarrHistoryDelta, error) {
	delta := sonarrHistoryDelta{
		SeriesIDs: make(map[int64]struct{}),
		Cursor:    cursor,
	}
	for page := 1; page <= sonarrHistoryMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return sonarrHistoryDelta{}, err
		}
		got, err := src.History(ctx, page, sonarrHistoryPageSize)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return sonarrHistoryDelta{}, ctxErr
			}
			return sonarrHistoryDelta{}, err
		}
		hitCursor := false
		for _, rec := range got.Records {
			if rec.ID <= cursor {
				// History is sorted newest-first, so everything from here on is
				// already reflected in the cache.
				hitCursor = true
				break
			}
			if rec.ID > delta.Cursor {
				delta.Cursor = rec.ID
			}
			if rec.SeriesID > 0 {
				delta.SeriesIDs[int64(rec.SeriesID)] = struct{}{}
			}
		}
		if hitCursor {
			return delta, nil
		}
		if page*sonarrHistoryPageSize >= got.TotalRecords {
			return delta, nil
		}
		if len(got.Records) == 0 {
			// Sonarr claimed there were more records but returned an empty
			// page; do not spin on it, let the caller reconcile.
			delta.Truncated = true
			return delta, nil
		}
	}
	delta.Truncated = true
	return delta, nil
}

// fetchSonarrHistoryHead reads the newest history record id with one
// pageSize=1 request. It returns 0 for an empty history and returns errors
// unwrapped so the caller can log and keep the previous cursor.
func fetchSonarrHistoryHead(ctx context.Context, src sonarrHistorySource) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	page, err := src.History(ctx, 1, 1)
	if err != nil {
		return 0, err
	}
	if len(page.Records) == 0 {
		return 0, nil
	}
	return page.Records[0].ID, nil
}

// canonicalDigest is a deterministic SHA-256 writer: length-prefixed strings
// and fixed-width big-endian integers make field boundaries unambiguous, so
// two different series or metadata snapshots cannot collide by concatenation.
type canonicalDigest struct {
	h hash.Hash
}

func newCanonicalDigest() *canonicalDigest {
	return &canonicalDigest{h: sha256.New()}
}

func (d *canonicalDigest) int64(v int64) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(v))
	_, _ = d.h.Write(buf[:])
}

func (d *canonicalDigest) bool(v bool) {
	if v {
		d.int64(1)
		return
	}
	d.int64(0)
}

func (d *canonicalDigest) str(v string) {
	d.int64(int64(len(v)))
	_, _ = d.h.Write([]byte(v))
}

func (d *canonicalDigest) hex() string {
	return hex.EncodeToString(d.h.Sum(nil))
}

// sonarrMetadataDigest hashes the tag labels and root folders a cache snapshot
// was built from. Volatile root fields (FreeSpace, Accessible) are excluded and
// tags/roots are sorted so map/slice iteration order never changes the digest.
func sonarrMetadataDigest(labels map[int]string, roots []arr.RootFolder) string {
	d := newCanonicalDigest()

	tagIDs := make([]int, 0, len(labels))
	for id := range labels {
		tagIDs = append(tagIDs, id)
	}
	sort.Ints(tagIDs)
	d.int64(int64(len(tagIDs)))
	for _, id := range tagIDs {
		d.int64(int64(id))
		d.str(labels[id])
	}

	sortedRoots := append([]arr.RootFolder(nil), roots...)
	sort.Slice(sortedRoots, func(i, j int) bool {
		if sortedRoots[i].ID != sortedRoots[j].ID {
			return sortedRoots[i].ID < sortedRoots[j].ID
		}
		return sortedRoots[i].Path < sortedRoots[j].Path
	})
	d.int64(int64(len(sortedRoots)))
	for _, root := range sortedRoots {
		d.int64(int64(root.ID))
		d.str(root.Path)
	}

	return d.hex()
}

// sonarrSeriesFingerprint hashes every series field the mirror copies onto its
// episode rows. Tags and translations are sorted into canonical order so a
// payload reorder is not mistaken for a metadata change, while any mirrored
// field change alters the digest.
func sonarrSeriesFingerprint(show arr.Series) string {
	d := newCanonicalDigest()

	d.int64(int64(show.ID))
	d.str(show.Title)
	d.str(show.TitleSlug)
	d.str(show.OriginalTitle)
	d.int64(int64(show.Year))
	d.int64(int64(show.TvdbID))
	d.str(show.ImdbID)
	d.str(show.Path)
	d.bool(show.Monitored)
	// The mirror stores the normalized ISO code; the raw id/name are included
	// too so a payload-level language edit marks the series dirty.
	d.str(probe.ISO639_1(show.OriginalLanguage.Name))
	d.str(show.OriginalLanguage.Name)
	d.int64(int64(show.OriginalLanguage.ID))

	tags := append([]int(nil), show.Tags...)
	sort.Ints(tags)
	d.int64(int64(len(tags)))
	for _, id := range tags {
		d.int64(int64(id))
	}

	translations := append([]arr.Translation(nil), show.Translations...)
	sort.Slice(translations, func(i, j int) bool {
		a, b := translations[i], translations[j]
		if a.Language.ID != b.Language.ID {
			return a.Language.ID < b.Language.ID
		}
		if a.Language.Name != b.Language.Name {
			return a.Language.Name < b.Language.Name
		}
		if ai, bi := probe.ISO639_1(a.Language.Name), probe.ISO639_1(b.Language.Name); ai != bi {
			return ai < bi
		}
		return a.Title < b.Title
	})
	d.int64(int64(len(translations)))
	for _, tr := range translations {
		d.int64(int64(tr.Language.ID))
		d.str(tr.Language.Name)
		d.str(probe.ISO639_1(tr.Language.Name))
		d.str(tr.Title)
	}

	return d.hex()
}

// selectSonarrSeries decides which current series need an episode fetch and
// which previously known series vanished. A series is changed when it is new,
// its fingerprint differs, or history named it; deleted ids are known ids
// absent from the current /series list. History ids not present in the current
// list are ignored. Results are sorted by id for deterministic callers/tests.
func selectSonarrSeries(series []arr.Series, known map[int64]string, historySeries map[int64]struct{}) (changed []arr.Series, deleted []int64, fingerprints map[int64]string) {
	changed = []arr.Series{}
	deleted = []int64{}
	fingerprints = make(map[int64]string, len(series))
	present := make(map[int64]struct{}, len(series))

	for _, show := range series {
		id := int64(show.ID)
		fp := sonarrSeriesFingerprint(show)
		fingerprints[id] = fp
		present[id] = struct{}{}

		if _, ok := known[id]; !ok {
			changed = append(changed, show)
			continue
		}
		if known[id] != fp {
			changed = append(changed, show)
			continue
		}
		if _, ok := historySeries[id]; ok {
			changed = append(changed, show)
		}
	}

	for id := range known {
		if _, ok := present[id]; !ok {
			deleted = append(deleted, id)
		}
	}

	sort.Slice(changed, func(i, j int) bool { return changed[i].ID < changed[j].ID })
	sort.Slice(deleted, func(i, j int) bool { return deleted[i] < deleted[j] })
	return changed, deleted, fingerprints
}
