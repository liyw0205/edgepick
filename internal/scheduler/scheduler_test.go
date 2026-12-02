package scheduler

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestRunNowPreservesScheduledOccurrence(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	called := 0
	m, err := Open(s, config.Default, func(_ config.Config, profile string, publish bool, key string) (jobs.Job, error) {
		if profile != "relay" || !publish || key != "" {
			t.Fatal("manual schedule arguments changed")
		}
		called++
		return jobs.Job{ID: "manual"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	item, err := m.Save(Schedule{ID: "fixture", Name: "Fixture", Enabled: false, ProfileID: "relay", Publish: true, Kind: "interval", IntervalMinutes: 60, Timezone: "UTC"}, true)
	if err != nil {
		t.Fatal(err)
	}
	job, err := m.RunNow(item.ID)
	if err != nil || job.ID != "manual" || called != 1 {
		t.Fatalf("manual run: %+v %v", job, err)
	}
	if after := m.List()[0]; after.NextAt != item.NextAt || after.Enabled {
		t.Fatal("manual run changed recurrence")
	}
	if _, err = m.RunNow("missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing schedule accepted")
	}
}

func TestTimezoneDSTAndValidation(t *testing.T) {
	s := Schedule{Kind: "daily", Time: "02:30", Timezone: "America/New_York"}
	after := time.Date(2026, 3, 8, 5, 0, 0, 0, time.UTC)
	next, err := Next(s, after)
	if err != nil || next != time.Date(2026, 3, 9, 6, 30, 0, 0, time.UTC) {
		t.Fatalf("spring DST %s %v", next, err)
	}
	s.Time = "01:30"
	after = time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC)
	next, err = Next(s, after)
	if err != nil || next != time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC) {
		t.Fatalf("fall DST %s %v", next, err)
	}
	after = time.Date(2026, 11, 1, 5, 59, 0, 0, time.UTC)
	next, err = Next(s, after)
	if err != nil || next != time.Date(2026, 11, 2, 6, 30, 0, 0, time.UTC) {
		t.Fatalf("fall DST repeated hour %s %v", next, err)
	}
	s.Kind = "cron"
	s.Cron = "* * * * *"
	after = time.Date(2026, 11, 1, 5, 59, 0, 0, time.UTC)
	next, err = Next(s, after)
	if err != nil || next != time.Date(2026, 11, 1, 7, 0, 0, 0, time.UTC) {
		t.Fatalf("fall DST duplicate cron minutes %s %v", next, err)
	}
	s.Kind = "cron"
	s.Cron = "*/10 * * * *"
	s.Timezone = "Asia/Shanghai"
	next, err = Next(s, time.Date(2026, 12, 2, 0, 1, 0, 0, time.UTC))
	if err != nil || next.Minute() != 10 {
		t.Fatal("cron timezone")
	}
	s.Cron = "* * * * * *"
	if _, err = Next(s, after); err == nil {
		t.Fatal("six-field cron accepted")
	}
	s.Timezone = "Invalid/Zone"
	if _, err = Next(s, after); err == nil {
		t.Fatal("invalid timezone accepted")
	}
}
func TestMissedMergeRestartAndBusy(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	calls := 0
	busy := false
	start := func(config.Config, string, bool, string) (jobs.Job, error) {
		calls++
		if busy {
			return jobs.Job{}, jobs.ErrBusy
		}
		return jobs.Job{ID: "job"}, nil
	}
	m, err := Open(s, config.Default, start)
	if err != nil {
		t.Fatal(err)
	}
	m.Now = func() time.Time { return now }
	_, err = m.Save(Schedule{ID: "one", Name: "One", Enabled: true, ProfileID: "official", Kind: "interval", IntervalMinutes: 1, Timezone: "UTC"}, true)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(5 * time.Hour)
	m.Tick()
	m.Tick()
	if calls != 1 || !m.List()[0].NextAt.After(now) {
		t.Fatal("missed runs not merged")
	}
	reopened, err := Open(s, config.Default, start)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Now = m.Now
	reopened.Tick()
	if calls != 1 {
		t.Fatal("restart repeated run")
	}
	busy = true
	now = now.Add(time.Minute)
	reopened.Tick()
	if calls != 2 || reopened.List()[0].LastError == "" {
		t.Fatal("busy run not recorded as skipped")
	}
}
