package fssoloworld

// originrule.go 身份的条件面：主表 ActiveConditions（激活）/ GetConditions（领取）是
// condition.ini 的条件号用 & 与、| 或接成的表达式，按统一取值面（condview.go）求值；
// 状态变了按条件号索引只重判受影响的身份，并驱动客户端刷新。
//
//	NINEYIN_ORIGIN_MODE=conditions（缺省）  激活＝激活条件满足，领取＝已激活且领取条件
//	                                      满足；登录时激活集按条件重算。
//	NINEYIN_ORIGIN_MODE=all                旧口径：登录全量激活、700 / 705 照单全收。
//
// 口径是严的：条件里本服求不了的部分按不满足（与接取闸同）——没有数据的系统（帮会、
// 婚姻、师徒、好友…）支撑的身份不激活，免得下游任务按「身份已获得」放出来。
//
// 客户端那头（form_origin.lua on_command_update_origin）：收到 refresh_origin_condition
// [条件号] 就重判引用这个条件号的身份——可激活的自动发 700、可领取的挂「身份」请求并发
// 706；[0, 身份号] 只重判那一个身份。所以服务端只需报「哪些条件的值变了」：
//
//	登录       激活集按条件重算（只改状态，表随就绪簇整推）+ origin_check_delete.ini 清理；
//	           就绪簇之后全量重判一遍，把可领取而没通知过的报给客户端。
//	条件变更   condChanged → condRefreshOrigins：激活条件落在受影响条件号上的身份重判，
//	           新满足的置激活、推 Origin_Active 行；可领取而没通知过的报
//	           refresh_origin_condition [0, 身份号]。
//	700        客户端判「可激活」后发来：服务端再按激活条件判一次。
//	705        客户端判「可领取」后发来：服务端按「已激活 + 领取条件」判一次；领到之后
//	           读「它已获得」的条件都算变了（下游身份线、任务条件跟着重判）。
//	706        客户端的「请求通知」：记 OriginNotified（Origin_Notify 位图由它来）。

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/origindata"
)

// originAllMode 旧口径开关（见文件头）。
func originAllMode() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("NINEYIN_ORIGIN_MODE")), "all")
}

// originExpr 一个身份的两条表达式（已编译）与表达式里直接写的条件号。
type originExpr struct {
	activeText, getText   string
	active, get           *condrule.Expr
	activeAtoms, getAtoms []string
}

// originRules 身份的条件面：求值器只为全部表达式里出现的条件号建树；bySource 是条件号
// 索引（来源键 → 表达式里直接写它的条件号）。按身份目录 + 规则根缓存。
type originRules struct {
	evaluator *condrule.Evaluator
	exprs     map[int32]*originExpr
	bySource  map[string]map[string]bool
}

var (
	originRulesMu  sync.Mutex
	originRulesKey string
	originRulesVal *originRules
)

// dropOriginRules 测试用：丢掉缓存的条件面（夹具目录的地址会被复用）。
func dropOriginRules() {
	originRulesMu.Lock()
	originRulesKey, originRulesVal = "", nil
	originRulesMu.Unlock()
}

// originRulesOf 身份目录的条件面（目录或规则根换了重建）。
func (s *Server) originRulesOf() *originRules {
	catalog := s.originCatalogOf()
	root := taskGateRules()
	originRulesMu.Lock()
	defer originRulesMu.Unlock()
	key := fmt.Sprintf("%p|%s", catalog, root)
	if originRulesVal != nil && originRulesKey == key {
		return originRulesVal
	}
	originRulesKey, originRulesVal = key, buildOriginRules(catalog, root)
	return originRulesVal
}

