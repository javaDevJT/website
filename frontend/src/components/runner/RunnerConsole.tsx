import { useEffect, useRef, useState } from 'react';
import type { CSSProperties, KeyboardEvent } from 'react';
import type { Theme } from '../../hooks/useTheme';
import { runnerViews as VIEW_ORDER, type RunnerStatsSnapshot, type RunnerView } from './model';
import {
  compareTodayToPreviousSevenCalendarDays,
  findBusiestThreeHourWindow,
  selectRunnerRecords,
} from './analytics';
import './RunnerConsole.css';

interface RunnerConsoleProps {
  snapshot: RunnerStatsSnapshot | null;
  status: string;
  theme: Theme;
  initialView: RunnerView;
}

const VIEW_LABELS: Record<RunnerView, string> = {
  activity: 'Activity',
  queue: 'Queue',
  tour: 'Job tour',
  brief: 'Compact',
  history: 'History',
  records: 'Records',
};
const NUMBER = new Intl.NumberFormat('en-US');
const TOUR_STAGES = [
  {
    short: 'Queue',
    title: 'A workflow enters the queue',
    text: 'A GitHub Actions job waits for a worker with the right capabilities. Its queue time ends when execution starts.',
    icon: 'queue',
  },
  {
    short: 'Provision',
    title: 'One isolated worker per job',
    text: 'The controller creates a fresh worker for each job. This keeps one run’s workspace separate from the next.',
    icon: 'worker',
  },
  {
    short: 'Run',
    title: 'Execution is measured locally',
    text: 'The worker runs the workflow steps. Execution time contributes to job minutes even while other jobs run in parallel. The public feed receives fleet totals and timing summaries only.',
    icon: 'run',
  },
  {
    short: 'Drain',
    title: 'Finish work, then retire the worker',
    text: 'After a job finishes, its worker is removed. Before a controller update, the fleet stops accepting new jobs and lets active jobs finish.',
    icon: 'drain',
  },
];

const count = (value: number): string => NUMBER.format(value);

function duration(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined || !Number.isFinite(seconds)) return 'No data';
  const rounded = Math.max(0, Math.round(seconds));
  if (rounded < 60) return rounded + 's';
  const hours = Math.floor(rounded / 3600);
  const minutes = Math.floor((rounded % 3600) / 60);
  const remaining = rounded % 60;
  return [hours ? hours + 'h' : '', minutes ? minutes + 'm' : '', remaining ? remaining + 's' : '']
    .filter(Boolean)
    .join(' ');
}

