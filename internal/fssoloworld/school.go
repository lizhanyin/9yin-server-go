package fssoloworld

// school.go 门派：拜师与离开。存档面 rolestate.SchoolState，表在 internal/schooldata。
//
//	入门    完成进门派任务（主表 EnterSchool=1；门派取 task_school_lead.ini 的
//	       EnterTaskList）或脚本 nx_join_school(player, 门派)——两条路走同一个
//	       joinSchool。官服 lua/task/task_baishi.lua 的 Task_After_Complete 调的就是
//	       nx_join_school(player, "school_shaolin")。
//	接取闸  进门派任务：已有门派、或正在做别的进门派任务的不能再接
//	       （task_baishi.lua Task_Accept_Condition 同款；npcTaskEntryGate）。
//	叛出    school_leave_guide.ini [门派] <方式>=<指引任务>：从指引任务顺着后续任务
//	       走到链尾，链尾任务完成即离开（LeaveSchoolType＝方式号；这次只接叛师 1，
//	       schoolLeaveWays）。叛师按 betrayschooltask.ini 清完成位、按 origin_delete.ini
//	       删这个门派的身份。
//	属性    School / NewSchool / Force / LastSchool / LeaveSchoolType / SchoolMark 改了
//	       就推玩家对象的 0x10 单属性帧；登录数据与档案（0x28）读存档；条件取值面
//	       （condview.go）同源——看门派的条件、身份、任务标记随 condChanged 重判。
//
// 没接的：下山 2 / 易容 3 的指引链（表里有，链尾挂上即可——现在只有 GM 入口）、势力
// 与新门派的入门（表是另一套：forceschool/joinforce.ini；新门派入门只有 GM 入口）、
// 叛师清武学（betrayschooltask.ini 的 5NeiTask / GiveupRound 只装载）、离开后的冷却
// （客户端按 C2S 975 拿离开时刻算 30 天，本服不应答）。

