package com.jtdev.website.runner;

import org.junit.jupiter.api.Test;
import org.springframework.core.ParameterizedTypeReference;
import org.springframework.http.MediaType;
import org.springframework.http.codec.ServerSentEvent;
import org.springframework.test.web.reactive.server.WebTestClient;

import java.nio.charset.StandardCharsets;
import java.time.Clock;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneOffset;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

class RunnerStatsTest {
    private static final Clock CLOCK = Clock.fixed(Instant.parse("2026-12-05T12:00:15Z"), ZoneOffset.UTC);
    private static final String SNAPSHOT = """
            {"reportedAt":"2026-12-05T12:00:00Z","windowHours":24,"jobsCompleted":6,
             "jobsSucceeded":4,"jobsFailed":1,"jobSeconds":1080,"meanQueueSeconds":25,"p95QueueSeconds":56}
            """;

    @Test
    void rejectsUnapprovedFieldsMalformedCountersAndReplayWithoutChangingTheSnapshot() {
        RunnerStatsStore store = new RunnerStatsStore(CLOCK);

        assertFalse(accept(store, SNAPSHOT.replace("\"windowHours\":24", "\"windowHours\":24,\"repository\":\"private\"")));
        assertFalse(accept(store, SNAPSHOT.replace("\"windowHours\":24", "\"windowHours\":24,\"windowHours\":24")));
        assertFalse(accept(store, SNAPSHOT + "{}"));
        assertFalse(accept(store, SNAPSHOT.replace("\"jobsFailed\":1", "\"jobsFailed\":3")));
        assertFalse(accept(store, SNAPSHOT.replace("\"jobsFailed\":1", "\"jobsFailed\":1.0")));
        assertFalse(accept(store, SNAPSHOT.replace("12:00:00Z", "11:45:00Z")));
        assertFalse(accept(store, SNAPSHOT.replace("12:00:00Z", "12:01:00Z")));
        assertFalse(accept(store, SNAPSHOT + " ".repeat(512)));

        assertTrue(accept(store, SNAPSHOT));
        assertFalse(accept(store, SNAPSHOT.replace("\"jobsFailed\":1", "\"jobsFailed\":0")));
        assertFalse(accept(store, SNAPSHOT.replace("12:00:00Z", "12:00:05Z")));
        assertEquals(1, store.latest().jobsFailed());
        assertTrue(accept(store, SNAPSHOT.replace("12:00:00Z", "12:00:15Z")));
    }

    @Test
    void publicStreamEmitsTypedSnapshotsAndHasNoSubmissionRoute() {
        RunnerStatsStore store = new RunnerStatsStore(CLOCK);
        WebTestClient client = WebTestClient.bindToController(new RunnerStatsController(store)).build();

        assertEquals("waiting", firstEvent(client).event());
        assertTrue(accept(store, SNAPSHOT));
        ServerSentEvent<String> event = firstEvent(client);
        assertEquals("snapshot", event.event());
        assertEquals("""
                {"reportedAt":"2026-12-05T12:00:00Z","windowHours":24,"jobsCompleted":6,"jobsSucceeded":4,\
                "jobsFailed":1,"jobSeconds":1080,"meanQueueSeconds":25,"p95QueueSeconds":56}""", event.data());

        client.post().uri("/api/runner-stats/stream").exchange().expectStatus().isEqualTo(405);
        client.post().uri("/snapshot").exchange().expectStatus().isNotFound();
        client.get().uri("/snapshot").exchange().expectStatus().isNotFound();
    }

    @Test
    void acceptsExpandedInsightsAndEmitsThemOverSse() {
        RunnerStatsStore store = new RunnerStatsStore(CLOCK);
        String fullSnapshot = fullSnapshot();

        assertTrue(fullSnapshot.getBytes(StandardCharsets.UTF_8).length > 512);
        assertTrue(accept(store, fullSnapshot));
        assertEquals(24, store.latest().insights().hourlyJobs().size());
        assertEquals(8, store.latest().insights().queueBuckets().size());
        assertEquals(2, store.latest().insights().timedJobs());
        assertEquals(30, store.latest().insights().days().size());

        WebTestClient client = WebTestClient.bindToController(new RunnerStatsController(store)).build();
        ServerSentEvent<String> event = firstEvent(client);
        assertEquals("snapshot", event.event());
        assertTrue(event.data().length() > 512);
        assertTrue(event.data().contains("\"queueBuckets\":[2,1,1,0,0,0,0,0]"));
        assertTrue(event.data().contains("\"timedJobs\":2"));
        assertTrue(event.data().contains("\"days\":[{"));
        assertFalse(event.data().contains("repository"));
    }

