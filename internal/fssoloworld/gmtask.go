package fssoloworld

// gmtask.go gm task / gm switch：任务两道闸（接取 taskgate.go、提交）的排查面与
// 测试动作，活动开关（函数门 27，condview.go）的读数与开关。
//
//	gm task <who> why <任务号>          一条任务两道闸逐条件拆开：满足 / 没满足 / 本服
//	                                   判不了（永远过不了）
//	gm task <who> npc <NPC 配置 ID>     这个 NPC 绑定的任务逐条出状态与不可接原因
//	gm task <who> offerable [条数]      玩家此刻在可见 NPC 上能接到的任务
//	gm task <who> accept <任务号>       过闸接取（被拦时回原因）
//	gm task <who> done <任务号>         直接交掉：在做的话各步记满走完成簇（不过提交
//	                                   闸；奖励、链式后继照发），没在做的只置完成位
//	gm task <who> reset <任务号>        清完成位与进度，回到「没接过」
//	gm switch list | open <号> | close <号>   活动开关（全服，无目标玩家）

import (
	"fmt"
	"net"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// gmTaskCommand 见文件头。
func (s *Server) gmTaskCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm task <who> why <任务号> | npc <NPC配置ID> | offerable [条数] | accept <任务号> | done <任务号> | reset <任务号>\r"
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		fmt.Fprint(nc, ">gm task: 任务目录缺席\r")
		return
	}
	if len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	taskID := 0
	if len(fields) >= 4 {
		taskID, _ = strconv.Atoi(fields[3])
	}
	switch strings.ToLower(fields[2]) {
	case "why":
		task, ok := catalog.TaskByID(taskID)
		if taskID <= 0 || !ok {
			fmt.Fprintf(nc, ">gm task why: 任务 %d 不在目录里\r", taskID)
			return
		}
		fmt.Fprintf(nc, ">gm task %d「%s」：%s\r", task.ID, taskdata.StripRichText(task.Title), gmTaskBrief(task))
		fmt.Fprintf(nc, ">  状态：%s\r", gmTaskState(pl, uint32(task.ID), task))
		for _, line := range s.gmTaskWhy(pl, catalog, task) {
			fmt.Fprintf(nc, ">  %s\r", line)
		}
	case "npc":
		configID := strings.TrimSpace(fields[3])
		tasks := catalog.TasksForNPC(configID)
		fmt.Fprintf(nc, ">gm task npc %s：绑定 %d 条任务\r", configID, len(tasks))
		for i, task := range tasks {
			if i >= gmTaskNPCLines {
				fmt.Fprintf(nc, ">  …（只列前 %d 条）\r", gmTaskNPCLines)
				break
			}
			fmt.Fprintf(nc, ">  %s %d「%s」\r", gmTaskState(pl, uint32(task.ID), task), task.ID, taskdata.StripRichText(task.Title))
			if why := s.npcTaskGate(pl, catalog, task); why != "" && !pl.taskCompletedContains(uint32(task.ID)) {
				fmt.Fprintf(nc, ">      %s\r", why)
			}
		}
	case "offerable":
		limit := gmTaskOfferableLines
		if len(fields) >= 4 {
			if n, err := strconv.Atoi(fields[3]); err == nil && n > 0 {
				limit = n
			}
		}
		pl.npcMu.Lock()
		scene, visible := pl.npcScene, pl.npcVisible
		pl.npcMu.Unlock()
		if visible == nil {
			fmt.Fprint(nc, ">gm task offerable: 玩家没有可见 NPC（没进场）\r")
			return
		}
		total := 0
		for _, spawn := range s.sceneNPCCatalog(scene).spawns {
			if !visible[spawn.ObjectID] {
				continue
			}
			for _, task := range catalog.TasksForNPC(spawn.ConfigID) {
				tid := uint32(task.ID)
				if pl.taskAcceptedContains(tid) || !s.npcTaskOfferable(pl, catalog, task) {
					continue
				}
				total++
				if total <= limit {
					fmt.Fprintf(nc, ">  %d「%s」@%s\r", task.ID, taskdata.StripRichText(task.Title), spawn.ConfigID)
				}
			}
		}
		fmt.Fprintf(nc, ">gm task offerable %s：可见 NPC 上此刻可接 %d 条%s\r", who, total,
			map[bool]string{true: "", false: fmt.Sprintf("（只列前 %d 条）", limit)}[total <= limit])
	case "accept":
		if task, ok := catalog.TaskByID(taskID); !ok || taskID <= 0 {
			fmt.Fprintf(nc, ">gm task accept: 任务 %d 不在目录里\r", taskID)
			return
		} else if s.acceptNPCTask(pl, taskID, "gm task accept") {
			fmt.Fprintf(nc, ">gm task accept %s：%d「%s」已接\r", who, task.ID, taskdata.StripRichText(task.Title))
		} else {
			fmt.Fprintf(nc, ">gm task accept %s：%d 没接上——%s\r", who, task.ID, strings.Join(s.gmTaskWhy(pl, catalog, task), "；"))
		}
	case "done":
		fmt.Fprintf(nc, ">gm task done %s：%s\r", who, s.gmTaskDone(pl, catalog, taskID))
	case "reset":
		fmt.Fprintf(nc, ">gm task reset %s：%s\r", who, s.gmTaskReset(pl, catalog, taskID))
	default:
		fmt.Fprint(nc, usage)
	}
}

