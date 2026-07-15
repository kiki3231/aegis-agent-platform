package com.agentplatform.admin.grpc;

import static io.grpc.MethodDescriptor.generateFullMethodName;

/**
 * <pre>
 * AgentEngine 是 Go 调度引擎对外暴露的 gRPC 服务。
 * Java 管理后台作为 client 调用，Chat 采用 server streaming 逐事件返回。
 * </pre>
 */
@javax.annotation.Generated(
    value = "by gRPC proto compiler (version 1.64.1)",
    comments = "Source: agent.proto")
@io.grpc.stub.annotations.GrpcGenerated
public final class AgentEngineGrpc {

  private AgentEngineGrpc() {}

  public static final java.lang.String SERVICE_NAME = "agent.v1.AgentEngine";

  // Static method descriptors that strictly reflect the proto.
  private static volatile io.grpc.MethodDescriptor<com.agentplatform.admin.grpc.AgentRequest,
      com.agentplatform.admin.grpc.AgentEvent> getChatMethod;

  @io.grpc.stub.annotations.RpcMethod(
      fullMethodName = SERVICE_NAME + '/' + "Chat",
      requestType = com.agentplatform.admin.grpc.AgentRequest.class,
      responseType = com.agentplatform.admin.grpc.AgentEvent.class,
      methodType = io.grpc.MethodDescriptor.MethodType.SERVER_STREAMING)
  public static io.grpc.MethodDescriptor<com.agentplatform.admin.grpc.AgentRequest,
      com.agentplatform.admin.grpc.AgentEvent> getChatMethod() {
    io.grpc.MethodDescriptor<com.agentplatform.admin.grpc.AgentRequest, com.agentplatform.admin.grpc.AgentEvent> getChatMethod;
    if ((getChatMethod = AgentEngineGrpc.getChatMethod) == null) {
      synchronized (AgentEngineGrpc.class) {
        if ((getChatMethod = AgentEngineGrpc.getChatMethod) == null) {
          AgentEngineGrpc.getChatMethod = getChatMethod =
              io.grpc.MethodDescriptor.<com.agentplatform.admin.grpc.AgentRequest, com.agentplatform.admin.grpc.AgentEvent>newBuilder()
              .setType(io.grpc.MethodDescriptor.MethodType.SERVER_STREAMING)
              .setFullMethodName(generateFullMethodName(SERVICE_NAME, "Chat"))
              .setSampledToLocalTracing(true)
              .setRequestMarshaller(io.grpc.protobuf.ProtoUtils.marshaller(
                  com.agentplatform.admin.grpc.AgentRequest.getDefaultInstance()))
              .setResponseMarshaller(io.grpc.protobuf.ProtoUtils.marshaller(
                  com.agentplatform.admin.grpc.AgentEvent.getDefaultInstance()))
              .setSchemaDescriptor(new AgentEngineMethodDescriptorSupplier("Chat"))
              .build();
        }
      }
    }
    return getChatMethod;
  }

  private static volatile io.grpc.MethodDescriptor<com.agentplatform.admin.grpc.SessionRef,
      com.agentplatform.admin.grpc.Empty> getCancelSessionMethod;

