package planner

import "testing"

func TestInitialStepFromResume(t *testing.T) {
	step, iter := initialStepFromResume(nil)
	if step != StepCallLLM || iter != 1 {
		t.Fatalf("nil resume: %s %d", step, iter)
	}
	step, iter = initialStepFromResume(&ResumeState{FinalAnswer: "x", NextIteration: 3})
	if step != StepDone || iter != 3 {
		t.Fatalf("final: %s %d", step, iter)
	}
	step, iter = initialStepFromResume(&ResumeState{SkipLLM: true, NextIteration: 2})
	if step != StepExecTools || iter != 2 {
		t.Fatalf("skip llm: %s %d", step, iter)
	}
	step, iter = initialStepFromResume(&ResumeState{NextIteration: 4})
	if step != StepCallLLM || iter != 4 {
		t.Fatalf("call llm: %s %d", step, iter)
	}
}
