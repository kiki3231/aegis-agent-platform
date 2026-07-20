package com.agentplatform.admin.security;

import org.junit.jupiter.api.Test;

import java.time.Duration;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class JwtServiceTest {

    @Test
    void issueAndParseRoundTrip() {
        JwtService jwt = new JwtService(
                "dev-only-change-me-use-at-least-32-chars!!",
                "aegis-agent-platform",
                Duration.ofHours(1));
        String token = jwt.issueToken("developer", List.of(PlatformRole.DEVELOPER));
        JwtService.JwtPrincipal principal = jwt.parse(token);
        assertEquals("developer", principal.subject());
        assertTrue(principal.authorities().stream().anyMatch(a -> a.getAuthority().equals("ROLE_DEVELOPER")));
    }

    @Test
    void rejectShortSecret() {
        assertThrows(IllegalStateException.class,
                () -> new JwtService("short", "iss", Duration.ofMinutes(5)));
    }

    @Test
    void rejectTamperedToken() {
        JwtService jwt = new JwtService(
                "dev-only-change-me-use-at-least-32-chars!!",
                "aegis-agent-platform",
                Duration.ofHours(1));
        String token = jwt.issueToken("admin", List.of(PlatformRole.ADMIN));
        String tampered = token.substring(0, token.length() - 2) + "xx";
        assertThrows(Exception.class, () -> jwt.parse(tampered));
    }
}
