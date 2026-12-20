package fssoloworld

// autoparry_test.go 自动招架（autoparry.go）：C2S 218 招架类型（挑战包 141.885 → 141.925）、
// 敌人带目标的招起手时服务端举架（挑战包 143.494 NPC 起手、队伍包 B 线 2910.581 玩家锁定技）。

import (
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

func parryTestText(pl *Player, frames [][]byte) []string {
	me := pl.wireIdent()
	return framesText(func(obj, own uint32) string {
		if obj == me.objectID && own == me.ownerID {
			return "me"
		}
		return "obj"
	}, frames)
}

// TestAutoParryTypeSwitch C2S 218 [218, 2, 类型]：回单属性帧 ParryType、落档；子令不是 2、类型
// 不是 0 / 2 的静默拒。
func TestAutoParryTypeSwitch(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	pl.haveRoleState = true
	take := func() []string {
		out := parryTestText(pl, *frames)
		*frames = nil
		return out
	}
	s.handleParryType(pl, customMsg(218, customInt(2), customInt(2)))
	if got := take(); len(got) != 1 || got[0] != "me:ParryType=2" || pl.roleState.ParryType != 2 {
		t.Fatalf("开自动招架：%v type=%d", got, pl.roleState.ParryType)
	}
	s.handleParryType(pl, customMsg(218, customInt(2), customInt(0)))
	if got := take(); len(got) != 1 || got[0] != "me:ParryType=0" || pl.roleState.ParryType != 0 {
		t.Fatalf("改回手动：%v type=%d", got, pl.roleState.ParryType)
	}
	for _, msg := range []entergen.CustomInbound{customMsg(218, customInt(2), customInt(7)), customMsg(218, customInt(3), customInt(2)),
		customMsg(218), {Values: []entergen.CustomInboundValue{{Type: 2, Int32: 218}, {Type: 6, Text: "x"}, {Type: 6, Text: "2"}}}} {
		s.handleParryType(pl, msg)
		if len(*frames) != 0 || pl.roleState.ParryType != 0 {
			t.Fatalf("非法的 218 应静默拒：%v type=%d", parryTestText(pl, *frames), pl.roleState.ParryType)
		}
	}
}

// TestAutoParryRaiseIntoCast 受击者开了自动招架：举架簇插在敌人起手帧之间（官服挑战包 143.494：
// NPC.CurSkillTarget 之后、m20 之前），与手动按压同形、只是不带 InManualParry；已在架中不重举；
// 松架簇也不带 InManualParry。
func TestAutoParryRaiseIntoCast(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	clock := time.Unix(1_700_000_000, 0)
	prevNow := combatNow
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prevNow })
	setParryLive(pl, logicNormal, 72)
	dummy, _ := entergen.CustomMessageFrame(20, entergen.CustomInt(0))
	sink := s.sinkFor(pl)
	sink.pub(dummy, nil)
	sink.pub(dummy, nil)
	// 手动招架（缺省）不举。
	s.autoParryRaiseInto(pl, sink, 1)
	if len(sink.frames) != 2 || isParrying(pl) {
		t.Fatalf("手动招架不该举架：frames=%d parrying=%t", len(sink.frames), isParrying(pl))
	}
	pl.roleState.ParryType = parryTypeAuto
	s.autoParryRaiseInto(pl, sink, 1)
	sink.flush()
	want := []string{"m20(i:0)", "me:MoveSpeed=1.170", "me:RunSpeedAdd=-2.730", "me:InParry=1", "me:ParryUpSpeedAdd=-3"}
	got := parryTestText(pl, *frames)
	if len(got) != 8 || strings.Join(got[:5], " | ") != strings.Join(want, " | ") ||
		!strings.HasPrefix(got[5], "me:BufferInfo") || !strings.HasSuffix(got[5], "=11CE,1,1,1,0,0") ||
		got[6] != "m169(i:0,s:BuffInParry,me,me,s:,s:,i:T64,i:0)" || got[7] != "m20(i:0)" {
		t.Fatalf("自动举架簇 =\n%s", strings.Join(got, "\n"))
	}
	pl.parryMu.Lock()
	parrying, auto, ack, since := pl.parrying, pl.autoParry, pl.manualParryAck, pl.parryConsume.since
	pl.parryMu.Unlock()
	if !parrying || !auto || ack || since != clock {
		t.Fatalf("自动举架后的架位：parrying=%t auto=%t ack=%t since=%v", parrying, auto, ack, since)
	}
	// 已在架中：不重举。
	s.autoParryRaiseInto(pl, sink, 0)
	if len(sink.frames) != 0 {
		t.Fatalf("已在架中不该重举：%v", sink.frames)
	}
	// 松架簇不带 InManualParry（官服队伍包 2981.132）。
	*frames = nil
	s.setParrying(pl, false)
	got = parryTestText(pl, *frames)
	if len(got) != 6 || got[0] != "m169(i:1,s:BuffInParry,me,me,s:,s:,i:T64,i:0)" || got[1] != "me:BufferInfo3=" ||
		got[5] != "me:ParryUpSpeedAdd=0" || strings.Contains(strings.Join(got, " | "), "InManualParry") {
		t.Fatalf("自动举架的松开簇 =\n%s", strings.Join(got, "\n"))
	}
	// 直发的那条路（玩家出招 sendCastFrames）：该举就有举架簇，不该举零帧。
	raise := func() { s.sendFrames(pl, s.autoParryRaiseFrames(pl)) }
	// 格挡值 0 不举（与手动按压同闸）。
	setParryLive(pl, logicNormal, 0)
	*frames = nil
	raise()
	if len(*frames) != 0 || isParrying(pl) {
		t.Fatalf("格挡值 0 不该自动举架：frames=%d parrying=%t", len(*frames), isParrying(pl))
	}
	// 出招中 / 受控中 / 倒地不举。
	setParryLive(pl, logicNormal, 72)
	st := &pl.combat
	st.mu.Lock()
	st.curSkill = "zs_normal_00"
	st.mu.Unlock()
	raise()
	st.mu.Lock()
	st.curSkill, st.live.down = "", logicInjury
	st.mu.Unlock()
	raise()
	if len(*frames) != 0 || isParrying(pl) {
		t.Fatalf("出招中 / 倒地不该自动举架：frames=%d parrying=%t", len(*frames), isParrying(pl))
	}
	st.mu.Lock()
	st.live.down = 0
	st.mu.Unlock()
	// 走动中 / 骑乘中不举；站住、下马后照举。
	pl.move.noteMoveState(moveStateMove, false)
	pl.ride.mounted = true
	raise()
	if len(*frames) != 0 || isParrying(pl) {
		t.Fatalf("走动中 / 骑乘中不该自动举架：frames=%d parrying=%t", len(*frames), isParrying(pl))
	}
	pl.move.noteMoveState(moveStateStop, false)
	pl.ride.mounted = false
	raise()
	if !isParrying(pl) {
		t.Fatal("空闲时应能自动举架")
	}
}

