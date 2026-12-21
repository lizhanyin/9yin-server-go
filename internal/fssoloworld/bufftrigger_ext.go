package fssoloworld

// bufftrigger_ext.go 事件触发引擎的扩展面（v1.8，2026-12-19；设计书 §十四）：触发表 v1.8 加的条件词、
// 作用对象与动作列——状态的有无与层数、对方的血量 / 背后 / 受控、禁地、招式的节拍；施加者 / 范围内
// 敌对 / 队友；摘状态 / 消耗 / 延时 / 控制 / 起始层数。骨架（枚举载体、冷却、计次、几率）在
// bufftrigger.go。与黑金的对应：效果表的 TargetType（自己 / 施加者 / 目标 / 事件对象）与 FuncNo 目录
// （加 buff 带层数、清除 buff、按种类控制、扣属性），这里各是一列；光环（EffectRange / HaloBuffer）是
// enemies:R / allies:R。
//
// 锁：同 bufftrigger.go——事件循环上、各战斗锁之外调；st.mu 内只动战斗列表、资源与计数表。

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

// removeCarrier Remove 列里的 carrier：载体自己（一次性标记触发后摘掉）。
const removeCarrier = "carrier"

// maxTrigPending 嵌在触发的动作里排下的事件一轮最多发这么多（互相触发不止时丢掉多的）。
const maxTrigPending = 64

// pendingTrigger 排着的一个事件（挂的 buff 叠层 / 到期时人还在触发的动作里）。
type pendingTrigger struct {
	sink *frameSink
	ev   triggerEvent
	c    triggerCarrier
}

// ---- 条件 ----

// condExt v1.8 的条件词（triggerCondOK 先问这里）：不是这一族返回 handled=false。对方类的条件没有
// 对手方时一律不成立（同 player / tbuff:）。
func (s *Server) condExt(pl *Player, cond string, ev triggerEvent) (handled, ok bool) {
	self, other := playerHandle(pl), ev.other
	switch {
	case strings.HasPrefix(cond, bufftrigger.CondNoBuff):
		return true, s.absent(self, cond[len(bufftrigger.CondNoBuff):])
	case strings.HasPrefix(cond, bufftrigger.CondNoTargetBuff):
		return true, other.Valid() && s.absent(other, cond[len(bufftrigger.CondNoTargetBuff):])
	case strings.HasPrefix(cond, bufftrigger.CondBuffN), strings.HasPrefix(cond, bufftrigger.CondTargetBuffN):
		onOther := strings.HasPrefix(cond, bufftrigger.CondTargetBuffN)
		id, n, parsed := cutLayers(cond, cond[:strings.Index(cond, ":")+1])
		who := self
		if onOther {
			who = other
		}
		return true, parsed && who.Valid() && s.stacksOf(who, id) >= n
	case strings.HasPrefix(cond, bufftrigger.CondTargetHPBelow), strings.HasPrefix(cond, bufftrigger.CondTargetHPAbove):
		target := s.combatantOf(other)
		if target == nil || target.maxHP <= 0 {
			return true, false
		}
		percent, err := strconv.Atoi(cond[len(bufftrigger.CondTargetHPBelow):])
		return true, err == nil && strings.HasPrefix(cond, bufftrigger.CondTargetHPBelow) == (target.hp*100 < percent*target.maxHP)
	case cond == bufftrigger.CondBack:
		return true, s.combatantOf(other).behind(s.combatantOf(self)) // 我在对方背后
	case cond == bufftrigger.CondNPC:
		return true, other.Kind == script.KindNPC
	case strings.HasPrefix(cond, bufftrigger.CondTargetCtrl):
		target := s.combatantOf(other)
		return true, target != nil && target.has(cond[len(bufftrigger.CondTargetCtrl):])
	case cond == bufftrigger.CondTargetNoParry:
		target := s.combatantOf(other)
		return true, target != nil && target.cantParry
	case cond == bufftrigger.CondTargetMale:
		target := s.combatantOf(other)
		return true, target != nil && target.male
	case cond == bufftrigger.CondClone:
		return true, pl.cloneInst != nil
	case cond == bufftrigger.CondFirstHit, cond == bufftrigger.CondLastHit:
		index, total := pl.castBeat()
		if cond == bufftrigger.CondFirstHit {
			return true, index == 1
		}
		return true, total > 0 && index == total
	case cond == bufftrigger.CondRecast:
		return true, ev.skill != "" && pl.lastCastSkill() == ev.skill
	case strings.HasPrefix(cond, bufftrigger.CondRule), strings.HasPrefix(cond, bufftrigger.CondTargetRule):
		id, onOther := strings.CutPrefix(cond, bufftrigger.CondTargetRule)
		if !onOther {
			id, _ = strings.CutPrefix(cond, bufftrigger.CondRule)
		}
		who := self
		if onOther {
			who = other
		}
		return true, s.triggerRuleOK(who, id)
	}
	return false, true
}

