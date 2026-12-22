package fssoloworld

// taskmarks_test.go 引导标记（taskmarks.go）：1341 接任务那一拍圈（museborn_ydtx_2a）与箭头
//（museborn_ydtx_2）进场，不算这一步的怪；影像在播不进；打手死后换到 518：圈与箭头发 0x0E
// 注销，指着迟谷的箭头（museborn_ydtx_3）跟着迟谷进场；迟谷死后任务完成全撤。
//
// 没有刷怪会话的步骤（交互步 1344 的 576）：跳房的三个圈 museborn_ydtx_12a 在步骤成为当前步
// 3.7 秒后进场（官服 m198 #7660 → #7743–7745），记满后注销（#7971–7973）。

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// taskSpawnMarkOf 会话里配置号是 configID 的引导标记（没进场返回 false）。
func taskSpawnMarkOf(s *Server, ss *taskSpawnSession, configID string) (npcfeed.Spawn, bool) {
	for _, id := range ss.marks {
		if spawn, ok := s.dynamic.spawnOf(taskSpawnScene, id); ok && strings.EqualFold(spawn.ConfigID, configID) {
			return spawn, true
		}
	}
	return npcfeed.Spawn{}, false
}

// markPropFrame 这个对象的第一条 0x2D 属性帧里带 text 串的下标（没有返回 -1）。
func markPropFrame(frames [][]byte, spawn npcfeed.Spawn, text string) int {
	for i, frame := range frames {
		if len(frame) > 7 && frame[0] == 0x2D && binary.LittleEndian.Uint32(frame[3:]) == spawn.ObjectID &&
			bytes.Contains(frame, []byte(text)) {
			return i
		}
	}
	return -1
}

// mark0x28Props 建档帧（0x28）官服值对段的摘要：从 CollideRadius 到 HitHPRatio，按序写成
// Name=Value（字符串去 NUL、浮点 %g）；头行追加块（本仓扩展）不收。
func mark0x28Props(t *testing.T, frame []byte) []string {
	t.Helper()
	if len(frame) < 72 || frame[0] != 0x28 {
		t.Fatalf("不是建档帧: len=%d op=%#x", len(frame), frame[0])
	}
	body := frame[10:]
	rest := body[62:]
	var out []string
	for i := 0; i < int(binary.LittleEndian.Uint16(body[60:])); i++ {
		entry, ok := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(rest)))
		if !ok {
			t.Fatalf("值对 %d 的索引 %d 不在表里", i, binary.LittleEndian.Uint16(rest))
		}
		rest = rest[2:]
		var val string
		switch entry.Type {
		case clientdata.WireByte:
			val = strconv.Itoa(int(rest[0]))
			rest = rest[1:]
		case clientdata.WireWord:
			val = strconv.Itoa(int(binary.LittleEndian.Uint16(rest)))
			rest = rest[2:]
		case clientdata.WireInt32:
			val = strconv.Itoa(int(int32(binary.LittleEndian.Uint32(rest))))
			rest = rest[4:]
		case clientdata.WireFloat32:
			val = fmt.Sprintf("%g", math.Float32frombits(binary.LittleEndian.Uint32(rest)))
			rest = rest[4:]
		case clientdata.WireString:
			n := int(binary.LittleEndian.Uint32(rest))
			rest = rest[4:]
			val = strings.TrimRight(string(rest[:n]), "\x00")
			rest = rest[n:]
		default:
			t.Fatalf("%s：线型 %d 不解", entry.Name, entry.Type)
		}
		out = append(out, entry.Name+"="+val)
		if entry.Name == "HitHPRatio" {
			break
		}
	}
	return out
}

// mark0x28Yaw 建档帧变换块里的朝向（第 4 个浮点）。
func mark0x28Yaw(frame []byte) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(frame[10+20:]))
}

