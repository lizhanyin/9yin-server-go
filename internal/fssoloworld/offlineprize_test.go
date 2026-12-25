// offlineprize_test.go M5：结算折算、113 清单、824 逐项入账、818 当日奖励；
// 进场离线结算簇（官服大号登陆2.pcapng #1741–#1749、#2031–#2034，2026-12-20）。
package fssoloworld

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestOfflineStampDownPersisted 下线时刻要在存档前落档：leaveWorld 的 0x04 载荷里带
// downUnix（修前打在存档之后、从没落过库——重登的结算一次都没触发过）。
func TestOfflineStampDownPersisted(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 275, "born04")
	pl.Name = "下线落档人"
	saved := make(chan []byte, 4)
	prevObs := roleSaveObserver
	roleSaveObserver = func(payload []byte) { saved <- payload }
	t.Cleanup(func() { roleSaveObserver = prevObs })
	before := time.Now().Unix()
	s.leaveWorld(pl, false)
	select {
	case payload := <-saved:
		if !bytes.Contains(payload, []byte(`"downUnix":`)) {
			t.Fatal("下线存档应带 downUnix")
		}
	case <-time.After(time.Second):
		t.Fatal("离场应存档")
	}
	off := pl.roleState.Offline
	if off == nil || off.DownUnix < before || off.DownUnix > time.Now().Unix() {
		t.Fatalf("下线时刻没落档：%+v", off)
	}
}

// TestOfflineGuideSceneLogoutNotCounted 新手副本里下线不记离线时刻（用户 2026-12-20：
// 离线收益出了引导场景才开始算）——存档不带 downUnix、不建离线档；重登零离线帧、
// 历练不转化；已有离线档的老号（出过引导场景）在副本里下线同样不打时刻。
func TestOfflineGuideSceneLogoutNotCounted(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 281, "born04")
	pl.roleState.Resource = guideScene
	saved := make(chan []byte, 4)
	prevObs := roleSaveObserver
	roleSaveObserver = func(payload []byte) { saved <- payload }
	t.Cleanup(func() { roleSaveObserver = prevObs })
	s.leaveWorld(pl, false)
	select {
	case payload := <-saved:
		if bytes.Contains(payload, []byte(`"downUnix"`)) {
			t.Fatal("新手副本里下线不应落离线时刻")
		}
	case <-time.After(time.Second):
		t.Fatal("离场应存档")
	}
	if pl.roleState.Offline != nil {
		t.Fatalf("新手副本里下线不应建离线档：%+v", pl.roleState.Offline)
	}

	s2, pl2, sink2 := newOfflineTestPlayer(t, 282, "born04")
	pl2.roleState.Resource = guideScene
	pl2.roleState.Offline = &rolestate.OfflineState{} // 老号：以前下线记过、已结算清零
	pl2.roleState.LiveGrooves[5] = 100000
	s2.offlineStampDown(pl2)
	if pl2.roleState.Offline.DownUnix != 0 {
		t.Fatalf("新手副本里下线不应打时刻：%d", pl2.roleState.Offline.DownUnix)
	}
	sink2.reset()
	s2.offlineLoginPush(pl2, time.Now().Add(48*time.Hour))
	if tags := offlineFrameTags(t, pl2, sink2); len(tags) != 0 {
		t.Fatalf("引导场景下线的重登不应有离线帧：%v", tags)
	}
	if pl2.roleState.LiveGrooves[5] != 100000 {
		t.Fatalf("引导场景下线不累计，历练不该转化：%d", pl2.roleState.LiveGrooves[5])
	}

	// 闸之前（旧版本）在副本里落过时刻的号：重登不作结算——时刻作废并落档、零帧、
	// 历练不转化（2026-12-21 真机：昨晚旧 exe 落的时刻在副本里重登又弹了一次）。
	s3, pl3, sink3 := newOfflineTestPlayer(t, 283, "born04")
	pl3.roleState.Resource = guideScene
	pl3.roleState.Offline = &rolestate.OfflineState{DownUnix: time.Now().Add(-30 * time.Hour).Unix()}
	pl3.roleState.LiveGrooves[5] = 100000
	saved3 := make(chan []byte, 4)
	roleSaveObserver = func(payload []byte) { saved3 <- payload }
	sink3.reset()
	s3.offlineLoginPush(pl3, time.Now())
	if off := pl3.roleState.Offline; off.DownUnix != 0 || len(off.Prizes) != 0 {
		t.Fatalf("副本里重登不该结算：down=%d prizes=%v", off.DownUnix, off.Prizes)
	}
	if pl3.roleState.LiveGrooves[5] != 100000 {
		t.Fatalf("副本里重登历练不该转化：%d", pl3.roleState.LiveGrooves[5])
	}
	if tags := offlineFrameTags(t, pl3, sink3); len(tags) != 0 {
		t.Fatalf("副本里重登不应有离线帧：%v", tags)
	}
	select {
	case <-saved3:
	case <-time.After(time.Second):
		t.Fatal("作废下线时刻应落档")
	}

	// GM 传送进副本的老号（出生地还是原籍、人在副本场景里）：下线同样不记。
	s4, pl4, _ := newOfflineTestPlayer(t, 284, "born03")
	pl4.roleState.Scene = rolestate.GuideScenePath
	s4.offlineStampDown(pl4)
	if pl4.roleState.Offline != nil {
		t.Fatalf("人在副本场景里下线不应建离线档：%+v", pl4.roleState.Offline)
	}
}

