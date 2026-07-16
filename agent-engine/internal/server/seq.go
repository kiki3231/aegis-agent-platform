package server

// shouldEmitSeq 判断序号 n 是否应在 resume_from_seq 续传时发出。
// 语义：只返回 event_seq > resumeFrom 的事件；resumeFrom==0 表示从头发送。
func shouldEmitSeq(n, resumeFrom int64) bool {
	return n > resumeFrom
}