func TestTaskSpawnGuideMarks(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 46)
	taskSpawnAccept1341(t, s, pl)
	ss := pl.taskSpawns[1341]
	if ss == nil || ss.step != 522 {
		t.Fatalf("接取后应停在 522: %+v", ss)
	}
	ring, ok := taskSpawnMarkOf(s, ss, "museborn_ydtx_2a")
	if !ok {
		t.Fatal("圈 museborn_ydtx_2a 没进场")
	}
	arrow, ok := taskSpawnMarkOf(s, ss, "museborn_ydtx_2")
	if !ok {
		t.Fatal("箭头 museborn_ydtx_2 没进场")
	}
	if len(ss.marks) != 2 {
		t.Fatalf("522 的引导标记应是圈与箭头两个: %+v", ss.marks)
	}
	// 杀怪步的标记只归会话：不另排步骤标记（不然 3.7 秒后会再建一份）。
	if len(pl.taskStepMarks) != 0 {
		t.Fatalf("杀怪步的标记不该再进步骤标记: %+v", pl.taskStepMarks)
	}
	// 圈在触发器圆心（官服 #2906：172.0, 6.2, -124.0）；箭头的摆放缩放 2.2、朝向 1.075（官服 S#2901）。
	if math.Abs(float64(ring.X)-172) > 0.001 || math.Abs(float64(ring.Y)-6.2) > 0.001 || math.Abs(float64(ring.Z)+124) > 0.001 {
		t.Errorf("圈应刷在触发器圆心 (172, 6.2, -124): (%.3f, %.3f, %.3f)", ring.X, ring.Y, ring.Z)
	}
	if arrow.Scale != [3]float32{2.2, 2.2, 2.2} || math.Abs(float64(arrow.Orient)-1.075) > 0.001 {
		t.Errorf("箭头的缩放 / 朝向 = %v / %g，官服是 2.2 / 1.075", arrow.Scale, arrow.Orient)
	}
	if math.Abs(float64(arrow.X)-185.952) > 0.001 || math.Abs(float64(arrow.Z)+113.892) > 0.001 {
		t.Errorf("箭头应刷在摆点 (185.952, 5.458, -113.892): (%.3f, %.3f, %.3f)", arrow.X, arrow.Y, arrow.Z)
	}
	// 物化帧各一条。缩放写在建档帧里（官服 #3717 那一族：Resource 之后 Scale、CollideRadius＝
	// 0.5×缩放），不另发缩放帧；圈没有摆放缩放，不带 Scale、也不发缩放帧。
	arrowAt, ringAt := taskSpawnFrameIndex(*frames, arrow, 0x28), taskSpawnFrameIndex(*frames, ring, 0x28)
	if arrowAt < 0 || ringAt < 0 {
		t.Fatalf("圈与箭头应各物化一条: 箭头=%d 圈=%d ops=% x", arrowAt, ringAt, opOf(*frames))
	}
	arrowProps, ringProps := mark0x28Props(t, (*frames)[arrowAt]), mark0x28Props(t, (*frames)[ringAt])
	if at := indexOf(arrowProps, "Resource=npc\\itemnpc057djyd"); at < 0 || at+1 >= len(arrowProps) ||
		arrowProps[at+1] != "Scale=2.200,2.200,2.200" {
		t.Errorf("箭头的建档帧应在 Resource 之后带 Scale: %v", arrowProps)
	}
	if !slices.Contains(arrowProps, "CollideRadius=1.1") {
		t.Errorf("箭头的碰撞体应是 0.5×2.2＝1.1（官服同值）: %v", arrowProps)
	}
	if scaleAt := markPropFrame(*frames, arrow, "2.200,2.200,2.200"); scaleAt >= 0 {
		t.Errorf("缩放已在建档帧里，箭头不该再发缩放帧: %d", scaleAt)
	}
	if scaleAt := markPropFrame(*frames, ring, ","); scaleAt >= 0 {
		t.Errorf("圈没有摆放缩放，不该发缩放帧: %d", scaleAt)
	}
	if slices.Contains(ringProps, "Scale=1.000,1.000,1.000") {
		t.Errorf("没缩放的圈不该带 Scale: %v", ringProps)
	}
	pl.npcMu.Lock()
	seen := pl.npcVisible[ring.ObjectID] && pl.npcVisible[arrow.ObjectID]
	pl.npcMu.Unlock()
	if !seen {
		t.Errorf("引导标记应进视口簿记")
	}
	// 不算这一步的怪：还没刷怪；也不在「任务刷怪生成的」那一族里（主动索敌按它找）。
	if ss.spawned || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("接取后不该刷怪: spawned=%t monsters=%+v", ss.spawned, taskSpawnMonsters(s, pl))
	}
	for _, spawn := range s.dynamic.taskSpawnsOf(persistKey(pl.Conn1, pl.Conn2), taskSpawnScene) {
		if spawn.ConfigID == ring.ConfigID || spawn.ConfigID == arrow.ConfigID {
			t.Errorf("引导标记不该标成任务刷怪生成的: %s", spawn.ConfigID)
		}
	}

	// 在触发器里停下 → 打手出来；圈与箭头还在、不重复进场。
	taskSpawnStand(t, s, pl, taskSpawnThugSpot)
	monsters := taskSpawnMonsters(s, pl)
	if len(monsters) != 1 || monsters[0].ConfigID != taskSpawnThugID {
		t.Fatalf("停下后应刷一只打手: %+v", monsters)
	}
	if len(ss.marks) != 2 {
		t.Fatalf("出怪后引导标记应还是两个: %+v", ss.marks)
	}
	// 再对账一次（任务状态变了都会走到这里）：不重复进场、不重复物化。
	*frames = nil
	s.npcTaskLocked(pl, func() { s.taskSpawnSync(pl) })
	if len(ss.marks) != 2 || taskSpawnFrameCount(*frames, ring, 0x28)+taskSpawnFrameCount(*frames, arrow, 0x28) != 0 {
		t.Fatalf("再对账不该重复进场: 标记=%+v ops=% x", ss.marks, opOf(*frames))
	}

	// 杀掉打手 → 换到 518：圈与箭头发 0x0E 注销（官服 #3942），指着迟谷的箭头跟着迟谷进场
	//（官服 #3981 与迟谷 #3980 同一批）。
	*frames = nil
	killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, monsters[0]))
	ss = pl.taskSpawns[1341]
	if ss == nil || ss.step != 518 {
		t.Fatalf("打手杀完应换到 518: %+v", ss)
	}
	if n := taskSpawnFrameCount(*frames, ring, 0x0E) + taskSpawnFrameCount(*frames, arrow, 0x0E); n != 2 {
		t.Errorf("换步时圈与箭头应各发一条 0x0E: %d ops=% x", n, opOf(*frames))
	}
	if _, ok := taskSpawnMarkOf(s, ss, "museborn_ydtx_2a"); ok {
		t.Errorf("换步后圈不该还在")
	}
	bossArrow, ok := taskSpawnMarkOf(s, ss, "museborn_ydtx_3")
	if !ok {
		t.Fatal("518 的箭头 museborn_ydtx_3 应跟着迟谷进场")
	}
	if math.Abs(float64(bossArrow.X)-171.578) > 0.001 || math.Abs(float64(bossArrow.Z)+114.392) > 0.001 {
		t.Errorf("迟谷的箭头应刷在摆点 (171.578, -114.392): (%.3f, %.3f)", bossArrow.X, bossArrow.Z)
	}
	if taskSpawnFrameCount(*frames, bossArrow, 0x28) != 1 {
		t.Errorf("迟谷的箭头应物化一条: ops=% x", opOf(*frames))
	}
	live := taskSpawnLiveMonsters(s, pl)
	if len(live) != 1 || live[0].ConfigID != taskSpawnBossID {
		t.Fatalf("518 的真怪只有迟谷（引导标记不算）: %+v", live)
	}

	// 迟谷死后 1341 完成：会话撤，箭头注销。
	*frames = nil
	killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, live[0]))
	if len(pl.taskSpawns) != 0 {
		t.Fatalf("1341 完成后会话应撤: %+v", pl.taskSpawns)
	}
	if n := taskSpawnFrameCount(*frames, bossArrow, 0x0E); n != 1 {
		t.Errorf("任务完成时迟谷的箭头应注销: 0x0E=%d ops=% x", n, opOf(*frames))
	}
}

