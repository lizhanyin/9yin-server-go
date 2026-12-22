package fssoloworld

// npcparry_test.go 任务 boss 对玩家的架招（npcparry.go）与技能包回落（combatnpc.go npcSkills）。
// 基准是官服 完整引导-女 韩枫一场（382.102–400.661 秒，tmp/guide9/bosstrack.py / singles.py）。

import (
	"strings"
	"testing"
	"time"
)

// newParryFixture 韩枫那一类的 boss（BossNpc、没配 AI 编辑包、技能包 Npc_born_mscz02、战斗频率
// 3000），100 血；战斗时钟走夹具时钟。
func newParryFixture(t *testing.T) *hurtFixture {
	t.Helper()
	h := newHurtFixture(t, "100")
	h.monster.spawn.Script = "BossNpc"
	h.monster.spawn.Template["SkillPackID"] = "Npc_born_mscz02,1,0;"
	h.monster.spawn.Template["AIFightFreq"] = "3000"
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

func parryJoined(frames []string) string { return strings.Join(frames, " | ") }

// 官服 #6715–#6733：第一击 InParry=1 排在命中事件 m24 17 之前，m205 之后 HPRatio → BufferInfo1
// （BuffInParry 槽串）→ HitHPRatio；之后每一击 LastParryTime → ParryRatio → HPRatio → HitHPRatio
// （架值 97 / 95：20 点扣 3、4 点按最小 2 扣）；架值每 0.9 秒 +3；最后一击 3.45 秒后松架 InParry=0，松架后那一拍架值帧带
// BufferInfo1=""，松架同一拍起手——技能包的技能（CurSkillID），带预备动作的 3 秒后才 m20。
func TestNpcParryRaisesOnHitAndHolds(t *testing.T) {
	h := newParryFixture(t)
	frames := h.hit(t, 8)
	raise, event := parryIndexOf(frames, "npc:InParry=1"), parryIndexOf(frames, "m24(npc,i:17,i:8,")
	hurt := parryIndexOf(frames, "allprop(npc:HPRatio=92,BufferInfo1=11CE,E000100,1000,1,0,0,HitHPRatio=96)")
	if raise < 0 || event < 0 || hurt < 0 || raise > event || hurt < parryIndexOf(frames, "m205(me,s:zs_normal_00,npc)") {
		t.Fatalf("第一击应 InParry=1 → m24 17 → … m205 → HPRatio,BufferInfo1,HitHPRatio:\n%s", parryJoined(frames))
	}
	if strings.Contains(parryJoined(frames), "LastParryTime") {
		t.Fatalf("举架那一击的掉血帧不带架值列:\n%s", parryJoined(frames))
	}

	// 第二击 20 点扣 round(20×0.14)=3；第三击 4 点按最小 2 扣（淤血线累加半点：4 → 14 → 16）。
	frames = h.hit(t, 20)
	want := "allprop(npc:LastParryTime=T,ParryRatio=97,HPRatio=72,HitHPRatio=86)"
	if parryIndexOf(frames, want) < 0 || parryIndexOf(frames, "InParry") >= 0 {
		t.Fatalf("第二击应 %s、不再发 InParry:\n%s", want, parryJoined(frames))
	}
	frames = h.hit(t, 4)
	if want := "allprop(npc:LastParryTime=T,ParryRatio=95,HPRatio=68,HitHPRatio=84)"; parryIndexOf(frames, want) < 0 {
		t.Fatalf("第三击应 %s:\n%s", want, parryJoined(frames))
	}

	// 架值回复：0.9 秒一拍、每拍 +3、到 100 为止；架着的时候不发 InParry。
	if frames = h.pump(npcParryRegenStep - 50*time.Millisecond); len(frames) != 0 {
		t.Fatalf("0.85 秒不到回复节拍，不该有帧:\n%s", parryJoined(frames))
	}
	steps := []string{"allprop(npc:ParryRatio=98)", "allprop(npc:ParryRatio=100)"}
	for n, want := range steps {
		frames = h.pump(50 * time.Millisecond) // 第一拍 0.9 秒
		if n > 0 {
			frames = h.pump(npcParryRegenStep) // 第二拍 1.8 秒
		}
		if len(frames) != 1 || frames[0] != want {
			t.Fatalf("第 %d 拍架值回复应只发 %s:\n%s", n+1, want, parryJoined(frames))
		}
	}
	frames = append(h.pump(npcParryRegenStep), h.pump(600*time.Millisecond)...) // 2.7 秒、3.3 秒
	if len(frames) != 0 {
		t.Fatalf("架值满了不再回，3.3 秒还没到松架:\n%s", parryJoined(frames))
	}
	// 起手间隔（3 秒）已过但还架着（3.3 秒）：决策不出招。
	h.s.npcThink(h.monster)
	if got := parryJoined(combatText(h.s, h.pl, h.monster, h.take())); got != "" {
		t.Fatalf("架着的时候决策不该有帧:\n%s", got)
	}

	// 最后一击后 3.45 秒松架：InParry=0，同一拍起手（CurSkillID=技能包技能，先摆预备动作）；预备动作期间没有 m20。
	frames = h.pump(300 * time.Millisecond) // 3.6 秒
	drop, cast := parryIndexOf(frames, "npc:InParry=0"), parryIndexOf(frames, "npc:CurSkillID=Npc_born_mscz02")
	if drop < 0 || cast < drop || parryIndexOf(frames, "npc:State=zb_jh_0h_1") < cast || parryIndexOf(frames, "m20(") >= 0 {
		t.Fatalf("松架应 InParry=0 后同一拍起手技能包技能（先摆预备动作，没有 m20）:\n%s", parryJoined(frames))
	}
	frames = h.pump(900 * time.Millisecond) // 4.5 秒
	if len(frames) != 1 || frames[0] != "allprop(npc:BufferInfo1=)" {
		t.Fatalf("松架后第一拍架值帧应清 BuffInParry 槽:\n%s", parryJoined(frames))
	}
	// 预备动作 3 秒后 m20（动作＝流程包 HitAction fysj_06），命中记技能包技能（多段，每段一条 m205）。
	until, frames := time.Duration(0), []string(nil)
	for until < 6*time.Second && parryIndexOf(frames, "m205(npc,s:Npc_born_mscz02,me)") < 0 {
		frames = append(frames, h.pump(500*time.Millisecond)...)
		until += 500 * time.Millisecond
	}
	got := parryJoined(frames)
	if parryIndexOf(frames, "m20(npc,s:fysj_06,me,i:0,f:0.000)") < 0 || parryIndexOf(frames, "m20(npc,s:fysj_06,me,i:0,f:0.000)") > parryIndexOf(frames, "m205(npc,s:Npc_born_mscz02,me)") {
		t.Fatalf("技能包技能应 3 秒预备后 m20、命中记 Npc_born_mscz02:\n%s", got)
	}
	if parryIndexOf(frames, "m24(me,i:17,i:10,i:0,i:0,s:Npc_born_mscz02,s:SkillNormal,s:,s:test_monster,i:0)") < 0 {
		t.Fatalf("玩家挨的一击记 Npc_born_mscz02:\n%s", got)
	}
}

// 技能包技能的起手（官服迟谷 #4038–#4057、变身 boss #12129 → #12290）：CurSkillID=技能包技能 → CurSkillTarget → 0x1F，
// 带预备动作的先摆 State，3 秒后才 m20（动作＝流程包 HitAction），命中 m205 之后收招：State="" → CurSkillID="" →
// CurSkillTarget=None → m189。Npc_born_mscz01 的流程包带预备动作（b_buffloop1_1）；配了 AI 编辑包的不架招，
// 这里直接决策就起手。
func TestNpcPackSkillCastsAfterPrepare(t *testing.T) {
	h := newParryFixture(t)
	h.monster.spawn.Template["AIEditorPackID"] = "1327"
	h.monster.spawn.Template["SkillPackID"] = "Npc_born_mscz01,1,0;"
	h.monster.skills = nil
	h.s.npcWake(h.monster, persistKey(h.pl.Conn1, h.pl.Conn2))
	h.s.npcThink(h.monster)
	frames := combatText(h.s, h.pl, h.monster, h.take())
	got := parryJoined(frames)
	if parryIndexOf(frames, "npc:CurSkillID=Npc_born_mscz01") < 0 || parryIndexOf(frames, "npc:CurSkillTarget=me") < parryIndexOf(frames, "npc:CurSkillID=Npc_born_mscz01") ||
		parryIndexOf(frames, "npc:State=b_buffloop1_1") < parryIndexOf(frames, "npc:CurSkillTarget=me") || parryIndexOf(frames, "m20(") >= 0 {
		t.Fatalf("起手先发 CurSkillID → CurSkillTarget → 预备动作 State，预备动作期间不发 m20:\n%s", got)
	}
	if frames = h.pump(2900 * time.Millisecond); parryIndexOf(frames, "m20(") >= 0 {
		t.Fatalf("预备动作没到点不发 m20:\n%s", parryJoined(frames))
	}
	frames = h.pump(200 * time.Millisecond) // 3.1 秒
	if parryIndexOf(frames, "m20(npc,s:k_atk3_1,me,i:0,f:0.000)") < 0 {
		t.Fatalf("预备动作 3 秒后发 m20（动作＝流程包 HitAction）:\n%s", parryJoined(frames))
	}
	for until := time.Duration(0); until < 5*time.Second && parryIndexOf(frames, "m189(npc)") < 0; until += 100 * time.Millisecond {
		frames = append(frames, h.pump(100*time.Millisecond)...)
	}
	got = parryJoined(frames)
	hit := -1 // 多段命中的每一段都发 m205，收招排在最后一段之后
	for i := len(frames) - 1; i >= 0 && hit < 0; i-- {
		if frames[i] == "m205(npc,s:Npc_born_mscz01,me)" {
			hit = i
		}
	}
	if hit < 0 || hit == len(frames)-1 {
		t.Fatalf("技能包技能应打到人并收招:\n%s", got)
	}
	tail := frames[hit+1:]
	want := []string{"npc:State=", "npc:CurSkillID=", "npc:CurSkillTarget=o:0/0", "m189(npc)"}
	for i, w := range want {
		if i >= len(tail) || tail[i] != w {
			t.Fatalf("收招应依次 %v:\n%s", want, got)
		}
	}
}

// 官服 #7256–#7266：架着被打死——InParry=0 排在 m24 29 之前；死亡帧 LastParryTime → ParryRatio →
// Dead=1 → LastObject=0 → BufferInfo1="" → HitHPRatio=0（没有 HPRatio）。
func TestNpcParryDeathWhileParrying(t *testing.T) {
	h := newParryFixture(t)
	h.hit(t, 8)
	h.hit(t, 4)
	frames := h.hit(t, 100)
	drop, dead := parryIndexOf(frames, "npc:InParry=0"), parryIndexOf(frames, "m24(npc,i:29,")
	want := "allprop(npc:LastParryTime=T,ParryRatio=98,Dead=1,LastObject=o:0/0,BufferInfo1=,HitHPRatio=0)"
	if drop < 0 || dead < drop || parryIndexOf(frames, want) < dead {
		t.Fatalf("架着死应 InParry=0 → m24 29 → %s:\n%s", want, parryJoined(frames))
	}
	if frames := h.pump(10 * time.Second); strings.Contains(parryJoined(frames), "ParryRatio") {
		t.Fatalf("死了不再回架值:\n%s", parryJoined(frames))
	}
}

// 只有「BossNpc 且没配 AI 编辑包」的才架（迟谷配了 AI 编辑包 1327 全程不架；AttackNpc 不架）；
// 出招中挨击不架（官服 #12368）。这些的掉血帧照旧 HPRatio, HitHPRatio。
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
		frames := h.hit(t, 8)
		want := "allprop(npc:HPRatio=92,HitHPRatio=96)"
		if parryIndexOf(frames, want) < 0 || strings.Contains(parryJoined(frames), "InParry") {
			t.Errorf("%s：不架，掉血帧 %s:\n%s", name, want, parryJoined(frames))
		}
	}
}

