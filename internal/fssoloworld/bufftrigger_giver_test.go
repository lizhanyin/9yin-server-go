package fssoloworld

// bufftrigger_giver_test.go v1.13（2026-12-20）加的两种作用对象：aimed（出招选中的那一个人，不过攻击门——
// 给队友挂状态的有益行以它为落点）、mates:R（R 米内的队友各一份，不含自己）。

import (
	"strings"
	"testing"
)

// aimedSkill 非伤害的单体技（要选目标）：易容。
const aimedSkill = "wx_gb_lhz04"

func TestTriggerAimedAndMates(t *testing.T) {
	// mates:R：队友各一份，自己不挂（「周围小队队友每秒获得怒气（自身不回）」）。
	f := newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" Target="mates:40" Add="`+trigFollow+`"/>`)
	team := &gameTeam{members: []*Player{f.a, f.c}}
	f.a.team, f.c.team = team, team
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	if f.s.buffOn(playerHandle(f.a), trigFollow) || !f.s.buffOn(playerHandle(f.c), trigFollow) {
		t.Fatalf("mates 不含自己: a=%q c=%q", f.buffsTextOf(f.a), f.buffsTextOf(f.c))
	}
	// aimed：和平模式下过不了攻击门，选中的那一个人照挂（给队友挂状态的有益行）；victim 的行照旧没有落点。
	// 用非伤害的单体技（易容 wx_gb_lhz04）：伤害技点人在和平模式下受理那一处就被拦了。
	f = newPvpFixture(t)
	f.peace(f.a)
	knowSkill(f.a, aimedSkill)
	withTriggers(t, `<Property ID="`+aimedSkill+`" Event="cast" Target="aimed" Add="`+trigFollow+`"/>`+
		`<Property ID="`+aimedSkill+`" Event="cast" Target="victim" Add="`+trigCDState+`"/>`)
	f.cast(f.a, aimedSkill, f.b)
	if !f.s.buffOn(playerHandle(f.b), trigFollow) {
		t.Fatalf("aimed 和平模式下也挂给选中的那一个人: b=%q", f.buffsTextOf(f.b))
	}
	if f.s.buffOn(playerHandle(f.b), trigCDState) {
		t.Fatalf("victim 照旧只认过得了攻击门的: b=%q", f.buffsTextOf(f.b))
	}
	// 江湖模式下过得了门：两种都挂。
	f = newPvpFixture(t)
	f.jianghu(f.a)
	withTriggers(t, `<Property ID="`+basicAttack+`" Event="cast" Target="aimed" Add="`+trigFollow+`"/>`+
		`<Property ID="`+basicAttack+`" Event="cast" Target="victim" Add="`+trigCDState+`"/>`)
	f.cast(f.a, basicAttack, f.b)
	if !f.s.buffOn(playerHandle(f.b), trigFollow) || !f.s.buffOn(playerHandle(f.b), trigCDState) {
		t.Fatalf("江湖模式下两种都挂: b=%q", f.buffsTextOf(f.b))
	}
	// 没选目标：aimed 的行没有落点，不算触发（不扣消耗、不起冷却、不计数）。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" Target="aimed" Add="`+trigFollow+`" CDMS="60000"/>`)
	f.castSelf(f.a, basicAttack)
	if f.s.buffOn(playerHandle(f.a), trigFollow) || f.s.buffOn(playerHandle(f.b), trigFollow) {
		t.Fatalf("没选目标不算触发: a=%q b=%q", f.buffsTextOf(f.a), f.buffsTextOf(f.b))
	}
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	if !f.s.buffOn(playerHandle(f.b), trigFollow) {
		t.Fatalf("没触发过的行下一次照常触发: b=%q", f.buffsTextOf(f.b))
	}
}

// 攻击门对非伤害的单体技：命中控制表里有对着目标生效的行（击倒 / 定身这类）的照拦——v1.13 放开时把它们也放过去了，
// 和平模式下点了人白扣内力进冷却、也不回「打不了」。
func TestTriggerGateControlSkill(t *testing.T) {
	f := newPvpFixture(t)
	control := `<Property ID="` + aimedSkill + `" Level="0" Kind="stun" Enabled="1" DurMS="1000" Source="desc" Word="眩晕" Clause="测试"/>`
	hitEffectsOverride = useHitEffects(t, mustLoadHitEffects(t, hitTablesDir(t, "", overrideTable(t, control))))
	f.peace(f.a)
	knowSkill(f.a, aimedSkill)
	if got := f.cast(f.a, aimedSkill, f.b); pvpTips(got) != want("m1(i:2,s:8550)", "m1(i:2,s:9084)") {
		t.Fatalf("非伤害、带命中控制的单体技点人照旧被攻击门拦: %s", strings.Join(got, " | "))
	}
	f.jianghu(f.a)
	if got := pvpTips(f.cast(f.a, aimedSkill, f.b)); strings.Contains(got, "8550") {
		t.Fatalf("江湖模式下照常受理: %s", got)
	}
}
