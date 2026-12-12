package fssoloworld

// tasklife_test.go 提交闸、进度声望门槛、放弃、NotShowMenu（taskgate.go /
// tasklife.go / npctask.go）与条件变更刷新（condchanged.go）：夹具目录 + 夹具规则树。

import (
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// 提交 / 进度夹具规则：100 实力 ≥ 11；101 判不了的函数门；102 坐忘功 2 层（内功容器
// 元素属性——真表提交条件 739 的写法）；103 江湖声望 ≥ 700。
const lifeFixtureConditions = "[100]\nType=1\nName=PowerLevel\nPara1=<>\nmin=11\nDesc=desc_condition_100\n" +
	"[101]\nType=19\nName=Func\nPara1=229\nDesc=desc_condition_101\n" +
	"[102]\nType=3\nName=NeiGongContainer\nPara1=ng_jh_001\nPara2=Level\nmin=2\nDesc=desc_condition_102\n" +
	"[103]\nType=5\nName=Repute_Record\nPara1=1\nPara2=repute_jianghu\nmin=700\nDesc=desc_condition_103\n"

func lifeStep() taskdata.Step {
	return taskdata.Step{Subtype: taskdata.StepInteract, Index: 1, Order: 1, MaxNum: 1,
		Key: "NpcLife", Scene: "DialogID_1", TrackInfo: "interactinfo_1"}
}

// lifeTask 一条的交互步任务，绑在 NpcLife 上，其余列由调用方补。
func lifeTask(id int, mutate func(*taskdata.Task)) taskdata.Task {
	task := taskdata.Task{ID: id, Title: "夹具任务", AcceptMenuKey: "CanAcceptMenu_" + strconv.Itoa(id),
		AcceptNpc: "NpcLife", SubmitNpc: "NpcLife", Steps: []taskdata.Step{lifeStep()}}
	if mutate != nil {
		mutate(&task)
	}
	return task
}

func lifeBindings(tasks map[int]taskdata.Task) []taskdata.Binding {
	var bindings []taskdata.Binding
	for id := range tasks {
		bindings = append(bindings, taskdata.Binding{TaskID: id, NPCConfigID: "NpcLife"})
	}
	return bindings
}

// TestTaskSubmitGate 提交闸：判得了且不满足才拦（显式提交回一句条件说明；自动提交停在
// 目标已满，条件齐了由变更刷新补交）；判不了的不拦；内功层数类的提交条件随内功走。
func TestTaskSubmitGate(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	installGateRules(t, t.TempDir(), lifeFixtureConditions, "")
	tasks := map[int]taskdata.Task{
		9401: lifeTask(9401, func(task *taskdata.Task) { task.SubmitLimits, task.CanGiveup = []string{"100"}, true }),
		9402: lifeTask(9402, func(task *taskdata.Task) { task.SubmitLimits, task.AutoSubmit = []string{"100"}, true }),
		9403: lifeTask(9403, func(task *taskdata.Task) { task.SubmitLimits, task.AutoSubmit = []string{"101"}, true }),
		9404: lifeTask(9404, func(task *taskdata.Task) { task.SubmitLimits, task.AutoSubmit = []string{"102"}, true }),
	}
	catalog := installGateCatalog(t, tasks, lifeBindings(tasks))
	pl := newTaskTestPlayer(t, 61)
	blankTasks(pl)
	frames := captureFrames(t)
	npc := entergen.Identity{ObjectID: 0x3500004D, OwnerID: 0x00000052}
	accepted := func(id int) {
		t.Helper()
		if !s.acceptNPCTask(pl, id, "test") {
			t.Fatalf("接取 %d 应成功", id)
		}
	}
	done := func(id int) {
		t.Helper()
		s.npcTaskLocked(pl, func() { s.npcTaskStepDone(pl, uint32(id), npcTaskStepTail{}) })
	}
	submit := func(id int) bool {
		return s.completeNPCTask(pl, id, npcTaskCompleteTail{npc: npc, closeTalk: true})
	}

	// 显式提交：实力 5 时条件 100 拦下，回一条条件说明，已接行不动；实力 11 受理。
	pl.roleState.JingMaiState.PowerLevel = 5
	accepted(9401)
	done(9401)
	*frames = nil
	if submit(9401) {
		t.Fatal("提交条件没满足不该受理")
	}
	if !pl.taskAcceptedContains(9401) || pl.taskCompletedContains(9401) {
		t.Fatalf("被拦的提交不该改已接 / 已交: %+v %+v", pl.roleState.TaskAccepted, pl.roleState.TaskCompleted)
	}
	assertLines(t, taskSyncLines(t, *frames), []string{`m1 2 "desc_condition_100"`}, "提交被拦")
	pl.roleState.JingMaiState.PowerLevel = 11
	*frames = nil
	if !submit(9401) {
		t.Fatalf("实力 11 应受理: %+v", pl.roleState.TaskAccepted)
	}
	if pl.taskAcceptedContains(9401) || !pl.taskCompletedContains(9401) {
		t.Fatalf("受理后应已交、不在已接表: %+v %+v", pl.roleState.TaskAccepted, pl.roleState.TaskCompleted)
	}

	// 自动提交：末步记满时提交条件没齐——任务停在已接表（目标已满）；无关来源的刷新
	// 不动它，实力来源的刷新把它交掉。
	pl.roleState.JingMaiState.PowerLevel = 5
	accepted(9402)
	done(9402)
	if !pl.taskAcceptedContains(9402) || pl.taskCompletedContains(9402) {
		t.Fatalf("自动提交被提交闸拦下后应停在已接表: %+v", pl.roleState.TaskAccepted)
	}
	if track := pl.roleState.TaskTrackOf(9402); track == nil || !entergen.TaskSubmittable(track, catalogTask(catalog, 9402).Steps) {
		t.Fatalf("被拦的自动提交任务目标应已记满: %+v", track)
	}
	*frames = nil
	s.condChanged(pl, condSrcRec("ToolBox"))
	s.condRefresh(pl)
	if pl.taskCompletedContains(9402) {
		t.Fatal("条件还没齐，刷新不该把它交掉")
	}
	assertLines(t, taskSyncLines(t, *frames), nil, "无关来源的刷新")
	pl.roleState.JingMaiState.PowerLevel = 11
	s.condChanged(pl, condSrcProp("PowerLevel"))
	s.condRefresh(pl)
	if pl.taskAcceptedContains(9402) || !pl.taskCompletedContains(9402) {
		t.Fatalf("实力到了 11，刷新应把 9402 交掉: %+v %+v", pl.roleState.TaskAccepted, pl.roleState.TaskCompleted)
	}

	// 判不了的提交条件（未建模的函数门）不拦。
	pl.roleState.JingMaiState.PowerLevel = 5
	accepted(9403)
	done(9403)
	if !pl.taskCompletedContains(9403) {
		t.Fatal("判不了的提交条件不拦：9403 应已交")
	}

	// 坐忘功 2 层（内功容器元素属性）：没学时拦，2 层时放行——内功变化的来源
	// （condNeiGongSources）一报就补交。
	accepted(9404)
	done(9404)
	if pl.taskCompletedContains(9404) {
		t.Fatal("没学坐忘功：提交条件 102 应拦下 9404")
	}
	pl.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", Level: 2}}
	s.condChanged(pl, condNeiGongSources...)
	s.condRefresh(pl)
	if !pl.taskCompletedContains(9404) {
		t.Fatal("坐忘功 2 层：内功来源的刷新应把 9404 交掉")
	}
}

// TestTaskProgressReputeGate 进度声望门槛（主表 ReputationLimit）：接了之后声望跌到线下
// 不记进度，回到线上照常记。
func TestTaskProgressReputeGate(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	installGateRules(t, t.TempDir(), lifeFixtureConditions, "")
	tasks := map[int]taskdata.Task{
		9405: lifeTask(9405, func(task *taskdata.Task) {
			task.ProgressReputes = []taskdata.ReputeLimit{{Name: "repute_jianghu", Count: 1783}}
		}),
	}
	catalog := installGateCatalog(t, tasks, lifeBindings(tasks))
	pl := newTaskTestPlayer(t, 62)
	blankTasks(pl)
	if !s.acceptNPCTask(pl, 9405, "test") {
		t.Fatal("接取应成功")
	}
	step := func() bool {
		moved := false
		s.npcTaskLocked(pl, func() { moved = s.npcTaskAdvanceStep(pl, 9405, npcTaskStepTail{}) })
		return moved
	}
	pl.roleState.Reputes = []rolestate.Repute{{Name: "repute_jianghu", Count: 1782}}
	if step() {
		t.Fatal("声望 1782 在线下：不该记进度")
	}
	pl.roleState.Reputes[0].Count = 1783
	if !step() {
		t.Fatal("声望 1783 到线：应记进度")
	}
	if track := pl.roleState.TaskTrackOf(9405); track == nil || len(track.Cur) != 1 || track.Cur[0] != 1 {
		t.Fatalf("进度应记到 1: %+v（目录 %d 步）", track, len(catalogTask(catalog, 9405).Steps))
	}
}

// TestTaskGiveUp 放弃（C2S 327 子命令 0）：能放弃的删目标行与已接行、完成位不动、
// 之后可以再接；不能放弃的回 9657、什么都不动。
func TestTaskGiveUp(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	installGateRules(t, t.TempDir(), "", "")
	tasks := map[int]taskdata.Task{
		9406: lifeTask(9406, func(task *taskdata.Task) { task.CanGiveup = true }),
		9407: lifeTask(9407, nil),
	}
	installGateCatalog(t, tasks, lifeBindings(tasks))
	pl := newTaskTestPlayer(t, 63)
	blankTasks(pl)
	frames := captureFrames(t)
	if !s.acceptNPCTask(pl, 9406, "test") || !s.acceptNPCTask(pl, 9407, "test") {
		t.Fatal("接取应成功")
	}
	giveup := func(id int) {
		t.Helper()
		*frames = nil
		s.handleTaskMsg(pl, customMsg(327, customInt(0), customInt(int32(id))))
	}
	giveup(9407)
	if !pl.taskAcceptedContains(9407) {
		t.Fatal("不能放弃的任务被放弃了")
	}
	assertLines(t, taskSyncLines(t, *frames), []string{`m1 2 "9657"`}, "不能放弃")
	giveup(9406)
	if pl.taskAcceptedContains(9406) || pl.roleState.TaskTrackOf(9406) != nil {
		t.Fatalf("放弃后应不在已接表、没有进度行: %+v", pl.roleState.TaskAccepted)
	}
	if pl.taskCompletedContains(9406) {
		t.Fatal("放弃不该记完成位")
	}
	assertLines(t, taskSyncLines(t, *frames),
		[]string{"12 DEL Record row=0", "12 DEL Accepted row=0"}, "放弃簇")
	// 不在进度中的再放弃一次：回 9657，不动别人的行。
	giveup(9406)
	assertLines(t, taskSyncLines(t, *frames), []string{`m1 2 "9657"`}, "重复放弃")
	if !pl.taskAcceptedContains(9407) {
		t.Fatal("重复放弃不该动 9407")
	}
	// 放弃过的能再接（接在已接表末尾）。
	if !s.acceptNPCTask(pl, 9406, "test") || !pl.taskAcceptedContains(9406) {
		t.Fatal("放弃后应能再接")
	}
	if got := pl.roleState.TaskAccepted; !slices.Equal(got, []uint32{9407, 9406}) {
		t.Fatalf("已接表 = %v, want [9407 9406]", got)
	}
}

// TestTaskNotShowMenu 主表 NotShowMenu：位 1 不出接取行、不出可接标记；位 2 不出提交行、
// 不出可提交标记。
func TestTaskNotShowMenu(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	tasks := map[int]taskdata.Task{
		9408: lifeTask(9408, func(task *taskdata.Task) { task.NotShowMenu = 1 }),
		9409: lifeTask(9409, func(task *taskdata.Task) { task.NotShowMenu = 2 }),
		9410: lifeTask(9410, nil),
	}
	catalog := installGateCatalog(t, tasks, lifeBindings(tasks))
	pl := newTaskTestPlayer(t, 64)
	blankTasks(pl)
	lineIDs := func() []int {
		var ids []int
		for _, line := range s.npcTaskLines(catalog, pl, "NpcLife", 8) {
			ids = append(ids, line.TaskID)
		}
		return ids
	}
	if got := lineIDs(); !slices.Equal(got, []int{9409, 9410}) {
		t.Fatalf("新号接取行 = %v, want [9409 9410]（位 1 的 9408 不出）", got)
	}
	if s.npcTaskOfferable(pl, catalog, catalogTask(catalog, 9408)) {
		t.Fatal("NotShowMenu 位 1 的任务不算放出")
	}
	if !s.acceptNPCTask(pl, 9409, "test") || !s.acceptNPCTask(pl, 9410, "test") {
		t.Fatal("接取应成功（隐藏的只是菜单行）")
	}
	s.npcTaskLocked(pl, func() {
		s.npcTaskStepDone(pl, 9409, npcTaskStepTail{})
		s.npcTaskStepDone(pl, 9410, npcTaskStepTail{})
	})
	if got := lineIDs(); !slices.Equal(got, []int{9410}) {
		t.Fatalf("都可提交时主窗行 = %v, want [9410]（位 2 的 9409 不出提交行）", got)
	}
	if got := s.npcTaskMarkOf(catalog, pl, "NpcLife"); got != npcTaskMarkSubmit {
		t.Fatalf("标记 = %d, want %d（位 2 的任务不贡献可提交位）", got, npcTaskMarkSubmit)
	}
}

// TestCondChangedRefresh 条件变更索引与按索引刷新：只有用到受影响来源的条件号算数，
// 只有绑着这种任务的 NPC 重判；公式号随它引用的条件一起受影响；无关来源不动。
func TestCondChangedRefresh(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	installGateRules(t, t.TempDir(), lifeFixtureConditions, "[200]\nFormula=100|103\n")
	const npcA, npcB = "funnpcborn003031", "funnpcborn003035"
	tasks := map[int]taskdata.Task{
		// A：只看实力；B：公式（实力或声望）。
		9501: {ID: 9501, Title: "实力", AcceptMenuKey: "CanAcceptMenu_9501", AcceptLimits: []string{"100"}},
		9502: {ID: 9502, Title: "公式", AcceptMenuKey: "CanAcceptMenu_9502", AcceptLimits: []string{"200"}},
		// B：声望列门槛 + 名俊（不走求值器的两道）。A 还有一条只看判不了的函数门的。
		9503: {ID: 9503, Title: "声望名俊", AcceptMenuKey: "CanAcceptMenu_9503",
			ReputeLimits: []taskdata.ReputeLimit{{Name: "repute_jianghu", Count: 50}}, NeedVip: true},
		9504: {ID: 9504, Title: "函数门", AcceptMenuKey: "CanAcceptMenu_9504", AcceptLimits: []string{"101"}},
	}
	catalog := installGateCatalog(t, tasks, []taskdata.Binding{
		{TaskID: 9501, NPCConfigID: npcA}, {TaskID: 9504, NPCConfigID: npcA},
		{TaskID: 9502, NPCConfigID: npcB}, {TaskID: 9503, NPCConfigID: npcB},
	})
	pl := newTaskTestPlayer(t, 65)
	blankTasks(pl)
	pl.npcMu.Lock()
	pl.npcScene = "born_single_01"
	pl.npcVisible = map[uint32]bool{}
	for _, spawn := range s.sceneNPCCatalog("born_single_01").spawns {
		pl.npcVisible[spawn.ObjectID] = true
	}
	pl.npcMu.Unlock()
	frames := captureFrames(t)
	spawnA, spawnB := taskTestSpawn(t, s, pl, npcA), taskTestSpawn(t, s, pl, npcB)
	state := func() []string { return markLines(t, *frames) }
	refresh := func(sources ...string) {
		t.Helper()
		*frames = nil
		s.condChanged(pl, sources...)
		s.condRefresh(pl)
	}

	// 索引记的是任务直接引用的条件号：实力 → 100 与引用它的公式 200；声望只经公式 200
	// （103 不是哪个任务直接引用的）；声望 / 名俊两道门槛各一个虚拟号。
	index := s.condIndexOf(catalog)
	for src, want := range map[string][]string{
		condSrcProp("PowerLevel"): {"100", "200"},
		condSrcRepute:             {"200"},
		condSrcFunc("229"):        {"101"},
	} {
		got := sortedKeys(index.bySource[src])
		if !slices.Equal(got, want) {
			t.Errorf("来源 %s 的条件号 = %v, want %v", src, got, want)
		}
	}
	reputeOnly := index.affected(map[string]bool{condSrcRepute: true})
	if !npcTouchedNPC(catalog, npcB, reputeOnly) || npcTouchedNPC(catalog, npcA, reputeOnly) {
		t.Error("声望来源：只有 B 的任务用得到（公式 + 声望列）")
	}
	vipOnly := index.affected(map[string]bool{condSrcVip: true})
	if !npcTouchedNPC(catalog, npcB, vipOnly) {
		t.Error("名俊来源：B 的 9503（NeedVip）用得到")
	}

	s.pushNPCTaskMarks(pl)
	if len(state()) == 0 {
		t.Fatal("首推应有标记帧")
	}
	// 背包来源：夹具里没有条件看背包——没有 NPC 需要重判，一帧不发。
	refresh(condSrcRec("ToolBox"))
	if got := state(); len(got) != 0 {
		t.Fatalf("无关来源的刷新不该发帧: %q", got)
	}
	// 实力到 11：A、B 都放出（B 靠公式的实力半边）。
	pl.roleState.JingMaiState.PowerLevel = 11
	refresh(condSrcProp("PowerLevel"))
	got := state()
	slices.Sort(got)
	want := []string{taskTestIdent(spawnA) + " 4", taskTestIdent(spawnB) + " 4"}
	slices.Sort(want)
	assertLines(t, got, want, "实力刷新")
	// 再刷一次：标记没变，不重发。
	refresh(condSrcProp("PowerLevel"))
	if got := state(); len(got) != 0 {
		t.Fatalf("标记未变不应重发: %q", got)
	}
	// 去抖窗口内的多次报数合成一次：来源并集，一次刷新。
	*frames = nil
	s.condChanged(pl, condSrcRec("ToolBox"))
	s.condChanged(pl, condSrcRepute)
	pl.npcMu.Lock()
	pending, timer := len(pl.condSrcs), pl.condTimer
	pl.npcMu.Unlock()
	if pending != 2 || !timer {
		t.Fatalf("去抖：待处理来源 %d 个、定时 %t, want 2 / true", pending, timer)
	}
	s.condRefresh(pl)
	pl.npcMu.Lock()
	pending = len(pl.condSrcs)
	pl.npcMu.Unlock()
	if pending != 0 {
		t.Fatalf("刷新后待处理集应清空: %d", pending)
	}
	// 定时扫的来源集＝索引里除热来源外的全部：这里只剩判不了的函数门 101（实力、声望、
	// 名俊都是热来源）——只有绑着 9504 的 A 需要重判。
	swept := index.sweptAffected()
	if swept == nil || len(swept) != 1 || !swept["101"] {
		t.Fatalf("定时扫的受影响条件号 = %v, want [101]", swept)
	}
	if !npcTouchedNPC(catalog, npcA, swept) || npcTouchedNPC(catalog, npcB, swept) {
		t.Error("定时扫：只有 A 用得到函数门 101")
	}
	if index.affected(map[string]bool{condSrcAny: true}) != nil {
		t.Error("来源不明应全量（nil）")
	}
}

func sortedKeys(set map[string]bool) []string {
	var keys []string
	for key := range set {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// gmTaskReply 走一条管道连接收回 GM 命令的全部应答（原样）。
func gmTaskReply(t *testing.T, run func(nc net.Conn)) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	run(server)
	server.Close()
	return <-done
}

// TestGmTaskCommands gm task why / accept / done / reset 与 gm switch：两道闸的读数、
// 测试动作的状态流转、活动开关的开关与任务计数。
func TestGmTaskCommands(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	installGateRules(t, t.TempDir(), lifeFixtureConditions, "")
	tasks := map[int]taskdata.Task{
		9401: lifeTask(9401, func(task *taskdata.Task) { task.SubmitLimits, task.CanGiveup = []string{"100"}, true }),
		9402: lifeTask(9402, func(task *taskdata.Task) { task.AcceptLimits = []string{"101"} }),
	}
	catalog := installGateCatalog(t, tasks, lifeBindings(tasks))
	pl := newTaskTestPlayer(t, 66)
	blankTasks(pl)
	gm := func(fields ...string) []string {
		t.Helper()
		return botLines(gmTaskReply(t, func(nc net.Conn) { s.gmTaskCommand(nc, pl, "测试", fields) }))
	}
	has := func(lines []string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, w) }) {
				t.Errorf("应答里没有 %q：\n%s", w, strings.Join(lines, "\n"))
			}
		}
	}
	npcID := func() string { return catalogTask(catalog, 9401).AcceptNpc }

	// why：接取闸可接、提交闸拦下并点出没满足的条件。
	pl.roleState.JingMaiState.PowerLevel = 5
	lines := gm("task", "测试", "why", "9401")
	has(lines, "状态：未接", "接取闸：可接", "提交闸：拦下——条件 100", "提交条件 100 [type 1/PowerLevel] 不满足；没满足：100")
	lines = gm("task", "测试", "why", "9402")
	has(lines, "接取条件 101 [type 19/Func] 不满足；本服判不了：101")

	// npc：逐条出状态与不可接原因。
	has(gm("task", "测试", "npc", npcID()), "未接 9401", "接取条件 101 不满足或本服判不了")
	// offerable：没进场没有可见 NPC。
	has(gm("task", "测试", "offerable"), "没有可见 NPC")

	// accept 过闸 → done 走完成簇（提交闸拦不住它）→ reset 清干净。
	has(gm("task", "测试", "accept", "9401"), "已接")
	if !pl.taskAcceptedContains(9401) {
		t.Fatal("gm task accept 应接上 9401")
	}
	has(gm("task", "测试", "why", "9401"), "状态：在做 第1/1步")
	has(gm("task", "测试", "done", "9401"), "走完成簇交掉")
	if pl.taskAcceptedContains(9401) || !pl.taskCompletedContains(9401) {
		t.Fatalf("gm task done 后应已交: %+v", pl.roleState.TaskCompleted)
	}
	has(gm("task", "测试", "done", "9401"), "本来就已交")
	has(gm("task", "测试", "reset", "9401"), "已清")
	if pl.taskAcceptedContains(9401) || pl.taskCompletedContains(9401) {
		t.Fatal("gm task reset 后应回到没接过")
	}
	// 被接取闸拦下的 accept 回原因。
	has(gm("task", "测试", "accept", "9402"), "没接上")

	// switch：函数门 27 的任务计数、开与关。
	t.Setenv("NINEYIN_ACTIVITY_SWITCHES", "")
	setActivitySwitches(nil)
	conditions := lifeFixtureConditions + "[104]\nType=19\nName=Func\nPara1=27\nPara2=2040\n"
	installGateRules(t, t.TempDir(), conditions, "")
	switchTasks := map[int]taskdata.Task{
		9403: lifeTask(9403, func(task *taskdata.Task) { task.AcceptLimits = []string{"104"} }),
	}
	switchCatalog := installGateCatalog(t, switchTasks, lifeBindings(switchTasks))
	evaluator := s.taskGateEvaluator(switchCatalog)
	sat := func() bool {
		return evaluator.Satisfied(s.condViewOf(pl, switchCatalog), "104")
	}
	switchGM := func(fields ...string) []string {
		t.Helper()
		return botLines(gmTaskReply(t, func(nc net.Conn) { s.gmSwitchCommand(nc, fields) }))
	}
	if sat() {
		t.Fatal("开关缺省全关：函数门 27 不该成立")
	}
	has(switchGM("switch", "list"), "开着 []", "开关 2040 [关] 带它的条件的任务 1 条")
	has(switchGM("switch", "open", "2040"), "现在开着 [2040]")
	if !sat() {
		t.Fatal("开关开了：函数门 27 应成立")
	}
	has(switchGM("switch", "list"), "开关 2040 [开]")
	has(switchGM("switch", "close", "2040"), "现在开着 []")
	if sat() {
		t.Fatal("开关关了：函数门 27 应不成立")
	}
}
