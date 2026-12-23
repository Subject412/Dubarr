package dashboard

import (
	"reflect"
	"testing"

	"github.com/Subject412/dubarr/backend/internal/store"
)

func movieCoverageRow(instanceID int64, original string, audio []string, monitored bool) store.DashboardCoverageRow {
	return store.DashboardCoverageRow{
		ArrInstanceID:        instanceID,
		MediaType:            "movie",
		OriginalLanguageISO2: original,
		AudioLanguages:       audio,
		Monitored:            monitored,
	}
}

func episodeCoverageRow(instanceID, seriesID int64, original string, audio []string, monitored bool) store.DashboardCoverageRow {
	return store.DashboardCoverageRow{
		ArrInstanceID:        instanceID,
		MediaType:            "episode",
		SeriesID:             seriesID,
		OriginalLanguageISO2: original,
		AudioLanguages:       audio,
		Monitored:            monitored,
	}
}

func TestNormalizeTargetLanguages(t *testing.T) {
	got := normalizeTargetLanguages([]string{"pl", "POL", "org", "zz", "", "all", "pl", "ORG", "de"})
	want := []string{"pl", "org", "de"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("normalizeTargetLanguages = %v, want %v", got, want)
	}
	empty := normalizeTargetLanguages(nil)
	if empty == nil || len(empty) != 0 {
		t.Errorf("normalizeTargetLanguages(nil) = %#v, want non-nil empty", empty)
	}
}