const (
	gmTaskNPCLines       = 60 // gm task npc 每个 NPC 最多列的任务数
	gmTaskOfferableLines = 40 // gm task offerable 缺省列的条数
)

// gmTaskBrief 任务的主表属性摘要（排查用得上的那几列）。
func gmTaskBrief(task taskdata.Task) string {
	parts := []string{"line=" + strconv.Itoa(task.Line)}
	switch {
	case task.ChainRoot:
		parts = append(parts, "链根")
	case task.ChainDriven:
		parts = append(parts, "链式目标")
	case len(task.PreTasks) > 0:
		parts = append(parts, "前置"+strconv.Itoa(len(task.PreTasks))+"条")
	}
	if task.AutoSubmit {
		parts = append(parts, "自动提交")
	}
	if task.CanGiveup {
		parts = append(parts, "能放弃")
	}
	if task.Repeatable() {
		parts = append(parts, "可重复")
	}
	if task.HidesAcceptMenu() {
		parts = append(parts, "不出接取行")
	}
	if task.HidesSubmitMenu() {
		parts = append(parts, "不出提交行")
	}
	if task.TimeLimit > 0 {
		parts = append(parts, "时限"+strconv.Itoa(task.TimeLimit)+"分")
	}
	return strings.Join(parts, " ")
}

// gmTaskState 任务对这个玩家此刻的状态一句话。
func gmTaskState(pl *Player, taskID uint32, task taskdata.Task) string {
	switch {
	case pl.taskCompletedContains(taskID):
		return "已交"
	case !pl.taskAcceptedContains(taskID):
		return "未接"
	case pl.roleState.TaskTrackOf(taskID) == nil:
		return "已接（建号种子行，无进度）"
	case entergen.TaskSubmittable(pl.roleState.TaskTrackOf(taskID), task.Steps):
		return "可提交"
	}
	track := pl.roleState.TaskTrackOf(taskID)
	return fmt.Sprintf("在做 第%d/%d步", track.Step, len(task.Steps))
}

// gmTaskWhy 两道闸的逐条件读数：结论各一行，每个条件号一行（接取在前）。
func (s *Server) gmTaskWhy(pl *Player, catalog *taskdata.Catalog, task taskdata.Task) []string {
	view := s.condViewOf(pl, catalog)
	evaluator := s.taskGateEvaluator(catalog)
	var lines []string
	if why := s.npcTaskGate(pl, catalog, task); why != "" {
		lines = append(lines, "接取闸：不可接——"+why)
	} else {
		lines = append(lines, "接取闸：可接")
	}
	for _, id := range task.AcceptLimits {
		lines = append(lines, "  接取条件 "+gmCondLine(evaluator, view, id))
	}
	for _, limit := range task.ReputeLimits {
		lines = append(lines, fmt.Sprintf("  声望门槛 %s 现在 %d / 需要 %d", limit.Name, view.reputeValue(limit.Name), limit.Count))
	}
	if why := s.npcTaskSubmitGate(pl, catalog, task); why != "" {
		lines = append(lines, "提交闸：拦下——条件 "+why)
	} else {
		lines = append(lines, "提交闸：可交")
	}
	for _, id := range task.SubmitLimits {
		lines = append(lines, "  提交条件 "+gmCondLine(evaluator, view, id))
	}
	if why := s.npcTaskProgressBlocked(pl, task); why != "" {
		lines = append(lines, "进度门槛：拦下——"+why)
	}
	if task.Repeatable() {
		lines = append(lines, "  "+s.gmTaskRepeatLine(pl, task, combatNow()))
	}
	if track := pl.roleState.TaskTrackOf(uint32(task.ID)); track != nil && track.Deadline > 0 {
		lines = append(lines, fmt.Sprintf("  时限：%s 到期（%s）", time.Unix(track.Deadline, 0).Format(time.DateTime),
			map[bool]string{true: "已到点", false: "没到点"}[track.Deadline <= combatNow().Unix()]))
	}
	return lines
}

