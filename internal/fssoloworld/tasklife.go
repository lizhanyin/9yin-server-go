package fssoloworld

// tasklife.go 任务生命周期里「接取—完成」之外的收尾：放弃（客户端任务详情的
// 「放弃」按钮）、定时扫（每个在线玩家每分钟一轮：到点的限时任务、可重复任务的
// 下一轮、时间窗与没挂变更点的来源、被提交闸拦下的自动提交补交）。重复与时限的
// 规则在 taskrepeat.go。帧序没有抓包依据：删行复用完成簇里的那两种帧（先目标行、
// 后已接行），官服五处更新口径不变。
//
//	放弃 T   （限时任务先 0x12 TaskTimeLimitRec，taskrepeat.go）→ 0x12 Task_Record
//	          row=起始行 × n → 0x12 Task_Accepted row=a → NPC 标记 →
//	          on_task_giveup(player, task_id)（tasklua.go）
//
// 完成位不动：没交过的任务放弃之后还能再接（前置闸照常判）。

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// taskLifeInterval 定时扫的间隔：每个在线玩家按自己的上一轮时刻错开（不挤在整分）。
const taskLifeInterval = time.Minute

// npcCanGiveup 任务此刻能不能放弃：主表 CanGiveup（已接行第 11 列同极性——客户端
// 看到那格是 0 就自己提示 9657、不发放弃，这里是服务端那一道），且确实是玩家接的
// 任务（有进度行；建号种子的功能门行不算）。
func npcCanGiveup(pl *Player, catalog *taskdata.Catalog, taskID uint32) (taskdata.Task, bool) {
	if catalog == nil {
		return taskdata.Task{}, false
	}
	task, inCatalog := catalog.TaskByID(int(taskID))
	if !inCatalog || !task.CanGiveup || pl.roleState.TaskTrackOf(taskID) == nil || !pl.taskAcceptedContains(taskID) {
		return task, false
	}
	return task, true
}

// npcTaskDropFrames 把一条任务从已接表删掉（在做的连目标行；改状态、追加删行帧）。
// 收尾（标记、脚本钩子、存档）由调用方做。一次删几条就逐条调——行号按删之前的
// 表算。返回任务在不在已接表。调用方持 taskMu。
func npcTaskDropFrames(pl *Player, catalog *taskdata.Catalog, out *taskFrames, taskID uint32) bool {
	rowA, ok := npcTaskAcceptedRow(pl, taskID)
	if !ok {
		return false
	}
	start, count, hasRows := npcTaskRecordRows(pl, catalog, taskID)
	timeRow := npcTaskTimeLimitRow(pl, taskID) // 目标行删掉之前先取时限表的行号
	pl.roleState.TaskAccepted = pl.removeAcceptedTask(taskID)
	pl.roleState.RemoveTaskTrack(taskID)
	id := pl.entergenIdentity()
	if timeRow >= 0 {
		out.add(entergen.TaskTimeLimitDeleteFrame(id.ObjectID, id.OwnerID, uint16(timeRow)), nil) // 序同提交簇：时限行最先删
	}
	if hasRows {
		out.extend(entergen.TaskRecordDeleteFrames(id.ObjectID, id.OwnerID, start, count))
	}
	out.add(entergen.TaskAcceptedDeleteFrame(id.ObjectID, id.OwnerID, rowA), nil)
	return true
}

// npcTaskGiveUpFrames 放弃簇（改状态、追加帧）。不能放弃 / 任务不在进度中返回
// false。调用方持 taskMu。
func (s *Server) npcTaskGiveUpFrames(pl *Player, out *taskFrames, taskID uint32) bool {
	if !pl.haveRoleState {
		return false
	}
	catalog := s.npcTaskCatalogOf()
	task, can := npcCanGiveup(pl, catalog, taskID)
	if !can {
		s.trace("npc task: 放弃 %d 被拒（不能放弃或不在进度中）client=%d", taskID, pl.Conn1)
		return false
	}
	npcTaskDropFrames(pl, catalog, out, taskID)
	s.npcTaskMarkFrames(pl, out)
	s.sendTaskFrames(pl, out)
	s.taskLuaGiveUp(pl, task) // 脚本 on_task_giveup（tasklua.go）
	s.trace("npc task: 放弃 %d（%s）client=%d（余 %d）", taskID, taskdata.StripRichText(task.Title), pl.Conn1, len(pl.roleState.TaskAccepted))
	s.sendRoleSave(pl)
	s.condChanged(pl, condSrcRec("Task_Accepted")) // 身份线里看「任务 X 在不在做」的条件（condchanged.go）
	return true
}

// giveUpNPCTask 放弃任务并下发放弃簇（C2S 327 子命令 0）。不能放弃的回一句
// 9657「此任务不可放弃」（客户端自己判 CanGiveup 时也是这一句）。返回是否放弃了。
func (s *Server) giveUpNPCTask(pl *Player, taskID int) bool {
	if !pl.haveRoleState || taskID <= 0 {
		return false
	}
	given := false
	s.npcTaskLocked(pl, func() {
		out := s.taskFrameSink(pl)
		if s.npcTaskGiveUpFrames(pl, out, uint32(taskID)) {
			given = true
			return
		}
		if frame, err := entergen.TaskConditionNoticeFrame("9657"); err == nil && frame != nil {
			out.add(frame, nil)
		}
		s.sendTaskFrames(pl, out)
	})
	return given
}

// ---- 定时扫 ----

// taskLifeTick 任务生命周期的定时扫（timerCheck 每秒一次）：每个在线真人玩家按
// 自己的上一轮时刻错开，每 taskLifeInterval 轮到一次（taskLifeSweep）。
func (s *Server) taskLifeTick(now time.Time) {
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline || !pl.haveRoleState || pl.bot != nil || now.Sub(pl.taskLifeAt) < taskLifeInterval {
			continue
		}
		pl.taskLifeAt = now
		s.taskLifeSweep(pl, now)
	}
}

// taskLifeSweep 一个玩家的一轮：到期的时限任务收尾 → 可重复任务这一轮到了的重新放出、
// 没挂变更点的来源与时间窗重判 NPC 任务标记（条件号索引，只碰用得到的那几个 NPC）→
// 被提交闸拦下的自动提交任务补交。登录簇 / 切图已经整推过标记，这里只补差额。
func (s *Server) taskLifeSweep(pl *Player, now time.Time) {
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return
	}
	affected := s.condIndexOf(catalog).sweptAffected()
	s.npcTaskLocked(pl, func() {
		s.npcTaskExpire(pl, now) // 到点的限时任务先按失败收尾（自己的帧簇；taskrepeat.go）
		out := s.taskFrameSink(pl)
		s.npcTaskMarkFramesIf(pl, out, affected)
		s.sendTaskFrames(pl, out)
		s.npcTaskSubmitRetry(pl, catalog, nil)
	})
	s.condRefreshOrigins(pl, nil)
}
