package fssoloworld

// taskgather.go 交互步的目标是 GatherBorn* 物件（1344 第 3 步 576：房顶的半本秘籍
// GatherBorn003001）：点一下即读条采集，不弹步骤确认窗。官服「完整引导-女」（帧号按
// tmp/guide8/off_all.txt 的 S# 口径）：
//
//	S#6088–6089  选中双帧（LastObject / AutoSelectObject＝残本）
//	S#6090       m25 [3800, "GatherBorn003001", "gather_flow"]（读条 3.8 秒）
//	S#6091–6094  LogicState=0、m378（转向残本）、State="interact017"、LogicState=104
//	S#6104–6107  到点：m26 关读条 → item_museborn_1 入包 → m1 9645
//	S#6112–6133  NPC 标记 → m24 task_ok → m18 [残本, ""] → State=""、LogicState=0
//	约两秒后     把下一步（566）的 NPC funnpcborn003033 的建档帧重发（同位另外四份拷贝
//	             003037 / 040 / 044 / 045 不重发；447.2 秒；npcgone.go rematerializeNPC）
//
// 此前本服对这一步弹的是步骤确认窗（DialogID_576 / okmenu_576——客户端文案表里没有这两个键，
// 真机显示的是原始 id，用户 2026-12-21）。读条期间位移超 0.5 米 / 切图 / 下线打断，不给东西。

import (
	"math"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// taskGatherFlow 官服读条流名与时长（m25 第 3 参 / 第 1 参毫秒）。
const (
	taskGatherFlow  = "gather_flow"
	taskGatherDelay = 3800 * time.Millisecond
	// taskGatherRematerialize 拾取记满后隔多久重发下一步 NPC 的建档帧（官服 task_ok → 2.1 秒）。
	taskGatherRematerialize = 2 * time.Second
)

// taskGatherSession 任务拾取的读条会话（Player.taskGather）。
type taskGatherSession struct {
	taskID uint32
	step   int
	npc    entergen.Identity // 残本对象
	scene  string
	anchor [4]float64 // 起读条时的位置
}

// taskGatherID 配置号是不是任务拾取物（GatherBorn*）。
func taskGatherID(configID string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(configID)), "gatherborn")
}

