package arrsync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arr"
	"github.com/Subject412/dubarr/backend/internal/gate"
	"github.com/Subject412/dubarr/backend/internal/probe"
	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// sonarrItemBuilder maps series and episodes onto cache items for one pass. It
// is shared by the full and incremental paths, and keeps the "drop an imdb id
// with a path separator" warning once per pass across every series fetched.
type sonarrItemBuilder struct {
	p          *Poller
	rule       gate.Rule
	labels     map[int]string
	roots      []arr.RootFolder
	imdbWarned bool
}

// mirrorIMDBID is the Sonarr half of the imdb guard: arr's imdbId is "tt" plus
// digits, so a value carrying a path separator is dropped and reported once per
// pass. See listItems for the Radarr twin.
func (b *sonarrItemBuilder) mirrorIMDBID(id string) string {
	id = strings.TrimSpace(id)
	if id != "" && strings.ContainsAny(id, `/\`) {
		if !b.imdbWarned {
			b.p.debugf("arrsync: dropping an imdb id containing a path separator (first: %q)",
				clipForLog(id, imdbIDLogLimit))
			b.imdbWarned = true
		}
		return ""
	}
	return id
}

// itemsForSeries maps one series and its episode list onto cache items. Every
// field mapping matches the original listItems implementation: translations
// become title variants on each row, the series' own tags/root/flag are
// inherited, and the episode's own monitored flag is stored beside the series
// flag (migration 0015).
func (b *sonarrItemBuilder) itemsForSeries(show arr.Series, episodes []arr.Episode) []store.LibraryCacheItem {
	items := make([]store.LibraryCacheItem, 0, len(episodes))
	lang := probe.ISO639_1(show.OriginalLanguage.Name)
	// Sonarr tags live on the series; episodes inherit them.
	arrIDs, arrLabels := resolveArrTags(show.Tags, b.labels)
	root := rootFolderFor(show.Path, b.roots)
	showMonitored := seriesMonitored(show)
	// Translations live on the series and are copied onto every episode row,
	// like the series' title and year.
	titles := sonarrSeriesTranslations(show.Translations)
	for _, episode := range episodes {
		target := ""
		languages := []string{}
		if episode.HasFile && episode.EpisodeFile != nil {
			target = episode.EpisodeFile.Path
			languages = episode.EpisodeFile.MediaInfo.AudioLanguageCodes()
		}
		status, matches := classifyTarget(b.rule, target, gate.ArrMetadata{
			Found:      true,
			Tags:       arrLabels,
			RootFolder: root,
		})
		season, number := episode.SeasonNumber, episode.EpisodeNumber
		b.p.debugf("arrsync: sonarr cache row episode/%d %q S%02dE%02d target=%q root=%q tags=%v gate=%s (matched=%t)",
			episode.ID, show.Title, season, number, target, root, arrLabels, status, matches)
		items = append(items, store.LibraryCacheItem{
			MediaType:            "episode",
			ExternalItemID:       int64(episode.ID),
			SeriesID:             int64(show.ID),
			TVDBID:               int64(show.TvdbID),
			IMDBID:               b.mirrorIMDBID(show.ImdbID),
			Title:                show.Title,
			TitleSlug:            show.TitleSlug,
			OriginalTitle:        show.OriginalTitle,
			OriginalLanguageISO2: lang,
			Year:                 show.Year,
			Titles:               titles,
			AudioLanguages:       languages,
			// Two levels, two columns: the episode's own flag and the series'
			// alongside it (migration 0015).
			Monitored:         episode.Monitored,
			SeriesMonitored:   showMonitored,
			SeasonNumber:      &season,
			EpisodeNumber:     &number,
			EpisodeTitle:      episode.Title,
			AirDate:           episode.NormalizedAirDate(),
			MediaFolderPath:   show.Path,
			RootFolderPath:    root,
			ArrTagIDs:         arrIDs,
			ArrTagLabels:      arrLabels,
			TargetFilePath:    target,
			MatchesTargetTags: matches,
			EligibilityStatus: status,
		})
	}
	return items
}

// chooseSonarrPass decides whether a Sonarr pass must reconcile the whole
// library or may use the persisted cursor. Full is required for a manual
// refresh, missing/invalid state, a retargeted base URL, a changed tag/root
// digest, or once the fixed 24 h reconcile interval has elapsed.
func chooseSonarrPass(mode passMode, hasState bool, state store.ArrSyncState, baseURL, digest string, now time.Time) (bool, string) {
	switch {
	case mode == passManual:
		return true, "manual refresh"
	case !hasState:
		return true, "no persisted state"
	case state.BaseURL != baseURL:
		return true, "base URL changed"
	case state.MetadataDigest == "" || state.MetadataDigest != digest:
		return true, "metadata changed"
	case state.LastFullSyncAt.IsZero():
		return true, "no full sync recorded"
	case now.Sub(state.LastFullSyncAt) >= sonarrFullReconcileInterval:
		return true, "daily reconcile"
	default:
		return false, ""
	}
}

// syncSonarrInstance runs one Sonarr pass for one instance. It always reads
// tags, root folders and the series list first, then chooses between the
// persisted incremental path and a full reconcile. Every changed series'
// episodes are fetched before any cache/state write, so a fetch failure leaves
// the previous snapshot and cursor untouched.
func (p *Poller) syncSonarrInstance(ctx context.Context, rule gate.Rule, conn settings.ArrConnection, apiKey string, instanceID int64, mode passMode) (store.LibrarySyncStats, error) {
	client, err := p.sonarr(conn.BaseURL, apiKey)
	if err != nil {
		return store.LibrarySyncStats{}, fmt.Errorf("arrsync: %w", err)
	}
	// A failed tag/root-folder read fails the instance so the previous
	// snapshot stays; caching empty metadata would silently change
	// eligibility once the gate consumes it (ADR-0009).
	labels, roots, err := p.arrMetadata(ctx, client, conn.Kind)
	if err != nil {
		return store.LibrarySyncStats{}, err
	}
	series, err := client.Series(ctx)
	if err != nil {
		return store.LibrarySyncStats{}, fmt.Errorf("arrsync: list sonarr series: %w", err)
	}
	state, hasState, err := p.store.ArrSyncState(ctx, instanceID)
	if err != nil {
		return store.LibrarySyncStats{}, err
	}
	known, err := p.store.ArrSeriesStates(ctx, instanceID)
	if err != nil {
		return store.LibrarySyncStats{}, err
	}
	digest := sonarrMetadataDigest(labels, roots)
	now := p.now()

	if full, reason := chooseSonarrPass(mode, hasState, state, conn.BaseURL, digest, now); full {
		p.logf("arrsync: sonarr: full pass (%s)", reason)
		return p.syncSonarrFull(ctx, rule, client, conn, instanceID, labels, roots, series, state, digest, true)
	}

	delta, err := scanSonarrHistory(ctx, client, state.SonarrHistoryID)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return store.LibrarySyncStats{}, err
		}
		p.logf("arrsync: sonarr: history scan failed (%v), running one full reconcile", err)
		return p.syncSonarrFull(ctx, rule, client, conn, instanceID, labels, roots, series, state, digest, false)
	}
	if delta.Truncated {
		p.logf("arrsync: sonarr: history delta truncated after %d pages, running one full reconcile", sonarrHistoryMaxPages)
		return p.syncSonarrFull(ctx, rule, client, conn, instanceID, labels, roots, series, state, digest, true)
	}

	changed, deleted, fingerprints := selectSonarrSeries(series, known, delta.SeriesIDs)
	p.logf("arrsync: sonarr: incremental pass (%d changed series, %d removed, history cursor %d->%d)",
		len(changed), len(deleted), state.SonarrHistoryID, delta.Cursor)

	if len(changed) == 0 && len(deleted) == 0 {
		// Nothing changed: zero episode GETs and no cache or series-state
		// writes. Only a moved cursor needs persisting.
		if delta.Cursor != state.SonarrHistoryID {
			state.SonarrHistoryID = delta.Cursor
			if err := p.store.SaveArrSyncState(ctx, instanceID, state); err != nil {
				return store.LibrarySyncStats{}, err
			}
		}
		return store.LibrarySyncStats{}, nil
	}

	builder := &sonarrItemBuilder{p: p, rule: rule, labels: labels, roots: roots}
	items := make([]store.LibraryCacheItem, 0)
	for _, show := range changed {
		episodes, err := client.Episodes(ctx, show.ID)
		if err != nil {
			// Never touch the cache or cursor on a partial listing: abort the
			// whole instance so its snapshot stays the previous one.
			return store.LibrarySyncStats{}, fmt.Errorf("arrsync: list sonarr episodes for series %d: %w", show.ID, err)
		}
		// Include changed series with zero episodes too, so the scoped sync
		// clears any cached rows that vanished from that series.
		items = append(items, builder.itemsForSeries(show, episodes)...)
	}

	changedIDs := make([]int64, 0, len(changed))
	upserts := make(map[int64]string, len(changed))
	for _, show := range changed {
		id := int64(show.ID)
		changedIDs = append(changedIDs, id)
		upserts[id] = fingerprints[id]
	}
	stats, err := p.store.SyncLibrarySeries(ctx, instanceID, changedIDs, deleted, items)
	if err != nil {
		return store.LibrarySyncStats{}, err
	}
	if err := p.store.UpdateArrSeriesStates(ctx, instanceID, upserts, deleted); err != nil {
		return store.LibrarySyncStats{}, err
	}
	if delta.Cursor != state.SonarrHistoryID {
		state.SonarrHistoryID = delta.Cursor
		if err := p.store.SaveArrSyncState(ctx, instanceID, state); err != nil {
			return store.LibrarySyncStats{}, err
		}
	}
	return stats, nil
}

// syncSonarrFull reconciles every current Sonarr series into the cache. When
// captureHead is true it reads the newest history id once before listing so
// the next scheduled pass can resume incrementally; a head read failure is
// best-effort and keeps the previous cursor only when the base URL is
// unchanged. A retargeted connection always starts from cursor 0 so new-server
// history is never compared against the old server's cursor. When captureHead
// is false (the history-error fallback) the previous cursor is preserved
// without any history request.
func (p *Poller) syncSonarrFull(ctx context.Context, rule gate.Rule, client SonarrSource, conn settings.ArrConnection, instanceID int64, labels map[int]string, roots []arr.RootFolder, series []arr.Series, state store.ArrSyncState, digest string, captureHead bool) (store.LibrarySyncStats, error) {
	historyID := state.SonarrHistoryID
	if state.BaseURL != conn.BaseURL {
		historyID = 0
	}
	if captureHead {
		head, err := fetchSonarrHistoryHead(ctx, client)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return store.LibrarySyncStats{}, err
			}
			p.logf("arrsync: sonarr: history head read failed, using cursor %d: %v", historyID, err)
		} else {
			historyID = head
		}
	}

	builder := &sonarrItemBuilder{p: p, rule: rule, labels: labels, roots: roots}
	items := make([]store.LibraryCacheItem, 0, len(series))
	for _, show := range series {
		episodes, err := client.Episodes(ctx, show.ID)
		if err != nil {
			return store.LibrarySyncStats{}, fmt.Errorf("arrsync: list sonarr episodes for series %d: %w", show.ID, err)
		}
		items = append(items, builder.itemsForSeries(show, episodes)...)
	}

	stats, err := p.store.SyncLibraryCache(ctx, instanceID, items)
	if err != nil {
		return store.LibrarySyncStats{}, err
	}
	fingerprints := make(map[int64]string, len(series))
	for _, show := range series {
		fingerprints[int64(show.ID)] = sonarrSeriesFingerprint(show)
	}
	if err := p.store.ReplaceArrSeriesStates(ctx, instanceID, fingerprints); err != nil {
		return store.LibrarySyncStats{}, err
	}
	if err := p.store.SaveArrSyncState(ctx, instanceID, store.ArrSyncState{
		BaseURL:         conn.BaseURL,
		SonarrHistoryID: historyID,
		LastFullSyncAt:  p.now(),
		MetadataDigest:  digest,
	}); err != nil {
		return store.LibrarySyncStats{}, err
	}
	return stats, nil
}
