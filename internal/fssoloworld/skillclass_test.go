package fssoloworld

// skillclass_test.go 招式类别的克制（skillclass.go；用户 2026-12-20 裁决）：
//
//   - 虚招命中举架的人＝破架：这一击不按招架掷（伤害照实际算），挂 buf_CantParry（feintBreakMS）并踢出格挡态；
//     招架值耗尽也是破架（parryExhaustedMS）；受击者带霸体位的不破（虚招照旧被招架住）。
//   - 实招命中正在出虚招的人：出招被打断——只打断，不挂受控；身上有霸体位的照旧免。
//
// 三条命中链各测一遍：玩家打玩家、怪打玩家、玩家打怪。

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// buffLife pl 身上 id 这一条还剩多久（没有＝−1）。
func buffLife(s *Server, pl *Player, id string) time.Duration {
	for _, buff := range s.buffsOf(playerHandle(pl)) {
		if buff.id == id && !buff.expireAt.IsZero() {
			return buff.expireAt.Sub(combatNow())
		}
	}
	return -1
}

// classCast 让 pl 原地出不点目标的招（内力给够；会的招由调用处登记）。
func classCast(f *pvpFixture, pl *Player, skill string) {
	pos := pl.roleState.Position
	f.setMPBase(pl, 1000)
	f.setMP(pl, 900)
	f.s.handleSkillCast(pl, castMessage(skill, float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2), nil, 0, 0, 0))
}

// knowSkill 给 pl 登记会的招（1 层）。
func knowSkill(pl *Player, skill string) {
	pl.roleState.Skills = []rolestate.StarterSkill{{ConfigID: skill, Level: 1}}
}

// armorOn pl 身上挂霸体位（CantHitEffect；与 TestControlImmunePlayer 同一款 buff）。
func armorOn(f *pvpFixture, pl *Player) {
	sink := f.s.sinkFor(pl)
	f.s.grantBuffWith(sink, playerHandle(pl), "buf_CS_wd_tjq08", time.Minute, playerHandle(pl), f.s.combatLua().vm,
		func(buff *combatBuff) {
			buff.scriptRows = append(buff.scriptRows, rolestate.BuffScriptRow{Prop: "CantHitEffect", Value: 1})
		})
	sink.flush()
}

// castBlocked pl 此刻出招会不会被受控闸挡下（control.go castControlledLocked）。
func castBlocked(f *pvpFixture, pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return castControlledLocked(st)
}

// npcCasting 怪此刻在不在出招。
func npcCasting(f *combatFixture) bool {
	f.monster.mu.Lock()
	defer f.monster.mu.Unlock()
	return f.monster.cast != nil
}

