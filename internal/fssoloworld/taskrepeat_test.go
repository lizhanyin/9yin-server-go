package fssoloworld

// taskrepeat_test.go 重复任务与任务时限（taskrepeat.go）：夹具目录 + 可拨的时钟
// （combatNow）。时限的帧序对拍官服引导抓包（初始账号登陆-完整引导-女，pcapevents
// S2C 流内序号）：1343 接取 #4435 加时限行 [1343, 1, 0, 0, 接起, 接起＋600] → 目标行
// → #4441 m371 → … → #4465 m143；提交 #5622 删时限行 → #5623 完成位 → #5624 目标行
// → #5628 已接行。1346 同形（#8389 / #8416 / #12526，＋900）。

import (
	"encoding/binary"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// repeatTasks 重复 / 时限夹具：绑在 NpcLife 上的一条交互步任务。
//
//	9701 一天一轮、不限次         9702 两小时一轮、每日 2 次
//	9703 限时 10 分钟、可放弃     9704 到 05:00 为止（TimeLimitClear）、可放弃
//	9705 不可重复、不限时（对照） 9706 类型 3 一天一轮（按类型 1 处理）
//	9707 一次性任务，前置 9701    9708 六小时一轮（0.25 天）、CountDayLimit 999（等于不限）
func repeatTasks() map[int]taskdata.Task {
	mut := func(id int, fn func(*taskdata.Task)) taskdata.Task { return lifeTask(id, fn) }
	return map[int]taskdata.Task{
		9701: mut(9701, func(task *taskdata.Task) { task.RepeatType, task.RepeatPeriod = 1, 1 }),
		9702: mut(9702, func(task *taskdata.Task) { task.RepeatType, task.RepeatPeriod, task.DayLimit = 2, 2, 2 }),
		9703: mut(9703, func(task *taskdata.Task) { task.TimeLimit, task.CanGiveup = 10, true }),
		9704: mut(9704, func(task *taskdata.Task) {
			task.TimeLimit, task.TimeLimitClear, task.ClearDayHour, task.CanGiveup = 30, 1, 5, true
		}),
		9705: mut(9705, nil),
		9706: mut(9706, func(task *taskdata.Task) { task.RepeatType, task.RepeatPeriod = 3, 1 }),
		9707: mut(9707, func(task *taskdata.Task) { task.PreTasks = []int{9701} }),
		9708: mut(9708, func(task *taskdata.Task) { task.RepeatType, task.RepeatPeriod, task.DayLimit = 1, 0.25, 999 }),
	}
}

// repeatClock 把战斗时钟停在 2026-12-10 10:00，返回可拨的时刻。
func repeatClock(t *testing.T) *time.Time {
	t.Helper()
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.Local)
	clock := combatNow
	combatNow = func() time.Time { return now }
	t.Cleanup(func() { combatNow = clock })
	return &now
}

// repeatLines 重复 / 时限相关帧的摘要序列（按帧序）：三张任务记录帧、时限表加 /
// 删行（+TL / -TL）、任务通知（m1）与开倒计时窗的 m143——用来钉官服簇内的先后。
func repeatLines(t *testing.T, frames [][]byte) []string {
	t.Helper()
	record := clientdata.MustRecordIndexByName("TaskTimeLimitRec")
	var out []string
	for _, f := range frames {
		switch f[0] {
		case 0x11, 0x12, 0x13:
			switch rec := binary.LittleEndian.Uint16(f[10:]); rec {
			case 29, 30:
				out = append(out, taskRecordLine(f))
			case 31: // 完成位图：加零行（0x11）与写格（0x13） alike，摘要不带操作码前缀
				out = append(out, strings.TrimPrefix(strings.TrimPrefix(taskRecordLine(f), "11 "), "13 "))
			case record:
				switch f[0] {
				case 0x11:
					out = append(out, fmt.Sprintf("+TL row=%d id=%d begin=%d end=%d", binary.LittleEndian.Uint16(f[12:]),
						int(int32(binary.LittleEndian.Uint32(f[16:]))), int64(binary.LittleEndian.Uint64(f[32:])),
						int64(binary.LittleEndian.Uint64(f[40:]))))
				case 0x12:
					out = append(out, fmt.Sprintf("-TL row=%d", binary.LittleEndian.Uint16(f[12:])))
				}
			}
		case 0x1E:
			line := taskMessageLine(t, f)
			if strings.HasPrefix(line, "m143 ") || strings.HasPrefix(line, "m1 ") {
				out = append(out, line)
			}
		}
	}
	return out
}

