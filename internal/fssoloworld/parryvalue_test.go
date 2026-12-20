package fssoloworld

// parryvalue_test.go 格挡值的闸门、持架流失与耗尽破架（parryvalue.go）：格挡值 ≤ 0 不能进入
// 格挡；释放可移动的招式（NoLimit 技，用户 2026-12-14 裁决）不能举架（按压回执簇见 parry.go
// sendManualParryAckDuringCast）；持架流失＝BuffInParry_consume（举架 5 秒没挡下攻击起每秒扣上限的
// 1%、每 5 秒加一层封顶 5、被挡下的一击清层；官服队伍包 B 线 2942.924–2981.132、战斗 i 包
// 138.714–141.043），招架中不回复；耗尽破架收架，收架后回复照常。

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// setParryLive 生存态已建，给定逻辑态与格挡值（上限走新号回落 72）。
func setParryLive(pl *Player, logic, parry int) {
	st := &pl.combat
	st.mu.Lock()
	st.live.ready, st.live.logic, st.live.parry, st.live.parryCredit = true, logic, parry, 0
	st.mu.Unlock()
}

func setParrying(pl *Player, on bool) {
	pl.parryMu.Lock()
	pl.parrying = on
	pl.parryMu.Unlock()
}

// holdParry 举架（持架流失从 combatNow() 起算）。
func holdParry(pl *Player) {
	pl.parryMu.Lock()
	pl.parrying, pl.parryConsume = true, parryConsume{since: combatNow()}
	pl.parryMu.Unlock()
}

func isParrying(pl *Player) bool {
	pl.parryMu.Lock()
	defer pl.parryMu.Unlock()
	return pl.parrying
}

func parryValues(frames [][]byte) []int {
	var out []int
	for _, props := range sentProps(frames) {
		if v, ok := props["ParryValue"]; ok {
			out = append(out, int(v))
		}
	}
	return out
}

func TestParryGateWhileCastingMovableSkill(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	setParryLive(pl, logicFighting, 72)
	st := &pl.combat
	st.mu.Lock()
	st.canNoLimit = true // 正在施放可移动技（受理簇 CurSkillCanNoLimit=1）
	st.mu.Unlock()
	sendM54(s, pl, 2, 0) // 按下（二值方言）
	// 官服方言（挑战包 tjj07 457.615–457.704）：承认按键但不举架——ParryValue →
	// ParryRatio → ParryValue → InManualParry=1 四帧；不置 InParry、不挂 BuffInParry。
	if names := frameNames(*frames); strings.Join(names, ",") != "ParryValue,ParryRatio,ParryValue,InManualParry" {
		t.Fatalf("施放中按压应答帧序 %v", names)
	}
	if isParrying(pl) {
		t.Fatal("施放可移动技时按下不该举架")
	}
	// 长按重发（回执位已置）：零应答（官服对 458.564 起的重发同样零帧）。
	*frames = nil
	sendM54(s, pl, 2, 0)
	if len(*frames) != 0 {
		t.Fatalf("长按重发应零帧：帧 %d", len(*frames))
	}
	// 施放中松开：单帧 InManualParry=0（未举架，无松开簇）。
	sendM54(s, pl, 2, 1)
	if names := frameNames(*frames); strings.Join(names, ",") != "InManualParry" {
		t.Fatalf("施放中松开应单帧 InManualParry=0，得 %v", names)
	}
	// 再次按压：回执位已清，重新回四帧。
	*frames = nil
	sendM54(s, pl, 2, 0)
	if names := frameNames(*frames); len(names) != 4 || names[3] != "InManualParry" {
		t.Fatalf("回执位清后按压应重新回四帧，得 %v", names)
	}
	// 收招簇复位（takeCanNoLimit；breakFlow 打断同路）之后，长按重发的下一次按压照常举架（战斗簇 7 帧）。
	*frames = nil
	st.mu.Lock()
	st.takeCanNoLimit()
	st.mu.Unlock()
	sendM54(s, pl, 2, 0)
	if len(*frames) != 7 || !isParrying(pl) {
		t.Fatalf("收招后应能进入格挡：帧 %d（要 7）, parrying=%t", len(*frames), isParrying(pl))
	}
	// 格挡值耗尽＋施放中按压：照旧零帧（值闸方言不因施放改变）。
	sendM54(s, pl, 2, 1) // 先真路松架（七帧松开簇，清回执位）
	*frames = nil
	st.mu.Lock()
	st.canNoLimit, st.live.parry = true, 0
	st.mu.Unlock()
	sendM54(s, pl, 2, 0)
	if len(*frames) != 0 || isParrying(pl) {
		t.Fatalf("施放中且格挡值 0 应零帧：帧 %d, parrying=%t", len(*frames), isParrying(pl))
	}
}

