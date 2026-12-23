package dashboard

import (
	"sort"
	"strings"

	"github.com/Subject412/dubarr/backend/internal/langtoken"
	"github.com/Subject412/dubarr/backend/internal/probe"
	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// Visibility is the per-request copy of the hide-unmonitored toggles, shared
// with the Library screen's decoder. The zero value hides unmonitored rows, the
// shipped default.
type Visibility = settings.ArrVisibility

// Coverage is one arr instance's title coverage. MissingByLanguage is always a
// non-nil slice so the wire shape can never become null.
type Coverage struct {
	Titles            int             `json:"titles"`
	WithDub           int             `json:"with_dub"`
	MissingWanted     int             `json:"missing_wanted"`
	MissingByLanguage []LanguageCount `json:"missing_by_language"`
}

// normalizeTargetLanguages turns configured target_languages entries into the
// canonical dashboard list: concrete languages become ISO 639-1 codes through
// probe.ParseLanguage, the `org` token is kept, unknown/empty entries are
// ignored, and duplicates collapse in configured order. The `all` token is not
// meaningful for target languages and is ignored.
func normalizeTargetLanguages(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, entry := range raw {
		if tok, ok := langtoken.Token(entry); ok {
			if tok != langtoken.Org || seen[tok] {
				continue
			}
			seen[tok] = true
			out = append(out, tok)
			continue
		}
		code := probe.ISO639_1(entry)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		out = append(out, code)
	}
	return out
}

// wantedLanguages expands the normalized target languages for one title:
// concrete codes plus, when configured, the title's original language for
// `org`. Unknown/empty original values or languages are skipped.
func wantedLanguages(targetLanguages []string, original string) []string {
	out := make([]string, 0, len(targetLanguages))
	seen := make(map[string]bool, len(targetLanguages))
	add := func(code string) {
		if code == "" || seen[code] {
			return
		}
		seen[code] = true
		out = append(out, code)
	}
	for _, entry := range targetLanguages {
		if tok, ok := langtoken.Token(entry); ok {
			if tok == langtoken.Org {
				add(probe.ISO639_1(original))
			}
			continue
		}
		add(probe.ISO639_1(entry))
	}
	return out
}

// audioLanguageSet normalizes a target file's audio_languages_json codes,
// ignoring entries the language table cannot resolve. An empty/unknown set
// therefore lacks every wanted language, the same rule source.Decide uses.
func audioLanguageSet(raw []string) map[string]bool {
	out := make(map[string]bool, len(raw))
	for _, entry := range raw {
		if code := probe.ISO639_1(entry); code != "" {
			out[code] = true
		}
	}
	return out
}

// audioHasDub reports whether one target file carries at least one wanted
// language that differs from the title's original language. With an unknown
// original language any wanted language present counts; the original language
// itself is never a dub.
func audioHasDub(audio map[string]bool, wanted []string, original string) bool {
	for _, lang := range wanted {
		if !audio[lang] {
			continue
		}
		if original == "" || lang != original {
			return true
		}
	}
	return false
}

type coverageAccumulator struct {
	titles        int
	withDub       int
	missingWanted int
	missing       map[string]int
}

// applyTitle updates one title's coverage from its listed target files (one
// movie row, or every listed episode of a series). A title counts once for
// with_dub when any listed file carries a wanted dub, and once per wanted
// language when at least one listed file lacks that language.
func applyTitle(acc *coverageAccumulator, original string, targets []string, files []map[string]bool) {
	if len(files) == 0 {
		return
	}
	wanted := wantedLanguages(targets, original)
	if len(wanted) == 0 {
		return
	}
	originalCode := probe.ISO639_1(original)
	missing := make(map[string]bool, len(wanted))
	hasDub := false
	for _, audio := range files {
		if !hasDub && audioHasDub(audio, wanted, originalCode) {
			hasDub = true
		}
		for _, lang := range wanted {
			if !audio[lang] {
				missing[lang] = true
			}
		}
	}
	if hasDub {
		acc.withDub++
	}
	if len(missing) > 0 {
		acc.missingWanted++
		for lang := range missing {
			acc.missing[lang]++
		}
	}
}

type seriesCoverageKey struct {
	instanceID int64
	seriesID   int64
}

type seriesCoverageGroup struct {
	original string
	files    []map[string]bool
}

// aggregateCoverage is the pure D2 aggregation: one pass over the enabled
// instances' cache rows, grouped per instance, using the same visibility rules
// as /api/library/movies and /api/library/series.
//
// Radarr: monitored movies are counted unless visibility shows unmonitored ones.
// Sonarr: every distinct non-null series_id is a title; hide_unmonitored_episodes
// narrows which episodes feed the coverage checks, and a series with no listed
// episode contributes titles only.
func aggregateCoverage(rows []store.DashboardCoverageRow, targetLanguages []string, visibility Visibility) map[int64]Coverage {
	targets := normalizeTargetLanguages(targetLanguages)
	accs := make(map[int64]*coverageAccumulator)
	getAcc := func(instanceID int64) *coverageAccumulator {
		acc := accs[instanceID]
		if acc == nil {
			acc = &coverageAccumulator{missing: make(map[string]int)}
			accs[instanceID] = acc
		}
		return acc
	}

	series := make(map[seriesCoverageKey]*seriesCoverageGroup)
	var seriesOrder []seriesCoverageKey

	for _, row := range rows {
		switch row.MediaType {
		case "movie":
			if !visibility.ShowMovies && !row.Monitored {
				continue
			}
			acc := getAcc(row.ArrInstanceID)
			acc.titles++
			applyTitle(acc, row.OriginalLanguageISO2, targets,
				[]map[string]bool{audioLanguageSet(row.AudioLanguages)})
		case "episode":
			if row.SeriesID <= 0 {
				continue
			}
			key := seriesCoverageKey{instanceID: row.ArrInstanceID, seriesID: row.SeriesID}
			group := series[key]
			if group == nil {
				group = &seriesCoverageGroup{}
				series[key] = group
				seriesOrder = append(seriesOrder, key)
			}
			if group.original == "" && strings.TrimSpace(row.OriginalLanguageISO2) != "" {
				group.original = row.OriginalLanguageISO2
			}
			if visibility.ShowEpisodes || row.Monitored {
				group.files = append(group.files, audioLanguageSet(row.AudioLanguages))
			}
		}
	}

	for _, key := range seriesOrder {
		group := series[key]
		acc := getAcc(key.instanceID)
		acc.titles++
		applyTitle(acc, group.original, targets, group.files)
	}

	out := make(map[int64]Coverage, len(accs))
	for id, acc := range accs {
		languages := make([]string, 0, len(acc.missing))
		for lang := range acc.missing {
			languages = append(languages, lang)
		}
		sort.Strings(languages)
		counts := make([]LanguageCount, 0, len(languages))
		for _, lang := range languages {
			counts = append(counts, LanguageCount{Language: lang, Titles: acc.missing[lang]})
		}
		out[id] = Coverage{
			Titles:            acc.titles,
			WithDub:           acc.withDub,
			MissingWanted:     acc.missingWanted,
			MissingByLanguage: counts,
		}
	}
	return out
}
