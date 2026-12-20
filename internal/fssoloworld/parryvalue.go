package fssoloworld

// parryvalue.go 格挡值的闸门、持架流失与耗尽破架：
//
//   - 格挡值 ≤ 0 不能进入格挡（用户 2026-12-02 裁决）；
//   - 释放可移动的招式（NoLimit 技）期间不能进入格挡（用户 2026-12-14 裁决）；
//   - 被挡下的每一击另扣 parryValuePerHit（combatnpc.go / pvp.go，不变）；招架中不回复
//     格挡值（BuffInParry 的等级层包 12127：ParryUpSpeedAdd,-100,1；parryRegen 在招架中不出）；
//   - 持架流失＝BuffInParry_consume（Buff_New/Buffer.xml：EffectTimer=1000、OverlayCount=5；
//     手动长按与自动招架同一个机制——战斗 i 包 138.714–141.043 手动长按 5 秒后挂、队伍包
//     B 线 2942.924–2981.132 自动招架持架流失到 0）：举架后 parryConsumeDelay 内没挡下过
//     攻击就挂第一层，此后每秒流失上限的 parryDrainRatioPerSecond（小数累积）；每
//     parryConsumeStackEvery 再加一层（流失按层数翻），最多 parryConsumeMaxStacks 层；被挡下
//     的一击清层、从头起算；松架一并摘（parryClusterFrames）。不分战斗与否。
//   - 格挡值耗尽＝破架：挂 buf_CantParry、松架簇、ParryValue=0、末拍 m24 26（官服队伍包
//     2981.132）。
//
// 持架流失挂在 combatTick 的秒拍上（parryDrain）：到点后的下一拍才动作，最多晚 1 秒。

