package fssoloworld

// spy_test.go 门派刺探（spy.go；官服 新号记录6 §二）：菜单行与第三参 → 接任务簇 → 窃取成功 / 冷却 /
// 失手 / 没有目标 / 满额 → 没攒满不给交付 → 交付发奖（碎银、历练、道具、功绩点、活跃度、活动次数）。
// 掷面换成定值；冷却规则项在用例里调成 0。信物、寒鸦草、凭证、奖励包要数据根里有目录条目。

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const (
	spyTestLurk    = 0x0E00E502 // 场景里的潜伏 NPC
	spyTestLurkOwn = 0x2900
)

// propSig 单属性帧的记号（位号=值）。
func propSig(name string, value int64) string {
	return fmt.Sprintf("p%d=%d", clientdata.MustPlayerProperty(name).Index, value)
}

// withSpy 锦衣卫（场景号 5）里的一个在线玩家，脚边摆着一只潜伏 NPC。
func withSpy(t *testing.T) *companionFixture {
	t.Helper()
	f := withCompanion(t)
	f.pl.sceneID = 5
	pos := f.pl.roleState.Position
	cat := f.s.sceneNPCCatalog(companionScene)
	cat.spawns = append(cat.spawns, npcfeed.Spawn{ObjectID: spyTestLurk, OwnerID: spyTestLurkOwn, ConfigID: "lurknpc_jyw01",
		X: float32(pos[0]), Y: float32(pos[1]), Z: float32(pos[2]) + 2})
	for _, id := range []string{spyToken, spyHerb, spyVoucher, spyTargets[0].box} {
		if _, ok := f.s.itemCatalogOf().Lookup(id); !ok {
			t.Skipf("数据根的物品目录里没有 %s", id)
		}
	}
	prevGap, prevRoll, prevTouch, prevRaid := sceneSwitchGap, spyRoll, spyTouchCooldown, spyRaidCooldown
	sceneSwitchGap = 5 * time.Millisecond
	spyRoll = func(int) bool { return true }
	spyTouchCooldown, spyRaidCooldown = 0, 0
	t.Cleanup(func() {
		sceneSwitchGap, spyRoll, spyTouchCooldown, spyRaidCooldown = prevGap, prevRoll, prevTouch, prevRaid
		cat.spawns = cat.spawns[:len(cat.spawns)-1]
		drainSceneSwitch(f.pl)
	})
	return f
}

func spySelect(pl *Player, objectID, ownerID uint32) {
	pl.combat.mu.Lock()
	pl.combat.selected = uint64(objectID) | uint64(ownerID)<<32
	pl.combat.mu.Unlock()
}

func spyUse(t *testing.T, f *companionFixture, skill string) {
	t.Helper()
	teamSend(t, f.s, f.pl, clientCustomInteractSkill, entergen.CustomInt(9), entergen.CustomFloat64(0), entergen.CustomString(skill))
}

func TestSpyMenuRows(t *testing.T) {
	f := withSpy(t)
	rows := f.s.spyMenuServices("ctnpc_jyw")
	if len(rows) != 3 || rows[0].funcID != 10005 || rows[0].textArg != "scene_school01" || rows[1].funcID != 105 || rows[2].funcID != 106 {
		t.Fatalf("锦衣卫内应的菜单行: %+v", rows)
	}
	if rows = f.s.spyMenuServices("ctnpc_gb"); rows[0].funcID != 10006 || rows[0].textArg != "scene_school02" {
		t.Fatalf("丐帮内应的菜单行: %+v", rows)
	}
	if rows = f.s.spyMenuServices("spynpc_shenjihui"); len(rows) != 3 || rows[0].funcID != spyTurnIn || rows[0].textArg != "" {
		t.Fatalf("情报人的菜单行: %+v", rows)
	}
	if f.s.spyMenuServices("lurknpc_jyw01") != nil {
		t.Fatal("别的 NPC 不该有刺探行")
	}
	frames, err := npcCinematicTalkMenu(spyTestLurk, spyTestLurkOwn, "ctnpc_jyw", f.s.spyMenuServices("ctnpc_jyw"), nil, false)
	if err != nil {
		t.Fatalf("菜单帧: %v", err)
	}
	actOrder(t, frames, "m4()", "m5(task_ctnpc_jyw)", "m6(10005,80013,scene_school01)", "m6(105,tvt_YDct_000)",
		"m6(106,tvt_YDct_001)", "m6(600000000,ui_exit)")
}

