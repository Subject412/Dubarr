package arrsync

import (
	"context"
	"encoding/hex"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Subject412/dubarr/backend/internal/arr"
)

// fakeSonarrHistory is a scripted sonarrHistorySource: pages maps a 1-based
// page number to its response; missing pages answer an empty page.
type fakeSonarrHistory struct {
	pages     map[int]arr.HistoryPage
	err       error
	errPage   int
	onCall    func(page int)
	calls     []int
	pageSizes []int
}

func (f *fakeSonarrHistory) History(ctx context.Context, page, pageSize int) (arr.HistoryPage, error) {
	f.calls = append(f.calls, page)
	f.pageSizes = append(f.pageSizes, pageSize)
	if f.onCall != nil {
		f.onCall(page)
	}
	if f.err != nil && (f.errPage == 0 || f.errPage == page) {
		return arr.HistoryPage{}, f.err
	}
	if p, ok := f.pages[page]; ok {
		return p, nil
	}
	return arr.HistoryPage{Page: page, PageSize: pageSize, Records: []arr.HistoryRecord{}}, nil
}

func sortedInt64Keys(m map[int64]struct{}) []int64 {
	out := make([]int64, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func sortedSeriesIDs(series []arr.Series) []int64 {
	out := make([]int64, 0, len(series))
	for _, s := range series {
		out = append(out, int64(s.ID))
	}
	return out
}

func historyPage(total int, records ...arr.HistoryRecord) arr.HistoryPage {
	if records == nil {
		records = []arr.HistoryRecord{}
	}
	return arr.HistoryPage{TotalRecords: total, Records: records}
}

func TestSonarrHistoryScanPaginatesToCursor(t *testing.T) {
	t.Run("empty history", func(t *testing.T) {
		src := &fakeSonarrHistory{pages: map[int]arr.HistoryPage{
			1: historyPage(0, []arr.HistoryRecord{}...),
		}}
		delta, err := scanSonarrHistory(context.Background(), src, 42)
		if err != nil {
			t.Fatalf("scanSonarrHistory: %v", err)
		}
		if len(delta.SeriesIDs) != 0 {
			t.Errorf("SeriesIDs = %v, want empty", delta.SeriesIDs)
		}
		if delta.Cursor != 42 {
			t.Errorf("Cursor = %d, want input cursor 42", delta.Cursor)
		}
		if delta.Truncated {
			t.Error("Truncated = true, want false")
		}
		if !reflect.DeepEqual(src.calls, []int{1}) {
			t.Errorf("calls = %v, want [1]", src.calls)
		}
		if len(src.pageSizes) != 1 || src.pageSizes[0] != sonarrHistoryPageSize {
			t.Errorf("pageSizes = %v, want [%d]", src.pageSizes, sonarrHistoryPageSize)
		}
	})

	t.Run("collects above cursor and stops at cursor", func(t *testing.T) {
		src := &fakeSonarrHistory{pages: map[int]arr.HistoryPage{
			1: historyPage(3, arr.HistoryRecord{ID: 60, SeriesID: 5}, arr.HistoryRecord{ID: 55, SeriesID: 6}, arr.HistoryRecord{ID: 50, SeriesID: 7}, arr.HistoryRecord{ID: 40, SeriesID: 8}),
		}}
		delta, err := scanSonarrHistory(context.Background(), src, 50)
		if err != nil {
			t.Fatalf("scanSonarrHistory: %v", err)
		}
		if got := sortedInt64Keys(delta.SeriesIDs); !reflect.DeepEqual(got, []int64{5, 6}) {
			t.Errorf("SeriesIDs = %v, want [5 6]", got)
		}
		if delta.Cursor != 60 {
			t.Errorf("Cursor = %d, want 60", delta.Cursor)
		}
		if delta.Truncated {
			t.Error("Truncated = true, want false")
		}
		if !reflect.DeepEqual(src.calls, []int{1}) {
			t.Errorf("calls = %v, want [1]", src.calls)
		}
	})

	t.Run("record equal cursor stops collection and paging", func(t *testing.T) {
		src := &fakeSonarrHistory{pages: map[int]arr.HistoryPage{
			1: historyPage(500, arr.HistoryRecord{ID: 51, SeriesID: 5}, arr.HistoryRecord{ID: 50, SeriesID: 6}),
			2: historyPage(500, arr.HistoryRecord{ID: 49, SeriesID: 7}),
		}}
		delta, err := scanSonarrHistory(context.Background(), src, 50)
		if err != nil {
			t.Fatalf("scanSonarrHistory: %v", err)
		}
		if got := sortedInt64Keys(delta.SeriesIDs); !reflect.DeepEqual(got, []int64{5}) {
			t.Errorf("SeriesIDs = %v, want [5]", got)
		}
		if delta.Cursor != 51 {
			t.Errorf("Cursor = %d, want 51", delta.Cursor)
		}
		if !reflect.DeepEqual(src.calls, []int{1}) {
			t.Errorf("calls = %v, want [1]", src.calls)
		}
	})

	t.Run("duplicate ids across pages", func(t *testing.T) {
		src := &fakeSonarrHistory{pages: map[int]arr.HistoryPage{
			1: historyPage(200, arr.HistoryRecord{ID: 300, SeriesID: 1}, arr.HistoryRecord{ID: 300, SeriesID: 1}),
			2: historyPage(200, arr.HistoryRecord{ID: 300, SeriesID: 1}, arr.HistoryRecord{ID: 250, SeriesID: 2}),
		}}
		delta, err := scanSonarrHistory(context.Background(), src, 0)
		if err != nil {
			t.Fatalf("scanSonarrHistory: %v", err)
		}
		if got := sortedInt64Keys(delta.SeriesIDs); !reflect.DeepEqual(got, []int64{1, 2}) {
			t.Errorf("SeriesIDs = %v, want [1 2]", got)
		}
		if delta.Cursor != 300 {
			t.Errorf("Cursor = %d, want 300", delta.Cursor)
		}
		if delta.Truncated {
			t.Error("Truncated = true, want false")
		}
		if !reflect.DeepEqual(src.calls, []int{1, 2}) {
			t.Errorf("calls = %v, want [1 2]", src.calls)
		}
	})

	t.Run("zero series ids ignored", func(t *testing.T) {
		src := &fakeSonarrHistory{pages: map[int]arr.HistoryPage{
			1: historyPage(3, arr.HistoryRecord{ID: 12, SeriesID: 0}, arr.HistoryRecord{ID: 11, SeriesID: -4}, arr.HistoryRecord{ID: 10, SeriesID: 3}),
		}}
		delta, err := scanSonarrHistory(context.Background(), src, 5)
		if err != nil {
			t.Fatalf("scanSonarrHistory: %v", err)
		}
		if got := sortedInt64Keys(delta.SeriesIDs); !reflect.DeepEqual(got, []int64{3}) {
			t.Errorf("SeriesIDs = %v, want [3]", got)
		}
		if delta.Cursor != 12 {
			t.Errorf("Cursor = %d, want 12", delta.Cursor)
		}
	})

	t.Run("pages until cursor found on later page", func(t *testing.T) {
		src := &fakeSonarrHistory{pages: map[int]arr.HistoryPage{
			1: historyPage(500, arr.HistoryRecord{ID: 300, SeriesID: 1}),
			2: historyPage(500, arr.HistoryRecord{ID: 20, SeriesID: 2}, arr.HistoryRecord{ID: 10, SeriesID: 3}),
		}}
		delta, err := scanSonarrHistory(context.Background(), src, 10)
		if err != nil {
			t.Fatalf("scanSonarrHistory: %v", err)
		}
		if got := sortedInt64Keys(delta.SeriesIDs); !reflect.DeepEqual(got, []int64{1, 2}) {
			t.Errorf("SeriesIDs = %v, want [1 2]", got)
		}
		if delta.Cursor != 300 {
			t.Errorf("Cursor = %d, want 300", delta.Cursor)
		}
		if delta.Truncated {
			t.Error("Truncated = true, want false")
		}
		if !reflect.DeepEqual(src.calls, []int{1, 2}) {
			t.Errorf("calls = %v, want [1 2]", src.calls)
		}
	})

	t.Run("cursor never moves backwards", func(t *testing.T) {
		src := &fakeSonarrHistory{pages: map[int]arr.HistoryPage{
			1: historyPage(1, arr.HistoryRecord{ID: 3, SeriesID: 1}),
		}}
		delta, err := scanSonarrHistory(context.Background(), src, 100)
		if err != nil {
			t.Fatalf("scanSonarrHistory: %v", err)
		}
		if delta.Cursor != 100 {
			t.Errorf("Cursor = %d, want input cursor 100", delta.Cursor)
		}
		if len(delta.SeriesIDs) != 0 {
			t.Errorf("SeriesIDs = %v, want empty", delta.SeriesIDs)
		}
	})
}

func TestSonarrHistoryScanTruncatesAtPageLimit(t *testing.T) {
	t.Run("exactly ten pages exhausting total records is not truncated", func(t *testing.T) {
		pages := make(map[int]arr.HistoryPage, sonarrHistoryMaxPages)
		const total = 1000
		for page := 1; page <= sonarrHistoryMaxPages; page++ {
			records := make([]arr.HistoryRecord, 0, 100)
			for i := 0; i < 100; i++ {
				id := int64(total - (page-1)*100 - i)
				records = append(records, arr.HistoryRecord{ID: id, SeriesID: int(id%17) + 1})
			}
			pages[page] = historyPage(total, records...)
		}
		src := &fakeSonarrHistory{pages: pages}
		delta, err := scanSonarrHistory(context.Background(), src, 0)
		if err != nil {
			t.Fatalf("scanSonarrHistory: %v", err)
		}
		if delta.Truncated {
			t.Error("Truncated = true, want false at exactly totalRecords on page 10")
		}
		if delta.Cursor != total {
			t.Errorf("Cursor = %d, want %d", delta.Cursor, total)
		}
		if len(src.calls) != sonarrHistoryMaxPages {
			t.Errorf("calls = %v, want %d pages", src.calls, sonarrHistoryMaxPages)
		}
		for _, size := range src.pageSizes {
			if size != sonarrHistoryPageSize {
				t.Errorf("pageSize = %d, want %d", size, sonarrHistoryPageSize)
			}
		}
	})

	t.Run("ten pages without cursor or end is truncated", func(t *testing.T) {
		pages := make(map[int]arr.HistoryPage, sonarrHistoryMaxPages)
		for page := 1; page <= sonarrHistoryMaxPages; page++ {
			pages[page] = historyPage(5000, arr.HistoryRecord{ID: int64(5000 - page), SeriesID: page})
		}
		src := &fakeSonarrHistory{pages: pages}
		delta, err := scanSonarrHistory(context.Background(), src, 0)
		if err != nil {
			t.Fatalf("scanSonarrHistory: %v", err)
		}
		if !delta.Truncated {
			t.Error("Truncated = false, want true after max pages")
		}
		if delta.Cursor != 4999 {
			t.Errorf("Cursor = %d, want 4999", delta.Cursor)
		}
		if len(delta.SeriesIDs) != sonarrHistoryMaxPages {
			t.Errorf("SeriesIDs = %v, want %d series", delta.SeriesIDs, sonarrHistoryMaxPages)
		}
		if len(src.calls) != sonarrHistoryMaxPages {
			t.Errorf("calls = %v, want %d pages", src.calls, sonarrHistoryMaxPages)
		}
	})

	t.Run("empty page before exhaustion is truncated", func(t *testing.T) {
		src := &fakeSonarrHistory{pages: map[int]arr.HistoryPage{
			1: historyPage(500, arr.HistoryRecord{ID: 10, SeriesID: 1}),
			2: historyPage(500, []arr.HistoryRecord{}...),
		}}
		delta, err := scanSonarrHistory(context.Background(), src, 0)
		if err != nil {
			t.Fatalf("scanSonarrHistory: %v", err)
		}
		if !delta.Truncated {
			t.Error("Truncated = false, want true for empty page before exhaustion")
		}
		if delta.Cursor != 10 {
			t.Errorf("Cursor = %d, want 10", delta.Cursor)
		}
		if !reflect.DeepEqual(src.calls, []int{1, 2}) {
			t.Errorf("calls = %v, want [1 2]", src.calls)
		}
	})

	t.Run("zero total records is not truncated", func(t *testing.T) {
		src := &fakeSonarrHistory{pages: map[int]arr.HistoryPage{
			1: historyPage(0, []arr.HistoryRecord{}...),
		}}
		delta, err := scanSonarrHistory(context.Background(), src, 0)
		if err != nil {
			t.Fatalf("scanSonarrHistory: %v", err)
		}
		if delta.Truncated {
			t.Error("Truncated = true, want false for zero totalRecords")
		}
	})
}

func TestSonarrHistoryScanPropagatesError(t *testing.T) {
	sentinel := errors.New("history exploded")

	t.Run("page two error returns immediately without retry", func(t *testing.T) {
		src := &fakeSonarrHistory{
			pages: map[int]arr.HistoryPage{
				1: historyPage(500, arr.HistoryRecord{ID: 300, SeriesID: 1}),
			},
			err:     sentinel,
			errPage: 2,
		}
		_, err := scanSonarrHistory(context.Background(), src, 0)
		if !errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want %v", err, sentinel)
		}
		if !reflect.DeepEqual(src.calls, []int{1, 2}) {
			t.Errorf("calls = %v, want [1 2] (no retry)", src.calls)
		}
	})

	t.Run("error on first page returns immediately", func(t *testing.T) {
		src := &fakeSonarrHistory{err: sentinel}
		_, err := scanSonarrHistory(context.Background(), src, 0)
		if !errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want %v", err, sentinel)
		}
		if !reflect.DeepEqual(src.calls, []int{1}) {
			t.Errorf("calls = %v, want [1]", src.calls)
		}
	})

	t.Run("already cancelled context returns context error without calling source", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		src := &fakeSonarrHistory{}
		_, err := scanSonarrHistory(ctx, src, 0)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if len(src.calls) != 0 {
			t.Errorf("calls = %v, want none", src.calls)
		}
	})

	t.Run("context cancelled between pages stops with context error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		src := &fakeSonarrHistory{
			pages: map[int]arr.HistoryPage{
				1: historyPage(500, arr.HistoryRecord{ID: 300, SeriesID: 1}),
			},
			onCall: func(page int) {
				if page == 1 {
					cancel()
				}
			},
		}
		_, err := scanSonarrHistory(ctx, src, 0)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if !reflect.DeepEqual(src.calls, []int{1}) {
			t.Errorf("calls = %v, want [1]", src.calls)
		}
	})

	t.Run("source returning context error propagates context error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		src := &fakeSonarrHistory{
			err: context.Canceled,
			onCall: func(int) {
				cancel()
			},
		}
		_, err := scanSonarrHistory(ctx, src, 0)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})
}