// firstLine 头一个以 prefix 开头的行的下标（-1＝没有）。
func firstLine(lines []string, prefix string) int {
	return slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, prefix) })
}

// TestTaskRepeatRound 一天一轮的可重复任务：交了之后这一轮没到不再放出（主窗接取行、
// 放出判定、受理三处一个口径）；一轮到了重新放出，再接记一轮，完成位缺省留着——
// 以它为前置的一次性任务不受影响；开了 CLEARBIT 才清位；总开关关掉一律不再接。
func TestTaskRepeatRound(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	installGateRules(t, t.TempDir(), "", "")
	tasks := repeatTasks()
	catalog := installGateCatalog(t, tasks, lifeBindings(tasks))
	now := repeatClock(t)
	pl := newTaskTestPlayer(t, 91)
	blankTasks(pl)
	frames := captureFrames(t)
	task := func(id int) taskdata.Task { return catalogTask(catalog, id) }
	accept := func(id int) bool {
		t.Helper()
		return s.acceptNPCTask(pl, id, "test")
	}
	complete := func(id int) {
		t.Helper()
		s.npcTaskLocked(pl, func() { s.npcTaskStepDone(pl, uint32(id), npcTaskStepTail{}) })
		if !s.completeNPCTask(pl, id, npcTaskCompleteTail{}) {
			t.Fatalf("提交 %d 应成功（已接 %v）", id, pl.roleState.TaskAccepted)
		}
	}
	// offered 主窗出不出接取行、算不算放出，与受不受理是不是同一个结论（受理会真接）。
	offered := func(id int) bool {
		t.Helper()
		listed := s.npcTaskOfferable(pl, catalog, task(id)) &&
			slices.ContainsFunc(s.npcTaskLines(catalog, pl, "NpcLife", 16), func(line npcTaskLine) bool {
				return line.TaskID == id && line.AcceptKey != ""
			})
		if accepted := accept(id); accepted != listed {
			t.Fatalf("%d 放出与受理不一致：出接取行 %t、受理 %t", id, listed, accepted)
		}
		return listed
	}

	start := *now
	if !accept(9701) {
		t.Fatal("接取应成功")
	}
	if round, ok := pl.roleState.TaskRoundOf(9701); !ok || round.Accepted != start.Unix() || round.DayCount != 1 || round.DayKey != "2026-12-10" {
		t.Fatalf("首接应记一轮: %+v", pl.roleState.TaskRounds[9701])
	}
	complete(9701)

	// 这一轮没到：不出接取行、不受理，完成位与轮次记录都不动。
	*now = start.Add(23 * time.Hour)
	if offered(9701) {
		t.Fatal("这一轮没到不该再放出")
	}
	if !pl.taskCompletedContains(9701) || pl.taskAcceptedContains(9701) {
		t.Fatalf("被拦的再接不该动状态: 已交 %v 已接 %v", pl.roleState.TaskCompleted, pl.roleState.TaskAccepted)
	}
	// 对照：不可重复的交了就不再出（接取入口本身不拦已交——链式后继的建号种子
	// 功能门行是重新接的，拦在放出这一道）。
	if !accept(9705) {
		t.Fatal("接取应成功")
	}
	complete(9705)
	if s.npcTaskOfferable(pl, catalog, task(9705)) || slices.ContainsFunc(s.npcTaskLines(catalog, pl, "NpcLife", 16), func(line npcTaskLine) bool {
		return line.TaskID == 9705 && line.AcceptKey != ""
	}) {
		t.Fatal("不可重复的任务交了不该再出")
	}

	// 一轮到了：重新放出；再接记一轮（新的一天、当日 1 次），完成位留着。
	*now = start.Add(24*time.Hour + time.Second)
	if !offered(9701) {
		t.Fatal("一轮到了应重新放出")
	}
	if round, ok := pl.roleState.TaskRoundOf(9701); !ok || round.Accepted != now.Unix() || round.DayCount != 1 || round.DayKey != "2026-12-11" {
		t.Fatalf("再接应记一轮: %+v", pl.roleState.TaskRounds[9701])
	}
	if !pl.taskCompletedContains(9701) {
		t.Fatal("再接缺省不清完成位")
	}
	if why := s.npcTaskGate(pl, catalog, task(9707)); why != "" {
		t.Fatalf("9701 重做期间，前置它的 9707 照旧可接，却被拦：%s", why)
	}
	complete(9701)
	if n := len(slices.Compact(slices.Sorted(slices.Values(pl.roleState.TaskCompleted)))); n != len(pl.roleState.TaskCompleted) {
		t.Fatalf("再交不该重复记完成位: %v", pl.roleState.TaskCompleted)
	}

	// 周期：类型 2 按小时、类型 3 按天（字典没有说明，按 1 处理），可以是小数。
	for id, want := range map[int]time.Duration{9701: 24 * time.Hour, 9702: 2 * time.Hour, 9706: 24 * time.Hour, 9708: 6 * time.Hour} {
		if got := taskRepeatPeriod(task(id)); got != want {
			t.Errorf("%d 一轮 = %s, want %s", id, got, want)
		}
	}
	// 没有轮次记录的（功能上线前交的）按已到算。
	delete(pl.roleState.TaskRounds, 9701)
	if s.npcTaskDone(pl, task(9701)) {
		t.Fatal("没有轮次记录的已交任务应按已到算")
	}

	// 开了 NINEYIN_TASK_REPEAT_CLEARBIT：再接即清完成位（逐格写帧），重做期间前置它的
	// 任务被关上，交掉之后回来。
	t.Setenv("NINEYIN_TASK_REPEAT_CLEARBIT", "on")
	*now = start.Add(48 * time.Hour)
	*frames = nil
	if !accept(9701) {
		t.Fatal("接取应成功")
	}
	if pl.taskCompletedContains(9701) {
		t.Fatal("开了 CLEARBIT：再接应清完成位")
	}
	if value, ok := completedRowAfter(*frames, 9701/32); !ok || value>>(9701%32)&1 != 0 {
		t.Fatalf("开了 CLEARBIT：接取簇应带清位的那一格写（行 %d 终值 %d）", 9701/32, value)
	}
	if why := s.npcTaskGate(pl, catalog, task(9707)); why == "" {
		t.Fatal("开了 CLEARBIT：重做期间前置它的 9707 应被拦")
	}
	complete(9701)
	if why := s.npcTaskGate(pl, catalog, task(9707)); why != "" {
		t.Fatalf("交掉之后 9707 应回来：%s", why)
	}
	t.Setenv("NINEYIN_TASK_REPEAT_CLEARBIT", "")

	// 总开关关掉：已交的一律不能再接。
	t.Setenv("NINEYIN_TASK_REPEAT", "off")
	*now = start.Add(96 * time.Hour)
	if offered(9701) {
		t.Fatal("总开关关着不该再接")
	}
}

