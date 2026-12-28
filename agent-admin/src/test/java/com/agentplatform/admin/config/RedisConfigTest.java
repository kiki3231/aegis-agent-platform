package com.agentplatform.admin.config;

import io.lettuce.core.ClientOptions;
import java.time.Duration;
import java.util.HashMap;
import java.util.Map;
import org.junit.jupiter.api.Test;
import org.springframework.boot.context.properties.bind.Binder;
import org.springframework.boot.context.properties.source.MapConfigurationPropertySource;
import org.springframework.boot.data.redis.autoconfigure.DataRedisProperties;
import org.springframework.data.redis.connection.lettuce.LettuceConnectionFactory;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;

class RedisConfigTest {
    private LettuceConnectionFactory factory(Map<String, String> overrides) {
        Map<String, String> properties = new HashMap<>();
        properties.put("spring.data.redis.host", "verification.invalid");
        properties.put("spring.data.redis.port", "16411");
        properties.putAll(overrides);
        DataRedisProperties bound = new Binder(new MapConfigurationPropertySource(properties))
                .bind("spring.data.redis", DataRedisProperties.class).get();
        return (LettuceConnectionFactory) new RedisConfig().redisConnectionFactory(bound);
    }

    private Duration connectTimeout(LettuceConnectionFactory factory) {
        return factory.getClientConfiguration().getClientOptions().orElseGet(ClientOptions::create)
                .getSocketOptions().getConnectTimeout();
    }

    @Test
    void omittedTimeoutsKeepTheExistingFactoryDefaults() {
        LettuceConnectionFactory factory = factory(Map.of());
        assertEquals(Duration.ofSeconds(60), factory.getClientConfiguration().getCommandTimeout());
        assertEquals(Duration.ofSeconds(10), connectTimeout(factory));
        assertFalse(factory.getClientConfiguration().getClientOptions().isPresent());
    }

    @Test
    void explicitCommandTimeoutDoesNotChangeConnectTimeout() {
        LettuceConnectionFactory factory = factory(Map.of("spring.data.redis.timeout", "350ms"));
        assertEquals(Duration.ofMillis(350), factory.getClientConfiguration().getCommandTimeout());
        assertEquals(Duration.ofSeconds(10), connectTimeout(factory));
    }

    @Test
    void explicitConnectTimeoutDoesNotChangeCommandTimeout() {
        LettuceConnectionFactory factory = factory(Map.of("spring.data.redis.connect-timeout", "750ms"));
        assertEquals(Duration.ofSeconds(60), factory.getClientConfiguration().getCommandTimeout());
        assertEquals(Duration.ofMillis(750), connectTimeout(factory));
    }

    @Test
    void separatelyBoundTimeoutsRemainIndependent() {
        LettuceConnectionFactory factory = factory(Map.of("spring.data.redis.timeout", "350ms",
                "spring.data.redis.connect-timeout", "750ms"));
        assertEquals(Duration.ofMillis(350), factory.getClientConfiguration().getCommandTimeout());
        assertEquals(Duration.ofMillis(750), connectTimeout(factory));
    }

    @Test
    void standaloneAddressAndPasswordRemainCompatibleWithExplicitTimeouts() {
        LettuceConnectionFactory factory = factory(Map.of("spring.data.redis.timeout", "350ms",
                "spring.data.redis.connect-timeout", "750ms", "spring.data.redis.password", "verification-only"));
        assertEquals("verification.invalid", factory.getStandaloneConfiguration().getHostName());
        assertEquals(16411, factory.getStandaloneConfiguration().getPort());
        assertEquals("verification-only", new String(factory.getStandaloneConfiguration().getPassword().get()));
    }
}