func TestSonarrHistoryHead(t *testing.T) {
	t.Run("empty history returns zero", func(t *testing.T) {
		src := &fakeSonarrHistory{pages: map[int]arr.HistoryPage{
			1: {TotalRecords: 0, Records: []arr.HistoryRecord{}},
		}}
		head, err := fetchSonarrHistoryHead(context.Background(), src)
		if err != nil {
			t.Fatalf("fetchSonarrHistoryHead: %v", err)
		}
		if head != 0 {
			t.Errorf("head = %d, want 0", head)
		}
		if !reflect.DeepEqual(src.calls, []int{1}) {
			t.Errorf("calls = %v, want [1]", src.calls)
		}
		if len(src.pageSizes) != 1 || src.pageSizes[0] != 1 {
			t.Errorf("pageSizes = %v, want [1]", src.pageSizes)
		}
	})

	t.Run("returns first record id from one-record page", func(t *testing.T) {
		src := &fakeSonarrHistory{pages: map[int]arr.HistoryPage{
			1: {TotalRecords: 10, Records: []arr.HistoryRecord{{ID: 191, SeriesID: 3}, {ID: 190, SeriesID: 2}}},
		}}
		head, err := fetchSonarrHistoryHead(context.Background(), src)
		if err != nil {
			t.Fatalf("fetchSonarrHistoryHead: %v", err)
		}
		if head != 191 {
			t.Errorf("head = %d, want 191", head)
		}
		if !reflect.DeepEqual(src.calls, []int{1}) {
			t.Errorf("calls = %v, want [1]", src.calls)
		}
	})

	t.Run("error propagated unwrapped", func(t *testing.T) {
		sentinel := errors.New("head failed")
		src := &fakeSonarrHistory{err: sentinel}
		head, err := fetchSonarrHistoryHead(context.Background(), src)
		if !errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want %v", err, sentinel)
		}
		if head != 0 {
			t.Errorf("head = %d, want 0 on error", head)
		}
		if !reflect.DeepEqual(src.calls, []int{1}) {
			t.Errorf("calls = %v, want [1]", src.calls)
		}
	})
}

