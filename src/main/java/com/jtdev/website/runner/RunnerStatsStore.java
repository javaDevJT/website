package com.jtdev.website.runner;

import org.springframework.stereotype.Component;
import tools.jackson.core.JacksonException;
import tools.jackson.core.StreamReadFeature;
import tools.jackson.databind.DeserializationFeature;
import tools.jackson.databind.JsonNode;
import tools.jackson.databind.json.JsonMapper;

import java.time.Clock;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneOffset;
import java.time.format.DateTimeParseException;
import java.util.ArrayList;
import java.util.Collection;
import java.util.List;
import java.util.Set;
import java.util.concurrent.atomic.AtomicReference;

@Component
public class RunnerStatsStore {
    static final int MAX_BODY_BYTES = 8_192;
    private static final int MAX_LEGACY_BODY_BYTES = 512;
    private static final int WINDOW_HOURS = 24;
    private static final int MAX_JOBS = 100_000;
    private static final int MAX_DAILY_JOBS = 200_000;
    private static final int MAX_JOB_SECONDS = 7 * 24 * 60 * 60;
    private static final int MAX_QUEUE_SECONDS = 30 * 24 * 60 * 60;
    private static final Duration MIN_SAMPLE_INTERVAL = Duration.ofSeconds(10);
    private static final Duration MAX_SAMPLE_AGE = Duration.ofMinutes(2);
    private static final Duration MAX_CLOCK_SKEW = Duration.ofSeconds(10);
    private static final Set<String> BASE_FIELDS = Set.of("reportedAt", "windowHours", "jobsCompleted",
            "jobsSucceeded", "jobsFailed", "jobSeconds", "meanQueueSeconds", "p95QueueSeconds");
    private static final Set<String> FULL_FIELDS = Set.of("reportedAt", "windowHours", "jobsCompleted",
            "jobsSucceeded", "jobsFailed", "jobSeconds", "meanQueueSeconds", "p95QueueSeconds", "insights");
    private static final Set<String> INSIGHT_FIELDS = Set.of("hourlyJobs", "queueBuckets", "peakParallelism",
            "overlapSeconds", "timedJobs", "days");
    private static final Set<String> DAY_FIELDS = Set.of("date", "jobsCompleted", "medianQueueSeconds",
            "successStreak", "complete");
    private static final JsonMapper MAPPER = JsonMapper.builder()
            .enable(StreamReadFeature.STRICT_DUPLICATE_DETECTION)
            .enable(DeserializationFeature.FAIL_ON_TRAILING_TOKENS)
            .build();

    private record Sample(Instant reportedAt, RunnerStatsSnapshot snapshot) {
    }

    private final AtomicReference<Sample> latest = new AtomicReference<>();
    private final Clock clock;

    public RunnerStatsStore() {
        this(Clock.systemUTC());
    }

    RunnerStatsStore(Clock clock) {
        this.clock = clock;
    }

    public RunnerStatsSnapshot latest() {
        Sample sample = latest.get();
        return sample == null ? null : sample.snapshot();
    }

    boolean accept(byte[] body) {
        if (body.length == 0 || body.length > MAX_BODY_BYTES) {
            return false;
        }

        final Sample sample;
        try {
            sample = parse(MAPPER.readTree(body), body.length);
        } catch (JacksonException | IllegalArgumentException | DateTimeParseException rejected) {
            return false;
        }

        Sample stored = latest.updateAndGet(current -> current == null
                || !sample.reportedAt().isBefore(current.reportedAt().plus(MIN_SAMPLE_INTERVAL))
                ? sample : current);
        return stored == sample;
    }

    private Sample parse(JsonNode node, int bodyBytes) {
        if (!node.isObject()) {
            throw new IllegalArgumentException("Unexpected snapshot fields");
        }
        Collection<String> fields = node.propertyNames();
        boolean hasInsights = fields.equals(FULL_FIELDS);
        if ((!hasInsights && !fields.equals(BASE_FIELDS)) || (bodyBytes > MAX_LEGACY_BODY_BYTES && !hasInsights)) {
            throw new IllegalArgumentException("Unexpected snapshot fields");
        }

        JsonNode reportedAtNode = node.get("reportedAt");
        if (!reportedAtNode.isString()) {
            throw new IllegalArgumentException("Expected reportedAt string");
        }
        Instant reportedAt = Instant.parse(reportedAtNode.asString());
        Instant now = clock.instant();
        if (reportedAt.isBefore(now.minus(MAX_SAMPLE_AGE)) || reportedAt.isAfter(now.plus(MAX_CLOCK_SKEW))) {
            throw new IllegalArgumentException("Snapshot outside reporting window");
        }

        int windowHours = (int) count(node.get("windowHours"), WINDOW_HOURS);
        int completed = (int) count(node.get("jobsCompleted"), MAX_JOBS);
        int succeeded = (int) count(node.get("jobsSucceeded"), completed);
        int failed = (int) count(node.get("jobsFailed"), completed - succeeded);
        long jobSeconds = count(node.get("jobSeconds"), (long) completed * MAX_JOB_SECONDS);
        Integer meanQueue = queueSeconds(node.get("meanQueueSeconds"));
        Integer p95Queue = queueSeconds(node.get("p95QueueSeconds"));
        if (windowHours != WINDOW_HOURS || ((meanQueue == null) != (p95Queue == null))
                || (completed == 0 && meanQueue != null)) {
            throw new IllegalArgumentException("Inconsistent snapshot");
        }

        RunnerStatsSnapshot.Insights insights = hasInsights
                ? parseInsights(node.get("insights"), reportedAt, completed, jobSeconds, meanQueue != null)
                : null;
        return new Sample(reportedAt, new RunnerStatsSnapshot(reportedAt.toString(), windowHours,
                completed, succeeded, failed, jobSeconds, meanQueue, p95Queue, insights));
    }

