package fssoloworld

// combatant_test.go 战斗体读面（combatant.go，v1.8）：背击的角度与边界、玩家与 NPC 的姿态、受控
// 种类、层数。

import (
	"math"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// b 站 (101,5,200)，a 在它的 -X 方向 1 米：b 的朝向决定 a 在不在它背后。
func TestCombatantBehind(t *testing.T) {
	a := &combatant{pos: [4]float64{100, 5, 200, 0}}
	cases := []struct {
		face   float64
		behind bool
		why    string
	}{
		{0, false, "正侧 90° 不算背后"},
		{math.Pi / 2, true, "背对（夹角 180°）"},
		{-math.Pi / 2, false, "面对"},
		{math.Pi - 0.01, true, "绕过 ±180° 的那一侧"},
		{-math.Pi + 0.01, false, "面对那一侧绕过 ±180°"},
		{math.Pi + 0.3, false, "背对再转回来一点（夹角 74°）"},
		{-2*math.Pi - 0.3, false, "转过了一圈：正对偏 17°（夹角要从 +180° 那一侧绕回来）"},
		{2*math.Pi + 0.5, true, "多转了一整圈：同 0.5 弧度"},
		{0.01, true, "过了 90° 一点就算"},
		{-0.01, false, "差一点不到 90° 不算"},
	}
	for _, c := range cases {
		b := &combatant{pos: [4]float64{101, 5, 200, c.face}}
		if got := b.behind(a); got != c.behind {
			t.Errorf("朝向 %.3f：%s，应 %t，实得 %t", c.face, c.why, c.behind, got)
		}
	}
	// 对称：a 朝 +Z、b 在它 +X 的正侧，也不算；贴着重叠的不算；拿不到的一方不算。
	if (&combatant{pos: [4]float64{100, 5, 200, 0}}).behind(&combatant{pos: [4]float64{101, 5, 200, 0}}) {
		t.Fatal("正侧 90° 不算背后")
	}
	overlap := &combatant{pos: [4]float64{101, 5, 200, 0}}
	if overlap.behind(&combatant{pos: [4]float64{101, 5, 200, 0}}) {
		t.Fatal("贴着重叠的不算背后")
	}
	overlap.pos[3] = math.Pi // 朝向再怎么背对，两人叠在同一个点上：不算
	if overlap.behind(&combatant{pos: [4]float64{101, 5, 200, 0}}) {
		t.Fatal("贴着重叠的、朝向正背面也不算背后")
	}
	if overlap.behind(nil) || (*combatant)(nil).behind(a) {
		t.Fatal("拿不到的一方不算背后")
	}

	f := newPvpFixture(t)
	s := f.s
	got := s.combatantOf(playerHandle(f.a))
	if got == nil || !got.player || got.pos != [4]float64{100, 5, 200, math.Pi / 2} || got.hp != 1000 || got.maxHP != 1000 {
		t.Fatalf("玩家的读面：%+v", got)
	}
	// 夹具里 a 在 b 的 -X 侧、b 朝 +Z：正侧，不算背后。
	if s.combatantOf(playerHandle(f.b)).behind(s.combatantOf(playerHandle(f.a))) {
		t.Fatal("夹具站位：a 在 b 的正侧，不算背后")
	}
	f.b.roleState.Position[3] = math.Pi / 2
	if !s.combatantOf(playerHandle(f.b)).behind(s.combatantOf(playerHandle(f.a))) {
		t.Fatal("b 转身背对 a 之后应算背后")
	}
	if s.combatantOf(script.Handle{}) != nil || s.combatantOf(script.Handle{Kind: script.KindNPC, ID: 1 << 40}) != nil {
		t.Fatal("不在的句柄应是 nil")
	}
	// 玩家的空中态取位移镜像。
	f.a.move.noteMoveState(moveStateTakeoff, false)
	if got = s.combatantOf(playerHandle(f.a)); !got.air {
		t.Fatal("起跳后读面应是空中")
	}
}

// NPC 没有位移镜像：击飞受控在身算空中、击倒在身算倒地、禁招架的受控在身算无法招架。
func TestCombatantNpcPosture(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	h := npcHandle(f.monster)
	put := func(kind string, block hiteffect.Block) *combatant {
		f.monster.mu.Lock()
		f.monster.buffs = []combatBuff{{id: "buf_probe", level: 1, ctrl: &controlTag{kind: kind, block: block}}}
		f.monster.mu.Unlock()
		return f.s.combatantOf(h)
	}
	if c := put("launch", hiteffect.BlockMove); c == nil || c.player || !c.air || c.down || c.cantParry || !c.has(ctrlKindLaunch) {
		t.Fatalf("击飞在身：应空中、不倒地、能招架：%+v", c)
	}
	if c := put("knockdown", hiteffect.BlockMove); !c.down || c.cantParry || c.air || !c.has(ctrlKindKnockdown) {
		t.Fatalf("击倒在身：应倒地、不空中、没禁招架：%+v", c)
	}
	if c := put("noparry", hiteffect.BlockParry); !c.cantParry || c.down {
		t.Fatalf("禁招架的受控在身：无法招架：%+v", c)
	}
	if c := put("stun", hiteffect.BlockSkill); c.air || c.down || c.cantParry || !c.has("stun") || c.has("launch") {
		t.Fatalf("击晕在身：只记种类：%+v", c)
	}
	f.monster.mu.Lock()
	f.monster.buffs = []combatBuff{{id: "buf_plain", level: 1}}
	f.monster.mu.Unlock()
	if c := f.s.combatantOf(h); c.air || c.down || len(c.kinds) != 0 {
		t.Fatalf("没挂载体的普通 buff 不算受控：%+v", c)
	}
}