function jobMinutes(seconds: number): string {
  return new Intl.NumberFormat('en-US', { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(seconds / 60);
}

function utcClock(date: Date): string {
  return new Intl.DateTimeFormat('en-GB', {
    timeZone: 'UTC',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  }).format(date);
}

function formatStamp(value: string): string {
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return 'Timestamp unavailable';
  return new Intl.DateTimeFormat('en-US', {
    timeZone: 'UTC',
    month: 'short',
    day: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  }).format(date) + ' UTC';
}

function formatDay(value: string, options: Intl.DateTimeFormatOptions = { month: 'short', day: 'numeric' }): string {
  const date = new Date(value + 'T00:00:00Z');
  if (!Number.isFinite(date.getTime())) return value;
  return new Intl.DateTimeFormat('en-US', { ...options, timeZone: 'UTC' }).format(date);
}

function hourWindow(index: number, reportedAt: string): string {
  const endMs = Date.parse(reportedAt) - (23 - index) * 60 * 60 * 1000;
  const start = new Date(endMs - 60 * 60 * 1000);
  const end = new Date(endMs);
  return utcClock(start) + '–' + utcClock(end) + ' UTC';
}

function hourRange(startIndex: number, reportedAt: string): string {
  const start = new Date(Date.parse(reportedAt) - (24 - startIndex) * 60 * 60 * 1000);
  const end = new Date(start.getTime() + 3 * 60 * 60 * 1000);
  return utcClock(start) + '–' + utcClock(end) + ' UTC';
}

function useCountPulse(value: string): boolean {
  const previous = useRef<string | null>(null);
  const [pulsing, setPulsing] = useState(false);

  useEffect(() => {
    if (previous.current !== null && previous.current !== value) {
      setPulsing(true);
      const timer = window.setTimeout(() => setPulsing(false), 460);
      previous.current = value;
      return () => window.clearTimeout(timer);
    }
    previous.current = value;
    return undefined;
  }, [value]);

  return pulsing;
}

function Metric({ value, label, emphasized = false }: { value: string; label: string; emphasized?: boolean }) {
  const pulsing = useCountPulse(value);
  return (
    <div className="rc-metric">
      <span className={'rc-metric-value' + (emphasized ? ' rc-accent' : '') + (pulsing ? ' rc-count-change' : '')}>
        {value}
      </span>
      <span className="rc-metric-label">{label}</span>
    </div>
  );
}

function TourIcon({ kind }: { kind: string }) {
  if (kind === 'queue') {
    return (
      <svg viewBox="0 0 56 48" aria-hidden="true">
        <path d="M15 9V4h31v29h-5M10 14V9h31v29h-5M5 14h31v29H5zM11 21l5 5-5 5m9 0h9" />
      </svg>
    );
  }
  if (kind === 'worker') {
    return (
      <svg viewBox="0 0 56 48" aria-hidden="true">
        <path d="M28 4 48 14 28 24 8 14ZM8 14v20l20 10 20-10V14M28 24v20M18 9l20 10v9l5-2v-9L23 7" />
        <path d="m13 29 9 4m-9-8 6 3M49 2v8m-4-4h8M5 3v6M2 6h6" />
      </svg>
    );
  }
  if (kind === 'run') {
    return (
      <svg viewBox="0 0 56 48" aria-hidden="true">
        <path d="M4 6h48v33H4zM4 14h48M9 10h3m3 0h3M12 21l5 5-5 5m10 0h8M16 44h24M28 39v5M32 23l5 5 9-9" />
      </svg>
    );
  }
  return (
    <svg viewBox="0 0 56 48" aria-hidden="true">
      <path d="m22 9-14 7v18l20 10 16-8M8 16l20 10v18m0-18 7-3" strokeDasharray="4 3" />
      <path d="M36 3v10m-5-5h10m5 6v12m-6-6h12M22 16h4m0-12h3m13 26h4" />
    </svg>
  );
}

function getTodayUtc(): string {
  return new Date().toISOString().slice(0, 10);
}

export function RunnerConsole({ snapshot, status, theme, initialView }: RunnerConsoleProps) {
  const [activeView, setActiveView] = useState<RunnerView>(initialView);
  const tabRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const [selectedHour, setSelectedHour] = useState(23);
  const [selectedQueueTarget, setSelectedQueueTarget] = useState(30);
  const [tourStage, setTourStage] = useState(0);
  const [selectedDayDate, setSelectedDayDate] = useState<string | null>(null);
  const [replaying, setReplaying] = useState(false);
  const replayIndex = useRef(0);
  const replayTimer = useRef<number | null>(null);

  useEffect(() => setActiveView(initialView), [initialView]);

  const insights = snapshot?.insights;
  const hourlyJobs = insights?.hourlyJobs;
  const hasHourlyJobs = Array.isArray(hourlyJobs) && hourlyJobs.length === 24;
  const busiestWindow = hasHourlyJobs && snapshot?.jobsCompleted ? findBusiestThreeHourWindow(hourlyJobs) : null;
  const parallelism = insights?.timedJobs
    ? count(insights.peakParallelism) + (insights.peakParallelism === 1 ? ' worker' : ' workers')
    : '—';
  const timeSaved = insights?.timedJobs ? duration(insights.overlapSeconds) : '—';
  const validDays = insights?.days ?? [];
  const selectedDay = validDays.find((day) => day.date === selectedDayDate) ?? validDays[validDays.length - 1] ?? null;
  const historyComparison = compareTodayToPreviousSevenCalendarDays(validDays);
  const todayDate = historyComparison.today?.date ?? getTodayUtc();
  const todayDay = historyComparison.today;
  const previousSevenAverage = historyComparison.previousSevenAverage;
  const otherJobs = snapshot
    ? Math.max(0, snapshot.jobsCompleted - snapshot.jobsSucceeded - snapshot.jobsFailed)
    : null;
  const maxHourlyCount = hasHourlyJobs ? Math.max(1, ...hourlyJobs) : 1;
  const peakHourCount = hasHourlyJobs ? Math.max(...hourlyJobs) : 0;
  const chosenHourCount = hasHourlyJobs ? hourlyJobs[Math.min(selectedHour, 23)] : 0;

  const stopReplay = () => {
    if (replayTimer.current !== null) {
      window.clearInterval(replayTimer.current);
      replayTimer.current = null;
    }
    setReplaying(false);
  };

  useEffect(() => () => {
    if (replayTimer.current !== null) window.clearInterval(replayTimer.current);
  }, []);

  const startReplay = () => {
    if (!hasHourlyJobs) return;
    if (replaying) {
      stopReplay();
      return;
    }
    if (replayTimer.current !== null) window.clearInterval(replayTimer.current);
    replayIndex.current = 0;
    setSelectedHour(0);
    setReplaying(true);
    replayTimer.current = window.setInterval(() => {
      replayIndex.current += 1;
      if (replayIndex.current >= 24) {
        if (replayTimer.current !== null) window.clearInterval(replayTimer.current);
        replayTimer.current = null;
        setReplaying(false);
        return;
      }
      setSelectedHour(replayIndex.current);
    }, 500);
  };

  const activateView = (view: RunnerView, focus = false) => {
    if (view !== 'activity') stopReplay();
    setActiveView(view);
    if (focus) {
      const index = VIEW_ORDER.indexOf(view);
      window.requestAnimationFrame(() => tabRefs.current[index]?.focus());
    }
  };

  const handleTabKeyDown = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    let nextIndex: number | null = null;
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown') nextIndex = (index + 1) % VIEW_ORDER.length;
    if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') nextIndex = (index + VIEW_ORDER.length - 1) % VIEW_ORDER.length;
    if (event.key === 'Home') nextIndex = 0;
    if (event.key === 'End') nextIndex = VIEW_ORDER.length - 1;
    if (nextIndex === null) return;
    event.preventDefault();
    activateView(VIEW_ORDER[nextIndex], true);
  };

  const rootStyle = {
    '--rc-bg': theme.background,
    '--rc-ink': theme.name === 'Classic' ? theme.info : theme.text,
    '--rc-bright': theme.success,
    '--rc-alert': theme.error,
    '--rc-info': theme.info,
    '--rc-prompt': theme.prompt,
  } as CSSProperties;
  const hasSnapshot = snapshot !== null;
  const isLegacy = hasSnapshot && !snapshot.insights;
  const statusText = status.trim() || (hasSnapshot ? 'Live' : 'Waiting for first snapshot');
  const statusLower = statusText.toLowerCase();
  const statusKind =
    statusLower.includes('stale') || statusLower.includes('reconnect') || statusLower.includes('unavailable') || statusLower.includes('error')
      ? 'stale'
      : statusLower.includes('wait') || statusLower.includes('connect')
        ? 'waiting'
        : 'live';
  const feedNote =
    activeView === 'history' || activeView === 'records'
      ? '30-day history · UTC'
      : activeView === 'tour'
        ? 'Architecture tour'
        : isLegacy
          ? 'Core totals · legacy feed'
          : '24h totals · UTC';
  const queueBuckets = insights?.queueBuckets;
  const hasQueueBuckets = Array.isArray(queueBuckets) && queueBuckets.length === 8;
  const queueTotal = hasQueueBuckets ? queueBuckets.reduce((sum, value) => sum + value, 0) : 0;
  const targets = [
    { seconds: 10, label: '10s', throughBucket: 1 },
    { seconds: 30, label: '30s', throughBucket: 2 },
    { seconds: 60, label: '60s', throughBucket: 3 },
    { seconds: 300, label: '5m', throughBucket: 4 },
    { seconds: 900, label: '15m', throughBucket: 5 },
    { seconds: 3600, label: '60m', throughBucket: 6 },
    { seconds: 7200, label: '2h', throughBucket: 7 },
  ];
  const targetIndex = targets.findIndex((target) => target.seconds === selectedQueueTarget);
  const selectedTarget = targets[targetIndex] ?? targets[1];
  const jobsWithinTarget = hasQueueBuckets
    ? queueBuckets.slice(0, selectedTarget.throughBucket).reduce((sum, value) => sum + value, 0)
    : 0;
  const targetPercent = hasQueueBuckets && queueTotal > 0 ? (jobsWithinTarget / queueTotal) * 100 : null;

  const records = selectRunnerRecords(validDays);
  const heatMax = Math.max(1, ...validDays.map((day) => day.jobsCompleted));
  const heatStartOffset = validDays.length
    ? (new Date(validDays[0].date + 'T00:00:00Z').getUTCDay() + 6) % 7
    : 0;

  const selectHourWithKeyboard = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    let nextIndex: number | null = null;
    if (event.key === 'ArrowRight' || event.key === 'ArrowUp') nextIndex = Math.min(23, index + 1);
    if (event.key === 'ArrowLeft' || event.key === 'ArrowDown') nextIndex = Math.max(0, index - 1);
    if (event.key === 'Home') nextIndex = 0;
    if (event.key === 'End') nextIndex = 23;
    if (nextIndex === null) return;
    event.preventDefault();
    stopReplay();
    setSelectedHour(nextIndex);
    requestAnimationFrame(() => document.getElementById('rc-hour-' + nextIndex)?.focus());
  };

  const selectDayWithKeyboard = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    let nextIndex: number | null = null;
    if (event.key === 'ArrowRight') nextIndex = Math.min(validDays.length - 1, index + 1);
    if (event.key === 'ArrowLeft') nextIndex = Math.max(0, index - 1);
    if (event.key === 'ArrowDown') nextIndex = Math.min(validDays.length - 1, index + 7);
    if (event.key === 'ArrowUp') nextIndex = Math.max(0, index - 7);
    if (event.key === 'Home') nextIndex = 0;
    if (event.key === 'End') nextIndex = validDays.length - 1;
    if (nextIndex === null) return;
    event.preventDefault();
    const day = validDays[nextIndex];
    if (!day) return;
    setSelectedDayDate(day.date);
    requestAnimationFrame(() => document.getElementById('rc-day-' + day.date)?.focus());
  };

  return (
    <section className="runner-console" style={rootStyle} aria-label="Runner fleet console">
      <div className="rc-shell">
        <header className="rc-header">
          <div className="rc-brand-row">
            <div className="rc-brand">
              <svg viewBox="0 0 24 20" aria-hidden="true">
                <path d="M1 1h22v7H1zM1 12h22v7H1zM5 4.5h2m2 0h2M5 15.5h2m2 0h2m5-11h3m-3 11h3" />
              </svg>
              <div>
                <span className="rc-kicker">Runner telemetry</span>
                <strong>TrueNAS <span className="rc-brand-slash">/</span> GitHub Actions</strong>
              </div>
            </div>
            <div className={'rc-status rc-status-' + statusKind} role="status" aria-live="polite">
              <span className="rc-status-dot" aria-hidden="true" />
              {statusText}
            </div>
          </div>
          <div className="rc-report-row">
            <span>
              <span className="rc-meta-label">Reported</span>{' '}
              <time dateTime={snapshot?.reportedAt}>{snapshot ? formatStamp(snapshot.reportedAt) : 'Awaiting first report'}</time>
            </span>
            <span className="rc-feed-note">
              {feedNote}
            </span>
          </div>
        </header>

        <nav className="rc-tabs" role="tablist" aria-label="Runner views">
          {VIEW_ORDER.map((view, index) => (
            <button
              key={view}
              ref={(element) => {
                tabRefs.current[index] = element;
              }}
              id={'rc-tab-' + view}
              type="button"
              role="tab"
              aria-selected={activeView === view}
              aria-controls={activeView === view ? 'rc-panel-' + view : undefined}
              tabIndex={activeView === view ? 0 : -1}
              onClick={() => activateView(view)}
              onKeyDown={(event) => handleTabKeyDown(event, index)}
            >
              {VIEW_LABELS[view]}
            </button>
          ))}
        </nav>

        {!hasSnapshot && (
          <div className="rc-empty-state" role="status">
            <span className="rc-empty-mark" aria-hidden="true">···</span>
            <div>
              <strong>No runner report yet</strong>
              <p>The first snapshot will populate totals and available insights here.</p>
            </div>
          </div>
        )}
        {isLegacy && (
          <div className="rc-feed-banner">
            <span className="rc-feed-mark" aria-hidden="true">i</span>
            <span>This feed has core totals only. Hourly, queue distribution and daily history insights are not available.</span>
          </div>
        )}

        <section
          id={'rc-panel-' + activeView}
          className="rc-panel"
          role="tabpanel"
          aria-labelledby={'rc-tab-' + activeView}
          tabIndex={0}
        >
          {activeView === 'activity' && (
            <>
              <div className="rc-metrics">
                <Metric value={snapshot ? count(snapshot.jobsCompleted) : '—'} label="Completed jobs" emphasized />
                <Metric value={snapshot ? jobMinutes(snapshot.jobSeconds) : '—'} label="Job minutes" />
                <Metric value={snapshot ? duration(snapshot.meanQueueSeconds) : '—'} label="Mean wait" />
                <Metric value={snapshot ? duration(snapshot.p95QueueSeconds) : '—'} label="P95 wait" />
              </div>
              <div className="rc-legend" aria-label="Job outcomes">
                <span className="rc-good"><i aria-hidden="true">✓</i>{snapshot ? count(snapshot.jobsSucceeded) : '—'} passed</span>
                <span className="rc-bad"><i aria-hidden="true">×</i>{snapshot ? count(snapshot.jobsFailed) : '—'} failed</span>
                <span className="rc-muted"><i aria-hidden="true">○</i>{otherJobs === null ? '—' : count(otherJobs)} other</span>
              </div>
              <div className="rc-parallel">
                <div>
                  <span className="rc-mini-label">Peak parallelism</span>
                  <strong>{parallelism}</strong>
                </div>
                <div>
                  <span className="rc-mini-label">Estimated time saved vs serial</span>
                  <strong>{timeSaved}</strong>
                </div>
                <span className="rc-parallel-note">Based on overlapping measured job execution</span>
              </div>
              <div className="rc-chart-head">
                <strong>Completions per rolling hour</strong>
                <span className="rc-mini-label">UTC · 24 × 60 min</span>
              </div>
              {hasHourlyJobs && snapshot ? (
                <>
                  <div className="rc-chart" aria-label="Hourly job completions">
                    <div className="rc-y-axis" aria-hidden="true">
                      <span>{count(maxHourlyCount)}</span><span>{count(Math.round(maxHourlyCount * 0.66))}</span><span>{count(Math.round(maxHourlyCount * 0.33))}</span><span>0</span>
                    </div>
                    <div className="rc-plot">
                      <div className="rc-gridline rc-gridline-top" />
                      <div className="rc-gridline rc-gridline-mid-hi" />
                      <div className="rc-gridline rc-gridline-mid-lo" />
                      <div className="rc-gridline rc-gridline-bottom" />
                      <div className="rc-bars" role="group" aria-label="Choose one of the 24 hourly completion bins">
                        {hourlyJobs.map((value, index) => (
                          <button
                            key={index}
                            id={'rc-hour-' + index}
                            type="button"
                            className={
                              'rc-bar' +
                              (selectedHour === index ? ' is-selected' : '') +
                              (replaying && index > selectedHour ? ' is-future' : '')
                            }
                            style={{ '--bar-height': Math.max(1.5, (value / maxHourlyCount) * 100) + '%' } as CSSProperties}
                            aria-label={hourWindow(index, snapshot.reportedAt) + ', ' + count(value) + (value === 1 ? ' job' : ' jobs')}
                            aria-pressed={selectedHour === index}
                            tabIndex={selectedHour === index ? 0 : -1}
                            onClick={() => {
                              stopReplay();
                              setSelectedHour(index);
                            }}
                            onPointerEnter={(event) => {
                              if (event.pointerType === 'mouse' && !replaying) setSelectedHour(index);
                            }}
                            onKeyDown={(event) => selectHourWithKeyboard(event, index)}
                          >
                            {value > 0 && <i aria-hidden="true" />}
                          </button>
                        ))}
                      </div>
                    </div>
                  </div>
                  <div className="rc-time-axis" aria-hidden="true">
                    {[24, 18, 12, 6, 0].map((hoursAgo) => (
                      <span key={hoursAgo}>{utcClock(new Date(Date.parse(snapshot.reportedAt) - hoursAgo * 3600000))}</span>
                    ))}
                  </div>
                  {busiestWindow && (
                    <div className="rc-busiest-window">
                      <strong>Busiest 3h · {hourRange(busiestWindow.startIndex, snapshot.reportedAt)}</strong>
                      <span>
                        {count(busiestWindow.jobsCompleted)} jobs
                        {snapshot.jobsCompleted > 0
                          ? ' · ' + ((busiestWindow.jobsCompleted / snapshot.jobsCompleted) * 100).toFixed(1) + '% of the day'
                          : ''}
                      </span>
                    </div>
                  )}
                  <div className="rc-chart-detail">
                    <div>
                      <strong>{hourWindow(selectedHour, snapshot.reportedAt)}</strong>
                      <span className="rc-detail-dot">·</span>
                      <span>{count(chosenHourCount)} {chosenHourCount === 1 ? 'job' : 'jobs'}</span>
                      {chosenHourCount === peakHourCount && peakHourCount > 0 && <span className="rc-peak">↑ peak</span>}
                    </div>
                    <div className="rc-chart-controls">
                      <button type="button" className="rc-replay" onClick={startReplay} disabled={!hasHourlyJobs} aria-label={replaying ? 'Stop 24 hour replay' : 'Replay 24 hours in 12 seconds'}>
                        <span aria-hidden="true">{replaying ? '■' : '▶'}</span>{replaying ? 'Stop' : 'Replay'}
                      </button>
                      <button
                        type="button"
                        aria-label="Previous hour"
                        disabled={!hasHourlyJobs}
                        onClick={() => {
                          stopReplay();
                          setSelectedHour((selectedHour + 23) % 24);
                        }}
                      >←</button>
                      <button
                        type="button"
                        aria-label="Next hour"
                        disabled={!hasHourlyJobs}
                        onClick={() => {
                          stopReplay();
                          setSelectedHour((selectedHour + 1) % 24);
                        }}
                      >→</button>
                    </div>
                  </div>
                </>
              ) : (
                <div className="rc-chart-empty">Hourly completion bins are not available in this report.</div>
              )}
            </>
          )}

          {activeView === 'queue' && (
            <>
              <div className="rc-queue-intro">
                <div className="rc-queue-stat" aria-live="polite">
                  <strong>{targetPercent === null ? '—' : targetPercent.toFixed(1) + '%'}</strong>
                  <span>started within {selectedTarget.label}</span>
                </div>
                <div className="rc-targets" role="group" aria-label="Queue time target">
                  {targets.map((target) => (
                    <button key={target.seconds} type="button" aria-pressed={selectedQueueTarget === target.seconds} onClick={() => setSelectedQueueTarget(target.seconds)}>
                      {target.label}
                    </button>
                  ))}
                </div>
              </div>
              {hasQueueBuckets ? (
                <>
                  <div className="rc-chart-head">
                    <strong>Queue time distribution</strong>
                    <span className="rc-mini-label">{count(queueTotal)} jobs with queue time</span>
                  </div>
                  <div className="rc-distribution">
                    {[
                      { label: '0–10s', value: queueBuckets[0], through: 1 },
                      { label: '>10–30s', value: queueBuckets[1], through: 2 },
                      { label: '>30–60s', value: queueBuckets[2], through: 3 },
                      { label: '>1–5m', value: queueBuckets[3], through: 4 },
                      { label: '>5–15m', value: queueBuckets[4], through: 5 },
                      { label: '>15–60m', value: queueBuckets[5], through: 6 },
                      { label: '>1–2h', value: queueBuckets[6], through: 7 },
                      { label: 'Over 2h', value: queueBuckets[7], through: 8 },
                    ].map((bucket) => (
                      <div className={'rc-dist-row' + (bucket.through <= selectedTarget.throughBucket ? ' is-within' : '')} key={bucket.label}>
                        <span>{bucket.label}</span>
                        <div className="rc-dist-track" aria-hidden="true">
                          <i style={{ width: (queueTotal > 0 ? (bucket.value / queueTotal) * 100 : 0) + '%' }} />
                        </div>
                        <strong>{count(bucket.value)}</strong>
                      </div>
                    ))}
                  </div>
                  <div className="rc-queue-summary">
                    <span>Mean <strong>{snapshot ? duration(snapshot.meanQueueSeconds) : '—'}</strong></span>
                    <span>P95 <strong>{snapshot ? duration(snapshot.p95QueueSeconds) : '—'}</strong></span>
                    <span className="rc-good">{targetPercent === null ? 'No jobs with queue times reported' : count(jobsWithinTarget) + ' of ' + count(queueTotal) + ' jobs with queue times'}</span>
                  </div>
                  <p className="rc-footnote">Only jobs with recorded queue times are included in the distribution.</p>
                </>
              ) : (
                <>
                  <div className="rc-chart-empty">Queue distribution is not available in this report. Core mean and P95 values remain available.</div>
                  <div className="rc-queue-summary">
                    <span>Mean <strong>{snapshot ? duration(snapshot.meanQueueSeconds) : '—'}</strong></span>
                    <span>P95 <strong>{snapshot ? duration(snapshot.p95QueueSeconds) : '—'}</strong></span>
                  </div>
                </>
              )}
            </>
          )}

          {activeView === 'tour' && (
            <>
              <div className="rc-tour-lede">
                <div>
                  <span className="rc-eyebrow">One job · one short-lived worker</span>
                  <p>Follow a job from the queue to cleanup.</p>
                </div>
                <span className="rc-tour-tag">No live job details</span>
              </div>
              <div className="rc-tour" role="tablist" aria-label="Runner job lifecycle">
                {TOUR_STAGES.map((stage, index) => (
                  <button
                    key={stage.short}
                    type="button"
                    role="tab"
                    aria-controls="rc-tour-description"
                    aria-selected={tourStage === index}
                    tabIndex={tourStage === index ? 0 : -1}
                    onClick={() => setTourStage(index)}
                    onKeyDown={(event) => {
                      let next: number | null = null;
                      if (event.key === 'ArrowRight' || event.key === 'ArrowDown') next = (index + 1) % TOUR_STAGES.length;
                      if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') next = (index + TOUR_STAGES.length - 1) % TOUR_STAGES.length;
                      if (event.key === 'Home') next = 0;
                      if (event.key === 'End') next = TOUR_STAGES.length - 1;
                      if (next !== null) {
                        event.preventDefault();
                        setTourStage(next);
                        requestAnimationFrame(() => document.getElementById('rc-tour-' + next)?.focus());
                      }
                    }}
                    id={'rc-tour-' + index}
                  >
                    <TourIcon kind={stage.icon} />
                    <span>{stage.short}</span>
                  </button>
                ))}
              </div>
              <div
                id="rc-tour-description"
                className="rc-tour-description"
                role="tabpanel"
                aria-labelledby={'rc-tour-' + tourStage}
                aria-live="polite"
              >
                <span className="rc-tour-step">Step {tourStage + 1} / {TOUR_STAGES.length}</span>
                <h3>{TOUR_STAGES[tourStage].title}</h3>
                <p>{TOUR_STAGES[tourStage].text}</p>
              </div>
              <div className="rc-tour-controls">
                <span className="rc-muted">Worker lifecycle</span>
                <div className="rc-chart-controls">
                  <button type="button" aria-label="Previous lifecycle step" onClick={() => setTourStage((tourStage + TOUR_STAGES.length - 1) % TOUR_STAGES.length)}>←</button>
                  <button type="button" aria-label="Next lifecycle step" onClick={() => setTourStage((tourStage + 1) % TOUR_STAGES.length)}>→</button>
                </div>
              </div>
            </>
          )}

          {activeView === 'brief' && (
            <div className="rc-brief">
              <div className="rc-brief-main">
                <div><strong>{snapshot ? count(snapshot.jobsCompleted) : '—'}</strong><span>completed jobs</span></div>
                <div><strong>{snapshot ? jobMinutes(snapshot.jobSeconds) : '—'}</strong><span>job minutes</span></div>
              </div>
              {snapshot ? (
                <div className="rc-outcome-meter" role="img" aria-label={count(snapshot.jobsSucceeded) + ' passed, ' + count(snapshot.jobsFailed) + ' failed, ' + count(otherJobs ?? 0) + ' other'}>
                  {snapshot.jobsSucceeded > 0 && <i className="rc-meter-pass" style={{ flexGrow: snapshot.jobsSucceeded }} />}
                  {snapshot.jobsFailed > 0 && <i className="rc-meter-fail" style={{ flexGrow: snapshot.jobsFailed }} />}
                  {(otherJobs ?? 0) > 0 && <i className="rc-meter-other" style={{ flexGrow: otherJobs ?? 0 }} />}
                </div>
              ) : <div className="rc-outcome-meter rc-meter-empty" aria-hidden="true" />}
              <div className="rc-legend">
                <span className="rc-good"><i aria-hidden="true">✓</i>{snapshot ? count(snapshot.jobsSucceeded) : '—'} passed</span>
                <span className="rc-bad"><i aria-hidden="true">×</i>{snapshot ? count(snapshot.jobsFailed) : '—'} failed</span>
                <span className="rc-muted"><i aria-hidden="true">○</i>{otherJobs === null ? '—' : count(otherJobs)} other</span>
              </div>
              <div className="rc-brief-lines">
                <p><span>Pass rate</span><strong>{snapshot && snapshot.jobsCompleted > 0 ? ((snapshot.jobsSucceeded / snapshot.jobsCompleted) * 100).toFixed(1) + '%' : '—'}</strong></p>
                <p><span>Mean wait</span><strong>{snapshot ? duration(snapshot.meanQueueSeconds) : '—'}</strong></p>
                <p><span>P95 wait</span><strong>{snapshot ? duration(snapshot.p95QueueSeconds) : '—'}</strong></p>
                <p><span>Peak parallelism</span><strong>{parallelism}</strong></p>
                <p><span>Estimated time saved vs serial</span><strong>{timeSaved}</strong></p>
              </div>
            </div>
          )}

          {activeView === 'history' && (
            <>
              <div className="rc-history-summary">
                <div>
                  <span className="rc-mini-label">Today · partial</span>
                  <strong>{todayDay ? count(todayDay.jobsCompleted) : '—'}</strong>
                  <span>jobs completed so far</span>
                </div>
                <div className="rc-compare">
                  <span className="rc-mini-label">Previous 7 UTC days · complete only</span>
                  {previousSevenAverage === null ? (
                    <strong className="rc-compare-value">No complete days in baseline</strong>
                  ) : (
                    <>
                      <strong className="rc-compare-value">
                        {todayDay ? count(todayDay.jobsCompleted) : '—'} vs {previousSevenAverage.toFixed(1)} avg
                      </strong>
                      <span className="rc-muted">{historyComparison.previousCompleteDays.length} complete day{historyComparison.previousCompleteDays.length === 1 ? '' : 's'} in baseline</span>
                    </>
                  )}
                </div>
              </div>
              {validDays.length > 0 ? (
                <>
                  <div className="rc-heat-head">
                    <strong>Completed jobs per day</strong>
                    <span className="rc-mini-label">{validDays.length}-day UTC calendar · stronger color means more jobs</span>
                  </div>
                  <div className="rc-weekdays" aria-hidden="true">
                    {['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'].map((day) => <span key={day}>{day}</span>)}
                  </div>
                  <div className="rc-heatmap" role="group" aria-label="Daily completed jobs, oldest to newest">
                    {Array.from({ length: heatStartOffset }, (_, index) => (
                      <span key={'empty-' + index} className="rc-heat-spacer" aria-hidden="true" />
                    ))}
                    {validDays.map((day, index) => {
                      const intensity = day.jobsCompleted / heatMax;
                      const fill = 9 + Math.round(intensity * 62);
                      const today = day.date === todayDate;
                      const selected = selectedDay?.date === day.date;
                      return (
                        <button
                          key={day.date}
                          id={'rc-day-' + day.date}
                          type="button"
                          className={'rc-heat-cell' + (selected ? ' is-selected' : '') + (!day.complete ? ' is-partial' : '')}
                          style={{ '--heat-fill': fill + '%' } as CSSProperties}
                          aria-label={formatDay(day.date, { weekday: 'long', month: 'long', day: 'numeric', year: 'numeric' }) + ', ' + count(day.jobsCompleted) + ' completed jobs, ' + (day.complete ? 'complete day' : 'partial day') + (today ? ', today' : '')}
                          aria-pressed={selected}
                          tabIndex={selected ? 0 : -1}
                          onClick={() => setSelectedDayDate(day.date)}
                          onKeyDown={(event) => selectDayWithKeyboard(event, index)}
                        >
                          <span>{formatDay(day.date, { day: 'numeric' })}</span>
                        </button>
                      );
                    })}
                  </div>
                  <div className="rc-history-detail">
                    {selectedDay && (
                      <>
                        <strong>{formatDay(selectedDay.date, { weekday: 'long', month: 'long', day: 'numeric' })}</strong>
                        <span>{count(selectedDay.jobsCompleted)} jobs</span>
                        <span>Median queue {duration(selectedDay.medianQueueSeconds)}</span>
                        <span>Success streak {count(selectedDay.successStreak)}</span>
                        <span className={selectedDay.complete ? 'rc-good' : 'rc-partial-label'}>{selectedDay.complete ? 'Complete day' : selectedDay.date === todayDate ? 'Today · partial' : 'Partial coverage'}</span>
                      </>
                    )}
                  </div>
                  <p className="rc-footnote">Today’s count is still growing. The average uses only fully observed days from the previous seven UTC days.</p>
                </>
              ) : (
                <div className="rc-chart-empty">Daily history is not available in this report.</div>
              )}
            </>
          )}

          {activeView === 'records' && (
            <>
              {records.completeDays > 0 ? (
                <>
                  <div className="rc-record-grid">
                    <article className="rc-record">
                      <span className="rc-record-kicker">Busiest day</span>
                      <strong>{records.busiestDay ? count(records.busiestDay.jobsCompleted) : '—'}</strong>
                      <span className="rc-record-unit">completed jobs</span>
                      <span className="rc-record-date">{records.busiestDay ? formatDay(records.busiestDay.date, { weekday: 'short', month: 'short', day: 'numeric' }) : '—'}</span>
                    </article>
                    <article className="rc-record">
                      <span className="rc-record-kicker">Fastest daily median</span>
                      <strong>{records.fastestMedianDay ? duration(records.fastestMedianDay.medianQueueSeconds) : '—'}</strong>
                      <span className="rc-record-unit">queue time</span>
                      <span className="rc-record-date">{records.fastestMedianDay ? formatDay(records.fastestMedianDay.date, { weekday: 'short', month: 'short', day: 'numeric' }) : 'No timed median yet'}</span>
                    </article>
                    <article className="rc-record">
                      <span className="rc-record-kicker">Longest in-day success streak</span>
                      <strong>{records.longestSuccessStreakDay ? count(records.longestSuccessStreakDay.successStreak) : '—'}</strong>
                      <span className="rc-record-unit">successful jobs in a row</span>
                      <span className="rc-record-date">{records.longestSuccessStreakDay ? formatDay(records.longestSuccessStreakDay.date, { weekday: 'short', month: 'short', day: 'numeric' }) : '—'}</span>
                    </article>
                  </div>
                  <p className="rc-footnote">Daily records use complete days in the latest 30 UTC days. The current day is excluded while it is still accumulating.</p>
                </>
              ) : (
                <div className="rc-chart-empty">Records appear after the feed has complete daily reports.</div>
              )}
            </>
          )}
        </section>

        <footer className="rc-footer">
          <span><i className="rc-footer-mark" aria-hidden="true" />Totals and timing summaries</span>
          <span>{insights ? count(insights.timedJobs) + ' jobs with timing' : 'Timing insights unavailable'}</span>
        </footer>
      </div>
    </section>
  );
}
