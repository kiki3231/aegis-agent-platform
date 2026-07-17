package runstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// HashDefinition 对 Agent 定义快照做稳定哈希（用于发布与 run 冻结）。
func HashDefinition(snapshot []byte) string {
	sum := sha256.Sum256(snapshot)
	return hex.EncodeToString(sum[:])
}

// MustJSON 序列化失败时返回 "{}"。
func MustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("{}")
	}
	return b
}