// frameNames 逐属性单帧簇的帧名序列（每帧一个属性；sendParryProp 方言）。
func frameNames(frames [][]byte) []string {
	var out []string
	for _, props := range sentProps(frames) {
		for name := range props {
			out = append(out, name)
		}
	}
	return out
}

func TestParryGateOnEmptyValue(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	setParryLive(pl, logicFighting, 0)
	sendM54(s, pl, 2, 0) // 按下（二值方言）
	if len(*frames) != 0 || isParrying(pl) {
		t.Fatalf("格挡值 0 不该进入格挡：帧 %d, parrying=%t", len(*frames), isParrying(pl))
	}
	// 格挡值回到 0 以上：长按期间客户端重发的下一次按压照常受理（战斗簇 7 帧）。
	st := &pl.combat
	st.mu.Lock()
	st.live.parry = 1
	st.mu.Unlock()
	sendM54(s, pl, 2, 0)
	if len(*frames) != 7 || !isParrying(pl) {
		t.Fatalf("格挡值 1 应能进入格挡：帧 %d（要 7）, parrying=%t", len(*frames), isParrying(pl))
	}
	// 松开不受闸门影响（已在架中、值耗尽也要能松）。
	*frames = nil
	st.mu.Lock()
	st.live.parry = 0
	st.mu.Unlock()
	sendM54(s, pl, 2, 1)
	if isParrying(pl) || len(*frames) == 0 {
		t.Fatalf("松开应出松开簇并清格挡态：帧 %d, parrying=%t", len(*frames), isParrying(pl))
	}
}

func TestParryConsumeGraceThenDrain(t *testing.T) {
	s, pl, _ := newParryTestServer(t)
	clock := time.Unix(1_700_000_000, 0)
	prevNow := combatNow
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prevNow })
	me := pl.wireIdent().orFixed()
	text := func(frames [][]byte) []string {
		return framesText(func(obj, own uint32) string {
			if obj == me.objectID && own == me.ownerID {
				return "me"
			}
			return fmt.Sprintf("o:%d/%d", obj, own)
		}, frames)
	}
	setParryLive(pl, logicNormal, 72) // 不分战斗与否：常态持架照流失（战斗 i 包 138.714 是非战斗长按）
	holdParry(pl)
	tick := func() []string {
		clock = clock.Add(time.Second)
		frames, final := s.parryDrain(pl)
		if final != 0 {
			t.Fatalf("不该耗尽：final=%d", final)
		}
		if regen := s.parryRegen(pl); len(regen) != 0 {
			t.Fatalf("招架中不该回复格挡值: %v", regen)
		}
		return text(frames)
	}
	// 举架后 4 秒内不扣。
	for i := 1; i <= 4; i++ {
		if got := tick(); len(got) != 0 {
			t.Fatalf("第 %d 秒不该出帧：%v", i, got)
		}
	}
	// 第 5 秒：挂第一层——槽串 "1EA6,对象,own,0,0,1" → m169(0)；这一拍还不扣。
	slot1 := fmt.Sprintf("=1EA6,%X,%X,0,0,1", me.objectID, me.ownerID)
	got := tick()
	if len(got) != 2 || !strings.HasPrefix(got[0], "me:BufferInfo") || !strings.HasSuffix(got[0], slot1) ||
		got[1] != "m169(i:0,s:BuffInParry_consume,me,me,s:,s:,i:T64,i:64)" {
		t.Fatalf("挂第一层的帧 = %v", got)
	}
	// 之后每拍 72 × 1% = 0.72：小数攒满 1 点才扣（官服 198 / 199 交替同理）。
	for i, want := range [][]string{
		nil, // 6：0.72
		{"me:ParryRatio=98", "me:ParryValue=71", "m24(me,i:26,i:1,i:0,i:0,s:BuffInParry_consume,s:Buffer,w:,w:)"},
		{"me:ParryRatio=97", "me:ParryValue=70", "m24(me,i:26,i:1,i:0,i:0,s:BuffInParry_consume,s:Buffer,w:,w:)"},
		nil, // 9：0.88
	} {
		got := tick()
		if want == nil {
			if len(got) != 0 {
				t.Fatalf("第 %d 秒不该出帧：%v", i+6, got)
			}
			continue
		}
		if strings.Join(got, " | ") != strings.Join(want, " | ") {
			t.Fatalf("第 %d 秒的流失拍 =\n%s\nwant\n%s", i+6, strings.Join(got, " | "), strings.Join(want, " | "))
		}
	}
	// 第 10 秒：首层满 5 秒加层——这一拍仍按一层扣，扣完才 m169(2) → 槽串层数 2（官服 2955.114：
	// 扣 198 → 加层，下一拍 2956.062 扣 397）。
	got = tick()
	if len(got) != 5 || got[1] != "me:ParryValue=69" || !strings.HasPrefix(got[2], "m24(me,i:26,i:1,") ||
		!strings.HasPrefix(got[3], "m169(i:2,s:BuffInParry_consume") || !strings.HasSuffix(got[4], ",0,0,2") {
		t.Fatalf("加层的帧 = %v", got)
	}
	// 两层每拍 1.44：余 0.6 → 攒到 2.04，这一拍扣 2。
	got = tick()
	if len(got) != 3 || got[1] != "me:ParryValue=67" || !strings.HasPrefix(got[2], "m24(me,i:26,i:2,") {
		t.Fatalf("两层时应按层翻扣：%v", got)
	}
	// 被挡下的一击：清层、从头起算（m169(1) → 槽串清空，只给本人）。
	sink := s.sinkFor(pl)
	s.parryParried(pl, sink)
	sink.flush()
	pl.parryMu.Lock()
	c := pl.parryConsume
	pl.parryMu.Unlock()
	if c.stacks != 0 || c.slot != 0 || c.since != clock {
		t.Fatalf("被挡下后流失应清层重计：%+v", c)
	}
	for i := 1; i <= 4; i++ {
		if got := tick(); len(got) != 0 {
			t.Fatalf("重计后第 %d 秒不该出帧：%v", i, got)
		}
	}
	if got := tick(); len(got) != 2 {
		t.Fatalf("重计满 5 秒应重新挂第一层：%v", got)
	}
	// 松架：流失 buff 一并摘（m169(1) 在格挡 buff 的 m169(1) 之后、两个槽串清空在前）。
	s.setParrying(pl, false)
	// 脱架：不消耗，回复照常（+1/s）。
	if frames, final := s.parryDrain(pl); len(frames) != 0 || final != 0 {
		t.Fatalf("脱架后不该消耗：%v %d", frames, final)
	}
}

