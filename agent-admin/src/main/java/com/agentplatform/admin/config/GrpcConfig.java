package com.agentplatform.admin.config;

import io.grpc.ChannelCredentials;
import io.grpc.Grpc;
import io.grpc.ManagedChannel;
import io.grpc.TlsChannelCredentials;
import io.grpc.ManagedChannelBuilder;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;

import java.io.File;
import java.io.IOException;

@Configuration
public class GrpcConfig {

    @Bean(destroyMethod = "shutdown")
    public ManagedChannel engineChannel(
            @Value("${agent.engine.grpc-target}") String target,
            @Value("${agent.engine.tls.enabled:false}") boolean tlsEnabled,
            @Value("${agent.engine.tls.trust-cert-path:}") String trustCertPath) throws IOException {
        if (!tlsEnabled) {
            return ManagedChannelBuilder.forTarget(target)
                    .usePlaintext()
                    .build();
        }
        TlsChannelCredentials.Builder creds = TlsChannelCredentials.newBuilder();
        if (trustCertPath != null && !trustCertPath.isBlank()) {
            // 信任包仅为文件路径引用；证书内容不进配置库。
            creds.trustManager(new File(trustCertPath));
        }
        ChannelCredentials channelCredentials = creds.build();
        return Grpc.newChannelBuilder(target, channelCredentials).build();
    }
}
