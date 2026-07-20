package com.agentplatform.admin.security;

import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class SecretRefsTest {

    @Test
    void acceptEnvRefOrEmpty() {
        assertDoesNotThrow(() -> SecretRefs.validateOrThrow(null));
        assertDoesNotThrow(() -> SecretRefs.validateOrThrow(""));
        assertDoesNotThrow(() -> SecretRefs.validateOrThrow("env:LLM_API_KEY"));
        assertDoesNotThrow(() -> SecretRefs.validateOrThrow("env:TOOL_HTTP_TOKEN"));
    }

    @Test
    void rejectPlaintextAndBadFormat() {
        assertThrows(IllegalArgumentException.class, () -> SecretRefs.validateOrThrow("sk-abc"));
        assertThrows(IllegalArgumentException.class, () -> SecretRefs.validateOrThrow("vault:path"));
        assertThrows(IllegalArgumentException.class, () -> SecretRefs.validateOrThrow("env:lowercase"));
        assertTrue(SecretRefs.looksLikePlainSecret("sk-live-abcdefghijklmnopqrstuvwxyz012345"));
        assertFalse(SecretRefs.looksLikePlainSecret("env:FOO"));
    }
}
