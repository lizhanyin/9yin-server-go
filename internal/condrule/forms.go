package condrule

// forms.go 基础条件的读法表：condition.ini 的 Type + Name 归到哪一种取值方式、从
// 取值面的哪一列取数。
//
// 类型语义没有类型表可查（判定在客户端原生代码里），下面每一种都是按行形态、客户端
// Lua 的同款读取、本服已有的记录镜像推出来的；拿不准的不收，按求不了（condrule 的
// Stats 里照旧计数）。真表里的行形态（部署数据根 share/rule/condition.ini）：
//
//	Type 1   玩家属性比较（Name 是属性名）
//	Type 2   容器里某个元素的个数：Para1＝元素号，落在 [min,max]。写法三种——
//	         min=1（有）、min=0 max=0（没有）、min=1 max=1（恰好一个）
//	Type 3   容器元素的某一列：Para1＝元素号、Para2＝列名（Level / MaxLevel /
//	         RonghuiLevel），落在 [min,max]；没有这个元素不成立
//	Type 4   记录行的主列：Para2＝行的键，没有这一行按 -1。「行不存在」写 max=-1
//	         （Task_Accepted 全表 1006 行里 938 行——「拜入师门」41 要求其余七派
//	         的拜入任务都未接）；「行存在」写 min=0（job_rec 28 行、UseCardRec 57 行、
//	         SecondWearWuJiRec 289 行、QingGongRec 24 行，都是 Para1=0 min=0）。
//	         Para1＝0 读这张表的主列，不是 0 读那一列（Task_Accepted Para1=6 max=-1
//	         两行，主列本来就是 6）。Repute_Record 的主列是数值（43 行
//	         「Para1=0 min=数值」）
//	Type 5   记录行的某一列：Para1＝列号、Para2＝键，落在 [min,max]。
//	         Task_Accepted 只认 6（accept_rec_status）；Repute_Record 认 1 数值 /
//	         2 等级，没有该行按 0（客户端 show_reputation_limit 同口径）；
//	         job_rec 各列按 lifejobrec 的列序（1 等级 / 2 本级熟练度…）；
//	         clone_success_level_rec 第 c 列＝难度 c 的成功次数
//	Type 8   位图表的一位：Para1＝号。min=1 已置位；min=0 未置位
//	Type 19  函数门：Para1＝函数号、Para2＝参数，由取值面认（FuncView）
//	Type 21  日期段：Para1..Para6＝起始年月日、结束年月日（含两端）。年、月可以
//	         留空（或 0）＝不限——只给月日是每年一轮（110814「5 月 18 日~24 日」）、
//	         只给日是每月一轮（112140「26 日~28 日」、112256「26 日~次月 1 日」）。
//	         日必须给
//	Type 22  时刻段：Para1..Para3＝起始时分秒、Para4..Para6＝结束时分秒（含两端）；
//	         结束早于起始＝跨零点（全表 144 行里「22 点到次日 8 点」这类 11 行）
//	Type 23  星期段：Para1..Para2＝起止星期（含两端；0 星期日、1 星期一…6 星期六
//	         ——13787~13793 七行逐一对应一周七天），结束早于起始＝跨周
//	         （13704「5..0」星期五到星期日）
//
// 不收的：Type 6/7 业报、Type 9 / 10 / 11 / 12 / 13（容器序号、行数、位图计数——
// 各只有个位数行，读法拿不准）、Type 18 装备槽（槽号没有对照）、剧情 / 师徒 / 好友 /
// 姻缘 / 帮会 / 阵法这些没有记录镜像的表。

import (
	"strconv"
	"strings"
	"time"
)

// leafKind 读法种类。
type leafKind uint8

const (
	kindNone           leafKind = iota // 不在读法表里：求不了
	kindProp                           // Type 1 属性比较
	kindContainerCount                 // Type 2 容器里某个元素的个数
	kindElementProp                    // Type 3 容器元素的某一列
	kindRowValue                       // Type 4 记录行的主列（行不存在按 -1）
	kindCell                           // Type 5 记录行的某一列
	kindFlag                           // Type 8 位图表的一位
	kindFunc                           // Type 19 函数门
	kindDateRange                      // Type 21 日期段
	kindClockRange                     // Type 22 时刻段
	kindWeekdayRange                   // Type 23 星期段
)

