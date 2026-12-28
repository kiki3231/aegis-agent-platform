package com.agentplatform.admin.security;

import org.junit.jupiter.api.Test;
import io.jsonwebtoken.Jwts;
import io.jsonwebtoken.UnsupportedJwtException;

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

    @Test
    void encryptedClaimsAreRejectedWithoutAnyDecryptionKey() {
        JwtService jwt = new JwtService(
                "dev-only-change-me-use-at-least-32-chars!!",
                "aegis-agent-platform", Duration.ofHours(1));
        var algorithm = Jwts.ENC.A256GCM;
        String encrypted = Jwts.builder().subject("verification")
                .encryptWith(algorithm.key().build(), algorithm).compact();
        UnsupportedJwtException failure = assertThrows(UnsupportedJwtException.class, () -> jwt.parse(encrypted));
        assertTrue(failure.getMessage().contains("Cannot decrypt JWE payload: unable to locate key for JWE"), failure.getMessage());
    }
}
