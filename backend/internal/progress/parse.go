package progress

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	reMKVExtractPercent = regexp.MustCompile(`Progress:\s*(-?[0-9]+(?:\.[0-9]+)?)\s*%`)
	reMKVMergePercent   = regexp.MustCompile(`#GUI#progress\s+(-?[0-9]+(?:\.[0-9]+)?)\s*%`)
)

// ParseMKVExtractPercent extracts the percent from an mkvextract progress line
// (`Progress: N%`). Malformed or out-of-range values are ignored.
func ParseMKVExtractPercent(line string) (float64, bool) {
	m := reMKVExtractPercent.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return 0, false
	}
	return parseToolPercent(m[1])
}

// ParseMKVMergePercent extracts the percent from an mkvmerge --gui-mode
// progress line (`#GUI#progress N%`). Malformed or out-of-range values are
// ignored.
func ParseMKVMergePercent(line string) (float64, bool) {
	m := reMKVMergePercent.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return 0, false
	}
	return parseToolPercent(m[1])
}

func parseToolPercent(raw string) (float64, bool) {
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 100 {
		return 0, false
	}
	return v, true
}

// ParseFFmpegProgressLine splits one `-progress` key=value line. Lines without
// a non-empty key return ("", "").
func ParseFFmpegProgressLine(line string) (key, value string) {
	line = strings.TrimSpace(line)
	i := strings.IndexByte(line, '=')
	if i <= 0 {
		return "", ""
	}
	key = strings.TrimSpace(line[:i])
	if key == "" {
		return "", ""
	}
	value = strings.TrimSpace(line[i+1:])
	return key, value
}

// FFmpegProgress is one completed FFmpeg `-progress` block (ended by a
// `progress=continue|end` line).
//
// FFmpeg names one of the keys `out_time_ms`, but its value is in
// microseconds just like `out_time_us`; both are normalised into OutTimeUS and
// must never be divided by 1000 again.
type FFmpegProgress struct {
	OutTimeUS int64
	OutTime   string
	TotalSize int64
	Speed     string
	Progress  string
	HasTime   bool
	HasSize   bool
}

// FFmpegAccumulator collects `-progress` lines into blocks.
type FFmpegAccumulator struct {
	cur FFmpegProgress
}

// Reset discards any partial block.
func (a *FFmpegAccumulator) Reset() {
	a.cur = FFmpegProgress{}
}

// AddLine feeds one stdout line. It returns the completed block and true when
// the line is `progress=continue` or `progress=end`; other lines update the
// pending block and return false. Malformed and `N/A` values are ignored.
func (a *FFmpegAccumulator) AddLine(line string) (FFmpegProgress, bool) {
	key, value := ParseFFmpegProgressLine(line)
	if key == "" {
		return FFmpegProgress{}, false
	}
	switch key {
	case "out_time_us", "out_time_ms":
		if v, ok := parseNonNegativeInt64(value); ok {
			a.cur.OutTimeUS = v
			a.cur.HasTime = true
		}
	case "out_time":
		if value != "" && value != "N/A" {
			a.cur.OutTime = value
		}
		if !a.cur.HasTime {
			if us, ok := parseOutTime(value); ok {
				a.cur.OutTimeUS = us
				a.cur.HasTime = true
			}
		}
	case "total_size":
		if v, ok := parseNonNegativeInt64(value); ok {
			a.cur.TotalSize = v
			a.cur.HasSize = true
		}
	case "speed":
		a.cur.Speed = value
	case "progress":
		if value != "continue" && value != "end" {
			return FFmpegProgress{}, false
		}
		a.cur.Progress = value
		block := a.cur
		a.cur = FFmpegProgress{}
		return block, true
	}
	return FFmpegProgress{}, false
}

// Percent computes out_time / expected duration as a 0..99 percent. It returns
// false when the block has no time sample or the expected duration is unknown.
func (p FFmpegProgress) Percent(expected time.Duration) (float64, bool) {
	if !p.HasTime || expected <= 0 {
		return 0, false
	}
	expectedUS := float64(expected) / float64(time.Microsecond)
	if expectedUS <= 0 {
		return 0, false
	}
	if p.OutTimeUS <= 0 {
		return 0, true
	}
	pct := float64(p.OutTimeUS) / expectedUS * 100
	if pct < 0 {
		pct = 0
	}
	if pct > maxActivePercent {
		pct = maxActivePercent
	}
	return pct, true
}

func parseNonNegativeInt64(raw string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "N/A" {
		return 0, false
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

// parseOutTime parses FFmpeg's HH:MM:SS[.fraction] into microseconds.
func parseOutTime(raw string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "N/A" {
		return 0, false
	}
	parts := strings.Split(raw, ":")
	if len(parts) != 3 {
		return 0, false
	}
	h, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || h < 0 {
		return 0, false
	}
	m, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || m < 0 || m >= 60 {
		return 0, false
	}
	secParts := strings.SplitN(parts[2], ".", 2)
	s, err := strconv.ParseInt(secParts[0], 10, 64)
	if err != nil || s < 0 || s >= 60 {
		return 0, false
	}
	var fracUS int64
	if len(secParts) == 2 {
		frac := secParts[1]
		if frac == "" || len(frac) > 6 {
			if len(frac) > 6 {
				frac = frac[:6]
			} else {
				return 0, false
			}
		}
		for _, c := range frac {
			if c < '0' || c > '9' {
				return 0, false
			}
		}
		v, err := strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, false
		}
		for i := len(frac); i < 6; i++ {
			v *= 10
		}
		fracUS = v
	}
	total := (h*3600+m*60+s)*1_000_000 + fracUS
	return total, true
}
