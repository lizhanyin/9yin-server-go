package fssoloworld

// npcgone_test.go 剧情摘人（npcgone.go）：1344 学轻功那一步（565）记满 → m198 之后原位的赵子亟
// （五份同位拷贝）发 0x0E 摘掉、视口簿记划掉、对账不加回、换场重建；576 记满两秒后只把 003033
// 先删后加地放回来（官服 447.2 秒 #8007）并补发它的任务标记；之后接任务把还摘着的四份先删后加
// 地放回来（官服接 1597 / 1345 后整批重发 #10633–10641 / #10811–10819），没摘着的不再重发。

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// taskGoneScenarioLine 565 记满后那一帧剧本（taskMessageLine 的写法）。
const taskGoneScenarioLine = `m198 "clone003\\476zhaozijiqinggongzhidao"`

// taskGoneIDs 565 的剧本要摘的同位拷贝：官服原位的五份（「完整引导-女」#7368–7374 的配置号）。
// 写死在用例里，不读生产表——表改坏时用例要照红。
var taskGoneIDs = []string{"funnpcborn003033", "funnpcborn003037", "funnpcborn003040", "funnpcborn003044", "funnpcborn003045"}

// taskGoneCopies 这五份在场景目录里的摆放（目录序）。
func taskGoneCopies(t *testing.T, s *Server) []npcfeed.Spawn {
	t.Helper()
	var out []npcfeed.Spawn
	for _, spawn := range s.sceneNPCCatalog(taskSpawnScene).spawns {
		if npcGoneListed(taskGoneIDs, spawn.ConfigID) {
			out = append(out, spawn)
		}
	}
	if len(out) != len(taskGoneIDs) {
		t.Fatalf("场景里应有 %d 份拷贝: %+v", len(taskGoneIDs), out)
	}
	for _, c := range out[1:] {
		if c.X != out[0].X || c.Z != out[0].Z {
			t.Fatalf("这几份应同位: %+v", out)
		}
	}
	return out
}

// taskGoneNames 摘除 / 建档帧摘要用的名字表。
func taskGoneNames(copies []npcfeed.Spawn) map[uint32]string {
	names := map[uint32]string{}
	for _, c := range copies {
		names[c.ObjectID] = c.ConfigID
	}
	return names
}

// taskGoneState 这只 NPC 在不在玩家的视口簿记里、是不是摘掉的。
func taskGoneState(pl *Player, objectID uint32) (visible, gone bool) {
	pl.npcMu.Lock()
	defer pl.npcMu.Unlock()
	return pl.npcVisible != nil && pl.npcVisible[objectID], pl.npcGone[objectID]
}

// taskGoneAssert 逐只核簿记：back 里的应可见、不在 back 里的应摘着。
func taskGoneAssert(t *testing.T, copies []npcfeed.Spawn, pl *Player, back []string, what string) {
	t.Helper()
	for _, c := range copies {
		visible, gone := taskGoneState(pl, c.ObjectID)
		want := slices.ContainsFunc(back, func(id string) bool { return strings.EqualFold(id, c.ConfigID) })
		if visible != want || gone == want {
			t.Errorf("%s：%s 可见=%v 摘掉=%v", what, c.ConfigID, visible, gone)
		}
	}
}

// taskGoneObjectLines 一批帧里这几只 NPC 的注销 / 建档帧（"0E <名>" / "28 <名>"，保持先后）。
func taskGoneObjectLines(frames [][]byte, names map[uint32]string) []string {
	var out []string
	for _, frame := range frames {
		var op byte
		var id uint32
		switch {
		case frame[0] == 0x0E && len(frame) >= 5:
			op, id = frame[0], binary.LittleEndian.Uint32(frame[1:])
		case frame[0] == 0x28 && len(frame) >= 14:
			op, id = frame[0], binary.LittleEndian.Uint32(frame[10:])
		}
		if op == 0 || names[id] == "" {
			continue
		}
		out = append(out, fmt.Sprintf("%02X %s", op, names[id]))
	}
	return out
}

