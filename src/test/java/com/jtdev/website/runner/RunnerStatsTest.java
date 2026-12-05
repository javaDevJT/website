package com.jtdev.website.runner;

import org.junit.jupiter.api.Test;
import org.springframework.core.ParameterizedTypeReference;
import org.springframework.http.MediaType;
import org.springframework.http.codec.ServerSentEvent;
import org.springframework.test.web.reactive.server.WebTestClient;

import java.nio.charset.StandardCharsets;
import java.time.Clock;
import java.time.Instant;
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

    private static boolean accept(RunnerStatsStore store, String json) {
        return store.accept(json.getBytes(StandardCharsets.UTF_8));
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