func TestSpyAccept(t *testing.T) {
	f := withSpy(t)
	f.pl.sceneID = 14 // 不在目标门派场景
	f.s.spyAccept(f.pl, &spyTargets[0])
	if got := f.take(); f.pl.spy != nil || len(got) != 0 {
		t.Fatalf("不在目标门派场景不该接：%s", strings.Join(sigsOf(got), " | "))
	}
	f.pl.sceneID = 5
	f.s.spyAccept(f.pl, &spyTargets[0])
	run := f.pl.spy
	if run == nil || bagCount(&f.pl.roleState, spyToken) != 1 {
		t.Fatalf("该开一场刺探并发信物：run=%+v", run)
	}
	sent := f.take()
	actOrder(t, sent, "m8()", "m8()", "m368(1,690,@tvt_skill_toudao,60@", propSig("BindStatus", 1), "m1(2,81007,pry_item)",
		propSig("SpySceneId", 5), propSig("InteractCount", 10), "m1(2,81010,school_jinyiwei,0)", "r11/101/1",
		propSig("InteractStatus", 0), "m368(5,0,1)", propSig("LastGenSceneID", 5), "0C")
	// 信物行是任务页（线缆视图 125）；在跑时再选一次不受理。
	if run.tokenView != 125 {
		t.Fatalf("信物该在任务页 125，实际 %d", run.tokenView)
	}
	f.s.spyAccept(f.pl, &spyTargets[1])
	if got := f.take(); f.pl.spy != run || len(got) != 0 {
		t.Fatalf("在跑时再接不该受理：%s", strings.Join(sigsOf(got), " | "))
	}
	// 同场景重进（reentryReady）：重入的物理流把 InteractStatus 拨回 -1，追踪行随记录表重放
	//（官服 683.552 重进后表重建 → 行 1 还是刺探），刺探态和 m368 [10,0] 在重入簇里补回（689.308）。
	drainSceneSwitch(f.pl)
	f.take()
	f.s.reentryReady(f.pl, &sceneSwitchState{source: "spy test"})
	reentered := f.take()
	actOrder(t, reentered, propSig("InteractStatus", -1), "r11/101/1", "m368(10,0)", propSig("InteractStatus", 0))
	for _, frame := range reentered {
		if frame[0] == 0x11 && binary.LittleEndian.Uint16(frame[10:12]) == recordInteractTrace {
			if got := recordRowCells(t, frame); got[2] != "6,81022;6,school_jinyiwei;6,0/10;" {
				t.Fatalf("重放的追踪行: %v", got)
			}
		}
	}
	// 有破绽值时重入簇把这一位也补回来。
	f.pl.spy.flaw = 40
	f.s.reentryReady(f.pl, &sceneSwitchState{source: "spy test"})
	actOrder(t, f.take(), "m368(10,40)", propSig("OfflineInteractStatus", 40), propSig("InteractStatus", 0))
	f.pl.spy.flaw = 0
}

// TestSpyMenuSelectRoute 菜单回执走真实路由（官服 683.431 接、2397.7 预览、2398 交付）：接任务行受理、
// 了解行不受理；情报人 501 开确认窗；确认窗的 502 菜单里没有行、也认；别的菜单里的 502 不认。
func TestSpyMenuSelectRoute(t *testing.T) {
	f := withSpy(t)
	accept := &npcActiveMenu{objectID: spyTestLurk, ownerID: spyTestLurkOwn, services: f.s.spyMenuServices("ctnpc_jyw")}
	if f.s.spyMenuSelect(f.pl, accept, 105) {
		t.Fatal("了解行不该当刺探受理")
	}
	if !f.s.spyMenuSelect(f.pl, accept, 10005) || f.pl.spy == nil {
		t.Fatal("接任务行该受理")
	}
	drainSceneSwitch(f.pl)
	f.take()
	f.pl.spy.intel = spyIntelCap
	turnIn := &npcActiveMenu{objectID: spyTestLurk, ownerID: spyTestLurkOwn, services: f.s.spyMenuServices(spyTurnInNpc)}
	if !f.s.spyMenuSelect(f.pl, turnIn, spyTurnIn) {
		t.Fatal("情报人的 501 该受理")
	}
	actOrder(t, f.take(), "m309(2,E00E502/2900,502,80019,80017,@50000,")
	if !f.s.spyMenuSelect(f.pl, turnIn, spyTurnInOK) || f.pl.spy != nil {
		t.Fatal("确认窗的 502 该交付")
	}
	actOrder(t, f.take(), "m1(1,1303,50000)")
	other := &npcActiveMenu{objectID: spyTestLurk, ownerID: spyTestLurkOwn, services: []npcService{{funcID: 502, textID: "x"}}}
	if f.s.spyMenuSelect(f.pl, other, spyTurnInOK) {
		t.Fatal("不是情报人菜单的 502 不该受理")
	}
}

