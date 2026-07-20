package com.agentplatform.admin.security;

import java.util.Locale;
import java.util.regex.Pattern;

/**
 * Secret 仅存引用。当前允许：空，或 {@code env:VAR_NAME}（大写环境变量名）。
 * 明文 API Key / Token 不得写入请求体或数据库。
 */
public final class SecretRefs {

    private static final Pattern ENV_REF = Pattern.compile("^env:[A-Z][A-Z0-9_]*$");

    private SecretRefs() {}

    public static void validateOrThrow(String ref) {
        if (ref == null || ref.isBlank()) {
            return;
        }
        String trimmed = ref.trim();
        if (!ENV_REF.matcher(trimmed).matches()) {
            throw new IllegalArgumentException(
                    "authSecretRef 仅允许 env:VAR_NAME（大写），禁止存明文密钥");
        }
    }

    public static boolean looksLikePlainSecret(String value) {
        if (value == null || value.isBlank()) {
            return false;
        }
        String v = value.trim().toLowerCase(Locale.ROOT);
        return v.startsWith("sk-") || v.startsWith("bearer ") || (v.length() >= 32 && !v.startsWith("env:"));
    }
}
