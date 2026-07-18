package planner

// Step ReAct 显式步骤（与 checkpoint kind 对齐，便于恢复）。
// 保留自研 ReAct 语义；这是循环内的状态边界，不是外部工作流引擎。
type Step string

const (
	StepCallLLM   Step = "call_llm"   // 对应 pre_llm / post_llm
	StepExecTools Step = "exec_tools" // 对应 pre_tool / post_tool
	StepConverge  Step = "converge"   // 达上限后的兜底 LLM
	StepDone      Step = "done"
)

// initialStepFromResume 将检查点恢复状态映射到显式步骤。
func initialStepFromResume(rs *ResumeState) (step Step, iter int) {
	if rs == nil {
		return StepCallLLM, 1
	}
	iter = rs.NextIteration
	if iter < 1 {
		iter = 1
	}
	if rs.FinalAnswer != "" {
		return StepDone, iter
	}
	if rs.SkipLLM {
		return StepExecTools, iter
	}
	return StepCallLLM, iter
}