// TestAutoParryOnPlayerCast 玩家出招指向开了自动招架的人（队伍包 B 线 2910.581：攻方
// CurSkillTarget → 我的举架簇 → m19）：受击者线上举架簇紧跟攻方的 CurSkillTarget、在出招广播
// 之前，不带 InManualParry；到拍这一击被招架。手动招架的人不举、照常挨打。
func TestAutoParryOnPlayerCast(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	if got := f.joined(f.b); strings.Contains(got, "b:InParry=1") {
		t.Fatalf("手动招架的人不该被举架：%s", got)
	}
	f.drain()
	f.pump(3 * time.Second)
	hp0, _, _ := f.hp(f.b)
	if hp0 == 1000 {
		t.Fatalf("手动招架的人应挨打：hp=%d", hp0)
	}
	f.b.roleState.ParryType = parryTypeAuto
	f.drain()
	a := f.cast(f.a, basicAttack, f.b)
	// 同一目标连出：CurSkillTarget 值没变不重发，举架簇排在出招广播（m337 / m20）之前。
	got := f.take(f.b)
	pvpHas(t, "b", got, "b:InParry=1", "s:BuffInParry")
	pvpBefore(t, "b", got, "b:InParry=1", "m337(a,")
	pvpBefore(t, "b", got, "b:InParry=1", "m20(a,")
	if strings.Contains(strings.Join(got, " | "), "InManualParry") {
		t.Fatalf("自动举架不该带 InManualParry：%s", strings.Join(got, " | "))
	}
	// 攻方线路上受击者的架势位（本人镜像）同样落在出招广播之前（官服 3021.000）。
	pvpHas(t, "a", a, "b:InParry=1")
	pvpBefore(t, "a", a, "b:InParry=1", "m337(a,")
	pvpBefore(t, "a", a, "b:InParry=1", "m20(a,")
	f.drain()
	f.pump(time.Second)
	got = f.take(f.b)
	pvpHas(t, "b", got, "b:ParryValue=67", "b:ParryValue=62", "m24(b,i:8,i:1,a,s:zs_normal_00")
	// 普攻一招两拍：两击都被招架，各掉穿透的 1 点、招架值各 −5。
	if hp, _, _ := f.hp(f.b); hp != hp0-2 {
		t.Fatalf("自动举架后这一招应被招架、两击各掉穿透的 1 点：hp=%d（举架前 %d）", hp, hp0)
	}
	// 范围技不触发（官服 3011.322–3020.170）：先收架、过了换套路闸再放；放出来了、打中了 b，b 不举。
	f.s.setParrying(f.b, false)
	f.drain()
	f.pump(8 * time.Second)
	pvpHas(t, "a", f.castArea(f.a), "m20(a,s:"+areaSkill)
	f.drain()
	f.pump(2 * time.Second)
	got = f.take(f.b)
	pvpHas(t, "b", got, "m24(b,")
	if strings.Contains(strings.Join(got, " | "), "b:InParry=1") {
		t.Fatalf("范围技不该触发自动举架：%s", strings.Join(got, " | "))
	}
}