    private RunnerStatsSnapshot.Insights parseInsights(
            JsonNode node, Instant reportedAt, int completed, long jobSeconds, boolean hasQueueSummary) {
        if (!node.isObject() || !node.propertyNames().equals(INSIGHT_FIELDS)) {
            throw new IllegalArgumentException("Unexpected insights fields");
        }

        List<Integer> hourlyJobs = integerArray(node.get("hourlyJobs"), 24, MAX_JOBS);
        long hourlyTotal = 0;
        for (int count : hourlyJobs) {
            hourlyTotal += count;
        }
        if (hourlyTotal != completed) {
            throw new IllegalArgumentException("Hourly counts do not match rolling total");
        }

        List<Integer> queueBuckets = integerArray(node.get("queueBuckets"), 8, MAX_JOBS);
        long queueTotal = 0;
        for (int count : queueBuckets) {
            queueTotal += count;
        }
        if (queueTotal > completed || (queueTotal > 0) != hasQueueSummary) {
            throw new IllegalArgumentException("Inconsistent queue buckets");
        }

        int timedJobs = (int) count(node.get("timedJobs"), completed);
        int peakParallelism = (int) count(node.get("peakParallelism"), MAX_JOBS);
        long overlapSeconds = count(node.get("overlapSeconds"), jobSeconds);
        if (peakParallelism > timedJobs || jobSeconds > (long) timedJobs * MAX_JOB_SECONDS) {
            throw new IllegalArgumentException("Inconsistent duration metrics");
        }

        List<RunnerStatsSnapshot.Day> days = parseDays(node.get("days"), reportedAt);
        return new RunnerStatsSnapshot.Insights(hourlyJobs, queueBuckets, peakParallelism,
                overlapSeconds, timedJobs, days);
    }

    private List<RunnerStatsSnapshot.Day> parseDays(JsonNode node, Instant reportedAt) {
        if (!node.isArray() || node.size() < 1 || node.size() > 30) {
            throw new IllegalArgumentException("Expected 1 to 30 daily buckets");
        }

        LocalDate reportDay = reportedAt.atZone(ZoneOffset.UTC).toLocalDate();
        LocalDate firstDay = reportDay.minusDays(node.size() - 1L);
        List<RunnerStatsSnapshot.Day> days = new ArrayList<>(node.size());
        int index = 0;
        for (JsonNode dayNode : node) {
            if (!dayNode.isObject() || !dayNode.propertyNames().equals(DAY_FIELDS)) {
                throw new IllegalArgumentException("Unexpected daily fields");
            }

            JsonNode dateNode = dayNode.get("date");
            if (!dateNode.isString()) {
                throw new IllegalArgumentException("Expected daily date string");
            }
            String dateString = dateNode.asString();
            LocalDate date = LocalDate.parse(dateString);
            if (!date.toString().equals(dateString) || !date.equals(firstDay.plusDays(index))) {
                throw new IllegalArgumentException("Daily dates must be consecutive through today");
            }

            int dayJobs = (int) count(dayNode.get("jobsCompleted"), MAX_DAILY_JOBS);
            JsonNode medianNode = dayNode.get("medianQueueSeconds");
            Integer medianQueue = medianNode.isNull() ? null : (int) count(medianNode, MAX_QUEUE_SECONDS);
            int successStreak = (int) count(dayNode.get("successStreak"), dayJobs);
            JsonNode completeNode = dayNode.get("complete");
            if (!completeNode.isBoolean()) {
                throw new IllegalArgumentException("Expected complete boolean");
            }
            boolean complete = completeNode.booleanValue();
            if ((complete && !date.isBefore(reportDay)) || (dayJobs == 0 && (medianQueue != null || successStreak != 0))) {
                throw new IllegalArgumentException("Inconsistent daily metrics");
            }

            days.add(new RunnerStatsSnapshot.Day(dateString, dayJobs, medianQueue, successStreak, complete));
            index++;
        }
        return List.copyOf(days);
    }

    private static List<Integer> integerArray(JsonNode node, int expectedSize, long maximum) {
        if (!node.isArray() || node.size() != expectedSize) {
            throw new IllegalArgumentException("Unexpected metrics array size");
        }
        List<Integer> values = new ArrayList<>(expectedSize);
        for (JsonNode value : node) {
            values.add((int) count(value, maximum));
        }
        return List.copyOf(values);
    }

    private static Integer queueSeconds(JsonNode node) {
        return node.isNull() ? null : (int) count(node, MAX_QUEUE_SECONDS);
    }

    private static long count(JsonNode node, long maximum) {
        if (!node.isIntegralNumber() || !node.canConvertToLong()) {
            throw new IllegalArgumentException("Expected an integer");
        }
        long value = node.longValue();
        if (value < 0 || value > maximum) {
            throw new IllegalArgumentException("Integer outside permitted range");
        }
        return value;
    }
}
