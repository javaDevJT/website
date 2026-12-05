package com.jtdev.website.runner;

public record RunnerStatsSnapshot(
        String reportedAt,
        int windowHours,
        int jobsCompleted,
        int jobsSucceeded,
        int jobsFailed,
        long jobSeconds,
        Integer meanQueueSeconds,
        Integer p95QueueSeconds) {
}
