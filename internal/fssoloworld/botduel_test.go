package fssoloworld

// botduel_test.go AI 玩家应请求（botduel.go 切磋、team.go teamInvite 组队）：机器人无条件
// 应战 / 入队——文案、切磋属性、攻击门、收场；成队簇与真人答应同形、改跟邀请人、下场即离队。

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// subjectProps 帧序里主体是 (obj, own) 的属性帧并成表：opcode＝0x10 取自己帧（对象号在 2）、
// 0x2D 取第一个对象（对象号在 3）。
func subjectProps(t *testing.T, frames [][]byte, opcode byte, obj, own uint32) map[string]string {
	t.Helper()
	objAt, countAt, bodyAt := 2, 10, 12
	if opcode == 0x2D {
		objAt, countAt, bodyAt = 3, 11, 13
	}
	props := map[string]string{}
	for _, f := range frames {
		if frameWith([][]byte{f}, opcode, obj, own, objAt) {
			maps.Copy(props, decodePropBlock(t, f, countAt, bodyAt))
		}
	}
	return props
}

// 邀请机器人：没有弹窗、邀请人也没有 7314 / 7911，当场成队——两边各收它那一份成队簇
// （建队人 7307、机器人 7308），队里两行；在队里跟着队长，队长换了跟着换，队散了回去跟生成者；
// 已是队员再邀 7302。队长和「队里还有人没有」都按真人算：转让给机器人不给；队长退队移交给真人
// 不交给机器人；最后一个真人退队、队里只剩机器人，队就散了。机器人下场＝离队，剩下邀请人一人。
func TestTeamInviteBotJoins(t *testing.T) {
	bf := newBotFixture(t, botFollow, 40)
	pl, bot := bf.pl, bf.bot
	brain := &botBrain{s: bf.s, bot: bot, b: bot.bot}
	fb := teamSink(t, bot)
	bf.take()
	teamSend(t, bf.s, pl, 445, entergen.CustomWideString(bot.Name))
	teamFormed(t, bf.take(), "邀请人", "7307", false, []int32{2, 1}, pl.Name, bot.Name)
	teamFormed(t, teamTake(fb), "机器人", "7308", true, []int32{2, 1}, pl.Name, bot.Name)
	team := pl.team
	if team == nil || team.captain != pl || bot.team != team || len(team.members) != 2 || brain.botLeader() != pl {
		t.Fatalf("机器人应当场入队、跟着队长: 队 %+v 队长 %v", team, brain.botLeader())
	}
	teamSend(t, bf.s, pl, 445, entergen.CustomWideString(bot.Name))
	if tips := teamTips(bf.take()); strings.Join(tips, ",") != "7302" {
		t.Fatalf("已是队员再邀应 7302: %v", tips)
	}
	fa := teamSink(t, pl)
	c, fc := teamPlayer(t, bf.s, 62, "路人乙", 321, 713)
	c.npcScene = playerScene(bot)
	teamRecruit(t, bf.s, pl, c, fa, fc)
	teamSend(t, bf.s, pl, 313, entergen.CustomWideString(bot.Name))
	if team.captain != pl {
		t.Fatalf("队长不该转给机器人: %s", team.captain.Name)
	}
	teamSend(t, bf.s, pl, 312)
	if team.captain != c || len(team.members) != 2 || team.members[0] != bot || team.members[1] != c ||
		brain.botLeader() != c {
		t.Fatalf("队长退队应移交给真人、机器人跟着新队长: 队长 %s 成员 %d", team.captain.Name, len(team.members))
	}
	teamSend(t, bf.s, c, 312)
	if c.team != nil || bot.team != nil || brain.botLeader() != pl {
		t.Fatalf("真人走光、只剩机器人时队应散掉、机器人回去跟生成者: %v %v %v", c.team, bot.team, brain.botLeader())
	}
	teamTake(fa)
	teamSend(t, bf.s, pl, 445, entergen.CustomWideString(bot.Name))
	teamFormed(t, teamTake(fa), "再邀请的邀请人", "7307", false, []int32{2, 1}, pl.Name, bot.Name)
	if team = pl.team; team == nil {
		t.Fatal("再邀请应重新成队")
	}
	bf.s.botRetire(bot)
	if sent := teamTake(fa); len(team.members) != 1 || team.members[0] != pl || bot.team != nil ||
		!teamTipHas(sent, "7310", bot.Name) {
		t.Fatalf("机器人下场应离队、邀请人收 7310: 队 %+v 提示 %v", team, teamTips(sent))
	}
}

