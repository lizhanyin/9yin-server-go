package fssoloworld

// taskgate.go 任务前置闸：一个任务此刻对某玩家能不能接——决定 NPC 主窗出不出
// 100 接取行、NPC 头顶出不出「可接」标记、服务端接不接。
//
// 下面几道闸全部满足才可接（都是任务主表的列）：
//
//	PreTaskLimit           前置任务任一已交；链式目标另把链式前序（AutoAcceptID
//	                       指向它的任务）并进来一起判（npcTaskPreTasksDone）
//	AcceptLimit            接取条件号全部满足：rule/condition.ini 的条件，公式
//	                       按 condition_formula.ini 展开（internal/condrule）
//	AcceptReputationLimit  声望数值 ≥ 门槛（Repute_Record）
//	NeedVip                江湖名俊在期
//	EnterSchool            进门派任务的专闸：已有门派、或正在做别的进门派任务的不
//	                       能再接（school.go npcTaskEntryGate）
//
// 口径是「判得了才算数」：条件里本服求不了的部分（场景函数门、容器 / buff、
// 来历与剧情记录、未建模的玩家属性…）一律按不满足。求不了就放出来等于没有闸
// ——真表一万五千多条任务里带接取条件的九千多条，不判的话新号能在两千多个
// NPC 上看到六千多条接取行；客户端 form_task_main task_limit_info 对接取条件
// 也是逐条 CanSatisfyCondition、一条不满足即不可接。代价是只靠求不了的条件
// 放行的任务（如按「叛出师门类型」分支的）本服不出。
//
// 闸挂在统一的接取入口 npcTaskAcceptFrames：对话接取、链根首谈 / 进场自动
// 接取、链式接取、脚本 nx_accept_task、触发器 task accept 全部过闸。链式
// 目标在前序提交那一刻被闸下的（条件还没齐），前置齐了之后首次点到绑定
// NPC 再接（autoAcceptChainStarts）。
//
// 接了之后另有两道（npcTaskSubmitGate 提交条件、npcTaskProgressBlocked 进度声望
// 门槛），口径反过来，是「拦得住才拦」——见各自注释。接取闸放行与否随玩家状态变
// （声望、实力、身份……）：变更点的刷新走条件号索引（condchanged.go）。

