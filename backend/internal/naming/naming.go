// Package naming owns Dubarr's fixed vault filename contract.
//
// Dubarr names audio tracks, not releases. A vault file has exactly one
// canonical basename:
//
//	Movie:   <Title> (<Year>) [tmdb-<id>] [imdb-<id>] [<Variant>] [<Role>].<lang>.mka
//	Episode: <Title> - S<Season:00>E<Episode:00> [tvdb-<id>] [imdb-<id>] [<Variant>] [<Role>].<lang>.mka
//
// The year and IMDb brackets are optional (omitted when unknown); the primary
// id, variant, role and two-letter language suffix are mandatory. [Render]
// produces the stem without ".<lang>.mka"; [VaultPath] is the only function
// that appends the language suffix and container extension. [Parse] is the
// strict inverse: it accepts a basename only when re-rendering the parsed
// values reproduces it byte-for-byte.
//
// The cleaning rules are adapted from Sonarr's
// NzbDrone.Core/Organizer/{FileNameBuilder,FileNameValidationService} and
// Radarr's Organizer/FileNameBuilder — the behaviours, not the classes: Linux is
// the only supported platform (ADR-0016), but a vault is routinely shared over
// SMB, so Windows-reserved names are still refused.
//
// The other direction is [FilenameIDs]: an arr-style *release* name carries the
// same ids as `{tmdb-808}`/`[tmdb-808]` tokens, and reading them is how a source
// file proves its identity without asking an arr to parse it.
package naming

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	// MaxStemBytes caps one rendered file name. Over-length is a rendered-plan
	// error, never a silent truncation: a truncated name can silently collide
	// with a different track.
	MaxStemBytes = 200

	// MaxPathBytes caps the whole destination path, for the same reason and
	// with room for an SMB share's own prefix.
	MaxPathBytes = 3800

	// VaultSuffix is the container extension every vault file carries.
	VaultSuffix = ".mka"
)

const (
	mediaTypeMovie  = "movie"
	mediaTypeSeries = "series"
)

// Track is everything the fixed vault filename contract reads.
//
// Variant is the persisted audio_tracks.variant value ("dubbing", "lektor",
// "original", "standard", "commentary"); Role is the persisted
// audio_tracks.track_role value ("archival", "reference"). Render maps both
// bijectively to their bracket tokens and refuses anything else.
type Track struct {
	Title    string
	Year     int
	Season   int
	Episode  int
	TMDBID   int
	TVDBID   int
	IMDBID   string
	Variant  string
	LangISO2 string
	Role     string
}

// Parsed is the strict inverse of Render: the values recovered from a
// canonical basename. Variant and Role are the persisted lowercase values, not
// the bracket tokens.
type Parsed struct {
	MediaType string
	Title     string
	Year      int
	Season    int
	Episode   int
	TMDBID    int
	TVDBID    int
	IMDBID    string
	Variant   string
	Role      string
	LangISO2  string
}

// Variant and role token maps. Keys are the persisted lowercase values; values
// are the exact bracket tokens. Both directions are closed.
var variantTokens = map[string]string{
	"dubbing":    "Dubbing",
	"lektor":     "Lektor",
	"original":   "Original",
	"standard":   "Standard",
	"commentary": "Commentary",
}

var variantValues = map[string]string{
	"Dubbing":    "dubbing",
	"Lektor":     "lektor",
	"Original":   "original",
	"Standard":   "standard",
	"Commentary": "commentary",
}

var roleTokens = map[string]string{
	"archival":  "Archival",
	"reference": "Reference",
}

var roleValues = map[string]string{
	"Archival":  "archival",
	"Reference": "reference",
}