  @io.grpc.stub.annotations.RpcMethod(
      fullMethodName = SERVICE_NAME + '/' + "CancelSession",
      requestType = com.agentplatform.admin.grpc.SessionRef.class,
      responseType = com.agentplatform.admin.grpc.Empty.class,
      methodType = io.grpc.MethodDescriptor.MethodType.UNARY)
  public static io.grpc.MethodDescriptor<com.agentplatform.admin.grpc.SessionRef,
      com.agentplatform.admin.grpc.Empty> getCancelSessionMethod() {
    io.grpc.MethodDescriptor<com.agentplatform.admin.grpc.SessionRef, com.agentplatform.admin.grpc.Empty> getCancelSessionMethod;
    if ((getCancelSessionMethod = AgentEngineGrpc.getCancelSessionMethod) == null) {
      synchronized (AgentEngineGrpc.class) {
        if ((getCancelSessionMethod = AgentEngineGrpc.getCancelSessionMethod) == null) {
          AgentEngineGrpc.getCancelSessionMethod = getCancelSessionMethod =
              io.grpc.MethodDescriptor.<com.agentplatform.admin.grpc.SessionRef, com.agentplatform.admin.grpc.Empty>newBuilder()
              .setType(io.grpc.MethodDescriptor.MethodType.UNARY)
              .setFullMethodName(generateFullMethodName(SERVICE_NAME, "CancelSession"))
              .setSampledToLocalTracing(true)
              .setRequestMarshaller(io.grpc.protobuf.ProtoUtils.marshaller(
                  com.agentplatform.admin.grpc.SessionRef.getDefaultInstance()))
              .setResponseMarshaller(io.grpc.protobuf.ProtoUtils.marshaller(
                  com.agentplatform.admin.grpc.Empty.getDefaultInstance()))
              .setSchemaDescriptor(new AgentEngineMethodDescriptorSupplier("CancelSession"))
              .build();
        }
      }
    }
    return getCancelSessionMethod;
  }

  private static volatile io.grpc.MethodDescriptor<com.agentplatform.admin.grpc.ToolConfirmation,
      com.agentplatform.admin.grpc.Empty> getConfirmToolCallMethod;

  @io.grpc.stub.annotations.RpcMethod(
      fullMethodName = SERVICE_NAME + '/' + "ConfirmToolCall",
      requestType = com.agentplatform.admin.grpc.ToolConfirmation.class,
      responseType = com.agentplatform.admin.grpc.Empty.class,
      methodType = io.grpc.MethodDescriptor.MethodType.UNARY)
  public static io.grpc.MethodDescriptor<com.agentplatform.admin.grpc.ToolConfirmation,
      com.agentplatform.admin.grpc.Empty> getConfirmToolCallMethod() {
    io.grpc.MethodDescriptor<com.agentplatform.admin.grpc.ToolConfirmation, com.agentplatform.admin.grpc.Empty> getConfirmToolCallMethod;
    if ((getConfirmToolCallMethod = AgentEngineGrpc.getConfirmToolCallMethod) == null) {
      synchronized (AgentEngineGrpc.class) {
        if ((getConfirmToolCallMethod = AgentEngineGrpc.getConfirmToolCallMethod) == null) {
          AgentEngineGrpc.getConfirmToolCallMethod = getConfirmToolCallMethod =
              io.grpc.MethodDescriptor.<com.agentplatform.admin.grpc.ToolConfirmation, com.agentplatform.admin.grpc.Empty>newBuilder()
              .setType(io.grpc.MethodDescriptor.MethodType.UNARY)
              .setFullMethodName(generateFullMethodName(SERVICE_NAME, "ConfirmToolCall"))
              .setSampledToLocalTracing(true)
              .setRequestMarshaller(io.grpc.protobuf.ProtoUtils.marshaller(
                  com.agentplatform.admin.grpc.ToolConfirmation.getDefaultInstance()))
              .setResponseMarshaller(io.grpc.protobuf.ProtoUtils.marshaller(
                  com.agentplatform.admin.grpc.Empty.getDefaultInstance()))
              .setSchemaDescriptor(new AgentEngineMethodDescriptorSupplier("ConfirmToolCall"))
              .build();
        }
      }
    }
    return getConfirmToolCallMethod;
  }

  /**
   * Creates a new async stub that supports all call types for the service
   */
  public static AgentEngineStub newStub(io.grpc.Channel channel) {
    io.grpc.stub.AbstractStub.StubFactory<AgentEngineStub> factory =
      new io.grpc.stub.AbstractStub.StubFactory<AgentEngineStub>() {
        @java.lang.Override
        public AgentEngineStub newStub(io.grpc.Channel channel, io.grpc.CallOptions callOptions) {
          return new AgentEngineStub(channel, callOptions);
        }
      };
    return AgentEngineStub.newStub(factory, channel);
  }

