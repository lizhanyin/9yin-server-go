package fssoloworld

// relive_test.go 倒地之后的三件事（relive.go）：重伤内力流失 → 休克、m289 / m290 复活、救治。
// 夹具沿用 pvp_test.go（同场景三个在线真人 a / b / c）；复活数据目录与「复活点 → 目的地」
// 的换算在测试里换成夹具自己的（useReliveData：目的地就落在 b 所在的场景，只发 0x1F）。

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/relivedata"
)

// reliveValue 上行值表里的整数（int32 形）。
func reliveInt(v int32) entergen.CustomInboundValue {
	return entergen.CustomInboundValue{Type: 2, Int32: v}
}

// reliveObj 上行值表里的对象（Type 8 的 8 字节对象值：对象号 + 属主号）。
func reliveObj(pl *Player) entergen.CustomInboundValue {
	var raw [8]byte
	key := wireKeyOf(pl)
	binary.LittleEndian.PutUint32(raw[:], uint32(key))
	binary.LittleEndian.PutUint32(raw[4:], uint32(key>>32))
	return entergen.CustomInboundValue{Type: 8, Raw: raw}
}

// reliveMsg 一条上行值表。
func reliveMsg(values ...entergen.CustomInboundValue) entergen.CustomInbound {
	return entergen.CustomInbound{Values: values}
}

// injure 把 b 打成重伤（a 江湖模式、b 3 点血，两拍：第一拍 3→1，第二拍打空），收尾帧丢掉。
// 先过 2 秒：a 的普攻冷却 1.2 秒，紧跟着上一次出招会被冷却挡掉。
func (f *pvpFixture) injure() {
	f.pump(2 * time.Second)
	f.setHP(f.b, 3, 1000)
	if !f.beat(f.b, logicInjury) {
		panic("injure: b 没能被打成重伤")
	}
}

// beat a 对 victim 反复出普攻，直到它的倒地态变成 want（见 beatBy）。
func (f *pvpFixture) beat(victim *Player, want int) bool {
	return f.beatBy(f.a, victim, want)
}

// beatBy attacker（江湖模式，站在原地）对 victim 反复出普攻，直到它的倒地态变成 want；最多
// 6 招，每招后放 2 秒——普攻的连招轮转到第三段时一招只落一下、冷却 1.2 秒。收尾帧丢掉。
// 返回有没有到。
func (f *pvpFixture) beatBy(attacker, victim *Player, want int) bool {
	f.jianghu(attacker)
	for i := 0; i < 6; i++ {
		if _, _, down := f.hp(victim); down == want {
			break
		}
		f.cast(attacker, basicAttack, victim)
		f.pump(2 * time.Second)
	}
	f.drain()
	_, _, down := f.hp(victim)
	return down == want
}

// shock 把 b 打成休克：重伤 → 过了受击状态清空那一拍（官服 复活.pcapng 三次休克都在重伤 3 秒
// 之后）→ 蓝见底、再挨一击流尽（shockFromInjury）。收尾帧丢掉。
func (f *pvpFixture) shock() {
	f.injure()
	f.shockFromInjury()
}

// shockFromInjury 已是重伤的 b 再挨打：伤害转成内力流失，流尽才休克（官服 复活.pcapng
// 267.941 / 271.828）——蓝先拨到 1 点，一击（普攻 2 点伤害）流尽。收尾帧丢掉。
func (f *pvpFixture) shockFromInjury() {
	f.pump(4 * time.Second)
	f.setMP(f.b, 1)
	if !f.beat(f.b, logicDied) {
		panic("shockFromInjury: b 没能被打成休克")
	}
}

// cureBuffKnown 测试技能目录里有没有这个 buff（没有的话救治流程照走，只是没有标记帧）。
func (f *pvpFixture) cureBuffKnown(id string) bool {
	skills := f.s.combatLua().skills
	if skills == nil {
		return false
	}
	_, err := skills.Buff(id, 1)
	return err == nil
}

// useReliveData 换掉进程级的复活数据目录与两处换算：b 所在场景的场景号一律按 scene 查表
// （夹具场景不在 scenes.ini 里），复活点 → 目的地落在 resource（夹具里就设成 b 所在的场景＝
// 同场景传送，只发 0x1F），坐标取复活点的。resource 留空＝复活点 → 目的地用真的换算面
// （跨场景传送）。
func useReliveData(t *testing.T, data *relivedata.Catalog, resource string, scene int) {
	t.Helper()
	prevData, prevDest, prevIndex := reliveDataCache, relivePointDest, reliveSceneIndex
	reliveDataCache = struct {
		loaded bool
		data   *relivedata.Catalog
	}{loaded: true, data: data}
	if resource != "" {
		relivePointDest = func(_ *Server, p relivedata.Point) (sceneDestination, bool) {
			return sceneDestination{Config: "ini\\scene\\relive_test", Resource: resource,
				Position: [4]float64{p.X, p.Y, p.Z, p.Orient}}, true
		}
	}
	reliveSceneIndex = func(_ *Server, _ string) int { return scene }
	t.Cleanup(func() {
		reliveDataCache, relivePointDest, reliveSceneIndex = prevData, prevDest, prevIndex
	})
}

// backBeside 传送过的 b 回到 a 面前 1 米（再打得到）。
func (f *pvpFixture) backBeside() { f.b.roleState.Position = [4]float64{101, 5, 200, 0} }

// ---- 内力流失 ----

// TestReliveInjuryDrainsMPToShock 重伤后每拍流失上限的 1%（官服 复活.pcapng 260.524 起约每秒一拍）：
// 本人收〔比值 → 数值 → m24 19〕，对端收比值；流尽那一拍流失帧在前、休克簇在后——SP=0 →
// Dead=1 → CantAttack=0 → 关系行删 → 淤血线归零 → LogicState=120。起身后不再流失。
func TestReliveInjuryDrainsMPToShock(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.pump(4 * time.Second) // 过了受击状态清空那一拍（3 秒）
	maxMP := playerMaxMP(f.b)
	step := injuryDrainStep(maxMP)
	f.setMP(f.b, 3*step)
	f.drain()
	for i := 2; i >= 1; i-- {
		f.s.combatTick()
		pvpCheck(t, "b", f.take(f.b), fmt.Sprintf("b:MPRatio=%d", mpRatio(i*step, maxMP)), fmt.Sprintf("b:MP=%d", i*step),
			fmt.Sprintf("m24(b,i:19,i:%d)", step))
		pvpCheck(t, "c", f.take(f.c), fmt.Sprintf("allprop(b:MPRatio=%d)", mpRatio(i*step, maxMP)))
		if _, _, down := f.hp(f.b); down != logicInjury {
			t.Fatalf("蓝没流尽不该休克：%d", down)
		}
	}
	f.s.combatTick()
	pvpCheck(t, "b", f.take(f.b), "b:MPRatio=0", "b:MP=0", fmt.Sprintf("m24(b,i:19,i:%d)", step), "b:SP=0", "b:Dead=1",
		"b:CantAttack=0", "b:rec114-row0", "b:HitHPRatio=0", "b:HitHP=0", "b:LogicState=120")
	// 怒不随 3 秒那一拍归零（重伤中挨打还在 +1）：对端在这里才收 SP=0。
	pvpCheck(t, "c", f.take(f.c), "b:LogicState=120", "allprop(b:SP=0,HitHPRatio=0,MPRatio=0,CantAttack=0,Dead=1)")
	if hp, hitHP, down := f.hp(f.b); hp != 0 || hitHP != 0 || down != logicDied {
		t.Fatalf("内力流尽应休克：血 %d 淤血线 %d 倒地 %d", hp, hitHP, down)
	}
	if got := f.mp(f.b); got != 0 {
		t.Fatalf("休克时蓝应归零：%d", got)
	}
	// 休克的人之后再过拍：蓝不再动，也没有帧。
	f.s.combatTick()
	if got := f.joined(f.b) + f.joined(f.c); got != "" {
		t.Fatalf("休克后不该再有流失帧：%s", got)
	}
	// 起身（满血满蓝）后也不流失。
	if got := pvpGm(t, f.s, "relive", "丁戊己"); !strings.Contains(got, "已起身") {
		t.Fatalf("gm relive 应答：%q", got)
	}
	f.drain()
	f.s.combatTick()
	if got := f.joined(f.b); got != "" {
		t.Fatalf("起身后不该再有流失帧：%s", got)
	}
}

