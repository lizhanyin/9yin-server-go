package taskdata

// gate_test.go 接取门槛列的解析：AcceptLimit / AcceptReputationLimit / NeedVip
// 与链式前序（行形态取自真表：「拜入师门」41 →「门派内功」1151、「驱除滋扰」
// 82050、引导链 1340 → 1347）；生命周期列（提交条件、脚本、重复、时限、放弃、
// 菜单位）见 TestBuildCatalogLifecycleColumns 与真表锚点 TestLifecycleColumnsRealData。

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// TestBuildCatalogLifecycleColumns 生命周期列的解析（行取自真表）。
func TestBuildCatalogLifecycleColumns(t *testing.T) {
	catalog, err := buildCatalog("", []map[string]string{
		// 日常：接起 1 天一轮、每日 1 次、时限清法「到 24 点整清」、不能放弃。
		{"ID": "75760", "Title": "援助村庄·主", "RepeatType": "1", "RepeatPeriod": "1", "CountDayLimit": "1",
			"TimeLimitLength": "1", "TimeLimitClear": "1", "ClearDayHour": "24", "CanGiveup": "0"},
		// 小时轮：接起 6 小时一轮。
		{"ID": "75784", "Title": "抵御倭寇·奇袭", "RepeatType": "2", "RepeatPeriod": "6", "CountDayLimit": "1", "CanGiveup": "1"},
		// 周期是小数（0.25 天＝6 小时）。
		{"ID": "79511", "Title": "绯樱符契", "RepeatType": "2", "RepeatPeriod": "0.25", "CanGiveup": "0"},
		// 周常：RepeatType=3、两列提交条件、能放弃。
		{"ID": "77845", "Title": "悬星城周常", "RepeatType": "3", "RepeatPeriod": "1", "CountDayLimit": "1", "TimeLimitLength": "1",
			"TimeLimitClear": "1", "ClearDayHour": "24", "CanGiveup": "1", "SubmitLimitNew": "201450"},
		{"ID": "80520", "Title": "华服五选一", "SubmitLimit": "201449;17545", "SubmitLimitNew": "17545", "CanGiveup": "1"},
		{"ID": "18851", "Title": "少林八宝酥", "Plot": "44", "NotShowMenu": "1", "SubmitLimit": "2525", "RepeatType": "2", "RepeatPeriod": "1", "CanGiveup": "1"},
		{"ID": "195", "Title": "行酒令", "TaskScript": "task\\active\\task195.lua", "CanGiveup": "1"},
		{"ID": "2051", "Title": "兵行险招", "SceneID": "28", "TaskScript": "task\\clone002\\task2051.lua", "ShareType": "3", "CanGiveup": "0"},
		{"ID": "75702", "Title": "谆谆教诲", "EnterSchool": "1", "CanGiveup": "0"},
		{"ID": "75771", "Title": "送信·支", "TaskItemList": "75771", "CanGiveup": "1"},
		{"ID": "10351", "Title": "血海魔刀", "CanGiveup": "4"},
		{"ID": "99001", "Title": "没写放弃列"},
		// 周期 0：有每日上限的可重复（真表「解救人质」每日 20 次）；没有上限的按一次性。
		{"ID": "300", "Title": "解救人质", "RepeatType": "2", "CountDayLimit": "20"},
		{"ID": "1206", "Title": "讨人喜欢", "RepeatType": "1"},
		// 进度声望门槛（ReputationLimit）与挑战时限（TiaozhanTime）。
		{"ID": "40049", "Title": "听从吩咐", "AcceptReputationLimit": "repute_jianghu|60418383;repute_wudang|553",
			"ReputationLimit": "repute_jianghu|1783"},
		{"ID": "34010", "Title": "施以援手", "TiaozhanTime": "900"},
	}, nil, nil, stepTables{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id         int
		submit     []string
		script     string
		repeat     int
		period     float64
		day        int
		limit      int
		clearAt    int // TimeLimitClear／ClearDayHour 都写了才是 0 以外的小时数
		giveup     bool
		plot       int
		notShow    int
		share      int
		scene      int
		enter      bool
		itemIDs    []int
		repeatable bool
	}{
		{id: 75760, repeat: 1, period: 1, day: 1, limit: 1, clearAt: 24, repeatable: true},
		{id: 75784, repeat: 2, period: 6, day: 1, giveup: true, repeatable: true},
		{id: 79511, repeat: 2, period: 0.25, repeatable: true},
		{id: 77845, repeat: 3, period: 1, day: 1, limit: 1, clearAt: 24, giveup: true, submit: []string{"201450"}, repeatable: true},
		{id: 80520, submit: []string{"201449", "17545"}, giveup: true},
		{id: 18851, submit: []string{"2525"}, plot: 44, notShow: 1, repeat: 2, period: 1, giveup: true, repeatable: true},
		{id: 195, script: "task\\active\\task195.lua", giveup: true},
		{id: 2051, script: "task\\clone002\\task2051.lua", share: 3, scene: 28},
		{id: 75702, enter: true},
		{id: 75771, itemIDs: []int{75771}, giveup: true},
		{id: 10351, giveup: true},
		{id: 99001},
		{id: 300, repeat: 2, day: 20, repeatable: true},
		{id: 1206, repeat: 1},
	} {
		got, ok := catalog.TaskByID(tc.id)
		if !ok || !reflect.DeepEqual(got.SubmitLimits, tc.submit) || got.Script != tc.script || got.RepeatType != tc.repeat ||
			got.RepeatPeriod != tc.period || got.DayLimit != tc.day || got.TimeLimit != tc.limit || got.ClearDayHour != tc.clearAt ||
			got.CanGiveup != tc.giveup || got.Plot != tc.plot || got.NotShowMenu != tc.notShow || got.ShareType != tc.share ||
			got.SceneID != tc.scene || got.EnterSchool != tc.enter || !reflect.DeepEqual(got.TaskItemIDs, tc.itemIDs) ||
			got.Repeatable() != tc.repeatable {
			t.Fatalf("任务 %d = submit %v script %q repeat %d/%v day %d limit %d clear %d giveup %t plot %d notShow %d share %d scene %d enter %t items %v repeatable %t\nwant submit %v script %q repeat %d/%v day %d limit %d clear %d giveup %t plot %d notShow %d share %d scene %d enter %t items %v repeatable %t",
				tc.id, got.SubmitLimits, got.Script, got.RepeatType, got.RepeatPeriod, got.DayLimit, got.TimeLimit, got.ClearDayHour,
				got.CanGiveup, got.Plot, got.NotShowMenu, got.ShareType, got.SceneID, got.EnterSchool, got.TaskItemIDs, got.Repeatable(),
				tc.submit, tc.script, tc.repeat, tc.period, tc.day, tc.limit, tc.clearAt, tc.giveup, tc.plot, tc.notShow, tc.share, tc.scene,
				tc.enter, tc.itemIDs, tc.repeatable)
		}
	}
	if task, _ := catalog.TaskByID(75760); task.HidesAcceptMenu() || task.HidesSubmitMenu() || task.TimeLimitClear != 1 {
		t.Fatalf("75760 的菜单位 / 时限清法不对：%+v", task)
	}
	if task, _ := catalog.TaskByID(18851); !task.HidesAcceptMenu() || task.HidesSubmitMenu() {
		t.Fatalf("18851 NotShowMenu=1 应只藏接任务菜单：%+v", task)
	}
	if task, _ := catalog.TaskByID(99001); task.CanGiveup || task.Repeatable() {
		t.Fatalf("没写放弃列的按不能放弃、不重复：%+v", task)
	}
	// 已接行第 22 列的条目：进度声望门槛优先，没写的声望回落接取门槛；挑战时限按秒装载。
	task, _ := catalog.TaskByID(40049)
	wantShow := []ReputeLimit{{Name: "repute_jianghu", Count: 1783}, {Name: "repute_wudang", Count: 553}}
	if !reflect.DeepEqual(task.ShowReputes(), wantShow) || len(task.ProgressReputes) != 1 || len(task.ReputeLimits) != 2 {
		t.Fatalf("40049 的声望条 = %v（进度 %v 接取 %v）\nwant %v", task.ShowReputes(), task.ProgressReputes, task.ReputeLimits, wantShow)
	}
	if task, _ = catalog.TaskByID(18851); task.ShowReputes() != nil || task.Tiaozhan != 0 {
		t.Fatalf("没写声望列的应给空、挑战时限 0：%+v", task)
	}
	if task, _ = catalog.TaskByID(34010); task.Tiaozhan != 900 {
		t.Fatalf("34010 TiaozhanTime=900 秒：%+v", task)
	}
	// 提交条件号也在求值器要建树的范围里。
	ids := catalog.AcceptLimitIDs()
	if len(ids) != 4 || ids[0] != "17545" || ids[1] != "201449" || ids[2] != "201450" || ids[3] != "2525" {
		t.Fatalf("AcceptLimitIDs = %v", ids)
	}
}

// TestLifecycleColumnsRealData 真表锚点：日常「援助村庄·主」75760、小时轮「抵御倭寇·
// 奇袭」75784、周常「悬星城周常」77845（RepeatType=3）、引导链首「武林高手」1340 不能
// 放弃、「拔刀相助」81264 能放弃、「行酒令」195 的专属脚本。数据根没有这些行就跳过。
func TestLifecycleColumnsRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "task")); err != nil {
		t.Skipf("数据根没有 share/task（%v）", err)
	}
	catalog, err := LoadQuest(root)
	if err != nil {
		t.Skipf("任务目录缺席：%v", err)
	}
	if task, ok := catalog.TaskByID(1340); !ok || task.CanGiveup {
		t.Fatalf("1340「武林高手」应不能放弃：%+v", task)
	}
	if task, ok := catalog.TaskByID(81264); ok && (!task.CanGiveup || !task.Repeatable()) {
		t.Errorf("81264「拔刀相助」应能放弃、可重复：%+v", task)
	}
	// 周期 0：有每日上限的可重复，没有的按一次性。
	if task, ok := catalog.TaskByID(300); ok && (!task.Repeatable() || task.RepeatPeriod != 0 || task.DayLimit != 20) {
		t.Errorf("300「解救人质」周期 0、每日 20 次应可重复：%+v", task)
	}
	if task, ok := catalog.TaskByID(1206); ok && task.Repeatable() {
		t.Errorf("1206「讨人喜欢」周期 0 又没有每日上限，应按一次性：%+v", task)
	}
	if task, ok := catalog.TaskByID(75760); ok && (task.RepeatType != 1 || task.RepeatPeriod != 1 || task.DayLimit != 1 ||
		task.TimeLimit != 1 || task.TimeLimitClear != 1 || task.ClearDayHour != 24 || task.CanGiveup) {
		t.Errorf("75760「援助村庄·主」生命周期列：%+v", task)
	}
	if task, ok := catalog.TaskByID(75784); ok && (task.RepeatType != 2 || task.RepeatPeriod != 6) {
		t.Errorf("75784「抵御倭寇·奇袭」：%+v", task)
	}
	if task, ok := catalog.TaskByID(77845); ok && (task.RepeatType != 3 || len(task.SubmitLimits) != 1 || task.SubmitLimits[0] != "201450") {
		t.Errorf("77845「悬星城周常」：%+v", task)
	}
	if task, ok := catalog.TaskByID(195); ok && task.Script != "task\\active\\task195.lua" {
		t.Errorf("195「行酒令」脚本 = %q", task.Script)
	}
	if catalog.PlotCount() == 0 {
		t.Error("share 源应装到剧情表 plot.ini")
	}
}