  /**
   * Creates a new blocking-style stub that supports unary and streaming output calls on the service
   */
  public static AgentEngineBlockingStub newBlockingStub(
      io.grpc.Channel channel) {
    io.grpc.stub.AbstractStub.StubFactory<AgentEngineBlockingStub> factory =
      new io.grpc.stub.AbstractStub.StubFactory<AgentEngineBlockingStub>() {
        @java.lang.Override
        public AgentEngineBlockingStub newStub(io.grpc.Channel channel, io.grpc.CallOptions callOptions) {
          return new AgentEngineBlockingStub(channel, callOptions);
        }
      };
    return AgentEngineBlockingStub.newStub(factory, channel);
  }

  /**
   * Creates a new ListenableFuture-style stub that supports unary calls on the service
   */
  public static AgentEngineFutureStub newFutureStub(
      io.grpc.Channel channel) {
    io.grpc.stub.AbstractStub.StubFactory<AgentEngineFutureStub> factory =
      new io.grpc.stub.AbstractStub.StubFactory<AgentEngineFutureStub>() {
        @java.lang.Override
        public AgentEngineFutureStub newStub(io.grpc.Channel channel, io.grpc.CallOptions callOptions) {
          return new AgentEngineFutureStub(channel, callOptions);
        }
      };
    return AgentEngineFutureStub.newStub(factory, channel);
  }

  /**
   * <pre>
   * AgentEngine 是 Go 调度引擎对外暴露的 gRPC 服务。
   * Java 管理后台作为 client 调用，Chat 采用 server streaming 逐事件返回。
   * </pre>
   */
  public interface AsyncService {

    /**
     * <pre>
     * 发起一次对话执行，事件流式返回（thought / tool_call / tool_result / confirm_request / token / done / error）
     * </pre>
     */
    default void chat(com.agentplatform.admin.grpc.AgentRequest request,
        io.grpc.stub.StreamObserver<com.agentplatform.admin.grpc.AgentEvent> responseObserver) {
      io.grpc.stub.ServerCalls.asyncUnimplementedUnaryCall(getChatMethod(), responseObserver);
    }

    /**
     * <pre>
     * 用户主动终止会话（级联取消引擎侧所有下游调用）
     * </pre>
     */
    default void cancelSession(com.agentplatform.admin.grpc.SessionRef request,
        io.grpc.stub.StreamObserver<com.agentplatform.admin.grpc.Empty> responseObserver) {
      io.grpc.stub.ServerCalls.asyncUnimplementedUnaryCall(getCancelSessionMethod(), responseObserver);
    }

    /**
     * <pre>
     * 危险工具 human-in-the-loop：用户对 confirm_request 事件的应答
     * </pre>
     */
    default void confirmToolCall(com.agentplatform.admin.grpc.ToolConfirmation request,
        io.grpc.stub.StreamObserver<com.agentplatform.admin.grpc.Empty> responseObserver) {
      io.grpc.stub.ServerCalls.asyncUnimplementedUnaryCall(getConfirmToolCallMethod(), responseObserver);
    }
  }

  /**
   * Base class for the server implementation of the service AgentEngine.
   * <pre>
   * AgentEngine 是 Go 调度引擎对外暴露的 gRPC 服务。
   * Java 管理后台作为 client 调用，Chat 采用 server streaming 逐事件返回。
   * </pre>
   */
  public static abstract class AgentEngineImplBase
      implements io.grpc.BindableService, AsyncService {

    @java.lang.Override public final io.grpc.ServerServiceDefinition bindService() {
      return AgentEngineGrpc.bindService(this);
    }
  }

