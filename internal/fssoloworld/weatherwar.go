package fssoloworld

// weatherwar.go 丐帮大雾（天气战）翻牌（设计：docs/combat/刺探天气战设计书.md §三；官服依据：
// docs/official/新号记录6与7刺探天气战三盟战果团购龙门客栈抓包定版.md §三）。
//
//	大雾时段里在丐帮的真人玩家 → m1 [3,'30391'] 大雾弥漫、m368 [5,45,1]，身边刷江湖隐卫
//	打死一个 → m486 [1,'WeatherWar_1',60,0,1,8] 翻牌窗（60 秒、8 张牌、可翻 1 次）
//	C2S m970：[6,牌] 翻 · [1,0] 领取翻中的 · [7,牌] 领这张牌的附属奖 · [5,0] 关窗
//
// 官服是一场门派事件（隐卫打长老、萧天放传送、全场景共场）；本服按人开一场、BOSS 刷在本人
// 身边——公共对象那套（spawnSceneObject）必须挂在一个人名下，没有「全场」的生成者。
// shortcut: 翻牌协议只有一次样本（翻中 / 附属奖 / 关窗各一帧），没翻中、多翻、超时的形是推定；
// 真机对不上再按新抓包改。

import (
	"math/rand"
	"slices"
	"strconv"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	weatherWarInteract   int32 = 45 // m368 [5, 玩法号, 开关] / InteractStatus（运镖 5、刺探 0、遁入永夜 175）
	weatherWarSceneID          = 6  // 丐帮（scenes.ini）
	weatherWarName             = "WeatherWar_1"
	weatherWarBoss             = "mpcsboss4_01"         // 江湖隐卫（炎阳刀；官服 141 级，模板 160）
	weatherWarBox              = "box_lzy_tqwf_mpcs002" // 【璞缎】宝匣（翻中的那张牌）
	weatherWarExtra            = "ronghe_50004"         // 咒石（附属奖）
	weatherWarExtraCount       = 2
)

var (
	weatherWarOpenHour    = rule.Int("WeatherWar", "Open", "Hour", 20, "大雾开始的钟点（官服样本 20:00:27；时段表在官服，没解）")
	weatherWarOpenMinute  = rule.Int("WeatherWar", "Open", "Minute", 0, "大雾开始的分钟")
	weatherWarWeekdays    = rule.Int("WeatherWar", "Open", "WeekdayMask", 127, "哪几天有（位 0＝周日 … 位 6＝周六）")
	weatherWarMinutes     = rule.Duration("WeatherWar", "Open", "Minutes", 30*time.Minute, "大雾持续多久")
	weatherWarBossCount   = rule.Int("WeatherWar", "Boss", "Count", 1, "一场刷几个江湖隐卫")
	weatherWarBossLevel   = rule.Int("WeatherWar", "Boss", "Level", 0, "江湖隐卫的等级（0＝取模板的 160）")
	weatherWarPlateSecond = rule.Duration("WeatherWar", "Plate", "Seconds", 60*time.Second, "翻牌窗开多久（官服 m486 第 3 值 60）")
	weatherWarPlateCards  = rule.Int("WeatherWar", "Plate", "Cards", 8, "几张牌（官服 m486 第 6 值 8）")
	weatherWarPlateFlips  = rule.Int("WeatherWar", "Plate", "Flips", 1, "能翻几张（官服 m486 第 5 值 1）")

	// weatherWarRound 这一轮大雾（起点时刻）已经开过场的角色名。记在服务器级而不是玩家对象上：重登
	// 换了对象，记在对象上就等于重登一次能再开一场、再领一次翻牌奖。只在事件循环上读写。
	weatherWarRound = map[string]time.Time{}

	// weatherWarOpen 现在是不是大雾时段。测试缝。
	weatherWarOpen = func(now time.Time) bool {
		if weatherWarWeekdays&(1<<uint(now.Weekday())) == 0 {
			return false
		}
		start := weatherWarWindowStart(now)
		return !now.Before(start) && now.Before(start.Add(weatherWarMinutes))
	}
)

// weatherWarWindowStart 这一轮大雾的起点（now 当天的开始时刻；时段不跨零点）。
func weatherWarWindowStart(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), weatherWarOpenHour, weatherWarOpenMinute, 0, 0, now.Location())
}

// plateAward 一个开着的翻牌窗（挂在 weatherWarRun.plate 上）。
type plateAward struct {
	prize    int32 // 奖品在第几张牌（1 起）
	flips    int   // 还能翻几次
	pending  int   // 翻中待领的件数
	flipped  map[int32]bool
	extra    map[int32]bool // 领过附属奖的牌
	deadline time.Time
}

// weatherWarRun 一个人的这一场大雾；挂在 Player.weatherWar 上，只在事件循环上读写。
type weatherWarRun struct {
	bosses []uint32    // 在场的江湖隐卫对象号
	plate  *plateAward // nil＝窗没开
}

