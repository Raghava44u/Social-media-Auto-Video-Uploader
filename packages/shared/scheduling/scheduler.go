package scheduling

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	// Matches DD_MM_YY[_N].ext or DD_MM_YYYY[_N].ext (case-insensitive extension)
	filenameDatePattern = regexp.MustCompile(`^(\d{2})_(\d{2})_(\d{2}|\d{4})(?:_(\d+))?$`)

	knownStatusSuffixes = []string{
		"_youtube_uploaded",
		"_instagram_uploaded",
		"_uploaded",
		"_scheduled",
		"_review",
		"_failed",
		"_duplicate",
	}
)

// ParsedSchedule holds the parsed date, sequence index, and computed UTC publish timestamp.
type ParsedSchedule struct {
	Year            int
	Month           time.Month
	Day             int
	SequenceIndex   int
	IsPastDate      bool
	ScheduledUTC    time.Time
	NormalizedDate  string
}

// ParseFilenameSchedule parses DD_MM_YY.mp4, DD_MM_YY_1.mp4, DD_MM_YYYY.mp4, etc.
// It strictly validates calendar dates (rejecting e.g. 31_02_26 or 45_12_26).
func ParseFilenameSchedule(filename, timezone, publishTimeHHMM string, nowUTC time.Time) (*ParsedSchedule, error) {
	base := filepath.Base(filename)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)

	// Strip known status suffix if present for re-parsing
	for _, suf := range knownStatusSuffixes {
		if strings.HasSuffix(stem, suf) {
			stem = strings.TrimSuffix(stem, suf)
			break
		}
	}

	m := filenameDatePattern.FindStringSubmatch(stem)
	if m == nil {
		return nil, fmt.Errorf("filename %q does not match DD_MM_YY[_N] or DD_MM_YYYY[_N]", base)
	}

	day, err := strconv.Atoi(m[1])
	if err != nil {
		return nil, err
	}
	monthInt, err := strconv.Atoi(m[2])
	if err != nil {
		return nil, err
	}
	yearVal, err := strconv.Atoi(m[3])
	if err != nil {
		return nil, err
	}
	if len(m[3]) == 2 {
		yearVal += 2000
	}

	seq := 0
	if m[4] != "" {
		seq, err = strconv.Atoi(m[4])
		if err != nil || seq < 0 {
			return nil, fmt.Errorf("invalid sequence suffix in %q", base)
		}
	}

	if monthInt < 1 || monthInt > 12 || day < 1 || day > 31 {
		return nil, fmt.Errorf("invalid calendar date %02d_%02d_%04d", day, monthInt, yearVal)
	}

	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q: %w", timezone, err)
	}

	nowLocal := nowUTC.In(loc)
	isSameDay := yearVal == nowLocal.Year() && monthInt == int(nowLocal.Month()) && day == nowLocal.Day()
	isEarlierCalendarDay := time.Date(yearVal, time.Month(monthInt), day, 0, 0, 0, 0, loc).Before(
		time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc),
	)

	var localDT time.Time
	if strings.EqualFold(strings.TrimSpace(publishTimeHHMM), "live") {
		if isEarlierCalendarDay {
			localDT = time.Date(yearVal, time.Month(monthInt), day, nowLocal.Hour(), nowLocal.Minute(), 0, 0, loc)
		} else if isSameDay {
			localDT = nowLocal.Add(1 * time.Minute)
		} else {
			localDT = time.Date(yearVal, time.Month(monthInt), day, nowLocal.Hour(), nowLocal.Minute(), 0, 0, loc)
		}
	} else {
		hour, minute, err := parseHHMM(publishTimeHHMM)
		if err != nil {
			return nil, err
		}
		// Construct in customer's timezone and verify Go didn't normalize an invalid date (e.g. Feb 31 -> Mar 3).
		localDT = time.Date(yearVal, time.Month(monthInt), day, hour, minute, 0, 0, loc)
		if localDT.Year() != yearVal || int(localDT.Month()) != monthInt || localDT.Day() != day {
			return nil, fmt.Errorf("non-existent calendar date %02d_%02d_%04d", day, monthInt, yearVal)
		}
		// If the video is for today and the configured time already passed, use live current time instead of rejecting.
		if isSameDay && localDT.Before(nowLocal) {
			localDT = nowLocal.Add(1 * time.Minute)
		}
	}

	scheduledUTC := localDT.UTC()
	isPast := isEarlierCalendarDay

	return &ParsedSchedule{
		Year:           yearVal,
		Month:          time.Month(monthInt),
		Day:            day,
		SequenceIndex:  seq,
		IsPastDate:     isPast,
		ScheduledUTC:   scheduledUTC,
		NormalizedDate: fmt.Sprintf("%02d_%02d_%04d", day, monthInt, yearVal),
	}, nil
}

