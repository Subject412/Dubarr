package extract

import (
	"context"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/probe"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// TestIngestTagsTheArchivedLanguageAndTitle pins #324: both archive paths
// write the selected track's ISO 639-2/B language code and its display name as
// the stream title. The values come from the approved language, so a source
// whose own tag and release name say English is still archived as the Polish
// track the operator chose — the filename is never read.
func TestIngestTagsTheArchivedLanguageAndTitle(t *testing.T) {
	tool(t, "ffmpeg")
	tool(t, "ffprobe")
	tool(t, "mkvmerge")

	// The source track is tagged English and the release name says ENGLISH;
	// the approval names Polish and confirmed it.
	selections := []store.ImportTrackSelection{{
		StreamIndex:       0,
		LangISO2:          "pol",
		ProbedLangISO2:    "eng",
		LanguageConfirmed: true,
		Mux:               true,
		TrackRole:         store.TrackRoleArchival,
	}}
	want, ok := probe.ParseLanguage("pol")
	if !ok {
		t.Fatal("probe.ParseLanguage(pol) = false, want the table entry")
	}

	cases := []struct {
		name  string
		build func(t *testing.T, dir string) string
	}{
		{
			name: "matroska",
			build: func(t *testing.T, dir string) string {
				return buildAudioSource(t, dir, "Movie 2021 ENGLISH 1080p.mkv",
					testSourceTrack{lang: "eng", seconds: 0.5, channels: 2})
			},
		},
		{
			name: "ffmpeg",
			build: func(t *testing.T, dir string) string {
				return buildMP4Source(t, dir, "Movie 2021 ENGLISH 1080p.mp4", "eng", 0.5, 2)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			var captured []StagedTrack
			w := h.workerWithTranscoder(t, &fakeTranscoder{available: true},
				func(_ context.Context, _ store.ImportExtractionJob, tracks []StagedTrack) error {
					captured = tracks
					return nil
				})
			source := tc.build(t, t.TempDir())
			id := h.seedApproved(source, selections)
			if processed, err := w.ProcessOnce(h.ctx); err != nil || !processed {
				t.Fatalf("ProcessOnce = (%v, %v), want (true, nil)", processed, err)
			}
			if status, msg := h.status(id); status != "completed" || msg != "" {
				t.Fatalf("status = %q err %q, want completed", status, msg)
			}
			if len(captured) != 1 {
				t.Fatalf("staged tracks = %d, want 1", len(captured))
			}
			if captured[0].Language != want.Code {
				t.Errorf("staged language = %q, want %q", captured[0].Language, want.Code)
			}

			info, err := h.worker.prober.Probe(h.ctx, captured[0].Path)
			if err != nil {
				t.Fatalf("probe staged file: %v", err)
			}
			if len(info.Tracks) != 1 {
				t.Fatalf("staged file has %d audio tracks, want 1", len(info.Tracks))
			}
			got := info.Tracks[0]
			if got.LanguageISO2B != want.ISO2B {
				t.Errorf("archived language tag = %q, want the database lang_iso3 %q",
					got.LanguageISO2B, want.ISO2B)
			}
			if got.Title != want.Name {
				t.Errorf("archived title = %q, want %q", got.Title, want.Name)
			}
		})
	}
}

// TestZeroLanguageTagsUndInsteadOfTheSourceTag pins the tag writer's invariant:
// the ffmpeg path is a stream copy, so a zero language must state "und" rather
// than inherit the source's English tag. The approved row cannot be und (the
// vault writer refuses it), so the builder is driven directly rather than
// through selectTracks.
func TestZeroLanguageTagsUndInsteadOfTheSourceTag(t *testing.T) {
	tool(t, "ffmpeg")
	tool(t, "ffprobe")

	h := newHarness(t)
	source := buildMP4Source(t, t.TempDir(), "Movie 2021 ENGLISH 1080p.mp4", "eng", 0.5, 2)
	media, err := h.worker.prober.Probe(h.ctx, source)
	if err != nil || len(media.Tracks) != 1 {
		t.Fatalf("probe source = (%+v, %v), want one audio track", media, err)
	}
	if got := media.Tracks[0]; got.LanguageISO2B != "eng" {
		t.Fatalf("source language = %q, want the eng tag this test must not inherit", got.LanguageISO2B)
	}

	outputs, _, err := h.worker.extractWithFFmpeg(h.ctx, source, t.TempDir(), "Zero", media,
		[]selectedTrack{{Track: media.Tracks[0], Language: "und"}}, map[int]time.Duration{})
	if err != nil {
		t.Fatalf("extractWithFFmpeg: %v", err)
	}
	if len(outputs) != 1 {
		t.Fatalf("outputs = %d, want 1", len(outputs))
	}
	info, err := h.worker.prober.Probe(h.ctx, outputs[0])
	if err != nil {
		t.Fatalf("probe staged file: %v", err)
	}
	if len(info.Tracks) != 1 {
		t.Fatalf("staged file has %d audio tracks, want 1", len(info.Tracks))
	}
	got := info.Tracks[0]
	if got.LanguageISO2B != "und" {
		t.Errorf("archived language tag = %q, want und (never the source's eng)", got.LanguageISO2B)
	}
	if got.Title != "" {
		t.Errorf("archived title = %q, want no invented title", got.Title)
	}
}
