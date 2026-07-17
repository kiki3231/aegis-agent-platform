// Package runstatus 定义 AgentRun 持久化状态机的合法转换。
// 状态值与 proto agent.v1.RunStatus 对齐。
package runstatus

import "fmt"

// Status 运行状态。
type Status string

const (
	Pending        Status = "PENDING"
	Running        Status = "RUNNING"
	WaitingConfirm Status = "WAITING_CONFIRM"
	Succeeded      Status = "SUCCEEDED"
	Failed         Status = "FAILED"
	Cancelled      Status = "CANCELLED"
	Recovering     Status = "RECOVERING"
)

// Terminal 返回是否为终态（不可再转换，除非显式恢复流程另开规则）。
func Terminal(s Status) bool {
	switch s {
	case Succeeded, Failed, Cancelled:
		return true
	default:
		return false
	}
}

// allowed 描述 from -> to 的合法边。
var allowed = map[Status]map[Status]struct{}{
	Pending: {
		Running:    {},
		Cancelled:  {},
		Failed:     {}, // 创建后立即失败（校验/资源不足）
		Recovering: {}, // 冷恢复扫描拾取未启动 run
	},
	Running: {
		WaitingConfirm: {},
		Succeeded:      {},
		Failed:         {},
		Cancelled:      {},
		Recovering:     {}, // owner 失联后被另一实例接管
	},
	WaitingConfirm: {
		Running:    {}, // 确认通过或拒绝后继续
		Cancelled:  {},
		Failed:     {}, // 确认超时且策略为失败
		Recovering: {},
	},
	Recovering: {
		Running:        {},
		WaitingConfirm: {}, // 恢复到确认等待点
		Succeeded:      {},
		Failed:         {},
		Cancelled:      {},
	},
	// 终态无出边
	Succeeded: {},
	Failed:    {},
	Cancelled: {},
}

// CanTransition 判断 from -> to 是否合法。
func CanTransition(from, to Status) bool {
	if from == to {
		return false
	}
	next, ok := allowed[from]
	if !ok {
		return false
	}
	_, ok = next[to]
	return ok
}

// Transition 执行状态转换校验；非法时返回错误。
func Transition(from, to Status) error {
	if !CanTransition(from, to) {
		return fmt.Errorf("illegal run status transition: %s -> %s", from, to)
	}
	return nil
}