// ---- 条件号的引用（c: / tc:，v1.14）----

// triggerRuleIDs 触发行 c: / tc: 引用到的条件号（去重、表序）；别的条件词不算。求值器同事件总线
// 触发器的 rule 条件共用一个（triggerCondEvaluator）。
func triggerRuleIDs(cat *bufftrigger.Catalog) []string {
	var out []string
	seen := map[string]bool{}
	cat.Each(func(t bufftrigger.Trigger) bool {
		for _, cond := range t.CondList() {
			if id := strings.TrimPrefix(strings.TrimPrefix(cond, bufftrigger.CondRule), bufftrigger.CondTargetRule); id != cond && id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		return true
	})
	return out
}

// triggerRuleOK 规则表的一个条件号在 who 身上满不满足：玩家的取值面同任务闸 / 身份条件
// （condview.go），NPC 只有血量与在身状态答得出。人不在、条件表没装上、条件求不了＝不成立
// （同别的对方类条件）。
func (s *Server) triggerRuleOK(who script.Handle, id string) bool {
	e := s.triggerCondEvaluator()
	if e == nil || !who.Valid() {
		return false
	}
	switch who.Kind {
	case script.KindPlayer:
		if pl := s.playerByKey(who.ID); pl != nil {
			return e.Satisfied(s.condViewOf(pl, nil), id)
		}
	case script.KindNPC:
		if c := s.combatantOf(who); c != nil {
			return e.Satisfied(&npcCondView{s: s, h: who, hp: c.hp, maxHP: c.maxHP}, id)
		}
	}
	return false
}

// npcCondView NPC 的取值面：血量（战斗体读面的快照）与在身状态（战斗在身列表）；别的属性、
// 记录行、位图一概取不到。
type npcCondView struct {
	s         *Server
	h         script.Handle
	hp, maxHP int
}

// Records 是运行时按接口断言取的：方法名或签名写错编译不报，NPC 上的在身状态条件会悄悄恒不成立。
var _ condrule.Records = (*npcCondView)(nil)

func (v *npcCondView) Prop(name string) (string, bool) {
	switch name {
	case "HP":
		return strconv.Itoa(v.hp), true
	case "MaxHP":
		return strconv.Itoa(v.maxHP), true
	case "HPRatio":
		return strconv.Itoa(int(hpRatio(v.hp, v.maxHP))), true
	}
	return "", false
}

func (v *npcCondView) Container(name, id, prop string) (int64, bool) {
	if name != "BufferContainer" {
		return 0, false
	}
	found, known := int64(0), false
	v.s.withBuffs(v.h, func(list *[]combatBuff) { found, known = liveBuff(*list, id, prop) })
	return found, known || prop == ""
}

func (v *npcCondView) Cell(string, string, int) (int64, bool) { return 0, false }
func (v *npcCondView) Flag(string, int64) bool                { return false }

// absent 目标身上没有某个状态（状态号空的不算成立）。
func (s *Server) absent(target script.Handle, id string) bool {
	return id != "" && target.Valid() && !s.buffOn(target, id)
}

// cutLayers 「<前缀><状态号>:<层数>」拆开。
func cutLayers(cond, prefix string) (id string, n int, ok bool) {
	id, layers, cut := strings.Cut(strings.TrimPrefix(cond, prefix), ":")
	n, err := strconv.Atoi(layers)
	return id, n, cut && id != "" && err == nil && n > 0
}

// castBeat 这一招打到第几击 / 共几击（resolveSkillHit 期间才有；其余时候 0）。
func (pl *Player) castBeat() (index, total int) {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.beat, st.beats
}

// lastCastSkill 上一次受理的招（「再次施展」：cast 事件在受理之后发，这时 lastCast 已经是这一招）。
func (pl *Player) lastCastSkill() string {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.prevCast
}

// ---- 作用对象 ----

// triggerExtTargets v1.8 的作用对象：caster（载体的施加者）、enemies:R（自己 R 米内的敌对目标：过得了
// 攻击门的玩家＋打得着的 NPC，走招式索敌的同一套）、allies:R（R 米内的队友，含自己）、mates:R（同上，
// 不含自己；v1.13）。不是这一族返回
// ok=false。
func (s *Server) triggerExtTargets(ev triggerEvent, t bufftrigger.Trigger, c triggerCarrier) (out []script.Handle, ok bool) {
	self, pl := playerHandle(ev.owner), ev.owner
	switch {
	case t.Target == bufftrigger.TargetCaster:
		if c.caster.Valid() {
			return []script.Handle{c.caster}, true
		}
		return nil, true
	case strings.HasPrefix(t.Target, bufftrigger.TargetEnemies), strings.HasPrefix(t.Target, bufftrigger.TargetAllies),
		strings.HasPrefix(t.Target, bufftrigger.TargetMates):
		enemies := strings.HasPrefix(t.Target, bufftrigger.TargetEnemies)
		withSelf := !strings.HasPrefix(t.Target, bufftrigger.TargetMates) // mates:R 是队友、不含自己（allies:R 含）
		radius, _ := strconv.ParseFloat(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(t.Target, bufftrigger.TargetEnemies),
			bufftrigger.TargetAllies), bufftrigger.TargetMates), 64)
		if enemies {
			def := skilldata.Definition{HitShape: skilldata.Shape{Kind: 1, Para2: radius}}
			for _, victim := range s.skillPlayerTargets(pl, def, skillCast{}) {
				out = append(out, playerHandle(victim))
			}
			for _, f := range s.skillTargets(pl, def, skillCast{}) {
				out = append(out, npcHandle(f))
			}
			return out, true
		}
		origin := pl.roleState.Position
		out := []script.Handle{}
		if withSelf {
			out = append(out, self)
		}
		pl.npcMu.Lock()
		scene := pl.npcScene
		pl.npcMu.Unlock()
		if team := pl.team; team != nil && scene != "" { // 队友要在同一个场景里（同 skillPlayerTargets）：别的地图上坐标重叠的不算
			for _, m := range team.members {
				m.npcMu.Lock()
				same := m.npcScene == scene
				m.npcMu.Unlock()
				pos := m.roleState.Position
				if m != pl && same && m.State == PlOnline && math.Hypot(pos[0]-origin[0], pos[2]-origin[2]) <= radius {
					out = append(out, playerHandle(m))
				}
			}
		}
		return out, true
	}
	return nil, false
}

