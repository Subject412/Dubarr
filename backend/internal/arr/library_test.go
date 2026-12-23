package arr_test

import (
	"context"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arr"
	"github.com/Subject412/dubarr/backend/internal/arr/arrmock"
)

// TestSonarrEpisodeAirDateDecoded pins the air-date mirror input: the JSON
// airDate field decodes, NormalizedAirDate prefers its date prefix, and
// airDateUtc is the fallback. Malformed or absent dates stay empty.
func TestSonarrEpisodeAirDateDecoded(t *testing.T) {
	ctx := context.Background()
	srv := arrmock.New(arrmock.Sonarr, "", arrmock.Fixtures{
		Series: []arrmock.Series{{ID: 3, Title: "The Smurfs", Year: 1981}},
		Episodes: []arrmock.Episode{
			{
				ID: 1, SeriesID: 3, SeasonNumber: 1, EpisodeNumber: 1,
				AirDate: "1981-09-12T00:00:00.000Z", AirDateUTC: "1981-09-20T00:00:00Z",
			},
			{
				ID: 2, SeriesID: 3, SeasonNumber: 1, EpisodeNumber: 2,
				AirDate: " 1981-09-13 ", AirDateUTC: "1981-09-21T00:00:00Z",
			},
			{
				ID: 3, SeriesID: 3, SeasonNumber: 1, EpisodeNumber: 3,
				AirDateUTC: "1981-09-14T00:00:00Z",
			},
			{
				ID: 4, SeriesID: 3, SeasonNumber: 1, EpisodeNumber: 4,
				AirDate: "not-a-date", AirDateUTC: "1981-09-15T00:00:00Z",
			},
			{
				ID: 5, SeriesID: 3, SeasonNumber: 1, EpisodeNumber: 5,
				AirDate: "1981-09", AirDateUTC: "",
			},
		},
	})
	defer srv.Close()

	client, err := arr.NewSonarrClient(srv.URL, srv.APIKey(), 2*time.Second)
	if err != nil {
		t.Fatalf("NewSonarrClient: %v", err)
	}
	episodes, err := client.Episodes(ctx, 3)
	if err != nil {
		t.Fatalf("Episodes: %v", err)
	}
	if len(episodes) != 5 {
		t.Fatalf("got %d episodes, want 5", len(episodes))
	}
	cases := []struct {
		id   int
		raw  string
		want string
	}{
		{1, "1981-09-12T00:00:00.000Z", "1981-09-12"},
		{2, " 1981-09-13 ", "1981-09-13"},
		{3, "", "1981-09-14"},
		{4, "not-a-date", "1981-09-15"},
		{5, "1981-09", ""},
	}
	for _, tc := range cases {
		var episode arr.Episode
		for _, ep := range episodes {
			if ep.ID == tc.id {
				episode = ep
				break
			}
		}
		if episode.ID != tc.id {
			t.Fatalf("episode %d missing from client result", tc.id)
		}
		if episode.AirDate != tc.raw {
			t.Errorf("episode %d AirDate = %q, want %q", tc.id, episode.AirDate, tc.raw)
		}
		if got := episode.NormalizedAirDate(); got != tc.want {
			t.Errorf("episode %d NormalizedAirDate = %q, want %q", tc.id, got, tc.want)
		}
	}
}