// buildOriginRules 给目录里全部身份的表达式建求值器与条件号索引。规则表缺席时求值器
// 为 nil——写了表达式的条件一律按不满足。
func buildOriginRules(catalog *origindata.Catalog, root string) *originRules {
	rules := &originRules{exprs: make(map[int32]*originExpr, catalog.Len()), bySource: map[string]map[string]bool{}}
	atoms := map[string]bool{}
	catalog.Each(func(o origindata.Origin) bool {
		x := &originExpr{activeText: strings.TrimSpace(o.Active), getText: strings.TrimSpace(o.Get),
			activeAtoms: origindata.SplitExpr(o.Active), getAtoms: origindata.SplitExpr(o.Get)}
		rules.exprs[o.ID] = x
		for _, atom := range append(append([]string(nil), x.activeAtoms...), x.getAtoms...) {
			atoms[atom] = true
		}
		return true
	})
	direct := make([]string, 0, len(atoms))
	for atom := range atoms {
		direct = append(direct, atom)
	}
	sort.Strings(direct)
	evaluator, err := condrule.Load(root, direct)
	if err != nil {
		return rules
	}
	rules.evaluator = evaluator
	// 条件号索引：与任务的条件号索引同一个拼法（condchanged.go condLeafSources）。
	leafSources := make(map[string][]string, len(direct))
	for _, atom := range direct {
		for _, leafID := range evaluator.Leaves(atom) {
			srcs, done := leafSources[leafID]
			if !done {
				if leaf, ok := evaluator.Leaf(leafID); ok {
					srcs = condLeafSources(leaf)
				}
				leafSources[leafID] = srcs
			}
			for _, src := range srcs {
				set := rules.bySource[src]
				if set == nil {
					set = make(map[string]bool)
					rules.bySource[src] = set
				}
				set[atom] = true
			}
		}
	}
	for _, x := range rules.exprs {
		if x.activeText != "" {
			x.active, _ = evaluator.Compile(x.activeText) // 编译不了（语法不对）的留 nil：求值恒假
		}
		if x.getText != "" {
			x.get, _ = evaluator.Compile(x.getText)
		}
	}
	return rules
}

// activeOK 激活条件此刻满足（没写＝满足；写了而求不了＝不满足）。
func (r *originRules) activeOK(view condrule.View, id int32) bool {
	x := r.exprs[id]
	return x == nil || x.activeText == "" || x.active != nil && x.active.Satisfied(view)
}

// getOK 领取条件此刻满足（没写＝满足；写了而求不了＝不满足）。
func (r *originRules) getOK(view condrule.View, id int32) bool {
	x := r.exprs[id]
	return x == nil || x.getText == "" || x.get != nil && x.get.Satisfied(view)
}

// atomKnown 单个条件号判不判得了（整支可求）。登录清理是删档，判不了的不动它。
func (r *originRules) atomKnown(cond int32) bool {
	return r.evaluator != nil && r.evaluator.Known(strconv.Itoa(int(cond)))
}

// atomOK 单个条件号此刻满足（origin_check_delete.ini 的登录清理用）。
func (r *originRules) atomOK(view condrule.View, cond int32) bool {
	return r.evaluator != nil && r.evaluator.Satisfied(view, strconv.Itoa(int(cond)))
}

// affectedAtoms 这些来源对应的表达式条件号（nil＝全量；与任务索引同形）。
func (r *originRules) affectedAtoms(sources map[string]bool) map[string]bool {
	if sources[condSrcAny] {
		return nil
	}
	var atoms map[string]bool
	for src := range sources {
		for atom := range r.bySource[src] {
			if atoms == nil {
				atoms = make(map[string]bool)
			}
			atoms[atom] = true
		}
	}
	return atoms
}

// sweptSources 定时扫用的来源集：索引里除热来源外的全部（同任务索引的口径）。
func (r *originRules) sweptSources() map[string]bool {
	sources := make(map[string]bool, len(r.bySource))
	for src := range r.bySource {
		sources[src] = true
	}
	for _, src := range condHotSources {
		delete(sources, src)
	}
	return sources
}

// originRefresh 身份重判。atoms nil＝全部；否则只看表达式条件号落在 atoms 里的身份。
// 没激活、没领取的：激活条件此刻满足就置激活、推 Origin_Active 行；已激活没领取、
// 可领取而还没通知过的：推 refresh_origin_condition [0, 身份号]。返回是否有身份新激活。
func (s *Server) originRefresh(pl *Player, atoms map[string]bool) bool {
	if !pl.haveRoleState || originAllMode() {
		return false
	}
	rules := s.originRulesOf()
	st := &pl.roleState
	view := s.condViewOf(pl, nil)
	changed := false
	s.originCatalogOf().Each(func(o origindata.Origin) bool {
		id := o.ID
		x := rules.exprs[id]
		if x == nil || intSetHas(st.OriginGotten, id) {
			return true
		}
		if !intSetHas(st.OriginActivated, id) {
			if atoms != nil && !condListTouches(x.activeAtoms, atoms) || !rules.activeOK(view, id) {
				return true
			}
			st.OriginActivated, _ = intSetAdd(st.OriginActivated, id)
			changed = true
			s.pushOriginRow(pl, entergen.RecordOriginActive, st.OriginActivated, id)
			s.trace("origin: %d（%s）激活条件满足，置激活 client=%d", id, o.Group, pl.Conn1)
			if x.getText != "" {
				return true // 领取另有条件：等它的条件变更再通知
			}
		}
		if intSetHas(st.OriginNotified, id) || !rules.getOK(view, id) {
			return true
		}
		if x.getText != "" && atoms != nil && !condListTouches(x.getAtoms, atoms) {
			return true
		}
		frame, err := entergen.KeyedMessageFrame("refresh_origin_condition", entergen.CustomInt(0), entergen.CustomInt(id))
		if err != nil {
			return false
		}
		s.sendToClient(pl, frame)
		return true
	})
	if changed {
		s.sendRoleSave(pl)
	}
	return changed
}