// triggerTargets 这一行动作的落点：self（缺省）/ 对手方（victim、attacker 同义）/ aimed（出招选中的那一个人，
// 不过攻击门；v1.13）/ caster、enemies:R、allies:R、mates:R
// （上面）。没有落点＝false：对手类的行没有对手方（出招没选目标）、范围里一个人都没有、载体没有施加者——
// 这一行不算触发（不扣消耗、不计数、不起冷却）。Lua 行自己找目标，落点只当占位。
func (s *Server) triggerTargets(ev triggerEvent, t bufftrigger.Trigger, c triggerCarrier) ([]script.Handle, bool) {
	self := playerHandle(ev.owner)
	if t.Target == skilldesc.TargetSelf || t.Lua != "" {
		return []script.Handle{self}, true
	}
	if t.Target == bufftrigger.TargetAimed { // 出招选中的那一个人（给队友挂状态的有益行）：没选目标不算触发
		if ev.aimed.Valid() {
			return []script.Handle{ev.aimed}, true
		}
		return nil, false
	}
	if ext, ok := s.triggerExtTargets(ev, t, c); ok {
		return ext, len(ext) > 0
	}
	if ev.other.Valid() {
		return []script.Handle{ev.other}, true
	}
	return nil, false
}

// ---- 动作 ----

