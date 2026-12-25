// offlineprize.go 离线结算与领奖（设计书 §6.6 / §7.2–7.4；裁决 A4＝满
// 1 小时才折算奖励）。离线时段以下线时落档的 Offline.DownUnix 为准（leaveWorld
// 存档前打——化身在不在场、中途重不重启都一样）。重登就绪簇按官服那一串下发
// （资料\大号登陆2.pcapng #1741–#1749）：m111 [下线日, 1] → 离线历练转化（每满
// 100 秒一步、每步扣槽基速，当场入账）的 LiveGroove / m1 8058 / m349 / Faculty /
// HoldFaculty → 113 领奖窗（offTime＝f64 小时）→ OffLineTime=0。待领项 824 逐项
// 领、818 当日奖励；入账走各系统既有口径（修为 / 潜能 / 碎银 / 历练槽）。
package fssoloworld

import (
	"sort"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// 离线奖励的 prizeID（form_offline_prize.lua 的读法：1 打工钱「文」拆两 /
// 2 历练 ÷1000 显示「点」/ 5 碎银「文」/ 9 自身属性只有文案 / 10 修为 /
// 11 潜能）。
const (
	offlinePrizeJobMoney = 1
	offlinePrizeLive     = 2
	offlinePrizeSuiYin   = 5
	offlinePrizeSit      = 9
	offlinePrizeFaculty  = 10
	offlinePrizeHold     = 11
)

// 离线历练补偿（用户 2026-12-20 裁决：每小时累积 1 点、上限 100 点；官服样本的
// 「表速率的一半」不取）：113 的 prizeID 2，按整小时数算，进五级槽。
var (
	offlineLivePerHour = rule.Int32("Offline", "PrizeLivePerHour", "Value", 1, "离线历练补偿：每离线 1 小时累积的点数")
	offlineLiveCap     = rule.Int32("Offline", "PrizeLiveCap", "Value", 100, "离线历练补偿的上限（点）")
)

// offlineSettle 登录结算：按落档的下线时刻做离线历练转化（只转化不累积；在线
// tick 的步进余数同时作废——离线时段不再被 livepointTick 当在线挂机重放），
// 再把离线时长折成待领清单（满门槛且没有上次没领完的才折算）。返回是否折算了
// 新清单。幂等：结算即清 DownUnix。
func (s *Server) offlineSettle(pl *Player, now time.Time) bool {
	off := pl.roleState.Offline
	if off == nil || off.DownUnix == 0 {
		return false // 没离线过 / 已结算
	}
	logout := off.DownUnix
	elapsed := now.Unix() - logout
	off.DownUnix = 0
	pl.roleState.LivepointLast = now
	s.offlineConvertSteps(pl, elapsed/int64(livepointStepSeconds))
	catalog := s.offlineCatalogOf()
	if catalog == nil || len(off.Prizes) > 0 {
		return false // 目录缺席 / 上次的还没领完（不重复折算）
	}
	threshold := int64(1)
	if n := catalog.Cfg().GenPrizeHours; n > 1 {
		threshold = int64(n)
	}
	if elapsed < threshold*3600 {
		return false // 不满门槛：不折算不弹窗
	}
	hours := elapsed / 3600
	comp := catalog.Comp(int(pl.roleState.JingMaiState.PowerLevel))
	prizes := map[int]int64{}
	if v := int64(comp.Faculty) * hours; v > 0 {
		prizes[offlinePrizeFaculty] = v
	}
	if v := int64(comp.HoldFaculty) * hours; v > 0 {
		prizes[offlinePrizeHold] = v
	}
	if v := (comp.SuiYin + comp.YinZi) * hours; v > 0 {
		prizes[offlinePrizeSuiYin] = v
	}
	if v := min(hours, int64(offlineLiveCap)) * int64(offlineLivePerHour) * 1000; v > 0 {
		prizes[offlinePrizeLive] = v // 毫历练（113 显示 ÷1000）
	}
	if v := off.Points + off.Douceur; v > 0 {
		prizes[offlinePrizeJobMoney] = v
	}
	// 当日奖励（离线跨了自然日才有；一期口径＝一小时碎银，A7 的简版）＋
	// 每日日志文案从场景池随机。
	if offlineDayOf(logout, now) != offlineDayOf(now.Unix(), now) && off.DailyPrize == 0 {
		off.DailyPrize = comp.SuiYin
		off.DailyDateUnix = offlineDayStart(now).Unix()
		if pool := catalog.DailyDescPool(off.JobScene); len(pool) > 0 {
			off.DailyDesc = pool[offlineRNGPick(pool, len(pool), now.UnixNano())]
		}
	}
	// 奇遇：5% 掷一次，奖品按实力档（设计书 §6.6 推断口径）。
	if off.AdventureKey == "" && offlineRoll100(now, 5) {
		level := int(pl.roleState.JingMaiState.PowerLevel / 25)
		if level > 8 {
			level = 8
		}
		if prize := catalog.Adventure(level); prize != "" {
			off.AdventureKey = "AD_000_001"
			off.AdventureDate = now.Unix()
			off.AdventurePrize = prize
		}
	}
	if len(prizes) == 0 && off.DailyPrize == 0 {
		return false
	}
	off.Prizes = prizes
	off.OffHours = float64(elapsed) / 3600
	return true
}

// offlineConvertSteps 离线历练转化：每满 100 秒一步、每步扣各槽基速（不带在线
// 的转化速度加成与倍率——官服大号登陆2 #1743：离线 17138 秒 → 171 步 × 200），
// 分档同在线（名俊无损 / 普通 70% 修为 30% 潜能）。步数按「转得动多少」封顶：
// 下线时刻再旧也不会空转。
func (s *Server) offlineConvertSteps(pl *Player, steps int64) {
	st := &pl.roleState
	need := int64(0)
	for i := 1; i <= grooveCount; i++ {
		if st.LiveGrooves[i] > 0 {
			need = max(need, (int64(st.LiveGrooves[i])+int64(grooveBaseSpeed[i-1])-1)/int64(grooveBaseSpeed[i-1]))
		}
	}
	steps = min(steps, need)
	if steps <= 0 {
		return
	}
	vip := livepointVip() || st.VipActive(rolestate.VipTypeNormal, time.Now().Unix())
	for ; steps > 0; steps-- {
		for i := 1; i <= grooveCount; i++ {
			if st.LiveGrooves[i] > 0 {
				livepointConvertSlot(st, i, int64(grooveBaseSpeed[i-1]), vip)
			}
		}
	}
}

// offlineSettleFrames 官服就绪簇里离线历练转化那几帧（大号登陆2 #1742–#1747）：
// m111 [下线日, 1]（客户端 type≠0 不开窗）→ 变化槽的 LiveGroove → m1 [1,1,"8058",修为]
// 「通过离线历练转化，获得 N 点修为」→ m349 [修为]（刷转化条）→ 0x10 Faculty →
// 0x10 HoldFaculty。grooves / faculty 是结算前的值（帧按前后差发）；没有历练可转时
// 后四帧不发。返回帧数。
func (s *Server) offlineSettleFrames(pl *Player, grooves [6]int32, faculty, logoutDay int32) int {
	sent := 0
	send := func(frame []byte, err error) {
		if err == nil {
			s.sendToClient(pl, frame)
			sent++
		}
	}
	send(entergen.CustomMessageFrame(serverCustomShowOfflineDaily,
		entergen.CustomInt(logoutDay), entergen.CustomInt(1)))
	id := pl.entergenIdentity()
	converted := false
	for index := 1; index <= grooveCount; index++ {
		if pl.roleState.LiveGrooves[index] == grooves[index] {
			continue
		}
		converted = true
		send(entergen.TaskLiveGrooveFrame(id, index, pl.roleState.LiveGrooves[index]))
	}
	if !converted {
		return sent
	}
	gain := pl.roleState.Faculty - faculty
	send(entergen.CustomMessageFrame(1, entergen.CustomInt(1), entergen.CustomString("8058"), entergen.CustomInt(gain)))
	send(entergen.CustomMessageFrame(349, entergen.CustomInt(gain)))
	send(playerPropertyFrame(pl, entergen.NamedProperty("Faculty", entergen.Int32Value(pl.roleState.Faculty))))
	send(playerPropertyFrame(pl, entergen.NamedProperty("HoldFaculty", entergen.Int32Value(pl.roleState.HoldFaculty))))
	return sent
}

// offlineLoginPush 登录就绪簇尾（官服大号登陆2 #1741–#1749 的序）：没结算的离线
// 时段先结算（只改档——下面的 332 行要带上这一步折出来的当日奖励 / 奇遇）→ 三张
// 记录表整推 → 离线转化簇 → 113 领奖窗 → OffLineTime 清零。没离线档零帧；新手
// 副本里不下发（offlineInGuide——旧版本落的下线时刻在这里作废，不转化不弹窗）。
func (s *Server) offlineLoginPush(pl *Player, now time.Time) int {
	off := pl.roleState.Offline
	if offlineInGuide(pl) {
		if off != nil && off.DownUnix != 0 {
			off.DownUnix = 0
			s.sendRoleSave(pl)
		}
		return 0
	}
	id := pl.wireIdent()
	sent := 0
	settled := off != nil && off.DownUnix != 0
	grooves, faculty, logoutDay := pl.roleState.LiveGrooves, pl.roleState.Faculty, int32(0)
	if settled {
		logoutDay = offlineDaySerial(time.Unix(off.DownUnix, 0))
		s.offlineSettle(pl, now)
	}
	catalog := s.offlineCatalogOf()
	// 记录 331：当前打工一行（空打工零帧——挂载帧已建空表）。
	if catalog != nil && off != nil && off.JobID != "" {
		if job, ok := catalog.Job(off.JobID); ok {
			if frame, err := entergen.OfflineJobRowFrame(id.objectID, id.ownerID,
				off.JobID, job.SceneID, job.WorkCloth, 1, uint32(job.NeedTime)); err == nil && frame != nil {
				s.sendToClient(pl, frame)
				sent++
			}
		}
	}
	// 记录 332 / 333：重建为当前一行 / 最近 30 条（登录时客户端表空，oldRows=0）。
	if off != nil {
		for _, f := range entergen.OfflineLogRebuildFrames(id.objectID, id.ownerID, 0, off, now) {
			s.sendToClient(pl, f)
			sent++
		}
		for _, f := range entergen.OfflineInteractRebuildFrames(id.objectID, id.ownerID, 0, off.InteractLog, now) {
			s.sendToClient(pl, f)
			sent++
		}
	}
	// 离线转化簇（m111 → LiveGroove → 8058 → 349 → Faculty → HoldFaculty）→ 113 领奖窗
	// → OffLineTime 清零（#1749）。
	if settled {
		sent += s.offlineSettleFrames(pl, grooves, faculty, logoutDay)
	}
	if s.offlinePrizeList(pl, now) {
		sent++
	}
	if settled {
		if prop, ok := entergen.OfflineTimeProp(0); ok {
			if frame, err := entergen.ObjectPropertyFrame(id.objectID, id.ownerID, 0,
				[]entergen.IndexedProperty{prop}); err == nil {
				s.sendToClient(pl, frame)
				sent++
			}
		}
		s.sendRoleSave(pl) // DownUnix 清零落库：重登不重复结算
	}
	return sent
}

// offlinePrizeList 113：date（登录日 TDateTime 整数）、offTime（f64 小时——
// 客户端 floor(offTime/24) 天、floor(offTime%24) 时）、每项 [prizeID, int32 数量, 0]
// （官服形：大号登陆2 #1748）。空清单零帧。
func (s *Server) offlinePrizeList(pl *Player, now time.Time) bool {
	off := pl.roleState.Offline
	if off == nil || len(off.Prizes) == 0 {
		return false
	}
	values := []entergen.CustomValue{
		entergen.CustomInt(offlineDaySerial(now)),
		entergen.CustomFloat64(off.OffHours),
	}
	ids := make([]int, 0, len(off.Prizes))
	for id := range off.Prizes {
		ids = append(ids, id)
	}
	sortInts(ids)
	values = append(values, entergen.CustomInt(int32(len(ids))))
	for _, id := range ids {
		values = append(values,
			entergen.CustomInt(int32(id)),
			entergen.CustomInt(int32(off.Prizes[id])),
			entergen.CustomInt(0), // 第三值客户端不读
		)
	}
	if frame, err := entergen.CustomMessageFrame(serverCustomShowOfflinePrize, values...); err == nil {
		s.sendToClient(pl, frame)
		return true
	}
	return false
}

// handleOfflinePrize C2S 824 [prizeID]：待领集合内且未领 → 入账。重复领 /
// 不在集合静默丢弃（客户端按钮已置灰）。历练项按官服回四帧，其余项只推资源批。
func (s *Server) handleOfflinePrize(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomGetOfflinePrize) {
		return
	}
	off := pl.roleState.Offline
	if off == nil || len(message.Values) < 2 {
		return
	}
	prizeID := int(message.Values[1].Int32)
	amount, pending := off.Prizes[prizeID]
	if !pending || !off.Claim(prizeID) {
		return
	}
	switch prizeID {
	case offlinePrizeFaculty:
		pl.roleState.Faculty += int32(amount)
	case offlinePrizeHold:
		pl.roleState.HoldFaculty += int32(amount)
	case offlinePrizeSuiYin:
		pl.roleState.Money += amount
	case offlinePrizeJobMoney:
		pl.roleState.Money += amount
		off.Points, off.Douceur = 0, 0
	case offlinePrizeLive:
		// 官服领取应答四帧（大号登陆2 #2031–#2034）：m1 8055「您获得历练 N 点」
		// → m24 [玩家,1,N] → m24 [玩家,40,"huodelilian"] → 0x10 LiveGroove_<槽>=新余额
		//（LiveGrooveGainFrames 同形）；顺延进了低档槽的补推各自的余额。
		before := pl.roleState.LiveGrooves
		addLiveGrooves(&pl.roleState, amount)
		id := pl.entergenIdentity()
		noticed := false
		for index := grooveCount; index >= 1; index-- {
			delta := pl.roleState.LiveGrooves[index] - before[index]
			if delta <= 0 {
				continue
			}
			if !noticed {
				if frames, err := entergen.LiveGrooveGainFrames(id, index, delta, pl.roleState.LiveGrooves[index]); err == nil {
					s.sendFrames(pl, frames)
				}
				noticed = true
				continue
			}
			if frame, err := entergen.TaskLiveGrooveFrame(id, index, pl.roleState.LiveGrooves[index]); err == nil {
				s.sendToClient(pl, frame)
			}
		}
	}
	delete(off.Prizes, prizeID)
	s.sendFacultyState(pl)
	// 官服领取应答的文案（新号记录6 §5.1）：[9] 打坐调息不入账、只回 40069；[10] 修为在
	// 资源批之后补 m1 [1,'1012',N]「获得修为 N 点」。
	switch prizeID {
	case offlinePrizeSit:
		s.teamTip(pl, 1, "40069")
	case offlinePrizeFaculty:
		s.teamTip(pl, 1, "1012", entergen.CustomInt(int32(amount)))
	}
	s.sendRoleSave(pl)
	s.trace("offline: %s 领离线奖励 %d ×%d", pl.Name, prizeID, amount)
}

