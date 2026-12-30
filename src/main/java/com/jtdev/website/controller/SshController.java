package com.jtdev.website.controller;

import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.CacheControl;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

import java.util.Base64;

@RestController
public class SshController {
    private final ConnectionInfo info;

    public SshController(@Value("${website.ssh.fingerprint:}") String fingerprint) {
        // The invitation is opt-in. Only publish canonical OpenSSH SHA-256 fingerprints.
        String value = fingerprint.strip();
        boolean enabled = validFingerprint(value);
        info = new ConnectionInfo(enabled, enabled ? value : "");
    }

    private static boolean validFingerprint(String value) {
        if (!value.matches("SHA256:[A-Za-z0-9+/]{43}")) {
            return false;
        }
        String hash = value.substring(7);
        return Base64.getEncoder().withoutPadding().encodeToString(Base64.getDecoder().decode(hash)).equals(hash);
    }

    @GetMapping("/api/content/ssh")
    public ResponseEntity<ConnectionInfo> connectionInfo() {
        return ResponseEntity.ok().cacheControl(CacheControl.noStore()).body(info);
    }

    public record ConnectionInfo(boolean enabled, String fingerprint) {}
}
