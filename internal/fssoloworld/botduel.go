package fssoloworld

// botduel.go AI 玩家的切磋（右键菜单「切磋」：C2S 100 [100, 15, 宽串 名字]，客户端
// define\request_type.lua REQUESTTYPE_CHALLENGE）。真人之间的切磋（m29 弹窗 → m101 应答
// → 开打）没有官服样本、没做；这里只有一段：对机器人发起 → 机器人无条件应战。
//
//	应战   只认同场景的发起（隔图回 8581）。发起人收 8580「向[机器人]发出了切磋请求」→ 8585
//	       「切磋开始」；双方带 IsChallenge=1＋ChallengeName＝对手名（本人 0x10、看得到的人
//	       0x2D——客户端的攻击门按它们认对手，是推定），服务端攻击门对这一对放行、不分攻击
//	       模式（pvp.go pvpAttackTipsLocked）。
//	收场   机器人每拍看一眼（botTick）：一方倒地（重伤 / 休克）→ 另一方胜（8587）；到了时限
//	       → 平局（8588）；对手下线 / 换了场景、机器人下场 → 不出提示。两边属性清零、攻击门关上。
//
// 没做：倒计时（8584）、出圈判负（8586）、机器人还手（对打 M2）。帧序没有官服样本，待真机。

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// clientCustomRequest CLIENT_CUSTOMMSG_REQUEST（通用交互请求）；requestChallenge 是它的
// 请求类型「切磋」。
const (
	clientCustomRequest int32 = 100
	requestChallenge    int32 = 15
)

// 切磋文案（systeminfo.idres）。
const (
	duelTipSent  = "8580" // 向[{@0:name}]发出了切磋请求，等待回应……
	duelTipStart = "8585" // 切磋开始
	duelTipGone  = "8581" // 未找到[{@0:name}]，切磋请求发送失败
	duelTipBusy  = "8591" // {@0:name}处于不可切磋状态
	duelTipWin   = "8587" // [{@0:name}]在与[{@1:name}]的切磋中赢得了胜利
	duelTipDraw  = "8588" // [{@0:name}]与[{@1:name}]的切磋平分秋色
)

// botDuelWindow 一场切磋的时限。
var botDuelWindow = rule.Duration("Bot", "DuelWindow", "MS", 5*time.Minute, "一场切磋的时限（推断）")

// handleChallenge C2S 100 [15, 宽串 名字]：对机器人发起切磋，机器人无条件应战。别的请求
// 类型、目标是真人的切磋都没接（照旧只留痕）。
func (s *Server) handleChallenge(pl *Player, v []entergen.CustomInboundValue) {
	if len(v) < 3 || v[1].Int32 != requestChallenge {
		kind := int32(-1)
		if len(v) > 1 {
			kind = v[1].Int32
		}
		s.trace("custom request unhandled type=%d client=%d", kind, pl.Conn1)
		return
	}
	target := s.players.FindByName(v[2].Text)
	if target == nil || target.State != PlOnline || !target.haveRoleState {
		s.treasureNotice(pl, duelTipGone, entergen.CustomWideString(v[2].Text))
		return
	}
	if target.bot == nil {
		s.trace("challenge %s → %s 未接：真人之间的切磋没做 client=%d", pl.Name, target.Name, pl.Conn1)
		return
	}
	if playerScene(pl) != playerScene(target) { // 只认同场景：隔图发起会让机器人白占一场
		s.treasureNotice(pl, duelTipGone, entergen.CustomWideString(target.Name))
		return
	}
	b := target.bot
	if b.duel != nil || playerDownState(target) != 0 { // 已在切磋（含过了时限、还没等机器人那一拍收的）
		if b.duel != pl {
			s.treasureNotice(pl, duelTipBusy, entergen.CustomWideString(target.Name))
		}
		return
	}
	b.duel, b.duelEnd = pl, combatNow().Add(botDuelWindow)
	s.pushChallengeProps(pl, target.Name)
	s.pushChallengeProps(target, pl.Name)
	s.treasureNotice(pl, duelTipSent, entergen.CustomWideString(target.Name))
	s.treasureNotice(pl, duelTipStart)
	s.trace("challenge: %s → %s 机器人应战 client=%d", pl.Name, target.Name, pl.Conn1)
}

// duelling a 与 b 正在切磋（机器人应战过、还在时限内；双向）。事件循环上调用。
func duelling(a, b *Player, now time.Time) bool {
	return (a.bot != nil && a.bot.duel == b && now.Before(a.bot.duelEnd)) ||
		(b.bot != nil && b.bot.duel == a && now.Before(b.bot.duelEnd))
}

// botDuelSettle 机器人每拍看切磋要不要收（botTick）；还没到收的时候什么都不做。
func (s *Server) botDuelSettle(bot *Player) {
	foe := bot.bot.duel
	foeDown, botDown := playerDownState(foe) != 0, playerDownState(bot) != 0
	if foe.State == PlOnline && !foe.retired.Load() && playerScene(foe) == playerScene(bot) &&
		!foeDown && !botDown && combatNow().Before(bot.bot.duelEnd) {
		return
	}
	winner, loser, key := bot.Name, foe.Name, "" // 8587 胜者在前；空文案＝不出提示
	switch {
	case foeDown:
		key = duelTipWin
	case botDown:
		winner, loser, key = foe.Name, bot.Name, duelTipWin
	case combatNow().Before(bot.bot.duelEnd): // 对手下线 / 换了场景：时限没到，不出提示
	default:
		key = duelTipDraw
	}
	s.botDuelEnd(bot)
	if key != "" {
		s.treasureNotice(foe, key, entergen.CustomWideString(winner), entergen.CustomWideString(loser))
	}
}

// botDuelEnd 收场：清两边的切磋态（机器人下场也走这里，不出提示）。
func (s *Server) botDuelEnd(bot *Player) {
	foe := bot.bot.duel
	bot.bot.duel = nil
	s.pushChallengeProps(bot, "")
	s.pushChallengeProps(foe, "")
}

// pushChallengeProps 切磋态下发：IsChallenge＋ChallengeName（对手名；空＝清零），每条一帧。
// 本人 0x10（机器人的没有连接、出口丢弃）、看得到的人 0x2D。
func (s *Server) pushChallengeProps(pl *Player, foe string) {
	on := int32(0)
	if foe != "" {
		on = 1
	}
	for _, prop := range []entergen.IndexedProperty{
		entergen.NamedProperty("IsChallenge", entergen.Int32Value(on)),
		entergen.NamedProperty("ChallengeName", entergen.WideValue(foe)),
	} {
		if frame, err := playerPropertyFrame(pl, prop); err == nil {
			s.sendToClient(pl, frame)
		} else {
			s.trace("challenge: %s 属性帧编码失败 client=%d: %v", pl.Name, pl.Conn1, err)
		}
		s.pushPlayerPropsToPeers(pl, prop)
	}
}
