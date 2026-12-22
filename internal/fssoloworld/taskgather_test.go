package fssoloworld

// taskgather_test.go 任务拾取读条（taskgather.go）：1344 第 3 步 576 点半本秘籍 → 官服序的读条簇
//（选中双帧 → m25 → LogicState=0 → m378 → State → LogicState=104），不弹步骤确认窗；读完 m26 →
// 一步完成簇 → 跳房的圈注销 → State / LogicState 回落，隔两秒重发下一步 NPC 的建档帧；离得远
// 只提示；读条中走远打断不记、再点可重来；不在这一步点击原样往下走。

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

const (
	taskGatherBookID = "GatherBorn003001"
	taskGatherNextID = "funnpcborn003033" // 566 的 NPC（官服拾取记满约两秒后重发它的建档帧）
	taskGatherItemID = "item_museborn_1"  // 576 的步骤奖励
)

// taskGatherPlayer 帧摘要里玩家对象的前缀（jmText 的写法）。
var taskGatherPlayer = fmt.Sprintf("P[%d/%d]{", uint32(0x350000F3), uint32(0x102A))

// taskGatherAtBook 1344 走到 576，跳房的圈已进场（延时已过），玩家站到半本秘籍旁。返回秘籍的摆放。
func taskGatherAtBook(t *testing.T, s *Server, pl *Player, clock *time.Time) npcfeed.Spawn {
	t.Helper()
	taskStepTo576(t, s, pl)
	*clock = clock.Add(taskStepMarkDelay)
	s.CombatPump()
	if n := taskStepRingVisibleCount(s, pl); n != 3 {
		t.Fatalf("前提：跳房的三个圈应已进场: %d", n)
	}
	book := taskResetSpawn(t, s, taskGatherBookID)
	pl.roleState.Position = [4]float64{float64(book.X) + 1, float64(book.Y), float64(book.Z), 0}
	return book
}

func TestTaskGatherBookReadBar(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 51)
	clock := taskStepClock(t)
	book := taskGatherAtBook(t, s, pl, clock)
	// 点一下（op0x07 首段）：官服 #6088–#6094 的读条簇；没有对话菜单（m4–m7）与确认窗。
	*frames = nil
	taskTestClick(t, s, pl, book, 0, frames)
	if pl.taskGather == nil || pl.taskGather.taskID != 1344 || pl.taskGather.step != 576 {
		t.Fatalf("点半本秘籍应起拾取读条: %+v", pl.taskGather)
	}
	selectLine := func(name string) string {
		return fmt.Sprintf("%s%s=o:%d/%d}", taskGatherPlayer, name, book.ObjectID, book.OwnerID)
	}
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{
		selectLine("LastObject"), selectLine("AutoSelectObject"),
		`m25 3800 "GatherBorn003001" "gather_flow"`,
		taskGatherPlayer + "LogicState=0}",
		"m378 obj(350000f3/102a) <t4> <t4>",
		taskGatherPlayer + "State=interact017}",
		taskGatherPlayer + "LogicState=104}",
	}, "点秘籍")
	turn, _ := lifeCustomOf(*frames, 378)
	if len(turn.args) != 3 || turn.args[1].Float32 != book.X || turn.args[2].Float32 != book.Z {
		t.Errorf("m378 应转向秘籍 (%v, %v): %+v", book.X, book.Z, turn.args)
	}
	if track := pl.roleState.TaskTrackOf(1344); track.Step != 3 || len(track.Cur) != 2 {
		t.Fatalf("起读条不记进度: %+v", track)
	}
	// 读条中再点：静默。
	*frames = nil
	taskTestClick(t, s, pl, book, 0, frames)
	if len(*frames) != 0 || pl.taskGather == nil {
		t.Fatalf("读条中再点应零应答、读条不断: %v", taskPropLines(t, s, pl, *frames, nil))
	}
	// 3.7 秒没到：不记。3.8 秒到点：官服 #6104–#6133——m26 → 奖励入包 → 获得提示 → 记录格 →
	// task_ok → m18 [残本,""]（这一步过了，跳房的三个圈随之注销）→ 收动作两帧。
	*frames = nil
	*clock = clock.Add(taskGatherDelay - 100*time.Millisecond)
	s.CombatPump()
	if track := pl.roleState.TaskTrackOf(1344); track.Step != 3 || taskBagCount(pl, taskGatherItemID) != 0 {
		t.Fatalf("读条没到点不该给东西: %+v bag=%d", track, taskBagCount(pl, taskGatherItemID))
	}
	rings := map[uint32]string{}
	for _, id := range pl.taskStepMarks[576].ids { // 注销帧标名字用（注销后登记里就查不到了）
		rings[id] = taskStepRingID
	}
	*clock = clock.Add(100 * time.Millisecond)
	s.CombatPump()
	if pl.taskGather != nil {
		t.Fatalf("读完读条会话应收掉: %+v", pl.taskGather)
	}
	var core []string
	for _, line := range taskPropLines(t, s, pl, *frames, rings) {
		if strings.HasPrefix(line, "bag-") || strings.HasPrefix(line, "row") {
			continue // 入包帧的摘要
		}
		core = append(core, line)
	}
	assertLines(t, core, []string{
		`m26 ""`,
		// 官服这一条的首参是 2（m1 [2,"9645",…]；同包其余 17 条获得提示都是 1），本服走通用的获得提示。
		`m1 1 "9645" "item_museborn_1" 1`,
		"13 Record row=2 c4=1", "13 Accepted row=0 c8=4", "13 Record row=2 c9=32", "13 Record row=2 c9=48",
		`m24 obj(350000f3/102a) 40 "task_ok"`,
		fmt.Sprintf("m18 obj(%x/%x) \"\"", book.ObjectID, book.OwnerID),
		"0E museborn_ydtx_12a", "0E museborn_ydtx_12a", "0E museborn_ydtx_12a",
		taskGatherPlayer + "LogicState=0}", taskGatherPlayer + "State=}",
	}, "读完")
	if track := pl.roleState.TaskTrackOf(1344); track.Step != 4 || len(track.Cur) < 3 || track.Cur[2] != 1 {
		t.Fatalf("读完应记满 576 翻到 566: %+v", track)
	}
	if taskBagCount(pl, taskGatherItemID) != 1 {
		t.Fatalf("576 的奖励应入包一件: %d", taskBagCount(pl, taskGatherItemID))
	}
	if _, ok := pl.taskStepMarks[576]; ok || taskStepRingVisibleCount(s, pl) != 0 {
		t.Fatalf("576 过了跳房的圈应撤净: %+v 视口=%d", pl.taskStepMarks, taskStepRingVisibleCount(s, pl))
	}
	// 隔两秒重发 566 的 NPC 的建档帧（官服 447.2 秒那一条；同位的另外四份拷贝不重发）。
	// 先删后加：客户端对它还持有的对象重发建档帧会叠一份（npcgone.go）——这个夹具里它没被
	// 剧情摘过（不在视口簿记里），摘过的那一路见 npcgone_test.go。
	next := taskResetSpawn(t, s, taskGatherNextID)
	*frames = nil
	*clock = clock.Add(taskGatherRematerialize - 100*time.Millisecond)
	s.CombatPump()
	if len(*frames) != 0 {
		t.Fatalf("两秒没到不该重发: %v", taskPropLines(t, s, pl, *frames, nil))
	}
	*clock = clock.Add(100 * time.Millisecond)
	s.CombatPump()
	assertLines(t, taskPropLines(t, s, pl, *frames, map[uint32]string{next.ObjectID: next.ConfigID}),
		[]string{"0E " + taskGatherNextID, "28 " + taskGatherNextID}, "重发下一步 NPC")
}

