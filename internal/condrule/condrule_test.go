package condrule

// condrule_test.go 条件求值：夹具覆盖 Type 1 的三种比较、Not、公式优先级与括号、
// 取不到的属性；真实数据锚点出自装备包条件闭包审计（tmp/attraudit/m4_cond2.py）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

type view map[string]string

func (v view) Prop(name string) (string, bool) {
	s, ok := v[name]
	return s, ok
}

func TestEvaluatorFixture(t *testing.T) {
	base := "" +
		"[1]\nType=1\nName=PowerLevel\nPara1=<>\nmin=1\nmax=10\n" +
		"[2]\nType=1\nName=PowerLevel\nPara1=<>\nmin=101\n" +
		"[3]\nType=1\nName=CurNeiGongWuXing\nPara1===\nmin=7\n" +
		"[4]\nType=1\nName=Sex\nPara1=!=\nmin=1\n" +
		"[5]\nType=1\nName=Sex\nPara1===\nmin=1\n" +
		"[6]\nType=1\nName=CurJingMai\nPara1===\nmin=jm_dantian\n" +
		"[7]\nType=9\nName=EquipBox\nPara1=ItemType\nmin=119\n" +
		"[8]\nType=1\nName=PowerLevel\nPara1=<>\nmin=1\nmax=10\nNot=1\n"
	e, err := Load(writeTree(t, map[string]string{
		"share/rule/condition.ini":         base,
		"share/rule/condition_formula.ini": "[100]\nFormula=1&3\n[101]\nFormula=3|7\n[102]\nFormula=1|2&3\n[103]\nFormula=(1|2)&3\n[104]\nFormula=4|5\n[105]\nFormula=8\n[106]\nFormula=7\n[107]\nFormula=6\n",
	}), []string{"100", "101", "102", "103", "104", "105", "106", "107", "1", "999"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		v    view
		want map[string]bool
	}{
		{"实力 5、阳刚", view{"PowerLevel": "5", "CurNeiGongWuXing": "7", "Sex": "1", "CurJingMai": "jm_dantian"},
			map[string]bool{"1": true, "2": false, "100": true, "101": true, "102": true, "103": true, "104": true, "105": false, "106": false, "107": true, "999": false}},
		{"实力 150、太极、女", view{"PowerLevel": "150", "CurNeiGongWuXing": "5", "Sex": "2", "CurJingMai": "jm_x"},
			map[string]bool{"1": false, "2": true, "100": false, "101": false, "102": false, "103": false, "104": true, "105": true, "106": false, "107": false}},
		// & 优先于 |：1|2&3 ＝ 1|(2&3)；(1|2)&3 另算。
		{"实力 150、阳刚", view{"PowerLevel": "150", "CurNeiGongWuXing": "7", "Sex": "1"},
			map[string]bool{"102": true, "103": true}},
		{"实力 150、阴柔", view{"PowerLevel": "150", "CurNeiGongWuXing": "6", "Sex": "1"},
			map[string]bool{"102": false, "103": false}},
	} {
		for id, want := range tc.want {
			if got := e.Satisfied(tc.v, id); got != want {
				t.Errorf("%s：Satisfied(%s) = %t, want %t", tc.name, id, got, want)
			}
		}
	}
	// 取不到的属性：不满足（Not=1 的反过来）。
	if e.Satisfied(view{}, "1") || !e.Satisfied(view{}, "105") {
		t.Error("属性取不到时：普通条件不满足、Not=1 的满足")
	}
	if e.Satisfied(view{"PowerLevel": "5"}, "") != true || e.Satisfied(view{"PowerLevel": "5"}, "0") != true {
		t.Error("空条件与占位 0 恒真")
	}
	if e.Stats.Unsupported != 2 || e.Stats.UnsupportedByKey["type 9/EquipBox"] != 1 || e.Stats.UnsupportedByKey["missing"] != 1 {
		t.Errorf("Stats = %+v", e.Stats)
	}
	var nilEval *Evaluator
	if nilEval.Satisfied(view{}, "1") {
		t.Error("nil 求值器应恒假")
	}
}

// TestEquipmentClosureRealData 装备包条件闭包的真实锚点：六伤武器的实力分档、按
// 运行内功五行的加成、格挡 buff 的恒真条件、求不了的 EquipBox / 场景函数。
func TestEquipmentClosureRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "rule", "condition.ini")); err != nil {
		t.Skipf("数据根没有 share/rule/condition.ini（%v）", err)
	}
	direct := []string{"121225", "121226", "121233", "122314", "122315", "122316", "20216", "116233", "27595"}
	e, err := Load(root, direct)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		v    view
		want map[string]bool
	}{
		{"实力 5、阳刚", view{"PowerLevel": "5", "CurNeiGongWuXing": "7", "Sex": "1"},
			map[string]bool{
				"121225": false, // PowerLevel 1–10 & InteractStatus==173：InteractStatus 取不到 → 不满足
				"121226": false, // 11–20
				"122315": true,  // CurNeiGongWuXing==7 | InteractStatus==216
				"122314": false, // ==5
				"122316": false, // ==6
				"20216":  true,  // Sex!=1 | Sex==1
			}},
		{"实力 25、太极", view{"PowerLevel": "25", "CurNeiGongWuXing": "5", "Sex": "2"},
			map[string]bool{"121225": false, "122315": false, "122314": true, "122316": false, "20216": true}},
	} {
		for id, want := range tc.want {
			if got := e.Satisfied(tc.v, id); got != want {
				t.Errorf("%s：Satisfied(%s) = %t, want %t", tc.name, id, got, want)
			}
		}
	}
	// 求不了的一律不满足：Type 9 EquipBox；Type 19 场景函数是读法里的一类（要取值面
	// 认函数，见 forms.go），这个取值面不认，同样不满足——但不算进装载统计的「求不了」。
	if e.Satisfied(view{"PowerLevel": "50"}, "116233") || e.Satisfied(view{"PowerLevel": "50"}, "27595") {
		t.Error("EquipBox / 场景函数条件求不了，应不满足")
	}
	if e.Stats.UnsupportedByKey["type 9/EquipBox"] != 1 || e.Stats.UnsupportedByKey["type 19/Func"] != 0 {
		t.Errorf("Stats = %+v", e.Stats)
	}
	if len(e.formulas) < 10000 || len(e.rows) < 10 {
		t.Errorf("规则表装载异常：公式 %d 条、基础条件 %d 条", len(e.formulas), len(e.rows))
	}
}

