package fssoloworld

// taskgate_test.go 任务前置闸（taskgate.go）：夹具目录 + 夹具规则树逐道闸验证
// 接取行 / 头顶标记 / 首谈即接 / 统一接取入口的口径；规则表缺席按不可接；
// 真档锚点看官服引导链、车夫链与「续篇」任务。

import (
	"os"
	"path/filepath"

	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// installGateCatalog 测试用：夹具目录换进进程级缓存（用例结束还原）。
func installGateCatalog(t *testing.T, tasks map[int]taskdata.Task, bindings []taskdata.Binding) *taskdata.Catalog {
	t.Helper()
	catalog := taskdata.NewCatalog(tasks, bindings)
	npcTaskMu.Lock()
	savedCat, savedRoot := npcTaskCatalog, npcTaskRootTried
	npcTaskCatalog, npcTaskRootTried = catalog, npcfeed.ResolveRoot()
	npcTaskMu.Unlock()
	dropGateEvaluator()
	t.Cleanup(func() {
		npcTaskMu.Lock()
		npcTaskCatalog, npcTaskRootTried = savedCat, savedRoot
		npcTaskMu.Unlock()
		dropGateEvaluator()
	})
	return catalog
}

// dropGateEvaluator 测试用：丢掉按目录指针缓存的接取条件求值器（连带条件号索引
// 与门派离开指引链的链尾索引）。夹具目录用完即丢，地址可能被下一个用例的新目录
// 原样复用——不丢的话会拿到按别的规则树建的那个。
func dropGateEvaluator() {
	taskGateMu.Lock()
	taskGateCat, taskGateEval = nil, nil
	taskGateMu.Unlock()
	dropCondIndex()
	dropSchoolTails()
}

// TestNpcTaskRootOf 取值面的数据根跟任务目录走（npcTaskRootOf）：手里是缓存里那份
// 目录就不探盘——标记刷新逐任务求值，函数门每求值一次探一遍数据根是标记刷新的大头；
// 设了 NINEYIN_DATA_ROOT 且与缓存那份不符、或手里是别的目录 / 没有目录，照常现解析。
func TestNpcTaskRootOf(t *testing.T) {
	catalog := taskdata.NewCatalog(nil, nil)
	npcTaskMu.Lock()
	savedCat, savedRoot := npcTaskCatalog, npcTaskRootTried
	npcTaskCatalog, npcTaskRootTried = catalog, "sentinel-root"
	npcTaskMu.Unlock()
	t.Cleanup(func() {
		npcTaskMu.Lock()
		npcTaskCatalog, npcTaskRootTried = savedCat, savedRoot
		npcTaskMu.Unlock()
	})

	t.Setenv("NINEYIN_DATA_ROOT", "") // 没设：走目录探测的部署
	if got := npcTaskRootOf(catalog); got != "sentinel-root" {
		t.Fatalf("缓存里那份目录：应直接给缓存记的数据根，得到 %q", got)
	}
	other := taskdata.NewCatalog(nil, nil)
	for name, got := range map[string]string{
		"别的目录": npcTaskRootOf(other),
		"没有目录": npcTaskRootOf(nil),
		"缓存记的是空根": func() string {
			npcTaskMu.Lock()
			npcTaskRootTried = ""
			npcTaskMu.Unlock()
			defer func() {
				npcTaskMu.Lock()
				npcTaskRootTried = "sentinel-root"
				npcTaskMu.Unlock()
			}()
			return npcTaskRootOf(catalog)
		}(),
	} {
		if got == "sentinel-root" || got != npcfeed.ResolveRoot() {
			t.Fatalf("%s：应现解析（%q），得到 %q", name, npcfeed.ResolveRoot(), got)
		}
	}

	t.Setenv("NINEYIN_DATA_ROOT", "env-root") // 设了且与缓存那份不符：以它为准
	if got := npcTaskRootOf(catalog); got != "env-root" {
		t.Fatalf("设了 NINEYIN_DATA_ROOT：应以它为准，得到 %q", got)
	}
}

// installGateRules 测试用：接取条件的规则表换到 root（用例结束还原）。
func installGateRules(t *testing.T, root string, conditions, formulas string) {
	t.Helper()
	if conditions != "" || formulas != "" {
		if err := os.MkdirAll(filepath.Join(root, "share", "rule"), 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{"condition.ini": conditions, "condition_formula.ini": formulas} {
			if err := os.WriteFile(filepath.Join(root, "share", "rule", name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	rules := taskGateRules
	taskGateRules = func() string { return root }
	t.Cleanup(func() { taskGateRules = rules })
}

// gateFixtureTasks 前置闸夹具：一条任务一道闸，都绑在 NpcGateA 上。
func gateFixtureTasks() (map[int]taskdata.Task, []taskdata.Binding) {
	tasks := map[int]taskdata.Task{
		9301: {ID: 9301, Title: "无门槛", AcceptMenuKey: "CanAcceptMenu_9301"},
		9302: {ID: 9302, Title: "前置任务", AcceptMenuKey: "CanAcceptMenu_9302", PreTasks: []int{9301, 9399}},
		9303: {ID: 9303, Title: "实力分档", AcceptMenuKey: "CanAcceptMenu_9303", AcceptLimits: []string{"100"}},
		9304: {ID: 9304, Title: "声望条件", AcceptMenuKey: "CanAcceptMenu_9304", AcceptLimits: []string{"101"}},
		9305: {ID: 9305, Title: "公式", AcceptMenuKey: "CanAcceptMenu_9305", AcceptLimits: []string{"200"}},
		9306: {ID: 9306, Title: "判不了", AcceptMenuKey: "CanAcceptMenu_9306", AcceptLimits: []string{"102"}},
		9307: {ID: 9307, Title: "声望列", AcceptMenuKey: "CanAcceptMenu_9307", ReputeLimits: []taskdata.ReputeLimit{{Name: "repute_jianghu", Count: 50}}},
		9308: {ID: 9308, Title: "名俊", AcceptMenuKey: "CanAcceptMenu_9308", NeedVip: true},
		9309: {ID: 9309, Title: "链式目标", ChainDriven: true, ChainFrom: []int{9301}},
		9310: {ID: 9310, Title: "链根", ChainRoot: true},
		9311: {ID: 9311, Title: "无文案非链"},
		9312: {ID: 9312, Title: "续篇", AcceptMenuKey: "CanAcceptMenu_9312", ChainDriven: true, ChainFrom: []int{9301}},
	}
	var bindings []taskdata.Binding
	for id := range tasks {
		bindings = append(bindings, taskdata.Binding{TaskID: id, NPCConfigID: "NpcGateA"})
	}
	return tasks, bindings
}

const (
	gateFixtureConditions = "[100]\nType=1\nName=PowerLevel\nPara1=<>\nmin=11\n" +
		"[101]\nType=5\nName=Repute_Record\nPara1=1\nPara2=repute_jianghu\nmin=700\n" +
		"[102]\nType=19\nName=Func\nPara1=22\nPara2=2\n"
	gateFixtureFormulas = "[200]\nFormula=101|100\n"
)

func TestTaskGateFixture(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	t.Setenv("NINEYIN_LIVEPOINT_VIP", "false")
	installGateRules(t, t.TempDir(), gateFixtureConditions, gateFixtureFormulas)
	tasks, bindings := gateFixtureTasks()
	catalog := installGateCatalog(t, tasks, bindings)
	pl := newTaskTestPlayer(t, 51)
	blankTasks(pl)
	task := func(id int) taskdata.Task { return catalogTask(catalog, id) }
	acceptable := func(id int) bool { return s.npcTaskAcceptable(pl, catalog, task(id)) }
	// 主窗接取行号（升序）。
	lineIDs := func() []int {
		var ids []int
		for _, line := range s.npcTaskLines(catalog, pl, "NpcGateA", 8) {
			ids = append(ids, line.TaskID)
		}
		return ids
	}
	chainStarts := func() []int {
		var added []int
		s.npcTaskLocked(pl, func() { added = s.autoAcceptChainStarts(catalog, pl, "NpcGateA") })
		return added
	}

	// 新号：只出无门槛那一条；可接标记在（无门槛行 + 链根）。
	if got := lineIDs(); !slices.Equal(got, []int{9301}) {
		t.Fatalf("新号接取行 = %v, want [9301]", got)
	}
	if got := s.npcTaskMarkOf(catalog, pl, "NpcGateA"); got != npcTaskMarkAccept {
		t.Fatalf("新号可接标记 = %d, want %d", got, npcTaskMarkAccept)
	}
	for id, want := range map[int]string{
		9302: "前置任务 [9301 9399] 未完成",
		9303: "接取条件 100 不满足或本服判不了",
		9304: "接取条件 101 不满足或本服判不了",
		9306: "接取条件 102 不满足或本服判不了",
		9307: "声望 repute_jianghu 0/50",
		9308: "需要江湖名俊",
		9309: "前置任务 [9301] 未完成", // 链式前序是隐式前置
		9312: "前置任务 [9301] 未完成",
	} {
		if got := s.npcTaskGate(pl, catalog, task(id)); got != want {
			t.Errorf("新号任务 %d 不可接原因 = %q, want %q", id, got, want)
		}
	}
	for _, id := range []int{9301, 9310} {
		if got := s.npcTaskGate(pl, catalog, task(id)); got != "" {
			t.Errorf("新号任务 %d 应可接，原因 = %q", id, got)
		}
	}
	// 首谈即接只接链根：链式目标 9309 的前序 9301 还没交。统一接取入口（脚本 /
	// 触发器走的 acceptNPCTask）同样被拦。
	if got := chainStarts(); !slices.Equal(got, []int{9310}) {
		t.Fatalf("新号首谈即接 = %v, want [9310]", got)
	}
	for _, id := range []int{9302, 9303, 9306, 9309} {
		if s.acceptNPCTask(pl, id, "lua") {
			t.Errorf("新号经接取入口接 %d 应被拦", id)
		}
	}
	if pl.roleState.TaskTrackOf(9302) != nil || pl.taskAcceptedContains(9306) {
		t.Fatalf("被拦的接取不该留进度行 / 已接行: %+v", pl.roleState.TaskTracks)
	}

	// 条件逐项补齐：实力 11 过条件 100（公式 200 跟着成立）；江湖声望 700 过条件
	// 101；名俊在期；9301 已交（前置任务、链式前序都认）。
	pl.roleState.JingMaiState.PowerLevel = 11
	pl.roleState.Reputes = []rolestate.Repute{{Name: "repute_jianghu", Count: 699}}
	if acceptable(9304) || !acceptable(9305) {
		t.Fatal("声望 699：条件 101 不过、公式 200（101|100）靠实力成立")
	}
	if !acceptable(9307) {
		t.Fatal("声望列门槛 50：699 应过")
	}
	pl.roleState.Reputes[0].Count = 700
	pl.roleState.VipAddDays(rolestate.VipTypeNormal, 1, combatNow().Unix())
	pl.roleState.TaskCompleted = []uint32{9301}
	for _, id := range []int{9302, 9303, 9304, 9305, 9307, 9308, 9309, 9312} {
		if !acceptable(id) {
			t.Errorf("条件齐了任务 %d 应可接，原因 = %q", id, s.npcTaskGate(pl, catalog, task(id)))
		}
	}
	// 判不了的条件（场景函数门）无论怎么补都不可接；无接取文案又不是链上任务
	// 的 9311 什么都不出。
	if acceptable(9306) || s.npcTaskOfferable(pl, catalog, task(9311)) {
		t.Fatal("判不了的条件应恒不可接；无文案非链任务不放出")
	}
	// 9301 已交不出行；续篇 9312 随前序已交放出；首谈接下的链根 9310 没有步骤
	// 数据，在已接表里出的是提交行。
	if got := lineIDs(); !slices.Equal(got, []int{9302, 9303, 9304, 9305, 9307, 9308, 9310, 9312}) {
		t.Fatalf("条件齐了任务行 = %v", got)
	}
	// 首谈即接：链根已接过，这次只接上前序已交的链式目标。
	if got := chainStarts(); !slices.Equal(got, []int{9309}) {
		t.Fatalf("前序已交首谈即接 = %v, want [9309]", got)
	}
	if !pl.taskAcceptedContains(9310) || !pl.taskAcceptedContains(9309) {
		t.Fatalf("首谈即接后已接表 = %+v", pl.roleState.TaskAccepted)
	}
	if got := s.npcTaskMarkOf(catalog, pl, "NpcGateA"); got != npcTaskMarkAccept {
		t.Fatalf("条件齐了可接标记 = %d, want %d（仍有接取行）", got, npcTaskMarkAccept)
	}
	// 全部接完 / 交掉后标记落零。
	for _, id := range []uint32{9302, 9303, 9304, 9305, 9307, 9308, 9312} {
		pl.roleState.TaskCompleted = append(pl.roleState.TaskCompleted, id)
	}
	if got := s.npcTaskMarkOf(catalog, pl, "NpcGateA"); got != 0 {
		t.Fatalf("都交过之后标记 = %d, want 0", got)
	}
}

// 规则表缺席：求值器建不起来，带接取条件的任务一律不可接；不带条件的照常。
func TestTaskGateRulesMissing(t *testing.T) {
	s := newNpcTestServer(t)
	installGateRules(t, t.TempDir(), "", "")
	tasks, bindings := gateFixtureTasks()
	catalog := installGateCatalog(t, tasks, bindings)
	pl := newTaskTestPlayer(t, 52)
	blankTasks(pl)
	pl.roleState.JingMaiState.PowerLevel = 11
	if s.npcTaskAcceptable(pl, catalog, catalogTask(catalog, 9303)) || s.npcTaskAcceptable(pl, catalog, catalogTask(catalog, 9304)) {
		t.Fatal("规则表缺席：带接取条件的任务应不可接")
	}
	if !s.npcTaskAcceptable(pl, catalog, catalogTask(catalog, 9301)) {
		t.Fatal("不带接取条件的任务不受规则表影响")
	}
}

// TestTaskGateRealData 真档锚点：新号只接得到引导链根与车夫链根；链式目标
// （27509 ← 1648）与续篇（「武林大会（二）」←「武林大会」）前序没交不可接；
// 「拜入师门」41 前置齐了还有声望 / 条件拦着；新号能看到的接取行只剩全表
// 带接取文案任务的一小部分。
func TestTaskGateRealData(t *testing.T) {
	s := newNpcTestServer(t)
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		t.Skip("任务目录缺席")
	}
	pl := newTaskTestPlayer(t, 53)
	blankTasks(pl)
	acceptable := func(id int) bool {
		task, ok := catalog.TaskByID(id)
		return ok && s.npcTaskAcceptable(pl, catalog, task)
	}
	for _, id := range []int{1340, 1648} {
		if !acceptable(id) {
			t.Fatalf("新号应接得到链根 %d：%q", id, s.npcTaskGate(pl, catalog, catalogTask(catalog, id)))
		}
	}
	for _, id := range []int{1347, 27509, 41} {
		if acceptable(id) {
			t.Fatalf("新号不该接得到 %d（前置 / 链式前序未交）", id)
		}
	}
	if _, ok := catalog.TaskByID(70021); ok {
		if acceptable(70021) {
			t.Fatal("「武林大会（二）」前序没交不该可接")
		}
		pl.roleState.TaskCompleted = append(pl.roleState.TaskCompleted, 70020)
		if !acceptable(70021) {
			t.Fatalf("「武林大会」交后「武林大会（二）」应可接：%q", s.npcTaskGate(pl, catalog, catalogTask(catalog, 70021)))
		}
	}
	// 「拜入师门」41：前置 51 交了，还剩声望与接取条件（江湖声望 ≥ 383 等）。
	pl.roleState.TaskCompleted = append(pl.roleState.TaskCompleted, 51)
	if why := s.npcTaskGate(pl, catalog, catalogTask(catalog, 41)); why == "" || strings.HasPrefix(why, "前置任务") {
		t.Fatalf("前置 51 交后 41 仍该被声望 / 接取条件拦着，原因 = %q", why)
	}
	// 量化：新号可接、带接取文案的任务只占全表带接取文案任务的一小部分
	// （不判的话真表是六千多条、两千多个 NPC）。
	var total, open int
	catalog.EachTask(func(task taskdata.Task) bool {
		if task.AcceptMenuKey != "" {
			total++
			if s.npcTaskAcceptable(pl, catalog, task) {
				open++
			}
		}
		return true
	})
	t.Logf("带接取文案任务 %d 条，前置齐了一小步的号可接 %d 条", total, open)
	if total == 0 || open*4 >= total {
		t.Fatalf("可接的接取行 %d / %d，应不到四分之一", open, total)
	}
}

// TestTaskGateStaticCoverage 真表量化：带接取文案的任务里，接取条件在本服静态就
// 满足不了的有多少条——不看玩家，条件树里有求不了的叶子就谁都满足不了，任务永远
// 出不来；按卡住的条件归类。另数两类「求得了、但有前置系统」的：要门派身份的
// （School / Force / NewSchool… 条件——门派建模前是死的，建模后入了门才出）、等活动
// 开关的（函数门 Func 27，开关不开不出）。每接一类读法重跑，和文档里的基线比。
//
// 基线（2026-12-11，部署数据根）：接取闸落地时死 2766 + 门派 1952；统一取值面接上
// 各类读法后死 440（剩下的几乎全是业报 NpcKarmaRec，本服没有这个系统）。
func TestTaskGateStaticCoverage(t *testing.T) {
	s := newNpcTestServer(t)
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		t.Skip("任务目录缺席")
	}
	evaluator := s.taskGateEvaluator(catalog)
	if evaluator == nil {
		t.Skip("接取条件求值器缺席")
	}
	// 活动开关全关着量（缺省口径），量完还原。
	saved := openActivitySwitches()
	setActivitySwitches(nil)
	t.Cleanup(func() { setActivitySwitches(saved) })
	schoolProps := map[string]bool{"School": true, "Force": true, "NewSchool": true, "LastSchool": true, "LeaveSchoolType": true}
	var total, dead, school, switched int
	byKey := map[string]int{}
	catalog.EachTask(func(task taskdata.Task) bool {
		if task.AcceptMenuKey == "" {
			return true
		}
		total++
		var blockers []string
		for _, id := range task.AcceptLimits {
			if sat, list := evaluator.Static(id); !sat {
				blockers = append(blockers, list...)
			}
		}
		if len(blockers) > 0 {
			dead++
			seen := map[string]bool{}
			for _, id := range blockers {
				if key := evaluator.Key(id); !seen[key] {
					seen[key] = true
					byKey[key]++
				}
			}
			return true
		}
		for _, id := range task.AcceptLimits {
			for _, name := range evaluator.Props(id) {
				if schoolProps[name] {
					school++
					return true
				}
			}
			for _, leaf := range evaluator.Leaves(id) {
				if l, ok := evaluator.Leaf(leaf); ok && l.Type == "19" && l.Para[0] == "27" {
					switched++
					return true
				}
			}
		}
		return true
	})
	keys := make([]string, 0, len(byKey))
	for key := range byKey {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if byKey[keys[i]] != byKey[keys[j]] {
			return byKey[keys[i]] > byKey[keys[j]]
		}
		return keys[i] < keys[j]
	})
	t.Logf("带接取文案任务 %d 条：静态满足不了 %d 条，要门派身份 %d 条，等活动开关 %d 条，其余 %d 条",
		total, dead, school, switched, total-dead-school-switched)
	for _, key := range keys {
		t.Logf("  %4d  %s", byKey[key], key)
	}
	if total == 0 || dead == 0 {
		t.Fatalf("真表里应有静态满足不了的接取条件（%d / %d）", dead, total)
	}
	// 回归线：静态满足不了的不到两成（基线 2766 / 12758＝21.7%）；哪一类读法退回
	// 「求不了」这里会红。
	if dead*5 >= total {
		t.Fatalf("静态满足不了的接取条件 %d / %d 条，超过了回归线（两成）", dead, total)
	}
}
