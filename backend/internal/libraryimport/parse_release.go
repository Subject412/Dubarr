// Shared release parsing for auto-match and identify.
//
// Both paths ask arr's own parser to read a release name. Sonarr can do
// better when the name lacks an episode coordinate: the same parse route
// accepts the file path and parses the folder name. The fallback is optional
// and best-effort — Radarr has no path parse, and a failed or coordinate-less
// path parse keeps the title-only verdict rather than failing the row.
package libraryimport

import (
	"context"
	"log/slog"
	"strings"

	"github.com/Subject412/dubarr/backend/internal/arr"
)

// pathParser is the optional path-parse surface a Sonarr client implements.
// Radarr clients do not satisfy it, so they never receive a path call.
type pathParser interface {
	ParsePath(ctx context.Context, title, path string) (arr.ParseResult, error)
}

// parseRelease parses one release title and, for a Sonarr parser whose
// title-only parse returned no coordinates while a source path is available,
// retries with Sonarr's path parse. A path parse error or a result without
// coordinates keeps the title-only verdict.
func parseRelease(ctx context.Context, p parser, title, path string) (arr.ParseResult, error) {
	parsed, err := p.Parse(ctx, title)
	if err != nil {
		return parsed, err
	}
	if len(parsed.SeasonNumbers) != 0 || len(parsed.EpisodeNumbers) != 0 {
		return parsed, nil
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return parsed, nil
	}
	pp, ok := p.(pathParser)
	if !ok {
		return parsed, nil
	}
	pathParsed, pathErr := pp.ParsePath(ctx, title, path)
	if pathErr != nil {
		slog.Default().Debug("library-import: path parse failed, keeping title-only verdict",
			"component", "library-import", "path", path, "error", pathErr)
		return parsed, nil
	}
	if len(pathParsed.SeasonNumbers) == 0 && len(pathParsed.EpisodeNumbers) == 0 {
		return parsed, nil
	}
	return pathParsed, nil
}
