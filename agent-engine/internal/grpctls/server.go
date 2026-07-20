package grpctls

import (
	"crypto/tls"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

// Config 内部 gRPC TLS。未启用时使用明文（本地联调默认）。
// 证书与私钥仅通过文件路径引用，不把 PEM 内容写入配置仓库。
type Config struct {
	Enabled  bool
	CertFile string
	KeyFile  string
	// ClientCAFile 非空时启用 mTLS（校验客户端证书）；服务端单向 TLS 可留空。
	ClientCAFile string
}

// ServerCredentials 返回 gRPC ServerOption。Enabled=false 时为 insecure。
func ServerCredentials(cfg Config) (grpc.ServerOption, error) {
	if !cfg.Enabled {
		return grpc.Creds(insecure.NewCredentials()), nil
	}
	if cfg.CertFile == "" || cfg.KeyFile == "" {
		return nil, fmt.Errorf("grpctls: cert and key file required when TLS enabled")
	}
	cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("grpctls: load key pair: %w", err)
	}
	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
	}
	if cfg.ClientCAFile != "" {
		pool, err := loadCertPool(cfg.ClientCAFile)
		if err != nil {
			return nil, err
		}
		tlsCfg.ClientCAs = pool
		tlsCfg.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return grpc.Creds(credentials.NewTLS(tlsCfg)), nil
}