func parseHHMM(hhmm string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(hhmm), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid publish time %q, expected HH:MM", hhmm)
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return 0, 0, fmt.Errorf("invalid hour in %q", hhmm)
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("invalid minute in %q", hhmm)
	}
	return h, m, nil
}

// SameDateSlotInput represents a video job to be spaced sequentially on the same date.
type SameDateSlotInput struct {
	JobID         string
	Filename      string
	SequenceIndex int
	BaseTimeUTC   time.Time
}

// SameDateSlotOutput holds the assigned publication timestamp for a video job.
type SameDateSlotOutput struct {
	JobID              string
	ScheduledPublishAt time.Time
}

// AllocateSameDateSlots deterministically orders videos sharing a date and spaces them
// by intervalMinutes (minimum 2 minutes, default 3 minutes).
func AllocateSameDateSlots(inputs []SameDateSlotInput, intervalMinutes int) ([]SameDateSlotOutput, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if intervalMinutes < 2 {
		return nil, errors.New("same-date publication interval must be at least 2 minutes")
	}

	sorted := make([]SameDateSlotInput, len(inputs))
	copy(sorted, inputs)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].SequenceIndex != sorted[j].SequenceIndex {
			return sorted[i].SequenceIndex < sorted[j].SequenceIndex
		}
		return sorted[i].Filename < sorted[j].Filename
	})

	out := make([]SameDateSlotOutput, len(sorted))
	for i, item := range sorted {
		slotTime := item.BaseTimeUTC.Add(time.Duration(i*intervalMinutes) * time.Minute)
		out[i] = SameDateSlotOutput{
			JobID:              item.JobID,
			ScheduledPublishAt: slotTime.UTC(),
		}
	}
	return out, nil
}

// BuildStatusFilename appends a status suffix (e.g. _uploaded, _scheduled, _youtube_uploaded)
// before the file extension, replacing any prior known status suffix.
func BuildStatusFilename(currentFilename, statusSuffix string) string {
	dir := filepath.Dir(currentFilename)
	base := filepath.Base(currentFilename)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)

	for _, suf := range knownStatusSuffixes {
		if strings.HasSuffix(stem, suf) {
			stem = strings.TrimSuffix(stem, suf)
			break
		}
	}

	if !strings.HasPrefix(statusSuffix, "_") {
		statusSuffix = "_" + statusSuffix
	}
	newBase := stem + statusSuffix + ext
	if dir == "." || dir == "" {
		return newBase
	}
	return filepath.Join(dir, newBase)
}

// HasStatusSuffix reports whether the filename already carries any app-managed status suffix
// (including collision-guarded variants like _review_1766934469).
func HasStatusSuffix(filename string) bool {
	base := filepath.Base(filename)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for _, suf := range knownStatusSuffixes {
		if strings.HasSuffix(stem, suf) || strings.Contains(stem, suf+"_") {
			return true
		}
	}
	return false
}

// HasTerminalStatusSuffix reports whether the filename already carries a terminal/processed suffix.
func HasTerminalStatusSuffix(filename string) bool {
	return HasStatusSuffix(filename)
}