// gmCondLine 一个条件号在这个取值面上的读数：满足与否、类型、没满足的叶子、本服
// 求不了（永远过不了）的部分。
func gmCondLine(evaluator *condrule.Evaluator, view condrule.View, id string) string {
	if evaluator == nil {
		return id + " 规则表缺席（按不满足）"
	}
	status := "不满足"
	if evaluator.Satisfied(view, id) {
		status = "满足"
	}
	var unsat, unknown []string
	for _, leaf := range evaluator.Explain(view, id) {
		if evaluator.KnownLeaf(view, leaf) {
			unsat = append(unsat, leaf)
		} else {
			unknown = append(unknown, leaf)
		}
	}
	if len(unsat) > 0 {
		status += "；没满足：" + strings.Join(unsat, " ")
	}
	if len(unknown) > 0 {
		status += "；本服判不了：" + strings.Join(unknown, " ")
	}
	return fmt.Sprintf("%s [%s] %s", id, evaluator.Key(id), status)
}

// gmTaskDone gm task done：在做的话各步记满、走完成簇（不过提交闸）；没在做的只置
// 完成位。返回一句话结果。
func (s *Server) gmTaskDone(pl *Player, catalog *taskdata.Catalog, taskID int) string {
	if taskID <= 0 {
		return "缺任务号"
	}
	task, ok := catalog.TaskByID(taskID)
	if !ok {
		return fmt.Sprintf("任务 %d 不在目录里", taskID)
	}
	tid := uint32(taskID)
	if pl.taskCompletedContains(tid) {
		return fmt.Sprintf("%d 本来就已交", taskID)
	}
	viaCluster := false
	s.npcTaskLocked(pl, func() {
		if track := pl.roleState.TaskTrackOf(tid); track != nil && pl.taskAcceptedContains(tid) {
			track.Cur = track.Cur[:0]
			for _, step := range task.Steps {
				track.Cur = append(track.Cur, npcTaskStepMax(step))
			}
			track.Step = max(len(task.Steps), 1)
			viaCluster = s.npcTaskCompleteBody(pl, tid, npcTaskCompleteTail{})
		}
	})
	if viaCluster {
		return fmt.Sprintf("%d「%s」走完成簇交掉（奖励、链式后继照发）", taskID, taskdata.StripRichText(task.Title))
	}
	if pl.taskAcceptedContains(tid) {
		return fmt.Sprintf("%d 在已接表但没有进度行，完成簇没走成", taskID)
	}
	s.npcTaskLocked(pl, func() {
		completedBefore := append([]uint32(nil), pl.roleState.TaskCompleted...)
		pl.roleState.TaskCompleted = append(pl.roleState.TaskCompleted, tid)
		id := pl.entergenIdentity()
		frames, err := entergen.TaskCompletedSetFrames(id.ObjectID, id.OwnerID, tid, completedBefore)
		if err != nil {
			s.trace("gm task done: 完成位帧编码失败 %d: %v", taskID, err)
			return
		}
		out := s.taskFrameSink(pl)
		out.extend(frames)
		s.npcTaskMarkFrames(pl, out)
		s.sendTaskFrames(pl, out)
		s.sendRoleSave(pl)
		s.condChanged(pl, condSrcRec("Task_Completed"), condSrcRec("Task_Accepted"))
	})
	return fmt.Sprintf("%d「%s」置完成位（没在做的任务不走完成簇）", taskID, taskdata.StripRichText(task.Title))
}