// 离得远点：只提示、不起读条；读条中走出 0.5 米打断（不记、迟到的定时器空转），再点可重来；
// 不在这一步（564 还没做）点击原样往下走。
func TestTaskGatherFarInterruptRetry(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 51)
	clock := taskStepClock(t)
	book := taskGatherAtBook(t, s, pl, clock)
	pl.roleState.Position = taskSpawnAway
	*frames = nil
	taskTestClick(t, s, pl, book, 0, frames)
	far := taskPropLines(t, s, pl, *frames, nil)
	if pl.taskGather != nil || len(far) != 1 || !strings.HasPrefix(far[0], "m1 2 ") {
		t.Fatalf("离得远应只提示一条: %v", far)
	}
	// 走回秘籍旁起读条；挪 0.3 米不断，再挪到 0.5 米外打断。
	pl.roleState.Position = [4]float64{float64(book.X) + 1, float64(book.Y), float64(book.Z), 0}
	*frames = nil
	taskTestClick(t, s, pl, book, 0, frames)
	if pl.taskGather == nil {
		t.Fatalf("应在读条: %v", taskPropLines(t, s, pl, *frames, nil))
	}
	*frames = nil
	pl.roleState.Position = [4]float64{float64(book.X) + 1.3, float64(book.Y), float64(book.Z), 0}
	s.taskGatherOnMove(pl, pl.roleState.Position)
	if pl.taskGather == nil || len(*frames) != 0 {
		t.Fatalf("挪 0.3 米不该打断: %+v %v", pl.taskGather, opOf(*frames))
	}
	pl.roleState.Position = [4]float64{float64(book.X) + 1.6, float64(book.Y), float64(book.Z), 0}
	s.taskGatherOnMove(pl, pl.roleState.Position)
	if pl.taskGather != nil {
		t.Fatalf("走出 0.5 米应打断: %+v", pl.taskGather)
	}
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{
		`m26 ""`, taskGatherPlayer + "LogicState=0}", taskGatherPlayer + "State=}",
	}, "打断")
	*frames = nil
	*clock = clock.Add(taskGatherDelay)
	s.CombatPump()
	if track := pl.roleState.TaskTrackOf(1344); track.Step != 3 || len(*frames) != 0 || taskBagCount(pl, taskGatherItemID) != 0 {
		t.Fatalf("打断后迟到的读条结束应空转: %+v ops=% x", track, opOf(*frames))
	}
	// 再点可重来。
	pl.roleState.Position = [4]float64{float64(book.X) + 1, float64(book.Y), float64(book.Z), 0}
	*frames = nil
	taskTestClick(t, s, pl, book, 0, frames)
	if _, reading := lifeCustomOf(*frames, 25); pl.taskGather == nil || !reading {
		t.Fatalf("打断后再点应重新起读条: %+v ops=% x", pl.taskGather, opOf(*frames))
	}
	// 换场 / 下线：会话直接清。
	s.taskGatherLeaveScene(pl)
	if pl.taskGather != nil {
		t.Fatalf("换场应清会话: %+v", pl.taskGather)
	}
}

// 不在这一步：564 还没做时点秘籍，不拾取（原样往下走）。
func TestTaskGatherOutsideStepPasses(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 52)
	completePreTasks(s, pl, 1344)
	if !s.acceptNPCTask(pl, 1344, "test") {
		t.Fatal("接取 1344 失败")
	}
	book := taskResetSpawn(t, s, taskGatherBookID)
	pl.roleState.Position = [4]float64{float64(book.X) + 1, float64(book.Y), float64(book.Z), 0}
	if s.taskGatherObject(pl, book) || pl.taskGather != nil {
		t.Fatalf("576 不是当前步不该拾取: %+v", pl.taskGather)
	}
}
