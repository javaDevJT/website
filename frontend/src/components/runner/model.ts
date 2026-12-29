export const runnerViews = ['activity', 'queue', 'history', 'records', 'tour', 'brief'] as const;
export type RunnerView = typeof runnerViews[number];

export function runnerView(args: string[]): RunnerView | undefined {
  if (args.length === 0) return 'activity';
  if (args.length === 1) return runnerViews.find(view => args[0] === '--' + view);
}

export interface RunnerDay {
  date: string;
  jobsCompleted: number;
  medianQueueSeconds: number | null;
  successStreak: number;
  complete: boolean;
}

export interface RunnerInsights {
  hourlyJobs: number[];
  queueBuckets: number[];
  peakParallelism: number;
  overlapSeconds: number;
  timedJobs: number;
  days: RunnerDay[];
}

export interface RunnerStatsSnapshot {
  reportedAt: string;
  windowHours: 24;
  jobsCompleted: number;
  jobsSucceeded: number;
  jobsFailed: number;
  jobSeconds: number;
  meanQueueSeconds: number | null;
  p95QueueSeconds: number | null;
  insights?: RunnerInsights;
}

function object(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value);
}

function count(value: unknown, max: number): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 && value <= max;
}

function queue(value: unknown): value is number | null {
  return value === null || count(value, 30 * 86400);
}

function bins(value: unknown, length: number): value is number[] {
  return Array.isArray(value) && value.length === length && value.every(n => count(n, 100_000));
}

function validInsights(value: unknown, snapshot: RunnerStatsSnapshot): value is RunnerInsights {
  if (!object(value) || Object.keys(value).length !== 6) return false;
  const { hourlyJobs, queueBuckets, peakParallelism, overlapSeconds, timedJobs, days } = value;
  if (!bins(hourlyJobs, 24) || hourlyJobs.reduce((a, b) => a + b) !== snapshot.jobsCompleted ||
      !bins(queueBuckets, 8) || !count(timedJobs, snapshot.jobsCompleted) ||
      snapshot.jobSeconds > timedJobs * 7 * 86400 ||
      !count(peakParallelism, timedJobs) || !count(overlapSeconds, snapshot.jobSeconds) ||
      !Array.isArray(days) || days.length < 1 || days.length > 30) return false;
  const samples = queueBuckets.reduce((a, b) => a + b);
  if (samples > snapshot.jobsCompleted || (samples === 0) !== (snapshot.meanQueueSeconds === null)) return false;
  const now = Date.parse(snapshot.reportedAt);
  return days.every((day, i) => {
    const offset = days.length - 1 - i;
    return object(day) && Object.keys(day).length === 5 &&
      day.date === new Date(now - offset * 86400000).toISOString().slice(0, 10) &&
      count(day.jobsCompleted, 200_000) && count(day.successStreak, day.jobsCompleted) &&
      queue(day.medianQueueSeconds) && (day.jobsCompleted > 0 || day.medianQueueSeconds === null) &&
      typeof day.complete === 'boolean' && (offset > 0 || !day.complete);
  });
}

// An older publisher can continue to supply the original snapshot during rollout.
export function parseRunnerSnapshot(data: string): RunnerStatsSnapshot | null {
  try {
    const value: unknown = JSON.parse(data);
    if (!object(value) || Object.keys(value).length !== ('insights' in value ? 9 : 8)) return null;
    const { reportedAt, windowHours, jobsCompleted, jobsSucceeded, jobsFailed, jobSeconds,
      meanQueueSeconds, p95QueueSeconds, insights } = value;
    if (typeof reportedAt !== 'string' ||
        !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z$/.test(reportedAt) ||
        !Number.isFinite(Date.parse(reportedAt)) || windowHours !== 24 ||
        !count(jobsCompleted, 100_000) || !count(jobsSucceeded, jobsCompleted) ||
        !count(jobsFailed, jobsCompleted - jobsSucceeded) || !count(jobSeconds, jobsCompleted * 7 * 86400) ||
        !queue(meanQueueSeconds) || !queue(p95QueueSeconds) ||
        (meanQueueSeconds === null) !== (p95QueueSeconds === null) ||
        (jobsCompleted === 0 && meanQueueSeconds !== null)) return null;
    const snapshot: RunnerStatsSnapshot = { reportedAt, windowHours, jobsCompleted, jobsSucceeded,
      jobsFailed, jobSeconds, meanQueueSeconds, p95QueueSeconds };
    if (insights !== undefined) {
      if (!validInsights(insights, snapshot)) return null;
      snapshot.insights = insights;
    }
    return snapshot;
  } catch {
    return null;
  }
}
