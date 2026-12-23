package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestVaultTrackByID(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()

	season, episode := 1, 2
	mediaID, err := s.EnsureVaultMedia(ctx, VaultMediaRecord{
		MediaType:  "series",
		Title:      "Show",
		FolderPath: "/vault/Show",
	})
	if err != nil {
		t.Fatalf("EnsureVaultMedia: %v", err)
	}
	id, err := s.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID:  mediaID,
		SeasonNumber:  &season,
		EpisodeNumber: &episode,
		GroupUUID:     "g",
		LangISO2:      "pl",
		LangISO3:      "pol",
		Variant:       "dubbing",
		FilePath:      "/vault/Show.S01E02.pl.mka",
		SHA256:        "abc",
		Codec:         "eac3",
		Channels:      "5.1",
		ChannelCount:  6,
		BitrateBPS:    640000,
		SampleRate:    48000,
		DurationMS:    1234,
	})
	if err != nil {
		t.Fatalf("RecordVaultTrack: %v", err)
	}

	rec, found, err := s.VaultTrackByID(ctx, id)
	if err != nil || !found {
		t.Fatalf("VaultTrackByID = (found=%v, err=%v)", found, err)
	}
	if rec.SeasonNumber == nil || *rec.SeasonNumber != 1 || rec.EpisodeNumber == nil || *rec.EpisodeNumber != 2 {
		t.Errorf("season/episode = %v/%v, want 1/2", rec.SeasonNumber, rec.EpisodeNumber)
	}
	if rec.FilePath != "/vault/Show.S01E02.pl.mka" || rec.SHA256 != "abc" || rec.LangISO3 != "pol" {
		t.Errorf("record = %+v", rec)
	}
	if rec.BitrateBPS != 640000 || rec.SampleRate != 48000 || rec.DurationMS != 1234 {
		t.Errorf("numeric fields = %+v", rec)
	}

	if _, found, err := s.VaultTrackByID(ctx, 4242); err != nil || found {
		t.Errorf("unknown id = (found=%v, err=%v), want (false, nil)", found, err)
	}
}

// TestRecordVaultTrackLosingMemberRaceReportsMemberExists covers the backstop
// after the pre-check: a writer that claims the member key between the read and
// the insert must still surface the typed collision, not the partial unique
// index's raw error.
func TestRecordVaultTrackLosingMemberRaceReportsMemberExists(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	mediaID := newVaultMedia(t, st.DB, "Race", "/vault/Race")

	loser := mustCreateVaultSet(t, st, VaultSetCreate{
		GroupUUID: "race-loser", VaultMediaID: mediaID,
	})
	winner := mustCreateVaultSet(t, st, VaultSetCreate{
		GroupUUID: "race-winner", VaultMediaID: mediaID,
	})

	// The hook runs after this call's pre-check found the key free; the winner
	// claims the same key before the insert below.
	beforeMemberInsert = func() {
		insertVaultSetMember(t, st, winner.ID, mediaID, nil, nil, "pl", "dubbing")
	}
	t.Cleanup(func() { beforeMemberInsert = nil })

	_, err = st.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID: mediaID, GroupUUID: "race-loser", LangISO2: "pl",
		Variant: "dubbing", FilePath: "/vault/race.pl.mka", SHA256: "sha-race",
		Codec: "eac3", Channels: "2.0", ChannelCount: 2, SetID: loser.ID,
	})
	if err == nil {
		t.Fatal("the losing RecordVaultTrack succeeded, want a member-exists error")
	}
	if !errors.Is(err, ErrVaultSetMemberExists) {
		t.Errorf("losing error = %v, want ErrVaultSetMemberExists", err)
	}
	for _, want := range []string{"pl/dubbing", fmt.Sprint(winner.ID)} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("losing error = %q, want it to name %q", err, want)
		}
	}
}