// gmTaskReset gm task reset：删进度行与已接行（限时任务连时限行）、清完成位与轮次
// 记录，任务回到「没接过」。
func (s *Server) gmTaskReset(pl *Player, catalog *taskdata.Catalog, taskID int) string {
	if taskID <= 0 {
		return "缺任务号"
	}
	tid := uint32(taskID)
	_, hasRound := pl.roleState.TaskRoundOf(tid)
	if !pl.taskAcceptedContains(tid) && !pl.taskCompletedContains(tid) && !hasRound {
		return fmt.Sprintf("%d 没接过，不用清", taskID)
	}
	touched := false
	s.npcTaskLocked(pl, func() {
		out := s.taskFrameSink(pl)
		id := pl.entergenIdentity()
		if row := npcTaskTimeLimitRow(pl, tid); row >= 0 { // 限时行最先删，序同放弃簇
			out.add(entergen.TaskTimeLimitDeleteFrame(id.ObjectID, id.OwnerID, uint16(row)), nil)
		}
		if start, count, hasRows := npcTaskRecordRows(pl, catalog, tid); hasRows {
			out.extend(entergen.TaskRecordDeleteFrames(id.ObjectID, id.OwnerID, start, count))
		}
		if rowA, ok := npcTaskAcceptedRow(pl, tid); ok {
			out.add(entergen.TaskAcceptedDeleteFrame(id.ObjectID, id.OwnerID, rowA), nil)
		}
		pl.roleState.TaskAccepted = pl.removeAcceptedTask(tid)
		pl.roleState.RemoveTaskTrack(tid)
		delete(pl.roleState.TaskRounds, tid)
		if pl.taskCompletedContains(tid) {
			kept := make([]uint32, 0, len(pl.roleState.TaskCompleted))
			for _, v := range pl.roleState.TaskCompleted {
				if v != tid {
					kept = append(kept, v)
				}
			}
			pl.roleState.TaskCompleted = kept
			out.add(entergen.TaskCompletedClearFrame(id.ObjectID, id.OwnerID, tid, kept))
		}
		s.npcTaskMarkFrames(pl, out)
		s.sendTaskFrames(pl, out)
		s.sendRoleSave(pl)
		s.condChanged(pl, condSrcRec("Task_Completed"), condSrcRec("Task_Accepted"))
		touched = true
	})
	if !touched {
		return fmt.Sprintf("%d 清理没做成", taskID)
	}
	return fmt.Sprintf("%d 已清（进度行、已接行、完成位、轮次记录）", taskID)
}

// gmSwitchCommand gm switch list | open <号> | close <号>：活动开关（全服，无目标
// 玩家）。开了 / 关了之后在线玩家按新开关重判带函数门 27 条件的任务。
func (s *Server) gmSwitchCommand(nc net.Conn, fields []string) {
	const usage = ">usage: gm switch list | open <开关号> | close <开关号>\r"
	if len(fields) < 2 {
		fmt.Fprint(nc, usage)
		return
	}
	open := openActivitySwitches()
	switch strings.ToLower(fields[1]) {
	case "list":
		fmt.Fprintf(nc, ">gm switch：开着 %v（启动环境变量 NINEYIN_ACTIVITY_SWITCHES=%q；缺省全关）\r", open,
			strings.TrimSpace(os.Getenv("NINEYIN_ACTIVITY_SWITCHES")))
		counts := s.activitySwitchTasks()
		for _, id := range sortedSwitchIDs(counts) {
			state := "关"
			if slices.Contains(open, id) {
				state = "开"
			}
			fmt.Fprintf(nc, ">  开关 %s [%s] 带它的条件的任务 %d 条\r", id, state, counts[id])
		}
	case "open", "close":
		if len(fields) < 3 || strings.TrimSpace(fields[2]) == "" {
			fmt.Fprint(nc, usage)
			return
		}
		id := strings.TrimSpace(fields[2])
		next := make([]string, 0, len(open)+1)
		for _, v := range open {
			if v != id {
				next = append(next, v)
			}
		}
		if strings.EqualFold(fields[1], "open") {
			next = append(next, id)
		}
		sort.Strings(next)
		s.activitySwitchesSet(next)
		fmt.Fprintf(nc, ">gm switch %s %s：现在开着 %v\r", strings.ToLower(fields[1]), id, next)
	default:
		fmt.Fprint(nc, usage)
	}
}

func sortedSwitchIDs(counts map[string]int) []string {
	ids := make([]string, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// activitySwitchTasks 带函数门 27 条件的任务数，按开关号分（接取与提交条件都算）。
func (s *Server) activitySwitchTasks() map[string]int {
	catalog := s.npcTaskCatalogOf()
	evaluator := s.taskGateEvaluator(catalog)
	if catalog == nil || evaluator == nil {
		return nil
	}
	counts := make(map[string]int)
	catalog.EachTask(func(task taskdata.Task) bool {
		seen := make(map[string]bool)
		for _, id := range append(append([]string(nil), task.AcceptLimits...), task.SubmitLimits...) {
			for _, leafID := range evaluator.Leaves(id) {
				leaf, ok := evaluator.Leaf(leafID)
				if !ok || leaf.Type != "19" || leaf.Para[0] != "27" || seen[leaf.Para[1]] {
					continue
				}
				seen[leaf.Para[1]] = true
				counts[leaf.Para[1]]++
			}
		}
		return true
	})
	return counts
}
