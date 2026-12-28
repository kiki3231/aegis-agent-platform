package com.agentplatform.admin.config;

import io.lettuce.core.ClientOptions;
import io.lettuce.core.SocketOptions;
import io.lettuce.core.TimeoutOptions;
import org.springframework.boot.data.redis.autoconfigure.DataRedisProperties;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.data.redis.connection.RedisConnectionFactory;
import org.springframework.data.redis.connection.RedisStandaloneConfiguration;
import org.springframework.data.redis.connection.lettuce.LettuceConnectionFactory;
import org.springframework.data.redis.connection.lettuce.LettuceClientConfiguration;

/**
 * Redis 连接工厂。连接失败时不阻塞启动；Chat 会话锁在 Redis 不可用时 fail-closed（拒绝无锁执行）。
 */
@Configuration
public class RedisConfig {

    @Bean
    public RedisConnectionFactory redisConnectionFactory(DataRedisProperties props) {
        RedisStandaloneConfiguration cfg = new RedisStandaloneConfiguration(props.getHost(), props.getPort());
        if (props.getPassword() != null) {
            cfg.setPassword(props.getPassword());
        }
        if (props.getTimeout() == null && props.getConnectTimeout() == null) {
            return new LettuceConnectionFactory(cfg);
        }
        LettuceClientConfiguration.LettuceClientConfigurationBuilder client = LettuceClientConfiguration.builder();
        if (props.getTimeout() != null) {
            client.commandTimeout(props.getTimeout());
        }
        if (props.getConnectTimeout() != null) {
            client.clientOptions(ClientOptions.builder()
                    .socketOptions(SocketOptions.builder().connectTimeout(props.getConnectTimeout()).build())
                    .timeoutOptions(TimeoutOptions.enabled()).build());
        }
        return new LettuceConnectionFactory(cfg, client.build());
    }
}