func TestAggregateCoverageMovies(t *testing.T) {
	const instanceID = 1
	cases := []struct {
		name         string
		targets      []string
		original     string
		audio        []string
		monitored    bool
		visibility   Visibility
		want         Coverage
		wantInstance bool
	}{
		{
			name:    "wanted concrete and org present, one dub",
			targets: []string{"pl", "org"}, original: "ja", audio: []string{"ja", "pl"},
			monitored: true, visibility: Visibility{ShowMovies: true},
			want:         Coverage{Titles: 1, WithDub: 1, MissingWanted: 0, MissingByLanguage: []LanguageCount{}},
			wantInstance: true,
		},
		{
			name:    "original only is missing the dub language",
			targets: []string{"pl", "org"}, original: "ja", audio: []string{"ja"},
			monitored: true, visibility: Visibility{ShowMovies: true},
			want: Coverage{Titles: 1, WithDub: 0, MissingWanted: 1,
				MissingByLanguage: []LanguageCount{{Language: "pl", Titles: 1}}},
			wantInstance: true,
		},
		{
			name:    "org target is not a dub itself",
			targets: []string{"org"}, original: "ja", audio: []string{"ja"},
			monitored: true, visibility: Visibility{ShowMovies: true},
			want:         Coverage{Titles: 1, WithDub: 0, MissingWanted: 0, MissingByLanguage: []LanguageCount{}},
			wantInstance: true,
		},
		{
			name:    "unknown original counts any wanted language as dub",
			targets: []string{"pl"}, original: "", audio: []string{"pl"},
			monitored: true, visibility: Visibility{ShowMovies: true},
			want:         Coverage{Titles: 1, WithDub: 1, MissingWanted: 0, MissingByLanguage: []LanguageCount{}},
			wantInstance: true,
		},
		{
			name:    "empty or unknown target audio lacks every wanted language",
			targets: []string{"pl", "de"}, original: "ja", audio: []string{"und", "zz"},
			monitored: true, visibility: Visibility{ShowMovies: true},
			want: Coverage{Titles: 1, WithDub: 0, MissingWanted: 1,
				MissingByLanguage: []LanguageCount{
					{Language: "de", Titles: 1},
					{Language: "pl", Titles: 1},
				}},
			wantInstance: true,
		},
		{
			name:    "duplicate and unknown target tokens collapse",
			targets: []string{"pl", "de", "pl", "zz"}, original: "ja", audio: []string{"pl", "zzz", ""},
			monitored: true, visibility: Visibility{ShowMovies: true},
			want: Coverage{Titles: 1, WithDub: 1, MissingWanted: 1,
				MissingByLanguage: []LanguageCount{{Language: "de", Titles: 1}}},
			wantInstance: true,
		},
		{
			name:    "empty policy populates titles only",
			targets: []string{}, original: "ja", audio: []string{"pl"},
			monitored: true, visibility: Visibility{ShowMovies: true},
			want:         Coverage{Titles: 1, WithDub: 0, MissingWanted: 0, MissingByLanguage: []LanguageCount{}},
			wantInstance: true,
		},
		{
			name:    "unmonitored movie hidden by default",
			targets: []string{"pl"}, original: "ja", audio: []string{"pl"},
			monitored: false, visibility: Visibility{ShowMovies: false},
			wantInstance: false,
		},
		{
			name:    "unmonitored movie shown when enabled",
			targets: []string{"pl"}, original: "ja", audio: []string{"pl"},
			monitored: false, visibility: Visibility{ShowMovies: true},
			want:         Coverage{Titles: 1, WithDub: 1, MissingWanted: 0, MissingByLanguage: []LanguageCount{}},
			wantInstance: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := []store.DashboardCoverageRow{
				movieCoverageRow(instanceID, tc.original, tc.audio, tc.monitored),
			}
			gotMap := aggregateCoverage(rows, tc.targets, tc.visibility)
			got, ok := gotMap[instanceID]
			if !tc.wantInstance {
				if ok {
					t.Fatalf("coverage = %+v, want no entry for hidden title", got)
				}
				return
			}
			if !ok {
				t.Fatalf("instance coverage missing from %+v", gotMap)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("coverage = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestAggregateCoverageSeries(t *testing.T) {
	const instanceID = 1
	targets := []string{"pl", "org"}

	t.Run("any episode dub and at least one missing counts title once", func(t *testing.T) {
		rows := []store.DashboardCoverageRow{
			episodeCoverageRow(instanceID, 10, "ja", []string{"ja"}, true),
			episodeCoverageRow(instanceID, 10, "ja", []string{"pl", "ja"}, true),
			episodeCoverageRow(instanceID, 10, "ja", []string{"ja"}, true),
		}
		got := aggregateCoverage(rows, targets, Visibility{ShowEpisodes: true})[instanceID]
		want := Coverage{
			Titles:            1,
			WithDub:           1,
			MissingWanted:     1,
			MissingByLanguage: []LanguageCount{{Language: "pl", Titles: 1}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("coverage = %+v, want %+v", got, want)
		}
	})

	t.Run("series with no listed episode contributes titles only", func(t *testing.T) {
		rows := []store.DashboardCoverageRow{
			episodeCoverageRow(instanceID, 10, "ja", []string{"ja"}, true),
			episodeCoverageRow(instanceID, 11, "ja", []string{"pl"}, false),
		}
		got := aggregateCoverage(rows, targets, Visibility{ShowEpisodes: false})[instanceID]
		want := Coverage{
			Titles:            2,
			WithDub:           0,
			MissingWanted:     1,
			MissingByLanguage: []LanguageCount{{Language: "pl", Titles: 1}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("hidden coverage = %+v, want %+v", got, want)
		}

		// Showing the unmonitored episode lists it: series 11 now has a dub
		// (pl) but still lacks its original ja, while series 10 still lacks pl.
		got = aggregateCoverage(rows, targets, Visibility{ShowEpisodes: true})[instanceID]
		want = Coverage{
			Titles:        2,
			WithDub:       1,
			MissingWanted: 2,
			MissingByLanguage: []LanguageCount{
				{Language: "ja", Titles: 1},
				{Language: "pl", Titles: 1},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("shown coverage = %+v, want %+v", got, want)
		}
	})

	t.Run("distinct series counted per missing language", func(t *testing.T) {
		rows := []store.DashboardCoverageRow{
			episodeCoverageRow(instanceID, 20, "ja", []string{"ja"}, true),
			episodeCoverageRow(instanceID, 20, "ja", []string{"ja"}, true),
			episodeCoverageRow(instanceID, 21, "ja", []string{"ja"}, true),
		}
		got := aggregateCoverage(rows, []string{"pl"}, Visibility{ShowEpisodes: true})[instanceID]
		want := Coverage{
			Titles:            2,
			WithDub:           0,
			MissingWanted:     2,
			MissingByLanguage: []LanguageCount{{Language: "pl", Titles: 2}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("coverage = %+v, want %+v", got, want)
		}
	})

	t.Run("empty policy and null series id", func(t *testing.T) {
		rows := []store.DashboardCoverageRow{
			episodeCoverageRow(instanceID, 30, "ja", []string{"pl"}, true),
			episodeCoverageRow(instanceID, 0, "ja", []string{"pl"}, true),
		}
		got := aggregateCoverage(rows, []string{}, Visibility{ShowEpisodes: true})[instanceID]
		want := Coverage{Titles: 1, WithDub: 0, MissingWanted: 0, MissingByLanguage: []LanguageCount{}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("coverage = %+v, want %+v", got, want)
		}
	})
}

func TestAggregateCoverageMultipleInstances(t *testing.T) {
	rows := []store.DashboardCoverageRow{
		movieCoverageRow(1, "ja", []string{"ja", "pl"}, true),
		episodeCoverageRow(2, 5, "ja", []string{"ja"}, true),
	}
	got := aggregateCoverage(rows, []string{"pl", "org"}, Visibility{ShowMovies: true, ShowEpisodes: true})
	if len(got) != 2 {
		t.Fatalf("instances = %d, want 2 (%+v)", len(got), got)
	}
	if got[1].WithDub != 1 || got[1].MissingWanted != 0 {
		t.Errorf("instance 1 = %+v", got[1])
	}
	if got[2].WithDub != 0 || got[2].MissingWanted != 1 {
		t.Errorf("instance 2 = %+v", got[2])
	}
}
