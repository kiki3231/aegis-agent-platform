package grpctls

import (
	"crypto/x509"
	"fmt"
	"os"
)

func loadCertPool(caFile string) (*x509.CertPool, error) {
	pemBytes, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("grpctls: read CA: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("grpctls: no certificates in CA file %s", caFile)
	}
	return pool, nil
}
