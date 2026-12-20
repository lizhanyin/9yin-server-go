package fssoloworld

// bufftrigger_broke_test.go 破防位（CondGuardBreak；用户 2026-12-20 裁决两条，都是被招架住的这一击）：①这一击把
// 对方的招架值打到 0；②这一招是虚招——用虚招命中正在招架的敌人就是破防。只在打玩家的命中链（pvp.go hitPlayer）
// 上带：没举架的、被闪开的不算；打怪（combathit.go hitNPC）恒不带。行都由 withTriggers 现铺。

import (
	"math"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// feintSkill 虚招（失魂刀法·魂牵梦萦；产物里带 broke 行的 91 个载体之一）：身前扇形 5 米、耗内力 7。
// basicAttack（普攻）是实招。
const feintSkill = "CS_jy_shd04"

// pvpStrike a 出招 skill 打 b（b 站在 a 身前 1 米；单体技点 b 做目标、范围技不点目标），放到出招后 8 秒
// （每 100 毫秒一拍，a 一挂上 trigFollow 就停）。返回这一招的定义、a 身上的状态文本与 b 掉的血。setup 在
// 出招前布景。
func pvpStrike(t *testing.T, skill string, targeted bool, setup func(f *pvpFixture)) (skilldata.Definition, string, int) {
	t.Helper()
	f := newPvpFixture(t)
	if !f.s.combatLua().skills.BuffExists(trigFollow) {
		t.Skip("夹具树里没有 " + trigFollow)
	}
	withTriggers(t, `<Property ID="`+skill+`" Event="hit" Target="self" Cond="broke" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	f.setMPBase(f.a, 1000)
	f.setMP(f.a, 900)
	f.a.roleState.Skills = []rolestate.StarterSkill{{ConfigID: skill, Level: 1}}
	if setup != nil {
		setup(f)
	}
	f.drain()
	hp0, _, _ := f.hp(f.b)
	pos := f.a.roleState.Position
	var key *uint64
	tx, ty, tz := float32(0), float32(0), float32(0)
	if targeted {
		key, tx, ty, tz = pvpKey(f.b), float32(pos[0]+1), 5, float32(pos[2])
	}
	f.s.handleSkillCast(f.a, castMessage(skill, float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2), key, tx, ty, tz))
	f.drain()
	for i := 0; i < 80 && f.buffsTextOf(f.a) == ""; i++ {
		f.pump(100 * time.Millisecond)
	}
	hp, _, _ := f.hp(f.b)
	def, _ := f.s.skillDefinition(f.a, skill)
	return def, f.buffsTextOf(f.a), hp0 - hp
}

// parryPlenty b 举着架、招架值 500（一击扣 5，打不到 0）。
func parryPlenty(f *pvpFixture) {
	f.stanceParrying(f.b)
	st := &f.b.combat
	st.mu.Lock()
	f.s.ensureLiveLocked(st, f.b)
	st.live.parry = 500
	st.mu.Unlock()
}

// TestTriggerGuardBreakFeint 裁决第②条：用虚招命中正在招架的玩家才破防——招架值没打空也算；没举架的不算、
// 被闪开的不算；实招被招架住而招架值没打空的不算（打空的那一种见 TestTriggerTargetConds）。
func TestTriggerGuardBreakFeint(t *testing.T) {
	def, buffs, lost := pvpStrike(t, feintSkill, false, parryPlenty)
	if def.ID == "" || def.EffectType != skilldata.SkillEffectTypeFeint {
		t.Fatalf("用例里的 %s 应是虚招（EffectType=%d）", feintSkill, def.EffectType)
	}
	if buffs != trigFollow+",10s" || lost <= 0 {
		t.Fatalf("虚招命中举着架、招架值没打空的玩家：应破防（挂上状态），实得状态 %q、掉血 %d", buffs, lost)
	}
	if _, buffs, lost := pvpStrike(t, feintSkill, false, nil); buffs != "" || lost <= 0 {
		t.Fatalf("虚招命中没举架的玩家不算破防：实得状态 %q、掉血 %d", buffs, lost)
	}
	if _, buffs, lost := pvpStrike(t, feintSkill, false, func(f *pvpFixture) {
		parryPlenty(f)
		combatRoll = func() float64 { return 0 } // 被闪开
	}); buffs != "" || lost != 0 {
		t.Fatalf("虚招被闪开不算命中：实得状态 %q、掉血 %d", buffs, lost)
	}
	solid, buffs, lost := pvpStrike(t, basicAttack, true, parryPlenty)
	if solid.ID == "" || solid.EffectType == skilldata.SkillEffectTypeFeint {
		t.Fatalf("对照用的 %s 应不是虚招（EffectType=%d）", basicAttack, solid.EffectType)
	}
	if buffs != "" || lost <= 0 {
		t.Fatalf("实招被招架住、招架值没打空不算破防：实得状态 %q、掉血 %d", buffs, lost)
	}
	if _, buffs, lost := pvpStrike(t, basicAttack, true, nil); buffs != "" || lost <= 0 {
		t.Fatalf("实招命中没举架的玩家不算破防：实得状态 %q、掉血 %d", buffs, lost)
	}
}

// TestTriggerGuardBreakNotOnNPC 打怪那条链不带破防位：怪不招架，虚招打中怪也不算。
func TestTriggerGuardBreakNotOnNPC(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	if !f.s.combatLua().skills.BuffExists(trigFollow) {
		t.Skip("夹具树里没有 " + trigFollow)
	}
	def, ok := f.s.skillDefinition(f.pl, feintSkill)
	if !ok || def.EffectType != skilldata.SkillEffectTypeFeint {
		t.Fatalf("用例里的 %s 应是虚招（EffectType=%d）", feintSkill, def.EffectType)
	}
	withTriggers(t, `<Property ID="`+feintSkill+`" Event="hit" Target="self" Cond="broke" Add="`+trigFollow+`"/>`)
	hp0 := f.hp()
	f.s.handleSkillCast(f.pl, castMessage(feintSkill, 100, 5, 200, 1.571, nil, 0, 0, 0))
	f.take()
	f.pump(8 * time.Second)
	if lost := hp0 - f.hp(); lost <= 0 {
		t.Fatalf("虚招应打中怪：怪掉血 %d", lost)
	}
	for _, buff := range f.s.buffsOf(playerHandle(f.pl)) {
		if buff.id == trigFollow {
			t.Fatalf("打怪那条链不该带破防位：挂上了 %s", trigFollow)
		}
	}
}