// TestLoadXMLSupplement ini/rule/condition*.xml（同一张表的 XML 写法）只补 INI 没有的号：新号能求、
// 同号的以 INI 为准（基础条件与公式都是）、XML 公式串得起两边的行；INI 缺席照旧报错（XML 顶不了正表）。
func TestLoadXMLSupplement(t *testing.T) {
	files := map[string]string{
		"share/rule/condition.ini": "[1]\nType=1\nName=PowerLevel\nPara1=<>\nmin=1\nmax=10\n" +
			"[3]\nType=1\nName=CurNeiGongWuXing\nPara1===\nmin=7\n" +
			"[900001]\nType=1\nName=Sex\nPara1===\nmin=2\n",
		"share/rule/condition_formula.ini": "[100]\nFormula=1&3\n",
		"ini/rule/condition.xml": "<Object>\r\n" +
			"  <Property ID = \"900001\" Type = \"1\" Name = \"Sex\" Para1 = \"==\" min = \"1\" Desc = \"同号：应被 INI 顶掉\" />\r\n" +
			"  <Property ID = \"900002\" Type = \"1\" Name = \"InParry\" Para1 = \"==\" min = \"1\" />\r\n" +
			"  <Property ID = \"900003\" Type = \"2\" Name = \"BufferContainer\" Para1 = \"buf_x\" min = \"1\" />\r\n" +
			"</Object>\r\n",
		"ini/rule/condition_formula.xml": "<Object>\r\n  <Property ID = \"900010\" Formula = \"1&900002|900003\" />\r\n" +
			"  <Property ID = \"100\" Formula = \"1\" />\r\n</Object>\r\n",
	}
	e, err := Load(writeTree(t, files), []string{"100", "900001", "900002", "900003", "900010"})
	if err != nil {
		t.Fatal(err)
	}
	v := recordView{view: view{"PowerLevel": "5", "CurNeiGongWuXing": "1", "Sex": "2", "InParry": "1"},
		containers: map[string]map[string]int64{"BufferContainer": {"buf_x": 1}}}
	for id, want := range map[string]bool{"900001": true, "900002": true, "900003": true, "900010": true, "100": false} {
		if got := e.Satisfied(v, id); got != want {
			t.Errorf("%s = %v（应 %v）", id, got, want)
		}
	}
	if leaf, _ := e.Leaf("900001"); leaf.Min != "2" || leaf.Desc != "" {
		t.Errorf("同号应以 INI 为准：%+v", leaf)
	}

	// 全量模式同样补。
	full, err := Load(writeTree(t, files), nil)
	if err != nil {
		t.Fatal(err)
	}
	v.view["InParry"], v.containers = "0", nil
	if full.Satisfied(v, "900002") || full.Satisfied(v, "900010") {
		t.Error("InParry=0、没有 buf_x：900002、900010 应不满足")
	}
	v.view["InParry"] = "1"
	if !full.Satisfied(v, "900010") {
		t.Error("InParry=1：900010 应满足")
	}

	if _, err := Load(writeTree(t, map[string]string{"ini/rule/condition.xml": files["ini/rule/condition.xml"]}), nil); err == nil {
		t.Fatal("INI 缺席要报错")
	}
}

