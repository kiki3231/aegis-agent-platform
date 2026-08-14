package com.agentplatform.admin.security;

import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

/**
 * 角色矩阵约定测试（不启动完整 Spring 上下文）。
 * 真正的授权由 SecurityConfig 声明。
 */
class RoleMatrixTest {

    @Test
    void roleSemantics() {
        assertTrue(PlatformRole.ADMIN.authority().equals("ROLE_ADMIN"));
        assertTrue(PlatformRole.DEVELOPER.authority().equals("ROLE_DEVELOPER"));
        assertTrue(PlatformRole.VIEWER.authority().equals("ROLE_VIEWER"));
    }

    @Test
    void publishIsAdminOnlyConvention() {
        assertFalse(canPublish(PlatformRole.VIEWER));
        assertFalse(canPublish(PlatformRole.DEVELOPER));
        assertTrue(canPublish(PlatformRole.ADMIN));
    }

    @Test
    void chatRequiresDeveloperOrAdmin() {
        assertFalse(canChat(PlatformRole.VIEWER));
        assertTrue(canChat(PlatformRole.DEVELOPER));
        assertTrue(canChat(PlatformRole.ADMIN));
    }

    @Test
    void hitlAndKbWriteRequireDeveloperOrAdmin() {
        assertFalse(canMutateHitlOrKb(PlatformRole.VIEWER));
        assertTrue(canMutateHitlOrKb(PlatformRole.DEVELOPER));
        assertTrue(canMutateHitlOrKb(PlatformRole.ADMIN));
    }

    @Test
    void kbReadAllowsViewer() {
        assertTrue(canReadKb(PlatformRole.VIEWER));
        assertTrue(canReadKb(PlatformRole.DEVELOPER));
        assertTrue(canReadKb(PlatformRole.ADMIN));
    }

    private static boolean canPublish(PlatformRole role) {
        return role == PlatformRole.ADMIN;
    }

    private static boolean canChat(PlatformRole role) {
        return role == PlatformRole.DEVELOPER || role == PlatformRole.ADMIN;
    }

    private static boolean canMutateHitlOrKb(PlatformRole role) {
        return role == PlatformRole.DEVELOPER || role == PlatformRole.ADMIN;
    }

    private static boolean canReadKb(PlatformRole role) {
        return role == PlatformRole.VIEWER || role == PlatformRole.DEVELOPER || role == PlatformRole.ADMIN;
    }
}