import (
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/schooldata"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// clientCustomGuideAddSchool C2S 973（CLIENT_CUSTOMMSG_GUIDE_ADD_SCHOOL）：子命令 2＝
// 离开门派确认窗点了确认 [2, 离开方式]（form_school_leave.lua）。
const clientCustomGuideAddSchool int32 = 973

var (
	schoolCatalogMu   sync.Mutex
	schoolCatalogKey  string
	schoolCatalogInst *schooldata.Catalog
)

// schoolCatalogOf 门派表（数据根 share 下六张表，见 internal/schooldata 文件头）。
// 按 skillDataRoots 的根串缓存；全缺给空面目录（拜师任务照样入门，查不到门派的留痕）。
func (s *Server) schoolCatalogOf() *schooldata.Catalog {
	roots := skillDataRoots()
	key := strings.Join(roots, "\x00")
	schoolCatalogMu.Lock()
	defer schoolCatalogMu.Unlock()
	if key == schoolCatalogKey {
		return schoolCatalogInst
	}
	schoolCatalogKey, schoolCatalogInst = key, schooldata.Load("")
	for _, root := range roots {
		catalog := schooldata.Load(root)
		if catalog.Source() != "empty" {
			schoolCatalogInst = catalog
			break
		}
	}
	s.trace("school catalog %s（%d 个门派的引导行）", schoolCatalogInst.Source(), schoolCatalogInst.Len())
	return schoolCatalogInst
}

// resetSchoolCatalog 清门派表缓存（测试缝；链尾索引一并丢）。
func resetSchoolCatalog() {
	schoolCatalogMu.Lock()
	schoolCatalogKey, schoolCatalogInst = "", nil
	schoolCatalogMu.Unlock()
	schooldata.ResetCache()
	dropSchoolTails()
}

// schoolSources 门派属性变的来源键（condchanged.go）：看这几个属性的条件重判。
var schoolSources = []string{
	condSrcProp("School"), condSrcProp("Force"), condSrcProp("NewSchool"),
	condSrcProp("LastSchool"), condSrcProp("LeaveSchoolType"), condSrcProp("SchoolMark"),
}

// ---- 拜师任务的接取闸 ----

// npcTaskEntryGate 进门派任务的接取闸（主表 EnterSchool=1）：已有门派（School /
// NewSchool 非空），或正在做别的进门派任务，不能再接——官服 lua/task/
// task_baishi.lua Task_Accept_Condition 同款。返回不可接的原因，空串＝可接。
func (s *Server) npcTaskEntryGate(pl *Player, catalog *taskdata.Catalog, task taskdata.Task) string {
	if !task.EnterSchool {
		return ""
	}
	if st := &pl.roleState.School; st.School != "" || st.NewSchool != "" {
		return "已有门派（" + st.School + st.NewSchool + "）"
	}
	for _, id := range pl.roleState.TaskAccepted {
		if id == uint32(task.ID) || pl.roleState.TaskTrackOf(id) == nil || catalog == nil {
			continue
		}
		if other, ok := catalog.TaskByID(int(id)); ok && other.EnterSchool {
			return fmt.Sprintf("正在做进门派任务 %d", id)
		}
	}
	return ""
}

// ---- 入门 ----

// joinSchool 拜入 code（school_ 门派 / newschool_ 新门派 / force_ 势力三类代码，
// 大小写不敏感）。已在其中＝无事；已在别的门派或新门派的拒。新门派按
// joinschooltask.ini 删承接表与完成表（「入门删除任务」）。属性帧追加到 out，
// 标记与存档由调用方收尾。调用方持 taskMu。返回是否入门了。
func (s *Server) joinSchool(pl *Player, code, why string, out *taskFrames) bool {
	if !pl.haveRoleState {
		return false
	}
	code = strings.ToLower(strings.TrimSpace(code))
	sc := s.schoolCatalogOf()
	if !sc.Known(code) {
		s.trace("school: %s 没入门——%q 不在门派表里（%s）client=%d", pl.Name, code, why, pl.Conn1)
		return false
	}
	st := &pl.roleState.School
	before := *st
	switch {
	case strings.HasPrefix(code, "newschool_"):
		if st.NewSchool == code {
			return false
		}
		if st.School != "" || st.NewSchool != "" {
			s.trace("school: %s 没入门——已在 %s%s（%s）client=%d", pl.Name, st.School, st.NewSchool, why, pl.Conn1)
			return false
		}
		st.NewSchool, st.SchoolMark = code, 1 // 客户端 have_school()：标记 1 且 NewSchool 非空才算有门派
	case strings.HasPrefix(code, "force_"):
		if st.Force == code {
			return false
		}
		st.Force = code
	default:
		if st.School == code {
			return false
		}
		if st.School != "" || st.NewSchool != "" {
			s.trace("school: %s 没入门——已在 %s%s（%s）client=%d", pl.Name, st.School, st.NewSchool, why, pl.Conn1)
			return false
		}
		st.School = code
	}
	st.LeaveSchoolType = 0 // 又在门里了：上一次的离开方式作废
	s.trace("school: %s 拜入 %s（%s）client=%d", pl.Name, code, why, pl.Conn1)
	if clean, ok := sc.JoinClean(code); ok {
		s.schoolJoinClean(pl, clean, out)
	}
	s.schoolPush(pl, before, out)
	s.condChanged(pl, schoolSources...) // 看门派的条件、身份线跟着重判（condchanged.go）
	return true
}

// schoolJoinClean 新门派「入门删除任务」：AcceptTask 从承接表删（在做的连进度行），
// CompleteTask 清完成位。帧追加到 out。
func (s *Server) schoolJoinClean(pl *Player, clean schooldata.JoinClean, out *taskFrames) {
	catalog := s.npcTaskCatalogOf()
	kept := 0
	for _, id := range clean.AcceptTasks {
		if npcTaskDropFrames(pl, catalog, out, uint32(id)) {
			kept++
		}
	}
	id := pl.entergenIdentity()
	for _, tid := range clean.CompleteTasks {
		if s.taskCompletedClear(pl, uint32(tid)) {
			out.add(entergen.TaskCompletedClearFrame(id.ObjectID, id.OwnerID, uint32(tid), pl.roleState.TaskCompleted))
		}
	}
	s.trace("school: 入门清理 %s：删承接 %d 条、清完成位 %d 个 client=%d", clean.Group, kept, len(clean.CompleteTasks), pl.Conn1)
}

// taskCompletedClear 清一个任务的完成位（没置过的不动）。返回是否清了。
func (s *Server) taskCompletedClear(pl *Player, taskID uint32) bool {
	if !pl.taskCompletedContains(taskID) {
		return false
	}
	kept := make([]uint32, 0, len(pl.roleState.TaskCompleted))
	for _, v := range pl.roleState.TaskCompleted {
		if v != taskID {
			kept = append(kept, v)
		}
	}
	pl.roleState.TaskCompleted = kept
	return true
}

// ---- 离开 ----

// schoolLeaveWays 这次接的离开方式（school_leave_guide.ini 的方式号）：只有叛师 1。
// 下山 2 的指引链表里有，挂上就是同一个走法；离开后的冷却、门规等没有依据，先只给
// GM 入口。
var schoolLeaveWays = []int32{1}

// schoolLeaveTail 一个离开指引链的链尾。
type schoolLeaveTail struct {
	school string
	way    int32
}

var (
	schoolTailMu   sync.Mutex
	schoolTailKey  string
	schoolTailInst map[int]schoolLeaveTail
)

// dropSchoolTails 测试用：丢掉链尾索引（夹具目录的地址会被复用）。
func dropSchoolTails() {
	schoolTailMu.Lock()
	schoolTailKey, schoolTailInst = "", nil
	schoolTailMu.Unlock()
}

// schoolTailsOf 离开指引链的链尾索引：链尾任务号 →（门派, 离开方式）。按门派表 +
// 任务目录缓存。
func (s *Server) schoolTailsOf() map[int]schoolLeaveTail {
	sc := s.schoolCatalogOf()
	catalog := s.npcTaskCatalogOf()
	key := fmt.Sprintf("%p|%p", sc, catalog)
	schoolTailMu.Lock()
	defer schoolTailMu.Unlock()
	if schoolTailKey == key {
		return schoolTailInst
	}
	tails := map[int]schoolLeaveTail{}
	if catalog != nil {
		for _, g := range sc.Guides() {
			for _, guide := range sc.LeaveGuides(g.School) {
				if !slices.Contains(schoolLeaveWays, guide.Way) {
					continue
				}
				if tail, ok := schoolChainTail(catalog, int(guide.Task)); ok {
					tails[tail] = schoolLeaveTail{g.School, guide.Way}
					s.trace("school: %s 离开方式 %d 的指引链 %d → 链尾 %d", g.School, guide.Way, guide.Task, tail)
				}
			}
		}
	}
	schoolTailKey, schoolTailInst = key, tails
	return tails
}

// schoolChainTail 从指引任务顺着第一条后续任务（NextTaskLimit）走到链尾——没有
// 后续任务的那条；后续任务不在目录里就停在这一条。
func schoolChainTail(catalog *taskdata.Catalog, taskID int) (int, bool) {
	seen := map[int]bool{}
	for hops := 0; hops < 64; hops++ {
		task, ok := catalog.TaskByID(taskID)
		if !ok {
			return 0, false
		}
		if len(task.NextTasks) == 0 {
			return taskID, true
		}
		next := task.NextTasks[0]
		if _, ok := catalog.TaskByID(next); !ok {
			return taskID, true
		}
		if seen[taskID] {
			return 0, false // 链绕回来了
		}
		seen[taskID] = true
		taskID = next
	}
	return 0, false
}

// leaveSchool 离开当前的门派 / 新门派（way＝离开方式 LeaveSchoolType：1 叛师 / 2 下山
// / 3 易容）。写 LastSchool、清 School（新门派另清 NewSchool 与标记）、
// LeaveSchoolType＝way；叛师按表清理（npcTaskBetrayClean）。帧追加到 out，标记与存档
// 由调用方收尾。调用方持 taskMu。返回是否离开了。
func (s *Server) leaveSchool(pl *Player, way int32, why string, out *taskFrames) bool {
	if !pl.haveRoleState || way < 1 || way > 3 {
		return false
	}
	st := &pl.roleState.School
	code := st.School
	if code == "" {
		code = st.NewSchool
	}
	if code == "" {
		return false
	}
	before := *st
	if st.NewSchool != "" {
		st.NewSchool, st.SchoolMark = "", 0
	} else {
		st.School = ""
	}
	st.LastSchool, st.LeaveSchoolType = code, way
	s.trace("school: %s 离开 %s（%s，%s）client=%d", pl.Name, code, schooldata.LeaveTypeName(way), why, pl.Conn1)
	if way == 1 {
		s.npcTaskBetrayClean(pl, code, out)
	}
	s.schoolPush(pl, before, out)
	s.condChanged(pl, schoolSources...)
	return true
}

// npcTaskBetrayClean 叛出 code 的清理：betrayschooltask.ini 的 UnCompleteTask 清完成位
// （剧情段 UnCompletePlot 的完成本来就按关键任务的完成位算，不另清）；origin_delete.ini
// [code] 删这个门派的身份（四张位图表各重写一行）。清武学（5NeiTask）与放弃环
// （GiveupRound）没有建模。调用方持 taskMu。
func (s *Server) npcTaskBetrayClean(pl *Player, code string, out *taskFrames) {
	sc := s.schoolCatalogOf()
	id := pl.entergenIdentity()
	st := &pl.roleState
	cleared := 0
	if betray, ok := sc.Betray(code); ok {
		for _, tid := range betray.UnCompleteTasks {
			if s.taskCompletedClear(pl, uint32(tid)) {
				cleared++
				out.add(entergen.TaskCompletedClearFrame(id.ObjectID, id.OwnerID, uint32(tid), st.TaskCompleted))
			}
		}
	}
	deleted := 0
	for _, oid := range sc.OriginDeletes(code) {
		had := intSetHas(st.OriginActivated, oid)
		if intSetHas(st.OriginGotten, oid) || intSetHas(st.OriginPrized, oid) || intSetHas(st.OriginNotified, oid) {
			had = true
		}
		if !had {
			continue
		}
		deleted++
		st.OriginActivated = intSetDel(st.OriginActivated, oid)
		st.OriginGotten = intSetDel(st.OriginGotten, oid)
		st.OriginPrized = intSetDel(st.OriginPrized, oid)
		st.OriginNotified = intSetDel(st.OriginNotified, oid)
		s.pushOriginRow(pl, entergen.RecordOriginActive, st.OriginActivated, oid)
		s.pushOriginRow(pl, entergen.RecordOriginNotify, st.OriginNotified, oid)
		s.pushOriginRow(pl, entergen.RecordOriginCompleted, st.OriginGotten, oid)
		s.pushOriginRow(pl, entergen.RecordOriginPrized, st.OriginPrized, oid)
	}
	if cleared > 0 || deleted > 0 {
		s.condChanged(pl, condSrcRec("Task_Completed"), condSrcRec("Origin_Completed"))
	}
	s.trace("school: 叛出 %s：清完成位 %d 个、删身份 %d 个 client=%d", code, cleared, deleted, pl.Conn1)
}

// ---- 任务簇里的挂点 ----

// npcTaskSchoolOnComplete 完成簇里的门派挂点（调用方持 taskMu；帧追加到 out）：
// 进门派任务完成即入门，离开指引链的链尾任务完成即离开。排在链式后继接取之前
// ——后继的接取条件常看门派（拜入师门 41 的后继 1151「门派内功」要 School＝本门）。
func (s *Server) npcTaskSchoolOnComplete(pl *Player, task taskdata.Task, out *taskFrames) {
	if task.EnterSchool {
		if code, ok := s.schoolCatalogOf().SchoolOfEnterTask(task.ID); ok {
			s.joinSchool(pl, code, fmt.Sprintf("任务 %d 完成", task.ID), out)
		} else {
			s.trace("npc task: 进门派任务 %d 完成但门派表里查不到门派，没入门 client=%d", task.ID, pl.Conn1)
		}
		return
	}
	if tail, ok := s.schoolTailsOf()[task.ID]; ok {
		if pl.roleState.School.School != tail.school {
			// 链尾只对本门弟子生效：接了指引链之后中途下山 / 易容（或被 GM 换了门派）
			// 再做完链尾，不能当成叛师——叛师要清完成位、删身份。
			s.trace("npc task: %d 是 %s 离开指引链的链尾，但 %s 此刻在 %q，不离开 client=%d",
				task.ID, tail.school, pl.Name, pl.roleState.School.School, pl.Conn1)
			return
		}
		s.leaveSchool(pl, tail.way, fmt.Sprintf("任务 %d 完成（%s离开指引链的链尾）", task.ID, tail.school), out)
	}
}

// schoolPush 门派属性变了的 0x10 单属性帧（玩家对象；只推变了的那几个）。
func (s *Server) schoolPush(pl *Player, before rolestate.SchoolState, out *taskFrames) {
	st := &pl.roleState.School
	b := newFrameBuilder(pl)
	if st.School != before.School {
		b.prop("School", entergen.StringValue(st.School))
	}
	if st.Force != before.Force {
		b.prop("Force", entergen.StringValue(st.Force))
	}
	if st.NewSchool != before.NewSchool {
		b.prop("NewSchool", entergen.StringValue(st.NewSchool))
	}
	if st.LastSchool != before.LastSchool {
		b.prop("LastSchool", entergen.StringValue(st.LastSchool))
	}
	if st.SchoolMark != before.SchoolMark {
		b.prop("SchoolMark", entergen.Int32Value(st.SchoolMark))
	}
	if st.LeaveSchoolType != before.LeaveSchoolType {
		b.prop("LeaveSchoolType", entergen.Int32Value(st.LeaveSchoolType))
	}
	out.extend(b.frames)
	if b.err != nil {
		s.trace("school: 属性帧编码失败 client=%d: %v", pl.Conn1, b.err)
	}
}

// schoolJoin / schoolLeave 任务簇之外的入口（GM、脚本、C2S 973）：自己持锁，入门 /
// 离开之后刷一遍任务标记并落档。返回是否动了。
func (s *Server) schoolJoin(pl *Player, code, why string) bool {
	joined := false
	s.npcTaskLocked(pl, func() {
		out := s.taskFrameSink(pl)
		if joined = s.joinSchool(pl, code, why, out); joined {
			s.npcTaskMarkFrames(pl, out)
			s.sendTaskFrames(pl, out)
			s.sendRoleSave(pl)
		}
	})
	return joined
}

func (s *Server) schoolLeave(pl *Player, way int32, why string) bool {
	left := false
	s.npcTaskLocked(pl, func() {
		out := s.taskFrameSink(pl)
		if left = s.leaveSchool(pl, way, why, out); left {
			s.npcTaskMarkFrames(pl, out)
			s.sendTaskFrames(pl, out)
			s.sendRoleSave(pl)
		}
	})
	return left
}

// schoolLeaveGuide 承接离开指引任务（school_leave_guide.ini：当前门派 × 方式）。
// 玩家不在这个门派（下山 / 易容的人 School 已清，不算）、表里没这个方式、接取闸
// 没放行都返回 false。
func (s *Server) schoolLeaveGuide(pl *Player, way int32, how string) bool {
	code := pl.roleState.School.School
	taskID, ok := s.schoolCatalogOf().LeaveTask(code, way)
	if code == "" || !ok {
		s.trace("school: %s 没有承接离开指引——门派 %q 方式 %d 没有指引任务 client=%d", pl.Name, code, way, pl.Conn1)
		return false
	}
	return s.acceptNPCTask(pl, int(taskID), how)
}

// handleGuideAddSchool C2S 973：子命令 2＝离开门派确认窗点了确认 [2, 离开方式]
// （form_school_leave.lua on_btn_click）——承接该方式的指引任务。其余子命令只留痕。
func (s *Server) handleGuideAddSchool(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomGuideAddSchool) {
		return
	}
	if len(message.Values) < 3 {
		return
	}
	sub, _ := message.Values[1].ExactInt32()
	way, _ := message.Values[2].ExactInt32()
	if sub != 2 {
		s.trace("school: msg973 子命令 %d 不接 client=%d", sub, pl.Conn1)
		return
	}
	if !s.schoolLeaveGuide(pl, way, "离开门派确认窗") && way != 1 {
		s.trace("school: msg973 离开方式 %d 本服只接叛师（1）client=%d", way, pl.Conn1)
	}
}

