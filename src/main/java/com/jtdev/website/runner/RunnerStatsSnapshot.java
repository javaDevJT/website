package com.jtdev.website.runner;

import com.fasterxml.jackson.annotation.JsonInclude;

import java.util.List;

public record RunnerStatsSnapshot(
        String reportedAt,
        int windowHours,
        int jobsCompleted,
        int jobsSucceeded,
        int jobsFailed,
        long jobSeconds,
        Integer meanQueueSeconds,
        Integer p95QueueSeconds,
        @JsonInclude(JsonInclude.Include.NON_NULL) Insights insights) {

    public record Insights(
            List<Integer> hourlyJobs,
            List<Integer> queueBuckets,
            int peakParallelism,
            long overlapSeconds,
            int timedJobs,
            List<Day> days) {
    }

    public record Day(
            String date,
            int jobsCompleted,
            Integer medianQueueSeconds,
            int successStreak,
            boolean complete) {
    }
}