// weatherWarTick 每秒：大雾时段里在丐帮的真人玩家，这一轮还没开过就开一场（官服广播时玩家已经在
// 丐帮；同一轮收场、换场景、重登之后都不重开——官服一场就一次）。刺探 / 运镖进行中的人不拉进来：
// 三种玩法共用 InteractStatus，开了会把人家的状态盖掉。
func (s *Server) weatherWarTick(now time.Time) {
	if !weatherWarOpen(now) {
		clear(weatherWarRound) // 不在时段：上一轮的记录作废
		return
	}
	window := weatherWarWindowStart(now)
	for _, pl := range s.players.Snapshot() {
		if pl.State == PlOnline && pl.bot == nil && pl.haveRoleState && pl.weatherWar == nil && pl.sceneID == weatherWarSceneID &&
			pl.spy == nil && (pl.team == nil || pl.team.escort == nil) && !weatherWarRound[pl.Name].Equal(window) {
			s.weatherWarStart(pl, window)
		}
	}
}

// weatherWarStart 开场：广播、玩法开关、身边刷江湖隐卫去打本人（官服 3582–3703）。
func (s *Server) weatherWarStart(pl *Player, window time.Time) {
	run := &weatherWarRun{}
	pl.weatherWar, weatherWarRound[pl.Name] = run, window
	s.teamTip(pl, 3, "30391")
	s.activityProp(pl, "InteractStatus", entergen.Int64Value(int64(weatherWarInteract)))
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(5), entergen.CustomInt(weatherWarInteract), entergen.CustomInt(1)))
	overrides := map[string]string{}
	if weatherWarBossLevel > 0 {
		overrides["Level"] = strconv.Itoa(weatherWarBossLevel)
	}
	pos := pl.roleState.Position
	for i := 0; i < weatherWarBossCount; i++ {
		spawn, err := escortSpawnFromTemplate(weatherWarBoss, overrides, 0, pos[0]+float64(4+i*2), pos[1], pos[2]+3)
		if err != nil || !attackable(spawn) {
			s.trace("weather war: %s 合成失败: %v", weatherWarBoss, err)
			continue
		}
		if spawn, err = s.spawnSceneObject(pl, s.taskSpawnAligned(spawn)); err != nil {
			s.trace("weather war: %s 建档失败: %v", weatherWarBoss, err)
			continue
		}
		run.bosses = append(run.bosses, spawn.ObjectID)
		f := s.fighterFor(playerScene(pl), spawn)
		s.npcWake(f, persistKey(pl.Conn1, pl.Conn2))
		s.npcFoundPlayer(f, pl)
	}
	s.trace("weather war: %s 开场，隐卫 %d 个 client=%d", pl.Name, len(run.bosses), pl.Conn1)
	if len(run.bosses) == 0 {
		s.weatherWarEnd(pl)
	}
}

// weatherWarOnNpcDeath 江湖隐卫倒了：给它的主人开翻牌窗（官服 3703.5 倒 → 3705.6 开窗）。隐卫刷在
// 本人身边，附近的玩家都看得见、打得到——按主人算，不按最后一击的人算：否则被别人补了刀、或被
// 持续伤害打死（没有击杀者）的那一场，主人这边名单里一直留着它，窗不开、场也收不了。
// 尸体与注销走 npcDeathFollowUp（运行时对象都是 Once）。
func (s *Server) weatherWarOnNpcDeath(f *npcFighter, _ *Player) {
	id := f.spawn.ObjectID
	for _, pl := range s.players.Snapshot() {
		run := pl.weatherWar
		if run == nil || !slices.Contains(run.bosses, id) {
			continue
		}
		run.bosses = slices.DeleteFunc(run.bosses, func(v uint32) bool { return v == id })
		p := &plateAward{prize: int32(1 + rand.Intn(weatherWarPlateCards)), flips: weatherWarPlateFlips,
			flipped: map[int32]bool{}, extra: map[int32]bool{}, deadline: time.Now().Add(weatherWarPlateSecond)}
		run.plate = p
		s.activityOne(pl)(entergen.CustomMessageFrame(486, entergen.CustomInt(1), entergen.CustomString(weatherWarName),
			entergen.CustomInt(int32(weatherWarPlateSecond/time.Second)), entergen.CustomInt(0),
			entergen.CustomInt(int32(weatherWarPlateFlips)), entergen.CustomInt(int32(weatherWarPlateCards))))
		s.afterReal(weatherWarPlateSecond, func() { s.onEventLoop(func() { s.weatherWarPlateClose(pl, p) }) })
		return
	}
}