// ---- GM ----

// gmSchoolCommand 见文件头。
//
//	gm school <who>                    门派读数：在哪个门派、怎么离开的、进门派任务与
//	                                  离开指引的状态
//	gm school <who> join <代码>         拜入（school_ / newschool_ / force_ 三类代码）
//	gm school <who> leave [方式]       离开（1 叛师＝缺省，走表里的清理；2 下山 / 3 易容
//	                                  只改属性）
//	gm school <who> guide [方式]       承接离开指引任务（＝客户端确认窗的 C2S 973）
//	gm school <who> mark <n> | rule <n> 置门派标记 / 门规值（0＝清）
func (s *Server) gmSchoolCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm school <who> [join <代码> | leave [1|2|3] | guide [方式] | mark <n> | rule <n>]\r"
	if len(fields) < 3 {
		for _, line := range s.gmSchoolReadout(pl) {
			fmt.Fprintf(nc, ">  %s\r", line)
		}
		fmt.Fprint(nc, usage)
		return
	}
	arg := ""
	if len(fields) >= 4 {
		arg = strings.TrimSpace(fields[3])
	}
	switch strings.ToLower(fields[2]) {
	case "join":
		if arg == "" {
			fmt.Fprint(nc, usage)
			return
		}
		if s.schoolJoin(pl, arg, "gm school join") {
			fmt.Fprintf(nc, ">gm school join %s：已拜入 %s\r", who, strings.ToLower(arg))
		} else {
			fmt.Fprintf(nc, ">gm school join %s：没入（代码不在门派表里，或已在别的门派）\r", who)
		}
	case "leave":
		way := int32(1)
		if arg != "" {
			if n, err := strconv.Atoi(arg); err == nil {
				way = int32(n)
			}
		}
		if s.schoolLeave(pl, way, "gm school leave") {
			fmt.Fprintf(nc, ">gm school leave %s：已离开（%s）\r", who, schooldata.LeaveTypeName(way))
		} else {
			fmt.Fprintf(nc, ">gm school leave %s：没离开（无门派，或方式不是 1–3）\r", who)
		}
	case "guide":
		way := int32(1)
		if arg != "" {
			if n, err := strconv.Atoi(arg); err == nil {
				way = int32(n)
			}
		}
		if s.schoolLeaveGuide(pl, way, "gm school guide") {
			fmt.Fprintf(nc, ">gm school guide %s：离开指引任务已接（%s）\r", who, schooldata.LeaveTypeName(way))
		} else {
			fmt.Fprintf(nc, ">gm school guide %s：没接上（见 gm school 读数与任务闸）\r", who)
		}
	case "mark", "rule":
		n, _ := strconv.Atoi(arg)
		st := &pl.roleState.School
		before := *st
		if strings.EqualFold(fields[2], "mark") {
			st.SchoolMark = int32(n)
		} else {
			st.SchoolRuleValue = int32(n)
		}
		s.npcTaskLocked(pl, func() {
			out := s.taskFrameSink(pl)
			s.schoolPush(pl, before, out)
			s.npcTaskMarkFrames(pl, out)
			s.sendTaskFrames(pl, out)
			s.sendRoleSave(pl)
		})
		s.condChanged(pl, append(append([]string(nil), schoolSources...), condSrcProp("SchoolRuleValue"))...)
		fmt.Fprintf(nc, ">gm school %s %s：已置 %d\r", strings.ToLower(fields[2]), who, n)
	default:
		for _, line := range s.gmSchoolReadout(pl) {
			fmt.Fprintf(nc, ">  %s\r", line)
		}
		fmt.Fprint(nc, usage)
	}
}