// taskGatherObject 点击任务拾取物（handleNPCObjectRequest 分流）：已接任务的当前步是绑定到
// 它的交互步 → 读条采集，返回 true；没有这样的步骤返回 false（照旧往下走）。
func (s *Server) taskGatherObject(pl *Player, spawn npcfeed.Spawn) bool {
	if !taskGatherID(spawn.ConfigID) || !taskHookReady(pl) || pl.bot != nil {
		return false
	}
	catalog := s.npcTaskCatalogOf()
	task, step, ok := s.npcTaskStepWindow(catalog, pl, spawn.ConfigID)
	if !ok {
		return false
	}
	if pl.taskGather != nil {
		return true // 读条中再点，静默
	}
	pos := pl.roleState.Position
	if math.Hypot(pos[0]-float64(spawn.X), pos[2]-float64(spawn.Z)) > lootOpenMaxDistance {
		s.lifeTip(pl, gatherTipTooFar)
		return true
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	m := &taskGatherSession{taskID: uint32(task.ID), step: step.Index,
		npc: entergen.Identity{ObjectID: spawn.ObjectID, OwnerID: spawn.OwnerID}, scene: scene, anchor: pos}
	pl.taskGather = m
	s.exitSitcrossForAction(pl)
	if pl.openLoot != nil {
		s.closeCorpseLootBox(pl, true)
	}
	s.sendSelectTargetFrames(pl, spawn.ObjectID, spawn.OwnerID)
	pl.combat.mu.Lock()
	pl.combat.selected = uint64(spawn.ObjectID) | uint64(spawn.OwnerID)<<32
	pl.combat.mu.Unlock()
	// 官服序（#6090–#6094）：m25 → LogicState=0 → m378 转向拾取物 → State → LogicState=104。
	id := pl.entergenIdentity()
	b := newFrameBuilder(pl)
	b.custom(serverBeginCurse, entergen.CustomInt(int32(taskGatherDelay/time.Millisecond)),
		entergen.CustomString(spawn.ConfigID), entergen.CustomString(taskGatherFlow))
	b.prop("LogicState", entergen.ByteValue(logicNormal))
	b.custom(378, entergen.CustomObject(id.ObjectID, id.OwnerID),
		entergen.CustomFloat32(float32(spawn.X)), entergen.CustomFloat32(float32(spawn.Z)))
	b.prop("State", entergen.StringValue("interact017"))
	b.prop("LogicState", entergen.ByteValue(logicGather))
	s.sendFrames(pl, b.frames)
	s.after(taskGatherDelay, func() { s.finishTaskGather(pl, m) })
	s.trace("npc task: %s 开始拾取（任务 %d 第 %d 步，读条 %s）client=%d", spawn.ConfigID, task.ID, step.Index, taskGatherDelay, pl.Conn1)
	return true
}

// finishTaskGather 读条到点（官服 #6104–#6133：m26 关读条 → 一步完成簇（奖励入包 → 标记 →
// task_ok → m18 [残本,""]）→ State="" → LogicState=0）；隔两秒重发下一步 NPC 的建档帧
// （官服 447.2 秒那一条；先删后加见 npcgone.go rematerializeNPC）。
func (s *Server) finishTaskGather(pl *Player, m *taskGatherSession) {
	if pl.taskGather != m {
		return // 已被打断
	}
	pl.taskGather = nil
	s.endReadBar(pl)
	s.npcTaskLocked(pl, func() {
		catalog := s.npcTaskCatalogOf()
		_, track, step, ok := npcTaskCurrent(catalog, pl, m.taskID)
		if !ok || step.Index != m.step || npcTaskStepDone(track, step) {
			return
		}
		s.npcTaskStepDone(pl, m.taskID, npcTaskStepTail{npc: m.npc})
		_, _, next, ok := npcTaskCurrent(catalog, pl, m.taskID)
		if !ok || next.Subtype != taskdata.StepInteract || taskGatherID(next.Key) {
			return
		}
		key := next.Key
		s.after(taskGatherRematerialize, func() { s.rematerializeNPC(pl, m.scene, key) })
	})
	s.taskGatherStandDown(pl)
	s.sendRoleSave(pl)
}

// endReadBar 只关屏幕下方的读条（m26）；收动作的两帧由调用方按官服序另发。
func (s *Server) endReadBar(pl *Player) {
	if frame, err := entergen.CustomMessageFrame(serverEndCurse, entergen.CustomString("")); err == nil {
		s.sendToClient(pl, frame)
	}
}

// taskGatherStandDown 收动作：摘挂件、State="" 与 LogicState 回落（官服 #6132–#6133 是 State 在前；
// 这里两帧同批下发、先后相反）。
func (s *Server) taskGatherStandDown(pl *Player) {
	s.setLifeEffect(pl, "")
	s.sendLootCloseProps(pl)
}

// taskGatherOnMove 位移钩子（position.go，lifeOnMove 旁边）：读条中偏离起点超限打断。
func (s *Server) taskGatherOnMove(pl *Player, pos [4]float64) {
	m := pl.taskGather
	if m == nil {
		return
	}
	if math.Hypot(pos[0]-m.anchor[0], pos[2]-m.anchor[2]) > gatherMoveCancelDist {
		s.cancelTaskGather(pl, "移动")
	}
}

// cancelTaskGather 打断拾取读条：关读条、收动作（与读完同序），不记进度。
func (s *Server) cancelTaskGather(pl *Player, reason string) {
	m := pl.taskGather
	if m == nil {
		return
	}
	pl.taskGather = nil
	s.endReadBar(pl)
	s.taskGatherStandDown(pl)
	s.trace("npc task: 拾取读条被打断（%s）任务 %d client=%d", reason, m.taskID, pl.Conn1)
}

// taskGatherLeaveScene 换场 / 下线：会话直接清（客户端对象随 0x0C 重建，不发收尾帧）。
func (s *Server) taskGatherLeaveScene(pl *Player) {
	pl.taskGather = nil
}