    @Test
    void rejectsMalformedExpandedInsightsAndPreservesTheLatestSample() {
        RunnerStatsStore store = new RunnerStatsStore(CLOCK);
        String fullSnapshot = fullSnapshot();
        assertTrue(accept(store, fullSnapshot));

        assertFalse(accept(store, later(fullSnapshot.replace("\"timedJobs\":2", "\"timedJobs\":2,\"repository\":\"private\""))));
        assertFalse(accept(store, later(fullSnapshot.replace("\"successStreak\":2", "\"successStreak\":2,\"source\":\"private\""))));
        assertFalse(accept(store, later(fullSnapshot.replace("\"date\":\"2026-11-06\",\"jobsCompleted\":4",
                "\"date\":\"2026-11-06\",\"jobsCompleted\":200001"))));
        assertFalse(accept(store, later(fullSnapshot.replace("\"date\":\"2026-11-06\"", "\"date\":\"2026-11-07\""))));
        assertFalse(accept(store, later(fullSnapshot.replace("\"peakParallelism\":2", "\"peakParallelism\":3"))));
        assertFalse(accept(store, later(fullSnapshot.replace("\"overlapSeconds\":300", "\"overlapSeconds\":1081"))));
        assertFalse(accept(store, later(fullSnapshot.replace("\"timedJobs\":2", "\"timedJobs\":2.0"))));
        assertFalse(accept(store, later(fullSnapshot.replace("\"complete\":false", "\"complete\":true"))));
        assertFalse(accept(store, later(fullSnapshot.replace("\"queueBuckets\":[2,1,1,0,0,0,0,0]",
                "\"queueBuckets\":[2,1,1,0,2592001,0,0,0]"))));
        assertFalse(accept(store, later(fullSnapshot.replace("\"hourlyJobs\":[6,", "\"hourlyJobs\":[5,"))));
        assertFalse(accept(store, later(fullSnapshot + " ".repeat(8_193))));
        assertEquals("2026-12-05T12:00:00Z", store.latest().reportedAt());
        assertEquals(6, store.latest().jobsCompleted());
    }

    @Test
    void acceptsOneDayColdStartWhenReportedAtIsJustBeforeUtcMidnight() {
        Clock nearMidnightClock = Clock.fixed(Instant.parse("2026-12-06T00:00:05Z"), ZoneOffset.UTC);
        RunnerStatsStore store = new RunnerStatsStore(nearMidnightClock);
        String yesterdaySample = fullSnapshot("2026-12-05T23:59:58Z", LocalDate.parse("2026-12-05"), 1);

        assertTrue(accept(store, yesterdaySample));
        assertEquals(1, store.latest().insights().days().size());
        assertEquals("2026-12-05", store.latest().insights().days().getFirst().date());
        assertFalse(store.latest().insights().days().getFirst().complete());
    }

    private static boolean accept(RunnerStatsStore store, String json) {
        return store.accept(json.getBytes(StandardCharsets.UTF_8));
    }

    private static String fullSnapshot() {
        return fullSnapshot("2026-12-05T12:00:00Z", LocalDate.parse("2026-12-05"), 30);
    }

    private static String later(String json) {
        return json.replace("\"reportedAt\":\"2026-12-05T12:00:00Z\"",
                "\"reportedAt\":\"2026-12-05T12:00:15Z\"");
    }

    private static String fullSnapshot(String reportedAt, LocalDate today, int dayCount) {
        StringBuilder days = new StringBuilder("[");
        for (int index = 0; index < dayCount; index++) {
            if (index > 0) {
                days.append(',');
            }
            LocalDate date = today.minusDays(dayCount - 1L - index);
            days.append("{\"date\":\"").append(date).append("\",\"jobsCompleted\":4,")
                    .append("\"medianQueueSeconds\":25,\"successStreak\":2,\"complete\":")
                    .append(!date.equals(today)).append('}');
        }
        days.append(']');

        return "{\"reportedAt\":\"" + reportedAt + "\",\"windowHours\":24,\"jobsCompleted\":6,"
                + "\"jobsSucceeded\":4,\"jobsFailed\":1,\"jobSeconds\":1080,\"meanQueueSeconds\":25,"
                + "\"p95QueueSeconds\":56,\"insights\":{\"hourlyJobs\":[6" + ",0".repeat(23)
                + "],\"queueBuckets\":[2,1,1,0,0,0,0,0],\"peakParallelism\":2,\"overlapSeconds\":300,"
                + "\"timedJobs\":2,\"days\":" + days + "}}";
    }

    private static ServerSentEvent<String> firstEvent(WebTestClient client) {
        return client.get().uri("/api/runner-stats/stream").accept(MediaType.TEXT_EVENT_STREAM)
                .exchange().expectStatus().isOk()
                .expectHeader().valueEquals("Cache-Control", "no-store, no-transform")
                .expectHeader().valueEquals("X-Accel-Buffering", "no")
                .returnResult(new ParameterizedTypeReference<ServerSentEvent<String>>() {})
                .getResponseBody().blockFirst();
    }
}