// TestTaskRepeatDayLimit 两小时一轮、每日 2 次：一轮到了但当日次数满了不放出；05:00
// 翻日之后次数重来。CountDayLimit 999 等于不限。gm task why 带轮次读数。
func TestTaskRepeatDayLimit(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	installGateRules(t, t.TempDir(), "", "")
	tasks := repeatTasks()
	catalog := installGateCatalog(t, tasks, lifeBindings(tasks))
	now := repeatClock(t)
	pl := newTaskTestPlayer(t, 94)
	blankTasks(pl)
	task := func(id int) taskdata.Task { return catalogTask(catalog, id) }
	round := func(id int) (int, string) {
		r, _ := pl.roleState.TaskRoundOf(uint32(id))
		return r.DayCount, r.DayKey
	}
	oneRound := func(id int) {
		t.Helper()
		if !s.acceptNPCTask(pl, id, "test") {
			t.Fatalf("接取 %d 应成功", id)
		}
		s.npcTaskLocked(pl, func() { s.npcTaskStepDone(pl, uint32(id), npcTaskStepTail{}) })
		if !s.completeNPCTask(pl, id, npcTaskCompleteTail{}) {
			t.Fatalf("提交 %d 应成功", id)
		}
	}
	closed := func(id int) {
		t.Helper()
		if s.npcTaskOfferable(pl, catalog, task(id)) || s.acceptNPCTask(pl, id, "test") {
			t.Fatalf("%d 此刻不该放出、不该受理", id)
		}
	}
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

	start := *now // 10:00
	oneRound(9702)
	has(gm("task", "测试", "why", "9702"), "重复任务：一轮 2h0m0s、每日 2 次", "下一轮 2026-12-10 12:00:00（今日 1 次）")
	*now = start.Add(2 * time.Hour) // 12:00 一轮到了
	has(gm("task", "测试", "why", "9702"), "此刻可再接（今日 1 次）")
	oneRound(9702)
	if count, _ := round(9702); count != 2 {
		t.Fatalf("第二次接取后当日次数 = %d, want 2", count)
	}
	*now = start.Add(4 * time.Hour) // 16:00 一轮到了，当日 2 次已满
	closed(9702)
	has(gm("task", "测试", "why", "9702"), "今日 2 次已满，05:00 翻日")
	*now = time.Date(2026, 12, 11, 4, 59, 59, 0, time.Local) // 翻日之前还算同一天
	closed(9702)
	*now = time.Date(2026, 12, 11, 5, 0, 0, 0, time.Local)
	if count, key := round(9702); count != 2 || key != "2026-12-10" {
		t.Fatalf("没接之前轮次记录不该动: %d %s", count, key)
	}
	oneRound(9702)
	if count, key := round(9702); count != 1 || key != "2026-12-11" {
		t.Fatalf("翻日后的第一次应重记: %d %s", count, key)
	}

	// 999 等于不限：六小时一到就能再接，同一天第几次都行。
	oneRound(9708)
	*now = now.Add(6 * time.Hour)
	oneRound(9708)
	if count, _ := round(9708); count != 2 {
		t.Fatalf("不限次的任务当日第 2 次: %d", count)
	}
}

