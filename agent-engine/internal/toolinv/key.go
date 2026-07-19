package toolinv

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var placeholderRe = regexp.MustCompile(`\{([a-zA-Z0-9_.]+)\}`)

// KeyParams 幂等键模板变量。
type KeyParams struct {
	RunID     string
	SessionID string
	ToolName  string
	CallID    string
	Arguments json.RawMessage
}

// BuildIdempotencyKey 按模板生成幂等键。
// 模板支持：{run_id} {session_id} {tool} {call_id} {args_hash}
// 空模板默认：tool:{run_id}:{tool}:{call_id}；无 call_id 时追加 args_hash。
func BuildIdempotencyKey(tpl string, p KeyParams) string {
	tpl = strings.TrimSpace(tpl)
	argsHash := hashArgs(p.Arguments)
	vars := map[string]string{
		"run_id":     p.RunID,
		"session_id": p.SessionID,
		"tool":       p.ToolName,
		"call_id":    p.CallID,
		"args_hash":  argsHash,
	}
	if tpl == "" {
		if p.CallID != "" {
			return fmt.Sprintf("tool:%s:%s:%s", p.RunID, p.ToolName, p.CallID)
		}
		return fmt.Sprintf("tool:%s:%s:%s", p.RunID, p.ToolName, argsHash)
	}
	out := placeholderRe.ReplaceAllStringFunc(tpl, func(m string) string {
		name := placeholderRe.FindStringSubmatch(m)[1]
		if v, ok := vars[name]; ok {
			return v
		}
		return m
	})
	if len(out) > 256 {
		h := sha256.Sum256([]byte(out))
		return "tool:h:" + hex.EncodeToString(h[:16])
	}
	return out
}

func hashArgs(args json.RawMessage) string {
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	h := sha256.Sum256(args)
	return hex.EncodeToString(h[:8])
}