func TestSpySteal(t *testing.T) {
	f := withSpy(t)
	f.s.spyAccept(f.pl, &spyTargets[0])
	f.take()
	run := f.pl.spy
	// 没选目标 / 选的不是潜伏 NPC：不受理。
	spyUse(t, f, spySkillRaid)
	spySelect(f.pl, spyTestLurk+1, spyTestLurkOwn)
	spyUse(t, f, spySkillRaid)
	if got := f.take(); run.intel != 0 || len(got) != 0 {
		t.Fatalf("没有可用目标不该得手：%s", strings.Join(sigsOf(got), " | "))
	}
	spySelect(f.pl, spyTestLurk, spyTestLurkOwn)
	spyUse(t, f, spySkillTouch)
	if run.intel != 1 {
		t.Fatalf("妙手空空该得 1 份，实际 %d", run.intel)
	}
	sent := f.take()
	actOrder(t, sent, fmt.Sprintf("r11/%d/0", recordInteractList), "m1(20,81029,9)", "r13/101/1", "m1(20,80072,1)", "m368(9,tvt_skill_toudao)")
	// 情报行挂在信物行上（target=1，对象＝视图 / 行号），格值＝目标对象。
	for _, frame := range sent {
		if frame[0] != 0x11 || binary.LittleEndian.Uint16(frame[10:12]) != recordInteractList {
			continue
		}
		packed := int64(uint64(spyTestLurk) | uint64(spyTestLurkOwn)<<32)
		if frame[1] != 1 || binary.LittleEndian.Uint32(frame[2:6]) != run.tokenView ||
			binary.LittleEndian.Uint32(frame[6:10]) != run.tokenSlot || binary.LittleEndian.Uint64(frame[16:24]) != uint64(packed) {
			t.Fatalf("情报行不对: % x", frame)
		}
	}
	// 冷却中只回 80077。
	spyTouchCooldown = time.Minute
	spyUse(t, f, spySkillTouch)
	actOrder(t, f.take(), "m1(20,80077)")
	// 背后突袭 3 份。
	spyUse(t, f, spySkillRaid)
	if run.intel != 4 {
		t.Fatalf("背后突袭该得 3 份，实际 %d", run.intel)
	}
	actOrder(t, f.take(), "m1(20,81029,6)", "r13/101/1", "m1(20,80074)", "m368(9,tvt_skill_touxi)")
	// 失手：破绽值 +20。
	spyRoll = func(int) bool { return false }
	spyUse(t, f, spySkillRaid)
	if run.intel != 4 || run.flaw != 20 {
		t.Fatalf("失手不该得情报、破绽该 +20：intel=%d flaw=%d", run.intel, run.flaw)
	}
	actOrder(t, f.take(), "m368(10,20)", propSig("OfflineInteractStatus", 20), "m1(20,80069)", "m368(9,tvt_skill_touxi)")
	// 满额：81030，追踪行删了再加（可以回去领奖）。
	spyRoll = func(int) bool { return true }
	run.intel = spyIntelCap - 1
	spyUse(t, f, spySkillRaid)
	if run.intel != spyIntelCap {
		t.Fatalf("该停在 %d 份，实际 %d", spyIntelCap, run.intel)
	}
	sent = f.take()
	actOrder(t, sent, "m1(2,81030)", "r12/101/1", "r11/101/1", "m1(20,80074)")
	for _, frame := range sent {
		if frame[0] == 0x11 && binary.LittleEndian.Uint16(frame[10:12]) == recordInteractTrace {
			if got := recordRowCells(t, frame); got[1] != "1" || got[2] != "6,81028;" {
				t.Fatalf("满额的追踪行: %v", got)
			}
		}
	}
}