// gmSchoolReadout 门派读数（gm school <who>）。
func (s *Server) gmSchoolReadout(pl *Player) []string {
	st := &pl.roleState.School
	sc := s.schoolCatalogOf()
	catalog := s.npcTaskCatalogOf()
	lines := []string{fmt.Sprintf("门派：School=%q NewSchool=%q Force=%q LastSchool=%q 离开方式=%s SchoolMark=%d SchoolRuleValue=%d",
		st.School, st.NewSchool, st.Force, st.LastSchool, schooldata.LeaveTypeName(st.LeaveSchoolType), st.SchoolMark, st.SchoolRuleValue)}
	code := st.MemberOf()
	if code == "" && st.NewSchool != "" {
		code = st.NewSchool
	}
	if guide, ok := sc.Guide(code); ok {
		lines = append(lines, fmt.Sprintf("%s 进入门派任务：%s", code, strings.Join(s.gmSchoolTaskStates(pl, catalog, guide.EnterTasks), "；")))
	} else {
		var entries []string
		for _, g := range sc.Guides() {
			entries = append(entries, fmt.Sprintf("%s=%v", g.School, g.EnterTasks))
		}
		lines = append(lines, "进门派任务（主表 EnterSchool，完成即入门）："+strings.Join(entries, " "))
	}
	for _, guide := range sc.LeaveGuides(code) {
		state, tail := "任务不在目录里", 0
		wired := ""
		if task, ok := catalog.TaskByID(int(guide.Task)); ok {
			state = fmt.Sprintf("%d「%s」%s", task.ID, taskdata.StripRichText(task.Title), gmTaskState(pl, uint32(task.ID), task))
			if t, ok := schoolChainTail(catalog, task.ID); ok {
				tail = t
			}
		}
		if !slices.Contains(schoolLeaveWays, guide.Way) {
			wired = "（本服未接：链尾完成不离开，只有 gm school leave）"
		}
		lines = append(lines, fmt.Sprintf("%s 离开方式 %d（%s）：指引 %s → 链尾 %d%s", code, guide.Way,
			schooldata.LeaveTypeName(guide.Way), state, tail, wired))
	}
	if betray, ok := sc.Betray(code); ok {
		lines = append(lines, fmt.Sprintf("%s 叛出清理：清完成位 %d 个、剧情段 %d 个、五内 %d 个、放弃环 %d 个；删身份 %d 个",
			code, len(betray.UnCompleteTasks), len(betray.UnCompletePlots), len(betray.FiveNeiTasks), len(betray.GiveupRounds),
			len(sc.OriginDeletes(code))))
	}
	return lines
}

func (s *Server) gmSchoolTaskStates(pl *Player, catalog *taskdata.Catalog, ids []int32) []string {
	var out []string
	for _, id := range ids {
		task, ok := catalog.TaskByID(int(id))
		if !ok {
			out = append(out, fmt.Sprintf("%d（不在目录里）", id))
			continue
		}
		out = append(out, fmt.Sprintf("%d「%s」%s", task.ID, taskdata.StripRichText(task.Title), gmTaskState(pl, uint32(task.ID), task)))
	}
	return out
}
