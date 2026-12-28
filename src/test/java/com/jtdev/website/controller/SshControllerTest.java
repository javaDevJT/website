package com.jtdev.website.controller;

import org.junit.jupiter.api.Test;
import org.springframework.test.web.reactive.server.WebTestClient;

class SshControllerTest {
    private static final String FINGERPRINT = "SHA256:" + "A".repeat(43);

    @Test
    void publishesOnlyAValidHostFingerprint() {
        client(FINGERPRINT).get().uri("/api/content/ssh").exchange().expectStatus().isOk()
                .expectHeader().valueEquals("Cache-Control", "no-store")
                .expectBody().jsonPath("$.enabled").isEqualTo(true)
                .jsonPath("$.fingerprint").isEqualTo(FINGERPRINT);
        client(FINGERPRINT).post().uri("/api/content/ssh").exchange().expectStatus().isEqualTo(405);
    }

    @Test
    void defaultsOffAndNeverReflectsOtherConfiguration() {
        for (String value : new String[]{"", "wrong-key", FINGERPRINT + " extra", FINGERPRINT.substring(0, 49) + "B"}) {
            client(value).get().uri("/api/content/ssh").exchange().expectStatus().isOk()
                    .expectBody().jsonPath("$.enabled").isEqualTo(false)
                    .jsonPath("$.fingerprint").isEqualTo("");
        }
    }

    private WebTestClient client(String value) {
        return WebTestClient.bindToController(new SshController(value)).build();
    }
}
