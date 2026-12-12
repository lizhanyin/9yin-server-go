package reputedata

// reputedata_test.go 声望等级表：缺省档 / 各声望自己的档 / 没写的等级沿用缺省档 /
// 数值上限；真表锚点看部署数据根的 repute_level.ini。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func writeTable(t *testing.T, body string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "share", "rule"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "share", "rule", "repute_level.ini"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestLevel(t *testing.T) {
	// 数值取自真表 [Level] 与 [repute_yihua]；[repute_damo] 只写四级，五级起沿用缺省档。
	table, err := Load(writeTable(t, ""+
		"[Level]\n1=0\n2=700\n3=5483\n4=32683\n5=128783\n6=389983\n"+
		"[Repute]\nr=repute_shaolin\nr=repute_jianghu\n//声望最大值\n"+
		"[repute_max_value]\nrepute_wanshou=400000\n"+
		"[repute_yihua]\n1=0\n2=2560\n3=10800\n4=27600\n5=55400\n6=389983\n"+
		"[repute_damo]\n1=0\n2=100\n3=200\n4=300\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		count int64
		want  int32
	}{
		{"repute_jianghu", 0, 1}, // 缺省档：0 → 1 级
		{"repute_jianghu", 699, 1},
		{"repute_jianghu", 700, 2}, // 再战江湖奖励的 700 → 2 级（官服抓包第三格）
		{"repute_jianghu", 5483, 3},
		{"repute_jianghu", 389982, 5},
		{"repute_jianghu", 389983, 6},
		{"repute_yihua", 2559, 1}, // 自己的档：2 级 2560 起
		{"repute_yihua", 2560, 2},
		{"repute_yihua", 55400, 5},
		{"repute_damo", 299, 3}, // 只写到四级
		{"repute_damo", 300, 4},
		{"repute_damo", 128783, 5}, // 五级起沿用缺省档的起始值
		{"repute_unknown", 32683, 4},
	} {
		if got := table.Level(tc.name, tc.count); got != tc.want {
			t.Errorf("Level(%s, %d) = %d, want %d", tc.name, tc.count, got, tc.want)
		}
	}
	if got := table.Level("repute_jianghu", 1<<40); got != 6 {
		t.Errorf("超过最高档按最高级 = %d, want 6", got)
	}
	for _, tc := range []struct {
		name  string
		level int
		want  int64
	}{
		{"repute_jianghu", 0, 0}, {"repute_jianghu", 3, 5483}, {"repute_jianghu", 99, 389983},
		{"repute_damo", 2, 100}, {"repute_damo", 5, 128783},
	} {
		if got := table.Threshold(tc.name, tc.level); got != tc.want {
			t.Errorf("Threshold(%s, %d) = %d, want %d", tc.name, tc.level, got, tc.want)
		}
	}
	if n, ok := table.Max("repute_wanshou"); !ok || n != 400000 {
		t.Errorf("Max(repute_wanshou) = %d %v, want 400000 true", n, ok)
	}
	if _, ok := table.Max("repute_jianghu"); ok {
		t.Error("没配上限的应 ok=false")
	}
	if got := strings.Join(table.Reputes(), ","); got != "repute_damo,repute_yihua" {
		t.Errorf("Reputes() = %q", got)
	}
	var nilTable *Table
	if nilTable.Level("repute_jianghu", 99999) != 1 {
		t.Error("nil 表按 1 级")
	}
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("表缺席应报错")
	}
	if _, err := Load(writeTable(t, "[Level]\nx=1\n")); err == nil {
		t.Error("没有 [Level] 档应报错")
	}
}

// TestLevelRealData 真表锚点：缺省档 16 级（700 → 2 级、5483 → 3 级、200000000 →
// 16 级），移花（repute_yihua）自己的 2 级从 2560 起，万兽声望上限 400000。
func TestLevelRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "rule", "repute_level.ini")); err != nil {
		t.Skipf("数据根没有 share/rule/repute_level.ini（%v）", err)
	}
	table, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for name, count := range map[string]int64{"repute_jianghu": 700, "repute_shaolin": 700, "repute_wudang": 700} {
		if got := table.Level(name, count); got != 2 {
			t.Errorf("Level(%s, 700) = %d, want 2", name, got)
		}
	}
	if got := table.Level("repute_jianghu", 5483); got != 3 {
		t.Errorf("Level(repute_jianghu, 5483) = %d, want 3", got)
	}
	if got := table.Level("repute_jianghu", 200000000); got != 16 || table.MaxLevels() != 16 {
		t.Errorf("Level(repute_jianghu, 200000000) = %d（级数 %d）, want 16 / 16", got, table.MaxLevels())
	}
	if got := table.Level("repute_yihua", 2560); got != 2 {
		t.Errorf("Level(repute_yihua, 2560) = %d, want 2", got)
	}
	if got := table.Level("repute_yihua", 700); got != 1 {
		t.Errorf("Level(repute_yihua, 700) = %d, want 1（自己的档 2 级从 2560 起）", got)
	}
	if n, ok := table.Max("repute_wanshou"); !ok || n != 400000 {
		t.Errorf("Max(repute_wanshou) = %d %v, want 400000 true", n, ok)
	}
	if len(table.Reputes()) != 26 { // 八个门派与 repute_jianghu / repute_chaoting 走缺省档
		t.Errorf("有自己的档的声望 %d 个: %v", len(table.Reputes()), table.Reputes())
	}
}