// TestOfflineLoginSettleOfficialCluster 官服就绪簇：离线 17138 秒 → 171 步 × 槽基速
// （五级 200、一级 10——不带在线的转化速度加成），普通档 70% 修为 / 30% 潜能当场入账；
// 帧序 m111 [下线日,1] → LiveGroove → m1 8058 → m349 → Faculty → HoldFaculty →
// 113（offTime＝f64 小时、数量 int32）→ OffLineTime=0；结算幂等。
func TestOfflineLoginSettleOfficialCluster(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 276, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{DownUnix: now.Add(-17138 * time.Second).Unix()}
	pl.roleState.Offline = off
	pl.roleState.LiveGrooves[5] = 170511
	pl.roleState.LiveGrooves[1] = 50
	pl.roleState.Faculty, pl.roleState.HoldFaculty = 100, 10
	sink.reset()
	s.offlineLoginPush(pl, now)
	if pl.roleState.LiveGrooves[5] != 136311 || pl.roleState.LiveGrooves[1] != 0 {
		t.Fatalf("离线转化 = %v（应 171 步 × 基速：五级 136311、一级转空）", pl.roleState.LiveGrooves)
	}
	if pl.roleState.Faculty != 100+171*140+35 || pl.roleState.HoldFaculty != 10+171*60+15 {
		t.Fatalf("修为 / 潜能 = %d / %d（应 24075 / 10285）", pl.roleState.Faculty, pl.roleState.HoldFaculty)
	}
	if off.DownUnix != 0 || !pl.roleState.LivepointLast.Equal(now) {
		t.Fatalf("结算应清下线时刻并作废在线步进余数：down=%d last=%v", off.DownUnix, pl.roleState.LivepointLast)
	}
	daily := findOfflineCustom(t, sink, serverCustomShowOfflineDaily)
	if len(daily) != 3 || daily[2].kind != 2 || daily[2].i32 != 1 {
		t.Fatalf("m111 应是 [下线日, 1] 两参：%+v", daily)
	}
	prize := findOfflineCustom(t, sink, serverCustomShowOfflinePrize)
	if prize == nil {
		t.Fatal("离线 ≥1 小时应折算并推 113")
	}
	if prize[2].kind != 5 || prize[2].f64 != 17138.0/3600 {
		t.Fatalf("113 offTime = %+v（应 f64 17138/3600 小时）", prize[2])
	}
	if prize[5].kind != 2 {
		t.Fatalf("113 数量应是 int32：%+v", prize[5])
	}
	inOrder(t, "就绪簇", offlineFrameTags(t, pl, sink),
		"m111", "LiveGroove_1", "LiveGroove_5", "m1:8058", "m349", "Faculty", "HoldFaculty", "m113", "OffLineTime")
	if v := offlineTimeValue(t, pl, sink); v != 0 {
		t.Fatalf("OffLineTime 应清零：%v", v)
	}
	// 幂等：再来一遍不重复转化、不再发 m111 / 转化帧。
	sink.reset()
	faculty := pl.roleState.Faculty
	s.offlineLoginPush(pl, now.Add(time.Second))
	if pl.roleState.Faculty != faculty || pl.roleState.LiveGrooves[5] != 136311 {
		t.Fatal("已结算的离线时段不应重复转化")
	}
	if findOfflineCustom(t, sink, serverCustomShowOfflineDaily) != nil || findOfflineCustom(t, sink, 349) != nil {
		t.Fatal("已结算不应再发 m111 / m349")
	}
}