// TestVaultTrackByIDRoundTripsRoleAndProvenance pins the full-row reader: a
// reference row written with source provenance must read all three columns back,
// not just the ones the mux guard happens to look at today.
func TestVaultTrackByIDRoundTripsRoleAndProvenance(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	mediaID := newVaultMedia(t, s.DB, "Provenance", "/vault/Provenance")

	res, err := s.DB.Exec(`
		INSERT INTO audio_tracks
		    (vault_media_id, group_uuid, lang_iso2, variant, file_path, sha256,
		     codec, channels, channel_count, track_role, source_codec,
		     source_channel_count)
		VALUES (?, 'group-provenance', 'en', 'original', '/vault/en.mka', 'sha-en',
		        'opus', '2.0', 2, 'reference', 'flac', 8)`, mediaID)
	if err != nil {
		t.Fatalf("insert reference row: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("reference row id: %v", err)
	}

	rec, found, err := s.VaultTrackByID(ctx, id)
	if err != nil || !found {
		t.Fatalf("VaultTrackByID = (found=%v, err=%v)", found, err)
	}
	if rec.TrackRole != TrackRoleReference {
		t.Errorf("TrackRole = %q, want %q", rec.TrackRole, TrackRoleReference)
	}
	if rec.SourceCodec != "flac" || rec.SourceChannelCount != 8 {
		t.Errorf("source provenance = %q/%d, want flac/8", rec.SourceCodec, rec.SourceChannelCount)
	}
}

// TestRecordVaultTrackDefaultsRoleToArchival pins the ingest default: an unset
// role is archival with NULL provenance, and a reference row round-trips its
// role and source values through the writer.
func TestRecordVaultTrackDefaultsRoleToArchival(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()

	mediaID, err := s.EnsureVaultMedia(ctx, VaultMediaRecord{
		MediaType: "movie", Title: "Defaults", FolderPath: "/vault/Defaults",
	})
	if err != nil {
		t.Fatalf("EnsureVaultMedia: %v", err)
	}
	id, err := s.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID: mediaID, GroupUUID: "group-defaults", LangISO2: "pl",
		Variant: "dubbing", FilePath: "/vault/defaults.pl.mka", SHA256: "sha-defaults",
		Codec: "eac3", Channels: "2.0", ChannelCount: 2,
	})
	if err != nil {
		t.Fatalf("RecordVaultTrack (zero role): %v", err)
	}
	rec, found, err := s.VaultTrackByID(ctx, id)
	if err != nil || !found {
		t.Fatalf("VaultTrackByID = (found=%v, err=%v)", found, err)
	}
	if rec.TrackRole != TrackRoleArchival {
		t.Errorf("zero role read back as %q, want %q", rec.TrackRole, TrackRoleArchival)
	}
	if rec.SourceCodec != "" || rec.SourceChannelCount != 0 {
		t.Errorf("zero source read back as %q/%d, want empty", rec.SourceCodec, rec.SourceChannelCount)
	}
	var srcCodec sql.NullString
	var srcCount sql.NullInt64
	if err := s.DB.QueryRow(
		`SELECT source_codec, source_channel_count FROM audio_tracks WHERE id = ?`, id).
		Scan(&srcCodec, &srcCount); err != nil {
		t.Fatalf("read raw provenance: %v", err)
	}
	if srcCodec.Valid || srcCount.Valid {
		t.Errorf("zero source stored as %v/%v, want SQL NULL", srcCodec, srcCount)
	}

	refID, err := s.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID: mediaID, GroupUUID: "group-defaults", LangISO2: "en",
		Variant: "original", FilePath: "/vault/defaults.en.mka", SHA256: "sha-en",
		Codec: "opus", Channels: "2.0", ChannelCount: 2,
		TrackRole: TrackRoleReference, SourceCodec: "pcm_s16le", SourceChannelCount: 6,
	})
	if err != nil {
		t.Fatalf("RecordVaultTrack (reference): %v", err)
	}
	ref, _, err := s.VaultTrackByID(ctx, refID)
	if err != nil {
		t.Fatalf("VaultTrackByID reference: %v", err)
	}
	if ref.TrackRole != TrackRoleReference || ref.SourceCodec != "pcm_s16le" || ref.SourceChannelCount != 6 {
		t.Errorf("reference row = %q/%q/%d, want reference/pcm_s16le/6",
			ref.TrackRole, ref.SourceCodec, ref.SourceChannelCount)
	}
}

// TestRecordVaultTrackRejectsUnknownRole proves the writer refuses an unknown
// role before any SQL runs: nothing is inserted and the error names the value.
func TestRecordVaultTrackRejectsUnknownRole(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	mediaID := newVaultMedia(t, s.DB, "Unknown", "/vault/Unknown")

	_, err = s.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID: mediaID, GroupUUID: "group-unknown", LangISO2: "pl",
		Variant: "dubbing", FilePath: "/vault/unknown.pl.mka", SHA256: "sha-unknown",
		Codec: "eac3", Channels: "2.0", ChannelCount: 2, TrackRole: "bogus",
	})
	if err == nil {
		t.Fatal("RecordVaultTrack accepted an unknown role")
	}
	if !strings.Contains(err.Error(), "bogus") {
		t.Errorf("error = %q, want it to name the refused role", err)
	}
	var count int
	if err := s.DB.QueryRow(`SELECT count(*) FROM audio_tracks`).Scan(&count); err != nil {
		t.Fatalf("count audio_tracks: %v", err)
	}
	if count != 0 {
		t.Errorf("audio_tracks rows = %d, want 0 (refused before SQL)", count)
	}
}