// triggerStacksWant Add 的起始层数（Stacks 列）：数字，或 like:状态号——目标身上那个状态的层数。
func (s *Server) triggerStacksWant(target script.Handle, spec string) int {
	if id, like := strings.CutPrefix(spec, "like:"); like {
		return s.stacksOf(target, id)
	}
	n, _ := strconv.Atoi(spec)
	return n
}

// retuneStacks 把目标身上一个叠层 buff 的层数直接设成 n（上限照旧）；帧同叠层那一拍（stackBuff）。
// shortcut: 不刷新到期时刻；要刷新的在描述里另写一行。
func (s *Server) retuneStacks(sink *frameSink, target script.Handle, id string, n int) {
	var buff combatBuff
	found := false
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if b := (*list)[i]; b.id == id {
				top := b.overlay // 逐级行没写叠加上限的按不设上限
				if top <= 0 {
					top = n
				}
				b.stacks = min(max(n, 1), top)
				(*list)[i], buff, found = b, b, true
			}
		}
	})
	if !found {
		return
	}
	m169 := s.buffFrameFlag(buffFlagStack, target, buff)
	if target.Kind != script.KindPlayer {
		if f := s.fighterByHandle(target.ID); f != nil {
			s.syncNPCBuffAttach(f, buff)
		}
		sink.pub(m169, nil)
		return
	}
	if pl := s.playerByKey(target.ID); pl != nil {
		s.sinkBuffCluster(sink, target, m169, s.buffAttachOwnFrames(pl, &buff), true)
	}
}

// triggerRemove 摘状态（Remove 列，按 Target；carrier＝载体自己，摘在自己身上）。
func (s *Server) triggerRemove(sink *frameSink, ev triggerEvent, target script.Handle, t bufftrigger.Trigger, c triggerCarrier) {
	for _, id := range strings.Split(t.Remove, ",") {
		if id == removeCarrier {
			if c.buff {
				s.takeBuff(sink, playerHandle(ev.owner), c.id)
			}
			continue
		}
		s.takeBuff(sink, target, id)
	}
}

// triggerControl 按种类施加控制（Ctrl 列「种类号:毫秒」）：走命中受控的同一条路（nx_control 同一个
// 入口），施法者是载体所在的人，位移类从这个人的位置推开。帧进调用方的汇：排在触发它的那一击之后
// （官服的次序是命中帧在前、受控挂载簇在后），不另起汇当场发。
func (s *Server) triggerControl(sink *frameSink, ev triggerEvent, target script.Handle, ctrl string) {
	kind, ms, _ := strings.Cut(ctrl, ":")
	v := s.controlVictimOf(target)
	if v == nil || !s.victimAlive(v) {
		return
	}
	n, _ := strconv.Atoi(ms)
	self := playerHandle(ev.owner)
	if v.npc != nil {
		sink.subject(v.npc)
	}
	s.applyControl(sink, v, kind, self, ev.owner.roleState.Position, s.objectValue(self), n)
}

// triggerCost 消耗（Cost 列）拆开：hp / mp 的点数，或状态的层数（all＝全部）。
func triggerCost(cost string) (key string, n int, all bool) {
	key, rest, _ := strings.Cut(cost, ":")
	n, _ = strconv.Atoi(rest)
	return key, n, rest == "all"
}

