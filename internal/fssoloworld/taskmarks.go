package fssoloworld

// taskmarks.go 引导标记：任务摆放里非战斗类的那几行（模板 CommonNpc、NpcType 202 的特效对象）
// 既是区域触发器，本身也是要建出来给玩家看的特效——官服把这一行一并物化：
//
//	522（1341）  接任务那一拍圈 museborn_ydtx_2a（172.0, 6.2, -124.0，itemnpc057_tg2）与箭头
//	             museborn_ydtx_2（185.95, 5.46, -113.89，缩放 2.2、朝向 1.075）建档（完整引导-女
//	             151.1 秒 #2901 同批属性、#2906 建档帧），打手死后 212.2 秒注销（#3942）——对象号
//	             随后给迟谷复用（#3980）。
//	518 / 520    迟谷 / 韩枫刷出来那一拍，指着它们的箭头 museborn_ydtx_3 / _9 同批建档
//	             （214.1 秒 #3981、402.1 秒 S#6551）。
//	523（1343）  灭火圈 museborn_ydtx_8a（103.2, 16.1, -121.9）与燃烧的房子同批建档（#6407，
//	             房子在前）、火灭那一拍同批撤（#6525）——归脚本步，随房子走（taskprop.go）。
//	576（1344）  跳房的三个圈 museborn_ydtx_12a ×3：剧本 m198（#7660，425.5 秒）之后 3.7 秒
//	             建档（#7743–7745，429.2 秒），拾取记满（m24 task_ok #7962）后摘标记
//	             （m209 #7944–7946）、注销（#7971–7973）——交互步没有刷怪会话，归「步骤标记」
//	             （Player.taskStepMarks）。
//
// 缩放写在建档帧里（npcfeed Frame0x28：Resource 之后 Scale、CollideRadius 跟着放大，官服箭头
// 2.45 倍 → 1.225）。只对本人物化，不打不挨打、不算这一步的怪（重刷与「真怪在场」都不看
// 它们）；步骤过了 / 切图 / 下线发 0x0E 注销。

import (
	"fmt"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// taskMarkRow 这一行任务摆放是不是引导标记：不可打、非战斗类（区域触发器那一行本身要物化成
// 的特效对象；taskSpawnPlanOf 认触发器的是同两个条件）。
func taskMarkRow(ts npcfeed.TaskSpawn) bool {
	return !attackable(ts.Spawn) && !combatClass(ts.Script)
}

// taskMarksSpawn 一组引导标记进场：按摆放逐个生成；建档帧官服开关关着（帧里不带 Scale）时
// 摆放缩放不是 1 的紧跟一帧 0x2D Scale。刷不出来的留痕跳过，下一次对账再试。调用方持 taskMu。
func (s *Server) taskMarksSpawn(pl *Player, step int, scene string, marks []npcfeed.Spawn) []uint32 {
	var ids []uint32
	for _, spawn := range marks {
		id, err := s.taskSpawnObject(pl, spawn, false)
		if err != nil {
			s.trace("task spawn: 步骤 %d 生成引导标记 %s 失败 client=%d: %v", step, spawn.ConfigID, pl.Conn1, err)
			continue
		}
		ids = append(ids, id)
		if npcfeed.OfficialFrameOn() || spawn.Scale == [3]float32{1, 1, 1} {
			continue
		}
		spawn, _ = s.dynamic.spawnOf(scene, id) // 对象号 / 拥有者号已定
		frame, err := entergen.ServerAllPropFrame([]entergen.AllPropEntry{{
			ObjectID: spawn.ObjectID, OwnerID: spawn.OwnerID,
			Props: []entergen.IndexedProperty{entergen.NamedProperty("Scale", entergen.StringValue(
				fmt.Sprintf("%.3f,%.3f,%.3f", spawn.Scale[0], spawn.Scale[1], spawn.Scale[2])))},
		}})
		switch {
		case err != nil:
			s.trace("task spawn: 引导标记 %s 的缩放帧编码失败 client=%d: %v", spawn.ConfigID, pl.Conn1, err)
		case frame != nil:
			s.sendToClient(pl, frame)
		}
	}
	if len(ids) > 0 {
		s.trace("task spawn: 步骤 %d 引导标记 %d 个进场 client=%d", step, len(ids), pl.Conn1)
	}
	return ids
}

// taskSpawnMarks 杀怪步会话的引导标记进场（方案里的 marks：圈与箭头，跟着怪那一批）。
func (s *Server) taskSpawnMarks(pl *Player, ss *taskSpawnSession) []uint32 {
	return s.taskMarksSpawn(pl, ss.step, ss.scene, ss.plan.marks)
}

// ---- 脚本步的标记（随房子）----

// taskPropMarkRows 脚本步摆放里的引导标记行（物件那一行除外）：523 的灭火圈。
func (s *Server) taskPropMarkRows(scene string, index int, script taskPropStep) []npcfeed.Spawn {
	var marks []npcfeed.Spawn
	for _, ts := range s.sceneNPCCatalog(scene).taskSpawnsFor(index) {
		if ts.StepType == npcfeed.TaskSubTypeHunter && !strings.EqualFold(ts.ConfigID, script.prop) && taskMarkRow(ts) {
			marks = append(marks, ts.Spawn)
		}
	}
	return marks
}

// taskPropMarkRelease 撤脚本步的引导标记（与房子同批：官服 #6525 / #6526）。
func (s *Server) taskPropMarkRelease(pl *Player, index int) {
	for _, id := range pl.taskPropMarks[index] {
		s.releaseDynamic(id, true)
	}
	delete(pl.taskPropMarks, index)
}

// ---- 没有刷怪会话的步骤的标记 ----

// taskStepMarkDelay 步骤标记在步骤成为当前步之后多久进场（官服 576：剧本 m198 #7660 425.5 秒
// → 三圈 #7743–7745 429.2 秒；杀怪步的标记与怪同批、没有这一段）。
const taskStepMarkDelay = 3700 * time.Millisecond

// taskStepMark 一步的引导标记组（Player.taskStepMarks；键＝步骤域行号）。
type taskStepMark struct {
	scene   string
	pending bool     // 延时定时器还挂着
	ids     []uint32 // 已进场的
}

// taskStepMarkRow 这一行摆放是不是「步骤标记」：非杀怪步、不可打、非战斗类，并且是特效对象
// （模板 NpcType 202——官服的引导箭头 / 圈都是这一类）。采集步（全树 4,857 行）、护送步的物件
// 不是特效，不归这里：那些另有自己的玩法，不建出来又撤。
func taskStepMarkRow(ts npcfeed.TaskSpawn) bool {
	return ts.StepType != npcfeed.TaskSubTypeHunter && taskMarkRow(ts) &&
		strings.TrimSpace(ts.Spawn.Template["NpcType"]) == "202"
}

// taskStepMarksOf 挂在 step 上的步骤标记行（杀怪步的归刷怪会话、脚本步的随物件）。
func (s *Server) taskStepMarksOf(scene string, step int) []npcfeed.Spawn {
	var marks []npcfeed.Spawn
	for _, ts := range s.sceneNPCCatalog(scene).taskSpawnsFor(step) {
		if taskStepMarkRow(ts) {
			marks = append(marks, ts.Spawn)
		}
	}
	return marks
}

// taskStepCurrent step 是不是玩家某个引导任务的当前步（还没记满）。不看 taskSpawnWants——那张表
// 只管杀怪步放没放开真刷怪（1344 没有杀怪步、不在表里，跳房的圈照出）。
func (s *Server) taskStepCurrent(pl *Player, step int) bool {
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return false
	}
	for _, id := range taskTrackIDs(pl) {
		task, track, st, ok := npcTaskCurrent(catalog, pl, id)
		if ok && task.IsGuide && st.Index == step && !npcTaskStepDone(track, st) {
			return true
		}
	}
	return false
}