import (
	"fmt"
	"strconv"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

var (
	// parryDrainRatioPerSecond 持架流失每层每拍扣掉的格挡值，占格挡值上限的比例（官服每层
	// 每秒 198 / 上限约 19840；用户 2026-12-02 裁决「持续先按 1% 算」）。
	parryDrainRatioPerSecond = rule.Float("FightAttribute", "ParryDrainRatioPerSecond", "Value", 0.01, "持架流失每层每秒扣掉的招架值（上限的 1%）")
	parryConsumeDelay        = rule.Duration("FightAttribute", "ParryConsumeDelay", "MS", 5*time.Second, "持架多久没挡下攻击就开始流失招架值")
	parryConsumeStackEvery   = rule.Duration("FightAttribute", "ParryConsumeStackEvery", "MS", 5*time.Second, "持架流失每多久加一层")
	parryConsumeMaxStacks    = rule.Int("FightAttribute", "ParryConsumeMaxStacks", "Value", 5, "持架流失最多几层")
)

// 持架流失 buff（BuffInParry_consume）：槽串首列的静态号与 m169 末位的 Category（官服帧）。
const (
	parryConsumeBuffName = "BuffInParry_consume"
	parryConsumeStatic   = 0x1EA6
	parryConsumeCategory = 64
)

// parryConsume 持架流失 buff 的簿记（parryMu 护）。
type parryConsume struct {
	slot   int       // 占着的 BufferInfo 槽（0＝没挂）
	stacks int       // 层数（0＝没挂）
	since  time.Time // 起算时刻：举架那一刻，之后每挡下一击重置
	tickAt time.Time // 下一拍流失的名义时刻
}

// parryValue 当前格挡值（生存态没建＝满值）。
func (s *Server) parryValue(pl *Player) int32 {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.live.ready {
		return s.parryValueTotal(pl)
	}
	return int32(st.live.parry)
}

// canEnterParry 格挡值 > 0 且身上没有 CantParry（破架 debuff，combatreact.go
// npcHitSpecs）才能进入格挡。读容器快照而非 playerPanel：CantParry 在登录
// 帧里恒补 0（appearance 格挡族登录补位），CombatPanel「两边都有以帧为准」
// 会盖掉容器里 buff 的计数（设计书 §2.7）——与 parry.go 的格挡移速同口径。
// 官服只在挂 debuff 的同一簇里把玩家踢出格挡态（jn1 3241）；「之后不能再
// 举架」是本服按属性名的推断，长按重发的按压令牌靠这道闸挡回。
// 释放可移动的招式（NoLimit 技）的闸不在这——官服对那种按压不是零帧而是
// 另有应答簇（castingMovableSkill / sendManualParryAckDuringCast，parry.go）。
func (s *Server) canEnterParry(pl *Player) bool {
	return s.parryValue(pl) > 0 && currentPanelSnapshot(pl).Slot("CantParry") <= 0
}

// castingMovableSkill 正在释放可移动的招式（用户 2026-12-14 裁决：期间不能
// 进入格挡）。判定位＝combatState.canNoLimit——NoLimit=1 的招（施法中不锁
// 行动，如暗器普攻、太极剑舞）受理时置位、发 CurSkillCanNoLimit=1，收招簇
// 复位 CurSkillCanNoLimit=0 与 breakFlow 打断都经 takeCanNoLimit 取走，正是
// 「施放中」的权威窗口。不锁行动的招客户端不拦格挡键，闸在服务端；出招
// 本身先松架由 releaseParryOnCastLocked 管（skill.go），与本闸互补。
func (s *Server) castingMovableSkill(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.canNoLimit
}

// parryDrain 持架流失一拍（combatTick 每秒调）。举架后满 parryConsumeDelay 没挡下攻击的那一拍
// 挂第一层（槽串 → m169(0)），之后每拍按层数扣：ParryRatio → ParryValue → m24 26，到了加层
// 的时刻再 m169(2) → 槽串（官服队伍包 B 线 2950.081 挂层、2951.012 起每拍、2955.114 加层）。
// 这一拍把格挡值吃到 0 时不在这里出帧，把吃掉的那一点作为 final 交给调用方接破架收尾
// （parryExhausted）。未持架 / 格挡值已 0 → 零帧并清簿记。调用方不持锁。
func (s *Server) parryDrain(pl *Player) (frames [][]byte, final int) {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.live.ready {
		return nil, 0
	}
	now, maxParry := combatNow(), int(s.parryValueTotal(pl))
	pl.parryMu.Lock()
	parrying, c := pl.parrying, &pl.parryConsume
	if !parrying || st.live.parry <= 0 || c.since.IsZero() {
		*c, st.live.parryCredit = parryConsume{}, 0
		pl.parryMu.Unlock()
		return nil, 0
	}
	added := c.stacks == 0 && now.Sub(c.since) >= parryConsumeDelay
	if added {
		c.stacks, c.tickAt, c.slot = 1, now, allocBuffSlotLocked(st, pl, parryConsumeBuffName)
	}
	due, amount := !added && !now.Before(c.tickAt), 0
	if due {
		st.live.parryCredit += float64(c.stacks) * parryDrainRatioPerSecond * float64(maxParry)
		amount = min(int(st.live.parryCredit), st.live.parry)
		st.live.parryCredit -= float64(amount)
		st.live.parry -= amount
		c.tickAt = now
	}
	exhausted := due && st.live.parry == 0
	stacked := due && !exhausted && c.stacks < parryConsumeMaxStacks &&
		now.Sub(c.since) >= parryConsumeDelay+time.Duration(c.stacks)*parryConsumeStackEvery
	if stacked {
		c.stacks++
	}
	pl.parryMu.Unlock()
	if exhausted { // 耗尽：破架收尾由调用方接手（松架簇还要带着这本簿记摘 buff）
		st.live.parryCredit = 0
		return nil, amount
	}
	b := newFrameBuilder(pl)
	if added {
		if c.slot != 0 {
			b.add(playerPropertyFrame(pl, s.parryConsumeSlotProperty(pl, c.slot, 1)))
		}
		b.add(s.parryBuffFrame(pl, parryConsumeBuffName, buffFlagAdd, parryConsumeCategory))
	}
	if amount > 0 {
		b.add(playerPropertyFrame(pl, entergen.NamedProperty("ParryRatio", entergen.Int32Value(hpRatio(st.live.parry, maxParry)))))
		b.add(playerPropertyFrame(pl, entergen.NamedProperty("ParryValue", entergen.Int32Value(int32(st.live.parry)))))
		b.add(parryConsumeTickFrame(pl, amount, "Buffer"))
	}
	if stacked {
		b.add(s.parryBuffFrame(pl, parryConsumeBuffName, buffFlagStack, parryConsumeCategory))
		if c.slot != 0 {
			b.add(playerPropertyFrame(pl, s.parryConsumeSlotProperty(pl, c.slot, c.stacks)))
		}
	}
	return b.frames, 0
}

// parryConsumeSlotProperty 持架流失 buff 的 BufferInfoN 槽串："1EA6,对象,own,0,0,层数"
// （等级 0、无到期，末段是层数——官服队伍包 B 线 2942.924 / 2955.114）。
func (s *Server) parryConsumeSlotProperty(pl *Player, slot, stacks int) entergen.IndexedProperty {
	id := pl.wireIdent()
	return entergen.NamedProperty("BufferInfo"+strconv.Itoa(slot),
		entergen.StringValue(fmt.Sprintf("%X,%X,%X,0,0,%d", parryConsumeStatic, id.objectID, id.ownerID, stacks)))
}

// parryConsumeTickFrame 流失一拍的 m24 26：[本人, 26, 这次扣的值, 0, 0, "BuffInParry_consume",
// 类别, 本人名, 本人名]。常规拍类别是 "Buffer"；耗尽那一拍在松架簇之后发、类别空串
// （官服 2981.132）。只给本人（攻方线路上没有，队伍包 A 线 0 条）。
func parryConsumeTickFrame(pl *Player, amount int, kind string) ([]byte, error) {
	id := pl.wireIdent()
	return entergen.CustomMessageFrame(24, entergen.CustomObject(id.objectID, id.ownerID), entergen.CustomInt(26),
		entergen.CustomInt(int32(amount)), entergen.CustomInt(0), entergen.CustomInt(0),
		entergen.CustomString(parryConsumeBuffName), entergen.CustomString(kind),
		entergen.CustomWideString(pl.Name), entergen.CustomWideString(pl.Name))
}

// parryParried 被挡下的一击：持架流失从头起算——架上有流失 buff 就摘（m169(1) → 槽串清空，
// 排在招架耐力帧之后、m24 17 之前；官服队伍包 B 线 2944.593）。帧进 sink、只给受击者本人。
// 调用方不持 combatState.mu。
func (s *Server) parryParried(pl *Player, sink *frameSink) {
	now := combatNow()
	pl.parryMu.Lock()
	c := pl.parryConsume
	pl.parryConsume = parryConsume{since: now}
	pl.parryMu.Unlock()
	if c.stacks == 0 {
		return
	}
	st := &pl.combat
	st.mu.Lock()
	releaseBuffSlotLocked(st, c.slot, parryConsumeBuffName)
	st.mu.Unlock()
	b := newFrameBuilder(pl)
	b.add(s.parryBuffFrame(pl, parryConsumeBuffName, buffFlagRemove, parryConsumeCategory))
	if c.slot != 0 {
		b.add(playerPropertyFrame(pl, s.clearedBuffSlotProperty(pl, c.slot)))
	}
	for _, frame := range b.frames {
		sink.playerPrivate(pl, frame, nil)
	}
}

// releaseParryIfExhausted 格挡中格挡值已到 0 → 破架收尾（parryExhausted）。返回是否收了；
// 调用方不持 combatState.mu。
//
// 被挡下的一击打到 0（combatnpc.go / pvp.go，本击的帧之后）调，combatTick 每拍再兜一次底
// （持架流失吃到 0 的那一拍由调用方直接 parryExhausted、带上吃掉的那一点）。客户端的按键
// 还按着时会周期重发按压令牌：破架期间与格挡值回到 0 以上之前都被入口闸挡回。
func (s *Server) releaseParryIfExhausted(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	ready, parry := st.live.ready, st.live.parry
	st.mu.Unlock()
	if !ready || parry > 0 {
		return false
	}
	pl.parryMu.Lock()
	parrying := pl.parrying
	pl.parryMu.Unlock()
	if !parrying {
		return false
	}
	s.parryExhausted(pl, 0)
	return true
}

// parryExhausted 招架值耗尽的收尾（官服队伍包 B 线 2981.132）：挂 buf_CantParry（破架，之后
// 不能再举架——用户 2026-12-20 裁决耗尽是 parryExhaustedMS，虚招破架是 feintBreakMS）→ 松架簇（持架
// 流失 buff 一并摘）→ ParryRatio / ParryValue 归零 → 末拍 m24 26。
// rest＝这一拍吃掉的那一点（> 0 才发归零两帧与末拍）；0＝被挡下的一击打到 0 的情形，值已经
// 随那一击发过。
func (s *Server) parryExhausted(pl *Player, rest int) {
	sink := s.sinkFor(pl)
	s.grantBuff(sink, playerHandle(pl), "buf_CantParry", parryExhaustedMS, playerHandle(pl), s.combatLua().vm)
	sink.flush()
	s.releaseParryIfHeld(pl)
	if rest <= 0 {
		return
	}
	b := newFrameBuilder(pl)
	b.add(playerPropertyFrame(pl, entergen.NamedProperty("ParryRatio", entergen.Int32Value(0))))
	b.add(playerPropertyFrame(pl, entergen.NamedProperty("ParryValue", entergen.Int32Value(0))))
	b.add(parryConsumeTickFrame(pl, rest, ""))
	s.sendFrames(pl, b.frames)
	s.trace("parry exhausted client=%d rest=%d", pl.Conn1, rest)
}