// 引导标记与怪同一道闸：任务影像在播不进场，影像收尾对账时进场。
func TestTaskSpawnGuideMarksWaitForMovie(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 47)
	completePreTasks(s, pl, 1341)
	s.npcTaskLocked(pl, func() { s.npcTaskStartMovie(pl, taskdata.Task{ID: 1341, AcceptMovie: 474}) })
	if !s.acceptNPCTask(pl, 1341, "test") {
		t.Fatal("接取 1341 失败")
	}
	ss := pl.taskSpawns[1341]
	if ss == nil || len(ss.marks) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("影像期间不该进场: %+v monsters=%+v", ss, taskSpawnMonsters(s, pl))
	}
	*frames = nil
	s.handleMovieMsg(pl, customMsg(806, customInt(474)), 806)
	if len(ss.marks) != 2 {
		t.Fatalf("影像结束后圈与箭头应进场: %+v", ss.marks)
	}
	arrow, ok := taskSpawnMarkOf(s, ss, "museborn_ydtx_2")
	at := taskSpawnFrameIndex(*frames, arrow, 0x28)
	if !ok || at < 0 || !slices.Contains(mark0x28Props(t, (*frames)[at]), "Scale=2.200,2.200,2.200") {
		t.Errorf("影像结束后箭头应带缩放（在建档帧里）进场: ops=% x", opOf(*frames))
	}
}

