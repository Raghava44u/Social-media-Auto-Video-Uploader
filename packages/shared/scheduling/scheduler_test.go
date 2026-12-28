package scheduling

import (
	"testing"
	"time"
)

func TestParseFilenameSchedule(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name       string
		filename   string
		wantErr    bool
		wantPast   bool
		wantSeq    int
		wantDate   string
	}{
		{"valid_short_year", "29_12_26.mp4", false, false, 0, "29_12_2026"},
		{"valid_today_uses_live_time", "28_12_26.mp4", false, false, 0, "28_12_2026"},
		{"valid_numbered", "29_12_26_2.mp4", false, false, 2, "29_12_2026"},
		{"valid_four_digit_year", "29_12_2026.mp4", false, false, 0, "29_12_2026"},
		{"past_date", "01_12_26.mp4", false, true, 0, "01_12_2026"},
		{"invalid_feb_31", "31_02_26.mp4", true, false, 0, ""},
		{"invalid_day_45", "45_12_26.mp4", true, false, 0, ""},
		{"invalid_random_name", "random-video.mp4", true, false, 0, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseFilenameSchedule(tc.filename, "Asia/Kolkata", "18:00", now)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %s, got nil", tc.filename)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %s: %v", tc.filename, err)
			}
			if got.IsPastDate != tc.wantPast {
				t.Fatalf("IsPastDate=%v, want %v", got.IsPastDate, tc.wantPast)
			}
			if got.SequenceIndex != tc.wantSeq {
				t.Fatalf("SequenceIndex=%d, want %d", got.SequenceIndex, tc.wantSeq)
			}
			if got.NormalizedDate != tc.wantDate {
				t.Fatalf("NormalizedDate=%s, want %s", got.NormalizedDate, tc.wantDate)
			}
		})
	}
}

func TestAllocateSameDateSlots(t *testing.T) {
	base := time.Date(2026, 12, 29, 12, 30, 0, 0, time.UTC) // 18:00 IST
	inputs := []SameDateSlotInput{
		{JobID: "j3", Filename: "29_12_26_2.mp4", SequenceIndex: 2, BaseTimeUTC: base},
		{JobID: "j1", Filename: "29_12_26.mp4", SequenceIndex: 0, BaseTimeUTC: base},
		{JobID: "j2", Filename: "29_12_26_1.mp4", SequenceIndex: 1, BaseTimeUTC: base},
	}

	slots, err := AllocateSameDateSlots(inputs, 3)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(slots) != 3 {
		t.Fatalf("got %d slots, want 3", len(slots))
	}
	if slots[0].JobID != "j1" || !slots[0].ScheduledPublishAt.Equal(base) {
		t.Fatalf("slot 0 mismatch: %+v", slots[0])
	}
	if slots[1].JobID != "j2" || !slots[1].ScheduledPublishAt.Equal(base.Add(3*time.Minute)) {
		t.Fatalf("slot 1 mismatch: %+v", slots[1])
	}
	if slots[2].JobID != "j3" || !slots[2].ScheduledPublishAt.Equal(base.Add(6*time.Minute)) {
		t.Fatalf("slot 2 mismatch: %+v", slots[2])
	}

	if _, err := AllocateSameDateSlots(inputs, 1); err == nil {
		t.Fatalf("expected error for interval < 2 minutes")
	}
}

func TestBuildStatusFilename(t *testing.T) {
	if got := BuildStatusFilename("28_12_26.mp4", "_uploaded"); got != "28_12_26_uploaded.mp4" {
		t.Fatalf("got %s", got)
	}
	if got := BuildStatusFilename("28_12_26_1.mp4", "_uploaded"); got != "28_12_26_1_uploaded.mp4" {
		t.Fatalf("got %s", got)
	}
	if got := BuildStatusFilename("28_12_26_youtube_uploaded.mp4", "_uploaded"); got != "28_12_26_uploaded.mp4" {
		t.Fatalf("got %s", got)
	}
	for _, ignored := range []string{"28_12_26_review.mp4", "28_12_26_review_1766934469.mp4", "28_12_26_failed.mp4", "28_12_26_uploaded.mp4"} {
		if !HasStatusSuffix(ignored) {
			t.Fatalf("expected HasStatusSuffix(%q) = true", ignored)
		}
	}
	if HasStatusSuffix("28_12_26.mp4") {
		t.Fatalf("expected HasStatusSuffix(28_12_26.mp4) = false")
	}
}
