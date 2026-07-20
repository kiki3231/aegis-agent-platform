package com.agentplatform.admin.security;

/** 平台角色。Spring 侧使用带 ROLE_ 前缀的权威。 */
public enum PlatformRole {
    ADMIN,
    DEVELOPER,
    VIEWER;

    public String authority() {
        return "ROLE_" + name();
    }
}