func TestParseTextList(t *testing.T) {
	for value, want := range map[string][]string{
		"659;738;1410":   {"659", "738", "1410"},
		" 15539 ; 25665": {"15539", "25665"},
		"1,2":            {"1", "2"},
		";":              nil,
		"":               nil,
	} {
		if got := parseTextList(value); !reflect.DeepEqual(got, want) {
			t.Errorf("parseTextList(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestParseReputeLimits(t *testing.T) {
	got := parseReputeLimits("repute_jianghu|60418383; repute_x|0 ;bad|abc;noname;7")
	want := []ReputeLimit{{Name: "repute_jianghu", Count: 60418383}, {Name: "repute_x", Count: 0}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseReputeLimits = %+v, want %+v", got, want)
	}
	if got := parseReputeLimits(""); got != nil {
		t.Fatalf("空列 = %+v, want nil", got)
	}
}

func TestBuildCatalogGateColumns(t *testing.T) {
	catalog, err := buildCatalog("", []map[string]string{
		{"ID": "41", "TitleId": "title_41", "Title": "拜入师门", "PreTaskLimit": "51", "AutoAcceptID": "1151",
			"AcceptLimit": "659;738;1410;20033", "AcceptReputationLimit": "repute_jianghu|383;repute_x|0"},
		{"ID": "1151", "TitleId": "title_1151", "Title": "门派内功"},
		{"ID": "45538", "TitleId": "title_45538", "Title": "拜入师门", "AutoAcceptID": "1151"},
		{"ID": "82050", "TitleId": "title_82050", "Title": "驱除滋扰", "AcceptLimit": "15539;25665", "NeedVip": "1"},
		{"ID": "1340", "TitleId": "title_1340", "Title": "武林高手", "AutoAcceptID": "1347"},
		{"ID": "1347", "TitleId": "title_1347", "Title": "武学之道", "PreTaskLimit": "1340"},
	}, nil, nil, stepTables{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id      int
		pre     []int
		accept  []string
		reputes []ReputeLimit
		from    []int
		vip     bool
		root    bool
		driven  bool
		gated   bool
	}{
		{id: 41, pre: []int{51}, accept: []string{"659", "738", "1410", "20033"},
			reputes: []ReputeLimit{{Name: "repute_jianghu", Count: 383}, {Name: "repute_x", Count: 0}}, gated: true},
		{id: 1151, driven: true, from: []int{41, 45538}, gated: true},
		{id: 82050, accept: []string{"15539", "25665"}, vip: true, root: true, gated: true},
		{id: 1340, root: true},
		{id: 1347, pre: []int{1340}, driven: true, from: []int{1340}, gated: true},
	} {
		got, ok := catalog.TaskByID(tc.id)
		if !ok || !reflect.DeepEqual(got.PreTasks, tc.pre) || !reflect.DeepEqual(got.AcceptLimits, tc.accept) ||
			!reflect.DeepEqual(got.ReputeLimits, tc.reputes) || !reflect.DeepEqual(got.ChainFrom, tc.from) ||
			got.NeedVip != tc.vip || got.ChainRoot != tc.root || got.ChainDriven != tc.driven || got.Gated() != tc.gated {
			t.Fatalf("task %d = pre %v accept %v repute %+v chainFrom %v vip %v root %v driven %v gated %v, want pre %v accept %v repute %+v from %v vip %v root %v driven %v gated %v",
				tc.id, got.PreTasks, got.AcceptLimits, got.ReputeLimits, got.ChainFrom, got.NeedVip, got.ChainRoot, got.ChainDriven, got.Gated(),
				tc.pre, tc.accept, tc.reputes, tc.from, tc.vip, tc.root, tc.driven, tc.gated)
		}
	}
	// 1151 是 41 / 45538 两条路线的共同链式目标；41 自己写前置 51——两者都不算
	// 链根。没写前置也不是链式目标的 1340、45538、82050 是链根。
	if roots := catalog.ChainRootsFor(false); len(roots) != 3 || roots[0].ID != 1340 || roots[1].ID != 45538 || roots[2].ID != 82050 {
		t.Fatalf("链根 = %+v, want [1340 45538 82050]", roots)
	}
	if ids := catalog.AcceptLimitIDs(); !reflect.DeepEqual(ids, []string{"1410", "15539", "20033", "25665", "659", "738"}) {
		t.Fatalf("AcceptLimitIDs = %v", ids)
	}
	var none *Catalog
	if ids := none.AcceptLimitIDs(); ids != nil {
		t.Fatalf("nil 目录的 AcceptLimitIDs = %v, want nil", ids)
	}
}