  /**
   * A stub to allow clients to do asynchronous rpc calls to service AgentEngine.
   * <pre>
   * AgentEngine 是 Go 调度引擎对外暴露的 gRPC 服务。
   * Java 管理后台作为 client 调用，Chat 采用 server streaming 逐事件返回。
   * </pre>
   */
  public static final class AgentEngineStub
      extends io.grpc.stub.AbstractAsyncStub<AgentEngineStub> {
    private AgentEngineStub(
        io.grpc.Channel channel, io.grpc.CallOptions callOptions) {
      super(channel, callOptions);
    }

    @java.lang.Override
    protected AgentEngineStub build(
        io.grpc.Channel channel, io.grpc.CallOptions callOptions) {
      return new AgentEngineStub(channel, callOptions);
    }

    /**
     * <pre>
     * 发起一次对话执行，事件流式返回（thought / tool_call / tool_result / confirm_request / token / done / error）
     * </pre>
     */
    public void chat(com.agentplatform.admin.grpc.AgentRequest request,
        io.grpc.stub.StreamObserver<com.agentplatform.admin.grpc.AgentEvent> responseObserver) {
      io.grpc.stub.ClientCalls.asyncServerStreamingCall(
          getChannel().newCall(getChatMethod(), getCallOptions()), request, responseObserver);
    }

    /**
     * <pre>
     * 用户主动终止会话（级联取消引擎侧所有下游调用）
     * </pre>
     */
    public void cancelSession(com.agentplatform.admin.grpc.SessionRef request,
        io.grpc.stub.StreamObserver<com.agentplatform.admin.grpc.Empty> responseObserver) {
      io.grpc.stub.ClientCalls.asyncUnaryCall(
          getChannel().newCall(getCancelSessionMethod(), getCallOptions()), request, responseObserver);
    }

    /**
     * <pre>
     * 危险工具 human-in-the-loop：用户对 confirm_request 事件的应答
     * </pre>
     */
    public void confirmToolCall(com.agentplatform.admin.grpc.ToolConfirmation request,
        io.grpc.stub.StreamObserver<com.agentplatform.admin.grpc.Empty> responseObserver) {
      io.grpc.stub.ClientCalls.asyncUnaryCall(
          getChannel().newCall(getConfirmToolCallMethod(), getCallOptions()), request, responseObserver);
    }
  }

  /**
   * A stub to allow clients to do synchronous rpc calls to service AgentEngine.
   * <pre>
   * AgentEngine 是 Go 调度引擎对外暴露的 gRPC 服务。
   * Java 管理后台作为 client 调用，Chat 采用 server streaming 逐事件返回。
   * </pre>
   */
  public static final class AgentEngineBlockingStub
      extends io.grpc.stub.AbstractBlockingStub<AgentEngineBlockingStub> {
    private AgentEngineBlockingStub(
        io.grpc.Channel channel, io.grpc.CallOptions callOptions) {
      super(channel, callOptions);
    }

    @java.lang.Override
    protected AgentEngineBlockingStub build(
        io.grpc.Channel channel, io.grpc.CallOptions callOptions) {
      return new AgentEngineBlockingStub(channel, callOptions);
    }

    /**
     * <pre>
     * 发起一次对话执行，事件流式返回（thought / tool_call / tool_result / confirm_request / token / done / error）
     * </pre>
     */
    public java.util.Iterator<com.agentplatform.admin.grpc.AgentEvent> chat(
        com.agentplatform.admin.grpc.AgentRequest request) {
      return io.grpc.stub.ClientCalls.blockingServerStreamingCall(
          getChannel(), getChatMethod(), getCallOptions(), request);
    }

    /**
     * <pre>
     * 用户主动终止会话（级联取消引擎侧所有下游调用）
     * </pre>
     */
    public com.agentplatform.admin.grpc.Empty cancelSession(com.agentplatform.admin.grpc.SessionRef request) {
      return io.grpc.stub.ClientCalls.blockingUnaryCall(
          getChannel(), getCancelSessionMethod(), getCallOptions(), request);
    }

    /**
     * <pre>
     * 危险工具 human-in-the-loop：用户对 confirm_request 事件的应答
     * </pre>
     */
    public com.agentplatform.admin.grpc.Empty confirmToolCall(com.agentplatform.admin.grpc.ToolConfirmation request) {
      return io.grpc.stub.ClientCalls.blockingUnaryCall(
          getChannel(), getConfirmToolCallMethod(), getCallOptions(), request);
    }
  }