// Render produces the canonical stem (without ".<lang>.mka") for mediaType,
// which must be "movie" or "series". A missing primary id, invalid variant or
// role, bad language, empty title or unusable stem is an error.
func Render(mediaType string, tr Track) (string, error) {
	if mediaType != mediaTypeMovie && mediaType != mediaTypeSeries {
		return "", fmt.Errorf("unknown media type %q: want %q or %q", mediaType, mediaTypeMovie, mediaTypeSeries)
	}
	if !validLangISO2(tr.LangISO2) {
		return "", fmt.Errorf("language %q must be exactly two lowercase ASCII letters", tr.LangISO2)
	}
	variant, err := variantToken(tr.Variant)
	if err != nil {
		return "", err
	}
	role, err := roleToken(tr.Role)
	if err != nil {
		return "", err
	}
	title := CleanTitle(tr.Title)
	if title == "" {
		return "", errors.New("title is empty after cleaning")
	}

	var b strings.Builder
	b.WriteString(title)
	imdb := canonicalIMDB(tr.IMDBID)

	switch mediaType {
	case mediaTypeMovie:
		if tr.TMDBID <= 0 {
			return "", fmt.Errorf("movie requires a tmdb id; got %d", tr.TMDBID)
		}
		if tr.Year > 0 {
			if tr.Year > 9999 {
				return "", fmt.Errorf("movie year %d must be at most four digits", tr.Year)
			}
			fmt.Fprintf(&b, " (%04d)", tr.Year)
		}
		fmt.Fprintf(&b, " [tmdb-%d]", tr.TMDBID)
		if imdb != "" {
			fmt.Fprintf(&b, " [imdb-%s]", imdb)
		}
		fmt.Fprintf(&b, " [%s] [%s]", variant, role)
	case mediaTypeSeries:
		if tr.TVDBID <= 0 {
			return "", fmt.Errorf("series requires a tvdb id; got %d", tr.TVDBID)
		}
		if tr.Season < 0 {
			return "", fmt.Errorf("series season must not be negative; got %d", tr.Season)
		}
		if tr.Episode <= 0 {
			return "", fmt.Errorf("series episode must be positive; got %d", tr.Episode)
		}
		fmt.Fprintf(&b, " - S%02dE%02d", tr.Season, tr.Episode)
		fmt.Fprintf(&b, " [tvdb-%d]", tr.TVDBID)
		if imdb != "" {
			fmt.Fprintf(&b, " [imdb-%s]", imdb)
		}
		fmt.Fprintf(&b, " [%s] [%s]", variant, role)
	}
	return cleanStem(b.String())
}

func validLangISO2(s string) bool {
	if len(s) != 2 {
		return false
	}
	return s[0] >= 'a' && s[0] <= 'z' && s[1] >= 'a' && s[1] <= 'z'
}

func variantToken(v string) (string, error) {
	tok, ok := variantTokens[strings.ToLower(strings.TrimSpace(v))]
	if !ok {
		return "", fmt.Errorf("unknown variant %q: want one of dubbing, lektor, original, standard, commentary", v)
	}
	return tok, nil
}

func roleToken(v string) (string, error) {
	tok, ok := roleTokens[strings.ToLower(strings.TrimSpace(v))]
	if !ok {
		return "", fmt.Errorf("unknown role %q: want archival or reference", v)
	}
	return tok, nil
}

// canonicalIMDB returns the id only when it is exactly lowercase "tt" plus
// seven or eight digits; the IMDb bracket is optional and omitted otherwise.
func canonicalIMDB(v string) string {
	v = strings.TrimSpace(v)
	if reCanonicalIMDB.MatchString(v) {
		return v
	}
	return ""
}