// ---- 没有刷怪会话的步骤的标记（576 跳房的三个圈）----

const taskStepRingID = "museborn_ydtx_12a"

// 步骤标记只认「非杀怪步上的特效对象行」：杀怪步的归刷怪会话；采集 / 护送步的物件、不可打的
// 战斗行都不是特效，不建。
func TestTaskStepMarkRow(t *testing.T) {
	row := func(stepType int, script string, tpl map[string]string) npcfeed.TaskSpawn {
		return npcfeed.TaskSpawn{Spawn: npcfeed.Spawn{Script: script, Template: tpl}, StepType: stepType}
	}
	effect := map[string]string{"NpcType": "202"}
	cases := []struct {
		name string
		ts   npcfeed.TaskSpawn
		want bool
	}{
		{"576 跳房的圈", row(3, "CommonNpc", effect), true},
		{"522 杀怪步的圈（归会话）", row(npcfeed.TaskSubTypeHunter, "CommonNpc", effect), false},
		{"采集步的采集物", row(2, "GatherNpc", map[string]string{"NpcType": "153"}), false},
		{"护送步的 NPC", row(4, "CommonNpc", map[string]string{"NpcType": "166"}), false},
		{"不可打的战斗行", row(3, "AttackNpc", map[string]string{"NpcType": "202", "CantBeAttack": "1"}), false},
		{"可打的怪", row(3, "AttackNpc", effect), false},
	}
	for _, tc := range cases {
		if got := taskStepMarkRow(tc.ts); got != tc.want {
			t.Errorf("%s：步骤标记 = %t，want %t", tc.name, got, tc.want)
		}
	}
}

// taskStepRingVisibleCount 玩家视口里跳房圈的数量。
func taskStepRingVisibleCount(s *Server, pl *Player) int {
	n := 0
	pl.npcMu.Lock()
	defer pl.npcMu.Unlock()
	for id := range pl.npcVisible {
		if spawn, ok := s.dynamic.spawnOf(taskSpawnScene, id); ok && strings.EqualFold(spawn.ConfigID, taskStepRingID) {
			n++
		}
	}
	return n
}

// taskStepClock 固定战斗时钟（s.after 排的事件自己拨、自己泵）。
func taskStepClock(t *testing.T) *time.Time {
	t.Helper()
	clock := time.Unix(1_700_000_000, 0)
	prevNow := combatNow
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prevNow })
	return &clock
}

// taskStepTo576 1344 走到 576（学轻功那一步 565 记满之后；官服此时发 m198）。返回 576 的标记组。
func taskStepTo576(t *testing.T, s *Server, pl *Player) *taskStepMark {
	t.Helper()
	completePreTasks(s, pl, 1344)
	if !s.acceptNPCTask(pl, 1344, "test") {
		t.Fatal("接取 1344 失败")
	}
	if !guideStepDone(s, pl, 1344) || !guideStepDone(s, pl, 1344) {
		t.Fatal("1344 没走到 576")
	}
	if track := pl.roleState.TaskTrackOf(1344); track == nil || track.Step != 3 {
		t.Fatalf("565 之后应在 576: %+v", track)
	}
	m := pl.taskStepMarks[576]
	if m == nil || m.scene != taskSpawnScene || len(m.ids) != 0 || !m.pending {
		t.Fatalf("576 成为当前步应排延时进场、还没进: %+v", m)
	}
	if pl.taskSpawns[1344] != nil {
		t.Fatalf("交互步不该有刷怪会话: %+v", pl.taskSpawns)
	}
	return m
}