  /**
   * A stub to allow clients to do ListenableFuture-style rpc calls to service AgentEngine.
   * <pre>
   * AgentEngine 是 Go 调度引擎对外暴露的 gRPC 服务。
   * Java 管理后台作为 client 调用，Chat 采用 server streaming 逐事件返回。
   * </pre>
   */
  public static final class AgentEngineFutureStub
      extends io.grpc.stub.AbstractFutureStub<AgentEngineFutureStub> {
    private AgentEngineFutureStub(
        io.grpc.Channel channel, io.grpc.CallOptions callOptions) {
      super(channel, callOptions);
    }

    @java.lang.Override
    protected AgentEngineFutureStub build(
        io.grpc.Channel channel, io.grpc.CallOptions callOptions) {
      return new AgentEngineFutureStub(channel, callOptions);
    }

    /**
     * <pre>
     * 用户主动终止会话（级联取消引擎侧所有下游调用）
     * </pre>
     */
    public com.google.common.util.concurrent.ListenableFuture<com.agentplatform.admin.grpc.Empty> cancelSession(
        com.agentplatform.admin.grpc.SessionRef request) {
      return io.grpc.stub.ClientCalls.futureUnaryCall(
          getChannel().newCall(getCancelSessionMethod(), getCallOptions()), request);
    }

    /**
     * <pre>
     * 危险工具 human-in-the-loop：用户对 confirm_request 事件的应答
     * </pre>
     */
    public com.google.common.util.concurrent.ListenableFuture<com.agentplatform.admin.grpc.Empty> confirmToolCall(
        com.agentplatform.admin.grpc.ToolConfirmation request) {
      return io.grpc.stub.ClientCalls.futureUnaryCall(
          getChannel().newCall(getConfirmToolCallMethod(), getCallOptions()), request);
    }
  }

  private static final int METHODID_CHAT = 0;
  private static final int METHODID_CANCEL_SESSION = 1;
  private static final int METHODID_CONFIRM_TOOL_CALL = 2;

  private static final class MethodHandlers<Req, Resp> implements
      io.grpc.stub.ServerCalls.UnaryMethod<Req, Resp>,
      io.grpc.stub.ServerCalls.ServerStreamingMethod<Req, Resp>,
      io.grpc.stub.ServerCalls.ClientStreamingMethod<Req, Resp>,
      io.grpc.stub.ServerCalls.BidiStreamingMethod<Req, Resp> {
    private final AsyncService serviceImpl;
    private final int methodId;

    MethodHandlers(AsyncService serviceImpl, int methodId) {
      this.serviceImpl = serviceImpl;
      this.methodId = methodId;
    }

    @java.lang.Override
    @java.lang.SuppressWarnings("unchecked")
    public void invoke(Req request, io.grpc.stub.StreamObserver<Resp> responseObserver) {
      switch (methodId) {
        case METHODID_CHAT:
          serviceImpl.chat((com.agentplatform.admin.grpc.AgentRequest) request,
              (io.grpc.stub.StreamObserver<com.agentplatform.admin.grpc.AgentEvent>) responseObserver);
          break;
        case METHODID_CANCEL_SESSION:
          serviceImpl.cancelSession((com.agentplatform.admin.grpc.SessionRef) request,
              (io.grpc.stub.StreamObserver<com.agentplatform.admin.grpc.Empty>) responseObserver);
          break;
        case METHODID_CONFIRM_TOOL_CALL:
          serviceImpl.confirmToolCall((com.agentplatform.admin.grpc.ToolConfirmation) request,
              (io.grpc.stub.StreamObserver<com.agentplatform.admin.grpc.Empty>) responseObserver);
          break;
        default:
          throw new AssertionError();
      }
    }

    @java.lang.Override
    @java.lang.SuppressWarnings("unchecked")
    public io.grpc.stub.StreamObserver<Req> invoke(
        io.grpc.stub.StreamObserver<Resp> responseObserver) {
      switch (methodId) {
        default:
          throw new AssertionError();
      }
    }
  }

