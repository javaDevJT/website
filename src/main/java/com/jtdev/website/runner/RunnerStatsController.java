package com.jtdev.website.runner;

import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.http.codec.ServerSentEvent;
import org.springframework.http.server.reactive.ServerHttpResponse;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.server.ResponseStatusException;
import reactor.core.publisher.Flux;

import java.time.Duration;
import java.util.Map;
import java.util.concurrent.Semaphore;

@RestController
public class RunnerStatsController {
    private static final Duration UPDATE_INTERVAL = Duration.ofSeconds(15);
    private static final Duration STREAM_DURATION = Duration.ofMinutes(5);
    private static final Duration RECONNECT_DELAY = Duration.ofSeconds(5);
    private final Semaphore streams = new Semaphore(64);
    private final RunnerStatsStore store;

    public RunnerStatsController(RunnerStatsStore store) {
        this.store = store;
    }

    @GetMapping(path = "/api/runner-stats/stream", produces = MediaType.TEXT_EVENT_STREAM_VALUE)
    public Flux<ServerSentEvent<Object>> stream(ServerHttpResponse response) {
        response.getHeaders().setCacheControl("no-store, no-transform");
        response.getHeaders().set("X-Accel-Buffering", "no");

        return Flux.defer(() -> {
            if (!streams.tryAcquire()) {
                return Flux.error(new ResponseStatusException(HttpStatus.SERVICE_UNAVAILABLE));
            }
            return Flux.interval(Duration.ZERO, UPDATE_INTERVAL)
                    .onBackpressureLatest()
                    .map(ignored -> currentEvent())
                    .take(STREAM_DURATION)
                    .doFinally(signal -> streams.release());
        });
    }

    private ServerSentEvent<Object> currentEvent() {
        RunnerStatsSnapshot snapshot = store.latest();
        ServerSentEvent.Builder<Object> event = ServerSentEvent.builder();
        return event.retry(RECONNECT_DELAY)
                .event(snapshot == null ? "waiting" : "snapshot")
                .data(snapshot == null ? Map.of() : snapshot)
                .build();
    }
}
