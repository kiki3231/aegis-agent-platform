package secretref

import (
	"fmt"
	"os"
	"strings"
)

// 约定：Secret 在库表/配置中只存引用，不存明文。
// 当前支持：
//   - "" / 空：无密钥
//   - env:VAR_NAME：从进程环境变量解析（VAR_NAME 仅允许 [A-Z0-9_]）
//
// 明确不做：把 API Key / Token 原文写入 PostgreSQL 或 etcd payload。

// ErrInvalidRef 引用格式非法。
var ErrInvalidRef = fmt.Errorf("secretref: invalid reference")

// ErrUnresolved 引用合法但解析失败（如环境变量未设置）。
var ErrUnresolved = fmt.Errorf("secretref: unresolved")

// Validate 校验引用语法；空引用合法。
func Validate(ref string) error {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	if !strings.HasPrefix(ref, "env:") {
		return fmt.Errorf("%w: only env:NAME supported", ErrInvalidRef)
	}
	name := strings.TrimPrefix(ref, "env:")
	if name == "" || !isEnvName(name) {
		return fmt.Errorf("%w: bad env name", ErrInvalidRef)
	}
	return nil
}

// Resolve 解析引用。空引用返回空字符串。
func Resolve(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	if err := Validate(ref); err != nil {
		return "", err
	}
	name := strings.TrimPrefix(ref, "env:")
	v, ok := os.LookupEnv(name)
	if !ok || v == "" {
		return "", fmt.Errorf("%w: %s", ErrUnresolved, name)
	}
	return v, nil
}

func isEnvName(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
			if i == 0 {
				return false
			}
		case r == '_':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}
