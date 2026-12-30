package runner

import (
	"strings"
	"testing"
	"time"
)

const baseReport = `{"reportedAt":"2026-10-24T12:34:56Z","windowHours":24,"jobsCompleted":3,"jobsSucceeded":2,"jobsFailed":1,"jobSeconds":360,"meanQueueSeconds":20,"p95QueueSeconds":40}`

func extendedReport() string {
	return `{"reportedAt":"2026-10-24T12:34:56.120Z","windowHours":24,"jobsCompleted":3,"jobsSucceeded":2,"jobsFailed":1,"jobSeconds":360,"meanQueueSeconds":20,"p95QueueSeconds":40,"insights":{"hourlyJobs":[3,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0],"queueBuckets":[1,1,0,0,0,0,0,0],"peakParallelism":1,"overlapSeconds":0,"timedJobs":3,"days":[{"date":"2026-10-24","jobsCompleted":3,"medianQueueSeconds":20,"successStreak":2,"complete":false}]}}`
}

func TestParseLegacyAndExtendedReports(t *testing.T) {
	legacy, err := Parse([]byte(baseReport))
	if err != nil {
		t.Fatalf("Parse(legacy): %v", err)
	}
	if legacy.Insights != nil || legacy.JobsCompleted != 3 || legacy.ReportedAt.Location() != time.UTC {
		t.Fatalf("unexpected legacy parse: %#v", legacy)
	}
	extended, err := Parse([]byte(extendedReport()))
	if err != nil {
		t.Fatalf("Parse(extended): %v", err)
	}
	if extended.Insights == nil || extended.Insights.HourlyJobs[0] != 3 || len(extended.Insights.Days) != 1 {
		t.Fatalf("unexpected extended parse: %#v", extended)
	}
}

func TestParseRejectsUnknownDuplicateAndInconsistentData(t *testing.T) {
	cases := map[string]string{
		"unknown field":          strings.TrimSuffix(baseReport, "}") + `,"jobName":"unsafe"}`,
		"duplicate field":        strings.TrimSuffix(baseReport, "}") + `,"jobsFailed":0}`,
		"invalid insight sum":    strings.Replace(extendedReport(), `"hourlyJobs":[3,`, `"hourlyJobs":[2,`, 1),
		"unknown nested field":   strings.Replace(extendedReport(), `"complete":false}`, `"complete":false,"runner":"unsafe"}`, 1),
		"duplicate nested field": strings.Replace(extendedReport(), `"complete":false}`, `"complete":false,"date":"2026-10-24"}`, 1),
	}
	for name, report := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(report)); err == nil {
				t.Fatal("Parse accepted invalid report")
			}
		})
	}
}

func TestNewAndViewNavigation(t *testing.T) {
	v, err := New("")
	if err != nil || v.active != activityView {
		t.Fatalf("New(%q): view=%#v err=%v", "", v, err)
	}
	if _, err := New("--unknown"); err == nil {
		t.Fatal("New accepted an unknown view")
	}
	v.Key("tab")
	if v.active != queueView {
		t.Fatalf("Tab selected %v, want queue", v.active)
	}
	v.Key("end")
	if v.selectedQueue != len(queueThresholds)-1 {
		t.Fatalf("End selected threshold %d", v.selectedQueue)
	}
	v.Key("shift+tab")
	if v.active != activityView {
		t.Fatalf("Shift+Tab selected %v, want activity", v.active)
	}
	v.Key("end")
	if v.selectedHour != 23 {
		t.Fatalf("End selected hour %d", v.selectedHour)
	}
}

func TestReplayAdvancesAtOneHourPerTickAndStops(t *testing.T) {
	v, _ := New("")
	v.Key(" ")
	if !v.replaying || v.selectedHour != 0 {
		t.Fatal("Space did not start replay at hour zero")
	}
	for i := 1; i < 24; i++ {
		v.Tick()
		if v.selectedHour != i || !v.replaying {
			t.Fatalf("tick %d: hour=%d replaying=%t", i, v.selectedHour, v.replaying)
		}
	}
	v.Tick()
	if v.replaying || v.selectedHour != 23 {
		t.Fatalf("replay did not stop at the final hour: hour=%d replaying=%t", v.selectedHour, v.replaying)
	}
}

func TestRenderAllViewsAtNarrowWidth(t *testing.T) {
	s, err := Parse([]byte(extendedReport()))
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"", "--queue", "--history", "--records", "--tour", "--brief"} {
		t.Run(flag, func(t *testing.T) {
			v, err := New(flag)
			if err != nil {
				t.Fatal(err)
			}
			output := v.Render(s, s.ReportedAt, 28)
			for i, line := range strings.Split(output, "\n") {
				if n := len([]rune(line)); n > 28 {
					t.Fatalf("line %d is %d runes, wider than 28: %q", i+1, n, line)
				}
			}
			if strings.Contains(output, "\x1b[") {
				t.Fatal("Render emitted ANSI escape sequences")
			}
		})
	}
}

func TestHistoryMovesFromLatestWithShortReport(t *testing.T) {
	v, _ := New("--history")
	s, err := Parse([]byte(extendedReport()))
	if err != nil {
		t.Fatal(err)
	}
	v.Key("left")
	output := v.Render(s, s.ReportedAt, 80)
	if !strings.Contains(output, "Selected 2026-10-24") {
		// A one-day feed must clamp the previous-day request to its only day.
		t.Fatalf("short history selection did not clamp to the available day:\n%s", output)
	}
}

func TestLegacyViewsGiveReadableFallbacks(t *testing.T) {
	s, err := Parse([]byte(baseReport))
	if err != nil {
		t.Fatal(err)
	}
	for flag, want := range map[string]string{"--activity": "Hourly chart unavailable", "--queue": "Threshold distribution unavailable", "--history": "Daily history unavailable", "--records": "Daily records unavailable"} {
		v, _ := New(flag)
		if out := v.Render(s, s.ReportedAt, 80); !strings.Contains(out, want) {
			t.Errorf("%s missing fallback %q:\n%s", flag, want, out)
		}
	}
}

func TestRenderNilAndReplayLabel(t *testing.T) {
	v, _ := New("")
	if output := v.Render(nil, time.Now(), 80); !strings.Contains(output, "Awaiting first snapshot") {
		t.Fatalf("nil snapshot output: %s", output)
	}
	s, err := Parse([]byte(extendedReport()))
	if err != nil {
		t.Fatal(err)
	}
	v.Key("space")
	if output := v.Render(s, s.ReportedAt, 80); !strings.Contains(output, "Replay running · hour 01 of 24") {
		t.Fatalf("replay output missing current step:\n%s", output)
	}
}

func TestQueueThresholdSelection(t *testing.T) {
	v, _ := New("--queue")
	v.Key("right")
	if v.selectedQueue != 2 {
		t.Fatalf("selected threshold %s, want 60s", queueLabels[v.selectedQueue])
	}
	if queueLabels[v.selectedQueue] != "60s" {
		t.Fatalf("selected threshold label %q, want 60s", queueLabels[v.selectedQueue])
	}
}