// needsRecords 这读法从 Records 取数（Known 不带取值面，不认它可求）。
func (k leafKind) needsRecords() bool { return k >= kindContainerCount && k <= kindFlag }

// isWindow 这读法是时间窗（从 Clock 取此刻）。
func (k leafKind) isWindow() bool { return k >= kindDateRange }

// form 一种读法的取数参数。
type form struct {
	kind leafKind
	// mainCol Type 4 的主列（Para1＝0 时读它）。
	mainCol int
	// zero Type 5 没有这一行时按 0 算（false＝没有这一行就不成立）。
	zero bool
}

// containerCounts 收 Type 2「元素个数」的容器。
var containerCounts = map[string]bool{
	"ToolBox": true, "BufferContainer": true, "SkillContainer": true, "NeiGongContainer": true, "EquipBox": true,
}

// elementProps 收 Type 3「元素的某一列」的容器。
var elementProps = map[string]bool{
	"NeiGongContainer": true, "SkillContainer": true, "XueWeiContainer": true, "JingMaiContainer": true,
	"QingGongContainer": true, "BufferContainer": true,
}

// rowMainCols 收 Type 4「记录行主列」的表与它的主列。
var rowMainCols = map[string]int{
	"Task_Accepted": 6, // accept_rec_status
	"Repute_Record": 1, // 数值
	"job_rec":       1, // 等级
}

// cellTables 收 Type 5「记录行某一列」的表；值为没有这一行时按不按 0 算。
var cellTables = map[string]bool{
	"Task_Accepted": false, "Repute_Record": true, "job_rec": false, "clone_success_level_rec": false,
}

// flagTables 收 Type 8 的位图表。
var flagTables = map[string]bool{
	"Task_Completed": true, "Origin_Completed": true, "CardRec": true, "OpenMapRec": true, "Plot_Completed": true,
}

// reading 按行查读法表（行形态不全——该给的列没给——也算不收）。
func (r *row) reading() (form, bool) {
	switch r.typ {
	case "1":
		return form{kind: kindProp}, true
	case "2":
		// 真表里只有一行上下界都没给（838 EquipBox），读不出要求，不收。
		if containerCounts[r.name] && r.para != "" && (r.hasMin || r.hasMax) {
			return form{kind: kindContainerCount}, true
		}
	case "3":
		if elementProps[r.name] && r.para != "" && r.para2 != "" {
			return form{kind: kindElementProp}, true
		}
	case "4":
		if col, ok := rowMainCols[r.name]; ok && r.para2 != "" {
			return form{kind: kindRowValue, mainCol: col}, true
		}
	case "5":
		zero, ok := cellTables[r.name]
		switch r.name {
		case "Task_Accepted":
			ok = ok && r.para == "6"
		case "Repute_Record":
			ok = ok && (r.para == "1" || r.para == "2")
		}
		if ok && r.para2 != "" {
			return form{kind: kindCell, zero: zero}, true
		}
	case "8":
		if flagTables[r.name] && r.para != "" {
			return form{kind: kindFlag}, true
		}
	case "19":
		if r.name == "Func" && r.para != "" {
			return form{kind: kindFunc}, true
		}
	case "21":
		if r.name == "Time" && r.para3 != "" && r.para6 != "" {
			return form{kind: kindDateRange}, true
		}
	case "22":
		if r.name == "Time" && r.para != "" && r.para4 != "" {
			return form{kind: kindClockRange}, true
		}
	case "23":
		if r.name == "Time" && weekday(r.para) >= 0 && weekday(r.para2) >= 0 {
			return form{kind: kindWeekdayRange}, true
		}
	}
	return form{}, false
}

// record 记录类读法（容器 / 记录行 / 位图）。取值面对没有的东西给 ok=false，各读法
// 自己定它算不算：元素个数按 0、位图按未置位，其余不成立。
func (r *row) record(rec Records) bool {
	switch r.form.kind {
	case kindContainerCount:
		n, _ := rec.Container(r.name, r.para, "")
		return r.bounded(float64(n))
	case kindElementProp:
		v, ok := rec.Container(r.name, r.para, r.para2)
		return ok && r.bounded(float64(v))
	case kindRowValue:
		col := r.form.mainCol
		if r.para != "0" {
			col = condInt(r.para)
		}
		v, ok := rec.Cell(r.name, r.para2, col)
		if !ok {
			v = -1
		}
		return r.bounded(float64(v))
	case kindCell:
		v, ok := rec.Cell(r.name, r.para2, condInt(r.para))
		if !ok {
			if !r.form.zero {
				return false
			}
			v = 0
		}
		return r.bounded(float64(v))
	case kindFlag:
		set := rec.Flag(r.name, int64(condInt(r.para)))
		if r.min == "0" { // 未置位的写法（见包注释）；当成已置位的话互斥的几个变体互相等对方置位，整族接不到
			return !set
		}
		return set
	}
	return false
}