func TestParryExhaustedBreaksGuard(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	clock := time.Unix(1_700_000_000, 0)
	prevNow := combatNow
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prevNow })
	setParryLive(pl, logicFighting, 2)
	holdParry(pl)
	// 举架后 5 秒挂层，之后每秒 0.72：第 7 秒扣 1（剩 1）、第 8 秒吃掉最后 1 点 → final。
	var finals []int
	for i := 0; i < 10; i++ {
		clock = clock.Add(time.Second)
		*frames = nil
		drain, final := s.parryDrain(pl)
		s.sendFrames(pl, drain)
		if final > 0 {
			finals = append(finals, final)
			s.parryExhausted(pl, final)
			break
		}
	}
	if len(finals) != 1 || finals[0] != 1 || isParrying(pl) {
		t.Fatalf("流失应把格挡值 2 吃到 0 并收架：finals=%v parrying=%t", finals, isParrying(pl))
	}
	// 收尾帧序（官服队伍包 2981.132）：破架 buff 的 m169(0) → 松开簇（流失 buff 的 m169(1) 与槽串
	// 清空在格挡 buff 的之前）→ ParryRatio / ParryValue 归零 → 末拍 m24 26（类别空串）。
	if text := parryTestText(pl, *frames); len(text) != 12 || !strings.HasPrefix(text[0], "m169(i:0,s:buf_CantParry,") ||
		text[1] != "m169(i:1,s:BuffInParry,me,me,s:,s:,i:T64,i:0)" ||
		text[2] != "m169(i:1,s:BuffInParry_consume,me,me,s:,s:,i:T64,i:64)" {
		t.Fatalf("耗尽收尾 =\n%s", strings.Join(text, "\n"))
	}
	ops := opOf(*frames)
	if ops[3] != 0x10 || ops[10] != 0x10 || ops[11] != 0x1E {
		t.Fatalf("耗尽收尾应 m169×3 → 属性帧 → m24 26：ops=% x", ops)
	}
	got := frameNames(*frames)
	want := []string{"InParry", "MoveSpeed", "RunSpeedAdd", "ParryUpSpeedAdd", "InManualParry", "ParryRatio", "ParryValue"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("耗尽收尾的属性帧 = %v, want %v", got, want)
	}
	if s.releaseParryIfExhausted(pl) {
		t.Fatal("已收架不该再报")
	}
	// 松开后：不消耗，回复照常（0 → 1）。
	*frames = nil
	if drain, final := s.parryDrain(pl); len(drain) != 0 || final != 0 {
		t.Fatalf("松架后不该消耗：%v %d", drain, final)
	}
	if regen := s.parryRegen(pl); len(regen) == 0 || parryValues(regen)[0] != 1 {
		t.Fatalf("松架后格挡值应从 0 回复到 1: %v", parryValues(regen))
	}
	// 被挡下的一击把格挡值打到 0：每拍兜底收架，不再发归零两帧与末拍（值已随那一击发过）；破架 buff 照挂。
	setParryLive(pl, logicFighting, 0)
	holdParry(pl)
	*frames = nil
	if !s.releaseParryIfExhausted(pl) || isParrying(pl) || len(*frames) != 7 {
		t.Fatalf("格挡值 0 的架应被兜底收掉（破架 m169 ＋ 松开簇 6 帧）: frames=%d parrying=%t", len(*frames), isParrying(pl))
	}
	// 格挡值 > 0 不收；没在架中不动作。
	setParryLive(pl, logicFighting, 5)
	holdParry(pl)
	*frames = nil
	if s.releaseParryIfExhausted(pl) || len(*frames) != 0 || !isParrying(pl) {
		t.Fatalf("格挡值 5 不该收架: frames=%d parrying=%t", len(*frames), isParrying(pl))
	}
	setParrying(pl, false)
	if s.releaseParryIfExhausted(pl) {
		t.Fatal("没在架中不该报收架")
	}
}