// TestOfflineUnderThresholdStillConverts 不满 1 小时：不折算奖励、不推 113，但离线
// 历练转化照做（官服转化不看奖励门槛）。
func TestOfflineUnderThresholdStillConverts(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 278, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{DownUnix: now.Add(-30 * time.Minute).Unix()}
	pl.roleState.Offline = off
	pl.roleState.LiveGrooves[5] = 100000
	sink.reset()
	s.offlineLoginPush(pl, now)
	if pl.roleState.LiveGrooves[5] != 96400 || len(off.Prizes) != 0 {
		t.Fatalf("半小时应只转化 18 步 × 200：groove=%d prizes=%v", pl.roleState.LiveGrooves[5], off.Prizes)
	}
	if findOfflineCustom(t, sink, serverCustomShowOfflinePrize) != nil {
		t.Fatal("不满门槛不应推 113")
	}
	inOrder(t, "半小时", offlineFrameTags(t, pl, sink), "m111", "LiveGroove_5", "m1:8058", "m349", "OffLineTime")
}

// TestShadowAccrueKeepsGrooves 化身打工循环只攒奖励点，不再逐拍转化历练——离线转化
// 统一在重登结算时按落档的下线时刻算（两边都转会重复入账）。
func TestShadowAccrueKeepsGrooves(t *testing.T) {
	s := newNpcTestServer(t)
	shadow := newShadow(t, s, "只攒点")
	if !s.shadowArmJob(shadow) {
		t.Fatal("选活失败")
	}
	shadow.roleState.LiveGrooves[5] = 100000
	off := shadow.roleState.Offline
	start := time.Now()
	off.PointAt = start.Add(-2 * offlinePointStep).Unix()
	s.shadowAccrue(off, start)
	s.shadowTick(shadow, start) // 打工循环整拍（站位 / 换活 / 攒点 / 存档）同样不转化
	if shadow.roleState.LiveGrooves[5] != 100000 {
		t.Fatalf("化身期间不应转化历练：%d", shadow.roleState.LiveGrooves[5])
	}
	if off.Points != 2*int64(s.offlineCatalogOf().Cfg().JobPoint) {
		t.Fatalf("奖励点 = %d（应两步 × 表值）", off.Points)
	}
}

// TestOfflineLivePrizePerHourCapped 历练补偿（用户 2026-12-20 裁决）：每小时累积 1 点、上限
// 100 点——150 小时给 100 点，不再按 offline_config_level 的 LiveGroove 速率。
func TestOfflineLivePrizePerHourCapped(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 279, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{DownUnix: now.Add(-150 * time.Hour).Unix()}
	pl.roleState.Offline = off
	pl.roleState.JingMaiState.PowerLevel = 200 // 表速率一档是 5890 毫 / 小时——不该再用
	if !s.offlineSettle(pl, now) || off.Prizes[offlinePrizeLive] != 100000 {
		t.Fatalf("150 小时的历练补偿 = %v（应封顶 100 点＝100000 毫）", off.Prizes)
	}
}

// TestOfflineLoginRowCarriesDailyPrize 结算折出来的当日奖励要进本次推的 332 行：结算在
// 推表之前改档（审查修的回归——上一版先推表后结算，跨日登录的「领取」按钮出不来）。
func TestOfflineLoginRowCarriesDailyPrize(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 280, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{DownUnix: now.Add(-26 * time.Hour).Unix(),
		CycleStartUnix: now.Add(-26 * time.Hour).Unix(), JobScene: 13}
	pl.roleState.Offline = off
	pl.roleState.JingMaiState.PowerLevel = 0
	sink.reset()
	s.offlineLoginPush(pl, now)
	if off.DailyPrize != 383 {
		t.Fatalf("跨日应折出当日奖励：%d", off.DailyPrize)
	}
	rowAt, dailyAt := -1, -1
	for i, frame := range sink.framesOf(t) {
		if len(frame) > 12 && frame[0] == 0x11 && binary.LittleEndian.Uint16(frame[10:]) == entergen.RecordOffLineJobLog &&
			bytes.Contains(frame, []byte("383")) {
			rowAt = i
		}
		if values, ok := decodeCustomFrame(frame); ok && len(values) > 0 &&
			values[0].kind == 2 && values[0].i32 == serverCustomShowOfflineDaily {
			dailyAt = i
		}
	}
	if rowAt < 0 {
		t.Fatal("332 行应带上当日奖励 383")
	}
	if dailyAt < rowAt {
		t.Fatalf("帧序应是 332 行（第 %d 帧）在前、m111（第 %d 帧）在后", rowAt, dailyAt)
	}
}