// TestReliveInjuryHitDrainsMP 重伤中挨打不掉血、不直接休克：伤害转成内力流失（官服 复活.pcapng
// 267.941：SP+1 → MPRatio → MP → m24 19；本人线路上没有 m24 17、没有 m18），仍是重伤；流失的
// 比值没跨档就不发 MPRatio。流尽的那一击才休克（271.828：m24 19 → SP=0 → Dead=1 → 关系行删
// → m24 29 → 淤血线归零 → LogicState=120）；流失帧只给本人。
func TestReliveInjuryHitDrainsMP(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.pump(4 * time.Second)
	f.setMPBase(f.b, 150) // 上限 150：每秒流失 1 点、普攻 2 点，比值不拍拍跨档
	f.setMP(f.b, 100)
	f.drain()
	f.s.combatTick() // 100 → 99：比值仍是 66
	pvpCheck(t, "b", f.take(f.b), "b:MP=99", "m24(b,i:19,i:1)")
	if got := f.joined(f.c); got != "" {
		t.Fatalf("比值没变对端不该有帧：%s", got)
	}
	f.pump(2 * time.Second)
	if got := f.cast(f.a, basicAttack, f.b); !strings.Contains(strings.Join(got, " | "), "a:CurSkillID=zs_normal_00") {
		t.Fatalf("对重伤的人出招应受理：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(time.Second)
	b := f.take(f.b)
	// 每击：SP+1 → MPRatio → MP → m24 19（官服 267.941）；本人线路上没有 m24 17、没有 m18、也没有
	// 重发的 LogicState=121（那两帧只给对端）。
	pvpCheck(t, "b", b,
		"b:rec115[0.1]=T", "b:SP=3", "b:MPRatio=64", "b:MP=97",
		"m24(b,i:19,i:2)", "m205(a,s:zs_normal_00,b)", "allprop(a:SP=6,FP=9)",
		"b:rec115[0.1]=T", "b:SP=4", "b:MPRatio=63", "b:MP=95",
		"m24(b,i:19,i:2)", "m205(a,s:zs_normal_00,b)", "allprop(a:SP=8,FP=12)")
	if hp, _, down := f.hp(f.b); hp != 0 || down != logicInjury {
		t.Fatalf("蓝没流尽挨打不该休克：血 %d 倒地 %d", hp, down)
	}
	if _, hitHP, _ := f.hp(f.b); hitHP != 500 {
		t.Fatalf("重伤中挨打淤血线不动：%d", hitHP)
	}
	f.drain()
	// 蓝拨到 1 点：下一击流尽 → 休克（官服 271.828：m24 19 → SP=0 → Dead=1 → 关系行删 → m24 29 →
	// 淤血线归零 → LogicState=120）。
	f.pump(2 * time.Second)
	f.setMP(f.b, 1)
	f.drain()
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "b", f.take(f.b),
		"b:rec115[0.1]=T", "b:SP=5", "b:MP=0",
		"m24(b,i:19,i:2)", "b:SP=0", "b:Dead=1", "b:CantAttack=0", "b:rec114-row0",
		"m205(a,s:zs_normal_00,b)", "allprop(a:SP=10,FP=15)",
		"m24(b,i:29,a,w:丁戊己,w:甲乙丙)", "b:HitHPRatio=0", "b:HitHP=0", "b:LogicState=120")
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("蓝流尽该休克：%d", down)
	}
	// 流失帧只给本人；对端收两次重伤的逻辑态（官服攻方线 3131.832）、m24 29、LogicState=120 与 m18
	// （本人线路 0 条）。
	a := f.take(f.a)
	if strings.Count(strings.Join(a, " | "), "b:LogicState=121") != 2 || !strings.Contains(strings.Join(a, " | "), "m18(b,s:hurt_half,i:0,a)") {
		t.Fatalf("重伤中挨打，攻方线该收两次 b:LogicState=121 与 m18：\n%s", strings.Join(a, " | "))
	}
	pvpBefore(t, "a", a, "m24(b,i:29,a,", "b:LogicState=120")
	pvpBefore(t, "a", a, "b:LogicState=120", "m18(b,s:hurt_half,i:0,a)")
	if got := f.joined(f.c); strings.Contains(got, "m24(b,i:19,") {
		t.Fatalf("流失帧只给本人：%s", got)
	}
}