// TestTaskRepeatZeroPeriod 周期 0、每日有上限的可重复任务（真表「解救人质」每日 20 次
// 这一类）：轮与轮之间不等，交了立刻能再接，当日次数满了等 05:00 翻日。周期 0 又没有
// 每日上限的按一次性任务处理（taskdata 的 Repeatable：无间隔无上限能无限刷）。
func TestTaskRepeatZeroPeriod(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	installGateRules(t, t.TempDir(), "", "")
	mut := func(id int, fn func(*taskdata.Task)) taskdata.Task { return lifeTask(id, fn) }
	tasks := repeatTasks()
	tasks[9709] = mut(9709, func(task *taskdata.Task) { task.RepeatType, task.DayLimit = 2, 2 })
	tasks[9710] = mut(9710, func(task *taskdata.Task) { task.RepeatType = 1 })
	catalog := installGateCatalog(t, tasks, lifeBindings(tasks))
	now := repeatClock(t)
	pl := newTaskTestPlayer(t, 95)
	blankTasks(pl)
	task := func(id int) taskdata.Task { return catalogTask(catalog, id) }
	oneRound := func(id int) {
		t.Helper()
		if !s.acceptNPCTask(pl, id, "test") {
			t.Fatalf("接取 %d 应成功", id)
		}
		s.npcTaskLocked(pl, func() { s.npcTaskStepDone(pl, uint32(id), npcTaskStepTail{}) })
		if !s.completeNPCTask(pl, id, npcTaskCompleteTail{}) {
			t.Fatalf("提交 %d 应成功", id)
		}
	}
	closed := func(id int) {
		t.Helper()
		if s.npcTaskOfferable(pl, catalog, task(id)) || s.acceptNPCTask(pl, id, "test") {
			t.Fatalf("%d 此刻不该放出、不该受理", id)
		}
	}
	// 不用等一轮：交了当场放出、当场能再接；每日 2 次。
	oneRound(9709)
	if !s.npcTaskOfferable(pl, catalog, task(9709)) {
		t.Fatal("9709 周期 0：交了之后应立刻再放出")
	}
	oneRound(9709)
	closed(9709)
	if r, _ := pl.roleState.TaskRoundOf(9709); r.DayCount != 2 {
		t.Fatalf("当日次数 = %d, want 2", r.DayCount)
	}
	*now = time.Date(2026, 12, 11, 5, 0, 0, 0, time.Local) // 05:00 翻日
	oneRound(9709)
	if r, _ := pl.roleState.TaskRoundOf(9709); r.DayCount != 1 || r.DayKey != "2026-12-11" {
		t.Fatalf("翻日后应重记: %d %s", r.DayCount, r.DayKey)
	}

	// 周期 0 又没有每日上限：和一次性任务一个口径——交了之后不再放出（主窗、头顶、
	// 首谈即接都走 npcTaskOfferable；受理口径同一次性任务的已交行，不另设闸）。
	oneRound(9710)
	if s.npcTaskOfferable(pl, catalog, task(9710)) {
		t.Fatal("9710 周期 0 又没有每日上限：交了之后不该再放出")
	}
}

