package com.agentplatform.admin.service;

import com.google.protobuf.ByteString;
import io.etcd.jetcd.ByteSequence;
import io.etcd.jetcd.Client;
import io.etcd.jetcd.api.KVGrpc;
import io.etcd.jetcd.api.KeyValue;
import io.etcd.jetcd.api.PutRequest;
import io.etcd.jetcd.api.PutResponse;
import io.etcd.jetcd.api.RangeRequest;
import io.etcd.jetcd.api.RangeResponse;
import io.grpc.ManagedChannel;
import io.grpc.Server;
import io.grpc.netty.shaded.io.grpc.netty.NettyServerBuilder;
import io.grpc.stub.StreamObserver;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.TimeUnit;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotNull;

class EtcdTransportCompatibilityTest {
    @Test
    void jetcdAndEngineTransportsUseTheSameGrpcVersion() throws Exception {
        String apiVersion = ManagedChannel.class.getPackage().getImplementationVersion();
        assertNotNull(apiVersion, "gRPC jar must expose its implementation version");
        for (String type : new String[]{"io.grpc.netty.NettyChannelBuilder",
                "io.grpc.netty.shaded.io.grpc.netty.NettyChannelBuilder",
                "io.grpc.internal.GrpcUtil", "io.grpc.grpclb.GrpclbLoadBalancerProvider"}) {
            assertEquals(apiVersion, Class.forName(type).getPackage().getImplementationVersion(), type);
        }
    }

    @Test
    void realJetcdClientCanPutAndReadOverHttp2() throws Exception {
        ConcurrentHashMap<ByteString, ByteString> values = new ConcurrentHashMap<>();
        KVGrpc.KVImplBase service = new KVGrpc.KVImplBase() {
            @Override public void put(PutRequest request, StreamObserver<PutResponse> observer) {
                values.put(request.getKey(), request.getValue());
                observer.onNext(PutResponse.getDefaultInstance());
                observer.onCompleted();
            }
            @Override public void range(RangeRequest request, StreamObserver<RangeResponse> observer) {
                RangeResponse.Builder result = RangeResponse.newBuilder();
                ByteString value = values.get(request.getKey());
                if (value != null) result.addKvs(KeyValue.newBuilder().setKey(request.getKey()).setValue(value));
                observer.onNext(result.build());
                observer.onCompleted();
            }
        };
        Server server = NettyServerBuilder.forAddress(new InetSocketAddress("127.0.0.1", 0))
                .addService(service).build().start();
        try (Client client = Client.builder().endpoints("http://127.0.0.1:" + server.getPort()).build()) {
            ByteSequence key = ByteSequence.from("verification-key", StandardCharsets.UTF_8);
            ByteSequence value = ByteSequence.from("verification-value", StandardCharsets.UTF_8);
            client.getKVClient().put(key, value).get(5, TimeUnit.SECONDS);
            var response = client.getKVClient().get(key).get(5, TimeUnit.SECONDS);
            assertEquals(1, response.getKvs().size());
            assertEquals(value, response.getKvs().get(0).getValue());
        } finally {
            server.shutdownNow();
            if (!server.awaitTermination(5, TimeUnit.SECONDS)) throw new AssertionError("test server did not stop");
        }
    }
}