// TestParryExhaustedThroughTick 耗尽破架走真正的每秒拍（combatTick 里那三行）：举架 → 第 5 秒挂层
// → 扣到 0 的那一拍由拍接破架收尾（挂 buf_CantParry、松架簇、归零、末拍 m24 26），之后脱架。
func TestParryExhaustedThroughTick(t *testing.T) {
	s, pl, frames, _ := newGmDebugFixture(t)
	s.markPanelSynced(pl) // 夹具没走登录链：面板的 buff 属性包要先登记，破架位 CantParry 才读得到
	clock := time.Unix(1_700_000_000, 0)
	prevNow := combatNow
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prevNow })
	st := &pl.combat
	st.mu.Lock()
	st.ensureVitals(pl) // 进场链做的一步（enter.go）：蓝已知，每秒拍才走到招架那一段
	st.mu.Unlock()
	setParryLive(pl, logicNormal, 2)
	holdParry(pl)
	var last []string
	for i := 0; i < 12 && isParrying(pl); i++ {
		clock = clock.Add(time.Second)
		*frames = nil
		s.combatTick()
		last = parryTestText(pl, *frames)
	}
	if isParrying(pl) {
		t.Fatalf("12 拍后还在架中；末拍帧：\n%s", strings.Join(last, "\n"))
	}
	if final := strings.Join(last, " | "); !strings.Contains(final, "m169(i:0,s:buf_CantParry,") ||
		!strings.Contains(final, "m169(i:1,s:BuffInParry_consume,") || !strings.Contains(final, "me:InParry=0") ||
		!strings.Contains(final, "me:ParryValue=0") || !strings.Contains(final, "m24(me,i:26,") {
		t.Fatalf("末拍应带破架、松开簇、归零与末拍 m24 26：\n%s", strings.Join(last, "\n"))
	}
	if slot := currentPanelSnapshot(pl).Slot("CantParry"); slot <= 0 || s.canEnterParry(pl) {
		t.Fatalf("破架期间不该能再举架：CantParry=%v parry=%d buffs=%+v", slot, s.parryValue(pl), s.buffsOf(playerHandle(pl)))
	}
}

// TestParryConsumeClearedByNpcHit 架上挂着流失层时被怪打且招架成功：经真实命中链清层——m24 8 →
// 招架耐力帧 → m169(1) → 槽串清空 → m24 17（调用时 npcResolveHit 没持受击者的战斗态锁）。
func TestParryConsumeClearedByNpcHit(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	t.Setenv("NINEYIN_NPC_AI", "on")
	setParryLive(f.pl, logicFighting, 72)
	holdParry(f.pl)
	f.advance(6 * time.Second)
	if added, final := f.s.parryDrain(f.pl); len(added) != 2 || final != 0 {
		t.Fatalf("第一层没挂上：%v", added)
	}
	f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
	f.pump(npcReactDelay)
	f.take()
	inOrder(t, "me", pumpSteps(f, time.Second), "m24(me,i:8,", "me:ParryValue=67",
		"m169(i:1,s:BuffInParry_consume,", "m24(me,i:17,")
	f.pl.parryMu.Lock()
	c := f.pl.parryConsume
	f.pl.parryMu.Unlock()
	if c.stacks != 0 || c.slot != 0 {
		t.Fatalf("被挡下后应清层：%+v", c)
	}
}
