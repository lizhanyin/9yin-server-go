package condrule

// records_test.go 记录类条件（任务接取门槛闭包里的大头）逐种读法：Type 2 / 3 容器
// 的元素个数与元素列、Type 4 记录行的主列（行存在 / max=-1 行不存在）、Type 5 记录行
// 的某一列（状态格、声望数值 / 等级、生活职业熟练度、副本成功次数）、Type 8 位图
// （Task_Completed 已交 min=1 / 未交 min=0 两种写法，Origin_Completed、CardRec、
// OpenMapRec）、Type 19 函数门、Type 21 / 22 / 23 时间窗；公式组合与 Not；取值面没
// 实现相应接口时同求不了；Known / Blocked / Props 的口径；Compile / Explain /
// Static / Leaf。基础条件行与公式 26393 逐行取自真表 share/rule/condition.ini；
// 公式 90001~90005 是为测组合现编的。

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// recordView 带记录面 / 函数门 / 时钟的取值面。
type recordView struct {
	view
	// containers 容器 → 元素 → 个数；带列名的读法键是「元素.列」。
	containers map[string]map[string]int64
	// cells 记录表 → 「键:列」→ 值。
	cells map[string]map[string]int64
	// flags 位图表 → 号 → 置位。
	flags map[string]map[int64]bool
	// funcs 「函数号/参数」→ 本服认、且满足。不在表里＝本服不认这个函数。
	funcs map[string]bool
	now   time.Time
}

func (v recordView) Container(name, id, prop string) (int64, bool) {
	key := id
	if prop != "" {
		key = id + "." + prop
	}
	n, ok := v.containers[name][key]
	return n, ok
}

func (v recordView) Cell(table, key string, col int) (int64, bool) {
	n, ok := v.cells[table][fmt.Sprintf("%s:%d", key, col)]
	return n, ok
}

func (v recordView) Flag(table string, id int64) bool { return v.flags[table][id] }

func (v recordView) Func(id, arg string) (satisfied, known bool) {
	satisfied, known = v.funcs[id+"/"+arg]
	return satisfied, known
}

func (v recordView) Now() time.Time { return v.now }

// cell 记录格键。
func cell(key string, col int) string { return fmt.Sprintf("%s:%d", key, col) }

