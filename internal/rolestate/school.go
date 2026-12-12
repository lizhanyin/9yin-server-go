package rolestate

// school.go 门派存档面：玩家属性 School / Force / NewSchool / LastSchool /
// LeaveSchoolType / SchoolMark / SchoolRuleValue 的数据源。规则在
// fssoloworld/school.go（拜师 / 叛出），表在 internal/schooldata。
//
// 代码就是客户端与规则表里的那一个名字：门派 school_shaolin、新门派
// newschool_gumu、势力 force_taohua（客户端 custom_handler.lua is_new_school /
// is_force）。条件表按它比字符串（Type 1 School == school_shaolin 一类）。

// SchoolState 门派存档（零值＝无门派，全零不落盘）。
type SchoolState struct {
	School    string `json:"school,omitempty"`    // 门派代码；空＝无门派（官服 lua/task/task_baishi.lua 即以空串判「没门派」）
	Force     string `json:"force,omitempty"`     // 势力代码（势力的入门 / 退出未建模：只存只读）
	NewSchool string `json:"newSchool,omitempty"` // 新门派代码
	// LastSchool 上一个门派（离开时写入）。客户端 get_school()：School 为空而
	// LeaveSchoolType 是 2 / 3（下山 / 易容）时取它——下山、易容的人门派频道等
	// 仍算本门；叛师（1）不算。
	LastSchool string `json:"lastSchool,omitempty"`
	// LeaveSchoolType 离开方式：0 在门 / 1 叛师 / 2 下山 / 3 易容（客户端文本
	// ui_leaveschool_1..3）。再次拜师时归 0。
	LeaveSchoolType int32 `json:"leaveSchoolType,omitempty"`
	// SchoolMark 门派标记：1＝新门派弟子（客户端 have_school() 与 NewSchool 一起
	// 看）；2–4 的含义没有依据（条件表里有 SchoolMark == 2 / 3 / 4 的行），GM 可设。
	SchoolMark int32 `json:"schoolMark,omitempty"`
	// SchoolRuleValue 门规值（条件表里按数值区间比；增减规则没有依据，GM 可设）。
	SchoolRuleValue int32 `json:"schoolRuleValue,omitempty"`
}

// MemberOf 此刻算哪个门派的人（客户端 get_school() 同口径）：School 非空取
// School；否则下山 / 易容的取 LastSchool；都没有给空串。
func (s SchoolState) MemberOf() string {
	if s.School != "" {
		return s.School
	}
	if s.LeaveSchoolType == 2 || s.LeaveSchoolType == 3 {
		return s.LastSchool
	}
	return ""
}

// InSchool 是不是某个代码的成员：门派比 School，新门派比 NewSchool，势力比 Force。
func (s SchoolState) InSchool(code string) bool {
	return code != "" && (s.School == code || s.NewSchool == code || s.Force == code)
}
