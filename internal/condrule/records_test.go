package condrule

// records_test.go 记录类条件（任务接取门槛闭包里的大头）：Type 4 Task_Accepted
// 的「行存在 / max=-1 行不存在」、Type 5 状态格与声望数值、Type 8 Task_Completed
// 的已交（min=1）/ 未交（min=0）两种写法；公式组合与 Not；取值面没实现 Records
// 时同求不了；Known / Blocked / Props 不认记录类叶子。基础条件行与公式 26393
// 逐行取自真表 share/rule/condition.ini；公式 90001~90003 是为测组合现编的。

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// recordView 带记录面的取值面。
type recordView struct {
	view
	accepted  map[int]int64    // 任务 → 状态（0 进行中 / 2 可提交）
	completed map[int]bool     // 已交任务
	reputes   map[string]int64 // 声望名 → 数值
}

func (v recordView) Repute(name string) int64 { return v.reputes[name] }

func (v recordView) TaskStatus(taskID int) (int64, bool) {
	status, ok := v.accepted[taskID]
	return status, ok
}

func (v recordView) TaskCompleted(taskID int) bool { return v.completed[taskID] }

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
		"[300]\nType=2\nName=ToolBox\nPara1=jiu_90015\nmin=3\n" +
		"[6200]\nType=3\nName=NeiGongContainer\nPara1=ng_jz_005\nPara2=Level\nmin=3\n" +
		"[102095]\nType=4\nName=Plot_Record\nPara1=0\nPara2=80\nmax=-1\n"
	formulas := "[26393]\nFormula=105915&105911&105916\n" +
		"[90001]\nFormula=738&1434\n[90002]\nFormula=9670&17377\n[90003]\nFormula=10596|9998\n"
	direct := []string{"1410", "10596", "738", "3174", "102994", "111087", "1434", "10599", "1450", "9670", "9998",
		"109741", "111712", "105915", "105911", "105916", "17377", "300", "6200", "102095", "26393", "90001", "90002", "90003"}
	e, err := Load(writeTree(t, map[string]string{
		"share/rule/condition.ini":         conditions,
		"share/rule/condition_formula.ini": formulas,
	}), direct)
	if err != nil {
		t.Fatal(err)
	}
	// 新号：什么都没做过、没声望。已交 51 不在已接表。
	fresh := recordView{view: view{"School": "", "PowerLevel": "1"}}
	// 做过一些：已交 501 / 51 / 24048 / 51511，在办 1083，10881 各步已完成待提交，
	// 江湖声望 700，万兽声望 2000。
	progressed := recordView{view: view{"School": "", "PowerLevel": "30"},
		accepted:  map[int]int64{1083: 0, 10881: 2},
		completed: map[int]bool{501: true, 51: true, 24048: true, 51511: true},
		reputes:   map[string]int64{"repute_jianghu": 700, "repute_wanshou": 2000}}
	for id, want := range map[string][2]bool{
		"1410":   {true, true},   // 无门派
		"10596":  {false, false}, // 实力 100–99：关停写法，恒不满足
		"738":    {false, true},  // 江湖声望 ≥ 383
		"3174":   {false, false}, // ≥ 60418383
		"102994": {false, true},  // 万兽声望在 [1000, 30000]；没有该行按 0
		"111087": {false, false}, // 等级格：不求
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
		"17377":  {false, false},
		"300":    {false, false}, // ToolBox 不认
		"6200":   {false, false}, // NeiGongContainer 不认
		"102095": {false, false}, // Plot_Record 不认
		"26393":  {true, false},  // 天下变未交 & 倚天剑未接 & 倚天剑未交
		"90001":  {false, true},  // 声望 ≥ 383 & 51 未接
		"90002":  {false, false}, // & 求不了的场景门：拖垮
		"90003":  {false, true},  // 关停写法 | 24048 已交
	} {
		if got := e.Satisfied(fresh, id); got != want[0] {
			t.Errorf("新号：Satisfied(%s) = %t, want %t", id, got, want[0])
		}
		if got := e.Satisfied(progressed, id); got != want[1] {
			t.Errorf("做过一些：Satisfied(%s) = %t, want %t", id, got, want[1])
		}
	}
	// 做了被「未交」指着的那一个，条件落空——互斥的几个变体靠它互相排斥。
	if e.Satisfied(recordView{completed: map[int]bool{20635: true}}, "109741") ||
		e.Satisfied(recordView{completed: map[int]bool{43882: true}}, "111712") {
		t.Error("Not / max=-1 写法的「未交」在交了之后应不满足")
	}
	if e.Satisfied(recordView{accepted: map[int]int64{51030: 0}}, "26393") {
		t.Error("倚天剑在办时 26393 应不满足")
	}
	doing := recordView{accepted: map[int]int64{51: 0, 10881: 0}}
	if !e.Satisfied(doing, "1450") || e.Satisfied(doing, "1434") {
		t.Error("状态格：在办且进行中应满足；51 在办时「51 未接」应不满足")
	}
	over := recordView{reputes: map[string]int64{"repute_wanshou": 98000}}
	if e.Satisfied(over, "102994") {
		t.Error("声望超出区间上界应不满足")
	}
	// 取值面没实现 Records：记录类叶子同求不了——Satisfied 恒假、Blocked 放行、
	// Known 不认；Props 不把记录名当属性名。
	plain := view{"PowerLevel": "30"}
	if e.Satisfied(plain, "9670") || e.Satisfied(plain, "90001") || e.Satisfied(plain, "26393") {
		t.Error("没有记录面的取值场上记录类条件应不满足")
	}
	if e.Known("9670") || e.Known("90001") || e.Known("90002") || e.Known("17377") || !e.Known("1410") || !e.Known("10596") {
		t.Error("Known：记录类叶子与场景门不认，属性比较认")
	}
	if e.Blocked(plain, "9670") || e.Blocked(plain, "90001") || e.Blocked(plain, "26393") || !e.Blocked(plain, "10596") {
		t.Error("Blocked：没有记录面时记录类叶子放行，求得了的属性比较照拦")
	}
	if !e.Blocked(fresh, "10599") || e.Blocked(progressed, "10599") {
		t.Error("Blocked：有记录面时记录类叶子按求值拦（1083 未接 →「1083 在办」不满足）")
	}
	if e.Blocked(fresh, "1434") || !e.Blocked(recordView{accepted: map[int]int64{51: 0}}, "1434") {
		t.Error("Blocked：51 在办 →「51 未接」不满足，应拦")
	}
	if e.Blocked(fresh, "9670") || !e.Blocked(recordView{completed: map[int]bool{501: true}}, "9670") {
		t.Error("Blocked：501 交了 →「501 未交」不满足，应拦")
	}
	if props := e.Props("90003"); !reflect.DeepEqual(props, []string{"PowerLevel"}) {
		t.Errorf("Props(10596|9998) = %v, want [PowerLevel]", props)
	}
	if e.Stats.Unsupported != 5 || e.Stats.UnsupportedByKey["type 19/Func"] != 1 ||
		e.Stats.UnsupportedByKey["type 5/Repute_Record"] != 1 || e.Stats.UnsupportedByKey["type 2/ToolBox"] != 1 ||
		e.Stats.UnsupportedByKey["type 3/NeiGongContainer"] != 1 || e.Stats.UnsupportedByKey["type 4/Plot_Record"] != 1 {
		t.Errorf("Stats = %+v", e.Stats)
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
		{"做了 501", recordView{completed: map[int]bool{501: true}}, false, false, true},
		{"做了 24048", recordView{completed: map[int]bool{24048: true}}, true, true, true},
		{"接了倚天剑", recordView{accepted: map[int]int64{51030: 0}}, true, false, false},
		{"做了天下变", recordView{completed: map[int]bool{51511: true}}, true, false, false},
	} {
		for id, want := range map[string]bool{"9670": tc.notDone, "9998": tc.done, "26393": tc.formula} {
			if got := e.Satisfied(tc.v, id); got != want {
				t.Errorf("%s：Satisfied(%s) = %t, want %t", tc.name, id, got, want)
			}
		}
	}
}