// TestTaskRepeatSweepReoffers 定时扫把这一轮到了的可重复任务重新放出：交了之后可接
// 标记撤掉，轮次没到的扫不动，一轮到了扫出可接标记。
func TestTaskRepeatSweepReoffers(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	installGateRules(t, t.TempDir(), "", "")
	const npc = "funnpcborn003031"
	installGateCatalog(t, repeatTasks(), []taskdata.Binding{{TaskID: 9701, NPCConfigID: npc}})
	now := repeatClock(t)
	pl := newTaskTestPlayer(t, 93)
	blankTasks(pl)
	pl.npcMu.Lock()
	pl.npcScene = "born_single_01"
	pl.npcVisible = map[uint32]bool{}
	for _, spawn := range s.sceneNPCCatalog("born_single_01").spawns {
		pl.npcVisible[spawn.ObjectID] = true
	}
	pl.npcMu.Unlock()
	frames := captureFrames(t)
	spawn := taskTestSpawn(t, s, pl, npc)
	acceptMark := taskTestIdent(spawn) + " 4"
	s.pushNPCTaskMarks(pl)
	if got := markLines(t, *frames); !slices.Contains(got, acceptMark) {
		t.Fatalf("没接过：应有可接标记，得 %q", got)
	}
	if !s.acceptNPCTask(pl, 9701, "test") {
		t.Fatal("接取应成功")
	}
	s.npcTaskLocked(pl, func() { s.npcTaskStepDone(pl, 9701, npcTaskStepTail{}) })
	if !s.completeNPCTask(pl, 9701, npcTaskCompleteTail{}) {
		t.Fatal("提交应成功")
	}
	sweep := func(at time.Time) []string {
		t.Helper()
		*now = at
		*frames = nil
		s.taskLifeSweep(pl, at)
		return markLines(t, *frames)
	}
	if got := sweep(now.Add(time.Minute)); len(got) != 0 {
		t.Fatalf("交了、轮次没到：定时扫不该发标记帧，得 %q", got)
	}
	got := sweep(now.Add(24*time.Hour + time.Minute))
	if !slices.Equal(got, []string{acceptMark}) {
		t.Fatalf("一轮到了：定时扫应重新放出可接标记，得 %q", got)
	}
	if got := sweep(now.Add(24*time.Hour + 2*time.Minute)); len(got) != 0 {
		t.Fatalf("标记没变不该重发，得 %q", got)
	}
}