// TestOfflineClaimLiveFrames 领历练的应答＝官服四帧（大号登陆2 #2031–#2034）：
// m1 8055「您获得历练 N 点」→ m24 [玩家,1,N] → m24 [玩家,40,"huodelilian"] →
// 0x10 LiveGroove_5=新余额。
func TestOfflineClaimLiveFrames(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 277, "born04")
	pl.roleState.Offline = &rolestate.OfflineState{Prizes: map[int]int64{offlinePrizeLive: 14019}}
	sink.reset()
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeLive))
	if pl.roleState.LiveGrooves[5] != 14019 {
		t.Fatalf("历练 = %d（应 14019 毫）", pl.roleState.LiveGrooves[5])
	}
	notice := findOfflineCustom(t, sink, 1)
	if len(notice) != 4 || notice[2].text != "8055" || notice[3].i32 != 14 {
		t.Fatalf("应提示 m1 [1,1,8055,14]：%+v", notice)
	}
	inOrder(t, "领取历练", offlineFrameTags(t, pl, sink), "m1:8055", "m24", "m24:huodelilian", "LiveGroove_5")
}

func TestOfflineSettleThresholdAndRows(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 240, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{
		DownUnix: now.Add(30 * time.Minute).Unix(), // 不满门槛
		Points:   1234,
	}
	pl.roleState.Offline = off
	if s.offlineSettle(pl, now) {
		t.Fatal("不满 1 小时不应结算")
	}
	// 满 3 小时：修为 / 潜能 / 碎银 / 历练 ×3，打工钱一项。
	off.DownUnix = now.Add(-(3*time.Hour + time.Minute)).Unix()
	pl.roleState.JingMaiState.PowerLevel = 30
	if !s.offlineSettle(pl, now) {
		t.Fatal("满 3 小时应结算")
	}
	want := map[int]int64{
		offlinePrizeFaculty:  594 * 3,
		offlinePrizeHold:     415 * 3,
		offlinePrizeSuiYin:   5254 * 3,
		offlinePrizeLive:     1000 * 3, // 每小时 1 点（裁决），不按表的 LiveGroove 速率
		offlinePrizeJobMoney: 1234,
	}
	for id, amount := range want {
		if got := off.Prizes[id]; got != amount {
			t.Fatalf("prize %d = %d（应 %d）", id, got, amount)
		}
	}
	// 幂等：再次结算不折算。
	if s.offlineSettle(pl, now) {
		t.Fatal("待领未清不应重复折算")
	}
}

func TestOfflineSettleDailyAndAdventure(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 241, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{DownUnix: now.Add(-26 * time.Hour).Unix(), JobScene: 13}
	pl.roleState.Offline = off
	pl.roleState.JingMaiState.PowerLevel = 200
	s.offlineSettle(pl, now)
	if off.DailyPrize != 12195 {
		t.Fatalf("跨日当日奖励 = %d（应＝一小时碎银 12195）", off.DailyPrize)
	}
	if off.DailyDateUnix == 0 {
		t.Fatal("当日奖励应带日期")
	}
}

func TestOfflinePrizeClaim(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 242, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{DownUnix: now.Add(-2 * time.Hour).Unix(), Points: 4000, Douceur: 500}
	pl.roleState.Offline = off
	pl.roleState.JingMaiState.PowerLevel = 0
	if !s.offlineSettle(pl, now) {
		t.Fatal("应结算")
	}
	sink.reset()
	s.offlinePrizeList(pl, now)
	// 113 参数：date、offTime＝f64 小时、cnt、每项三元（抽验打工钱项存在）。
	values := findOfflineCustom(t, sink, serverCustomShowOfflinePrize)
	if values == nil {
		t.Fatal("应发 113")
	}
	if values[2].kind != 5 || values[2].f64 != 2 {
		t.Fatalf("offTime = %+v（应 f64 2 小时）", values[2])
	}
	facultyBefore := pl.roleState.Faculty
	moneyBefore := pl.roleState.Money
	liveBefore := grooveTotal(pl)
	// 领修为。
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeFaculty))
	if pl.roleState.Faculty != facultyBefore+409*2 {
		t.Fatalf("修为 = %d（应 +%d）", pl.roleState.Faculty, 409*2)
	}
	// 重复领：静默不重复。
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeFaculty))
	if pl.roleState.Faculty != facultyBefore+409*2 {
		t.Fatal("重复领不应再入账")
	}
	// 领打工钱：入碎银＋清累积。
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeJobMoney))
	if pl.roleState.Money != moneyBefore+4500 || off.Points != 0 || off.Douceur != 0 {
		t.Fatalf("打工钱入账异常: money=%d points=%d douceur=%d", pl.roleState.Money, off.Points, off.Douceur)
	}
	// 领历练：进槽。
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeLive))
	if grooveTotal(pl) <= liveBefore {
		t.Fatal("历练应进槽")
	}
}

