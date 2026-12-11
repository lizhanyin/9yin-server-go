package fssoloworld

// taskgate.go 任务前置闸：一个任务此刻对某玩家能不能接——决定 NPC 主窗出不出
// 100 接取行、NPC 头顶出不出「可接」标记、服务端接不接。
//
// 四道闸全部满足才可接（都是任务主表的列）：
//
//	PreTaskLimit           前置任务任一已交；链式目标另把链式前序（AutoAcceptID
//	                       指向它的任务）并进来一起判（npcTaskPreTasksDone）
//	AcceptLimit            接取条件号全部满足：rule/condition.ini 的条件，公式
//	                       按 condition_formula.ini 展开（internal/condrule）
//	AcceptReputationLimit  声望数值 ≥ 门槛（Repute_Record）
//	NeedVip                江湖名俊在期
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

import (
	"fmt"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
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
	return evaluator
}

// taskGateView 前置闸的取值面：属性同穿戴条件（playerCondView）加门派三件；
// 记录类条件（condrule.Records）看已接 / 已交任务与声望。
type taskGateView struct {
	playerCondView
	catalog *taskdata.Catalog
}

// Prop 门派三件恒为空串——建号无门派、门派未建模，与登录数据同源（combat.go
// condProp 同口径）：「无门派」的条件成立，「某门派」的不成立。
func (v taskGateView) Prop(name string) (string, bool) {
	switch name {
	case "School", "Force", "NewSchool":
		return "", true
	}
	return v.playerCondView.Prop(name)
}

// Repute 声望数值（Repute_Record 列 1）；没有该行按 0。
func (v taskGateView) Repute(name string) int64 {
	for _, r := range v.state.Reputes {
		if r.Name == name {
			return int64(r.Count)
		}
	}
	return 0
}

// TaskStatus 已接任务的状态：各步已完成＝2 可提交，否则 0 进行中；不在已接
// 表 ok=false。
func (v taskGateView) TaskStatus(taskID int) (int64, bool) {
	if taskID <= 0 || !taskIDIn(v.state.TaskAccepted, uint32(taskID)) {
		return 0, false
	}
	if entergen.TaskSubmittable(v.state.TaskTrackOf(uint32(taskID)), v.catalog.StepsForTask(taskID)) {
		return 2, true
	}
	return 0, true
}

// TaskCompleted 任务是否已交。
func (v taskGateView) TaskCompleted(taskID int) bool {
	return taskID > 0 && taskIDIn(v.state.TaskCompleted, uint32(taskID))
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
	view := taskGateView{playerCondView{s: s, state: pl.roleState}, catalog}
	evaluator := s.taskGateEvaluator(catalog)
	for _, id := range task.AcceptLimits {
		if !evaluator.Satisfied(view, id) {
			return "接取条件 " + id + " 不满足或本服判不了"
		}
	}
	for _, limit := range task.ReputeLimits {
		if value := view.Repute(limit.Name); value < limit.Count {
			return fmt.Sprintf("声望 %s %d/%d", limit.Name, value, limit.Count)
		}
	}
	if task.NeedVip && !s.vipActiveOf(&pl.roleState, rolestate.VipTypeNormal) {
		return "需要江湖名俊"
	}
	return ""
}

// npcTaskAcceptable 前置闸是否放行。
func (s *Server) npcTaskAcceptable(pl *Player, catalog *taskdata.Catalog, task taskdata.Task) bool {
	return s.npcTaskGate(pl, catalog, task) == ""
}

// npcTaskOfferable 任务此刻是否会在玩家面前放出：前置闸放行，且——有接取
// 文案（主窗出 100 接取行），或是无接取文案的链上任务（链根 / 链式目标：
// 首谈即接，autoAcceptChainStarts）。调用方已排除已接 / 已交。
func (s *Server) npcTaskOfferable(pl *Player, catalog *taskdata.Catalog, task taskdata.Task) bool {
	return (task.AcceptMenuKey != "" || task.ChainRoot || task.ChainDriven) && s.npcTaskAcceptable(pl, catalog, task)
}