func TestEvaluatorRecords(t *testing.T) {
	conditions := "" +
		"[1410]\nType=1\nName=School\nPara1===\nmin=\nNot=0\n" +
		"[10596]\nType=1\nName=PowerLevel\nPara1=<>\nmin=100\nmax=99\n" +
		"[738]\nType=5\nName=Repute_Record\nPara1=1\nPara2=repute_jianghu\nmin=383\n" +
		"[3174]\nType=5\nName=Repute_Record\nPara1=1\nPara2=repute_jianghu\nmin=60418383\n" +
		"[102994]\nType=5\nName=Repute_Record\nNot=0\nPara1=1\nPara2=repute_wanshou\nmin=1000\nmax=30000\n" +
		"[111087]\nType=5\nName=Repute_Record\nNot=0\nPara1=2\nPara2=repute_huashan\nmin=2\n" +
		"[1434]\nType=4\nName=Task_Accepted\nPara1=0\nPara2=51\nmax=-1\n" +
		"[10599]\nType=4\nName=Task_Accepted\nPara1=0\nPara2=1083\nmin=0\n" +
		"[1450]\nType=5\nName=Task_Accepted\nPara1=6\nPara2=10881\nmin=0\nmax=0\n" +
		"[9670]\nType=8\nName=Task_Completed\nPara1=501\nmin=0\n" +
		"[9998]\nType=8\nName=Task_Completed\nPara1=24048\nmin=1\n" +
		"[109741]\nType=8\nName=Task_Completed\nNot=1\nPara1=20635\nmin=1\n" +
		"[111712]\nType=8\nName=Task_Completed\nNot=0\nPara1=43882\nPara2=51\nmin=0\nmax=-1\n" +
		"[105915]\nType=8\nName=Task_Completed\nPara1=51511\nmin=0\n" +
		"[105911]\nType=4\nName=Task_Accepted\nPara1=0\nPara2=51030\nmax=-1\n" +
		"[105916]\nType=8\nName=Task_Completed\nPara1=51030\nmin=0\n" +
		"[17377]\nType=19\nName=Func\nPara1=22\nPara2=2\nNot=0\n" +
		"[110625]\nType=19\nName=Func\nNot=1\nPara1=93\nPara2=ini\\scene\\scene10_HuaShanLunJian\n" +
		"[300]\nType=2\nName=ToolBox\nPara1=jiu_90015\nmin=3\n" +
		"[9503]\nType=2\nName=ToolBox\nPara1=key_qy_suzhou_sz325\nmin=0\nmax=0\n" +
		"[6200]\nType=3\nName=NeiGongContainer\nPara1=ng_jz_005\nPara2=Level\nmin=3\n" +
		"[690]\nType=3\nName=SkillContainer\nPara1=zs_base01_0h\nPara2=Level\nmin=2\n" +
		"[1088]\nType=3\nName=XueWeiContainer\nPara1=xw_0710\nPara2=Level\nmin=1\n" +
		"[29]\nType=3\nName=JingMaiContainer\nPara1=jm_shoushaoyin\nPara2=Level\nmin=2\n" +
		"[17]\nType=3\nName=QingGongContainer\nPara1=QG_SL_001\nPara2=Level\nmin=1\n" +
		"[9322]\nType=2\nName=BufferContainer\nPara1=buf_Clone002_Dex\nmin=1\n" +
		"[18144]\nType=3\nName=BufferContainer\nPara1=buf_ng_jh_306_db1\nPara2=Level\nmin=1\nmax=1\n" +
		"[3958]\nType=4\nName=job_rec\nPara1=0\nPara2=sh_jq\nmin=0\n" +
		"[731]\nType=5\nName=job_rec\nPara1=2\nPara2=sh_kg\nmin=320\n" +
		"[15350]\nType=5\nName=clone_success_level_rec\nPara1=1\nPara2=ini\\scene\\clone001\nmin=1\n" +
		"[840]\nType=8\nName=Origin_Completed\nPara1=1\nmin=1\n" +
		"[17680]\nType=8\nName=CardRec\nPara1=36\nPara2=1\nmin=1\n" +
		"[6907]\nType=8\nName=OpenMapRec\nPara1=1\nmin=1\n" +
		"[108630]\nType=19\nName=Func\nNot=0\nPara1=27\nPara2=177\n" +
		"[110814]\nType=21\nName=Time\nNot=0\nPara2=5\nPara3=18\nPara5=5\nPara6=24\n" +
		"[112140]\nType=21\nName=Time\nNot=0\nPara3=26\nPara6=28\n" +
		"[112256]\nType=21\nName=Time\nNot=0\nPara3=26\nPara6=1\n" +
		"[118119]\nType=21\nName=Time\nNot=0\nPara1=0\nPara2=0\nPara3=1\nPara4=0\nPara5=0\nPara6=1\n" +
		"[118121]\nType=21\nName=Time\nNot=1\nPara1=0\nPara2=0\nPara3=1\nPara4=0\nPara5=0\nPara6=1\n" +
		"[13655]\nType=21\nName=Time\nPara1=2012\nPara2=3\nPara3=26\nPara4=2012\nPara5=3\nPara6=26\n" +
		"[13708]\nType=22\nName=Time\nPara1=22\nPara2=0\nPara3=0\nPara4=8\nPara5=0\nPara6=0\n" +
		"[13704]\nType=23\nName=Time\nPara1=5\nPara2=0\n" +
		"[13787]\nType=23\nName=Time\nPara1=1\nPara2=1\n" +
		"[102095]\nType=4\nName=Plot_Record\nPara1=0\nPara2=80\nmax=-1\n"
	formulas := "[26393]\nFormula=105915&105911&105916\n" +
		"[90001]\nFormula=738&1434\n[90002]\nFormula=9670&17377\n[90003]\nFormula=10596|9998\n" +
		"[90004]\nFormula=102095&738\n[90005]\nFormula=102095|9670\n"
	direct := []string{"1410", "10596", "738", "3174", "102994", "111087", "1434", "10599", "1450", "9670", "9998",
		"109741", "111712", "105915", "105911", "105916", "17377", "110625", "300", "9503", "6200", "690", "1088", "29",
		"17", "9322", "18144", "3958", "731", "15350", "840", "17680", "6907", "108630", "110814", "112140", "112256",
		"118119", "118121", "13655", "13708", "13704", "13787", "102095", "26393", "90001", "90002", "90003", "90004", "90005"}
	e, err := Load(writeTree(t, map[string]string{
		"share/rule/condition.ini":         conditions,
		"share/rule/condition_formula.ini": formulas,
	}), direct)
	if err != nil {
		t.Fatal(err)
	}
	// 周三正午（下面所有不看时间的条件都在这一刻求）。
	noon := time.Date(2026, 5, 20, 12, 0, 0, 0, time.Local)
	// 新号：什么都没做过、没声望、包里没东西。
	fresh := recordView{view: view{"School": "", "PowerLevel": "1"}, now: noon}
	// 做过一些：已交 501 / 51 / 24048 / 51511，在办 1083，10881 待提交，江湖声望 700
	// （2 级）、万兽声望 2000（1 级）、华山声望 2 级；包里 3 瓶酒；学了 3 层的内功、
	// 2 层的招式、穴位、2 层经脉、轻功；带着一个 buff；学过采矿（熟练度 400）；副本
	// 难度 1 过了 2 次；拿到身份 1、卡片 36、开过地图 1；活动开关 177 开着。
	progressed := recordView{view: view{"School": "", "PowerLevel": "30"}, now: noon,
		containers: map[string]map[string]int64{
			"ToolBox":           {"jiu_90015": 3},
			"NeiGongContainer":  {"ng_jz_005.Level": 3},
			"SkillContainer":    {"zs_base01_0h.Level": 2},
			"XueWeiContainer":   {"xw_0710.Level": 1},
			"JingMaiContainer":  {"jm_shoushaoyin.Level": 2},
			"QingGongContainer": {"QG_SL_001.Level": 1},
			"BufferContainer":   {"buf_Clone002_Dex": 1, "buf_ng_jh_306_db1.Level": 1},
		},
		cells: map[string]map[string]int64{
			"Task_Accepted": {cell("1083", 6): 0, cell("10881", 6): 2},
			"Repute_Record": {cell("repute_jianghu", 1): 700, cell("repute_jianghu", 2): 2,
				cell("repute_wanshou", 1): 2000, cell("repute_wanshou", 2): 1, cell("repute_huashan", 2): 2},
			"job_rec":                 {cell("sh_kg", 2): 400},
			"clone_success_level_rec": {cell(`ini\scene\clone001`, 1): 2},
		},
		flags: map[string]map[int64]bool{
			"Task_Completed":   {501: true, 51: true, 24048: true, 51511: true},
			"Origin_Completed": {1: true},
			"CardRec":          {36: true},
			"OpenMapRec":       {1: true},
		},
		funcs: map[string]bool{"27/177": true},
	}
	for id, want := range map[string][2]bool{
		"1410":   {true, true},   // 无门派
		"10596":  {false, false}, // 实力 100–99：关停写法，恒不满足
		"738":    {false, true},  // 江湖声望 ≥ 383
		"3174":   {false, false}, // ≥ 60418383
		"102994": {false, true},  // 万兽声望在 [1000, 30000]；没有该行按 0
		"111087": {false, true},  // 华山声望等级 ≥ 2；没有该行按 0
		"1434":   {true, true},   // 51 未接（已交即不在已接表）
		"10599":  {false, true},  // 1083 在办
		"1450":   {false, false}, // 10881 须在办且状态＝进行中；待提交不算
		"9670":   {true, false},  // 501 未交；交了就不成立
		"9998":   {false, true},  // 24048 已交
		"109741": {true, true},   // 20635 未交（Not 写法）
		"111712": {true, true},   // 43882 未交（max=-1 写法）
		"105915": {true, false},  // 天下变 51511 未交
		"105911": {true, true},   // 倚天剑 51030 未接
		"105916": {true, true},   // 倚天剑未交
		"17377":  {false, false}, // 函数门：这个取值面不认函数 22
		"110625": {false, false}, // Not=1 的函数门：求不了也不翻
		"300":    {false, true},  // 包里 ≥ 3 瓶
		"9503":   {true, true},   // 包里没有这把钥匙
		"6200":   {false, true},  // 内功 ≥ 3 层
		"690":    {false, true},  // 招式 ≥ 2 层
		"1088":   {false, true},  // 穴位已打通
		"29":     {false, true},  // 经脉 ≥ 2 层
		"17":     {false, true},  // 轻功 ≥ 1 层
		"9322":   {false, true},  // 带着这个 buff
		"18144":  {false, true},  // buff 层数在 [1, 1]
		"3958":   {false, false}, // 没学过机巧
		"731":    {false, true},  // 采矿熟练度 ≥ 320
		"15350":  {false, true},  // 副本难度 1 过过
		"840":    {false, true},  // 身份 1 已获得
		"17680":  {false, true},  // 卡片 36
		"6907":   {false, true},  // 地图 1 已开
		"108630": {false, true},  // 活动开关 177
		"110814": {true, true},   // 每年 5 月 18~24 日；两个取值面都停在 5 月 20 日
		"102095": {false, false}, // Plot_Record 不认
		"26393":  {true, false},  // 天下变未交 & 倚天剑未接 & 倚天剑未交
		"90001":  {false, true},  // 声望 ≥ 383 & 51 未接
		"90002":  {false, false}, // & 求不了的函数门：拖垮
		"90003":  {false, true},  // 关停写法 | 24048 已交
		"90004":  {false, false}, // & 不认的剧情记录：拖垮
		"90005":  {true, false},  // 不认的剧情记录 | 501 未交
	} {
		if got := e.Satisfied(fresh, id); got != want[0] {
			t.Errorf("新号：Satisfied(%s) = %t, want %t", id, got, want[0])
		}
		if got := e.Satisfied(progressed, id); got != want[1] {
			t.Errorf("做过一些：Satisfied(%s) = %t, want %t", id, got, want[1])
		}
	}
	// 做了被「未交」指着的那一个，条件落空——互斥的几个变体靠它互相排斥。
	if e.Satisfied(recordView{now: noon, flags: map[string]map[int64]bool{"Task_Completed": {20635: true}}}, "109741") ||
		e.Satisfied(recordView{now: noon, flags: map[string]map[int64]bool{"Task_Completed": {43882: true}}}, "111712") {
		t.Error("Not / max=-1 写法的「未交」在交了之后应不满足")
	}
	if e.Satisfied(recordView{now: noon, cells: map[string]map[string]int64{"Task_Accepted": {cell("51030", 6): 0}}}, "26393") {
		t.Error("倚天剑在办时 26393 应不满足")
	}
	doing := recordView{now: noon, cells: map[string]map[string]int64{"Task_Accepted": {cell("51", 6): 0, cell("10881", 6): 0}}}
	if !e.Satisfied(doing, "1450") || e.Satisfied(doing, "1434") {
		t.Error("状态格：在办且进行中应满足；51 在办时「51 未接」应不满足")
	}
	over := recordView{now: noon, cells: map[string]map[string]int64{"Repute_Record": {cell("repute_wanshou", 1): 98000}}}
	if e.Satisfied(over, "102994") {
		t.Error("声望超出区间上界应不满足")
	}
	if !e.Satisfied(recordView{now: noon, cells: map[string]map[string]int64{"job_rec": {cell("sh_jq", 1): 1}}}, "3958") {
		t.Error("学过机巧（job_rec 有这一行）应满足 3958")
	}
	if !e.Satisfied(recordView{now: noon, containers: map[string]map[string]int64{"QingGongContainer": {"QG_SL_001.Level": 2}}}, "17") {
		t.Error("轻功 2 层应满足「轻功 ≥ 1 层」的 17")
	}

	// 时间窗：此刻在不在段里。日期段的三种写法、跨月；时刻段跨零点、两端都含；
	// 星期段单日与跨周。
	at := func(y int, m time.Month, d, h, mi, s int) recordView {
		return recordView{now: time.Date(y, m, d, h, mi, s, 0, time.Local)}
	}
	for id, want := range map[string]struct {
		in  []recordView
		out []recordView
	}{
		"110814": { // 每年 5 月 18~24 日
			in:  []recordView{at(2026, 5, 20, 12, 0, 0), at(2026, 5, 18, 0, 0, 0), at(2025, 5, 24, 23, 59, 59), at(2027, 5, 24, 23, 59, 59)},
			out: []recordView{at(2026, 5, 17, 23, 59, 59), at(2026, 5, 25, 0, 0, 0), at(2026, 6, 24, 12, 0, 0)}},
		"112140": { // 每月 26~28 日
			in:  []recordView{at(2026, 5, 26, 0, 0, 0), at(2026, 5, 28, 23, 59, 59), at(2026, 2, 27, 12, 0, 0)},
			out: []recordView{at(2026, 5, 25, 23, 59, 59), at(2026, 5, 29, 0, 0, 0), at(2026, 5, 20, 12, 0, 0)}},
		"112256": { // 每月 26 日~次月 1 日
			in:  []recordView{at(2026, 5, 26, 0, 0, 0), at(2026, 5, 31, 12, 0, 0), at(2026, 6, 1, 23, 59, 59)},
			out: []recordView{at(2026, 5, 25, 23, 59, 59), at(2026, 6, 2, 0, 0, 0), at(2026, 6, 15, 12, 0, 0)}},
		"118119": { // 每月 1 日
			in:  []recordView{at(2026, 5, 1, 0, 0, 0), at(2026, 12, 1, 23, 59, 59)},
			out: []recordView{at(2026, 5, 2, 0, 0, 0), at(2026, 5, 20, 12, 0, 0)}},
		"118121": { // 每月 1 日之外（Not=1）
			in:  []recordView{at(2026, 5, 2, 0, 0, 0), at(2026, 5, 20, 12, 0, 0)},
			out: []recordView{at(2026, 5, 1, 0, 0, 0), at(2026, 12, 1, 23, 59, 59)}},
		"13655": { // 只有 2012 年 3 月 26 日那一天
			in:  []recordView{at(2012, 3, 26, 0, 0, 0), at(2012, 3, 26, 23, 59, 59)},
			out: []recordView{at(2012, 3, 25, 23, 59, 59), at(2012, 3, 27, 0, 0, 0), at(2026, 3, 26, 12, 0, 0)}},
		"13708": { // 每晚 22 点到次日 8 点
			in:  []recordView{at(2026, 5, 20, 22, 0, 0), at(2026, 5, 20, 23, 30, 0), at(2026, 5, 21, 0, 0, 0), at(2026, 5, 21, 7, 59, 59), at(2026, 5, 21, 8, 0, 0)},
			out: []recordView{at(2026, 5, 20, 21, 59, 59), at(2026, 5, 21, 8, 0, 1), at(2026, 5, 21, 12, 0, 0)}},
		"13704": { // 星期五到星期日（2026-05-18 是星期一）
			in:  []recordView{at(2026, 5, 22, 12, 0, 0), at(2026, 5, 23, 12, 0, 0), at(2026, 5, 24, 12, 0, 0)},
			out: []recordView{at(2026, 5, 18, 12, 0, 0), at(2026, 5, 21, 12, 0, 0)}},
		"13787": { // 星期一
			in:  []recordView{at(2026, 5, 18, 12, 0, 0), at(2026, 5, 25, 12, 0, 0)},
			out: []recordView{at(2026, 5, 24, 12, 0, 0), at(2026, 5, 19, 12, 0, 0)}},
	} {
		for _, v := range want.in {
			if !e.Satisfied(v, id) {
				t.Errorf("时间窗 %s：%s 应在段里", id, v.now.Format("2006-01-02 15:04:05"))
			}
		}
		for _, v := range want.out {
			if e.Satisfied(v, id) {
				t.Errorf("时间窗 %s：%s 不该在段里", id, v.now.Format("2006-01-02 15:04:05"))
			}
		}
	}

	// 取值面没实现相应接口：记录类叶子 / 函数门 / 时间窗同求不了——Satisfied 恒假、
	// Blocked 放行、Known 不认（时间窗只要时钟，Known 认）；Props 不把记录名当属性名。
	plain := view{"PowerLevel": "30"}
	if e.Satisfied(plain, "9670") || e.Satisfied(plain, "90001") || e.Satisfied(plain, "26393") || e.Satisfied(plain, "300") {
		t.Error("没有记录面的取值场上记录类条件应不满足")
	}
	if e.Known("9670") || e.Known("90001") || e.Known("90002") || e.Known("17377") || e.Known("110625") ||
		e.Known("108630") || !e.Known("110814") || !e.Known("13708") || !e.Known("1410") || !e.Known("10596") {
		t.Error("Known：记录类叶子与函数门不认，时间窗与属性比较认")
	}
	if e.Blocked(plain, "9670") || e.Blocked(plain, "90001") || e.Blocked(plain, "26393") || e.Blocked(plain, "108630") || !e.Blocked(plain, "10596") {
		t.Error("Blocked：没有记录面时记录类叶子放行；函数门任何时候不拦；求得了的属性比较照拦")
	}
	if !e.Blocked(fresh, "10599") || e.Blocked(progressed, "10599") {
		t.Error("Blocked：有记录面时记录类叶子按求值拦（1083 未接 →「1083 在办」不满足）")
	}
	if e.Blocked(fresh, "1434") || !e.Blocked(doing, "1434") {
		t.Error("Blocked：51 在办 →「51 未接」不满足，应拦")
	}
	if e.Blocked(fresh, "9670") || !e.Blocked(recordView{now: noon, flags: map[string]map[int64]bool{"Task_Completed": {501: true}}}, "9670") {
		t.Error("Blocked：501 交了 →「501 未交」不满足，应拦")
	}
	if e.Blocked(progressed, "108630") || !e.Blocked(progressed, "13708") {
		t.Error("Blocked：函数门不拦（开关没开也不拦）；时刻段求得了，正午不在「22 点到 8 点」里应拦")
	}
	if props := e.Props("90003"); !reflect.DeepEqual(props, []string{"PowerLevel"}) {
		t.Errorf("Props(10596|9998) = %v, want [PowerLevel]", props)
	}
	if props := e.Props("90002"); props != nil {
		t.Errorf("Props(9670&17377) = %v, want 空", props)
	}
	if e.Stats.Unsupported != 1 || e.Stats.UnsupportedByKey["type 4/Plot_Record"] != 1 {
		t.Errorf("Stats = %+v", e.Stats)
	}

	// Explain：没满足的叶子。& 每支都列，| 整支没满足才列；条件满足给空。
	if got := e.Explain(progressed, "26393"); !reflect.DeepEqual(got, []string{"105915"}) {
		t.Errorf("Explain(26393) = %v, want [105915]", got)
	}
	if got := e.Explain(fresh, "90001"); !reflect.DeepEqual(got, []string{"738"}) {
		t.Errorf("Explain(90001) = %v, want [738]（51 未接那半成立）", got)
	}
	if got := e.Explain(fresh, "90003"); !reflect.DeepEqual(got, []string{"10596", "9998"}) {
		t.Errorf("Explain(90003) = %v, want [10596 9998]", got)
	}
	if got := e.Explain(progressed, "90003"); got != nil {
		t.Errorf("Explain(90003) 满足时 = %v, want 空", got)
	}
	if got := e.Explain(progressed, "90002"); !reflect.DeepEqual(got, []string{"17377", "9670"}) {
		t.Errorf("Explain(90002) = %v, want [9670 17377]（501 交了、函数门求不了）", got)
	}
	// Static：只看树。求不了的叶子卡住才算满足不了；函数门、时间窗结构上求得了。
	if sat, _ := e.Static("90001"); !sat {
		t.Error("Static(90001) 应可满足")
	}
	if sat, blockers := e.Static("90004"); sat || !reflect.DeepEqual(blockers, []string{"102095"}) {
		t.Errorf("Static(90004) = %t %v, want false [102095]", sat, blockers)
	}
	if sat, blockers := e.Static("90005"); !sat || blockers != nil {
		t.Errorf("Static(90005) = %t %v, want true（不认的那支在 | 里不碍事）", sat, blockers)
	}
	if sat, blockers := e.Static("555555"); sat || !reflect.DeepEqual(blockers, []string{"555555"}) {
		t.Errorf("Static(555555) = %t %v, want false [555555]", sat, blockers)
	}
	if sat, blockers := e.Static("102095"); sat || !reflect.DeepEqual(blockers, []string{"102095"}) {
		t.Errorf("Static(102095) = %t %v, want false [102095]", sat, blockers)
	}
	// Leaf：基础条件的原文。
	if leaf, ok := e.Leaf("731"); !ok || leaf.Type != "5" || leaf.Name != "job_rec" || leaf.Para != [6]string{"2", "sh_kg", "", "", "", ""} ||
		!leaf.HasMin || leaf.Min != "320" || leaf.HasMax {
		t.Errorf("Leaf(731) = %+v %t", leaf, ok)
	}
	if _, ok := e.Leaf("90001"); ok {
		t.Error("公式不是基础条件")
	}

	// Compile：临时表达式，语法同公式。
	x, err := e.Compile("738&1434")
	if err != nil {
		t.Fatal(err)
	}
	if x.Satisfied(fresh) || !x.Satisfied(progressed) || !x.Known() || x.Unknown() != nil {
		t.Error("Compile(738&1434) 应同公式 90001")
	}
	if y, _ := e.Compile("738&1434"); y != x {
		t.Error("同一段原文应只编译一次")
	}
	if x, err = e.Compile("(738|9670)&1434"); err != nil || !x.Satisfied(fresh) || x.Satisfied(recordView{now: noon,
		flags: map[string]map[int64]bool{"Task_Completed": {501: true}}}) {
		t.Errorf("Compile((738|9670)&1434) = %v %v：新号靠 9670 成立、没声望且 501 交了就不成立", x, err)
	}
	if x, err = e.Compile("738&555555"); err != nil || x.Satisfied(progressed) || x.Known() || !reflect.DeepEqual(x.Unknown(), []string{"555555"}) {
		t.Errorf("不在装载范围的条件号：那一支恒假、Unknown 列出（%v %v）", x.Unknown(), err)
	}
	if got := x.Explain(progressed); !reflect.DeepEqual(got, []string{"555555"}) {
		t.Errorf("Explain(738&555555) = %v, want [555555]（738 满足，只剩求不了的那一支）", got)
	}
	for _, bad := range []string{"738&", "(738", "738 1434", "&&", ""} {
		if _, err := e.Compile(bad); err == nil {
			t.Errorf("Compile(%q) 应报语法错", bad)
		}
	}
}