  public static final io.grpc.ServerServiceDefinition bindService(AsyncService service) {
    return io.grpc.ServerServiceDefinition.builder(getServiceDescriptor())
        .addMethod(
          getChatMethod(),
          io.grpc.stub.ServerCalls.asyncServerStreamingCall(
            new MethodHandlers<
              com.agentplatform.admin.grpc.AgentRequest,
              com.agentplatform.admin.grpc.AgentEvent>(
                service, METHODID_CHAT)))
        .addMethod(
          getCancelSessionMethod(),
          io.grpc.stub.ServerCalls.asyncUnaryCall(
            new MethodHandlers<
              com.agentplatform.admin.grpc.SessionRef,
              com.agentplatform.admin.grpc.Empty>(
                service, METHODID_CANCEL_SESSION)))
        .addMethod(
          getConfirmToolCallMethod(),
          io.grpc.stub.ServerCalls.asyncUnaryCall(
            new MethodHandlers<
              com.agentplatform.admin.grpc.ToolConfirmation,
              com.agentplatform.admin.grpc.Empty>(
                service, METHODID_CONFIRM_TOOL_CALL)))
        .build();
  }

  private static abstract class AgentEngineBaseDescriptorSupplier
      implements io.grpc.protobuf.ProtoFileDescriptorSupplier, io.grpc.protobuf.ProtoServiceDescriptorSupplier {
    AgentEngineBaseDescriptorSupplier() {}

    @java.lang.Override
    public com.google.protobuf.Descriptors.FileDescriptor getFileDescriptor() {
      return com.agentplatform.admin.grpc.AgentProto.getDescriptor();
    }

    @java.lang.Override
    public com.google.protobuf.Descriptors.ServiceDescriptor getServiceDescriptor() {
      return getFileDescriptor().findServiceByName("AgentEngine");
    }
  }

  private static final class AgentEngineFileDescriptorSupplier
      extends AgentEngineBaseDescriptorSupplier {
    AgentEngineFileDescriptorSupplier() {}
  }

  private static final class AgentEngineMethodDescriptorSupplier
      extends AgentEngineBaseDescriptorSupplier
      implements io.grpc.protobuf.ProtoMethodDescriptorSupplier {
    private final java.lang.String methodName;

    AgentEngineMethodDescriptorSupplier(java.lang.String methodName) {
      this.methodName = methodName;
    }

    @java.lang.Override
    public com.google.protobuf.Descriptors.MethodDescriptor getMethodDescriptor() {
      return getServiceDescriptor().findMethodByName(methodName);
    }
  }

  private static volatile io.grpc.ServiceDescriptor serviceDescriptor;

  public static io.grpc.ServiceDescriptor getServiceDescriptor() {
    io.grpc.ServiceDescriptor result = serviceDescriptor;
    if (result == null) {
      synchronized (AgentEngineGrpc.class) {
        result = serviceDescriptor;
        if (result == null) {
          serviceDescriptor = result = io.grpc.ServiceDescriptor.newBuilder(SERVICE_NAME)
              .setSchemaDescriptor(new AgentEngineFileDescriptorSupplier())
              .addMethod(getChatMethod())
              .addMethod(getCancelSessionMethod())
              .addMethod(getConfirmToolCallMethod())
              .build();
        }
      }
    }
    return result;
  }
}