// 576 的三个圈：成为当前步 3.7 秒后进场（官服 m198 #7660 → #7743–7745），建档帧与官服逐属性
// 同形（朝向 -1 归一、RotatePara 取摆放原文、没有 CursorShape、没有 Scale）；不算这一步的怪；
// 再对账不重复；记满后 0x0E 注销（官服 #7971–7973）。
func TestTaskStepMarksRoofRings(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 48)
	clock := taskStepClock(t)
	m := taskStepTo576(t, s, pl)
	s.CombatPump() // 延时从这一拍起算：此刻不进
	if n := taskStepRingVisibleCount(s, pl); n != 0 {
		t.Fatalf("延时没到不该进场: %d", n)
	}
	*clock = clock.Add(taskStepMarkDelay - 100*time.Millisecond)
	s.CombatPump()
	if n := taskStepRingVisibleCount(s, pl); n != 0 || len(m.ids) != 0 || !m.pending {
		t.Fatalf("3.6 秒还不该进场: %d %+v", n, m)
	}
	*clock = clock.Add(100 * time.Millisecond)
	*frames = nil
	s.CombatPump()
	if n := taskStepRingVisibleCount(s, pl); n != 3 || len(m.ids) != 3 || m.pending {
		t.Fatalf("3.7 秒三个圈应进场: %d %+v ops=% x", n, m, opOf(*frames))
	}
	// 官服 #7743–7745：三个摆点（文件序），建档值对逐属性同形。
	want := []string{
		"CollideRadius=0.5", "State=stand", "Type=4", `Resource=npc\itemnpc057qgyd`, "RotatePara=0.0,-1,0.0",
		"ConfigID=museborn_ydtx_12a", `Photo=icon\monster\fbboss00169.png`, "NpcType=202", "ActionSpeed=1",
		"Level=1", "BossLevel=1", "IDCard=null,null,null,null,null", "BornAction=stand", "WeaponMode=hand_0",
		"HPRatio=100", "ParryRatio=100", "HitHPRatio=100",
	}
	spots := [][2]float32{{23.707, -114.015}, {21.894, -117.382}, {20.07, -114.327}}
	for i, id := range m.ids {
		spawn, ok := s.dynamic.spawnOf(taskSpawnScene, id)
		at := taskSpawnFrameIndex(*frames, spawn, 0x28)
		if !ok || !strings.EqualFold(spawn.ConfigID, taskStepRingID) || at < 0 {
			t.Fatalf("圈 %d 不在场或没物化: ok=%t at=%d ops=% x", i, ok, at, opOf(*frames))
		}
		if math.Abs(float64(spawn.X-spots[i][0])) > 0.001 || math.Abs(float64(spawn.Z-spots[i][1])) > 0.001 {
			t.Errorf("圈 %d 应刷在摆点 (%v, %v): (%.3f, %.3f)", i, spots[i][0], spots[i][1], spawn.X, spawn.Z)
		}
		if yaw := mark0x28Yaw((*frames)[at]); math.Abs(float64(yaw)-5.2831855) > 1e-5 {
			t.Errorf("圈 %d 的朝向 -1 应归一成 5.2831855: %v", i, yaw)
		}
		assertLines(t, mark0x28Props(t, (*frames)[at]), want, fmt.Sprintf("圈 %d 的建档帧", i))
		if taskSpawnFrameCount(*frames, spawn, 0x28) != 1 {
			t.Errorf("圈 %d 应只物化一条", i)
		}
	}
	if len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("三个圈不算这一步的怪: %+v", taskSpawnMonsters(s, pl))
	}
	for _, spawn := range s.dynamic.taskSpawnsOf(persistKey(pl.Conn1, pl.Conn2), taskSpawnScene) {
		if strings.EqualFold(spawn.ConfigID, taskStepRingID) {
			t.Errorf("三个圈不该标成任务刷怪生成的")
		}
	}
	// 再对账一次：不重复进场、不重复物化；过了 3.7 秒的定时器也不再有动作。
	*frames = nil
	s.npcTaskLocked(pl, func() { s.taskSpawnSync(pl) })
	*clock = clock.Add(taskStepMarkDelay)
	s.CombatPump()
	if len(m.ids) != 3 || taskStepRingVisibleCount(s, pl) != 3 || taskSpawnFrameCount(*frames, spawnOf0(s, m.ids[0]), 0x28) != 0 {
		t.Fatalf("再对账不该重复进场: ids=%v 视口=%d ops=% x", m.ids, taskStepRingVisibleCount(s, pl), opOf(*frames))
	}
	// 576 记满（拾取读条到点走同一条路）：三圈各发一条 0x0E、登记撤掉。
	*frames = nil
	if !guideStepDone(s, pl, 1344) {
		t.Fatal("576 未推进")
	}
	for _, id := range m.ids {
		if taskSpawnFrameCount(*frames, spawnOf0(s, id), 0x0E) != 1 {
			t.Errorf("记满后圈 %X 应注销: ops=% x", id, opOf(*frames))
		}
	}
	if _, ok := pl.taskStepMarks[576]; ok || taskStepRingVisibleCount(s, pl) != 0 {
		t.Fatalf("记满后 576 的标记应撤净: marks=%+v 视口=%d", pl.taskStepMarks, taskStepRingVisibleCount(s, pl))
	}
}

