package fssoloworld

// skillclass.go 招式类别的克制（用户 2026-12-20 裁决）：
//
//   - 虚招命中举架的人＝破招架：这一击不按招架掷（伤害照实际算，不吃招架的减免），命中后挂
//     buf_CantParry——feintBreakMS 内不能格挡，并踢出格挡态。破架技 CS_wd_tjj05 本身就是虚招，官服
//     队伍包 2921.338 那一击正是这个形态（m24 17 的命中 → 破架提示 m24 12 → CantParry=1 → 槽串 →
//     m169 挂 buf_CantParry 3.0 秒 → 摘 BuffInParry → 松架簇）。
//   - 实招命中正在出虚招的人：虚招出招期间没有霸体保护，出招被打断——只打断，不附加受控。身上有
//     霸体位（CantHitEffect——特殊 buff / 增益给的）的照旧免。
//   - 招架值耗尽也是破架：parryExhaustedMS 内不能格挡（parryvalue.go parryExhausted）。
//
// 破架落成「按类别补上的受控行」，走命中受控的同一条路（control.go）。三条命中链取到这一招的受控行
// 之后各调一次 classControl（玩家打玩家 pvp.go hitPlayer、玩家打怪 combathit.go hitNPC、怪打玩家
// combatnpc.go）：它补破架行、判这一击要不要打断，打断由调用方在命中落地后调 counterHit。时长在
// 规则表 FightAttribute 里。

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

var (
	feintBreakMS     = rule.Duration("FightAttribute", "FeintBreakParryMS", "MS", 3*time.Second, "虚招命中举架的人＝破架：之后不能格挡多久")
	parryExhaustedMS = rule.Duration("FightAttribute", "ParryExhaustedCantParryMS", "MS", 10*time.Second, "招架值耗尽＝破架：之后不能格挡多久")
)

// classControl 按招式类别处理这一击（文件头）：返回这一击的受控行（虚招打举架的人补一条破架行；招式
// 自己的受控行里已有破架行的不重复补）与这一击要不要打断受击者（实招命中正在出虚招的人）。guarding＝
// 受击者举着架。不改传进来的那份受控行（一拍里各目标共用）。
//
// 两样都不做的情形：命中控制表整体不可用（数据根不放 ControlKind.xml 的回退——受控行一条都落不下去，
// 虚招那一击照旧按招架掷）；受击者带霸体位（本服的霸体什么受控都不吃，破架是一种受控——不破架，
// 虚招照旧被招架住）。霸体位玩家读一次要现算整块面板，所以只在真要破架 / 打断时才读。
func (s *Server) classControl(control *castControl, def skilldata.Definition, v *controlVictim, guarding bool) (*castControl, bool) {
	breaks := def.EffectType == skilldata.SkillEffectTypeFeint && guarding && !controlBreaksParry(control)
	counter := def.EffectType == skilldata.SkillEffectTypeSolid && s.castingFeint(v)
	if !(breaks || counter) || s.hitEffects() == nil || s.victimProp(v, "CantHitEffect") > 0 {
		return control, false
	}
	if !breaks {
		return control, true
	}
	add := hiteffect.Effect{Kind: "noparry", Enabled: true, Skill: def.ID, Chance: 100, Target: skilldesc.TargetVictim,
		DurMS: int(feintBreakMS / time.Millisecond), BreakParry: true}
	out := castControl{}
	if control != nil {
		out = *control
	}
	out.effects = append(append([]hiteffect.Effect(nil), out.effects...), add)
	return &out, false
}

// castingFeint 受击者正在出虚招：玩家的在途施放（curSkill）、NPC 的 cast，那一招是虚招。玩家末击落地后
// 命中引擎已清 curSkill、只剩收招钩子要的 castSkill——那是收招段，不算（虚招已经打出去了）。
func (s *Server) castingFeint(v *controlVictim) bool {
	if v.npc != nil {
		v.npc.mu.Lock()
		defer v.npc.mu.Unlock()
		return v.npc.cast != nil && v.npc.cast.skill.EffectType == skilldata.SkillEffectTypeFeint
	}
	st := &v.pl.combat
	st.mu.Lock()
	id := st.curSkill
	st.mu.Unlock()
	if id == "" {
		return false
	}
	def, ok := s.skillDefinition(v.pl, id)
	return ok && def.EffectType == skilldata.SkillEffectTypeFeint
}

// counterHit 实招命中正在出虚招的人：只打断出招（用户 2026-12-20「反制仅打断」），不挂受控。这一招自己的
// 受控行已经打断过了的不再动（break 事件只发一次）。caster＝攻击者（break 事件的对手方）。
func (s *Server) counterHit(sink *frameSink, v *controlVictim, caster script.Handle) {
	if !s.victimCasting(v) {
		return
	}
	skill := ""
	if v.npc != nil {
		v.npc.mu.Lock()
		resume := v.npc.logic == logicFighting && !v.npc.dead && !npcControlledLocked(v.npc)
		v.npc.mu.Unlock()
		if resume {
			s.npcReact(v.npc) // 没有受控在身，决策循环没人接（controlEnded 只在受控载体被摘时接）
		}
	} else {
		skill = castingSkill(v.pl) // 打断前取：break 事件要带这一招
	}
	s.interruptVictim(sink, v, false, false, 0)
	if v.npc == nil {
		s.fireTriggers(sink, triggerEvent{event: bufftrigger.EventBreak, owner: v.pl, other: caster, skill: skill})
	}
}