// taskStepMarksSync 步骤标记的对账（taskSpawnSync 里；调用方持 taskMu、在事件循环上）：当前步
// 挂着标记行的排延时进场（排着的不重排），步骤过了 / 换场的注销。任务影像在播不进场，影像
// 收尾的对账再排。
func (s *Server) taskStepMarksSync(pl *Player, scene string) {
	keep := map[int]bool{}
	if scene != "" && s.npcEntered(pl) && taskSpawnEnabled() {
		if catalog := s.npcTaskCatalogOf(); catalog != nil {
			for _, id := range taskTrackIDs(pl) {
				_, _, step, ok := npcTaskCurrent(catalog, pl, id)
				if !ok || !s.taskStepCurrent(pl, step.Index) {
					continue
				}
				if len(s.taskStepMarksOf(scene, step.Index)) == 0 {
					continue
				}
				keep[step.Index] = true
				if m := pl.taskStepMarks[step.Index]; m != nil && m.scene != scene {
					s.taskStepMarkRelease(pl, step.Index)
					delete(pl.taskStepMarks, step.Index)
				}
				m := pl.taskStepMarks[step.Index]
				if m == nil {
					m = &taskStepMark{scene: scene}
					if pl.taskStepMarks == nil {
						pl.taskStepMarks = map[int]*taskStepMark{}
					}
					pl.taskStepMarks[step.Index] = m
				}
				if pl.taskMovie == nil && len(m.ids) == 0 && !m.pending {
					m.pending = true
					s.after(taskStepMarkDelay, func() { s.taskStepMarkFire(pl, step.Index, m) })
				}
			}
		}
	}
	for index := range pl.taskStepMarks {
		if !keep[index] {
			s.taskStepMarkRelease(pl, index)
			delete(pl.taskStepMarks, index)
		}
	}
}

// taskStepMarkFire 延时到点：这一步还是当前步、人还在这个场景才生成；不在的留给下一次对账。
func (s *Server) taskStepMarkFire(pl *Player, step int, m *taskStepMark) {
	s.npcTaskLocked(pl, func() {
		if pl.taskStepMarks[step] != m {
			return // 已撤（步骤过了 / 切图 / 下线）
		}
		m.pending = false
		if len(m.ids) > 0 || pl.taskMovie != nil || pl.State != PlOnline || pl.bot != nil ||
			playerScene(pl) != m.scene || !s.npcEntered(pl) || !s.taskStepCurrent(pl, step) {
			return
		}
		m.ids = s.taskMarksSpawn(pl, step, m.scene, s.taskStepMarksOf(m.scene, step))
	})
}

// taskStepMarkRelease 撤一步的步骤标记：发 0x0E 注销（官服 #7971–7973）。
func (s *Server) taskStepMarkRelease(pl *Player, step int) {
	m := pl.taskStepMarks[step]
	if m == nil {
		return
	}
	for _, id := range m.ids {
		s.releaseDynamic(id, true)
	}
	m.ids = nil
}