import (
	"fmt"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

var (
	taskGateMu    sync.Mutex
	taskGateCat   *taskdata.Catalog
	taskGateEval  *condrule.Evaluator
	taskGateRules = npcfeed.ResolveRoot // 规则表所在的数据根（测试缝：夹具规则树）
)

// taskGateEvaluator 接取条件的求值器（internal/condrule）：只为这个任务目录
// 里全部接取条件号的闭包建树；目录换了（换数据根 / 测试换夹具）按新目录重建。
// 规则表缺席、或目录里一个接取条件号都没有返回 nil——此时带接取条件的任务
// 一律不可接。
func (s *Server) taskGateEvaluator(catalog *taskdata.Catalog) *condrule.Evaluator {
	taskGateMu.Lock()
	defer taskGateMu.Unlock()
	if taskGateCat == catalog {
		return taskGateEval
	}
	taskGateCat, taskGateEval = catalog, nil
	direct := catalog.AcceptLimitIDs()
	if len(direct) == 0 {
		return nil
	}
	evaluator, err := condrule.Load(taskGateRules(), direct)
	if err != nil {
		s.trace("npc task: 规则表装载失败（带接取条件的任务一律不可接）：%v", err)
		return nil
	}
	taskGateEval = evaluator
	s.trace("npc task: 接取条件求值器：直接条件 %d 个，闭包 %d 个，求不了 %d 个 %+v",
		len(direct), evaluator.Stats.Conditions, evaluator.Stats.Unsupported, evaluator.Stats.UnsupportedByKey)
	if evaluator.Stats.Broken != "" {
		s.trace("npc task: 条件表的 XML 补充读不了（ini/rule/condition*.xml 那一份没读）：%s", evaluator.Stats.Broken)
	}
	return evaluator
}

func taskIDIn(list []uint32, id uint32) bool {
	for _, v := range list {
		if v == id {
			return true
		}
	}
	return false
}

// npcTaskGate 前置闸：任务此刻对玩家是否可接。返回不可接的原因（留痕用），
// 空串＝可接。四道闸与口径见文件头。catalog 由调用方给（调用方手里都有）——
// 闸门在标记刷新里逐任务跑，每次去 npcTaskCatalogOf 重新解析数据根的话，
// 线上没设 NINEYIN_DATA_ROOT、走的是目录探测，一个任务就是一串 stat。
func (s *Server) npcTaskGate(pl *Player, catalog *taskdata.Catalog, task taskdata.Task) string {
	if !task.Gated() {
		return ""
	}
	if !npcTaskPreTasksDone(pl, task) {
		pre := append(append([]int(nil), task.PreTasks...), task.ChainFrom...)
		return fmt.Sprintf("前置任务 %v 未完成", pre)
	}
	if why := s.npcTaskEntryGate(pl, catalog, task); why != "" {
		return why
	}
	// 取值面是统一的那一份（condview.go）：接取条件里的属性比较、已接 / 已交任务、
	// 声望数值与等级、背包、内功层数、身份、时间窗……都从它取。目录由调用方给。
	view := s.condViewOf(pl, catalog)
	evaluator := s.taskGateEvaluator(catalog)
	for _, id := range task.AcceptLimits {
		if !evaluator.Satisfied(view, id) {
			return "接取条件 " + id + " 不满足或本服判不了"
		}
	}
	return s.npcTaskReputeVipGate(pl, task, view)
}

// npcTaskReputeVipGate 接取闸的声望与名俊两道（单独成函数：条件号索引按来源判
// 「这个任务的门槛用不用得到」时，这两道不走求值器，condchanged.go）。
func (s *Server) npcTaskReputeVipGate(pl *Player, task taskdata.Task, view *condView) string {
	for _, limit := range task.ReputeLimits {
		if value := view.reputeValue(limit.Name); value < limit.Count {
			return fmt.Sprintf("声望 %s %d/%d", limit.Name, value, limit.Count)
		}
	}
	if task.NeedVip && !s.vipActiveOf(&pl.roleState, rolestate.VipTypeNormal) {
		return "需要江湖名俊"
	}
	return ""
}

// npcTaskSubmitGate 提交闸：任务此刻交不交得了（主表 SubmitLimit / SubmitLimitNew）。
// 返回拦下它的提交条件号，空串＝可交。显式提交（提交窗确认 201）与自动提交都过
// 这一道（npcTaskCompleteFrames）。
//
// 口径与接取闸相反，是「拦得住才拦」（condrule 的 Blocked）：提交条件里本服判得了
// 的部分确实不满足才拦，判不了的按满足。目标已经打完的任务卡在提交上比放过去伤得
// 多——真表 174 条带提交条件的任务里，入门任务（拜入少林 / 拜入师门 24 条）的提交
// 条件 121669 在条件表里都没有，严口径就是谁也入不了门派。提交条件也不并进接取闸：
// 「坐忘功修炼」「冰释前嫌」的提交条件是坐忘功 2 层，接的时候本来就不满足（任务
// 就是引你去练的）。被拦的自动提交任务停在「目标已满」，条件齐了由
// npcTaskSubmitRetry 补交；客户端提交窗的限制栏（task_limit_info(…, 1)）自己也会把
// 没满足的逐条列出来。
func (s *Server) npcTaskSubmitGate(pl *Player, catalog *taskdata.Catalog, task taskdata.Task) string {
	if len(task.SubmitLimits) == 0 {
		return ""
	}
	view := s.condViewOf(pl, catalog)
	evaluator := s.taskGateEvaluator(catalog)
	for _, id := range task.SubmitLimits {
		if evaluator.Blocked(view, id) {
			return id
		}
	}
	return ""
}

// npcTaskProgressBlocked 进度声望门槛（主表 ReputationLimit，字段字典「声望限制新，
// 接任务后无法完成进度」）：接了之后该项声望跌到线下，目标进度不记。返回没够的
// 那一条，空串＝不拦。真表 77 行。
func (s *Server) npcTaskProgressBlocked(pl *Player, task taskdata.Task) string {
	if len(task.ProgressReputes) == 0 {
		return ""
	}
	view := s.condViewOf(pl, nil)
	for _, limit := range task.ProgressReputes {
		if value := view.reputeValue(limit.Name); value < limit.Count {
			return fmt.Sprintf("声望 %s %d/%d", limit.Name, value, limit.Count)
		}
	}
	return ""
}

// npcTaskAcceptable 前置闸是否放行。
func (s *Server) npcTaskAcceptable(pl *Player, catalog *taskdata.Catalog, task taskdata.Task) bool {
	return s.npcTaskGate(pl, catalog, task) == ""
}

// npcTaskOfferable 任务此刻是否会在玩家面前放出：没在做、已交且不能再接的不算
// （npcTaskDone：不可重复，或重复任务这一轮还没到——taskrepeat.go），前置闸放行，且
// ——有接取文案（主窗出 100 接取行），或是无接取文案的链上任务（链根 / 链式目标：
// 首谈即接，autoAcceptChainStarts）。调用方已排除已接。主表 NotShowMenu 带位 1 的
// 任务不出接取行（字典「（支线专用）1 不显示接任务菜单」），也就不算放出——头顶
// 不出可接标记；链上的照旧首谈即接。
func (s *Server) npcTaskOfferable(pl *Player, catalog *taskdata.Catalog, task taskdata.Task) bool {
	return !s.npcTaskDone(pl, task) &&
		(task.AcceptMenuKey != "" && !task.HidesAcceptMenu() || task.ChainRoot || task.ChainDriven) &&
		s.npcTaskAcceptable(pl, catalog, task)
}
