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
import java.time.format.DateTimeParseException;
import java.util.Set;
import java.util.concurrent.atomic.AtomicReference;

@Component
public class RunnerStatsStore {
    static final int MAX_BODY_BYTES = 512;
    private static final int WINDOW_HOURS = 24;
    private static final int MAX_JOBS = 100_000;
    private static final int MAX_JOB_SECONDS = 7 * 24 * 60 * 60;
    private static final int MAX_QUEUE_SECONDS = 30 * 24 * 60 * 60;
    private static final Duration MIN_SAMPLE_INTERVAL = Duration.ofSeconds(10);
    private static final Duration MAX_SAMPLE_AGE = Duration.ofMinutes(2);
    private static final Duration MAX_CLOCK_SKEW = Duration.ofSeconds(10);
    private static final Set<String> FIELDS = Set.of("reportedAt", "windowHours", "jobsCompleted",
            "jobsSucceeded", "jobsFailed", "jobSeconds", "meanQueueSeconds", "p95QueueSeconds");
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
            sample = parse(MAPPER.readTree(body));
        } catch (JacksonException | IllegalArgumentException | DateTimeParseException rejected) {
            return false;
        }

        Sample stored = latest.updateAndGet(current -> current == null
                || !sample.reportedAt().isBefore(current.reportedAt().plus(MIN_SAMPLE_INTERVAL))
                ? sample : current);
        return stored == sample;
    }

    private Sample parse(JsonNode node) {
        if (!node.isObject() || !node.propertyNames().equals(FIELDS)) {
            throw new IllegalArgumentException("Unexpected snapshot fields");
        }

        Instant reportedAt = Instant.parse(node.get("reportedAt").asString());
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

        return new Sample(reportedAt, new RunnerStatsSnapshot(reportedAt.toString(), windowHours,
                completed, succeeded, failed, jobSeconds, meanQueue, p95Queue));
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