// Parse reads a canonical basename including ".<lang>.mka". It is strict and
// right-anchored: group order and token casing must match Render exactly, and
// the final check requires Render(parsed) to reproduce the input byte-for-byte.
func Parse(fileName string) (Parsed, error) {
	if fileName == "" {
		return Parsed{}, errors.New("filename is empty")
	}
	if strings.ContainsAny(fileName, `/\`) {
		return Parsed{}, fmt.Errorf("filename %q must be a basename, not a path", fileName)
	}
	if !strings.HasSuffix(fileName, VaultSuffix) {
		return Parsed{}, fmt.Errorf("filename %q must end in %s", fileName, VaultSuffix)
	}
	base := strings.TrimSuffix(fileName, VaultSuffix)
	if len(base) < 3 || base[len(base)-3] != '.' {
		return Parsed{}, fmt.Errorf("filename %q is missing the .<language> suffix", fileName)
	}
	lang := base[len(base)-2:]
	if !validLangISO2(lang) {
		return Parsed{}, fmt.Errorf("language suffix %q must be two lowercase ASCII letters", lang)
	}
	rest := base[:len(base)-3]
	if rest == "" {
		return Parsed{}, errors.New("filename is missing a title and groups")
	}

	roleTok, rest, err := popBracketGroup(rest, "role")
	if err != nil {
		return Parsed{}, err
	}
	role, ok := roleValues[roleTok]
	if !ok {
		if _, isVariant := variantValues[roleTok]; isVariant {
			return Parsed{}, fmt.Errorf("missing role group before [%s]; want [Archival] or [Reference]", roleTok)
		}
		return Parsed{}, fmt.Errorf("unknown or non-canonical role bracket [%s]; want [Archival] or [Reference]", roleTok)
	}

	variantTok, rest, err := popBracketGroup(rest, "variant")
	if err != nil {
		return Parsed{}, err
	}
	variant, ok := variantValues[variantTok]
	if !ok {
		return Parsed{}, fmt.Errorf("unknown or non-canonical variant bracket [%s]", variantTok)
	}

	var imdb string
	if content, after, ok := peekBracketGroup(rest); ok {
		lower := strings.ToLower(content)
		if strings.HasPrefix(content, "imdb-") {
			value := content[len("imdb-"):]
			if !reCanonicalIMDB.MatchString(value) {
				return Parsed{}, fmt.Errorf("invalid imdb id bracket [%s]: want [imdb-tt] plus 7 or 8 digits", content)
			}
			imdb = value
			rest = after
		} else if strings.HasPrefix(lower, "imdb-") || lower == "imdb" {
			return Parsed{}, fmt.Errorf("non-canonical imdb id bracket [%s]: provider prefix and tt must be lowercase", content)
		}
	}

	primaryTok, rest, err := popBracketGroup(rest, "primary id")
	if err != nil {
		return Parsed{}, err
	}
	lowerPrimary := strings.ToLower(primaryTok)
	var (
		mediaType string
		tmdbID    int
		tvdbID    int
	)
	switch {
	case strings.HasPrefix(primaryTok, "tmdb-"):
		mediaType = mediaTypeMovie
		tmdbID, err = canonicalNumericID(primaryTok[len("tmdb-"):], "tmdb")
		if err != nil {
			return Parsed{}, err
		}
	case strings.HasPrefix(primaryTok, "tvdb-"):
		mediaType = mediaTypeSeries
		tvdbID, err = canonicalNumericID(primaryTok[len("tvdb-"):], "tvdb")
		if err != nil {
			return Parsed{}, err
		}
	case strings.HasPrefix(lowerPrimary, "imdb-"):
		return Parsed{}, fmt.Errorf("duplicate or misplaced imdb id bracket [%s]", primaryTok)
	case strings.HasPrefix(lowerPrimary, "tmdb-") || strings.HasPrefix(lowerPrimary, "tvdb-"):
		return Parsed{}, fmt.Errorf("non-canonical primary id bracket [%s]: provider prefix must be lowercase", primaryTok)
	default:
		return Parsed{}, fmt.Errorf("missing or unknown primary id bracket [%s]: want [tmdb-<id>] or [tvdb-<id>]", primaryTok)
	}

	p := Parsed{
		MediaType: mediaType,
		TMDBID:    tmdbID,
		TVDBID:    tvdbID,
		IMDBID:    imdb,
		Variant:   variant,
		Role:      role,
		LangISO2:  lang,
	}

	switch mediaType {
	case mediaTypeMovie:
		if reAnyEpisodeMarker.MatchString(rest) {
			return Parsed{}, fmt.Errorf("movie filename must not carry an episode marker: %q", rest)
		}
		title := rest
		year := 0
		if m := reTrailingYear.FindStringSubmatch(rest); m != nil {
			digits := m[2]
			if len(digits) != 4 {
				return Parsed{}, fmt.Errorf("movie year (%s) must be exactly four digits", digits)
			}
			parsedYear, convErr := strconv.Atoi(digits)
			if convErr != nil || parsedYear <= 0 {
				return Parsed{}, fmt.Errorf("movie year (%s) is invalid", digits)
			}
			year = parsedYear
			title = m[1]
		}
		if err := validateTitle(title); err != nil {
			return Parsed{}, err
		}
		p.Title = title
		p.Year = year
	case mediaTypeSeries:
		m := reEpisodeMarkerSuffix.FindStringSubmatch(rest)
		if m == nil {
			return Parsed{}, fmt.Errorf("series filename is missing a canonical episode marker ( - S##E##): %q", rest)
		}
		title := m[1]
		season, convErr := strconv.Atoi(m[2])
		if convErr != nil {
			return Parsed{}, fmt.Errorf("series season %q is out of range", m[2])
		}
		episode, convErr := strconv.Atoi(m[3])
		if convErr != nil {
			return Parsed{}, fmt.Errorf("series episode %q is out of range", m[3])
		}
		if episode <= 0 {
			return Parsed{}, fmt.Errorf("series episode must be positive; got %d", episode)
		}
		if reTrailingParenDigits.MatchString(title) {
			return Parsed{}, fmt.Errorf("episode filename must not carry a year: %q", title)
		}
		if reAnyEpisodeMarker.MatchString(title) {
			return Parsed{}, fmt.Errorf("episode title contains an episode marker: %q", title)
		}
		if err := validateTitle(title); err != nil {
			return Parsed{}, err
		}
		p.Title = title
		p.Season = season
		p.Episode = episode
	}

	// Round-trip gate: the final authority for optional/required groups,
	// padding, digits, title cleaning and case.
	stem, err := Render(p.MediaType, Track{
		Title:    p.Title,
		Year:     p.Year,
		Season:   p.Season,
		Episode:  p.Episode,
		TMDBID:   p.TMDBID,
		TVDBID:   p.TVDBID,
		IMDBID:   p.IMDBID,
		Variant:  p.Variant,
		LangISO2: p.LangISO2,
		Role:     p.Role,
	})
	if err != nil {
		return Parsed{}, fmt.Errorf("filename %q is not canonical: %w", fileName, err)
	}
	if expected := stem + "." + p.LangISO2 + VaultSuffix; expected != fileName {
		return Parsed{}, fmt.Errorf("filename %q is not canonical: it would render as %q", fileName, expected)
	}
	return p, nil
}

// popBracketGroup removes the trailing " [group]" from s and returns the group
// content and the remaining prefix.
func popBracketGroup(s, label string) (string, string, error) {
	content, rest, ok := peekBracketGroup(s)
	if !ok {
		return "", "", fmt.Errorf("missing or malformed %s group: expected a space-separated [group]", label)
	}
	return content, rest, nil
}

// peekBracketGroup inspects the trailing " [group]" without removing it.
func peekBracketGroup(s string) (content, rest string, ok bool) {
	if !strings.HasSuffix(s, "]") {
		return "", s, false
	}
	idx := strings.LastIndexByte(s, '[')
	if idx <= 0 || s[idx-1] != ' ' {
		return "", s, false
	}
	content = s[idx+1 : len(s)-1]
	if content == "" || strings.ContainsAny(content, "[]") {
		return "", s, false
	}
	return content, s[:idx-1], true
}

func canonicalNumericID(digits, provider string) (int, error) {
	if digits == "" || !reDigits.MatchString(digits) {
		return 0, fmt.Errorf("invalid %s id %q: want digits", provider, digits)
	}
	id, err := strconv.Atoi(digits)
	if err != nil {
		return 0, fmt.Errorf("invalid %s id %q: out of range", provider, digits)
	}
	if id <= 0 {
		return 0, fmt.Errorf("%s id %d must be positive", provider, id)
	}
	if strconv.Itoa(id) != digits {
		return 0, fmt.Errorf("non-canonical %s id %q: want %d", provider, digits, id)
	}
	return id, nil
}

func validateTitle(title string) error {
	if title == "" {
		return errors.New("title is empty")
	}
	if strings.TrimSpace(title) != title {
		return fmt.Errorf("title %q is not clean: leading or trailing whitespace", title)
	}
	if cleaned := CleanTitle(title); cleaned != title {
		return fmt.Errorf("title %q is not clean: it would render as %q", title, cleaned)
	}
	if strings.HasSuffix(title, "-") {
		return fmt.Errorf("title %q has a trailing separator artefact", title)
	}
	if reIDTokenBracket.MatchString(title) {
		return fmt.Errorf("title %q contains an id bracket", title)
	}
	if reTokenBracket.MatchString(title) {
		return fmt.Errorf("title %q contains a role or variant bracket", title)
	}
	return nil
}

var (
	reSpaces              = regexp.MustCompile(`[[:space:]]+`)
	reCanonicalIMDB       = regexp.MustCompile(`^tt[0-9]{7,8}$`)
	reDigits              = regexp.MustCompile(`^[0-9]+$`)
	reTrailingYear        = regexp.MustCompile(`^(.*) \(([0-9]+)\)$`)
	reTrailingParenDigits = regexp.MustCompile(` \([0-9]+\)$`)
	reEpisodeMarkerSuffix = regexp.MustCompile(`^(.*) - S([0-9]{2,})E([0-9]{2,})$`)
	reAnyEpisodeMarker    = regexp.MustCompile(`(?:^|[^[:alnum:]])S[0-9]+E[0-9]+`)
	reIDTokenBracket      = regexp.MustCompile(`(?i)\[(?:tmdb|tvdb|imdb)-`)
	reTokenBracket        = regexp.MustCompile(`(?i)\[(?:Archival|Reference|Dubbing|Lektor|Original|Standard|Commentary)\]`)
)

// CleanTitle turns a catalog value into a name-safe component: the forbidden
// path characters and control characters become spaces, runs of spaces
// collapse, and leading/trailing dots and spaces go. It never fails; a value
// that cleans to nothing renders as an empty title.
func CleanTitle(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', 0:
			b.WriteRune(' ')
			continue
		}
		if unicode.IsControl(r) {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	out := reSpaces.ReplaceAllString(b.String(), " ")
	return strings.Trim(out, " .")
}

// CleanFileName validates a cleaned single path component. It refuses the names
// a shared vault cannot carry: an empty name, "." and "..", the Windows device
// names (SMB clients still resolve those), and anything over [MaxStemBytes].
func CleanFileName(s string) (string, error) {
	return cleanFileName(s, MaxStemBytes)
}

// cleanFileName applies the shared-vault name rules with an explicit byte cap.
// A vault filename is a stem plus ".<iso2>.mka", so its legal length is larger
// than a stem's; TrashPath passes the filename cap rather than MaxStemBytes.
func cleanFileName(s string, max int) (string, error) {
	name := CleanTitle(s)
	if name == "" {
		return "", errors.New("name is empty")
	}
	if name == "." || name == ".." {
		return "", fmt.Errorf("name %q is not a valid file name", name)
	}
	if isReservedName(name) {
		return "", fmt.Errorf("name %q is reserved by Windows and cannot be shared over SMB", name)
	}
	if len(name) > max {
		return "", fmt.Errorf("name is %d bytes; the limit is %d", len(name), max)
	}
	return name, nil
}

// reservedNames are the DOS device names, refused in any case (and with any
// extension) because a vault folder is routinely exposed over SMB.
var reservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

func isReservedName(name string) bool {
	if _, ok := reservedNames[strings.ToUpper(strings.TrimSpace(name))]; ok {
		return true
	}
	// "CON.pl.mka" is reserved on Windows too: the device name is the part
	// before the first dot.
	if i := strings.IndexByte(name, '.'); i > 0 {
		_, ok := reservedNames[strings.ToUpper(name[:i])]
		return ok
	}
	return false
}

// cleanStem applies the terminal rules to a rendered stem.
func cleanStem(stem string) (string, error) {
	if stem == "" {
		return "", errors.New("rendered stem is empty")
	}
	if stem == "." || stem == ".." {
		return "", fmt.Errorf("rendered stem %q is not a file name", stem)
	}
	if isReservedName(stem) {
		return "", fmt.Errorf("rendered stem %q is a name Windows reserves", stem)
	}
	if len(stem) > MaxStemBytes {
		return "", fmt.Errorf("rendered stem is %d bytes; the limit is %d", len(stem), MaxStemBytes)
	}
	if strings.EqualFold(filepath.Ext(stem), VaultSuffix) {
		return "", fmt.Errorf("rendered stem must not end in %s: the vault appends .<language>%s", VaultSuffix, VaultSuffix)
	}
	return stem, nil
}

// ReleaseIDs are the arr id tokens a release filename carries. A zero number or
// an empty string means "no usable token": absent, malformed, or ambiguous
// (see [FilenameIDs]).
type ReleaseIDs struct {
	TMDBID int64
	TVDBID int64
	IMDBID string
}

// reFilenameIDToken matches the shape of one id token: a delimiter, a kind, a
// dash and a value. The shape is not the grammar — [FilenameIDs] then checks the
// delimiter pair, the per-kind value and duplicates — because the same regexp
// accepting `{tmdb-abc}` only to reject it is cheaper to read than three
// near-identical patterns that cannot share a scanner.
var reFilenameIDToken = regexp.MustCompile(`([\[{])(?i:(tmdb|imdb|tvdb))-([0-9A-Za-z]+)([\]}])`)

// FilenameIDs reads the arr naming tokens a release filename carries:
// {tmdb-808} / [tmdb-808], {imdb-tt0126029} / [imdb-tt0126029],
// {tvdb-12345} / [tvdb-12345].
//
// Braces and square brackets are both accepted — a yearless source renamed in
// the ArcA310 style carries its id in brackets — and the pair must match:
// `{tmdb-808]` is not a token. Kind and value are case-insensitive; a numeric
// kind takes digits only and imdb takes `tt` + digits. `{tmdb-}`, `{tmdb-abc}`,
// `{imdb-123}` and an unclosed delimiter yield no id for that kind.
//
// Two tokens of one kind with different values make that kind unusable
// (reported as absent) rather than picking one at random; the same value in
// both delimiter styles is one token, not a conflict. A conflict in one kind
// leaves the other kinds untouched.
//
// The result is what the *filename* claims, not what any library holds: the
// caller still has to look the id up and decide the media type the token is
// allowed to speak for.
func FilenameIDs(filename string) ReleaseIDs {
	var (
		ids                                      ReleaseIDs
		haveTmdb, haveTvdb, haveImdb             bool
		conflictTmdb, conflictTvdb, conflictImdb bool
	)
	for _, m := range reFilenameIDToken.FindAllStringSubmatch(filename, -1) {
		open, close := m[1], m[4]
		if (open == "{") != (close == "}") {
			continue // the delimiter pair must match
		}
		value := m[3]
		switch strings.ToLower(m[2]) {
		case "tmdb":
			id, ok := numericID(value)
			if !ok {
				continue
			}
			switch {
			case !haveTmdb:
				ids.TMDBID, haveTmdb = id, true
			case ids.TMDBID != id:
				conflictTmdb = true
			}
		case "tvdb":
			id, ok := numericID(value)
			if !ok {
				continue
			}
			switch {
			case !haveTvdb:
				ids.TVDBID, haveTvdb = id, true
			case ids.TVDBID != id:
				conflictTvdb = true
			}
		case "imdb":
			id, ok := imdbID(value)
			if !ok {
				continue
			}
			switch {
			case !haveImdb:
				ids.IMDBID, haveImdb = id, true
			case ids.IMDBID != id:
				conflictImdb = true
			}
		}
	}
	if conflictTmdb {
		ids.TMDBID = 0
	}
	if conflictTvdb {
		ids.TVDBID = 0
	}
	if conflictImdb {
		ids.IMDBID = ""
	}
	return ids
}

// numericID accepts a tmdb/tvdb value: ASCII digits only, within int64. A value
// that does not fit is not a usable id, so the token is refused like any other
// malformed one.
func numericID(value string) (int64, bool) {
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return 0, false
		}
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

// imdbID accepts an imdb value: `tt` + digits, in any case, returned in IMDb's
// own lowercase spelling so the mirror comparison is the store's business.
func imdbID(value string) (string, bool) {
	lower := strings.ToLower(value)
	if !strings.HasPrefix(lower, "tt") {
		return "", false
	}
	if _, ok := numericID(lower[2:]); !ok {
		return "", false
	}
	return lower, true
}

// VaultPath joins the vault-relative folder and the suffixed file name. It is
// the only function allowed to append ".<iso2>.mka"; a unit test pins it
// against vault.Writer's own append so the two cannot drift.
//
// The caller supplies the folder (from the arr library, e.g. "movies/Shrek
// (2001)"; empty means the vault root), the stem from [Render] and the track's
// ISO 639-1 code (NOT NULL in audio_tracks).
func VaultPath(mediaFolder string, tr Track, stem string) string {
	return filepath.Join(mediaFolder, stem+"."+tr.LangISO2+VaultSuffix)
}

// TrashPath is the vault-relative name of a file moved to the Vault Trash:
//
//	.trash/<UTC-YYYYMMDDTHHMMSSZ>-<trackID>-<sha8>-<basename>
//
// The track id and the leading eight hex characters of the previous digest make
// each replacement's trash entry distinguishable; the UTC second orders them
// without a directory listing. Only the basename of base is used, so a caller
// cannot smuggle a path out of .trash, and the cleaned name still obeys the
// shared-vault rules (Windows device names, length). It does not touch the
// filesystem: the caller creates .trash 0700 and links the file in.
//
// maxTrashBaseBytes is the longest archived filename the trash accepts: a
// MaxStemBytes stem, the dot, a two-letter language and VaultSuffix, with a
// little room for a rare three-letter ISO 639-2 code.
const maxTrashBaseBytes = MaxStemBytes + len(VaultSuffix) + 4

func TrashPath(trackID int64, sha256sum, base string, now time.Time) (string, error) {
	if trackID <= 0 {
		return "", fmt.Errorf("trash path: track id %d is not positive", trackID)
	}
	digest := strings.ToLower(strings.TrimSpace(sha256sum))
	if len(digest) < 8 || !isHex(digest) {
		return "", fmt.Errorf("trash path: sha256 %q is not a hex digest", sha256sum)
	}
	// The archived name is a stem plus ".<iso2>.mka", so it may legally be
	// MaxStemBytes plus the suffix. Capping it at MaxStemBytes would refuse a
	// vault filename the writer itself just produced.
	name, err := cleanFileName(filepath.Base(strings.TrimSpace(base)), maxTrashBaseBytes)
	if err != nil {
		return "", fmt.Errorf("trash path: %w", err)
	}
	stamp := now.UTC().Format("20060102T150405Z")
	return filepath.Join(".trash", stamp+"-"+strconv.FormatInt(trackID, 10)+"-"+digest[:8]+"-"+name), nil
}

func isHex(s string) bool {
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return s != ""
}