// triggerAfford 消耗够不够（不够这一行不触发、不计数、不起冷却）：扣血至少留 1 点。
func (s *Server) triggerAfford(pl *Player, cost string) bool {
	key, n, all := triggerCost(cost)
	if key != "hp" && key != "mp" {
		return all || s.stacksOf(playerHandle(pl), key) >= n
	}
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	if key == "hp" {
		return st.live.hp-n >= 1
	}
	return st.mp >= n
}

// triggerPay 扣消耗（触发那一刻；DelayMS 的行也在触发那一刻扣）：扣血的帧同直接回血（HPRatio / HP）、
// 扣内力同回内力（MPRatio / MP），扣层数的帧同叠层那一拍；层数扣光的摘状态。
func (s *Server) triggerPay(sink *frameSink, pl *Player, cost string) {
	key, n, all := triggerCost(cost)
	if key != "hp" && key != "mp" {
		self := playerHandle(pl)
		if have := s.stacksOf(self, key); all || have <= n {
			s.takeBuff(sink, self, key)
		} else {
			s.retuneStacks(sink, self, key, have-n)
		}
		return
	}
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	var frames func()
	if key == "mp" {
		after := max(st.mp-n, 0)
		st.mp = after
		maxMP := playerMaxMP(pl)
		frames = func() {
			sink.playerPriv(pl, "MPRatio", entergen.Int32Value(mpRatio(after, maxMP)))
			sink.playerPriv(pl, "MP", entergen.Int32Value(int32(after)))
		}
	} else {
		before := st.live.hp
		st.live.hp = max(st.live.hp-n, 1)
		after := st.live.hp
		ratio, ratioOK := int32(0), false
		if after != before {
			ratio, ratioOK = st.live.hpRatioChange() // 有基线副作用：只在真要发帧时调
		}
		frames = func() {
			if ratioOK {
				sink.playerPriv(pl, "HPRatio", entergen.Int32Value(ratio))
			}
			sink.playerPriv(pl, "HP", entergen.Int32Value(int32(after)))
		}
	}
	st.mu.Unlock()
	frames()
	s.vitalsMirror(pl, sink)
}

// triggerDelay 动作延后（DelayMS 列）：落点在触发那一刻就定了（targets），到点再做。到点时人已离场 /
// 回选角就不做。
func (s *Server) triggerDelay(ev triggerEvent, t bufftrigger.Trigger, c triggerCarrier, targets []script.Handle) {
	s.after(time.Duration(t.DelayMS)*time.Millisecond, func() {
		if ev.owner.State != PlOnline {
			return
		}
		late := s.sinkFor(ev.owner) // 带受众的汇：本人那一份的帧要有对象号
		s.triggerApply(late, ev, t, c, targets)
		late.flush()
	})
}

// ---- 事件：明确的载体 ----

// fireCarrierEvent 一个明确的载体上的一次事件（expire / stack：buff 刚到期、刚叠层，枚举身上的列表
// 拿不到）。嵌在触发的动作里（行挂的 buff 当场叠层）就排到外层发完了再发。帧进 sink、不在这里发：
// 调用方的那一拍还没排完（中途 flush 会把它前头的生存值帧提前发出去，stance_test 的帧序），
// 由调用方最后一起发。
func (s *Server) fireCarrierEvent(sink *frameSink, ev triggerEvent, c triggerCarrier) {
	if ev.owner == nil || sink == nil {
		return
	}
	if s.luaObjs.inTrigger() {
		if len(s.trigPending) < maxTrigPending {
			s.trigPending = append(s.trigPending, pendingTrigger{sink, ev, c})
		}
		return
	}
	s.luaObjs.triggerDepth++
	s.fireCarrier(sink, ev, c)
	s.flushPendingTriggers()
	s.luaObjs.triggerDepth--
}

// flushPendingTriggers 排着的事件接着发（还在触发的动作里，所以它们再排下的也进队列）。
func (s *Server) flushPendingTriggers() {
	for n := 0; len(s.trigPending) > 0 && n < maxTrigPending; n++ {
		p := s.trigPending[0]
		s.trigPending = s.trigPending[1:]
		s.fireCarrier(p.sink, p.ev, p.c)
	}
	s.trigPending = nil
}