// TestFeintBreaksParry 虚招命中举架的人：照常命中（m24 17，不是 m24 8）→ 破架提示 m24 12 → 挂 buf_CantParry
// （feintBreakMS）→ 摘 BuffInParry 踢出格挡态（官服队伍包 2921.338 的形态；破架技 CS_wd_tjj05 本身就是虚招）；
// 招架值不扣、掉血与没举架时相同（伤害照实际算）；期间不能再举架。举架的人身上带霸体位的：破架是一种受控，
// 霸体不吃——虚招照旧被招架住。
func TestFeintBreaksParry(t *testing.T) {
	run := func(guarding, armor bool) (*pvpFixture, string, int) {
		f := newPvpFixture(t)
		f.jianghu(f.a)
		knowSkill(f.a, feintSkill)
		if armor {
			armorOn(f, f.b)
			withTriggers(t, `<Property ID="`+feintSkill+`" Event="hit" Target="self" Cond="broke" Add="`+trigFollow+`"/>`) // 破防位看得见
		}
		if guarding {
			parryPlenty(f)
		}
		f.drain()
		hp0, _, _ := f.hp(f.b)
		classCast(f, f.a, feintSkill)
		f.drain()
		hp, _, _ := f.hp(f.b)
		for i := 0; i < 50 && hp == hp0; i++ { // 放到 b 掉血（命中那一拍），再多放一拍让 after 里的松架跑完
			f.pump(100 * time.Millisecond)
			hp, _, _ = f.hp(f.b)
		}
		f.pump(100 * time.Millisecond)
		return f, f.joined(f.b), hp0 - hp
	}
	_, plain, plainLost := run(false, false)
	if plainLost <= 0 || strings.Contains(plain, "buf_CantParry") {
		t.Fatalf("前提：没举架的人挨虚招照常掉血、不挂破架 buff：掉血 %d\n%s", plainLost, plain)
	}
	f, b, lost := run(true, false)
	if lost <= 0 {
		t.Fatalf("举架的人挨虚招应掉血：%s", b)
	}
	if lost != plainLost {
		t.Fatalf("虚招的伤害不吃招架减免（举架 %d / 没举架 %d）", lost, plainLost)
	}
	if strings.Contains(b, "m24(b,i:8,") || !strings.Contains(b, "m24(b,i:17,") {
		t.Fatalf("虚招命中举架的人不按招架算（m24 17 命中、没有 m24 8）:\n%s", b)
	}
	for _, want := range []string{"m24(b,i:12,w:甲乙丙,w:丁戊己,s:" + feintSkill, "m169(i:0,s:buf_CantParry,", "m169(i:1,s:BuffInParry,", "b:InParry=0"} {
		if !strings.Contains(b, want) {
			t.Fatalf("破架帧缺 %q:\n%s", want, b)
		}
	}
	hit, mount, kick := strings.Index(b, "m24(b,i:17,"), strings.Index(b, "m169(i:0,s:buf_CantParry,"), strings.Index(b, "m169(i:1,s:BuffInParry,")
	if !(hit < mount && mount < kick) {
		t.Fatalf("次序应是命中 → 挂 buf_CantParry → 摘 BuffInParry:\n%s", b)
	}
	if got := f.joined(f.a); !strings.Contains(got, "m24(b,i:12,w:丁戊己,w:甲乙丙,s:"+feintSkill) {
		t.Fatalf("攻方线路也应有破架提示（两个名字随收帧的人换位）:\n%s", got)
	}
	if life := buffLife(f.s, f.b, "buf_CantParry"); life < 2500*time.Millisecond || life > 3*time.Second {
		t.Fatalf("破架 buff 应挂 feintBreakMS（3 秒）: %v", life)
	}
	st := &f.b.combat
	st.mu.Lock()
	parry := st.live.parry
	st.mu.Unlock()
	if parry != 500 {
		t.Fatalf("虚招那一击不扣招架值: %d", parry)
	}
	if isParrying(f.b) || f.s.canEnterParry(f.b) {
		t.Fatalf("破架后应踢出格挡态、期间不能再举架: parrying=%t can=%t", isParrying(f.b), f.s.canEnterParry(f.b))
	}

	armoredF, b, _ := run(true, true)
	if at := strings.Index(b, "m24(b,i:"); at < 0 || !strings.HasPrefix(b[at:], "m24(b,i:8,") {
		t.Fatalf("带霸体位的举架者挨虚招：虚招照旧被招架住（头一击 m24 8）:\n%s", b)
	}
	if strings.Contains(b, "buf_CantParry") || !isParrying(armoredF.b) {
		t.Fatalf("带霸体位的举架者不破架（不挂 buf_CantParry、不松架）:\n%s", b)
	}
	if buffs := armoredF.buffsTextOf(armoredF.a); buffs != "" {
		t.Fatalf("带霸体位的举架者挨虚招不算破防（触发表的 broke 不成立），攻方却挂上了 %q", buffs)
	}
}