// TestAutoParryMotion 自动举的架玩家一走动就收（位移入口 autoParryOnMotion；松开簇不带
// InManualParry），原地转向不收；手动按住的架不因走动收。
func TestAutoParryMotion(t *testing.T) {
	f := newPvpFixture(t)
	b := f.b
	setParryLive(b, logicNormal, 72)
	b.roleState.ParryType = parryTypeAuto
	f.s.sendFrames(b, f.s.autoParryRaiseFrames(b))
	if !isParrying(b) {
		t.Fatal("前提：站着应能自动举架")
	}
	f.s.handleMovementUpload(b, rushStopUpload(1, 103, 5, 200, 2.6)) // 原地转向（停步态）
	if !isParrying(b) {
		t.Fatal("原地转向不该收架")
	}
	f.drain()
	f.s.handleMovementUpload(b, rushWalkUpload(1, 103, 5, 200, 110, 200, 4, 1.57)) // 走动
	if isParrying(b) {
		t.Fatal("走动应收自动举的架")
	}
	if text := f.joined(b); !strings.Contains(text, "b:InParry=0") || strings.Contains(text, "InManualParry") {
		t.Fatalf("走动收架的松开簇：\n%s", text)
	}
	// 手动按住的架：走动不收。
	sendM54(f.s, b, 2, 0)
	f.s.handleMovementUpload(b, rushWalkUpload(1, 104, 5, 200, 110, 200, 4, 1.57))
	if !isParrying(b) {
		t.Fatal("走动不该收手动按住的架")
	}
}

// TestAutoParryCastRaiseAt 拆簇位置：有 CurSkillTarget（及其后的 m284）排在它们之后；没有就排在
// 第一个出招广播帧之前；都没有不拆。
func TestAutoParryCastRaiseAt(t *testing.T) {
	_, pl, _ := newParryTestServer(t)
	id := pl.wireIdent()
	prop, _ := entergen.ObjectPropertyFrame(id.objectID, id.ownerID, 0, []entergen.IndexedProperty{
		entergen.NamedProperty("CurSkillTarget", entergen.ObjectValue(id.objectID, id.ownerID))})
	m284, _ := entergen.CustomMessageFrame(284, entergen.CustomInt(0))
	m337, _ := entergen.CustomMessageFrame(337, entergen.CustomObject(id.objectID, id.ownerID))
	m20, _ := entergen.CustomMessageFrame(20, entergen.CustomObject(id.objectID, id.ownerID))
	other, _ := entergen.CustomMessageFrame(20, entergen.CustomObject(7, 8))
	if at := castRaiseAt(pl, [][]byte{m337, prop, m284, m20}); at != 3 {
		t.Fatalf("CurSkillTarget → m284 之后应为 3，得 %d", at)
	}
	if at := castRaiseAt(pl, [][]byte{m337, prop, m20}); at != 2 {
		t.Fatalf("CurSkillTarget 之后应为 2，得 %d", at)
	}
	if at := castRaiseAt(pl, [][]byte{other, m337, m20}); at != 1 {
		t.Fatalf("没有 CurSkillTarget 应排在 m337 之前，得 %d", at)
	}
	if at := castRaiseAt(pl, [][]byte{other}); at != -1 {
		t.Fatalf("没有可对齐的帧应不拆，得 %d", at)
	}
}

// TestAutoParryOnNpcCast 怪起手打了开了自动招架的人（挑战包 143.494：NPC.CurSkillTarget → 我的举架簇
// → m20）：决策一拍整拍持 f.mu，举架簇在解锁后插回起手帧之间；行为树与 NINEYIN_NPC_TREE=off 的
// if 链两条路径都接了。手动招架的人不举；开了之后下一手起手即举、到拍这一击被招架。
func TestAutoParryOnNpcCast(t *testing.T) {
	for _, tree := range []string{"on", "off"} {
		t.Run("决策树="+tree, func(t *testing.T) {
			f := newCombatFixture(t, 1, nil)
			t.Setenv("NINEYIN_NPC_AI", "on")
			t.Setenv("NINEYIN_NPC_TREE", tree)
			f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
			first := pumpSteps(f, npcReactDelay+time.Second)
			if joined := strings.Join(first, " | "); strings.Contains(joined, "InParry=1") || !strings.Contains(joined, "m20(npc,") {
				t.Fatalf("手动招架的人该挨怪的第一手、不该被举架：%s", joined)
			}
			f.pl.roleState.ParryType = parryTypeAuto
			got := pumpSteps(f, npcAttackPeriod+time.Second)
			inOrder(t, "me", got, "npc:CurSkillTarget=me", "me:InParry=1", "s:BuffInParry", "m20(npc,", "me:ParryValue=67")
		})
	}
}
