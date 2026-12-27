package com.agentplatform.admin.security;

import com.agentplatform.admin.entity.SessionEntity;
import org.springframework.security.core.Authentication;

public final class SessionAccess {
    private SessionAccess() {}

    public static String userId(Authentication authentication) {
        if (authentication == null || !authentication.isAuthenticated()
                || authentication.getName() == null || authentication.getName().isBlank()
                || "anonymousUser".equals(authentication.getName())) return null;
        return authentication.getName();
    }

    public static boolean isAdmin(Authentication authentication) {
        return userId(authentication) != null && authentication.getAuthorities().stream()
                .anyMatch(authority -> "ROLE_ADMIN".equals(authority.getAuthority()));
    }

    public static boolean mayAccess(SessionEntity session, String userId, boolean admin) {
        return admin || userId != null && !userId.isBlank() && userId.equals(session.getUserId());
    }
}