// taskGoneTo565 接上 1344、走完 564；玩家站在原位旁、五份拷贝和一只不相干的 NPC 都在视口簿记里
// （真机上玩家刚跟原位的赵子亟对话学轻功）。返回原位旁的站位与那只不相干的 NPC。
func taskGoneTo565(t *testing.T, s *Server, pl *Player, copies []npcfeed.Spawn) ([4]float64, npcfeed.Spawn) {
	t.Helper()
	other := npcfeed.Spawn{}
	for _, spawn := range s.sceneNPCCatalog(taskSpawnScene).spawns {
		if !npcGoneListed(taskGoneIDs, spawn.ConfigID) {
			other = spawn
			break
		}
	}
	if other.ObjectID == 0 {
		t.Fatal("场景里应有一只名单外的 NPC")
	}
	near := [4]float64{float64(copies[0].X) + 2, float64(copies[0].Y), float64(copies[0].Z), 0}
	pl.roleState.Position = near
	pl.npcMu.Lock()
	for _, c := range copies {
		pl.npcVisible[c.ObjectID] = true
	}
	pl.npcVisible[other.ObjectID] = true
	pl.npcMu.Unlock()
	completePreTasks(s, pl, 1344)
	if !s.acceptNPCTask(pl, 1344, "test") {
		t.Fatal("接取 1344 失败")
	}
	if !guideStepDone(s, pl, 1344) {
		t.Fatal("1344 步骤 564 未推进")
	}
	return near, other
}

// taskGoneToBook 接着把 565 记满（摘人）、跳房的圈进场，玩家站到半本秘籍旁。返回秘籍的摆放。
func taskGoneToBook(t *testing.T, s *Server, pl *Player, clock *time.Time, copies []npcfeed.Spawn) npcfeed.Spawn {
	t.Helper()
	taskGoneTo565(t, s, pl, copies)
	if !guideStepDone(s, pl, 1344) {
		t.Fatal("1344 步骤 565 未推进")
	}
	*clock = clock.Add(taskStepMarkDelay)
	s.CombatPump()
	if n := taskStepRingVisibleCount(s, pl); n != 3 {
		t.Fatalf("跳房的三个圈应已进场: %d", n)
	}
	book := taskResetSpawn(t, s, taskGatherBookID)
	pl.roleState.Position = [4]float64{float64(book.X) + 1, float64(book.Y), float64(book.Z), 0}
	return book
}

