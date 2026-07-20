#!/usr/bin/env bash
# 生成仅供本地联调的自签 CA + 服务端证书。私钥勿提交仓库。
set -euo pipefail
cd "$(dirname "$0")"

DAYS="${CERT_DAYS:-825}"
CN="${CERT_CN:-aegis-engine-dev}"

openssl req -x509 -newkey rsa:2048 -nodes \
  -keyout ca.key -out ca.crt -days "${DAYS}" \
  -subj "/CN=aegis-dev-ca"

openssl req -newkey rsa:2048 -nodes \
  -keyout server.key -out server.csr \
  -subj "/CN=${CN}"

cat > server.ext <<EOF
basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth
subjectAltName=DNS:localhost,DNS:engine-a,DNS:engine-b,IP:127.0.0.1
EOF

openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -CAcreateserial \
  -out server.crt -days "${DAYS}" -extfile server.ext

rm -f server.csr server.ext ca.srl
echo "generated: ca.crt ca.key server.crt server.key"
echo "reminder: do not commit private keys"