// TestTaskTimeLimit 限时任务：到期＝接起＋TimeLimitLength 分钟，TimeLimitClear 的到
// 05:00；接取簇的帧序、提交 / 放弃 / 到期的删行序照官服；两条同时在做的表序；开关。
func TestTaskTimeLimit(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	installGateRules(t, t.TempDir(), "", "")
	tasks := repeatTasks()
	installGateCatalog(t, tasks, lifeBindings(tasks))
	now := repeatClock(t)
	pl := newTaskTestPlayer(t, 92)
	blankTasks(pl)
	frames := captureFrames(t)
	accept := func(id int) {
		t.Helper()
		if !s.acceptNPCTask(pl, id, "test") {
			t.Fatalf("接取 %d 应成功", id)
		}
	}
	complete := func(id int) {
		t.Helper()
		s.npcTaskLocked(pl, func() { s.npcTaskStepDone(pl, uint32(id), npcTaskStepTail{}) })
		if !s.completeNPCTask(pl, id, npcTaskCompleteTail{}) {
			t.Fatalf("提交 %d 应成功（已接 %v）", id, pl.roleState.TaskAccepted)
		}
	}
	giveup := func(id int) {
		t.Helper()
		s.handleTaskMsg(pl, customMsg(327, customInt(0), customInt(int32(id))))
	}
	inOrder := func(what string, lines []string, want ...string) {
		t.Helper()
		at := -1
		for _, prefix := range want {
			next := firstLine(lines, prefix)
			if next <= at {
				t.Fatalf("%s 位次不对（要 %q 依次出现）:\n%s", what, want, strings.Join(lines, "\n"))
			}
			at = next
		}
	}
	deadline := func(id int) int64 { return pl.roleState.TaskTrackOf(uint32(id)).Deadline }

	// 接取 9703：到期＝接起＋10 分钟；时限行在簇首，目标行、已接行、接取通知在后，
	// m143 在簇尾、参数是服务器时间（官服 1343：#4435 → … → #4465）。
	start := *now
	accept(9703)
	if got := deadline(9703); got != start.Add(10*time.Minute).Unix() {
		t.Fatalf("到期 = %d, want %d", got, start.Add(10*time.Minute).Unix())
	}
	lines := repeatLines(t, *frames)
	row := fmt.Sprintf("+TL row=0 id=9703 begin=%d end=%d", pl.roleState.TaskTrackOf(9703).Time, deadline(9703))
	inOrder("接取簇", lines, row, "11 Record row=0", "11 Accepted row=0", "m1 ", "m143 ")
	if show := firstLine(lines, "m143 "); show != len(lines)-1 || lines[show] != fmt.Sprintf("m143 %d", start.Unix()) {
		t.Fatalf("m143 应在接取簇尾、带服务器时间 %d:\n%s", start.Unix(), strings.Join(lines, "\n"))
	}
	// 提交：时限行最先删，其后完成位、目标行、已接行（官服 #5622 → #5623 → #5624 → #5628）。
	*frames = nil
	complete(9703)
	if pl.roleState.TaskTrackOf(9703) != nil {
		t.Fatal("提交后不该再有进度行")
	}
	lines = repeatLines(t, *frames)
	inOrder("提交簇", lines, "-TL row=0", "Completed", "12 DEL Record row=0", "12 DEL Accepted row=0")

	// 9704（TimeLimitClear）：不按接起计时，到 05:00——今天已过就是明天。
	accept(9704)
	if want := time.Date(2026, 12, 11, 5, 0, 0, 0, time.Local).Unix(); deadline(9704) != want {
		t.Fatalf("10:00 接的到期 = %d, want 次日 05:00 %d", deadline(9704), want)
	}
	// 放弃：序同提交簇——时限行最先删。
	*frames = nil
	giveup(9704)
	if pl.taskAcceptedContains(9704) || pl.roleState.TaskTrackOf(9704) != nil {
		t.Fatalf("放弃后应不在已接表: %+v", pl.roleState.TaskAccepted)
	}
	inOrder("放弃簇", repeatLines(t, *frames), "-TL row=0", "12 DEL Record row=0", "12 DEL Accepted row=0")
	*now = time.Date(2026, 12, 11, 4, 0, 0, 0, time.Local)
	accept(9704)
	if want := time.Date(2026, 12, 11, 5, 0, 0, 0, time.Local).Unix(); deadline(9704) != want {
		t.Fatalf("04:00 接的到期 = %d, want 当天 05:00 %d", deadline(9704), want)
	}
	complete(9704)

	// 两条同时在做的表序：按接起时刻升序、同刻按任务号，加行按这个行号加。后接的 9703
	// 接起时刻（真时钟）早于先接的 9704（这里把它拨到一小时后），就插在 9704 前面
	// （行号 0），9704 顺到行号 1；删的时候各按自己的行号。
	*frames = nil
	accept(9704)
	pl.roleState.TaskTrackOf(9704).Time = time.Now().Unix() + 3600
	accept(9703)
	inOrder("表序", repeatLines(t, *frames), "+TL row=0 id=9704", "+TL row=0 id=9703")
	var rows []uint32
	for _, entry := range entergen.TaskTimeLimitEntries(&pl.roleState) {
		rows = append(rows, entry.TaskID)
	}
	if !slices.Equal(rows, []uint32{9703, 9704}) {
		t.Fatalf("登录重放的表序 = %v, want [9703 9704]", rows)
	}
	*frames = nil
	giveup(9704) // 已接表里 9704 在前（行 0），时限表里在后（行 1）
	inOrder("删先接的那条", repeatLines(t, *frames), "-TL row=1", "12 DEL Accepted row=0")
	*frames = nil
	complete(9703)
	inOrder("删后接的那条", repeatLines(t, *frames), "-TL row=0", "12 DEL Accepted row=0")

	// 到点：定时扫按失败收尾——时限行、目标行、已接行删掉，提示「任务失败」；完成位
	// 不动，之后还能再接。
	*now = start
	accept(9703)
	completed := slices.Clone(pl.roleState.TaskCompleted)
	*now = start.Add(10 * time.Minute) // 到点的那一秒就算到期
	*frames = nil
	s.taskLifeSweep(pl, *now)
	if pl.taskAcceptedContains(9703) || pl.roleState.TaskTrackOf(9703) != nil {
		t.Fatalf("到期应收尾: 已接 %+v", pl.roleState.TaskAccepted)
	}
	if !slices.Equal(pl.roleState.TaskCompleted, completed) {
		t.Fatalf("到期不是交掉：完成位不该动: %v → %v", completed, pl.roleState.TaskCompleted)
	}
	lines = repeatLines(t, *frames)
	inOrder("到期收尾", lines, "-TL row=0", "12 DEL Record row=0", "12 DEL Accepted row=0", `m1 2 "ui_renwushibai"`)
	accept(9703)

	// 开关关掉：不记时限、不出时限行与 m143；已经记下的到期时刻留着不碰，到点不收尾。
	t.Setenv("NINEYIN_TASK_TIMELIMIT", "off")
	giveup(9703)
	*frames = nil
	accept(9703)
	if deadline(9703) != 0 {
		t.Fatalf("开关关着不该记到期时刻: %d", deadline(9703))
	}
	if lines = repeatLines(t, *frames); firstLine(lines, "TL") >= 0 || firstLine(lines, "m143 ") >= 0 {
		t.Fatalf("开关关着不该出时限行与 m143:\n%s", strings.Join(lines, "\n"))
	}
	pl.roleState.TaskTrackOf(9703).Deadline = now.Unix() - 1
	s.taskLifeSweep(pl, *now)
	if !pl.taskAcceptedContains(9703) {
		t.Fatal("开关关着不该收尾")
	}
}

