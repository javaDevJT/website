package com.jtdev.website.runner;

import io.netty.handler.ssl.ClientAuth;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.boot.autoconfigure.condition.ConditionalOnProperty;
import org.springframework.stereotype.Component;
import reactor.core.publisher.Mono;
import reactor.netty.DisposableServer;
import reactor.netty.http.HttpProtocol;
import reactor.netty.http.Http11SslContextSpec;
import reactor.netty.http.server.HttpServer;
import reactor.netty.http.server.HttpServerRequest;
import reactor.netty.http.server.HttpServerResponse;

import java.io.File;
import java.time.Duration;

@Component
@ConditionalOnProperty(name = "website.runner.stats.intake.enabled", havingValue = "true")
public class RunnerStatsIntake implements AutoCloseable {
    private final DisposableServer server;

    public RunnerStatsIntake(
            RunnerStatsStore store,
            @Value("${website.runner.stats.intake.address:127.0.0.1}") String address,
            @Value("${website.runner.stats.intake.port:8444}") int port,
            @Value("${website.runner.stats.intake.tls.certificate}") File certificate,
            @Value("${website.runner.stats.intake.tls.key}") File privateKey,
            @Value("${website.runner.stats.intake.tls.collector.ca}") File collectorCa) {
        Http11SslContextSpec tls = Http11SslContextSpec.forServer(certificate, privateKey)
                .configure(builder -> builder.trustManager(collectorCa)
                        .clientAuth(ClientAuth.REQUIRE)
                        .protocols("TLSv1.3", "TLSv1.2"));

        // This listener is separate from Spring's public HTTP routes.
        server = HttpServer.create()
                .host(address)
                .port(port)
                .protocol(HttpProtocol.HTTP11)
                .secure(spec -> spec.sslContext(tls).handshakeTimeout(Duration.ofSeconds(5)))
                .httpRequestDecoder(decoder -> decoder.maxInitialLineLength(256).maxHeaderSize(2048))
                .requestTimeout(Duration.ofSeconds(5))
                .idleTimeout(Duration.ofSeconds(10))
                .route(routes -> routes.post("/snapshot", (request, response) -> receive(store, request, response)))
                .bindNow(Duration.ofSeconds(10));
    }

    private static Mono<Void> receive(RunnerStatsStore store, HttpServerRequest request, HttpServerResponse response) {
        response.keepAlive(false);
        if (!"application/json".equalsIgnoreCase(request.requestHeaders().get("Content-Type"))) {
            return response.status(415).send();
        }
        if (request.requestHeaders().contains("Transfer-Encoding")) {
            return response.status(411).send();
        }

        int size = request.requestHeaders().getInt("Content-Length", 0);
        if (size <= 0 || size > RunnerStatsStore.MAX_BODY_BYTES) {
            return response.status(size > RunnerStatsStore.MAX_BODY_BYTES ? 413 : 400).send();
        }

        return request.receive().aggregate().asByteArray()
                .defaultIfEmpty(new byte[0])
                .flatMap(body -> response.status(body.length == size && store.accept(body) ? 204 : 400).send());
    }

    @Override
    public void close() {
        server.disposeNow();
    }
}
