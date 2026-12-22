package fssoloworld

// npcparry_test.go 任务 boss 对玩家的架招（npcparry.go）与松架后的技能包技能（npcai.go nbCast）。
// 基准是官服 完整引导-女 韩枫 / 变身 boss 两场（tmp/guide9/bosstrack.py / singles.py）。

import (
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// newParryFixture 韩枫那一类的 boss（BossNpc、没配 AI 编辑包、技能包 Npc_born_mscz02、100 血）；
// 战斗时钟走夹具时钟。
func newParryFixture(t *testing.T) *hurtFixture { return newParryFixtureLife(t, "100") }

// newParryFixtureLife 同上，血量自定（真技能的一击要打得动、打不死）。
func newParryFixtureLife(t *testing.T, maxLife string) *hurtFixture {
	t.Helper()
	h := newHurtFixture(t, maxLife)
	h.monster.spawn.Script = "BossNpc"
	h.monster.spawn.Template["SkillPackID"] = "Npc_born_mscz02,1,0;"
	prev := combatNow
	combatNow = func() time.Time { return *h.clock }
	t.Cleanup(func() { combatNow = prev })
	return h
}

// parryIndexOf 第一个含 part 的帧的下标；没有 -1。
func parryIndexOf(frames []string, part string) int {
	for i, text := range frames {
		if strings.Contains(text, part) {
			return i
		}
	}
	return -1
}

// parryLastIndexOf 最后一个恰为 want 的帧的下标；没有 -1。
func parryLastIndexOf(frames []string, want string) int {
	for i := len(frames) - 1; i >= 0; i-- {
		if frames[i] == want {
			return i
		}
	}
	return -1
}

func parryJoined(frames []string) string { return strings.Join(frames, " | ") }

// pumpUntil 每拍 step 泵时钟、帧攒进 frames，直到出现 part（返回 true）或泵满 limit。
func pumpUntil(h *hurtFixture, frames *[]string, step, limit time.Duration, part string) bool {
	for until := time.Duration(0); parryIndexOf(*frames, part) < 0 && until < limit; until += step {
		*frames = append(*frames, h.pump(step)...)
	}
	return parryIndexOf(*frames, part) >= 0
}

// parryPumpToRelease 一步 100 毫秒泵到松架（InParry=0），返回沿途的帧。
func parryPumpToRelease(h *hurtFixture) []string {
	var frames []string
	pumpUntil(h, &frames, 100*time.Millisecond, 5*time.Second, "npc:InParry=0")
	return frames
}

// staggerHit 打一击带受击反应的（命中计划的 stagger 位；夹具的 hit 不带），其余同 hit。
func (h *hurtFixture) staggerHit(t *testing.T, dmg int) []string {
	t.Helper()
	h.aux.mu.Lock()
	h.aux.props["TestDamage"] = script.Int(int64(dmg))
	h.aux.mu.Unlock()
	st := &h.pl.combat
	st.mu.Lock()
	st.curSkill, st.castSeq = h.def.ID, st.castSeq+1
	seq := st.castSeq
	st.mu.Unlock()
	h.s.resolveSkillHit(h.pl, h.def, h.cast, hitPlan{times: []time.Duration{0}, hurt: 1, stagger: []bool{true}}, 1, seq)
	return combatText(h.s, h.pl, h.monster, h.take())
}

// 官服 #6715–#6733：第一击 InParry=1 排在命中事件 m24 17 之前，m205 之后 HPRatio → BufferInfo1
// （BuffInParry 槽串）→ HitHPRatio；之后每一击 LastParryTime → ParryRatio → HPRatio → HitHPRatio
// （架值 97 / 95：20 点扣 3、4 点按最小 2 扣）；架值每 0.9 秒 +3；架着不发受击动作 m18；最后一击
// 3.45 秒后松架 InParry=0，松架后那一拍架值帧带 BufferInfo1=""；松架同一拍起手的是技能包技能
// （先摆预备动作，3 秒后才 m20），它打完之后照技能表出（default_normal_skill，立即 m20）。
func TestNpcParryRaisesOnHitAndHolds(t *testing.T) {
	h := newParryFixture(t)
	frames := h.staggerHit(t, 8)
	raise, event := parryIndexOf(frames, "npc:InParry=1"), parryIndexOf(frames, "m24(npc,i:17,i:8,")
	hurt := parryIndexOf(frames, "allprop(npc:HPRatio=92,BufferInfo1=11CE,E000100,1000,1,0,0,HitHPRatio=96)")
	if raise < 0 || event < 0 || hurt < 0 || raise > event || hurt < parryIndexOf(frames, "m205(me,s:zs_normal_00,npc)") {
		t.Fatalf("第一击应 InParry=1 → m24 17 → … m205 → HPRatio,BufferInfo1,HitHPRatio:\n%s", parryJoined(frames))
	}
	if strings.Contains(parryJoined(frames), "LastParryTime") || strings.Contains(parryJoined(frames), "m18(npc,") {
		t.Fatalf("举架那一击的掉血帧不带架值列，架着不发受击动作 m18:\n%s", parryJoined(frames))
	}

	// 第二击 20 点扣 round(20×0.14)=3；第三击 4 点按最小 2 扣（淤血线累加半点：4 → 14 → 16）。
	frames = h.staggerHit(t, 20)
	want := "allprop(npc:LastParryTime=T,ParryRatio=97,HPRatio=72,HitHPRatio=86)"
	if parryIndexOf(frames, want) < 0 || parryIndexOf(frames, "InParry") >= 0 || strings.Contains(parryJoined(frames), "m18(npc,") {
		t.Fatalf("第二击应 %s、不再发 InParry、不发 m18:\n%s", want, parryJoined(frames))
	}
	frames = h.hit(t, 4)
	if want := "allprop(npc:LastParryTime=T,ParryRatio=95,HPRatio=68,HitHPRatio=84)"; parryIndexOf(frames, want) < 0 {
		t.Fatalf("第三击应 %s:\n%s", want, parryJoined(frames))
	}

	// 架值回复：0.9 秒一拍（时刻写死，不跟着常量走）、每拍 +3、到 100 为止；架着的时候不发 InParry。
	if frames = h.pump(850 * time.Millisecond); len(frames) != 0 {
		t.Fatalf("0.85 秒不到回复节拍，不该有帧:\n%s", parryJoined(frames))
	}
	steps := []string{"allprop(npc:ParryRatio=98)", "allprop(npc:ParryRatio=100)"}
	for n, want := range steps {
		frames = h.pump(50 * time.Millisecond) // 第一拍 0.9 秒
		if n > 0 {
			frames = h.pump(900 * time.Millisecond) // 第二拍 1.8 秒
		}
		if len(frames) != 1 || frames[0] != want {
			t.Fatalf("第 %d 拍架值回复应只发 %s:\n%s", n+1, want, parryJoined(frames))
		}
	}
	frames = append(h.pump(900*time.Millisecond), h.pump(600*time.Millisecond)...) // 2.7 秒、3.3 秒
	if len(frames) != 0 {
		t.Fatalf("架值满了不再回，3.3 秒还没到松架:\n%s", parryJoined(frames))
	}
	// 起手间隔已过但还架着（3.3 秒）：决策不出招。
	h.s.npcThink(h.monster)
	if got := parryJoined(combatText(h.s, h.pl, h.monster, h.take())); got != "" {
		t.Fatalf("架着的时候决策不该有帧:\n%s", got)
	}

	// 最后一击后 3.45 秒松架（从 3.3 秒起 0.3 秒内要到）：InParry=0，同一拍起手技能包技能（先摆预备动作）；
	// 预备动作期间没有 m20。
	before := combatNow()
	release := parryPumpToRelease(h)
	if combatNow().Sub(before) > 400*time.Millisecond {
		t.Fatalf("松架应在末击后 3.45 秒，现在从 3.3 秒起过了 %v:\n%s", combatNow().Sub(before), parryJoined(release))
	}
	drop, cast := parryIndexOf(release, "npc:InParry=0"), parryIndexOf(release, "npc:CurSkillID=Npc_born_mscz02")
	if drop < 0 || cast < drop || parryIndexOf(release, "npc:State=zb_jh_0h_1") < cast || parryIndexOf(release, "m20(") >= 0 {
		t.Fatalf("松架应 InParry=0 后同一拍起手技能包技能（先摆预备动作，没有 m20）:\n%s", parryJoined(release))
	}
	frames = h.pump(900 * time.Millisecond) // 4.5 秒
	if len(frames) != 1 || frames[0] != "allprop(npc:BufferInfo1=)" {
		t.Fatalf("松架后第一拍架值帧应清 BuffInParry 槽:\n%s", parryJoined(frames))
	}

	// 预备动作 3 秒后 m20（动作＝流程包 HitAction fysj_06），命中记技能包技能（多段，每段一条 m205）；
	// 玩家停手快 8 秒这一手也要打得到（松架后的起手续了玩家这边的战斗活动）。
	var all []string
	if !pumpUntil(h, &all, 100*time.Millisecond, 6*time.Second, "m189(npc)") {
		t.Fatalf("技能包技能应打到人并收招:\n%s", parryJoined(all))
	}
	got := parryJoined(all)
	strike, hit := parryIndexOf(all, "m20(npc,s:fysj_06,me,i:0,f:0.000)"), parryIndexOf(all, "m205(npc,s:Npc_born_mscz02,me)")
	last := parryLastIndexOf(all, "m205(npc,s:Npc_born_mscz02,me)")
	if strike < 0 || hit < strike || !strings.Contains(got, "m24(me,i:17,i:10,i:0,i:0,s:Npc_born_mscz02,s:SkillNormal,s:,s:test_monster,i:0)") {
		t.Fatalf("技能包技能应 3 秒预备后 m20、命中记 Npc_born_mscz02:\n%s", got)
	}
	end := all[last+1:]
	for i, want := range []string{"npc:State=", "npc:CurSkillID=", "npc:CurSkillTarget=o:0/0", "m189(npc)"} {
		if i >= len(end) || end[i] != want {
			t.Fatalf("收招应依次 State → CurSkillID → CurSkillTarget → m189:\n%s", got)
		}
	}

	// 技能包技能只出这一手：之后照技能表——default_normal_skill、立即 m20、不摆预备动作。
	if !pumpUntil(h, &all, 100*time.Millisecond, 4*time.Second, "npc:CurSkillID=default_normal_skill") {
		t.Fatalf("技能包技能打完后该接着出 default_normal_skill:\n%s", parryJoined(all))
	}
	next := parryIndexOf(all, "npc:CurSkillID=default_normal_skill")
	tail := parryJoined(all[next:])
	if strings.Count(parryJoined(release)+got+tail, "npc:CurSkillID=Npc_born_mscz02") != 1 || !strings.HasPrefix(tail, "npc:CurSkillID=default_normal_skill | npc:CurSkillTarget=me | loc(npc,") ||
		parryIndexOf(all[next:], "m20(npc,s:atkhit") < 0 || parryIndexOf(all[next:], "npc:State=") >= 0 {
		t.Fatalf("松架后那一手之后不该再出技能包技能，普攻立即 m20:\n%s", tail)
	}
}

// 官服挑战包 143.494 / autoparry.go：受击者开了自动招架，举架簇排在 NPC 的 m20 之前——技能包技能
// 的 m20 排在预备动作之后，举架簇要跟着挪到那一拍。
func TestNpcParryPackCastRaisesAutoParryBeforeStrike(t *testing.T) {
	h := newParryFixture(t)
	h.hit(t, 8)
	frames := parryPumpToRelease(h)
	if parryIndexOf(frames, "npc:CurSkillID=Npc_born_mscz02") < 0 {
		t.Fatalf("前提：松架后起手技能包技能:\n%s", parryJoined(frames))
	}
	h.pl.roleState.ParryType = parryTypeAuto
	var all []string
	if !pumpUntil(h, &all, 100*time.Millisecond, 4*time.Second, "m20(npc,s:fysj_06,me,i:0,f:0.000)") {
		t.Fatalf("预备动作 3 秒后应发 m20:\n%s", parryJoined(all))
	}
	if raise := parryIndexOf(all, "me:InParry=1"); raise < 0 || raise > parryIndexOf(all, "m20(npc,s:fysj_06,me,i:0,f:0.000)") {
		t.Fatalf("开了自动招架的人应在 m20 之前被举架:\n%s", parryJoined(all))
	}
}

// 官服 #13414–#13416：出招中被带受控的技打断 → State="" → CurSkillID="" → m189；预备动作到点不再 m20、
// 排着的命中落空。
func TestNpcParryPackCastInterruptClearsState(t *testing.T) {
	h := newParryFixture(t)
	h.hit(t, 8)
	if frames := parryPumpToRelease(h); parryIndexOf(frames, "npc:InParry=0") < 0 {
		t.Fatalf("前提：松架:\n%s", parryJoined(frames))
	}
	sink := h.s.sinkFor(h.pl)
	h.s.interruptNpc(sink, h.monster, false, false)
	sink.flush()
	frames := combatText(h.s, h.pl, h.monster, h.take())
	state, skill, end := parryIndexOf(frames, "npc:State="), parryIndexOf(frames, "npc:CurSkillID="), parryIndexOf(frames, "m189(npc)")
	if state < 0 || skill < state || end < skill || parryIndexOf(frames, "m24(npc,i:56)") < 0 {
		t.Fatalf("打断应 State=\"\" → CurSkillID=\"\" → m189 → m24 56:\n%s", parryJoined(frames))
	}
	if frames = h.pump(4 * time.Second); parryIndexOf(frames, "m20(") >= 0 || parryIndexOf(frames, "m24(me,i:17,") >= 0 {
		t.Fatalf("被打断的技能包技能不该再 m20、命中落空:\n%s", parryJoined(frames))
	}
}

// 摆着预备动作时被打死也清 State；重生后架招状态从头来（死前扣掉的架值不带到下一世）。
func TestNpcParryPackCastDeathClearsStateAndRespawnResets(t *testing.T) {
	h := newParryFixture(t)
	h.hit(t, 8)
	h.hit(t, 20)
	parryPumpToRelease(h)
	frames := h.hit(t, 100)
	state, skill, dead := parryIndexOf(frames, "npc:State="), parryIndexOf(frames, "npc:CurSkillID="), parryIndexOf(frames, "m24(npc,i:29,")
	if state < 0 || skill < state || dead < skill {
		t.Fatalf("预备动作中致死应先 State=\"\" → CurSkillID=\"\" → m24 29:\n%s", parryJoined(frames))
	}

	// 另一场：三击扣到 94 后立刻打死（不给了 0.9 秒回复）再重生——举架那一击不扣，架值该是满的 100。
	h2 := newParryFixture(t)
	h2.hit(t, 8)
	h2.hit(t, 20)
	h2.hit(t, 20)
	h2.hit(t, 100)
	h2.s.npcRespawn(h2.monster, 0)
	h2.hit(t, 8)
	h2.monster.mu.Lock()
	ratio := h2.monster.parry.ratio
	h2.monster.mu.Unlock()
	if ratio != 100 {
		t.Fatalf("重生后架值应从 100 起，现在 %d", ratio)
	}
}

// 只有「BossNpc 且没配 AI 编辑包」的才架（迟谷配了 AI 编辑包 1327 全程不架；AttackNpc 不架；不还手的
// 不架）；出招中挨击不架（官服 #12368）。这些的掉血帧照旧 HPRatio, HitHPRatio，受击动作 m18 照发。
func TestNpcParryOnlyIdleDefaultAiBoss(t *testing.T) {
	cases := map[string]func(h *hurtFixture){
		"配了 AI 编辑包":          func(h *hurtFixture) { h.monster.spawn.Template["AIEditorPackID"] = "1327" },
		"AttackNpc":          func(h *hurtFixture) { h.monster.spawn.Script = "AttackNpc" },
		"不还手的（CantAttack=1）": func(h *hurtFixture) { h.monster.spawn.Template["CantAttack"] = "1" },
		"出招中": func(h *hurtFixture) {
			h.monster.mu.Lock()
			h.monster.cast = &npcCast{seq: h.monster.castSeq}
			h.monster.mu.Unlock()
		},
	}
	for name, setup := range cases {
		h := newParryFixture(t)
		setup(h)
		frames := h.staggerHit(t, 8)
		want := "allprop(npc:HPRatio=92,HitHPRatio=96)"
		if parryIndexOf(frames, want) < 0 || strings.Contains(parryJoined(frames), "InParry") {
			t.Errorf("%s：不架，掉血帧 %s:\n%s", name, want, parryJoined(frames))
		}
		if name != "出招中" && parryIndexOf(frames, "m18(npc,s:hurt_half,") < 0 {
			t.Errorf("%s：前提——不架的挨击要发受击动作 m18（不然「架着不发 m18」钉不住）:\n%s", name, parryJoined(frames))
		}
	}
	// 前提：不架的被打死也发受击动作 m18（不然「架着死不发 m18」钉不住）。
	h := newParryFixture(t)
	h.monster.spawn.Script = "AttackNpc"
	if frames := h.hit(t, 100); parryIndexOf(frames, "m18(npc,s:hurt_half,") < 0 {
		t.Fatalf("前提——不架的被打死要发受击动作 m18:\n%s", parryJoined(frames))
	}
}

// 技能包技能不进技能表：模板配了 SkillPackID，没松过架的照旧 default_normal_skill、立即 m20——
// 流程包带 PrepareTime 的普通技能也不摆预备动作（官服样本只有技能包技能摆；数据里 3,526 个技能的
// 流程包带 PrepareTime，没有样本说 NPC 出它们要摆）。
func TestNpcSkillsIgnoreTemplatePackAndNoPrepare(t *testing.T) {
	h := newParryFixture(t)
	h.monster.spawn.Template["AIEditorPackID"] = "1327" // 配了 AI 编辑包：不架，也就永远没有「松架后那一手」
	h.monster.skills = nil
	refs := h.s.npcSkills(h.monster)
	if len(refs) != 1 || refs[0].def.ID != "default_normal_skill" || refs[0].action != "atkhit1" {
		t.Fatalf("技能表应只有 default_normal_skill: %+v", refs)
	}
	h.s.npcWake(h.monster, persistKey(h.pl.Conn1, h.pl.Conn2))
	h.s.npcThink(h.monster)
	frames := combatText(h.s, h.pl, h.monster, h.take())
	if parryIndexOf(frames, "npc:CurSkillID=default_normal_skill") < 0 || parryIndexOf(frames, "m20(npc,s:atkhit1,me,i:0,f:0.000)") < 0 ||
		parryIndexOf(frames, "npc:State=") >= 0 {
		t.Fatalf("普攻应立即 m20、不摆预备动作:\n%s", parryJoined(frames))
	}

	slow, ok := npcSkillOf(h.s.combatLua(), "Boss_clone031_BMCE_01", 1)
	if !ok || slow.def.Flow.PrepareTimeMS <= 0 {
		t.Fatalf("前提：Boss_clone031_BMCE_01 的流程包要带 PrepareTime: %+v", slow.def.Flow)
	}
	h2 := newParryFixture(t)
	h2.monster.spawn.Template["AIEditorPackID"] = "1327"
	h2.monster.skills = []npcSkillRef{slow}
	h2.s.npcWake(h2.monster, persistKey(h2.pl.Conn1, h2.pl.Conn2))
	h2.s.npcThink(h2.monster)
	frames = combatText(h2.s, h2.pl, h2.monster, h2.take())
	if parryIndexOf(frames, "npc:CurSkillID=Boss_clone031_BMCE_01") < 0 || parryIndexOf(frames, "m20(npc,s:"+slow.action+",me,") < 0 ||
		parryIndexOf(frames, "npc:State=") >= 0 {
		t.Fatalf("流程包带 PrepareTime 的普通技能也应立即 m20:\n%s", parryJoined(frames))
	}
}

// 旧链（NINEYIN_NPC_TREE=off，真机对照用）同样架着不决策：起手间隔已过、还架着。
func TestNpcParryChainPathHoldsWhileParrying(t *testing.T) {
	t.Setenv("NINEYIN_NPC_TREE", "off")
	h := newParryFixture(t)
	h.hit(t, 8)
	h.pump(3100 * time.Millisecond)
	h.s.npcThink(h.monster)
	if got := parryJoined(combatText(h.s, h.pl, h.monster, h.take())); got != "" {
		t.Fatalf("旧链架着的时候决策不该有帧:\n%s", got)
	}
}

// 松架那一拍对手已经不在（脱战）：「松架后那一手」作废——再打起来第一手是普攻，不是技能包技能。
func TestNpcParryCounterDroppedOnCalm(t *testing.T) {
	h := newParryFixture(t)
	h.hit(t, 8)
	h.monster.mu.Lock()
	h.monster.target = 1 << 60 // 玩家总表里查不到的键
	h.monster.mu.Unlock()
	frames := parryPumpToRelease(h)
	if parryIndexOf(frames, "npc:InParry=0") < 0 || parryIndexOf(frames, "npc:LogicState=0") < 0 || parryIndexOf(frames, "CurSkillID") >= 0 {
		t.Fatalf("松架时对手不在：应 InParry=0 后直接脱战、不起手:\n%s", parryJoined(frames))
	}
	h.s.npcWake(h.monster, persistKey(h.pl.Conn1, h.pl.Conn2))
	h.s.npcThink(h.monster)
	frames = combatText(h.s, h.pl, h.monster, h.take())
	if parryIndexOf(frames, "npc:CurSkillID=default_normal_skill") < 0 || parryIndexOf(frames, "Npc_born_mscz02") >= 0 {
		t.Fatalf("脱战作废后第一手应是普攻:\n%s", parryJoined(frames))
	}
}

// 官服 #7256–#7266：架着被打死——InParry=0 排在 m24 29 之前；死亡帧 LastParryTime → ParryRatio →
// Dead=1 → LastObject=0 → BufferInfo1="" → HitHPRatio=0（没有 HPRatio）；架着死的不发受击动作 m18。
func TestNpcParryDeathWhileParrying(t *testing.T) {
	h := newParryFixture(t)
	h.hit(t, 8)
	h.hit(t, 4)
	frames := h.hit(t, 100)
	drop, dead := parryIndexOf(frames, "npc:InParry=0"), parryIndexOf(frames, "m24(npc,i:29,")
	want := "allprop(npc:LastParryTime=T,ParryRatio=98,Dead=1,LastObject=o:0/0,BufferInfo1=,HitHPRatio=0)"
	if drop < 0 || dead < drop || parryIndexOf(frames, want) < dead || strings.Contains(parryJoined(frames), "m18(npc,") {
		t.Fatalf("架着死应 InParry=0 → m24 29 → %s，不发 m18:\n%s", want, parryJoined(frames))
	}
	if frames := h.pump(10 * time.Second); strings.Contains(parryJoined(frames), "ParryRatio") {
		t.Fatalf("死了不再回架值:\n%s", parryJoined(frames))
	}
}

// 官服变身 boss #14121 / #14224–#14290：被带受控的技（skill_musejuben_4，m24 56）打中的三击都没有 InParry=1；
// 受控在身再挨击也不架（掉血帧照旧）。
func TestNpcParryNotOnControlHitNorWhileControlled(t *testing.T) {
	h := newParryFixtureLife(t, "900000")
	fullHitEffects(t) // 夹具建好之后再换完整目录（control_test.go 的次序；反过来受控行落不下去）
	frames := hitOne(t, h.combatFixture, "CS_jh_xfz02", 1, 1)
	if parryIndexOf(frames, "m169(i:0,s:buf_CS_jh_xfz02,npc,me") < 0 || strings.Contains(parryJoined(frames), "InParry") {
		t.Fatalf("带受控（击晕）的击不该让它举架:\n%s", parryJoined(frames))
	}
	frames = h.hit(t, 1)
	if strings.Contains(parryJoined(frames), "InParry") || parryIndexOf(frames, "m24(npc,i:17,") < 0 {
		t.Fatalf("受控在身再挨击不该举架（照旧挨打）:\n%s", parryJoined(frames))
	}
}