func spawnOf0(s *Server, id uint32) npcfeed.Spawn {
	spawn, _ := s.dynamic.spawnOf(taskSpawnScene, id)
	return spawn
}

// 延时没到步骤就过了（占位推进 / 作废）：圈不进场、定时器到点也不再进。
func TestTaskStepMarksGoneBeforeDelay(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 49)
	clock := taskStepClock(t)
	taskStepTo576(t, s, pl)
	*clock = clock.Add(time.Second)
	s.CombatPump()
	*frames = nil
	if !guideStepDone(s, pl, 1344) {
		t.Fatal("576 未推进")
	}
	if _, ok := pl.taskStepMarks[576]; ok {
		t.Fatalf("步骤过了应撤掉标记组: %+v", pl.taskStepMarks)
	}
	before := len(*frames)
	*clock = clock.Add(taskStepMarkDelay)
	s.CombatPump()
	if taskStepRingVisibleCount(s, pl) != 0 || slices.Contains(opOf((*frames)[before:]), byte(0x28)) {
		t.Fatalf("步骤过了圈不该进场: 视口=%d ops=% x", taskStepRingVisibleCount(s, pl), opOf((*frames)[before:]))
	}
}

// 任务影像在播：到点不进；影像收尾的对账重排，再过 3.7 秒进场。切图：在场的圈发 0x0E、登记清空。
func TestTaskStepMarksWaitForMovieAndAbort(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 50)
	clock := taskStepClock(t)
	m := taskStepTo576(t, s, pl)
	s.npcTaskLocked(pl, func() { pl.taskMovie = &taskMovieState{movie: 473} })
	*clock = clock.Add(taskStepMarkDelay)
	s.CombatPump()
	if len(m.ids) != 0 || taskStepRingVisibleCount(s, pl) != 0 || m.pending {
		t.Fatalf("影像在播到点不该进场: %+v 视口=%d", m, taskStepRingVisibleCount(s, pl))
	}
	// 影像还在播：对账也不重排。
	s.npcTaskLocked(pl, func() { s.taskSpawnSync(pl) })
	if m.pending {
		t.Fatalf("影像在播对账不该重排: %+v", m)
	}
	// 影像收尾的对账：重排延时；这期间再对账不重排（排着的不重排）。
	s.npcTaskLocked(pl, func() {
		pl.taskMovie = nil
		s.taskSpawnSync(pl)
	})
	if !m.pending {
		t.Fatalf("影像收尾应重排延时进场: %+v", m)
	}
	first := *clock
	s.npcTaskLocked(pl, func() { s.taskSpawnSync(pl) })
	*clock = first.Add(taskStepMarkDelay)
	*frames = nil
	s.CombatPump()
	if taskStepRingVisibleCount(s, pl) != 3 {
		t.Fatalf("影像结束后 3.7 秒三个圈应进场: %d ops=% x", taskStepRingVisibleCount(s, pl), opOf(*frames))
	}
	// 切图前作废：三圈各一条 0x0E，登记清空。
	var rings []npcfeed.Spawn
	for _, id := range m.ids {
		rings = append(rings, spawnOf0(s, id))
	}
	*frames = nil
	s.taskSpawnAbort(pl)
	if len(pl.taskStepMarks) != 0 || taskStepRingVisibleCount(s, pl) != 0 {
		t.Fatalf("切图应撤净: marks=%+v 视口=%d", pl.taskStepMarks, taskStepRingVisibleCount(s, pl))
	}
	for _, ring := range rings {
		if taskSpawnFrameCount(*frames, ring, 0x0E) != 1 {
			t.Errorf("切图时圈 %X 应注销: ops=% x", ring.ObjectID, opOf(*frames))
		}
	}
}
