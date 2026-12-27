package com.agentplatform.admin.dto;

import org.springframework.http.HttpStatus;
import org.springframework.web.server.ResponseStatusException;

public final class RequestValidation {
    private RequestValidation() {}

    public static void requireText(String value, String field, int maximum) {
        if (value == null || value.isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, field + " 必填");
        }
        maxLength(value, field, maximum);
    }

    public static void maxLength(String value, String field, int maximum) {
        if (value != null && value.codePointCount(0, value.length()) > maximum) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, field + " 不能超过 " + maximum + " 字符");
        }
    }
}