// 切磋：和平模式下攻击门拦着；发起后机器人应战——发起人收 8580（带机器人名）→ 8585，本人
// IsChallenge=1 / ChallengeName＝机器人名，关于机器人的 0x2D 带对手名；攻击门双向放行；同一人
// 再发起零帧、同场景的别人发起 8591；找不到的人、隔着图发起 8581；目标是真人零帧。时限没到
// 不收；到了 → 8588 平局、两边清零、门关上。机器人倒地 → 对手胜 8587。对手换了场景 / 下了线
// → 不出提示直接收。机器人下场 → 不出提示、对手清零。
func TestBotChallenge(t *testing.T) {
	bf := newBotFixture(t, botFollow, 40)
	pl, bot, s := bf.pl, bf.bot, bf.s
	prev := botDuelWindow
	botDuelWindow = 2 * time.Second
	t.Cleanup(func() { botDuelWindow = prev })
	bf.take()
	if tips := s.pvpAttackTips(pl, bot); len(tips) == 0 {
		t.Fatal("和平模式下没切磋时应过不了攻击门")
	}
	challenge := func(from *Player) {
		teamSend(t, s, from, 100, entergen.CustomInt(15), entergen.CustomWideString(bot.Name))
	}
	challenge(pl)
	pid, bid := pl.wireIdent(), bot.wireIdent()
	sent := bf.take()
	if tips := teamTips(sent); strings.Join(tips, ",") != "8580,8585" || !teamTipHas(sent, "8580", bot.Name) {
		t.Fatalf("发起人应收 8580（带机器人名）→ 8585: %v", tips)
	}
	if props := subjectProps(t, sent, 0x10, pid.objectID, pid.ownerID); props["IsChallenge"] != "1" || props["ChallengeName"] != bot.Name {
		t.Errorf("本人应收 IsChallenge=1 / ChallengeName=机器人名: %v", props)
	}
	if props := subjectProps(t, sent, 0x2D, bid.objectID, bid.ownerID); props["IsChallenge"] != "1" || props["ChallengeName"] != pl.Name {
		t.Errorf("关于机器人的 0x2D 应带 IsChallenge=1 / ChallengeName=发起人名: %v", props)
	}
	if len(s.pvpAttackTips(pl, bot)) != 0 || len(s.pvpAttackTips(bot, pl)) != 0 {
		t.Error("切磋中攻击门应对这一对双向放行")
	}
	challenge(pl)
	if len(bf.take()) != 0 {
		t.Error("同一人再发起应零帧")
	}
	other, fo := teamPlayer(t, s, 61, "路人", 321, 713)
	challenge(other)
	if sent := teamTake(fo); strings.Join(teamTips(sent), ",") != "8581" || !teamTipHas(sent, "8581", bot.Name) {
		t.Errorf("隔着图发起应 8581（带机器人名）: %v", teamTips(sent))
	}
	other.npcScene = playerScene(bot)
	challenge(other)
	if sent := teamTake(fo); strings.Join(teamTips(sent), ",") != "8591" || !teamTipHas(sent, "8591", bot.Name) {
		t.Errorf("机器人已在切磋，别人发起应 8591（带机器人名）: %v", teamTips(sent))
	}
	teamSend(t, s, other, 100, entergen.CustomInt(15), entergen.CustomWideString("查无此人"))
	if tips := teamTips(teamTake(fo)); strings.Join(tips, ",") != "8581" {
		t.Errorf("找不到的人应 8581: %v", tips)
	}
	teamSend(t, s, other, 100, entergen.CustomInt(15), entergen.CustomWideString(pl.Name))
	if len(teamTake(fo)) != 0 {
		t.Error("目标是真人的切磋没接，应零帧")
	}
	bf.pumpTs(time.Second)
	if bot.bot.duel != pl || len(s.pvpAttackTips(pl, bot)) != 0 || len(teamTips(bf.take())) != 0 {
		t.Fatal("时限没到不该收场")
	}
	bf.pumpTs(1500 * time.Millisecond)
	sent = bf.take()
	if !teamTipHas(sent, "8588", bot.Name) || bot.bot.duel != nil {
		t.Fatalf("到了时限应平局 8588（机器人名在前）: %v", teamTips(sent))
	}
	if len(s.pvpAttackTips(pl, bot)) == 0 || subjectProps(t, sent, 0x10, pid.objectID, pid.ownerID)["IsChallenge"] != "0" ||
		subjectProps(t, sent, 0x2D, bid.objectID, bid.ownerID)["ChallengeName"] != "" {
		t.Error("收场后两边的切磋态应清零、攻击门关上")
	}
	challenge(pl)
	bot.combat.mu.Lock()
	bot.combat.live.down = logicInjury
	bot.combat.mu.Unlock()
	bf.pumpTs(400 * time.Millisecond)
	sent = bf.take()
	if !teamTipHas(sent, "8587", pl.Name) {
		t.Fatalf("机器人倒地应对手胜 8587（对手名在前）: %v", teamTips(sent))
	}
	for _, tip := range entryCustomFrames(sent, 1) {
		if tip.Values[2].Text == "8587" && (len(tip.Values) < 5 || tip.Values[4].Text != bot.Name) {
			t.Errorf("8587 的第二参应是机器人名: %+v", tip.Values)
		}
	}
	bot.combat.mu.Lock()
	bot.combat.live.down = 0
	bot.combat.mu.Unlock()
	for _, leave := range []func(){func() { other.npcScene = "别处" }, func() { other.State = PlOffline }} {
		challenge(other)
		bf.take()
		teamTake(fo)
		leave()
		bf.pumpTs(400 * time.Millisecond)
		if sent = teamTake(fo); bot.bot.duel != nil || len(teamTips(sent)) != 0 {
			t.Errorf("对手离场应不出提示、直接收场: duel=%v 提示 %v", bot.bot.duel, teamTips(sent))
		}
		other.npcScene, other.State = playerScene(bot), PlOnline
	}
	challenge(pl)
	bf.take()
	s.botRetire(bot)
	if sent := bf.take(); len(teamTips(sent)) != 0 ||
		subjectProps(t, sent, 0x10, pid.objectID, pid.ownerID)["IsChallenge"] != "0" {
		t.Errorf("机器人下场应不出提示、对手的切磋态清零: 提示 %v", teamTips(sent))
	}
}