// 565 记满：m198 之后紧跟五份拷贝的注销帧；簿记划掉；视口对账（走远再走回）不加回；换场重建后
// 摘掉标记清空。
func TestNpcGoneScenarioTakesOriginal(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 53)
	copies := taskGoneCopies(t, s)
	names := taskGoneNames(copies)
	near, other := taskGoneTo565(t, s, pl, copies)
	names[other.ObjectID] = other.ConfigID // 名单外的也在视口里：不该被摘
	// 末了一份此刻不在玩家视口里（在视口半径外）：只摘眼前的。
	last := copies[len(copies)-1]
	copies = copies[:len(copies)-1]
	pl.npcMu.Lock()
	delete(pl.npcVisible, last.ObjectID)
	pl.npcMu.Unlock()
	// 玩家选中的正是原位那只（刚点它学的轻功）。
	pl.combat.mu.Lock()
	pl.combat.selected = uint64(copies[0].ObjectID) | uint64(copies[0].OwnerID)<<32
	pl.combat.mu.Unlock()
	*frames = nil
	if !guideStepDone(s, pl, 1344) {
		t.Fatal("1344 步骤 565 未推进")
	}
	lines := taskPropLines(t, s, pl, *frames, names)
	i := indexOf(lines, taskGoneScenarioLine)
	var want []string
	for _, c := range copies {
		want = append(want, "0E "+c.ConfigID)
	}
	if i < 0 || i+1+len(want)+2 > len(lines) || !slices.Equal(lines[i+1:i+1+len(want)], want) {
		t.Fatalf("m198 之后应紧跟 %d 份拷贝的注销帧: %v", len(want), lines)
	}
	if take := taskGoneObjectLines(*frames, names); !slices.Equal(take, want) {
		t.Fatalf("这一簇里只该有这几条注销 / 建档帧: %v", take)
	}
	// 摘掉后选中置空（官服 #7701–7702）。
	assertLines(t, lines[i+1+len(want):i+1+len(want)+2], []string{
		taskGatherPlayer + "LastObject=o:0/0}", taskGatherPlayer + "AutoSelectObject=o:0/0}",
	}, "摘人后清选中")
	pl.combat.mu.Lock()
	selected := pl.combat.selected
	pl.combat.mu.Unlock()
	if selected != 0 {
		t.Fatalf("清选中后镜像也应清掉: %x", selected)
	}
	taskGoneAssert(t, copies, pl, nil, "565 记满后眼前的都应摘掉")
	if visible, gone := taskGoneState(pl, last.ObjectID); visible || gone {
		t.Fatalf("不在视口里的不该摘也不该记: %s 可见=%v 摘掉=%v", last.ConfigID, visible, gone)
	}
	if visible, gone := taskGoneState(pl, other.ObjectID); !visible || gone {
		t.Fatalf("名单外的 NPC 不该摘: %s 可见=%v 摘掉=%v", other.ConfigID, visible, gone)
	}
	// 视口对账：走远再走回也不加回（官服原位要到 576 记满两秒后才有 NPC）；没摘的那份照常加回。
	t.Setenv("NINEYIN_NPC_RADIUS", "60")
	*frames = nil
	s.npcReconcile(pl, taskSpawnAway)
	s.npcReconcile(pl, near)
	if got := taskGoneObjectLines(*frames, names); !slices.Equal(got, []string{"28 " + last.ConfigID}) {
		t.Fatalf("视口对账不该把摘掉的 NPC 加回来（只该加回没摘的那份）: %v", got)
	}
	taskGoneAssert(t, copies, pl, nil, "对账之后摘掉的仍应摘着")
	// 换场：对象随进场重建，摘掉标记清空。
	s.sceneNPCEnter(pl, taskSpawnScene, near)
	pl.npcMu.Lock()
	gone := len(pl.npcGone)
	pl.npcMu.Unlock()
	if gone != 0 {
		t.Fatalf("换场后摘掉标记应清空: %d", gone)
	}
}

// 576 记满两秒后：只把 003033 先删后加地放回来（官服 447.2 秒只重发它），任务标记跟着补发；
// 另外四份仍摘着。
func TestNpcGoneRematerializeBringsOneBack(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 54)
	clock := taskStepClock(t)
	copies := taskGoneCopies(t, s)
	names := taskGoneNames(copies)
	book := taskGoneToBook(t, s, pl, clock, copies)
	*frames = nil
	taskTestClick(t, s, pl, book, 0, frames)
	if pl.taskGather == nil {
		t.Fatalf("点秘籍应起读条: %v", taskPropLines(t, s, pl, *frames, names))
	}
	*clock = clock.Add(taskGatherDelay)
	s.CombatPump()
	taskGoneAssert(t, copies, pl, nil, "576 记满两秒前五份都还摘着")
	*frames = nil
	*clock = clock.Add(taskGatherRematerialize)
	s.CombatPump()
	assertLines(t, taskPropLines(t, s, pl, *frames, names), []string{
		"0E " + taskGatherNextID, "28 " + taskGatherNextID,
	}, "加回 003033")
	// 任务标记跟着补发（摘的时候缓存清掉了）。
	next := taskResetSpawn(t, s, taskGatherNextID)
	mark := fmt.Sprintf("m209 15 obj(%x/%x) ", next.ObjectID, next.OwnerID)
	if !slices.ContainsFunc(taskMessageLines(t, *frames), func(line string) bool { return strings.HasPrefix(line, mark) }) {
		t.Fatalf("加回 003033 后应补发它的任务标记: %v", taskMessageLines(t, *frames))
	}
	taskGoneAssert(t, copies, pl, []string{taskGatherNextID}, "加回 003033 之后")
}