// originLoginRebuild 登录（条件模式）：激活集按条件重算——已领取的照旧算激活，其余
// 激活条件此刻满足的才算（旧口径「全量激活」的档登录一次就收回来）；再按
// origin_check_delete.ini 做登录清理。只改状态不发帧（表随就绪簇整推）。返回是否改了档。
func (s *Server) originLoginRebuild(pl *Player) bool {
	if !pl.haveRoleState {
		return false
	}
	st := &pl.roleState
	rules := s.originRulesOf()
	view := s.condViewOf(pl, nil)
	kept := make([]int32, 0, len(st.OriginActivated))
	for _, id := range st.OriginActivated {
		if intSetHas(st.OriginGotten, id) || rules.activeOK(view, id) {
			kept = append(kept, id)
		} else {
			s.trace("origin: %d 激活条件不再满足，登录收回激活 client=%d", id, pl.Conn1)
		}
	}
	for _, id := range s.originCatalogOf().IDs() {
		if intSetHas(kept, id) {
			continue
		}
		// 已领取的都算激活（激活集里漏了它的旧档补上）；其余看激活条件。
		if !intSetHas(st.OriginGotten, id) && !rules.activeOK(view, id) {
			continue
		}
		kept = append(kept, id)
	}
	changed := len(kept) != len(st.OriginActivated)
	st.OriginActivated = kept
	for _, rule := range s.originCatalogOf().LoginDeletes() {
		// 判不了的不删：规则表缺席、或条件里有本服求不了的叶子。删除收不回来（已领奖
		// 位一起清，等于奖励能重领），只有判得了且确实不满足才清。
		if !rules.atomKnown(rule.Cond) || rules.atomOK(view, rule.Cond) {
			continue
		}
		for _, id := range rule.Origins {
			before := len(st.OriginActivated) + len(st.OriginGotten) + len(st.OriginPrized)
			st.OriginActivated = intSetDel(st.OriginActivated, id)
			st.OriginGotten = intSetDel(st.OriginGotten, id)
			st.OriginPrized = intSetDel(st.OriginPrized, id)
			if before != len(st.OriginActivated)+len(st.OriginGotten)+len(st.OriginPrized) {
				changed = true
				s.trace("origin: 登录清理：条件 %d 不满足，删除身份 %d client=%d", rule.Cond, id, pl.Conn1)
			}
		}
	}
	return changed
}

// intSetDel 从集合里去掉一个值（没有就原样返回）。
func intSetDel(set []int32, v int32) []int32 {
	if i := slices.Index(set, v); i >= 0 {
		return slices.Delete(set, i, i+1)
	}
	return set
}

// originExplain 一个身份两条表达式的逐条件读数（gm origin why）：每个条件号一行。
func (s *Server) originExplain(pl *Player, id int32) []string {
	origin, ok := s.originCatalogOf().Lookup(id)
	if !ok {
		return []string{fmt.Sprintf("身份 %d 不在目录里", id)}
	}
	rules := s.originRulesOf()
	view := s.condViewOf(pl, nil)
	x := rules.exprs[id]
	var lines []string
	line := func(what, text string, atoms []string, ok bool) {
		if text == "" {
			lines = append(lines, what+"：没写条件（算满足）")
			return
		}
		state := "不满足"
		if ok {
			state = "满足"
		}
		if rules.evaluator == nil {
			lines = append(lines, what+"："+text+"（规则表缺席，按不满足）")
			return
		}
		lines = append(lines, fmt.Sprintf("%s：%s ［%s］", what, text, state))
		for _, atom := range atoms {
			lines = append(lines, "  "+gmCondLine(rules.evaluator, view, atom))
			if rules.evaluator.Key(atom) != "formula" {
				continue
			}
			for _, leaf := range rules.evaluator.Leaves(atom) { // 公式号引用的条件逐个列出
				lines = append(lines, "      "+gmCondLine(rules.evaluator, view, leaf))
			}
		}
	}
	if x == nil {
		return []string{"条件面没建起来"}
	}
	line("激活条件", x.activeText, x.activeAtoms, rules.activeOK(view, id))
	line("领取条件", x.getText, x.getAtoms, rules.getOK(view, id))
	return append(lines, fmt.Sprintf("分类：Type1=%d Type2=%s Level=%d Line=%s", origin.Kind, origin.Group, origin.Level, origin.Line))
}