// TestParryBreakDurations 两个时长都取规则：招架值耗尽的破架＝parryExhaustedMS（表里 10 秒）、虚招破架＝
// feintBreakMS（改了跟着变）。
func TestParryBreakDurations(t *testing.T) {
	f := newPvpFixture(t)
	f.s.parryExhausted(f.b, 0)
	if life := buffLife(f.s, f.b, "buf_CantParry"); life < 9*time.Second || life > 10*time.Second {
		t.Fatalf("招架值耗尽的破架应是 parryExhaustedMS（10 秒）: %v", life)
	}
	if f.s.canEnterParry(f.b) {
		t.Fatal("耗尽破架期间不能举架")
	}

	prevBreak, prevExhaust := feintBreakMS, parryExhaustedMS
	feintBreakMS, parryExhaustedMS = 7*time.Second, 12*time.Second
	t.Cleanup(func() { feintBreakMS, parryExhaustedMS = prevBreak, prevExhaust })

	f = newPvpFixture(t)
	f.s.parryExhausted(f.b, 0)
	if life := buffLife(f.s, f.b, "buf_CantParry"); life < 11*time.Second || life > 12*time.Second {
		t.Fatalf("耗尽破架的时长应跟着 parryExhaustedMS（12 秒）: %v", life)
	}

	f = newPvpFixture(t)
	f.jianghu(f.a)
	knowSkill(f.a, feintSkill)
	parryPlenty(f)
	f.drain()
	classCast(f, f.a, feintSkill)
	f.drain()
	for i := 0; i < 50 && buffLife(f.s, f.b, "buf_CantParry") < 0; i++ {
		f.pump(100 * time.Millisecond)
	}
	if life := buffLife(f.s, f.b, "buf_CantParry"); life < 6500*time.Millisecond || life > 7*time.Second {
		t.Fatalf("虚招破架的时长应跟着 feintBreakMS（7 秒）: %v", life)
	}
}

// TestSolidCountersFeint 实招（普攻）命中正在出虚招的玩家：出招被打断，身上不挂任何受控（只打断）；挨打的人在
// 出实招的不受影响（对照）；出虚招的人身上有霸体位的不受影响；虚招打中正在出虚招的人不掉招。
func TestSolidCountersFeint(t *testing.T) {
	run := func(victimSkill string, armor bool) (*pvpFixture, string) {
		f := newPvpFixture(t)
		f.jianghu(f.a)
		if armor {
			armorOn(f, f.b)
		}
		knowSkill(f.b, victimSkill)
		f.drain()
		classCast(f, f.b, victimSkill)
		f.drain()
		f.cast(f.a, basicAttack, f.b)
		f.drain()
		f.pump(time.Second) // 放完普攻头两拍
		return f, f.joined(f.b)
	}
	// 掉没掉招看帧：打断清 CurSkillID 也清 CurSkillTarget（control.go interruptVictim），自然收招只清 CurSkillID
	// （skill.go finishCast）——收招早晚不影响判读。
	broken := func(b string) bool { return strings.Contains(b, "b:CurSkillTarget=") }
	f, b := run(feintSkill, false)
	if !broken(b) {
		t.Fatalf("出虚招的人挨实招应被打断:\n%s", b)
	}
	if castBlocked(f, f.b) || f.s.playerControlledBy(f.b, "stun") || strings.Contains(b, "hurt_stun_2") ||
		buffLife(f.s, f.b, "buf_xuanyun") >= 0 {
		t.Fatalf("只打断、不挂受控（击晕没有、出招闸不拦）:\n%s", b)
	}
	if f.s.playerControlledBy(f.b, "noparry") {
		t.Fatal("实招那一击不该带破架")
	}
	if _, b = run(areaSkill, false); broken(b) {
		t.Fatalf("出实招的人挨实招不该被打断:\n%s", b)
	}
	if _, b = run(feintSkill, true); broken(b) {
		t.Fatalf("身上有霸体位的人出虚招不该被打断:\n%s", b)
	}
	f = newPvpFixture(t)
	f.jianghu(f.a)
	knowSkill(f.b, feintSkill)
	knowSkill(f.a, feintSkill)
	f.drain()
	classCast(f, f.b, feintSkill) // b 朝 +x 出招（a 在它身后），打不到 a
	f.drain()
	hp0, _, _ := f.hp(f.b)
	classCast(f, f.a, feintSkill)
	f.drain()
	hp, _, _ := f.hp(f.b)
	for i := 0; i < 50 && hp == hp0; i++ {
		f.pump(100 * time.Millisecond)
		hp, _, _ = f.hp(f.b)
	}
	if hp >= hp0 {
		t.Fatalf("虚招打中出虚招的人应掉血: hp %d → %d", hp0, hp)
	}
	if f.s.playerControlledBy(f.b, "stun") || broken(f.joined(f.b)) {
		t.Fatalf("虚招打中出虚招的人：掉血、不掉招、不附加受控: hp %d → %d", hp0, hp)
	}
}