// TestTaskRepeatRealData 真档量化：重复类型、每日次数、时限、TimeLimitClear 的分布，
// 以可重复任务为前置的一次性任务数；锚两条官服抓包里接过的限时任务。
func TestTaskRepeatRealData(t *testing.T) {
	s := newNpcTestServer(t)
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		t.Skip("任务目录缺席")
	}
	var total int
	byType := map[int]int{}
	dayLimited, unlimited, timed, repeatTimed, clearAt := 0, 0, 0, 0, 0
	zeroLimited, zeroNoCap := 0, 0
	repeatable := map[int]bool{}
	catalog.EachTask(func(task taskdata.Task) bool {
		total++
		if task.RepeatType != 0 && task.RepeatPeriod == 0 { // 周期 0：只看有没有每日上限
			if task.Repeatable() {
				zeroLimited++
			} else {
				zeroNoCap++
			}
		}
		if task.Repeatable() {
			repeatable[task.ID] = true
			byType[task.RepeatType]++
			switch {
			case task.DayLimit <= 0:
			case task.DayLimit >= taskDayLimitUnlimited:
				unlimited++
			default:
				dayLimited++
			}
			if task.TimeLimit > 0 {
				repeatTimed++
			}
		}
		if task.TimeLimit > 0 {
			timed++
			if task.TimeLimitClear == 1 {
				clearAt++
			}
		}
		return true
	})
	oneTimeOnRepeat := 0
	catalog.EachTask(func(task taskdata.Task) bool {
		if !task.Repeatable() && slices.ContainsFunc(task.PreTasks, func(id int) bool { return repeatable[id] }) {
			oneTimeOnRepeat++
		}
		return true
	})
	t.Logf("任务 %d：可重复 %d（类型分布 %v；每日有上限 %d、999 一类不限 %d；周期 0 的 %d 条里每日有上限的 %d 条可重复、"+
		"没有上限的 %d 条按一次性）；限时 %d（其中可重复 %d、到点清 TimeLimitClear=1 的 %d）；前置里有可重复任务的一次性任务 %d",
		total, len(repeatable), byType, dayLimited, unlimited, zeroLimited+zeroNoCap, zeroLimited, zeroNoCap, timed, repeatTimed, clearAt, oneTimeOnRepeat)
	if zeroLimited == 0 {
		t.Errorf("真表应有周期 0 而每日有上限的可重复任务（「解救人质」一类）：周期 0 有上限 %d、无上限 %d", zeroLimited, zeroNoCap)
	}

	// 官服引导抓包：1343 接起 1795366594、到期 1795367194（＋600）；1346 ＋900。
	now := time.Unix(1795366594, 0)
	for id, want := range map[int]int64{1343: 600, 1346: 900} {
		task, ok := catalog.TaskByID(id)
		if !ok {
			continue
		}
		if got := npcTaskDeadline(task, now) - now.Unix(); got != want {
			t.Errorf("%d 到期＝接起＋%d 秒, want %d", id, got, want)
		}
	}
}