// 576 记满两秒后接任务：把还摘着的四份先删后加地放回来（官服接 1597 / 1345 后整批重发）；
// 都放回来之后不再重发（客户端对它持有的对象重发建档帧会叠一份）。
func TestNpcGoneAcceptBringsRestBack(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 55)
	clock := taskStepClock(t)
	copies := taskGoneCopies(t, s)
	names := taskGoneNames(copies)
	book := taskGoneToBook(t, s, pl, clock, copies)
	taskTestClick(t, s, pl, book, 0, frames)
	*clock = clock.Add(taskGatherDelay)
	s.CombatPump()
	*clock = clock.Add(taskGatherRematerialize)
	s.CombatPump()
	taskGoneAssert(t, copies, pl, []string{taskGatherNextID}, "两秒到点后只有 003033 回来")
	// 接下一张任务。
	completePreTasks(s, pl, 1348)
	*frames = nil
	if !s.acceptNPCTask(pl, 1348, "test") {
		t.Fatal("接取 1348 失败")
	}
	var want []string
	for _, op := range []string{"0E", "28"} {
		for _, c := range copies {
			if !strings.EqualFold(c.ConfigID, taskGatherNextID) {
				want = append(want, op+" "+c.ConfigID)
			}
		}
	}
	if got := taskGoneObjectLines(*frames, names); !slices.Equal(got, want) {
		t.Fatalf("接任务应把还摘着的四份先删后加: %v", got)
	}
	taskGoneAssert(t, copies, pl, taskGoneAll(copies), "接任务之后五份都应可见")
	// 没摘着的不再重发。
	*frames = nil
	var again [][]byte
	s.npcTaskLocked(pl, func() { again = s.npcGoneRespawnFrames(pl, nil) })
	if len(again) != 0 {
		t.Fatalf("没摘着的 NPC 不该再重发: %v", taskGoneObjectLines(again, names))
	}
}

// taskGoneAll 全部拷贝的配置号。
func taskGoneAll(copies []npcfeed.Spawn) []string {
	var out []string
	for _, c := range copies {
		out = append(out, c.ConfigID)
	}
	return out
}

// 摘掉之后不在视口里时指名重发：不发帧，只去掉摘掉标记，视口对账走近时把它加回来；其余的仍摘着。
// 选中的不是被摘的那只时不清选中。
func TestNpcGoneRespawnOutOfView(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 56)
	t.Setenv("NINEYIN_NPC_RADIUS", "20")
	copies := taskGoneCopies(t, s)
	names := taskGoneNames(copies)
	near, other := taskGoneTo565(t, s, pl, copies)
	pl.combat.mu.Lock()
	pl.combat.selected = uint64(other.ObjectID) | uint64(other.OwnerID)<<32 // 选中的是名单外那只
	pl.combat.mu.Unlock()
	var taken [][]byte
	s.npcTaskLocked(pl, func() {
		taken, _ = s.npcGoneTake(pl, taskStepScenarios[565].hides)
		taken = append(taken, s.npcGoneClearSelectFrames(pl, nil)...)
	})
	if got := taskGoneObjectLines(taken, names); len(got) != len(copies) {
		t.Fatalf("摘人应发 %d 条注销帧: %v", len(copies), got)
	}
	if len(taken) != len(copies) {
		t.Fatalf("选中的不是被摘的那只时不该清选中: %v", taskPropLines(t, s, pl, taken, names))
	}
	pl.roleState.Position = taskSpawnAway // 走远
	var respawn [][]byte
	s.npcTaskLocked(pl, func() { respawn = s.npcGoneRespawnFrames(pl, []string{taskGatherNextID}) })
	if len(respawn) != 0 {
		t.Fatalf("不在视口里的不该发帧: %v", taskGoneObjectLines(respawn, names))
	}
	for _, c := range copies {
		_, gone := taskGoneState(pl, c.ObjectID)
		if want := !strings.EqualFold(c.ConfigID, taskGatherNextID); gone != want {
			t.Errorf("走远后指名重发 %s：摘掉=%v（应 %v）", c.ConfigID, gone, want)
		}
	}
	// 走回原位：对账把 003033 加回来，另外四份不加。
	pl.roleState.Position = near
	*frames = nil
	s.npcReconcile(pl, near)
	if got := taskGoneObjectLines(*frames, names); !slices.Equal(got, []string{"28 " + taskGatherNextID}) {
		t.Fatalf("走回原位对账只应加回 003033: %v", got)
	}
	taskGoneAssert(t, copies, pl, []string{taskGatherNextID}, "走回原位之后")
}