// TestSolidCounterBreakEvent 实招打断正在出的虚招：被打断的 break 事件落在被打断的人身上、带那一招，只发一次；
// 被打断的招不算收招：finish 不发。这一招自己的受控行（击晕）先一步打断了的，break 不重发。
func TestSolidCounterBreakEvent(t *testing.T) {
	for _, ownControl := range []string{"", `  <Property ID="` + basicAttack + `" Kind="stun" Enabled="1" DurMS="3000"/>`} {
		f := newPvpFixture(t)
		if ownControl != "" {
			withHitEffects(t, ownControl)
		}
		withTriggers(t, `
  <Property ID="CS_jy_shd04" Event="break" MP="7"/>
  <Property ID="CS_jy_shd04" Event="finish" MP="11"/>`)
		f.jianghu(f.a)
		knowSkill(f.b, feintSkill)
		f.drain()
		classCast(f, f.b, feintSkill) // 内力 900，出招耗 7
		f.drain()
		f.cast(f.a, basicAttack, f.b)
		f.drain()
		f.pump(3 * time.Second)
		if got := f.mp(f.b); got != 900 {
			t.Fatalf("被打断：break 行只回一次内力（−7 +7 = 900；重发是 907、finish 也发是 911）［普攻自带受控行＝%t］: MP %d",
				ownControl != "", got)
		}
	}
}