// handlePlateAward m970 [子码, 牌位]：6 翻 / 1 领取 / 7 附属奖 / 5 关窗。
func (s *Server) handlePlateAward(pl *Player, message entergen.CustomInbound) {
	run := pl.weatherWar
	if run == nil || run.plate == nil || len(message.Values) < 2 {
		return
	}
	sub, ok := message.Values[1].ExactInt32()
	if !ok {
		return
	}
	var card int32
	if len(message.Values) > 2 {
		card, _ = message.Values[2].ExactInt32()
	}
	p := run.plate
	reveal := func(flag int32) {
		s.activityOne(pl)(entergen.CustomMessageFrame(486, entergen.CustomInt(3), entergen.CustomString(weatherWarName),
			entergen.CustomInt(card), entergen.CustomInt(flag), entergen.CustomInt(0)))
	}
	switch sub {
	case 6: // 翻（官服 [6,2] → m486 [3,…,2,1,0]）
		if card < 1 || card > int32(weatherWarPlateCards) || p.flipped[card] {
			return
		}
		if p.flips <= 0 {
			s.teamTip(pl, 2, "300141")
			return
		}
		p.flips--
		p.flipped[card] = true
		if card == p.prize {
			p.pending++
			reveal(1)
			return
		}
		reveal(0)
	case 1: // 领取翻中的（官服 [1,0] → 【璞缎】宝匣）；背包满的那件留着待领，腾出格子 60 秒内还能领
		for p.pending > 0 && s.weatherWarGive(pl, weatherWarBox, 1) {
			p.pending--
		}
	case 7: // 翻开的这张牌的附属奖（官服 [6,2] 翻中 → [7,2] → 咒石 ×2）：每张牌一次，没翻开的不算
		if card < 1 || card > int32(weatherWarPlateCards) || !p.flipped[card] || p.extra[card] {
			return
		}
		if !s.weatherWarGive(pl, weatherWarExtra, weatherWarExtraCount) {
			return
		}
		p.extra[card] = true
	case 5: // 关窗
		s.weatherWarPlateClose(pl, p)
	}
}

// weatherWarGive 发一件翻牌奖励：拾取提示 m1 [2,'8910',物品,数量]；背包满只回 8909、返回 false，
// 调用方据此不扣待领。
func (s *Server) weatherWarGive(pl *Player, item string, count int) bool {
	if !s.grantItemUnits(pl, item, count, "weather war reward", func(row rolestate.BagItem, configID string) {
		s.pushBagRow(pl, row, configID)
	}) {
		s.sendLootBagFull(pl)
		return false
	}
	s.teamTip(pl, 2, "8910", entergen.CustomString(item), entergen.CustomInt(int32(count)))
	return true
}

// weatherWarPlateClose 关窗：翻开没翻过的牌、指出奖品牌、m486 [2]（官服 3728–3737）；没领的
// 翻中奖品作废。到点也走这里。
func (s *Server) weatherWarPlateClose(pl *Player, p *plateAward) {
	run := pl.weatherWar
	if run == nil || run.plate != p {
		return
	}
	for card := int32(1); card <= int32(weatherWarPlateCards); card++ {
		if !p.flipped[card] {
			s.activityOne(pl)(entergen.CustomMessageFrame(486, entergen.CustomInt(3), entergen.CustomString(weatherWarName),
				entergen.CustomInt(card), entergen.CustomInt(0), entergen.CustomInt(0)))
		}
	}
	s.activityOne(pl)(entergen.CustomMessageFrame(486, entergen.CustomInt(4), entergen.CustomString(weatherWarName),
		entergen.CustomInt(p.prize)))
	s.activityOne(pl)(entergen.CustomMessageFrame(486, entergen.CustomInt(2), entergen.CustomString(weatherWarName)))
	run.plate = nil
	if len(run.bosses) == 0 {
		s.weatherWarEnd(pl)
	}
}

// weatherWarEnd 收场：隐卫全灭的广播、玩法开关关（官服 3736–3752）。
func (s *Server) weatherWarEnd(pl *Player) {
	run := pl.weatherWar
	if run == nil {
		return
	}
	pl.weatherWar = nil
	s.weatherWarBossesGone(run)
	s.teamTip(pl, 3, "30406")
	s.activityProp(pl, "InteractStatus", entergen.Int64Value(-1))
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(5), entergen.CustomInt(weatherWarInteract), entergen.CustomInt(0)))
}

// weatherWarBossesGone 还在场的隐卫离场（remove＝发移除帧）。
func (s *Server) weatherWarBossesGone(run *weatherWarRun) {
	for _, id := range run.bosses {
		s.releaseDynamic(id, true)
	}
	run.bosses = nil
}

// weatherWarLeave 换场景：隐卫离场、窗关掉、开关复位（不发收场广播）。
func (s *Server) weatherWarLeave(pl *Player) {
	if pl.weatherWar == nil {
		return
	}
	if pl.weatherWar.plate != nil {
		s.activityOne(pl)(entergen.CustomMessageFrame(486, entergen.CustomInt(2), entergen.CustomString(weatherWarName)))
	}
	s.weatherWarBossesGone(pl.weatherWar)
	pl.weatherWar = nil
	s.activityProp(pl, "InteractStatus", entergen.Int64Value(-1))
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(5), entergen.CustomInt(weatherWarInteract), entergen.CustomInt(0)))
}