func TestSpyTurnIn(t *testing.T) {
	f := withSpy(t)
	// 没接、没攒满：情报人菜单 501 不回窗，502 不发奖。
	f.s.spyPreview(f.pl, 1, 1)
	f.s.spyTurnInNow(f.pl)
	f.s.spyAccept(f.pl, &spyTargets[0])
	f.take()
	f.s.spyPreview(f.pl, 1, 1)
	f.s.spyTurnInNow(f.pl)
	if got := f.take(); f.pl.spy == nil || f.pl.spy.intel != 0 || len(got) != 0 {
		t.Fatalf("没攒满不该交付：%s", strings.Join(sigsOf(got), " | "))
	}
	f.pl.spy.intel = spyIntelCap
	f.s.spyPreview(f.pl, 0x1234, 0x5678)
	actOrder(t, f.take(), "m309(2,1234/5678,502,80019,80017,@50000,")
	money := f.pl.roleState.Money
	f.s.spyTurnInNow(f.pl)
	st := &f.pl.roleState
	// 凭证是点数类物品：进保管箱（ItemPointRec），不占背包（itempoint.go）。
	if st.Money != money+int64(spyRewardCoin) || bagCount(st, spyHerb) != spyHerbCount || bagCount(st, spyVoucher) != 0 ||
		itemPointCount(st, spyVoucher) != spyVoucherCount || bagCount(st, spyTargets[0].box) != 1 || bagCount(st, spyToken) != 0 {
		t.Fatalf("交付奖励不对：碎银 +%d 寒鸦草 %d 凭证（背包）%d 凭证（保管箱）%d 奖励包 %d 信物 %d", st.Money-money,
			bagCount(st, spyHerb), bagCount(st, spyVoucher), itemPointCount(st, spyVoucher), bagCount(st, spyTargets[0].box), bagCount(st, spyToken))
	}
	if st.ContributionScore != spyContribution || st.WeekActivityValue != spyActivityValue || st.DayActivityValue != spyActivityValue ||
		len(st.ActivityDone) != 1 || st.ActivityDone[0] != (rolestate.ActivityCount{ID: spyActivityID, Count: 1}) {
		t.Fatalf("功绩点 / 活跃度 / 活动次数不对：%+v", st.ActivityDone)
	}
	actOrder(t, f.take(), "m8()", "m8()", propSig("BindStatus", 1),
		fmt.Sprintf("r11/%d/0", entergen.RecordItemPoint), "m1(2,sys_inc_item_point,item_honor_school14,2)",
		"m1(1,9645,item_honor_school14,2)", "m1(1,9645,growitem_1,20)",
		propSig("CapitalType1", 50000), "m1(1,1303,50000)", "m1(1,8055,160)", "m1(2,sys_spy_prizeexitem_get,box_lzy_citan_01_010)",
		"m1(2,9697,pry_item,1)", propSig("OfflineInteractStatus", 0), fmt.Sprintf("r11/%d/0", entergen.RecordActivityComplite),
		propSig("WeekActivityValue", int64(spyActivityValue)), propSig("DayActivityValue", int64(spyActivityValue)),
		propSig("ContributionScore", int64(spyContribution)), "m1(2,sys_info_common_inc_prop,sys_info_common_inc_prop_ContributionScore,2)",
		propSig("InteractStatus", -1), "m368(5,0,0)", propSig("InteractCount1", 1), "r12/101/1")
	if f.pl.spy != nil {
		t.Fatal("交付后这一趟该结束")
	}
	// 再来一轮：信物已交回要重发；活动次数走逐格。（夹具里人其实站在成都，重进后场景号被拨回 17，先拨回 5。）
	f.pl.sceneID = 5
	f.s.spyAccept(f.pl, &spyTargets[0])
	if f.pl.spy == nil {
		t.Fatal("交付后该能再接")
	}
	f.take()
	f.pl.spy.intel = spyIntelCap
	f.s.spyTurnInNow(f.pl)
	if st.ActivityDone[0].Count != 2 || bagCount(st, spyToken) != 0 {
		t.Fatalf("第二次交付：活动次数 %+v 信物 %d", st.ActivityDone, bagCount(st, spyToken))
	}
	actOrder(t, f.take(), fmt.Sprintf("r13/%d/0", entergen.RecordActivityComplite))
}

// TestSpyTurnInBagFull 奖励包放不下背包：这一趟不收（刺探还在、什么都没发、零帧）；腾出格子后照常交付。
func TestSpyTurnInBagFull(t *testing.T) {
	f := withSpy(t)
	f.s.spyAccept(f.pl, &spyTargets[0])
	f.take()
	f.pl.spy.intel = spyIntelCap
	box, _ := f.s.itemCatalogOf().Lookup(spyTargets[0].box)
	st := &f.pl.roleState
	before, money := st.BagItems, st.Money
	fillBagView(st, box.ViewID)
	f.s.spyTurnInNow(f.pl)
	if f.pl.spy == nil || st.Money != money || bagCount(st, spyTargets[0].box) != 0 {
		t.Fatalf("包放不下不该收：刺探=%v 碎银 +%d 包 %d", f.pl.spy != nil, st.Money-money, bagCount(st, spyTargets[0].box))
	}
	if got := f.take(); len(got) != 0 {
		t.Fatalf("包放不下该零帧：%s", strings.Join(sigsOf(got), " | "))
	}
	st.BagItems = before
	f.s.spyTurnInNow(f.pl)
	if f.pl.spy != nil || bagCount(st, spyTargets[0].box) != 1 || st.Money != money+int64(spyRewardCoin) {
		t.Fatalf("腾出格子该照常交付：刺探=%v 包 %d 碎银 +%d", f.pl.spy != nil, bagCount(st, spyTargets[0].box), st.Money-money)
	}
	f.take()
}
