package rolestate

// taskround.go 可重复任务的轮次记录（RoleState.TaskRounds）：主表 RepeatType /
// RepeatPeriod / CountDayLimit 的玩家侧数据。什么时候算「这一轮到了」在
// fssoloworld taskrepeat.go，这里只管存取。

// TaskRound 一个可重复任务的轮次记录。
type TaskRound struct {
	// Accepted 上次接取时刻（Unix 秒）：一轮从这里起算（字段字典「接任务开始 n 天 /
	// n 小时一轮」）。
	Accepted int64 `json:"accepted"`
	// DayKey / DayCount 当日已接次数与它所属的日键（05:00 翻日，同 cloneDayKey 口径）。
	DayKey   string `json:"dayKey,omitempty"`
	DayCount int    `json:"dayCount,omitempty"`
}

// TaskRoundOf 任务的轮次记录；没接过（或功能上线前交的）没有。
func (s *RoleState) TaskRoundOf(taskID uint32) (TaskRound, bool) {
	round, ok := s.TaskRounds[taskID]
	return round, ok
}

// SetTaskRound 记一轮（建表）。
func (s *RoleState) SetTaskRound(taskID uint32, round TaskRound) {
	if s.TaskRounds == nil {
		s.TaskRounds = make(map[uint32]TaskRound)
	}
	s.TaskRounds[taskID] = round
}
