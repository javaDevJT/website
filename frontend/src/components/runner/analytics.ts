import type { RunnerDay } from './model';

export interface RunnerHistoryComparison {
  today: RunnerDay | null;
  previousCompleteDays: RunnerDay[];
  previousSevenAverage: number | null;
  deltaFromPreviousSevenAverage: number | null;
}

export interface RunnerRecords {
  completeDays: number;
  busiestDay: RunnerDay | null;
  fastestMedianDay: RunnerDay | null;
  longestSuccessStreakDay: RunnerDay | null;
}

export interface RunnerHourlyWindow {
  startIndex: number;
  endIndex: number;
  jobsCompleted: number;
}

export function compareTodayToPreviousSevenCalendarDays(days: readonly RunnerDay[]): RunnerHistoryComparison {
  const today = days[days.length - 1] ?? null;
  const startDate = today
    ? new Date(Date.parse(today.date + 'T00:00:00Z') - 7 * 86400000).toISOString().slice(0, 10)
    : '';
  const previousCompleteDays = today
    ? days.filter((day) => day.date >= startDate && day.date < today.date && day.complete)
    : [];
  const previousSevenAverage = previousCompleteDays.length
    ? previousCompleteDays.reduce((sum, day) => sum + day.jobsCompleted, 0) / previousCompleteDays.length
    : null;

  return {
    today,
    previousCompleteDays,
    previousSevenAverage,
    deltaFromPreviousSevenAverage:
      today && previousSevenAverage !== null ? today.jobsCompleted - previousSevenAverage : null,
  };
}

export function findBusiestThreeHourWindow(hourlyJobs: readonly number[]): RunnerHourlyWindow | null {
  const width = 3;
  if (hourlyJobs.length < width) return null;

  let bestStart = 0;
  let bestTotal = -1;
  for (let start = 0; start <= hourlyJobs.length - width; start += 1) {
    const total = hourlyJobs[start] + hourlyJobs[start + 1] + hourlyJobs[start + 2];
    if (total > bestTotal) {
      bestStart = start;
      bestTotal = total;
    }
  }

  return { startIndex: bestStart, endIndex: bestStart + width - 1, jobsCompleted: bestTotal };
}

export function selectRunnerRecords(days: readonly RunnerDay[]): RunnerRecords {
  const completeDays = days.filter((day) => day.complete);
  const busiestDay = completeDays.reduce<RunnerDay | null>(
    (best, day) => (best === null || day.jobsCompleted > best.jobsCompleted ? day : best),
    null,
  );
  const fastestMedianDay = completeDays
    .filter((day) => day.medianQueueSeconds !== null)
    .reduce<RunnerDay | null>(
      (best, day) =>
        best === null || (day.medianQueueSeconds ?? Infinity) < (best.medianQueueSeconds ?? Infinity) ? day : best,
      null,
    );
  const longestSuccessStreakDay = completeDays.reduce<RunnerDay | null>(
    (best, day) => (best === null || day.successStreak > best.successStreak ? day : best),
    null,
  );

  return { completeDays: completeDays.length, busiestDay, fastestMedianDay, longestSuccessStreakDay };
}