func TestSonarrMetadataDigest(t *testing.T) {
	t.Run("empty inputs have stable digest", func(t *testing.T) {
		a := sonarrMetadataDigest(nil, nil)
		b := sonarrMetadataDigest(map[int]string{}, []arr.RootFolder{})
		if a != b {
			t.Errorf("digest differs for nil vs empty inputs: %q vs %q", a, b)
		}
		if len(a) != 64 {
			t.Errorf("digest length = %d, want 64 hex chars", len(a))
		}
		if _, err := hex.DecodeString(a); err != nil {
			t.Errorf("digest %q is not hex: %v", a, err)
		}
	})

	t.Run("tag insertion order does not affect digest", func(t *testing.T) {
		m1 := map[int]string{}
		m1[1] = "english"
		m1[5] = "dub"
		m2 := map[int]string{}
		m2[5] = "dub"
		m2[1] = "english"
		roots := []arr.RootFolder{{ID: 2, Path: "/tv"}, {ID: 1, Path: "/media/tv"}}
		a := sonarrMetadataDigest(m1, roots)
		b := sonarrMetadataDigest(m2, []arr.RootFolder{{ID: 1, Path: "/media/tv"}, {ID: 2, Path: "/tv"}})
		if a != b {
			t.Errorf("digest changed on map/slice reordering: %q vs %q", a, b)
		}
	})

	t.Run("tag label change alters digest", func(t *testing.T) {
		a := sonarrMetadataDigest(map[int]string{1: "english"}, nil)
		b := sonarrMetadataDigest(map[int]string{1: "polish"}, nil)
		if a == b {
			t.Error("digest unchanged after tag label change")
		}
	})

	t.Run("tag id change alters digest", func(t *testing.T) {
		a := sonarrMetadataDigest(map[int]string{1: "english"}, nil)
		b := sonarrMetadataDigest(map[int]string{2: "english"}, nil)
		if a == b {
			t.Error("digest unchanged after tag id change")
		}
	})

	t.Run("added tag alters digest", func(t *testing.T) {
		a := sonarrMetadataDigest(map[int]string{1: "english"}, nil)
		b := sonarrMetadataDigest(map[int]string{1: "english", 2: "dub"}, nil)
		if a == b {
			t.Error("digest unchanged after adding a tag")
		}
	})

	t.Run("root path change alters digest", func(t *testing.T) {
		a := sonarrMetadataDigest(nil, []arr.RootFolder{{ID: 1, Path: "/media/tv"}})
		b := sonarrMetadataDigest(nil, []arr.RootFolder{{ID: 1, Path: "/media/series"}})
		if a == b {
			t.Error("digest unchanged after root path change")
		}
	})

	t.Run("root free space and accessibility change do not alter digest", func(t *testing.T) {
		a := sonarrMetadataDigest(nil, []arr.RootFolder{{ID: 1, Path: "/media/tv", Accessible: true, FreeSpace: 1 << 40}})
		b := sonarrMetadataDigest(nil, []arr.RootFolder{{ID: 1, Path: "/media/tv", Accessible: false, FreeSpace: 0}})
		if a != b {
			t.Errorf("digest changed on volatile root fields: %q vs %q", a, b)
		}
	})

	t.Run("root id change alters digest", func(t *testing.T) {
		a := sonarrMetadataDigest(nil, []arr.RootFolder{{ID: 1, Path: "/media/tv"}})
		b := sonarrMetadataDigest(nil, []arr.RootFolder{{ID: 2, Path: "/media/tv"}})
		if a == b {
			t.Error("digest unchanged after root id change")
		}
	})

	t.Run("empty vs non-empty differ", func(t *testing.T) {
		empty := sonarrMetadataDigest(nil, nil)
		withTag := sonarrMetadataDigest(map[int]string{1: "x"}, nil)
		withRoot := sonarrMetadataDigest(nil, []arr.RootFolder{{ID: 1, Path: "/x"}})
		if empty == withTag || empty == withRoot || withTag == withRoot {
			t.Errorf("distinct metadata produced equal digests: empty=%q tag=%q root=%q", empty, withTag, withRoot)
		}
	})
}