// TestBreakRowOnSolidStaysParried 招式自己的破架行（命中控制表里 IgnoreParry＋BreakParry 的行）落在实招上：头一击
// 照旧被招架住（m24 8）——「虚招那一击不按招架掷」只跟招式类别走，不跟破架行走；破架行自己照样落（挂
// buf_CantParry、松架）。
func TestBreakRowOnSolidStaysParried(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="`+basicAttack+`" Kind="noparry" Enabled="1" DurMS="3000" Buff="buf_CantParry" IgnoreParry="1" BreakParry="1"/>`)
	f.jianghu(f.a)
	parryPlenty(f)
	f.drain()
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(time.Second)
	b := f.joined(f.b)
	if at := strings.Index(b, "m24(b,i:"); at < 0 || !strings.HasPrefix(b[at:], "m24(b,i:8,") {
		t.Fatalf("带破架行的实招打举架的人：头一击应照旧按招架掷（m24 8；破架后松了架，后面的击才不被招架）:\n%s", b)
	}
	for _, want := range []string{"m169(i:0,s:buf_CantParry,", "m169(i:1,s:BuffInParry,"} {
		if !strings.Contains(b, want) {
			t.Fatalf("实招上的破架行照样落，缺 %q:\n%s", want, b)
		}
	}
	if isParrying(f.b) {
		t.Fatal("破架行落在实招上也松架")
	}
}

// TestNpcFeintBreaksParry 怪打玩家：怪的虚招命中举架的人——照常命中（m24 17，不是 m24 8）、挂 buf_CantParry、踢出
// 格挡态。两种虚招各测一遍：命中控制表里没有自己那行的（Boss_jl_zfd04，StaticData 11962——破架全靠按类别补的那条）与
// 官服破架技 CS_wd_tjj05（StaticData 3940——自带破架行，按类别补的不重复挂）。
func TestNpcFeintBreaksParry(t *testing.T) {
	run := func(static string) (*combatFixture, string) {
		f := newCombatFixture(t, 1, map[string]string{"MaxLife": "400", "SkillID1": static, "SkillLevel1": "1"})
		t.Setenv("NINEYIN_NPC_AI", "on")
		f.s.setParrying(f.pl, true)
		f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
		f.pump(npcReactDelay)
		got := ""
		for i := 0; i < 15 && !strings.Contains(got, "m24(me,i:17,"); i++ {
			got += strings.Join(f.pump(200*time.Millisecond), " | ")
		}
		return f, got
	}
	for _, static := range []string{"11962", "3940"} {
		f, got := run(static)
		if !strings.Contains(got, "m24(me,i:17,") || strings.Contains(got, "m24(me,i:8,") {
			t.Fatalf("怪（技能 %s）的虚招命中举架的人不按招架算:\n%s", static, got)
		}
		if !strings.Contains(got, "m169(i:0,s:buf_CantParry,me,npc") || !strings.Contains(got, "me:InParry=0") {
			t.Fatalf("怪（技能 %s）应挂 buf_CantParry 并踢出格挡态:\n%s", static, got)
		}
		if isParrying(f.pl) || f.s.canEnterParry(f.pl) {
			t.Fatalf("怪（技能 %s）破架后不应仍在格挡态、期间不能举架", static)
		}
		if buffs := f.s.buffsOf(playerHandle(f.pl)); len(buffs) != 1 || buffs[0].id != "buf_CantParry" {
			t.Fatalf("怪（技能 %s）破架后应只有 1 个 buf_CantParry（招式自己的破架行与按类别补的不重复挂）: %+v", static, buffs)
		}
	}

	// 招式自己的破架行说了算：官服那一行是 3.0 秒，规则值改成 7 秒也不被按类别补的那条改掉。
	prev := feintBreakMS
	feintBreakMS = 7 * time.Second
	t.Cleanup(func() { feintBreakMS = prev })
	f, _ := run("3940")
	if life := buffLife(f.s, f.pl, "buf_CantParry"); life <= 0 || life > 3*time.Second {
		t.Fatalf("官服破架技自带的破架行（3 秒）说了算，实得 %v", life)
	}
}

// TestNpcSolidCountersFeint 怪打玩家：怪的实招（普攻）命中正在出虚招的玩家——出招被打断，不挂受控；玩家在出实招的
// 不受影响（对照）。玩家的在途施放直接登记（虚招的命中节拍比怪的起手快，走真出招时怪的实招总是落在虚招末击
// 之后——那已经是收招段，不算出招期间，见 TestCastingFeint）。
func TestNpcSolidCountersFeint(t *testing.T) {
	run := func(skill string) (*combatFixture, string) {
		f := newCombatFixture(t, 1, map[string]string{"MaxLife": "400"})
		t.Setenv("NINEYIN_NPC_AI", "on")
		def, ok := f.s.skillDefinition(f.pl, skill)
		if !ok {
			t.Fatalf("%s 定义缺席", skill)
		}
		st := &f.pl.combat
		st.mu.Lock()
		f.s.ensureLiveLocked(st, f.pl)
		st.castSeq++
		st.curSkill, st.castSkill = def.ID, def.ID
		st.mu.Unlock()
		f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
		f.pump(npcReactDelay) // 怪起手
		got := ""
		for i := 0; i < 10 && !strings.Contains(got, "m24(me,i:17,"); i++ {
			got += strings.Join(f.pump(100*time.Millisecond), " | ")
		}
		return f, got
	}
	f, got := run(feintSkill)
	if !strings.Contains(got, "m24(me,i:17,") || !strings.Contains(got, "me:CurSkillTarget=") {
		t.Fatalf("出虚招的玩家挨怪的实招应被打断:\n%s", got)
	}
	if strings.Contains(got, "hurt_stun_2") || f.s.playerControlledBy(f.pl, "stun") {
		t.Fatalf("只打断、不挂受控:\n%s", got)
	}
	if _, got = run(areaSkill); !strings.Contains(got, "m24(me,i:17,") || strings.Contains(got, "me:CurSkillTarget=") {
		t.Fatalf("出实招的玩家挨怪的实招不该被打断:\n%s", got)
	}
}

// TestSolidCountersNpcFeint 玩家打怪：玩家的实招（普攻）命中正在出虚招的怪——出招被打断（CurSkillID 清）、不挂受控、
// 不停手；怪在出实招的不受影响（对照）。
func TestSolidCountersNpcFeint(t *testing.T) {
	hit := func(skill string) (got string, casting, frozen bool) {
		f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
		def, ok := f.s.skillDefinition(f.pl, skill)
		if !ok {
			t.Fatalf("%s 定义缺席", skill)
		}
		f.monster.mu.Lock()
		f.monster.cast = &npcCast{skill: def, seq: 7}
		f.monster.mu.Unlock()
		got = strings.Join(hitOne(t, f, basicAttack, 1, 1), " | ")
		return got, npcCasting(f), npcFrozen(f.monster)
	}
	if got, casting, frozen := hit(feintSkill); casting || frozen || !strings.Contains(got, "npc:CurSkillID=") ||
		strings.Contains(got, "buf_xuanyun") || strings.Contains(got, "npc:State=hurt_stun_2") {
		t.Fatalf("出虚招的怪挨实招应被打断（还在出招＝%t）、不挂受控、不停手（停手＝%t）:\n%s", casting, frozen, got)
	}
	if got, casting, _ := hit(areaSkill); !casting || strings.Contains(got, "npc:CurSkillID=") {
		t.Fatalf("出实招的怪挨实招不该被打断:\n%s", got)
	}
}

// TestNpcResumesAfterCounter 怪出虚招被打断（只打断、没有受控在身）：决策循环平时由「受控结束时」「收招后」接回，
// 这两处都不经过——打断后要有人替它重排，反应延迟后再次起手。头一击不打断（首次交手自己会重排，量不出这一处）。
func TestNpcResumesAfterCounter(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000", "SkillID1": "11962", "SkillLevel1": "1"})
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
	f.pump(npcReactDelay)
	if !npcCasting(f) {
		t.Fatal("前提：怪应在出虚招")
	}
	for i := 0; i < 60 && npcCasting(f); i++ { // 等这一招收完
		f.pump(100 * time.Millisecond)
	}
	hitOne(t, f, basicAttack, 1, 1)             // 头一击：怪没在出招，不打断（首次交手）
	for i := 0; i < 60 && !npcCasting(f); i++ { // 等它再次起手
		f.pump(100 * time.Millisecond)
	}
	if !npcCasting(f) {
		t.Fatal("前提：怪应再次出招")
	}
	got := strings.Join(hitOne(t, f, basicAttack, 1, 1), " | ") // 第二击：打断
	if npcCasting(f) || npcFrozen(f.monster) {
		t.Fatalf("出虚招的怪挨实招：出招被打断、不停手: casting=%t\n%s", npcCasting(f), got)
	}
	for i := 0; i < 40 && !npcCasting(f); i++ {
		f.pump(100 * time.Millisecond)
	}
	if !npcCasting(f) {
		t.Fatalf("只打断后怪的决策循环没人接：应再次起手:\n%s", got)
	}
}

// TestCastingFeint 「正在出虚招」的判读：玩家的在途施放看 curSkill（出虚招＝是、出实招＝否）；末击落地后命中引擎
// 已清 curSkill、只剩收招钩子要的 castSkill——那是收招段，不算出招期间；没在出招的 NPC 不算，在出虚招的 NPC 算、
// 出实招的不算。
func TestCastingFeint(t *testing.T) {
	f := newPvpFixture(t)
	feint, _ := f.s.skillDefinition(f.b, feintSkill)
	solid, _ := f.s.skillDefinition(f.b, areaSkill)
	set := func(cur, cast string) bool {
		st := &f.b.combat
		st.mu.Lock()
		f.s.ensureLiveLocked(st, f.b)
		st.curSkill, st.castSkill = cur, cast
		st.mu.Unlock()
		return f.s.castingFeint(playerVictim(f.b))
	}
	if !set(feintSkill, feintSkill) {
		t.Fatal("在途施放是虚招＝正在出虚招")
	}
	if set(areaSkill, areaSkill) {
		t.Fatal("在途施放是实招，不算")
	}
	if set("", feintSkill) {
		t.Fatal("虚招末击已落地（curSkill 清了、收招还没完）不算出招期间")
	}
	if set("", "") {
		t.Fatal("没在出招不算")
	}

	g := newCombatFixture(t, 1, nil)
	npcSet := func(cast *npcCast) bool {
		g.monster.mu.Lock()
		g.monster.cast = cast
		g.monster.mu.Unlock()
		return g.s.castingFeint(npcVictim(g.monster))
	}
	if npcSet(nil) {
		t.Fatal("没在出招的怪不算")
	}
	if !npcSet(&npcCast{skill: feint, seq: 1}) {
		t.Fatal("在出虚招的怪＝正在出虚招")
	}
	if npcSet(&npcCast{skill: solid, seq: 1}) {
		t.Fatal("在出实招的怪不算")
	}
}
