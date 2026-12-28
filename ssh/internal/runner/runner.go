// Package runner renders a read-only, aggregate-only runner telemetry console.
package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
	"time"
)

const (
	maxQueueSeconds = uint64(30 * 86400)
	maxJobSeconds   = uint64(7 * 86400)
)

var timestampPattern = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z$`)

// Day is an aggregate for one UTC calendar day.
type Day struct {
	Date               string
	JobsCompleted      uint64
	MedianQueueSeconds *uint64
	SuccessStreak      uint64
	Complete           bool
}

// Insights contains optional extended-publisher aggregates.
type Insights struct {
	HourlyJobs      [24]uint64
	QueueBuckets    [8]uint64
	PeakParallelism uint64
	OverlapSeconds  uint64
	TimedJobs       uint64
	Days            []Day
}

// Snapshot is the validated public aggregate. It deliberately has no job,
// repository, workflow, worker, or log fields.
type Snapshot struct {
	ReportedAt       time.Time
	WindowHours      uint64
	JobsCompleted    uint64
	JobsSucceeded    uint64
	JobsFailed       uint64
	JobSeconds       uint64
	MeanQueueSeconds *uint64
	P95QueueSeconds  *uint64
	Insights         *Insights
}

// Parse validates either the original eight-field report or its extended
// nine-field form. Duplicate and unknown fields are rejected at every level.
func Parse(data []byte) (*Snapshot, error) {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	value, err := parseJSONValue(dec)
	if err != nil {
		return nil, fmt.Errorf("invalid runner report: %w", err)
	}
	if _, err = dec.Token(); err != io.EOF {
		return nil, errors.New("invalid runner report: trailing JSON data")
	}
	root, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("runner report must be an object")
	}
	_, hasInsights := root["insights"]
	expectedFields := 8
	if hasInsights {
		expectedFields = 9
	}
	if len(root) != expectedFields {
		return nil, errors.New("runner report has an unexpected field count")
	}
	for _, key := range []string{"reportedAt", "windowHours", "jobsCompleted", "jobsSucceeded", "jobsFailed", "jobSeconds", "meanQueueSeconds", "p95QueueSeconds"} {
		if _, found := root[key]; !found {
			return nil, fmt.Errorf("runner report is missing %q", key)
		}
	}

	stamp, ok := root["reportedAt"].(string)
	if !ok || !timestampPattern.MatchString(stamp) {
		return nil, errors.New("reportedAt must be an RFC3339 UTC timestamp")
	}
	reportedAt, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return nil, errors.New("reportedAt must be a valid RFC3339 UTC timestamp")
	}
	window, err := readCount(root["windowHours"], 24)
	if err != nil || window != 24 {
		return nil, errors.New("windowHours must be 24")
	}
	completed, err := readCount(root["jobsCompleted"], 100_000)
	if err != nil {
		return nil, errors.New("invalid jobsCompleted")
	}
	succeeded, err := readCount(root["jobsSucceeded"], completed)
	if err != nil {
		return nil, errors.New("invalid jobsSucceeded")
	}
	failed, err := readCount(root["jobsFailed"], completed-succeeded)
	if err != nil {
		return nil, errors.New("invalid jobsFailed")
	}
	jobSeconds, err := readCount(root["jobSeconds"], completed*maxJobSeconds)
	if err != nil {
		return nil, errors.New("invalid jobSeconds")
	}
	meanQueue, err := readNullableCount(root["meanQueueSeconds"], maxQueueSeconds)
	if err != nil {
		return nil, errors.New("invalid meanQueueSeconds")
	}
	p95Queue, err := readNullableCount(root["p95QueueSeconds"], maxQueueSeconds)
	if err != nil || (meanQueue == nil) != (p95Queue == nil) || (completed == 0 && meanQueue != nil) {
		return nil, errors.New("invalid p95QueueSeconds")
	}

	s := &Snapshot{
		ReportedAt: reportedAt.UTC(), WindowHours: window,
		JobsCompleted: completed, JobsSucceeded: succeeded, JobsFailed: failed,
		JobSeconds: jobSeconds, MeanQueueSeconds: meanQueue, P95QueueSeconds: p95Queue,
	}
	if raw, present := root["insights"]; present {
		insights, err := parseInsights(raw, s)
		if err != nil {
			return nil, fmt.Errorf("invalid insights: %w", err)
		}
		s.Insights = insights
	}
	return s, nil
}

// parseJSONValue consumes a JSON value while checking object-key uniqueness.
func parseJSONValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, isDelim := tok.(json.Delim)
	if !isDelim {
		return tok, nil
	}
	switch delim {
	case '{':
		result := make(map[string]any)
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("object key is not a string")
			}
			if _, exists := result[key]; exists {
				return nil, fmt.Errorf("duplicate field %q", key)
			}
			value, err := parseJSONValue(dec)
			if err != nil {
				return nil, err
			}
			result[key] = value
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim('}') {
			return nil, errors.New("unterminated object")
		}
		return result, nil
	case '[':
		result := make([]any, 0)
		for dec.More() {
			value, err := parseJSONValue(dec)
			if err != nil {
				return nil, err
			}
			result = append(result, value)
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim(']') {
			return nil, errors.New("unterminated array")
		}
		return result, nil
	default:
		return nil, errors.New("unexpected JSON delimiter")
	}
}

func readCount(value any, max uint64) (uint64, error) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, errors.New("expected an integer")
	}
	n, err := number.Int64()
	if err != nil || n < 0 || uint64(n) > max {
		return 0, errors.New("integer outside allowed range")
	}
	return uint64(n), nil
}

func readNullableCount(value any, max uint64) (*uint64, error) {
	if value == nil {
		return nil, nil
	}
	n, err := readCount(value, max)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func parseInsights(value any, s *Snapshot) (*Insights, error) {
	obj, ok := value.(map[string]any)
	if !ok || len(obj) != 6 {
		return nil, errors.New("expected exactly six fields")
	}
	for _, key := range []string{"hourlyJobs", "queueBuckets", "peakParallelism", "overlapSeconds", "timedJobs", "days"} {
		if _, found := obj[key]; !found {
			return nil, fmt.Errorf("missing %q", key)
		}
	}
	out := &Insights{}
	hourly, ok := obj["hourlyJobs"].([]any)
	if !ok || len(hourly) != len(out.HourlyJobs) {
		return nil, errors.New("hourlyJobs must contain 24 counts")
	}
	var hourTotal uint64
	for i, value := range hourly {
		n, err := readCount(value, 100_000)
		if err != nil {
			return nil, errors.New("invalid hourlyJobs count")
		}
		out.HourlyJobs[i] = n
		hourTotal += n
	}
	if hourTotal != s.JobsCompleted {
		return nil, errors.New("hourlyJobs must sum to jobsCompleted")
	}
	buckets, ok := obj["queueBuckets"].([]any)
	if !ok || len(buckets) != len(out.QueueBuckets) {
		return nil, errors.New("queueBuckets must contain eight counts")
	}
	var queueTotal uint64
	for i, value := range buckets {
		n, err := readCount(value, 100_000)
		if err != nil {
			return nil, errors.New("invalid queueBuckets count")
		}
		out.QueueBuckets[i] = n
		queueTotal += n
	}
	if queueTotal > s.JobsCompleted || (queueTotal == 0) != (s.MeanQueueSeconds == nil) {
		return nil, errors.New("queueBuckets do not match queue summary")
	}
	var err error
	if out.TimedJobs, err = readCount(obj["timedJobs"], s.JobsCompleted); err != nil || s.JobSeconds > out.TimedJobs*maxJobSeconds {
		return nil, errors.New("invalid timedJobs")
	}
	if out.PeakParallelism, err = readCount(obj["peakParallelism"], out.TimedJobs); err != nil {
		return nil, errors.New("invalid peakParallelism")
	}
	if out.OverlapSeconds, err = readCount(obj["overlapSeconds"], s.JobSeconds); err != nil {
		return nil, errors.New("invalid overlapSeconds")
	}
	days, ok := obj["days"].([]any)
	if !ok || len(days) < 1 || len(days) > 30 {
		return nil, errors.New("days must contain one to 30 entries")
	}
	out.Days = make([]Day, 0, len(days))
	lastDay := s.ReportedAt.UTC().Truncate(24 * time.Hour)
	for i, raw := range days {
		dayObj, ok := raw.(map[string]any)
		if !ok || len(dayObj) != 5 {
			return nil, errors.New("each day must have exactly five fields")
		}
		for _, key := range []string{"date", "jobsCompleted", "medianQueueSeconds", "successStreak", "complete"} {
			if _, found := dayObj[key]; !found {
				return nil, fmt.Errorf("day is missing %q", key)
			}
		}
		date, ok := dayObj["date"].(string)
		expected := lastDay.AddDate(0, 0, i-len(days)+1).Format("2006-01-02")
		if !ok || date != expected {
			return nil, errors.New("days must be consecutive and end on reportedAt UTC date")
		}
		jobs, err := readCount(dayObj["jobsCompleted"], 200_000)
		if err != nil {
			return nil, errors.New("invalid daily jobsCompleted")
		}
		median, err := readNullableCount(dayObj["medianQueueSeconds"], maxQueueSeconds)
		if err != nil || (jobs == 0 && median != nil) {
			return nil, errors.New("invalid medianQueueSeconds")
		}
		streak, err := readCount(dayObj["successStreak"], jobs)
		if err != nil {
			return nil, errors.New("invalid successStreak")
		}
		complete, ok := dayObj["complete"].(bool)
		if !ok || (i == len(days)-1 && complete) {
			return nil, errors.New("invalid daily complete flag")
		}
		out.Days = append(out.Days, Day{Date: date, JobsCompleted: jobs, MedianQueueSeconds: median, SuccessStreak: streak, Complete: complete})
	}
	return out, nil
}

type viewKind uint8

const (
	activityView viewKind = iota
	queueView
	historyView
	recordsView
	tourView
	briefView
)

var viewNames = [...]string{"Activity", "Queue", "History", "Records", "Tour", "Brief"}
var viewFlags = map[string]viewKind{
	"": activityView, "--activity": activityView, "--queue": queueView,
	"--history": historyView, "--records": recordsView, "--tour": tourView, "--brief": briefView,
}
var queueThresholds = [...]uint64{10, 30, 60, 300, 900, 3600, 7200}
var queueLabels = [...]string{"10s", "30s", "60s", "5m", "15m", "60m", "2h"}

// View holds only local navigation and replay state.
type View struct {
	active        viewKind
	selectedHour  int
	selectedQueue int
	selectedDay   int // -1 means latest day
	tourStage     int
	replaying     bool
	replayIndex   int
}

// New creates the requested view. Empty selects activity; unsupported flags
// return an error so the caller can show normal command usage.
func New(flag string) (*View, error) {
	kind, ok := viewFlags[flag]
	if !ok {
		return nil, fmt.Errorf("unknown runner view %q", flag)
	}
	return &View{active: kind, selectedQueue: 1, selectedDay: -1}, nil
}

// Key applies one terminal key name. The parent command owns q and Escape.
func (v *View) Key(key string) {
	if v == nil {
		return
	}
	switch strings.ToLower(key) {
	case "tab":
		v.active = (v.active + 1) % viewKind(len(viewNames))
		if v.active != activityView {
			v.replaying = false
		}
		return
	case "shift+tab":
		v.active = (v.active + viewKind(len(viewNames)) - 1) % viewKind(len(viewNames))
		if v.active != activityView {
			v.replaying = false
		}
		return
	case " ", "space":
		if v.active == activityView {
			if v.replaying {
				v.replaying = false
			} else {
				v.replaying, v.replayIndex, v.selectedHour = true, 0, 0
			}
		}
		return
	}
	if v.replaying {
		v.replaying = false
	}
	switch v.active {
	case activityView:
		switch strings.ToLower(key) {
		case "left", "down":
			v.selectedHour = maxInt(0, v.selectedHour-1)
		case "right", "up":
			v.selectedHour = minInt(23, v.selectedHour+1)
		case "home":
			v.selectedHour = 0
		case "end":
			v.selectedHour = 23
		}
	case queueView:
		switch strings.ToLower(key) {
		case "left", "down":
			v.selectedQueue = maxInt(0, v.selectedQueue-1)
		case "right", "up":
			v.selectedQueue = minInt(len(queueThresholds)-1, v.selectedQueue+1)
		case "home":
			v.selectedQueue = 0
		case "end":
			v.selectedQueue = len(queueThresholds) - 1
		}
	case historyView:
		switch strings.ToLower(key) {
		case "left":
			v.moveDay(-1)
		case "right":
			v.moveDay(1)
		case "up":
			v.moveDay(-7)
		case "down":
			v.moveDay(7)
		case "home":
			v.selectedDay = 0
		case "end":
			v.selectedDay = -1
		}
	case tourView:
		switch strings.ToLower(key) {
		case "left", "up":
			v.tourStage = (v.tourStage + 3) % 4
		case "right", "down":
			v.tourStage = (v.tourStage + 1) % 4
		case "home":
			v.tourStage = 0
		case "end":
			v.tourStage = 3
		}
	}
}

func (v *View) moveDay(delta int) {
	if v.selectedDay == -1 { // follow the newest available day until moved backward
		if delta < 0 {
			v.selectedDay = delta - 1
		}
		return
	}
	if v.selectedDay < -1 {
		v.selectedDay += delta
		if v.selectedDay >= -1 {
			v.selectedDay = -1
		}
		return
	}
	v.selectedDay = maxInt(0, minInt(29, v.selectedDay+delta))
}

// Tick advances active replay by one hour. The caller should invoke this at
// 500ms intervals while the view is active.
func (v *View) Tick() {
	if v == nil || !v.replaying {
		return
	}
	v.replayIndex++
	if v.replayIndex >= 24 {
		v.replaying = false
		return
	}
	v.selectedHour = v.replayIndex
}

// Render returns a width-limited, non-ANSI UTF-8 console frame.
func (v *View) Render(s *Snapshot, now time.Time, width int) string {
	if v == nil {
		return "Runner telemetry\nNo view selected."
	}
	if width < 20 {
		width = 20
	}
	c := canvas{width: width}
	c.add("RUNNER TELEMETRY  /  %s", viewNames[v.active])
	c.add("Views: Activity · Queue · History · Records · Tour · Brief   (Tab / Shift+Tab)")
	if s == nil {
		c.blank()
		c.add("Awaiting first snapshot.")
		c.add("The feed supplies aggregate totals and timing summaries only.")
		return c.String()
	}
	age := now.Sub(s.ReportedAt)
	status := "LIVE"
	if age > 3*time.Minute {
		status = "STALE"
	} else if age < 0 {
		status = "FUTURE REPORT"
	}
	c.add("Report: %s UTC  ·  %s", s.ReportedAt.UTC().Format("Jan 02 2006 15:04:05"), status)
	c.blank()
	switch v.active {
	case activityView:
		v.renderActivity(&c, s)
	case queueView:
		v.renderQueue(&c, s)
	case historyView:
		v.renderHistory(&c, s)
	case recordsView:
		v.renderRecords(&c, s)
	case tourView:
		v.renderTour(&c)
	case briefView:
		v.renderBrief(&c, s)
	}
	c.blank()
	c.add("Aggregate feed · no job or repository details")
	return c.String()
}

func (v *View) renderActivity(c *canvas, s *Snapshot) {
	c.add("COMPLETED  %s     JOB MINUTES  %.1f     MEAN WAIT  %s     P95 WAIT  %s",
		group(s.JobsCompleted), float64(s.JobSeconds)/60, duration(s.MeanQueueSeconds), duration(s.P95QueueSeconds))
	other := s.JobsCompleted - s.JobsSucceeded - s.JobsFailed
	c.add("Outcomes: %s succeeded · %s failed · %s other", group(s.JobsSucceeded), group(s.JobsFailed), group(other))
	if s.Insights == nil {
		c.blank()
		c.add("Hourly chart unavailable: this is an original-format report.")
		return
	}
	if s.Insights.TimedJobs > 0 {
		c.add("Peak parallelism: %s workers · estimated overlap saved: %s", group(s.Insights.PeakParallelism), duration(&s.Insights.OverlapSeconds))
	} else {
		c.add("Peak parallelism: no timing samples")
	}
	busyStart, busyTotal := busiest3(s.Insights.HourlyJobs[:])
	start := s.ReportedAt.Add(-time.Duration(24-busyStart) * time.Hour)
	c.add("Busiest 3 hours: %s–%s UTC · %s jobs", start.Format("15:04"), start.Add(3*time.Hour).Format("15:04"), group(busyTotal))
	c.blank()
	c.add("Hourly completions · oldest to newest · ←/→ or ↑/↓ select · Space replays at 0.5s/step")
	if v.replaying {
		c.add("Replay running · hour %02d of 24", v.selectedHour+1)
	}
	maxValue := uint64(1)
	for _, n := range s.Insights.HourlyJobs {
		if n > maxValue {
			maxValue = n
		}
	}
	for i, n := range s.Insights.HourlyJobs {
		end := s.ReportedAt.Add(-time.Duration(23-i) * time.Hour)
		start := end.Add(-time.Hour)
		prefix := fmt.Sprintf("%c %s-%s ", marker(i == v.selectedHour), start.Format("15:04"), end.Format("15:04"))
		suffix := " " + group(n)
		barWidth := c.width - runeLen(prefix) - runeLen(suffix) - 2
		if barWidth < 1 {
			c.add("%c %02d-%02d %s", marker(i == v.selectedHour), i, (i+1)%24, group(n))
			continue
		}
		filled := int(math.Round(float64(n) / float64(maxValue) * float64(barWidth)))
		if n > 0 && filled == 0 {
			filled = 1
		}
		if filled > barWidth {
			filled = barWidth
		}
		c.add("%s%s%s", prefix, strings.Repeat("#", filled), suffix)
	}
	selected := v.selectedHour
	if selected < 0 || selected >= 24 {
		selected = 0
	}
	end := s.ReportedAt.Add(-time.Duration(23-selected) * time.Hour)
	c.add("Selected: %s–%s UTC · %s jobs", end.Add(-time.Hour).Format("15:04"), end.Format("15:04"), group(s.Insights.HourlyJobs[selected]))
}

func (v *View) renderQueue(c *canvas, s *Snapshot) {
	c.add("QUEUE TIMING")
	c.add("Mean wait: %s    P95 wait: %s", duration(s.MeanQueueSeconds), duration(s.P95QueueSeconds))
	if s.Insights == nil {
		c.blank()
		c.add("Threshold distribution unavailable: this is an original-format report.")
		return
	}
	var total uint64
	for _, n := range s.Insights.QueueBuckets {
		total += n
	}
	idx := maxInt(0, minInt(len(queueThresholds)-1, v.selectedQueue))
	var within uint64
	for i := 0; i <= idx; i++ {
		within += s.Insights.QueueBuckets[i]
	}
	c.blank()
	if total == 0 {
		c.add("No measured queue starts · threshold ≤ %s", queueLabels[idx])
	} else {
		c.add("Threshold ≤ %s: %s of %s measured starts (%.1f%%)", queueLabels[idx], group(within), group(total), float64(within)*100/float64(total))
	}
	c.add("Choose threshold with ←/→ or ↑/↓ · Home/End selects first/last")
	labels := [...]string{"0–10s", ">10–30s", ">30–60s", ">1–5m", ">5–15m", ">15–60m", ">1–2h", ">2h"}
	maxValue := uint64(1)
	for _, n := range s.Insights.QueueBuckets {
		if n > maxValue {
			maxValue = n
		}
	}
	c.blank()
	c.add("Queue distribution · only measured starts are included")
	for i, n := range s.Insights.QueueBuckets {
		prefix := fmt.Sprintf("%c %-8s ", marker(i == idx), labels[i])
		suffix := " " + group(n)
		barWidth := c.width - runeLen(prefix) - runeLen(suffix) - 2
		if barWidth < 1 {
			c.add("%c %s %s", marker(i == idx), labels[i], group(n))
			continue
		}
		filled := int(math.Round(float64(n) / float64(maxValue) * float64(barWidth)))
		if n > 0 && filled == 0 {
			filled = 1
		}
		c.add("%s%s%s", prefix, strings.Repeat("#", filled), suffix)
	}
}

func (v *View) renderHistory(c *canvas, s *Snapshot) {
	if s.Insights == nil {
		c.add("HISTORY")
		c.add("Daily history unavailable: this is an original-format report.")
		return
	}
	days := s.Insights.Days
	if len(days) == 0 {
		c.add("No daily history is available.")
		return
	}
	idx := v.selectedDay
	if idx == -1 {
		idx = len(days) - 1
	} else if idx < -1 {
		idx = maxInt(0, len(days)+idx)
	} else if idx >= len(days) {
		idx = len(days) - 1
	}
	today := days[len(days)-1]
	startDate := time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)
	parsed, _ := time.Parse("2006-01-02", today.Date)
	startDate = parsed.AddDate(0, 0, -7)
	var previous []Day
	var sum uint64
	for _, day := range days {
		date, _ := time.Parse("2006-01-02", day.Date)
		if day.Complete && !date.Before(startDate) && date.Before(parsed) {
			previous = append(previous, day)
			sum += day.JobsCompleted
		}
	}
	c.add("HISTORY · UTC calendar days · ←/→ one day · ↑/↓ seven days · Home/End bounds")
	if len(previous) > 0 {
		average := float64(sum) / float64(len(previous))
		c.add("Latest day: %s jobs · previous complete days average %.1f across %d day(s) · delta %+.1f",
			group(today.JobsCompleted), average, len(previous), float64(today.JobsCompleted)-average)
	} else {
		c.add("Latest day: %s jobs · previous seven complete-day average unavailable", group(today.JobsCompleted))
	}
	c.blank()
	maxValue := uint64(1)
	for _, day := range days {
		if day.JobsCompleted > maxValue {
			maxValue = day.JobsCompleted
		}
	}
	for i, day := range days {
		mark := " "
		if i == idx {
			mark = ">"
		}
		barWidth := c.width - 19
		if barWidth < 1 {
			c.add("%s %s %s jobs", mark, day.Date, group(day.JobsCompleted))
			continue
		}
		filled := int(math.Round(float64(day.JobsCompleted) / float64(maxValue) * float64(barWidth)))
		if day.JobsCompleted > 0 && filled == 0 {
			filled = 1
		}
		label := "partial"
		if day.Complete {
			label = "complete"
		}
		c.add("%s %s %s %s %s", mark, day.Date, strings.Repeat("#", filled), group(day.JobsCompleted), label)
	}
	day := days[idx]
	state := "Partial coverage"
	if day.Complete {
		state = "Complete day"
	} else if idx == len(days)-1 {
		state = "Today · partial"
	}
	c.blank()
	c.add("Selected %s · %s jobs · median queue %s · success streak %s · %s",
		day.Date, group(day.JobsCompleted), duration(day.MedianQueueSeconds), group(day.SuccessStreak), state)
}

func (v *View) renderRecords(c *canvas, s *Snapshot) {
	c.add("RECORDS · complete UTC days only")
	if s.Insights == nil {
		c.add("Daily records unavailable: this is an original-format report.")
		return
	}
	var complete []Day
	for _, day := range s.Insights.Days {
		if day.Complete {
			complete = append(complete, day)
		}
	}
	c.add("Complete days: %s", group(uint64(len(complete))))
	if len(complete) == 0 {
		c.add("Records will appear when a complete day is available.")
		return
	}
	busiest, fastest, streak := complete[0], Day{}, complete[0]
	var fastestFound bool
	for _, day := range complete {
		if day.JobsCompleted > busiest.JobsCompleted {
			busiest = day
		}
		if day.SuccessStreak > streak.SuccessStreak {
			streak = day
		}
		if day.MedianQueueSeconds != nil && (!fastestFound || *day.MedianQueueSeconds < *fastest.MedianQueueSeconds) {
			fastest, fastestFound = day, true
		}
	}
	c.add("Busiest day: %s · %s jobs", busiest.Date, group(busiest.JobsCompleted))
	if fastestFound {
		c.add("Fastest median queue: %s · %s", fastest.Date, duration(fastest.MedianQueueSeconds))
	} else {
		c.add("Fastest median queue: no measured day")
	}
	c.add("Longest success streak: %s · %s jobs", streak.Date, group(streak.SuccessStreak))
}

func (v *View) renderTour(c *canvas) {
	titles := [...]string{
		"A workflow enters the queue",
		"One isolated worker per job",
		"Execution is measured locally",
		"Finish work, then retire the worker",
	}
	texts := [...]string{
		"A GitHub Actions job waits for a worker with the right capabilities. Queue time ends when execution starts.",
		"The controller creates a fresh worker for each job, keeping one run's workspace separate from the next.",
		"The worker runs workflow steps. Execution contributes to job minutes while jobs run in parallel. The public feed receives fleet totals and timing summaries only.",
		"After a job finishes, its worker is removed. Before a controller update, the fleet stops accepting new jobs and lets active jobs finish.",
	}
	stage := v.tourStage % len(titles)
	c.add("JOB TOUR · step %d of %d · ←/→ or ↑/↓ · Home/End", stage+1, len(titles))
	c.blank()
	c.add("%s", titles[stage])
	c.paragraph(texts[stage])
	c.blank()
	c.add("Worker lifecycle: Queue → Provision → Run → Drain")
}

func (v *View) renderBrief(c *canvas, s *Snapshot) {
	c.add("COMPLETED  %s", group(s.JobsCompleted))
	other := s.JobsCompleted - s.JobsSucceeded - s.JobsFailed
	c.add("Succeeded  %s     Failed  %s     Other  %s", group(s.JobsSucceeded), group(s.JobsFailed), group(other))
	pass := "—"
	if s.JobsCompleted > 0 {
		pass = fmt.Sprintf("%.1f%%", float64(s.JobsSucceeded)*100/float64(s.JobsCompleted))
	}
	c.add("Pass rate  %s", pass)
	c.add("Job minutes  %.1f     Mean wait  %s     P95 wait  %s", float64(s.JobSeconds)/60, duration(s.MeanQueueSeconds), duration(s.P95QueueSeconds))
	if s.Insights != nil && s.Insights.TimedJobs > 0 {
		c.add("Peak parallelism  %s workers     Estimated time saved vs serial  %s", group(s.Insights.PeakParallelism), duration(&s.Insights.OverlapSeconds))
	} else {
		c.add("Peak parallelism  —     Estimated time saved vs serial  —")
	}
}

type canvas struct {
	width int
	lines []string
}

func (c *canvas) add(format string, args ...any) {
	c.lines = append(c.lines, clip(fmt.Sprintf(format, args...), c.width))
}

func (c *canvas) blank() { c.lines = append(c.lines, "") }

func (c *canvas) paragraph(text string) {
	words := strings.Fields(text)
	line := ""
	for _, word := range words {
		candidate := word
		if line != "" {
			candidate = line + " " + word
		}
		if runeLen(candidate) <= c.width {
			line = candidate
			continue
		}
		if line != "" {
			c.add("%s", line)
		}
		line = clip(word, c.width)
	}
	if line != "" {
		c.add("%s", line)
	}
}

func (c *canvas) String() string { return strings.Join(c.lines, "\n") }

func clip(s string, width int) string {
	runes := []rune(s)
	if len(runes) <= width {
		return s
	}
	if width <= 1 {
		return string(runes[:width])
	}
	return string(runes[:width-1]) + "…"
}

func runeLen(s string) int { return len([]rune(s)) }

func duration(seconds *uint64) string {
	if seconds == nil {
		return "No data"
	}
	n := *seconds
	if n < 60 {
		return fmt.Sprintf("%ds", n)
	}
	parts := make([]string, 0, 3)
	if hours := n / 3600; hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if minutes := (n % 3600) / 60; minutes > 0 {
		parts = append(parts, fmt.Sprintf("%dm", minutes))
	}
	if remaining := n % 60; remaining > 0 {
		parts = append(parts, fmt.Sprintf("%ds", remaining))
	}
	return strings.Join(parts, " ")
}

func group(n uint64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	first := len(s) % 3
	if first == 0 {
		first = 3
	}
	b.WriteString(s[:first])
	for i := first; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func marker(selected bool) byte {
	if selected {
		return '>'
	}
	return ' '
}

func busiest3(hours []uint64) (int, uint64) {
	if len(hours) < 3 {
		return 0, 0
	}
	bestStart, bestTotal := 0, uint64(0)
	for start := 0; start+2 < len(hours); start++ {
		total := hours[start] + hours[start+1] + hours[start+2]
		if start == 0 || total > bestTotal {
			bestStart, bestTotal = start, total
		}
	}
	return bestStart, bestTotal
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