// TestTaskExpireLoginPrepare 登录挂点：离线期间到点的限时任务在下发前收掉（已接表与
// 进度行都去掉，没到点的不限时不动）；开关关着不收。
func TestTaskExpireLoginPrepare(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local)
	state := rolestate.RoleState{
		TaskAccepted: []uint32{9703, 9704, 9705},
		TaskTracks: []rolestate.TaskTrack{
			{TaskID: 9703, Deadline: now.Add(-time.Minute).Unix()}, // 离线期间到点
			{TaskID: 9704, Deadline: now.Add(time.Hour).Unix()},    // 还没到点
			{TaskID: 9705}, // 不限时
		},
	}
	if n := taskExpireLoginPrepare(&state, now); n != 1 {
		t.Fatalf("收掉 %d 条, want 1", n)
	}
	if !slices.Equal(state.TaskAccepted, []uint32{9704, 9705}) || len(state.TaskTracks) != 2 ||
		state.TaskTracks[0].TaskID != 9704 || state.TaskTracks[1].TaskID != 9705 {
		t.Fatalf("收掉之后: 已接 %v 进度 %+v", state.TaskAccepted, state.TaskTracks)
	}
	t.Setenv("NINEYIN_TASK_TIMELIMIT", "off")
	if n := taskExpireLoginPrepare(&state, now.Add(2*time.Hour)); n != 0 || len(state.TaskTracks) != 2 {
		t.Fatalf("开关关着不该收: %d %+v", n, state.TaskTracks)
	}
}