// TestReliveInjuryHitNoControl 重伤的人挨打不落这一击的受控、不吃被击触发：普攻带的击晕不挂载体，
// 身上带「被击就给出招的人挂状态」行的 buff 也不发（这一击对他只是内力流失，官服 复活.pcapng
// 267.941：m24 19 之后直接 m205）。
func TestReliveInjuryHitNoControl(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="3000"/>`)
	withTriggers(t, `<Property ID="buf_ng_test" Event="behit" Target="attacker" Add="`+trigFollow+`"/>`)
	f.injure()
	f.pump(4 * time.Second) // 打成重伤那一击的击晕 3 秒到期
	if f.s.playerControlledBy(f.b, "stun") {
		t.Fatal("布景：重伤之前那一击的击晕该到期了")
	}
	carrierOn(f, f.b, "buf_ng_test", 1)
	f.cast(f.a, basicAttack, f.b)
	f.pump(time.Second)
	b := f.joined(f.b)
	if !strings.Contains(b, "m24(b,i:19,i:2)") {
		t.Fatalf("重伤中挨打应是内力流失：%s", b)
	}
	if strings.Contains(b, "m169(i:0,s:buf_xuanyun") || f.s.playerControlledBy(f.b, "stun") {
		t.Fatalf("重伤的人挨打不该被击晕：%s", b)
	}
	if buffLevelOf(f, f.a, trigFollow) != 0 {
		t.Fatalf("重伤的人挨打不该吃被击触发（给出招的人挂上了 %s）", trigFollow)
	}
}

// TestReliveBotHurtActionReachesPeers 主体是 AI 玩家：打成重伤的受击动作 m18 到攻方与旁观者两条线
// （机器人没有本人线路，它的对端只经出口收帧——帧汇的对端一圈不带机器人主体，peerCustom 得照
// 公共帧发）。
func TestReliveBotHurtActionReachesPeers(t *testing.T) {
	f := newPvpFixture(t)
	f.pump(2 * time.Second)
	f.setHP(f.b, 3, 1000)
	// retired：它的出口只丢不发，排下去的自动起身到点也空转。
	f.b.bot = &botState{retired: true}
	f.jianghu(f.a)
	var a, c []string
	for i := 0; ; i++ {
		f.cast(f.a, basicAttack, f.b)
		f.pump(2 * time.Second)
		a, c = f.take(f.a), f.take(f.c)
		if _, _, down := f.hp(f.b); down == logicInjury || i == 5 {
			break
		}
	}
	pvpHas(t, "a", a, "m18(b,s:hurt_half,i:0,a)")
	pvpHas(t, "c", c, "m18(b,s:hurt_half,i:0,a)")
}

// TestReliveDrainShockRightAfterInjury 重伤后内力本就见底：下一拍就休克（流失帧在前）——重伤满
// 3 秒那一拍（受击状态清空，injuryLingerEnd）不能再冒出来，之后什么帧都没有。
func TestReliveDrainShockRightAfterInjury(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.setMP(f.b, injuryDrainStep(playerMaxMP(f.b)))
	f.drain()
	f.s.combatTick()
	pvpCheck(t, "b", f.take(f.b), "b:MPRatio=0", "b:MP=0", "m24(b,i:19,i:1)", "b:SP=0", "b:Dead=1",
		"b:CantAttack=0", "b:rec114-row0", "b:HitHPRatio=0", "b:HitHP=0", "b:LogicState=120")
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("蓝见底该休克：%d", down)
	}
	f.take(f.c)
	f.pump(5 * time.Second)
	if got := f.joined(f.b) + f.joined(f.c); got != "" {
		t.Fatalf("休克后重伤那一拍不该再发帧：%s", got)
	}
}

// TestReliveDrainShockClearsBuffs 内力流尽的休克与挨打的休克一样清身上的 buff（休克簇之后摘）。
func TestReliveDrainShockClearsBuffs(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.pump(4 * time.Second)
	if !f.cureBuffKnown(buffCureDone) {
		t.Skip("技能目录里没有救治的标记 buff")
	}
	f.s.grantPlayerBuff(f.b, buffCureDone, f.c)
	f.drain()
	f.setMP(f.b, injuryDrainStep(playerMaxMP(f.b)))
	f.s.combatTick()
	got := f.take(f.b)
	if len(got) < 11 {
		t.Fatalf("休克簇之后应有摘 buff 的帧：%s", strings.Join(got, " | "))
	}
	pvpCheck(t, "b", got[:7], "b:MPRatio=0", "b:MP=0", "m24(b,i:19,i:1)", "b:SP=0", "b:Dead=1",
		"b:CantAttack=0", "b:rec114-row0")
	pvpHas(t, "b", got[7:len(got)-3], "m169(i:1,s:buf_assist_2,b,c,")
	pvpCheck(t, "b", got[len(got)-3:], "b:HitHPRatio=0", "b:HitHP=0", "b:LogicState=120")
}

// TestReliveReviveStandingIsNoop 没倒地的人走复活：什么都不发、不扣钱（起身与按类型起身都是空转）。
func TestReliveReviveStandingIsNoop(t *testing.T) {
	f := newPvpFixture(t)
	f.b.roleState.Money = 100000
	f.drain()
	f.s.relivePlayer(f.b, "测试")
	for _, kind := range []int{reliveReturnCity, reliveLocal, reliveNear, reliveStrong} {
		if f.s.reviveByType(f.b, kind) {
			t.Fatalf("没倒地按类型 %d 不该起身", kind)
		}
	}
	if got := f.joined(f.b) + f.joined(f.c); got != "" {
		t.Fatalf("没倒地不该有帧：%s", got)
	}
	if f.b.roleState.Money != 100000 {
		t.Fatalf("没倒地不该扣钱：%d", f.b.roleState.Money)
	}
}

// TestReliveDrainPausedWhileCured 救治中不流失。
func TestReliveDrainPausedWhileCured(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.pump(2 * time.Second)
	f.c.roleState.Position = [4]float64{102, 5, 200, 0}
	f.drain()
	f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
	if playerCureBy(f.b) != f.c {
		t.Fatal("救治应已受理")
	}
	f.drain()
	before := f.mp(f.b)
	f.s.combatTick()
	if got := f.joined(f.b); got != "" {
		t.Fatalf("救治中不该有流失帧：%s", got)
	}
	if got := f.mp(f.b); got != before {
		t.Fatalf("救治中蓝不该动：%d → %d", before, got)
	}
}

// TestReliveInjuryDrainStep 流失步长＝上限的 1%（向下取整），至少 1 点。
func TestReliveInjuryDrainStep(t *testing.T) {
	for mp, want := range map[int]int{55: 1, 150: 1, 1000: 10, 331: 3} {
		if got := injuryDrainStep(mp); got != want {
			t.Errorf("injuryDrainStep(%d) = %d，要 %d", mp, got, want)
		}
	}
}

// TestReliveDrainShockBotAutoRelives 机器人内力流尽休克：到点自动起身（休克时重新排的）。
func TestReliveDrainShockBotAutoRelives(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.b.bot = &botState{}
	f.setMP(f.b, injuryDrainStep(playerMaxMP(f.b)))
	f.drain()
	f.s.combatTick()
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("蓝见底应休克：%d", down)
	}
	f.pump(botReliveDelay - time.Second)
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("没到点不该起身：%d", down)
	}
	f.pump(2 * time.Second)
	if hp, _, down := f.hp(f.b); down != 0 || hp != 1000 {
		t.Fatalf("到点应自动起身：血 %d 倒地 %d", hp, down)
	}
}

// TestReliveDownedVitalsNotLifted 倒着的人血是 0：上限同步（换书 / 升级）不能被下限 1 抬起来。
func TestReliveDownedVitalsNotLifted(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.s.syncVitals(f.b)
	if hp, _, down := f.hp(f.b); hp != 0 || down != logicInjury {
		t.Fatalf("重伤的人同步上限后：血 %d 倒地 %d", hp, down)
	}
}

// ---- 复活预检 ----

// TestReliveCheckRepliesOnlyWhenDown m289：倒着（重伤 / 休克）回 S2C 155 ret=0；没倒地不理。
func TestReliveCheckRepliesOnlyWhenDown(t *testing.T) {
	f := newPvpFixture(t)
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(289)))
	if got := f.joined(f.b); got != "" {
		t.Fatalf("没倒地不该应答：%s", got)
	}
	f.injure()
	f.pump(4 * time.Second) // 过了受击状态清空那一拍
	f.drain()
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(289)))
	pvpCheck(t, "b", f.take(f.b), "m155(i:0)")
	f.shockFromInjury()
	f.drain()
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(289)))
	pvpCheck(t, "b", f.take(f.b), "m155(i:0)")
	if got := f.joined(f.c); got != "" {
		t.Fatalf("预检不该给对端发帧：%s", got)
	}
}

// ---- 复活 ----

// TestReliveLocalReviveChargesMoney 原地疗伤（m290 [1, 0]）：按 LocalRelive 回 50% 血 / 蓝、「疗伤
// 成功」→ S2C 154 → 挂虚弱 → 计一次疗伤（官服 复活.pcapng 280.903 的序）；休克价 8 两碎银；
// 钱不够不受理；当日次数到顶不受理。
func TestReliveLocalReviveChargesMoney(t *testing.T) {
	f := newPvpFixture(t)
	f.shock()
	f.drain()
	// 没钱：不受理，状态不动。
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveLocal), reliveInt(0)))
	if got := f.joined(f.b); got != "" {
		t.Fatalf("没钱不该疗伤：%s", got)
	}
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("没钱状态不该变：%d", down)
	}
	f.b.roleState.Money = 20000
	maxMP := playerMaxMP(f.b)
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveLocal), reliveInt(0)))
	got := f.take(f.b)
	if len(got) < 13 {
		t.Fatalf("原地疗伤的帧不全：%s", strings.Join(got, " | "))
	}
	pvpCheck(t, "b", got[:11],
		"o:1/1:CapitalType1=T", "b:Dead=0", "b:LogicState=0", "b:HitHPRatio=100", "b:HitHP=1000", "b:HPRatio=50", "b:HP=500",
		fmt.Sprintf("b:MPRatio=%d", mpRatio(maxMP/2, maxMP)), fmt.Sprintf("b:MP=%d", maxMP/2),
		"m1(i:1,s:8603)", "m154(b,i:1)")
	// 其后是虚弱 buff（relive.ini DebuffID）的挂载簇，计数帧排在最后。
	pvpHas(t, "b", got[11:len(got)-2], "b:MaxHPAdd=-2", "b:MaxMPAdd=-14",
		"m169(i:0,s:buf_Relive_Weakness,b,b,s:丁戊己,s:丁戊己,i:T64,i:1)")
	pvpCheck(t, "b", got[len(got)-2:], "b:ReliveCount=1", "b:DailyReliveCount=1")
	if f.b.roleState.Money != 12000 {
		t.Fatalf("休克原地疗伤该扣 8 两：%d", f.b.roleState.Money)
	}
	if hp, _, down := f.hp(f.b); hp != 500 || down != 0 {
		t.Fatalf("起身后：血 %d 倒地 %d", hp, down)
	}
	if got := f.mp(f.b); got != maxMP/2 {
		t.Fatalf("起身后蓝：%d", got)
	}
	// 对端收比值与倒地位（受击状态在休克前的那一拍已清，这里没有 State）。
	pvpHas(t, "c", f.take(f.c), "b:LogicState=0",
		"allprop(b:HPRatio=50,HitHPRatio=100,MPRatio=49,Dead=0)")
	// 虚弱在身，到期时刻＝现在 + 60 秒（生命期写在逐级行 Buff_VarProp 里，对象行没写——别当成
	// 没有生命期）：放 2 秒还在。
	f.pump(2 * time.Second)
	f.drain()
	var left time.Duration
	f.b.combat.mu.Lock()
	for _, buff := range f.b.combat.live.buffs {
		if buff.id == "buf_Relive_Weakness" {
			left = buff.expireAt.Sub(combatNow())
		}
	}
	f.b.combat.mu.Unlock()
	if left != 58*time.Second {
		t.Fatalf("原地疗伤的虚弱该还在身、还剩 58 秒：剩 %v", left)
	}
	// 没倒地了：再来一条丢弃（不扣钱）。
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveLocal), reliveInt(0)))
	if got := f.joined(f.b); got != "" {
		t.Fatalf("没倒地的复活请求应丢弃：%s", got)
	}
	if f.b.roleState.Money != 12000 {
		t.Fatalf("丢弃的复活请求不该扣钱：%d", f.b.roleState.Money)
	}
	// 当日次数到顶：再倒下也不受理。
	f.shock()
	f.drain()
	f.b.roleState.ReliveDay, f.b.roleState.DailyReliveCount = time.Now().Format("2006-01-02"), int32(reliveDailyLimit)
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveLocal), reliveInt(0)))
	if got := f.joined(f.b); got != "" || playerDownState(f.b) != logicDied {
		t.Fatalf("到顶不该疗伤：%s 倒地 %d", got, playerDownState(f.b))
	}
	if f.b.roleState.Money != 12000 {
		t.Fatalf("到顶不该扣钱：%d", f.b.roleState.Money)
	}
	// 换了一天：当日次数从头算。
	f.b.roleState.ReliveDay = "2000-01-01"
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveLocal), reliveInt(0)))
	pvpHas(t, "b", f.take(f.b), "b:LogicState=0", "b:DailyReliveCount=1", "m154(b,i:1)")
	if f.b.roleState.ReliveDay != time.Now().Format("2006-01-02") {
		t.Fatalf("疗伤日应记成今天：%q", f.b.roleState.ReliveDay)
	}
}

// TestReliveStrongNeedsSilver 痊愈疗伤只收官银：只有碎银不受理（钱不动）；原地疗伤碎银不够时
// 官银代付（客户端的算法：碎银不足且持有官银就按官银收）。
func TestReliveStrongNeedsSilver(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.drain()
	f.b.roleState.Money = 1_000_000
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveStrong), reliveInt(0)))
	if got := f.joined(f.b); got != "" || playerDownState(f.b) != logicInjury || f.b.roleState.Money != 1_000_000 {
		t.Fatalf("碎银付不了痊愈疗伤：%s 倒地 %d 钱 %d", got, playerDownState(f.b), f.b.roleState.Money)
	}
	f.b.roleState.Money, f.b.roleState.OfficialSilver = 0, 100000
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveLocal), reliveInt(0)))
	pvpCheck(t, "b", f.take(f.b)[:1], "o:1/1:CapitalType2=T")
	if f.b.roleState.OfficialSilver != 95000 || f.b.roleState.Money != 0 {
		t.Fatalf("原地疗伤官银代付该扣 5 两官银：官银 %d 碎银 %d", f.b.roleState.OfficialSilver, f.b.roleState.Money)
	}
}

// TestReliveStrongReviveUsesSilver 原地痊愈疗伤（m290 [4, 0]）：官银、回满、没有虚弱；在重伤
// 里也能点（重伤窗随时可点）；重伤价 10 两；起身把重伤时攒的怒归零。
func TestReliveStrongReviveUsesSilver(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.drain()
	f.setMP(f.b, 5)
	f.b.roleState.OfficialSilver = 100000
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveStrong), reliveInt(0)))
	pvpCheck(t, "b", f.take(f.b),
		"o:1/1:CapitalType2=T", "b:rec114-row0", "b:LogicState=0", "b:HitHPRatio=100", "b:HitHP=1000",
		"b:HPRatio=100", "b:HP=1000", "b:MPRatio=100", "b:MP=55", "b:CantAttack=0", "b:State=", "b:SP=0",
		"m1(i:1,s:8603)", "m154(b,i:4)", "b:ReliveCount=1", "b:DailyReliveCount=1")
	if f.b.roleState.OfficialSilver != 90000 {
		t.Fatalf("重伤痊愈疗伤该扣 10 两官银：%d", f.b.roleState.OfficialSilver)
	}
	// 怒 / 战意不只发帧，内存里也归零（不然内存里还有怒、客户端显示 0）。
	f.b.combat.mu.Lock()
	sp, fp := f.b.combat.live.sp, f.b.combat.live.fp
	f.b.combat.mu.Unlock()
	if sp != 0 || fp != 0 {
		t.Fatalf("起身后怒 %d / 战意 %d 应归零", sp, fp)
	}
}

// TestReliveNearReviveTravels 就近疗伤（m290 [2, 0]）：先给 5 秒读条（官服 复活.pcapng 37.837
// m290 [2] → 37.934 m25 5000）；到点 m187 过场 → 0x1F 传到本场景最近的复活点 → 按 NearRelive 回
// 25% 血 / 10% 蓝（42.911）；没排复活点的场景去初始复活点。
func TestReliveNearReviveTravels(t *testing.T) {
	f := newPvpFixture(t)
	data := relivedata.Parse(nil, []byte("[17]\ncity05_01=17,900,30,500,1.0,ui_pos_A,HomeA\ncity05_02=17,500,30,900,2.0,ui_pos_B,HomeB\n"),
		[]byte("[init]\nnoschool=17,911.073,31.192,537.350,1.742,ui_pos_ReliveCJ101702,HomePointcity05B\n"))
	resource := "born01"
	f.b.roleState.Resource = resource
	useReliveData(t, data, resource, 17)
	f.shock()
	// 站在 (880, 480)：离 (900, 500) 近、离 (500, 900) 远；横纵坐标要是弄反了（当成站在
	//(480, 880)）就会挑到后一个。
	f.b.roleState.Position = [4]float64{880, 30, 480, 0}
	f.drain()
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveNear), reliveInt(0)))
	pvpCheck(t, "b", f.take(f.b), "m25(i:5000)") // 读条期间还没起身
	f.pump(4 * time.Second)
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("读条 5 秒没到不该起身：%d", down)
	}
	f.take(f.b)
	f.pump(time.Second)
	maxMP := playerMaxMP(f.b)
	got := f.take(f.b)
	// 读条的这 5 秒里攻方脱战进警戒态的帧也在这条线路上：从过场那一帧起逐帧比。
	i := 0
	for i < len(got) && got[i] != "m187(b)" {
		i++
	}
	if i+3 > len(got) {
		t.Fatalf("读条到点该有过场、落位与起身：%s", strings.Join(got, " | "))
	}
	got = got[i:]
	pvpCheck(t, "b", got[:2], "m187(b)", "loc(b,900.000,30.000,500.000,1.000)")
	pvpBefore(t, "b", got, "loc(b,900.000", "b:Dead=0")
	pvpBefore(t, "b", got, "b:HP=250", "m154(b,i:2)")
	pvpHas(t, "b", got, "b:HPRatio=25", "b:HP=250", fmt.Sprintf("b:MP=%d", maxMP/10), "b:LogicState=0",
		"m1(i:1,s:8603)", "m154(b,i:2)")
	if f.b.roleState.Position != [4]float64{900, 30, 500, 1.0} {
		t.Fatalf("就近该传到最近的复活点：%v", f.b.roleState.Position)
	}
	if _, _, down := f.hp(f.b); down != 0 {
		t.Fatalf("应已起身：%d", down)
	}
	// 没排复活点的场景（场景号 99 表里没有）：去初始复活点。
	useReliveData(t, data, resource, 99)
	f.backBeside()
	f.shock()
	f.drain()
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveNear), reliveInt(0)))
	f.pump(5 * time.Second)
	f.take(f.b)
	if f.b.roleState.Position != [4]float64{911.073, 31.192, 537.350, 1.742} {
		t.Fatalf("没排复活点该去初始复活点：%v", f.b.roleState.Position)
	}
}

// TestReliveDestMissingStays 复活点解析不出目的地（场景号不在 scenes.ini）：人照常起（读条到点，
// 「疗伤成功」、154 都有），留在原地、没有过场与传送帧。
func TestReliveDestMissingStays(t *testing.T) {
	f := newPvpFixture(t)
	data := relivedata.Parse([]byte("[17]\ncity05_01=17,900,30,500,1.0,ui_pos_A,HomeA\n"), nil, nil)
	useReliveData(t, data, "", 17)
	relivePointDest = func(*Server, relivedata.Point) (sceneDestination, bool) { return sceneDestination{}, false }
	f.shock()
	before := f.b.roleState.Position
	f.drain()
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveNear), reliveInt(0)))
	f.pump(5 * time.Second)
	pvpHas(t, "b", f.take(f.b), "m25(i:5000)", "b:HPRatio=25", "b:LogicState=0", "m154(b,i:2)")
	if got := f.joined(f.b) + f.joined(f.c); strings.Contains(got, "loc(") || strings.Contains(got, "op0C") {
		t.Fatalf("解析不出目的地不该传送：%s", got)
	}
	if got := f.b.roleState.Position; got != before {
		t.Fatalf("解析不出目的地该留在原地：%v", got)
	}
}

// TestReliveNearCastPlayerGone 就近的读条期间下线：到点空转（不下发、不传送，人还是倒着的）。下线
// 走公共离线链（摘名册、离场，State 不改——断线 / 退到选角同款），闸认名册。
func TestReliveNearCastPlayerGone(t *testing.T) {
	f := newPvpFixture(t)
	f.shock()
	f.drain()
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveNear), reliveInt(0)))
	pvpCheck(t, "b", f.take(f.b), "m25(i:5000)")
	f.s.playerLeave(f.b)
	f.pump(5 * time.Second)
	if got := f.joined(f.b); got != "" {
		t.Fatalf("读条期间下线，到点不该再下发：%s", got)
	}
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("读条期间下线，到点不该起身：%d", down)
	}
}

// TestReliveNearReviveCrossesScene 复活点在别的场景：复活点 → 目的地走真的换算面（串里的场景号
// → scenes.ini 的配置与资源名），起身后跨场景重入（0x0C → 间隙后 0x0B/0x0D），就绪后落在复活点。
func TestReliveNearReviveCrossesScene(t *testing.T) {
	f := newPvpFixture(t)
	scene := f.s.sceneGlobalIndexOf("born01")
	if scene < 0 {
		t.Skip("scenes.ini 里没有 born01")
	}
	data := relivedata.Parse(nil, nil, []byte(fmt.Sprintf(
		"[init]\nnoschool=%d,911.073,31.192,537.350,1.742,ui_pos_ReliveCJ101702,HomePointcity05B\n", scene)))
	useReliveData(t, data, "", 0)
	prevGap := sceneSwitchGap
	sceneSwitchGap = time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	f.shock()
	f.drain()
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveNear), reliveInt(0)))
	pvpCheck(t, "b", f.take(f.b), "m25(i:5000)")
	f.pump(5 * time.Second)
	got := f.take(f.b)
	pvpBefore(t, "b", got, "m187(b)", "b:LogicState=0")
	pvpBefore(t, "b", got, "m154(b,i:2)", "op0C")
	pvpHas(t, "b", got, "b:LogicState=0", "m154(b,i:2)", "op0C")
	// 异步段走真实时钟。
	deadline := time.Now().Add(10 * time.Second)
	for f.s.pendingSceneSwitch(f.b) == nil && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if f.s.pendingSceneSwitch(f.b) == nil {
		t.Fatal("间隙后该进到等就绪")
	}
	deadline = time.Now().Add(10 * time.Second)
	for len(*f.out[f.b]) < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := f.joined(f.b); got != "op0B | op0D" {
		t.Fatalf("跨场景重入该发 0x0B / 0x0D：%s", got)
	}
	st := f.b.roleState
	if st.Resource != "born01" || st.Position != [4]float64{911.073, 31.192, 537.350, 1.742} {
		t.Fatalf("该落在复活点：场景 %q 位置 %v", st.Resource, st.Position)
	}
	f.s.clientReady(f.b)
	if got := f.joined(f.b); !strings.HasPrefix(got, "loc(o:") || !strings.Contains(got, ",911.073,31.192,537.350,1.742)") {
		t.Fatalf("就绪后该落在复活点：%s", got)
	}
}

// TestReliveReturnCityOnlyWhenShocked 回城修养（m290 [0]）只有休克窗才有：重伤里发出来丢弃；
// 休克后不读条、不扣钱、连续疗伤先归零（官服 复活.pcapng 347.018 起身帧最前是 ReliveCount=0）→
// m187 过场 → 0x1F 落到绑定的复活点 → 回满，没绑的去出生地，再没有去初始复活点。
func TestReliveReturnCityOnlyWhenShocked(t *testing.T) {
	f := newPvpFixture(t)
	data := relivedata.Parse(nil, nil, []byte("[init]\nnoschool=17,911.073,31.192,537.350,1.742,ui_pos_ReliveCJ101702,HomePointcity05B\n"))
	useReliveData(t, data, "born01", 17)
	f.b.roleState.Resource = "born01"
	f.injure()
	f.drain()
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveReturnCity)))
	if got := f.joined(f.b); got != "" || playerDownState(f.b) != logicInjury {
		t.Fatalf("重伤里发回城修养应丢弃：%s 倒地 %d", got, playerDownState(f.b))
	}
	f.shockFromInjury()
	f.drain()
	f.b.roleState.RelivePositon = "17,915.753,31.2,537.3,1.742,ui_pos_ReliveCJ101702"
	f.b.roleState.ReliveCount, f.b.roleState.DailyReliveCount = 3, 2
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveReturnCity)))
	got := f.take(f.b)
	pvpCheck(t, "b", got[:3], "b:ReliveCount=0", "m187(b)", "loc(b,915.753,31.200,537.300,1.742)")
	pvpHas(t, "b", got[3:], "b:HP=1000", "b:MP=55", "b:Dead=0", "b:LogicState=0", "m1(i:1,s:8603)", "m154(b,i:0)")
	pvpBefore(t, "b", got, "loc(b,915.753", "b:Dead=0")
	pvpBefore(t, "b", got, "b:HP=1000", "m154(b,i:0)")
	if strings.Contains(strings.Join(got, " | "), "DailyReliveCount") || strings.Contains(strings.Join(got, " | "), "CapitalType") {
		t.Fatalf("回城修养不动当日次数、不扣钱：%s", strings.Join(got, " | "))
	}
	if f.b.roleState.ReliveCount != 0 || f.b.roleState.DailyReliveCount != 2 {
		t.Fatalf("回城修养只把连续疗伤归零：连续 %d 当日 %d", f.b.roleState.ReliveCount, f.b.roleState.DailyReliveCount)
	}
	if got := f.b.roleState.Position; got != [4]float64{915.753, 31.2, 537.3, 1.742} {
		t.Fatalf("回城该落在绑定的复活点：%v", got)
	}
	// 没绑复活点：去出生地（客户端文案 ui_fuhuo_nobind；出生地也没有才去初始复活点——夹具里
	// 出生地总有值，那一级分支这里走不到）。
	f.b.roleState.RelivePositon = ""
	f.backBeside()
	f.shock()
	f.drain()
	place := f.s.guideBirthplace(f.b)
	if place.Scene == "" {
		t.Skip("夹具里没有出生地")
	}
	f.b.roleState.Resource = place.Resource
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveReturnCity)))
	f.take(f.b)
	if got := f.b.roleState.Position; got != place.Position {
		t.Fatalf("没绑复活点该去出生地：%v（要 %v）", got, place.Position)
	}
}

// TestReliveUnknownTypeIgnored 不接的复活类型、值表畸形：只留痕。
func TestReliveUnknownTypeIgnored(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.drain()
	for _, msg := range []entergen.CustomInbound{
		reliveMsg(reliveInt(290)), // 没有类型
		reliveMsg(reliveInt(290), entergen.CustomInboundValue{Type: 6, Text: "x"}), // 类型不是整数
		reliveMsg(reliveInt(290), reliveInt(3)),                                    // 监狱复活没接
		reliveMsg(reliveInt(290), reliveInt(99)),                                   // 不认识
	} {
		f.s.dispatchCustom(f.b, msg)
	}
	if got := f.joined(f.b); got != "" || playerDownState(f.b) != logicInjury {
		t.Fatalf("不接的复活请求不该有应答：%s 倒地 %d", got, playerDownState(f.b))
	}
	// 类型是 double 也认（官服 3122.329 的 m290 [7, 1, obj] 里 7 就是 double）：值表原样走一遍救治的入口。
	f.s.dispatchCustom(f.b, enterMsg(290, enterF64(reliveCure), enterF64(cureHelp)))
	if got := f.joined(f.b); got != "" {
		t.Fatalf("double 形的呼救不该有帧：%s", got)
	}
}

// enterF64 上行值表里的 double。
func enterF64(v float64) entergen.CustomInboundValue {
	return entergen.CustomInboundValue{Type: 5, Float64: v}
}

// enterMsg 带消息号的上行值表（首值是号）。
func enterMsg(id int32, values ...entergen.CustomInboundValue) entergen.CustomInbound {
	return entergen.CustomInbound{Values: append([]entergen.CustomInboundValue{reliveInt(id)}, values...)}
}

// TestReliveCostIsClientFormula 疗伤费＝客户端 get_confirm_menoy 的算法：重伤 5 / 10、休克 8 / 16
// （原地 / 痊愈），连续第 4 次起 基价 × (5 + (n − 3)² / 2) / 5。
func TestReliveCostIsClientFormula(t *testing.T) {
	cases := []struct {
		kind, down, streak int
		capital            int32
		cost               int64
	}{
		{reliveLocal, logicInjury, 0, 1, 5000}, {reliveLocal, logicDied, 0, 1, 8000},
		{reliveStrong, logicInjury, 0, 2, 10000}, {reliveStrong, logicDied, 0, 2, 16000},
		{reliveLocal, logicDied, 2, 1, 8000},     // 第 3 次还是基价
		{reliveLocal, logicDied, 3, 1, 8800},     // 第 4 次：8 × (5 + 0.5) / 5
		{reliveStrong, logicInjury, 4, 2, 14000}, // 第 5 次：10 × (5 + 2) / 5
	}
	for _, c := range cases {
		capital, cost := reliveCost(c.kind, c.down, c.streak)
		if capital != c.capital || cost != c.cost {
			t.Errorf("reliveCost(%d, %d, %d) = %d / %d，要 %d / %d", c.kind, c.down, c.streak, capital, cost, c.capital, c.cost)
		}
	}
}

// TestReliveStreakResetsAfterGap 「连续疗伤」：30 秒内再疗是连续第 2 次；与上一次整
// reliveStreakGap 还算连续；超过它从头算，当日次数照涨。
func TestReliveStreakResetsAfterGap(t *testing.T) {
	f := newPvpFixture(t)
	f.b.roleState.Money = 1_000_000
	local := func() []string {
		f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveLocal), reliveInt(0)))
		return f.take(f.b)
	}
	lastAt := func() time.Time {
		f.b.combat.mu.Lock()
		defer f.b.combat.mu.Unlock()
		return f.b.combat.live.reliveAt
	}
	f.shock()
	f.drain()
	pvpHas(t, "b", local(), "b:ReliveCount=1", "b:DailyReliveCount=1")
	// 紧接着（打倒用去几秒）再疗：连续第 2 次、当日第 2 次。
	f.shock()
	f.drain()
	pvpHas(t, "b", local(), "b:ReliveCount=2", "b:DailyReliveCount=2")
	// 从上一次疗伤算起整 reliveStreakGap：还算连续。
	at := lastAt()
	f.shock()
	f.drain()
	f.pump(reliveStreakGap - combatNow().Sub(at))
	pvpHas(t, "b", local(), "b:ReliveCount=3", "b:DailyReliveCount=3")
	// 超过 reliveStreakGap：从头算。
	at = lastAt()
	f.shock()
	f.drain()
	f.pump(reliveStreakGap + time.Second - combatNow().Sub(at))
	pvpHas(t, "b", local(), "b:ReliveCount=1", "b:DailyReliveCount=4")
}

// ---- 救治 ----

// TestCureStartAndFinish 救治重伤的人（m290 [7, 1, 目标]）：受理后两人各挂标记（对端也收得到
// m169——救治者客户端靠目标身上的标记判能不能再救）、5 秒后按 CureRelive 回 50% 血 / 30% 蓝
// 起身、被救者挂 buf_assist_2。
func TestCureStartAndFinish(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.pump(4 * time.Second) // 过了受击状态清空那一拍
	f.setMP(f.b, 20)
	f.c.roleState.Position = [4]float64{102, 5, 200, 0} // 离 b 1 米
	f.drain()
	f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
	if playerCureBy(f.b) != f.c {
		t.Fatal("救治应受理")
	}
	if !f.cureBuffKnown(buffCureAssist) || !f.cureBuffKnown(buffCureRunning) || !f.cureBuffKnown(buffCureDone) {
		t.Skip("技能目录里没有救治的标记 buff")
	}
	pvpHas(t, "c", f.take(f.c),
		"m169(i:0,s:buf_assist_1,c,c,s:旁观者,s:旁观者,i:T64,i:5)",
		"m169(i:0,s:buf_hurt_assist,b,c,s:丁戊己,s:旁观者,i:T64,i:0)")
	pvpHas(t, "b", f.take(f.b),
		"m169(i:0,s:buf_assist_1,c,c,s:旁观者,s:旁观者,i:T64,i:5)",
		"b:CantMove=1", "b:CantUseQingGong=1",
		"m169(i:0,s:buf_hurt_assist,b,c,s:丁戊己,s:旁观者,i:T64,i:0)")
	// 读条没到：还是重伤、救治中的人不出招；两边的标记 buff 一直在身。
	f.pump(4 * time.Second)
	if _, _, down := f.hp(f.b); down != logicInjury || playerCureBy(f.b) != f.c {
		t.Fatalf("读条没到不该起身：倒地 %d", down)
	}
	if !f.s.liveSnapOf(f.b).buffs[buffCureRunning] || !f.s.liveSnapOf(f.c).buffs[buffCureAssist] {
		t.Fatal("读条期间两边的标记 buff 该一直在身")
	}
	f.pump(time.Second)
	if hp, _, down := f.hp(f.b); hp != 500 || down != 0 {
		t.Fatalf("救治完成应起身回一半血：血 %d 倒地 %d", hp, down)
	}
	if got := f.mp(f.b); got != playerMaxMP(f.b)*30/100 {
		t.Fatalf("救治完成该回三成蓝：%d", got)
	}
	if playerCureBy(f.b) != nil {
		t.Fatal("救治完成后标记该清")
	}
	pvpHas(t, "b", f.take(f.b), "b:rec114-row0", "b:HPRatio=50", "b:HP=500", "b:CantMove=0",
		"b:CantAttack=0", "b:State=", "b:LogicState=0",
		"m169(i:1,s:buf_hurt_assist,b,c,s:丁戊己,s:旁观者,i:T64,i:0)",
		"m169(i:0,s:buf_assist_2,b,c,s:丁戊己,s:旁观者,i:T64,i:5)")
	// 起身后的还手照旧（a 不正当打过 b）：和平模式也受理。
	if got := f.cast(f.b, basicAttack, f.a); !strings.Contains(strings.Join(got, " | "), "b:CurSkillID=zs_normal_00") {
		t.Fatalf("被救起后应能出招：%s", strings.Join(got, " | "))
	}
}

// TestCureRejected 救治的条件（客户端 cancure 同款）在服务端再判一遍：不是重伤、内力不足、血量
// 不够、太远（15 米整就不行：客户端要 < 15）、过了可救时间（60 秒）都不受理，只留痕、没有帧。
func TestCureRejected(t *testing.T) {
	f := newPvpFixture(t)
	cure := func() {
		f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
		if got := f.joined(f.b) + f.joined(f.c); got != "" {
			t.Fatalf("不受理不该有帧：%s", got)
		}
		if playerCureBy(f.b) != nil {
			t.Fatal("不该受理")
		}
	}
	f.c.roleState.Position = [4]float64{102, 5, 200, 0}
	cure() // 没倒地（从没倒过）
	f.injure()
	// 起来过一次的人（倒地起点还在、60 秒内）：不是重伤，不受理。
	f.s.relivePlayer(f.b, "测试")
	f.drain()
	cure()
	f.injure()
	f.pump(4 * time.Second)
	f.drain()
	f.c.roleState.Position = [4]float64{116, 5, 200, 0}
	cure() // 太远（离 b 整 15 米）
	f.c.roleState.Position = [4]float64{102, 5, 200, 0}
	f.setMP(f.c, 22) // 22/55＝40：须高于 40
	cure()
	f.setMP(f.c, 55)
	f.setHP(f.c, 800, 1000) // 实力相当时血比值 × 2 须 > 160
	cure()
	f.setHP(f.c, 1000, 1000)
	// 可救时间整 CureRelive.ValidTime（60 秒）：过线。内力上限抬到 1000，流失（每秒 10 点）
	// 不至于让人在这 60 秒里先休克。
	f.setMPBase(f.b, 1000)
	f.setMP(f.b, 1000)
	valid := f.s.reliveRule(reliveCure).ValidTime
	f.b.combat.mu.Lock()
	since := combatNow().Sub(f.b.combat.live.downAt)
	f.b.combat.mu.Unlock()
	if valid <= since {
		t.Skipf("夹具里打倒就用掉 %s，没有可救时间可测", since)
	}
	f.pump(valid - since)
	f.drain()
	if _, _, down := f.hp(f.b); down != logicInjury {
		t.Fatalf("布景：b 应仍是重伤：%d", down)
	}
	cure()
}

// TestCurePowerDelta 实力差（救治者 − 被救者）与血量的门（客户端同款）：血比值 × 2 > 160 − 实力差
// ——自己比对方弱得越多，要的血越多；差到 −40 满血也不行（客户端另写的「实力差 > −40」包在
// 这一条里）；高出 40 时六成五就行。
func TestCurePowerDelta(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.pump(4 * time.Second)
	f.c.roleState.Position = [4]float64{102, 5, 200, 0}
	f.drain()
	f.c.jingMai.powerPinned = true
	try := func(level int32, hp int) bool {
		f.c.roleState.JingMaiState.PowerLevel = level
		f.setHP(f.c, hp, 1000)
		f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
		f.drain()
		accepted := playerCureBy(f.b) == f.c
		if accepted {
			// 受理了的收掉（摘两边的标记），下一条照旧从「没在救治中」起步。
			f.s.cancelCure(f.b, f.c)
			f.drain()
		}
		return accepted
	}
	if try(-40, 1000) {
		t.Fatal("实力差到 −40：满血也不能救")
	}
	if !try(-39, 1000) {
		t.Fatal("实力差 −39：满血该能救（血比值 × 2 = 200 > 199）")
	}
	if !try(0, 850) {
		t.Fatal("实力相当：八成五的血该能救（170 > 160）")
	}
	if try(0, 800) {
		t.Fatal("实力相当：八成的血不够（160 ≤ 160）")
	}
	if !try(40, 650) {
		t.Fatal("实力高出 40：六成五的血该能救（130 > 120）")
	}
	if try(40, 600) {
		t.Fatal("实力高出 40：六成的血不够（120 ≤ 120）")
	}
}

// TestCureRejectedDownedRescuer 救治者自己倒着（内力是满的、没带任何标记）：血是 0，过不了血量的门；
// 实力点数高出对方 160 以上时血量的门拦不住（0 > 160 − 实力差），靠「自己倒着」那一条挡。
func TestCureRejectedDownedRescuer(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.c.roleState.Position = [4]float64{101.5, 5, 200, 0}
	f.setHP(f.c, 3, 1000)
	if !f.beatBy(f.a, f.c, logicInjury) {
		t.Fatal("c 应重伤")
	}
	f.setMP(f.b, playerMaxMP(f.b))
	try := func() {
		f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.c)))
		if got := f.joined(f.b) + f.joined(f.c); got != "" || playerCureBy(f.c) != nil {
			t.Fatalf("自己倒着不该能救：%s", got)
		}
	}
	try()
	f.b.jingMai.powerPinned = true
	f.b.roleState.JingMaiState.PowerLevel = 200
	try()
}

// TestCureRejectedWhileCuringOrAssisting 已在救治中不换人；救治者带着 buf_assist_1（60 秒内救过人）
// 不能再救；救治者自己倒着不能救。
func TestCureRejectedWhileCuringOrAssisting(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.pump(4 * time.Second)
	f.c.roleState.Position = [4]float64{102, 5, 200, 0}
	f.a.roleState.Position = [4]float64{100.6, 5, 200, 0}
	f.drain()
	if !f.cureBuffKnown(buffCureAssist) {
		t.Skip("技能目录里没有救治的标记 buff")
	}
	f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
	if playerCureBy(f.b) != f.c {
		t.Fatal("第一个救治者应受理")
	}
	f.drain()
	// a（把 b 打倒的人，也站在 1 米内）想救：b 已在救治中。a 是江湖模式，c 是和平——都一样。
	f.peace(f.c)
	f.s.dispatchCustom(f.a, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
	if got := f.joined(f.a) + f.joined(f.b) + f.joined(f.c); got != "" || playerCureBy(f.b) != f.c {
		t.Fatalf("救治中不该换人：%s", got)
	}
	// 救治中打不进结算（a 出招照常受理，没有命中帧）。
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(5 * time.Second) // 读条到点
	if hp, _, down := f.hp(f.b); hp != 500 || down != 0 {
		t.Fatalf("救治完成应起身：血 %d 倒地 %d", hp, down)
	}
	if got := f.joined(f.b) + f.joined(f.c); strings.Contains(got, "m24(b,") || strings.Contains(got, "m205") {
		t.Fatalf("救治中不该有命中帧：%s", got)
	}
	// c 的 buf_assist_1 还在身（60 秒）：b 再被打成重伤，c 不能马上再救。
	f.pump(2 * time.Second)
	f.setHP(f.b, 3, 1000)
	if !f.beat(f.b, logicInjury) {
		t.Fatal("b 应再次重伤")
	}
	// b 带 buf_assist_2（刚被救起）、c 带 buf_assist_1：两条都不满足。
	f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
	if got := f.joined(f.b) + f.joined(f.c); got != "" || playerCureBy(f.b) != nil {
		t.Fatalf("刚被救起 / 刚救过人不该再救：%s", got)
	}
	// 救治者自己倒着（还带着 buf_assist_1，两个条件都不满足）：不受理。
	f.pump(2 * time.Second)
	f.setHP(f.c, 3, 1000)
	f.a.roleState.Position = [4]float64{102, 5, 200, 0}
	if !f.beat(f.c, logicInjury) {
		t.Fatal("c 应重伤")
	}
	f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
	if playerCureBy(f.b) != nil {
		t.Fatal("自己倒着不该能救")
	}
}

// cureOnce 夹具布景：c 把重伤的 b 救起来（5 秒）——c 带 buf_assist_1（60 秒）、b 带 buf_assist_2
// （300 秒）。返回两个标记 buff 在不在技能目录里（不在就没法布景）。
func (f *pvpFixture) cureOnce() bool {
	f.injure()
	f.pump(4 * time.Second)
	f.c.roleState.Position = [4]float64{102, 5, 200, 0}
	f.a.roleState.Position = [4]float64{100.6, 5, 200, 0}
	f.drain()
	f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
	if playerCureBy(f.b) != f.c {
		panic("cureOnce: 救治没受理")
	}
	f.pump(5 * time.Second)
	f.drain()
	if _, _, down := f.hp(f.b); down != 0 {
		panic("cureOnce: 救治没完成")
	}
	return f.cureBuffKnown(buffCureAssist) && f.cureBuffKnown(buffCureRunning) && f.cureBuffKnown(buffCureDone)
}

// cureTry rescuer 对 target 发一条救治，返回有没有受理（没受理的话三个人都不该有帧）。
func (f *pvpFixture) cureTry(rescuer, target *Player) bool {
	f.setMP(rescuer, playerMaxMP(rescuer))
	f.s.dispatchCustom(rescuer, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(target)))
	f.drain()
	return playerCureBy(target) == rescuer
}

// TestCureRejectedTargetJustCured 被救者带 buf_assist_2（刚被救起，300 秒）：再被打成重伤，
// 没带 buf_assist_1 的人（满血、内力足、站在半米内）也不能再救。
func TestCureRejectedTargetJustCured(t *testing.T) {
	f := newPvpFixture(t)
	if !f.cureOnce() {
		t.Skip("技能目录里没有救治的标记 buff")
	}
	f.pump(2 * time.Second)
	f.setHP(f.b, 3, 1000)
	if !f.beat(f.b, logicInjury) {
		t.Fatal("b 应再次重伤")
	}
	if f.cureTry(f.a, f.b) {
		t.Fatal("刚被救起的人不该再被救")
	}
	if got := f.joined(f.a) + f.joined(f.b) + f.joined(f.c); got != "" {
		t.Fatalf("不受理不该有帧：%s", got)
	}
}

// TestCureRejectedRescuerJustCured 救治者带 buf_assist_1（刚救过人，60 秒）：b 反手把 a 打成
// 重伤（a 没带 buf_assist_2），c 去救 a 也不受理。
func TestCureRejectedRescuerJustCured(t *testing.T) {
	f := newPvpFixture(t)
	if !f.cureOnce() {
		t.Skip("技能目录里没有救治的标记 buff")
	}
	f.setHP(f.a, 3, 1000)
	if !f.beatBy(f.b, f.a, logicInjury) {
		t.Fatal("a 应重伤")
	}
	if f.cureTry(f.c, f.a) {
		t.Fatal("刚救过人的人不该能再救")
	}
	if got := f.joined(f.a) + f.joined(f.b) + f.joined(f.c); got != "" {
		t.Fatalf("不受理不该有帧：%s", got)
	}
}

// TestCureCancelledWhenRescuerLeaves 读条期间救治者走开：到点作废，两边标记都摘、被救的人还躺着。
func TestCureCancelledWhenRescuerLeaves(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.pump(4 * time.Second)
	f.c.roleState.Position = [4]float64{102, 5, 200, 0}
	f.drain()
	f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
	if playerCureBy(f.b) != f.c {
		t.Fatal("救治应受理")
	}
	f.drain()
	f.c.roleState.Position = [4]float64{140, 5, 200, 0}
	f.pump(5 * time.Second)
	if _, _, down := f.hp(f.b); down != logicInjury || playerCureBy(f.b) != nil {
		t.Fatalf("救治作废：倒地 %d 标记 %v", down, playerCureBy(f.b))
	}
	if f.cureBuffKnown(buffCureAssist) {
		pvpHas(t, "c", f.take(f.c), "m169(i:1,s:buf_assist_1,c,")
		pvpHas(t, "b", f.take(f.b), "b:CantMove=0", "m169(i:1,s:buf_hurt_assist,b,")
		pvpHas(t, "a", f.take(f.a), "m169(i:1,s:buf_hurt_assist,b,", "m169(i:1,s:buf_assist_1,c,") // 旁观者也收得到
	}
	// 作废之后再走回来还能救。
	f.c.roleState.Position = [4]float64{102, 5, 200, 0}
	f.drain()
	f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
	if playerCureBy(f.b) != f.c {
		t.Fatal("作废后应能再救")
	}
}

// cureStartCure 夹具布景：b 重伤（过了受击状态清空那一拍），c 站到 b 旁 1 米开始救治（读条 5 秒）。
func (f *pvpFixture) cureStartCure(t *testing.T) {
	t.Helper()
	f.injure()
	f.pump(4 * time.Second)
	f.c.roleState.Position = [4]float64{102, 5, 200, 0}
	f.drain()
	f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
	if playerCureBy(f.b) != f.c {
		t.Fatal("救治应受理")
	}
	f.drain()
}

// cureCancelled 断言到点的救治作废：b 还躺着、标记已清、两边的标记 buff 都摘了（旁观者 a 也收
// 得到摘帧）。
func (f *pvpFixture) cureCancelled(t *testing.T) {
	t.Helper()
	if _, _, down := f.hp(f.b); down != logicInjury || playerCureBy(f.b) != nil {
		t.Fatalf("救治应作废：倒地 %d 标记 %v", down, playerCureBy(f.b))
	}
	if !f.cureBuffKnown(buffCureAssist) {
		return
	}
	pvpHas(t, "c", f.take(f.c), "m169(i:1,s:buf_assist_1,c,")
	pvpHas(t, "b", f.take(f.b), "b:CantMove=0", "m169(i:1,s:buf_hurt_assist,b,")
	pvpHas(t, "a", f.take(f.a), "m169(i:1,s:buf_hurt_assist,b,", "m169(i:1,s:buf_assist_1,c,")
}

// TestCureCancelledWhenRescuerFalls 读条期间救治者被打倒：到点作废。
func TestCureCancelledWhenRescuerFalls(t *testing.T) {
	f := newPvpFixture(t)
	f.cureStartCure(t)
	f.a.roleState.Position = [4]float64{102, 5, 200, 0}
	f.setHP(f.c, 3, 1000)
	if !f.beat(f.c, logicInjury) {
		t.Fatal("c 应重伤")
	}
	f.pump(5 * time.Second)
	f.cureCancelled(t)
}

// TestCureCancelledWhenSomeoneGone 读条期间救治者下线、换了场景，或被救的人下线：到点作废。
func TestCureCancelledWhenSomeoneGone(t *testing.T) {
	setScene := func(pl *Player, scene string) {
		pl.npcMu.Lock()
		pl.npcScene = scene
		pl.npcMu.Unlock()
	}
	cases := []struct {
		name string
		gone func(f *pvpFixture)
		back func(f *pvpFixture)
	}{
		{"救治者下线", func(f *pvpFixture) { f.c.State = PlOffline }, func(f *pvpFixture) { f.c.State = PlOnline }},
		{"救治者换了场景", func(f *pvpFixture) { setScene(f.c, "elsewhere") }, func(f *pvpFixture) { setScene(f.c, f.scene) }},
		{"被救的人下线", func(f *pvpFixture) { f.b.State = PlOffline }, func(f *pvpFixture) { f.b.State = PlOnline }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newPvpFixture(t)
			f.cureStartCure(t)
			c.gone(f)
			f.pump(5 * time.Second)
			c.back(f)
			f.cureCancelled(t)
		})
	}
}

// TestCureCancelOnOtherRevive 救治中被救的人自己点了疗伤：救治作废（两边的标记都摘），照疗伤的
// 规则起身；到点的读条什么都不做。
func TestCureCancelOnOtherRevive(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.pump(4 * time.Second)
	f.c.roleState.Position = [4]float64{102, 5, 200, 0}
	f.b.roleState.Money = 100000
	f.drain()
	f.s.dispatchCustom(f.c, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureInjured), reliveObj(f.b)))
	if playerCureBy(f.b) != f.c {
		t.Fatal("救治应受理")
	}
	f.drain()
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveLocal), reliveInt(0)))
	if playerCureBy(f.b) != nil || playerDownState(f.b) != 0 {
		t.Fatalf("自己疗伤后救治应作废：标记 %v 倒地 %d", playerCureBy(f.b), playerDownState(f.b))
	}
	if f.cureBuffKnown(buffCureAssist) {
		pvpHas(t, "c", f.take(f.c), "m169(i:1,s:buf_assist_1,c,")
		pvpHas(t, "b", f.take(f.b), "m169(i:1,s:buf_hurt_assist,b,")
	}
	// 到点的读条什么都不做（两边的标记已摘，救治的两个人也没有别的帧；a 自己的脱战
	// 删行照旧，不在其内）。
	f.drain()
	f.pump(6 * time.Second)
	f.take(f.a)
	if hp, _, down := f.hp(f.b); hp != 500 || down != 0 {
		t.Fatalf("疗伤后 5 秒状态不该再变：血 %d 倒地 %d", hp, down)
	}
	if got := f.joined(f.b) + f.joined(f.c); got != "" {
		t.Fatalf("作废的救治到点不该有帧：%s", got)
	}
}

// TestCureStaleFinishAfterRefall 救治作废（被救的人自己疗伤）之后、读条到点之前又被打成重伤：
// 那是新的一次倒地，到点的旧读条什么都不做。
func TestCureStaleFinishAfterRefall(t *testing.T) {
	f := newPvpFixture(t)
	f.cureStartCure(t)
	f.b.roleState.Money = 100000
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveLocal), reliveInt(0)))
	if playerDownState(f.b) != 0 {
		t.Fatalf("自己疗伤应起身：%d", playerDownState(f.b))
	}
	f.setHP(f.b, 3, 1000)
	if !f.beat(f.b, logicInjury) {
		t.Fatal("b 应再次重伤")
	}
	f.pump(6 * time.Second)
	if _, _, down := f.hp(f.b); down != logicInjury || playerCureBy(f.b) != nil {
		t.Fatalf("新的倒地不该被旧读条救起：倒地 %d 标记 %v", down, playerCureBy(f.b))
	}
	if got := f.joined(f.b) + f.joined(f.c); strings.Contains(got, "buf_assist_2") || strings.Contains(got, "m154") ||
		strings.Contains(got, "b:LogicState=0") {
		t.Fatalf("旧读条到点不该有起身的帧：%s", got)
	}
}

// TestCureHelpOnlyTraced 呼叫救助（m290 [7, 2]）：没有官服样本，只留痕、不发帧。
func TestCureHelpOnlyTraced(t *testing.T) {
	f := newPvpFixture(t)
	f.injure()
	f.pump(4 * time.Second)
	f.drain()
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveCure), reliveInt(cureHelp)))
	if got := f.joined(f.b) + f.joined(f.c) + f.joined(f.a); got != "" {
		t.Fatalf("呼叫救助不该发帧：%s", got)
	}
}

// ---- GM ----

// TestReliveGmTyped gm relive <who> local：走客户端复活那条路（扣费、计数）。
func TestReliveGmTyped(t *testing.T) {
	f := newPvpFixture(t)
	f.shock()
	f.drain()
	f.b.roleState.Money = 100000
	if got := pvpGm(t, f.s, "relive", "丁戊己", "local"); !strings.Contains(got, "已按 local 起身") {
		t.Fatalf("gm relive local 应答：%q", got)
	}
	pvpHas(t, "b", f.take(f.b), "b:HP=500", "b:ReliveCount=1", "m154(b,i:1)")
	if f.b.roleState.Money != 92000 {
		t.Fatalf("该扣 8 两：%d", f.b.roleState.Money)
	}
	if got := pvpGm(t, f.s, "relive", "丁戊己", "bogus"); !strings.Contains(got, "没有倒地") {
		t.Fatalf("已起身的人 gm relive bogus 应答没有倒地：%q", got)
	}
	// 重伤里点回城修养（只有休克窗才有）：没起身，应答如实说。
	f.injure()
	f.drain()
	if got := pvpGm(t, f.s, "relive", "丁戊己", "city"); !strings.Contains(got, "没起身") || playerDownState(f.b) != logicInjury {
		t.Fatalf("重伤里回城修养不该起身：%q 倒地 %d", got, playerDownState(f.b))
	}
	if got := pvpGm(t, f.s, "relive", "丁戊己", "bogus"); !strings.Contains(got, "类型不认识") {
		t.Fatalf("倒着的人 gm relive bogus 应答类型不认识：%q", got)
	}
	// 休克之后：类型不分大小写。
	f.shockFromInjury()
	f.drain()
	if got := pvpGm(t, f.s, "relive", "丁戊己", "CITY"); !strings.Contains(got, "已按 city 起身") || playerDownState(f.b) != 0 {
		t.Fatalf("休克后 gm relive CITY 应答：%q 倒地 %d", got, playerDownState(f.b))
	}
}