// handleOfflineDailyPrize C2S 818：当日奖励入账＋清「领取」位（重推 332）。
func (s *Server) handleOfflineDailyPrize(pl *Player) {
	if !s.requireRoleState(pl, clientCustomOfflineDailyPrize) {
		return
	}
	off := pl.roleState.Offline
	if off == nil || off.DailyPrize <= 0 || off.DailyClaimed {
		return
	}
	off.DailyClaimed = true
	pl.roleState.Money += off.DailyPrize
	id := pl.wireIdent()
	for _, f := range entergen.OfflineLogRebuildFrames(id.objectID, id.ownerID, 1, off, time.Now()) {
		s.sendToClient(pl, f)
	}
	s.sendFacultyState(pl)
	s.sendRoleSave(pl)
	s.trace("offline: %s 领当日奖励 %d 文", pl.Name, off.DailyPrize)
}

// addLiveGrooves 毫历练进五级槽，槽满往下一档顺延（5 → 1），全满丢弃——离线
// 打工给的是五级历练（用户 12-06 口径；offline_config_level.ini 201 节全是
// LiveGrooveType=5，档位＝槽下标，见进度 §102）。
func addLiveGrooves(st *rolestate.RoleState, millis int64) {
	for i := grooveCount; i >= 1 && millis > 0; i-- {
		room := int64(grooveCap) - int64(st.LiveGrooves[i])
		if room <= 0 {
			continue
		}
		take := millis
		if take > room {
			take = room
		}
		st.LiveGrooves[i] += int32(take)
		millis -= take
	}
}

// offlineRoll100 百分比掷（时间种；奖励概率面，无需密码学）。
func offlineRoll100(now time.Time, percent int) bool {
	return int(now.UnixNano()%100) < percent
}

func sortInts(v []int) { sort.Ints(v) }