func baseFingerprintSeries() arr.Series {
	return arr.Series{
		ID:            7,
		Title:         "The Expanse",
		TitleSlug:     "the-expanse",
		OriginalTitle: "The Expanse Orig",
		Translations: []arr.Translation{
			{Language: arr.Language{ID: 2, Name: "French"}, Title: "L'Expanse"},
			{Language: arr.Language{ID: 1, Name: "English"}, Title: "The Expanse"},
		},
		Year:             2015,
		TvdbID:           280619,
		ImdbID:           "tt3230854",
		Path:             "/media/tv/The Expanse",
		Monitored:        true,
		OriginalLanguage: arr.Language{ID: 1, Name: "English"},
		Tags:             []int{5, 1, 3},
	}
}

func TestSonarrSeriesFingerprint(t *testing.T) {
	t.Run("empty series is stable", func(t *testing.T) {
		a := sonarrSeriesFingerprint(arr.Series{})
		b := sonarrSeriesFingerprint(arr.Series{})
		if a != b {
			t.Errorf("empty series digest unstable: %q vs %q", a, b)
		}
		if len(a) != 64 {
			t.Errorf("digest length = %d, want 64 hex chars", len(a))
		}
		if _, err := hex.DecodeString(a); err != nil {
			t.Errorf("digest %q is not hex: %v", a, err)
		}
	})

	t.Run("same series same digest", func(t *testing.T) {
		a := sonarrSeriesFingerprint(baseFingerprintSeries())
		b := sonarrSeriesFingerprint(baseFingerprintSeries())
		if a != b {
			t.Errorf("digest differs for identical series: %q vs %q", a, b)
		}
	})

	t.Run("reordered tags and translations do not alter digest", func(t *testing.T) {
		base := baseFingerprintSeries()
		reordered := base
		reordered.Tags = []int{1, 3, 5}
		reordered.Translations = []arr.Translation{base.Translations[1], base.Translations[0]}
		if got, want := sonarrSeriesFingerprint(reordered), sonarrSeriesFingerprint(base); got != want {
			t.Errorf("digest changed on reordered tags/translations: %q vs %q", got, want)
		}
	})

	t.Run("split transcriptions and tags order", func(t *testing.T) {
		base := baseFingerprintSeries()
		withExtraOrder := base
		withExtraOrder.Tags = []int{3, 1, 5}
		withExtraOrder.Translations = []arr.Translation{
			{Language: arr.Language{ID: 1, Name: "English"}, Title: "The Expanse"},
			{Language: arr.Language{ID: 2, Name: "French"}, Title: "L'Expanse"},
		}
		if got, want := sonarrSeriesFingerprint(withExtraOrder), sonarrSeriesFingerprint(base); got != want {
			t.Errorf("digest changed on translated reorder: %q vs %q", got, want)
		}
	})

	changes := []struct {
		name   string
		mutate func(*arr.Series)
	}{
		{"id", func(s *arr.Series) { s.ID++ }},
		{"title", func(s *arr.Series) { s.Title += "!" }},
		{"title slug", func(s *arr.Series) { s.TitleSlug += "-x" }},
		{"original title", func(s *arr.Series) { s.OriginalTitle += "!" }},
		{"year", func(s *arr.Series) { s.Year++ }},
		{"tvdb id", func(s *arr.Series) { s.TvdbID++ }},
		{"imdb id", func(s *arr.Series) { s.ImdbID += "9" }},
		{"path", func(s *arr.Series) { s.Path += "/x" }},
		{"monitored", func(s *arr.Series) { s.Monitored = !s.Monitored }},
		{"original language name", func(s *arr.Series) { s.OriginalLanguage.Name = "Polish" }},
		{"tags", func(s *arr.Series) { s.Tags = append(s.Tags, 9) }},
		{"translation title", func(s *arr.Series) { s.Translations[0].Title = "Changed" }},
		{"translation language", func(s *arr.Series) { s.Translations[0].Language.Name = "German" }},
		{"translation language id", func(s *arr.Series) { s.Translations[0].Language.ID = 99 }},
	}
	for _, tc := range changes {
		t.Run("change "+tc.name+" alters digest", func(t *testing.T) {
			base := baseFingerprintSeries()
			changed := baseFingerprintSeries()
			tc.mutate(&changed)
			if a, b := sonarrSeriesFingerprint(base), sonarrSeriesFingerprint(changed); a == b {
				t.Errorf("digest unchanged after %s change", tc.name)
			}
		})
	}

	t.Run("field boundary collision avoided", func(t *testing.T) {
		a := arr.Series{Title: "ab"}
		b := arr.Series{Title: "a", OriginalTitle: "b"}
		if sonarrSeriesFingerprint(a) == sonarrSeriesFingerprint(b) {
			t.Error("digest collides for shifted field boundaries")
		}
	})
}