// 旧链（NINEYIN_NPC_TREE=off，真机对照用）同样架着不决策：起手间隔已过（3.1 秒）、还架着。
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

// npcSkills：战斗行没配技能时先取模板技能包（官服迟谷 / 变身 boss 的命中帧记的就是它），没有才回落
// default_normal_skill。
func TestNpcSkillsFallsBackToTemplatePack(t *testing.T) {
	h := newParryFixture(t)
	h.monster.skills = nil
	refs := h.s.npcSkills(h.monster)
	if len(refs) != 1 || refs[0].def.ID != "Npc_born_mscz02" || refs[0].action == "" {
		t.Fatalf("技能表应只有技能包的 Npc_born_mscz02: %+v", refs)
	}
	h.monster.skills = nil
	h.monster.spawn.Template = map[string]string{}
	if refs = h.s.npcSkills(h.monster); len(refs) != 1 || refs[0].def.ID != "default_normal_skill" {
		t.Fatalf("没配技能包回落 default_normal_skill: %+v", refs)
	}
}

// 会架招的 boss 进战斗后第一次起手要等一个战斗频率（模板 AIFightFreq；官服两场都是进战斗约 3 秒
// 才轮到起手）；别的怪不动。
func TestNpcParryBossWaitsFightFreqBeforeFirstCast(t *testing.T) {
	h := newParryFixture(t)
	h.s.npcWake(h.monster, persistKey(h.pl.Conn1, h.pl.Conn2))
	if !h.monster.nextCast.Equal(combatNow().Add(3 * time.Second)) {
		t.Fatalf("第一次起手应在进战斗 3 秒后: %v", h.monster.nextCast)
	}
	first := h.monster.nextCast
	h.monster.spawn.Template["AIEditorPackID"] = "1327"
	h.s.npcWake(h.monster, persistKey(h.pl.Conn1, h.pl.Conn2))
	if !h.monster.nextCast.Equal(first) {
		t.Fatalf("配了 AI 编辑包的不改起手时刻: %v", h.monster.nextCast)
	}
}