// TestLoadXMLBrokenAndCase XML 补充表写坏了不连累正表（INI 的条件照常求值，原因记在 Stats.Broken）；
// XML 的列名不分大小写（手写的 `Min="1"` 不能悄悄当没写）。
func TestLoadXMLBrokenAndCase(t *testing.T) {
	files := map[string]string{
		"share/rule/condition.ini":         "[1]\nType=1\nName=PowerLevel\nPara1=<>\nmin=1\nmax=10\n",
		"share/rule/condition_formula.ini": "[100]\nFormula=1\n",
		"ini/rule/condition.xml":           "<Object>\r\n\t<Property id=\"900001\" type=\"1\" NAME=\"InParry\" PARA1=\"==\" Min=\"1\" />\r\n</Object>\r\n",
		"ini/rule/condition_formula.xml":   "<Object>\r\n\t<Property ID=\"900010\" formula=\"1|900001\" />\r\n</Object>\r\n",
	}
	e, err := Load(writeTree(t, files), nil)
	if err != nil {
		t.Fatal(err)
	}
	v := recordView{view: view{"PowerLevel": "50", "InParry": "1"}}
	if !e.Satisfied(v, "900001") || !e.Satisfied(v, "900010") || e.Satisfied(v, "1") {
		t.Errorf("列名不分大小写应照常求值：900001 / 900010 应满足、1 不该满足")
	}
	if e.Stats.Broken != "" {
		t.Errorf("XML 没坏，Stats.Broken = %q", e.Stats.Broken)
	}

	files["ini/rule/condition.xml"] = "<Object>\r\n\t<Property ID=\"900001\" Type=\"1\" Name=\"InParry\" Para1=\"==\"\r\n</Object>\r\n" // 引号没闭合
	e, err = Load(writeTree(t, files), nil)
	if err != nil {
		t.Fatalf("XML 写坏了不该让 Load 失败：%v", err)
	}
	if !strings.Contains(e.Stats.Broken, "condition.xml") {
		t.Errorf("Stats.Broken 应记下读不了的那一份，得到 %q", e.Stats.Broken)
	}
	if e.Satisfied(v, "900001") || e.Satisfied(v, "900010") {
		t.Error("坏的那一份不读：XML 里的号应求不了")
	}
	if !e.Satisfied(recordView{view: view{"PowerLevel": "5"}}, "1") {
		t.Error("正表（INI）的条件应照常求值")
	}
}