// TestOfflinePrizeNotices 领取应答的文案（官服 新号记录6 §5.1）：修为 [10] 在资源批之后补
// m1 [1,'1012',N]；打坐调息 [9] 不入账、只回 m1 [1,'40069']。
func TestOfflinePrizeNotices(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 275, "born04")
	off := &rolestate.OfflineState{Prizes: map[int]int64{offlinePrizeFaculty: 100, offlinePrizeSit: 1}}
	pl.roleState.Offline = off
	sink.reset()
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeFaculty))
	values := findOfflineCustom(t, sink, 1)
	if pl.roleState.Faculty != 100 || values == nil || len(values) != 4 || values[2].text != "1012" ||
		values[3].kind != 2 || values[3].i32 != 100 {
		t.Fatalf("领修为该入账并回 m1 [1,'1012',100]：faculty=%d m1=%+v", pl.roleState.Faculty, values)
	}
	// 提示排在资源批（0x10 Faculty）之后。
	ops := opOf(sink.framesOf(t))
	if n := len(ops); n < 2 || ops[n-2] != 0x10 || ops[n-1] != 0x1E {
		t.Fatalf("修为领取的帧序应为 0x10 资源批 → m1 1012：% x", ops)
	}
	sink.reset()
	hp, mp := pl.roleState.HP, pl.roleState.MP
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeSit))
	values = findOfflineCustom(t, sink, 1)
	if pl.roleState.HP != hp || pl.roleState.MP != mp || values == nil || len(values) != 3 || values[2].text != "40069" {
		t.Fatalf("打坐调息不改档、只回 m1 [1,'40069']：%+v", values)
	}
	if _, pending := off.Prizes[offlinePrizeSit]; pending {
		t.Fatal("领取后该从待领集合摘掉")
	}
}

func TestOfflineDailyPrizeClaim(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 243, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{DownUnix: now.Add(-26 * time.Hour).Unix(), JobScene: 13}
	pl.roleState.Offline = off
	pl.roleState.JingMaiState.PowerLevel = 0
	s.offlineSettle(pl, now)
	money := pl.roleState.Money
	s.handleOfflineDailyPrize(pl)
	if pl.roleState.Money != money+383 {
		t.Fatalf("当日奖励 = %d（应 +383）", pl.roleState.Money-money)
	}
	if !off.DailyClaimed {
		t.Fatal("应标记已领")
	}
	// 再领：拒绝。
	money = pl.roleState.Money
	s.handleOfflineDailyPrize(pl)
	if pl.roleState.Money != money {
		t.Fatal("已领再领不应入账")
	}
}

func grooveTotal(pl *Player) int64 {
	total := int64(0)
	for i := 1; i <= grooveCount; i++ {
		total += int64(pl.roleState.LiveGrooves[i])
	}
	return total
}

// offlineInbound 构造单 int 参数的 C2S 消息（sitcrossMessage 同式）。
func offlineInbound(id int32, arg int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: id}, {Type: 2, Int32: arg},
	}}
}

func TestOfflineClaimedResetPerCycle(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 274, "born04")
	off := &rolestate.OfflineState{Prizes: map[int]int64{offlinePrizeFaculty: 100}}
	pl.roleState.Offline = off
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeFaculty))
	if pl.roleState.Faculty != 100 {
		t.Fatalf("第一期应入账: %d", pl.roleState.Faculty)
	}
	// 新周期：Claimed 清、同号可再领（否则上一周期的已领清单把新周期拒掉）。
	off.ResetCycle(1, 2)
	off.Prizes = map[int]int64{offlinePrizeFaculty: 50}
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeFaculty))
	if pl.roleState.Faculty != 150 {
		t.Fatalf("新周期同号应可领: %d", pl.roleState.Faculty)
	}
}
