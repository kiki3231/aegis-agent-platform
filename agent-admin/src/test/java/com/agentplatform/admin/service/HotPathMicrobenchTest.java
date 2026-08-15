package com.agentplatform.admin.service;

import com.fasterxml.jackson.core.type.TypeReference;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;

import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;

/**
 * 热路径微基准（打印 ns/op）。不断言耗时，避免 CI 抖动失败。
 */
class HotPathMicrobenchTest {

    private static final TypeReference<Map<String, Object>> MAP_TYPE = new TypeReference<>() {};

    @Test
    void reportHotPathNs() throws Exception {
        ObjectMapper shared = new ObjectMapper();
        Map<String, Object> cfg = new HashMap<>();
        cfg.put("args", List.of("-y", "mcp"));
        cfg.put("env", List.of("FOO=1"));
        cfg.put("dir", "/tmp");
        cfg.put("supervise", true);

        warmup(shared, cfg);

        long constructNs = time(80, () -> new ObjectMapper().writeValueAsString(cfg));
        long reuseNs = time(2000, () -> shared.writeValueAsString(cfg));

        long doubleJsonNs = time(2000, () -> {
            String json = shared.writeValueAsString(cfg);
            Map<String, Object> parsed = shared.readValue(json, MAP_TYPE);
            Map<String, Object> payload = new HashMap<>();
            payload.put("name", "stdio-greeter");
            payload.put("auth_config", parsed);
            shared.writeValueAsString(payload);
        });
        long reuseMapNs = time(2000, () -> {
            Map<String, Object> payload = new HashMap<>();
            payload.put("name", "stdio-greeter");
            payload.put("auth_config", cfg);
            shared.writeValueAsString(payload);
        });

        long uuidReplaceNs = time(5000, () -> UUID.randomUUID().toString().replace("-", ""));

        System.out.printf("java_objectmapper_construct_write_ns=%d%n", constructNs);
        System.out.printf("java_objectmapper_reuse_write_ns=%d%n", reuseNs);
        System.out.printf("java_mcp_double_json_ns=%d%n", doubleJsonNs);
        System.out.printf("java_mcp_reuse_map_ns=%d%n", reuseMapNs);
        System.out.printf("java_uuid_compact_ns=%d%n", uuidReplaceNs);
        System.out.printf("java_mapper_speedup_x=%.2f%n", (double) constructNs / Math.max(1, reuseNs));
        System.out.printf("java_mcp_speedup_x=%.2f%n", (double) doubleJsonNs / Math.max(1, reuseMapNs));
    }

    private static void warmup(ObjectMapper mapper, Map<String, Object> cfg) throws Exception {
        for (int i = 0; i < 200; i++) {
            mapper.writeValueAsString(cfg);
            mapper.readValue(mapper.writeValueAsString(cfg), MAP_TYPE);
        }
    }

    @FunctionalInterface
    private interface ThrowingRunnable {
        void run() throws Exception;
    }

    private static long time(int n, ThrowingRunnable r) throws Exception {
        long t0 = System.nanoTime();
        for (int i = 0; i < n; i++) {
            r.run();
        }
        return (System.nanoTime() - t0) / n;
    }
}