// weekday 星期列的取值（0..6）；不是数字或越界给 -1。
func weekday(value string) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < 0 || n > 6 {
		return -1
	}
	return n
}

// inWindow 此刻在不在这一行的时间窗里。
func (r *row) inWindow(now time.Time) bool {
	switch r.form.kind {
	case kindDateRange:
		return r.inDateRange(now)
	case kindClockRange:
		return r.inClockRange(now)
	case kindWeekdayRange:
		return r.inWeekdayRange(now)
	}
	return false
}

// inDateRange Type 21：把带通配的起始年月展开成具体的日子，看此刻落不落在
// 「起始日 0 点 ~ 结束日 24 点」里。年不给看前后各一年（跨年的段落在哪一年都
// 能对上），月不给看十二个月。
func (r *row) inDateRange(now time.Time) bool {
	d1, d2 := condInt(r.para3), condInt(r.para6)
	if d1 < 1 || d2 < 1 {
		return false
	}
	y1, m1 := condInt(r.para), condInt(r.para2)
	y2, m2 := condInt(r.para4), condInt(r.para5)
	years := []int{now.Year() - 1, now.Year(), now.Year() + 1}
	if y1 > 0 {
		years = []int{y1}
	}
	months := make([]int, 0, 12)
	for m := 1; m <= 12; m++ {
		months = append(months, m)
	}
	if m1 >= 1 && m1 <= 12 {
		months = []int{m1}
	}
	for _, y := range years {
		for _, m := range months {
			start := time.Date(y, time.Month(m), d1, 0, 0, 0, 0, now.Location())
			if end := dateWindowEnd(start, y2, m2, d2); !now.Before(start) && !now.After(end) {
				return true
			}
		}
	}
	return false
}

// dateWindowEnd 日期段的结束日 24 点前一刻。给了结束月：年不给取起始年（跨年——
// 结束月早于起始月——加一年）；没给结束月：同月的结束日，结束日早于起始日算到
// 下个月（「26 日~次月 1 日」）。
func dateWindowEnd(start time.Time, y2, m2, d2 int) time.Time {
	endOfDay := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999_999_999, t.Location())
	}
	if m2 >= 1 && m2 <= 12 {
		y := start.Year()
		if y2 > 0 {
			y = y2
		} else if m2 < int(start.Month()) {
			y++
		}
		return endOfDay(time.Date(y, time.Month(m2), d2, 0, 0, 0, 0, start.Location()))
	}
	end := time.Date(start.Year(), start.Month(), d2, 0, 0, 0, 0, start.Location())
	if d2 < start.Day() {
		end = end.AddDate(0, 1, 0)
	}
	return endOfDay(end)
}

// inClockRange Type 22：换成当日秒数比较，跨零点的段两头都算在里面。
func (r *row) inClockRange(now time.Time) bool {
	clock := func(h, m, s string) int {
		return condInt(h)*3600 + condInt(m)*60 + condInt(s)
	}
	start, end := clock(r.para, r.para2, r.para3), clock(r.para4, r.para5, r.para6)
	if start > 86399 || end > 86399 {
		return false
	}
	cur := now.Hour()*3600 + now.Minute()*60 + now.Second()
	if start <= end {
		return cur >= start && cur <= end
	}
	return cur >= start || cur <= end
}

// inWeekdayRange Type 23：Go 的 Weekday 同样是 0 星期日，直接比；跨周的段两头都算。
func (r *row) inWeekdayRange(now time.Time) bool {
	start, end := weekday(r.para), weekday(r.para2)
	cur := int(now.Weekday())
	if start <= end {
		return cur >= start && cur <= end
	}
	return cur >= start || cur <= end
}