func TestSelectSonarrSeries(t *testing.T) {
	show := func(id int, title string) arr.Series {
		return arr.Series{
			ID:               id,
			Title:            title,
			TitleSlug:        strings.ToLower(title),
			Year:             2000 + id,
			TvdbID:           1000 + id,
			Path:             "/media/tv/" + title,
			Monitored:        true,
			OriginalLanguage: arr.Language{ID: 1, Name: "English"},
			Tags:             []int{1},
		}
	}
	fp := func(s arr.Series) string { return sonarrSeriesFingerprint(s) }

	t.Run("deleted new metadata and history union", func(t *testing.T) {
		same1 := show(1, "Same One")
		same4 := show(4, "Same Four")
		same5 := show(5, "Same Five")
		old2 := show(2, "Old Two")
		changed2 := show(2, "New Two")
		new3 := show(3, "New Three")
		deleted9 := show(9, "Gone Nine")

		// Current list deliberately out of id order to prove deterministic sorting.
		current := []arr.Series{same5, same1, changed2, new3, same4}
		known := map[int64]string{
			1: fp(same1),
			2: fp(old2),
			4: fp(same4),
			5: fp(same5),
			9: fp(deleted9),
		}
		history := map[int64]struct{}{4: {}, 5: {}, 99: {}}

		changed, deleted, fingerprints := selectSonarrSeries(current, known, history)
		if got := sortedSeriesIDs(changed); !reflect.DeepEqual(got, []int64{2, 3, 4, 5}) {
			t.Fatalf("changed = %v, want [2 3 4 5]", got)
		}
		if !sort.SliceIsSorted(changed, func(i, j int) bool { return changed[i].ID < changed[j].ID }) {
			t.Error("changed is not sorted by id ascending")
		}
		if got := changed[0]; got.Title != "New Two" {
			t.Errorf("changed[0] = %+v, want changed series 2", got)
		}
		if !reflect.DeepEqual(deleted, []int64{9}) {
			t.Errorf("deleted = %v, want [9]", deleted)
		}
		wantKeys := []int64{1, 2, 3, 4, 5}
		gotKeys := make([]int64, 0, len(fingerprints))
		for id := range fingerprints {
			gotKeys = append(gotKeys, id)
		}
		sort.Slice(gotKeys, func(i, j int) bool { return gotKeys[i] < gotKeys[j] })
		if !reflect.DeepEqual(gotKeys, wantKeys) {
			t.Errorf("fingerprint keys = %v, want %v", gotKeys, wantKeys)
		}
		if fingerprints[2] != fp(changed2) {
			t.Error("fingerprint for changed series 2 is not the current fingerprint")
		}
		if _, ok := fingerprints[9]; ok {
			t.Error("deleted series 9 unexpectedly appears in fingerprints")
		}
	})

	t.Run("empty current known and history", func(t *testing.T) {
		changed, deleted, fingerprints := selectSonarrSeries(nil, nil, nil)
		if len(changed) != 0 || len(deleted) != 0 || len(fingerprints) != 0 {
			t.Fatalf("got changed=%v deleted=%v fingerprints=%v, want all empty", changed, deleted, fingerprints)
		}
		if changed == nil || deleted == nil || fingerprints == nil {
			t.Errorf("nil empty results: changed=%v deleted=%v fingerprints=%v", changed, deleted, fingerprints)
		}
	})

	t.Run("empty current list deletes every known series sorted", func(t *testing.T) {
		known := map[int64]string{
			4: fp(show(4, "Four")),
			2: fp(show(2, "Two")),
			7: fp(show(7, "Seven")),
		}
		changed, deleted, fingerprints := selectSonarrSeries(nil, known, map[int64]struct{}{2: {}})
		if len(changed) != 0 {
			t.Errorf("changed = %v, want empty", changed)
		}
		if !reflect.DeepEqual(deleted, []int64{2, 4, 7}) {
			t.Errorf("deleted = %v, want [2 4 7]", deleted)
		}
		if len(fingerprints) != 0 {
			t.Errorf("fingerprints = %v, want empty", fingerprints)
		}
	})

	t.Run("unchanged fingerprints stay unselected", func(t *testing.T) {
		a := show(1, "One")
		b := show(2, "Two")
		known := map[int64]string{1: fp(a), 2: fp(b)}
		changed, deleted, fingerprints := selectSonarrSeries([]arr.Series{a, b}, known, nil)
		if len(changed) != 0 {
			t.Errorf("changed = %v, want empty", changed)
		}
		if len(deleted) != 0 {
			t.Errorf("deleted = %v, want empty", deleted)
		}
		if len(fingerprints) != 2 {
			t.Errorf("fingerprints = %v, want 2 entries", fingerprints)
		}
	})

	t.Run("materializes history series that had no known state", func(t *testing.T) {
		a := show(1, "One")
		changed, deleted, _ := selectSonarrSeries([]arr.Series{a}, map[int64]string{}, map[int64]struct{}{1: {}})
		if len(changed) != 1 || changed[0].ID != 1 {
			t.Errorf("changed = %v, want series 1", changed)
		}
		if len(deleted) != 0 {
			t.Errorf("deleted = %v, want empty", deleted)
		}
	})
}