// TestTrackRoleEffectiveAndValid pins the role vocabulary: only the zero value
// normalises (to archival), and Valid accepts exactly the two persisted values.
func TestTrackRoleEffectiveAndValid(t *testing.T) {
	cases := []struct {
		role     TrackRole
		want     TrackRole
		wantGood bool
	}{
		{"", TrackRoleArchival, false},
		{TrackRoleArchival, TrackRoleArchival, true},
		{TrackRoleReference, TrackRoleReference, true},
		{"bogus", "bogus", false},
	}
	for _, tc := range cases {
		if got := tc.role.Effective(); got != tc.want {
			t.Errorf("%q.Effective() = %q, want %q", tc.role, got, tc.want)
		}
		if got := tc.role.Valid(); got != tc.wantGood {
			t.Errorf("%q.Valid() = %v, want %v", tc.role, got, tc.wantGood)
		}
	}
}

// TestListVaultTracksForMaintenance covers the maintenance listing: archived
// and reference rows come back with their role and joined set state, and a
// legacy absolute path is still recognisable from FilePath.
func TestListVaultTracksForMaintenance(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()

	mediaID, err := s.EnsureVaultMedia(ctx, VaultMediaRecord{
		MediaType: "movie", Title: "Movie", TMDBID: 11,
	})
	if err != nil {
		t.Fatalf("EnsureVaultMedia: %v", err)
	}
	set, err := s.CreateVaultSet(ctx, VaultSetCreate{GroupUUID: "group-1", VaultMediaID: mediaID})
	if err != nil {
		t.Fatalf("CreateVaultSet: %v", err)
	}
	archivalID, err := s.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID: mediaID, GroupUUID: "group-1", LangISO2: "pl", LangISO3: "pol",
		Variant: "standard", FilePath: "movie.pl.mka", SHA256: "sha-a",
		Codec: "ac3", Channels: "5.1", ChannelCount: 6, SetID: set.ID,
	})
	if err != nil {
		t.Fatalf("RecordVaultTrack archival: %v", err)
	}
	referenceID, err := s.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID: mediaID, GroupUUID: "group-1", LangISO2: "en", LangISO3: "eng",
		Variant: "standard", FilePath: "movie.en.mka", SHA256: "sha-b",
		Codec: "aac", Channels: "2.0", ChannelCount: 2,
		TrackRole: TrackRoleReference, SourceCodec: "pcm_s16le", SourceChannelCount: 6,
		SetID: set.ID,
	})
	if err != nil {
		t.Fatalf("RecordVaultTrack reference: %v", err)
	}
	legacyID, err := s.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID: mediaID, GroupUUID: "legacy", LangISO2: "de", LangISO3: "ger",
		Variant: "standard", FilePath: "/old/absolute/movie.de.mka", SHA256: "sha-c",
		Codec: "ac3", Channels: "5.1", ChannelCount: 6,
	})
	if err != nil {
		t.Fatalf("RecordVaultTrack legacy: %v", err)
	}

	rows, err := s.ListVaultTracksForMaintenance(ctx)
	if err != nil {
		t.Fatalf("ListVaultTracksForMaintenance: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	byID := map[int64]VaultMaintenanceTrack{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	if got := byID[archivalID]; got.TrackRole != TrackRoleArchival || got.SetState != VaultSetActive ||
		got.SetID != set.ID || got.Channels != "5.1" || got.LangISO3 != "pol" {
		t.Errorf("archival row = %+v", got)
	}
	if got := byID[referenceID]; got.TrackRole != TrackRoleReference || got.SetState != VaultSetActive ||
		got.SourceCodec != "pcm_s16le" || got.SourceChannelCount != 6 {
		t.Errorf("reference row = %+v", got)
	}
	if got := byID[legacyID]; got.SetID != 0 || got.SetState != "" || !filepathIsAbs(got.FilePath) {
		t.Errorf("legacy row = %+v, want no set and an absolute stored path", got)
	}
}

func filepathIsAbs(path string) bool { return len(path) > 0 && path[0] == '/' }

// TestVaultTrackFilePathsByIDs covers the batched path read: every existing id
// is returned with its raw stored file_path (relative and empty preserved),
// duplicates are collapsed, unknown ids are absent, and a page larger than one
// bind chunk is answered whole.
func TestVaultTrackFilePathsByIDs(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()

	mediaID := newVaultMedia(t, s.DB, "Paths", "/vault/Paths")
	insertTrack := func(media int64, path string) int64 {
		t.Helper()
		res, err := s.DB.ExecContext(ctx,
			`INSERT INTO audio_tracks
			 (vault_media_id, group_uuid, lang_iso2, file_path, sha256, codec, channels, channel_count)
			 VALUES (?, 'g', 'pl', ?, 'sha', 'eac3', '5.1', 6)`, media, path)
		if err != nil {
			t.Fatalf("insert audio_track %q: %v", path, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatalf("audio_track id: %v", err)
		}
		return id
	}

	absPath := "/vault/Paths/abs.pl.mka"
	relPath := "relative/rel.pl.mka"
	absID := insertTrack(mediaID, absPath)
	relID := insertTrack(mediaID, relPath)
	emptyID := insertTrack(mediaID, "")

	got, err := s.VaultTrackFilePathsByIDs(ctx, []int64{absID, relID, emptyID, absID, 0, -1})
	if err != nil {
		t.Fatalf("VaultTrackFilePathsByIDs: %v", err)
	}
	want := map[int64]string{absID: absPath, relID: relPath, emptyID: ""}
	if len(got) != len(want) {
		t.Fatalf("paths = %+v, want %d entries", got, len(want))
	}
	for id, path := range want {
		value, ok := got[id]
		if !ok || value != path {
			t.Errorf("path[%d] = (%q, present=%v), want %q", id, value, ok, path)
		}
	}

	got, err = s.VaultTrackFilePathsByIDs(ctx, []int64{absID, 999999})
	if err != nil {
		t.Fatalf("VaultTrackFilePathsByIDs with unknown id: %v", err)
	}
	if len(got) != 1 || got[absID] != absPath {
		t.Errorf("paths with unknown id = %+v, want only id %d", got, absID)
	}
	if _, ok := got[999999]; ok {
		t.Errorf("unknown id 999999 present in %+v", got)
	}

	for _, input := range [][]int64{nil, {}, {0, -1}} {
		got, err := s.VaultTrackFilePathsByIDs(ctx, input)
		if err != nil || got != nil {
			t.Errorf("VaultTrackFilePathsByIDs(%v) = (%+v, %v), want (nil, nil)", input, got, err)
		}
	}

	// More than one 300-id chunk: every id is answered, including the last
	// chunk and one duplicate appearing in both halves.
	const total = 305
	bulkMedia := newVaultMedia(t, s.DB, "Bulk", "/vault/Bulk")
	ids := make([]int64, 0, total)
	bulkWant := make(map[int64]string, total)
	for i := 0; i < total; i++ {
		path := fmt.Sprintf("/vault/Bulk/track-%03d.pl.mka", i)
		id := insertTrack(bulkMedia, path)
		ids = append(ids, id)
		bulkWant[id] = path
	}
	request := append(append([]int64{}, ids...), ids[0], 888888)
	got, err = s.VaultTrackFilePathsByIDs(ctx, request)
	if err != nil {
		t.Fatalf("VaultTrackFilePathsByIDs across chunks: %v", err)
	}
	if len(got) != len(bulkWant) {
		t.Fatalf("chunked paths = %d entries, want %d", len(got), len(bulkWant))
	}
	for id, path := range bulkWant {
		if value, ok := got[id]; !ok || value != path {
			t.Errorf("chunked path[%d] = (%q, present=%v), want %q", id, value, ok, path)
		}
	}
	if _, ok := got[888888]; ok {
		t.Errorf("unknown chunked id 888888 present in result")
	}
}

// TestVaultTrackFilePathsByIDsEmptyInputSkipsQuery proves empty or non-positive
// input returns a nil map without touching the database: the handle is closed
// before the call, so any query would surface an error.
func TestVaultTrackFilePathsByIDsEmptyInputSkipsQuery(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	ctx := context.Background()
	for _, input := range [][]int64{nil, {}, {0}, {-7, 0}} {
		got, err := s.VaultTrackFilePathsByIDs(ctx, input)
		if err != nil || got != nil {
			t.Errorf("VaultTrackFilePathsByIDs(%v) on closed store = (%+v, %v), want (nil, nil)", input, got, err)
		}
	}
}

// TestVaultTrackFilePathsByIDsWrapsReadError proves a database read failure is
// surfaced with the store context rather than swallowed.
func TestVaultTrackFilePathsByIDsWrapsReadError(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got, err := s.VaultTrackFilePathsByIDs(context.Background(), []int64{1})
	if err == nil {
		t.Fatalf("VaultTrackFilePathsByIDs on closed store = (%+v, nil), want an error", got)
	}
	if !strings.Contains(err.Error(), "read vault track file paths") {
		t.Errorf("error = %q, want it to name the vault track path read", err)
	}
}