// TestRecordSemanticsRealData 已交 / 未交两种写法的真实锚点（真表 condition.ini）：
// 9670「501 未交」、9998「24048 已交」、公式 26393（「拜入师门」41 的接取条件之一：
// 天下变 51511 未交 & 倚天剑 51030 未接 & 倚天剑未交——没走过那两条线才拜得进
// 八大派）。
func TestRecordSemanticsRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "rule", "condition.ini")); err != nil {
		t.Skipf("数据根没有 share/rule/condition.ini（%v）", err)
	}
	e, err := Load(root, []string{"9670", "9998", "26393"})
	if err != nil {
		t.Fatal(err)
	}
	if e.rows["9670"] == nil || e.rows["9998"] == nil || e.formulas["26393"] == "" {
		t.Skip("数据根没有 9670 / 9998 / 26393 这几行")
	}
	for _, tc := range []struct {
		name          string
		v             recordView
		notDone, done bool // 9670 / 9998
		formula       bool // 26393
	}{
		{"新号", recordView{}, true, false, true},
		{"做了 501", recordView{flags: map[string]map[int64]bool{"Task_Completed": {501: true}}}, false, false, true},
		{"做了 24048", recordView{flags: map[string]map[int64]bool{"Task_Completed": {24048: true}}}, true, true, true},
		{"接了倚天剑", recordView{cells: map[string]map[string]int64{"Task_Accepted": {cell("51030", 6): 0}}}, true, false, false},
		{"做了天下变", recordView{flags: map[string]map[int64]bool{"Task_Completed": {51511: true}}}, true, false, false},
	} {
		for id, want := range map[string]bool{"9670": tc.notDone, "9998": tc.done, "26393": tc.formula} {
			if got := e.Satisfied(tc.v, id); got != want {
				t.Errorf("%s：Satisfied(%s) = %t, want %t", tc.name, id, got, want)
			}
		}
	}
}
