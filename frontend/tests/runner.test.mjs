import test from 'node:test';
import assert from 'node:assert/strict';
import { parseRunnerSnapshot, runnerView } from '../src/components/runner/model.ts';
import { compareTodayToPreviousSevenCalendarDays, findBusiestThreeHourWindow, selectRunnerRecords } from '../src/components/runner/analytics.ts';

const current = {
  reportedAt: '2026-12-28T00:00:00Z', windowHours: 24, jobsCompleted: 6,
  jobsSucceeded: 4, jobsFailed: 1, jobSeconds: 100, meanQueueSeconds: 28, p95QueueSeconds: 65
};
const today = {
  date: '2026-12-28', jobsCompleted: 0, medianQueueSeconds: null, successStreak: 0, complete: false
};
const insights = {
  hourlyJobs: [...Array(21).fill(0), 1, 2, 3], queueBuckets: [2, 1, 1, 1, 0, 0, 0, 0],
  peakParallelism: 2, overlapSeconds: 20, timedJobs: 5,
  days: [
    { date: '2026-12-27', jobsCompleted: 6, medianQueueSeconds: 20, successStreak: 3, complete: true },
    today
  ]
};
const parse = value => parseRunnerSnapshot(JSON.stringify(value));

test('runner defaults to activity and only accepts one known flag', () => {
  assert.equal(runnerView([]), 'activity');
  for (const view of ['activity', 'queue', 'tour', 'history', 'records', 'brief']) {
    assert.equal(runnerView(['--' + view]), view);
  }
  for (const args of [['--jobs'], ['history'], ['--tour', '--brief']]) {
    assert.equal(runnerView(args), undefined);
  }
});

test('daily comparisons never fill gaps with older dates or treat unavailable days as idle', () => {
  const days = Array.from({ length: 9 }, (_, i) => ({
    ...today, date: '2026-12-' + (i + 20), jobsCompleted: i === 0 ? 1000 : i, complete: i !== 4 && i !== 8
  }));
  const result = compareTodayToPreviousSevenCalendarDays(days);
  assert.equal(result.previousCompleteDays.length, 6);
  assert.equal(result.previousSevenAverage, 4);
  assert.equal(result.deltaFromPreviousSevenAverage, 4);
  assert.equal(compareTodayToPreviousSevenCalendarDays([today]).previousSevenAverage, null);
});

test('busiest stretch is consecutive and can include the newest hour', () => {
  assert.deepEqual(findBusiestThreeHourWindow([12, 1, 0, 7, 8, 9]), {
    startIndex: 3, endIndex: 5, jobsCompleted: 24
  });
  assert.equal(findBusiestThreeHourWindow([]), null);
});

test('only complete days earn records and a missing median cannot win', () => {
  const partial = { ...today, jobsCompleted: 900, medianQueueSeconds: 0, successStreak: 100 };
  const busy = { ...today, date: '2026-12-25', complete: true, jobsCompleted: 20, successStreak: 5 };
  const fast = { ...busy, date: '2026-12-26', jobsCompleted: 14, medianQueueSeconds: 3 };
  const streak = { ...fast, date: '2026-12-27', successStreak: 10, medianQueueSeconds: 9 };
  assert.deepEqual(selectRunnerRecords([busy, fast, streak, partial]), {
    completeDays: 3, busiestDay: busy, fastestMedianDay: fast, longestSuccessStreakDay: streak
  });
  assert.equal(selectRunnerRecords([partial]).busiestDay, null);
  assert.equal(selectRunnerRecords([busy]).fastestMedianDay, null);
});

test('the existing and extended feeds both work during a rolling update', () => {
  for (const snapshot of [current, { ...current, insights }]) assert.deepEqual(parse(snapshot), snapshot);
  const empty = {
    ...current, jobsCompleted: 0, jobsSucceeded: 0, jobsFailed: 0, jobSeconds: 0,
    meanQueueSeconds: null, p95QueueSeconds: null,
    insights: { hourlyJobs: Array(24).fill(0), queueBuckets: Array(8).fill(0),
      peakParallelism: 0, overlapSeconds: 0, timedJobs: 0, days: [today] }
  };
  assert.deepEqual(parse(empty), empty);
});

test('rejects malformed, inconsistent, or unexpected fields at every depth', () => {
  assert.equal(parseRunnerSnapshot('{'), null);
  for (const override of [{ jobsFailed: 3 }, { reportedAt: 'tomorrow' }, { jobSeconds: -1 },
    { meanQueueSeconds: null }, { repository: 'private' }, { insights: null }]) {
    assert.equal(parse({ ...current, ...override }), null);
  }
  for (const override of [
    { hourlyJobs: [6] }, { hourlyJobs: Array(24).fill(0) }, { queueBuckets: [2, 5, 0, 0, 0, 0, 0, 0] },
    { queueBuckets: [1.5, 0, 0, 0, 0, 0, 0, 0] }, { peakParallelism: 6 }, { overlapSeconds: 101 },
    { jobName: 'private' }, { days: [] }, { days: [{ ...today, id: 4 }] },
    { days: [{ ...today, complete: true }] }, { days: [{ ...today, successStreak: 1 }] },
    { days: [{ ...today, date: '2026-12-26' }, today] }
  ]) {
    assert.equal(parse({ ...current, insights: { ...insights, ...override } }), null);
  }
});
