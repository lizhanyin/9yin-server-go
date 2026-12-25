package fssoloworld

// spy.go 门派刺探（设计：docs/combat/刺探天气战设计书.md §二；官服依据：
// docs/official/新号记录6与7刺探天气战三盟战果团购龙门客栈抓包定版.md §二）。
//
//	目标门派的内应 NPC（ctnpc_*）菜单「刺探 <门派>」（功能号 10000＋场景号）→ 发信物、同场景重进
//	C2S m302 [9, d:0, 技能键]：对选中的目标用妙手空空 / 背后突袭攒情报（上限 10 份）
//	回本门派情报人（spynpc_*）菜单 501 → m309 确认窗 → 502 交付发奖
//
// 官服的窃取目标是目标门派场景里的离线玩家；本服取选中的玩家类对象（机器人 / 离线化身 /
// 其他玩家），场景里没有时回落到潜伏 NPC（lurknpc_*，tvt_config 门派刺探 Step 0）。
// 不做：偷天换日、被发现后的追捕、背后突袭的打晕、每日次数、保管箱（凭证留背包，兑换链
// 直接从背包扣）、状态落档（下线即丢；信物留在包里，下次接任务复用）。

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	spyInteract     int32 = 0   // m368 [5, 玩法号, 开关] 的门派刺探（运镖 5、遁入永夜 175；InteractStatus 同号）
	spyTurnIn       int32 = 501 // 情报人菜单「查看刺探成功奖励兑换信息」
	spyTurnInOK     int32 = 502 // m309 确认窗「兑换刺探成功奖励」按钮的回执号
	spyToken              = "pry_item"
	spySkillTouch         = "tvt_skill_toudao" // 妙手空空
	spySkillRaid          = "tvt_skill_touxi"  // 背后突袭
	spyTurnInNpc          = "spynpc_shenjihui" // 巫墟情报人周胜
	spyHerb               = "growitem_1"       // 寒鸦草
	spyVoucher            = "item_honor_school14"
	spyHerbCount          = 20
	spyVoucherCount       = 2
	// 官服 m309 确认窗的奖励串（抓包 §2.4）：第 0 位碎银、第 10–11 位道具与数量、第 21 位历练毫。
	spyRewardText = "50000,0,0,0,0,0,0,0,0,0,growitem_1,20,0,0,0,0,0,0,0,99,160000,0,0"

	// m368 [1,690,…] 交互玩法配置：每条玩法一段「0;0;玩法号;…;开放时段;星期;技能,冷却秒,目标类,动作」。
	// 官服一次推 230 段，这里只推门派刺探与师门巡逻两段（其余是别的玩法）。
	spyInteractHours  = ",00:00-24:00,1,00:00-24:00,2,00:00-24:00,3,00:00-24:00,4,00:00-24:00,5,00:00-24:00,6,00:00-24:00;0,1,2,3,4,5,6;"
	spyInteractSpy    = "0;0;5;0;0" + spyInteractHours + "tvt_skill_toudao,60,6,interact383#tvt_skill_touxi,180,6,tzcq_04#tvt_skill_gangrao,120,6,interact390"
	spyInteractPatrol = "0;0;20;0;0" + spyInteractHours + "tvt_skill_soucha,60,10,interact384#tvt_skill_kengdiesc,180,10,interact384"
)

var (
	spyTouchCooldown = rule.Duration("Spy", "Touch", "CooldownMS", 60*time.Second, "妙手空空的冷却（官服技能表 60 秒）")
	spyTouchRate     = rule.Int("Spy", "Touch", "SuccessPercent", 75, "妙手空空的命中率（百分数；官服样本 4 次 2 不中，真值没解）")
	spyTouchIntel    = rule.Int("Spy", "Touch", "Intel", 1, "妙手空空得几份情报（官服 80072「获得1份情报」）")
	spyRaidCooldown  = rule.Duration("Spy", "Raid", "CooldownMS", 180*time.Second, "背后突袭的冷却（官服技能表 180 秒）")
	spyRaidIntel     = rule.Int("Spy", "Raid", "Intel", 3, "背后突袭得几份情报（官服 80074「打晕对方获得3份情报」）")
	spyRange         = rule.Float("Spy", "Steal", "Range", 10, "离窃取目标多远内能用（官服距离没解）")
	spyIntelCap      = rule.Int("Spy", "Steal", "IntelCap", 10, "情报上限（官服信物行 InteractCount=10）")
	spyFlawAdd       = rule.Int32("Spy", "Steal", "FlawAdd", 20, "失手加多少破绽值（官服 80069「破绽值增加20」）")
	spyRewardCoin    = rule.Int("Spy", "Reward", "Coin", 50000, "交付奖励碎银（官服 m1 1303）")
	spyRewardLive    = rule.Int("Spy", "Reward", "LivePoints", 160, "交付奖励历练点数（官服 m1 8055；槽满只回 8050）")
	spyContribution  = rule.Int32("Spy", "Reward", "Contribution", 2, "交付加几点功绩点（官服 sys_info_common_inc_prop）")
	spyActivityValue = rule.Int32("Spy", "Reward", "ActivityValue", 5, "交付加几点周 / 日活跃度（官服 270→275、90→95）")
	spyActivityID    = rule.Int32("Spy", "Reward", "ActivityID", 5, "这项活动在 ActivityCompliteRec 里的活动号（官服行 [5,1]）")

	recordInteractList = uint16(clientdata.MustRecordIndexByName("InteractList"))

	// spyRoll 命中掷面（百分数）。测试缝。
	spyRoll = func(percent int) bool { return rand.Intn(100) < percent }
)

// spyTarget 一个可以刺探的门派：内应 NPC 摆在目标门派场景里（官服锦衣卫葛大军、丐帮尹晨光）。
// 奖励包号＝目标门派（box_lzy_citan_<门派号>_010，开出的内功突破要诀也是目标门派的）。
type spyTarget struct {
	npc               string // 内应 NPC 配置号
	sceneID           int32  // scenes.ini 场景号（锦衣卫 5、丐帮 6）
	sceneName, school string // 文案键：80013「刺探 {场景}」、81022「在{门派}获取{N}份情报」
	box               string // 交付奖励包
}

var spyTargets = []spyTarget{
	{npc: "ctnpc_jyw", sceneID: 5, sceneName: "scene_school01", school: "school_jinyiwei", box: "box_lzy_citan_01_010"},
	{npc: "ctnpc_gb", sceneID: 6, sceneName: "scene_school02", school: "school_gaibang", box: "box_lzy_citan_02_010"},
}

// spyRun 一次刺探，挂在 Player.spy 上；只在事件循环上读写。
type spyRun struct {
	target               spyTarget
	intel                int                  // 已取份数
	flaw                 int32                // 破绽值（失手累加）
	used                 map[string]time.Time // 技能上次使用时刻
	tokenView, tokenSlot uint32               // 信物所在背包行（线缆视图号、行号）
	listed               int                  // InteractList 已加的行数
}

// ---- 菜单 ----

// spyMenuServices 内应 NPC 根菜单（官服 682.147：刺探行带场景名第三参 + 两条了解行）与情报人
// 根菜单（官服 2397.7：查看奖励 + 两条了解行）。了解行（105 / 106）官服没点过，落兜底关窗留痕。
func (s *Server) spyMenuServices(configID string) []npcService {
	info := []npcService{
		{mark: npcMarkSpy, label: "我想了解江湖刺探详情", funcID: 105, textID: "tvt_YDct_000"},
		{mark: npcMarkSpy, label: "我想了解师门巡逻详情", funcID: 106, textID: "tvt_YDct_001"},
	}
	for _, t := range spyTargets {
		if strings.EqualFold(configID, t.npc) {
			return append([]npcService{{mark: npcMarkSpy, label: "刺探", funcID: 10000 + t.sceneID, textID: "80013", textArg: t.sceneName}}, info...)
		}
	}
	if strings.EqualFold(configID, spyTurnInNpc) {
		return append([]npcService{{mark: npcMarkSpy, label: "查看刺探成功奖励兑换信息", funcID: spyTurnIn, textID: "80015"}}, info...)
	}
	return nil
}

// spyMenuSelect 刺探行的回执：接任务（功能号 10000＋场景号）、情报人 501 预览 / 502 交付。
// 502 是 m309 确认窗自己的回执号（官服 2397.7 开窗 → 2398 `0x07 [周胜, 502]`），菜单里没有这一行：
// 认的是情报人菜单（501 行）还开着。两条了解行（105 / 106）不受理，落后面的兜底。
func (s *Server) spyMenuSelect(pl *Player, menu *npcActiveMenu, funcID int32) bool {
	npcMenuMu.Lock()
	has := func(id int32) bool {
		return slices.ContainsFunc(menu.services, func(svc npcService) bool { return svc.mark == npcMarkSpy && svc.funcID == id })
	}
	mine := (funcID == spyTurnIn || funcID == spyTurnInOK) && has(spyTurnIn)
	for i := range spyTargets {
		if funcID == 10000+spyTargets[i].sceneID {
			mine = mine || has(funcID)
		}
	}
	objectID, ownerID := menu.objectID, menu.ownerID
	npcMenuMu.Unlock()
	if !mine {
		return false
	}
	switch funcID {
	case spyTurnIn:
		s.spyPreview(pl, objectID, ownerID)
	case spyTurnInOK:
		s.spyTurnInNow(pl)
	default:
		for i := range spyTargets {
			if funcID == 10000+spyTargets[i].sceneID {
				s.spyAccept(pl, &spyTargets[i])
			}
		}
	}
	return true
}

// ---- 接任务 ----

// spyAccept 选「刺探 <门派>」：发信物、开刺探状态、同场景重进（官服 683.431–683.552）。官服没有
// 拒绝样本：在跑、不在目标门派场景、大雾那一场还在只留痕（刺探和天气战共用 InteractStatus）；
// 信物放不下回背包满提示。
func (s *Server) spyAccept(pl *Player, t *spyTarget) {
	if pl.spy != nil || pl.sceneID != int(t.sceneID) || pl.weatherWar != nil {
		s.trace("spy: 现在不能接（在跑 %t 场景 %d/%d）client=%d", pl.spy != nil, pl.sceneID, t.sceneID, pl.Conn1)
		return
	}
	run := &spyRun{target: *t, used: map[string]time.Time{}}
	if !s.spyTokenArm(pl, run) {
		return
	}
	s.closeNPCTalk(pl)
	s.clearNPCMenu(pl)
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(1), entergen.CustomInt(690),
		entergen.CustomString(spyInteractSpy), entergen.CustomString(spyInteractPatrol)))
	// 信物行属性（官服三条 0x10 视图行帧，81007 夹在第一条与第二条之间：683.485 #14634–#14638）。
	tokenProp := func(name string, value int32) {
		s.activityOne(pl)(entergen.ObjectPropertyFrame(run.tokenView, run.tokenSlot, 1,
			[]entergen.IndexedProperty{entergen.NamedProperty(name, entergen.Int32Value(value))}))
	}
	tokenProp("BindStatus", 1)
	s.teamTip(pl, 2, "81007", entergen.CustomString(spyToken))
	tokenProp("SpySceneId", t.sceneID)
	tokenProp("InteractCount", int32(spyIntelCap))
	s.teamTip(pl, 2, "81010", entergen.CustomString(t.school), entergen.CustomInt(0))
	id := pl.wireIdent()
	s.activityOne(pl)(entergen.RecordAddRowTargetFrame(0, id.objectID, id.ownerID, recordInteractTrace, 1, spyTraceCells(run)))
	s.activityProp(pl, "InteractStatus", entergen.Int64Value(int64(spyInteract)))
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(5), entergen.CustomInt(spyInteract), entergen.CustomInt(1)))
	pl.spy = run
	s.activityProp(pl, "LastGenSceneID", entergen.Int32Value(t.sceneID))
	s.trace("spy: 接 %s（信物行 %d/%d）client=%d", t.school, run.tokenView, run.tokenSlot, pl.Conn1)
	s.reenterScene(pl, "spy accept")
}

// spyTokenArm 信物入包（包里已有就复用），记下它所在的行。
func (s *Server) spyTokenArm(pl *Player, run *spyRun) bool {
	st := &pl.roleState
	find := func() bool {
		for i := len(st.BagItems) - 1; i >= 0; i-- {
			if strings.EqualFold(st.BagItems[i].ConfigID, spyToken) {
				run.tokenView = uint32(entergen.BagViewOf(st.BagItems[i].ViewID))
				run.tokenSlot = uint32(st.BagItems[i].Slot)
				return true
			}
		}
		return false
	}
	if find() {
		return true
	}
	if !s.grantItemUnits(pl, spyToken, 1, "spy token", func(row rolestate.BagItem, configID string) {
		s.pushBagRow(pl, row, configID)
	}) || !find() {
		s.sendLootBagFull(pl)
		s.trace("spy: 信物放不进背包 client=%d", pl.Conn1)
		return false
	}
	return true
}

// spyTrace 追踪行 1 的状态 / 参数串 / 尾值：没满是 [0, 参数串, 0]（81022「在{门派}获取{N}份情报」的
// 参数），满额是 [1,'6,81028;',1]（官服 1192.035）。
func spyTrace(run *spyRun) (state int32, text string, tail int32) {
	if run.intel >= spyIntelCap {
		return 1, "6,81028;", 1
	}
	return 0, fmt.Sprintf("6,81022;6,%s;6,%d/%d;", run.target.school, run.intel, spyIntelCap), 0
}

// spyTraceCells 追踪行 1 的四格（首格是玩法号 0）。
func spyTraceCells(run *spyRun) []entergen.RecordCell {
	state, text, tail := spyTrace(run)
	return []entergen.RecordCell{entergen.RecordInt(0), entergen.RecordInt(uint32(state)), entergen.RecordString(text), entergen.RecordInt(uint32(tail))}
}

// interactTraceRowsOf 「江湖助力」追踪表里在途的行：刺探的行 1。切图重入（含接任务后的同场景重进）
// 随记录表整表重放——官服 683.552 是 0x14 重建 → 行 0 / 行 1。
func interactTraceRowsOf(pl *Player) []entergen.InteractTraceRow {
	if run := pl.spy; run != nil {
		state, text, tail := spyTrace(run)
		return []entergen.InteractTraceRow{{Row: 1, State: state, Text: text, Tail: tail}}
	}
	return nil
}

// spyEnterPush 切图重入后的刺探态补推：重入的登录物理流把 InteractStatus 拨回 -1
// （entergen/physics.go），官服的重进不复位这一位（新号记录6 683.552 重进之后直到交付都没有
// InteractStatus 帧）——接任务后的同场景重进正是这一条，不拨回来客户端就不在刺探态。
// 官服重进后的就绪簇里还有一条 m368 [10, 破绽值]（689.308；之后 1227 / 2044 / 2250 秒按现值再推）。
// 信物行属性与 InteractList 行挂在背包视图上，视图不随 0x0C 重建，不用重推。返回帧数。
func (s *Server) spyEnterPush(pl *Player) int {
	run := pl.spy
	if run == nil {
		return 0
	}
	sent := 2
	s.activityOne(pl)(spyFlawMessage(run.flaw))
	if run.flaw != 0 { // 玩家对象随 0x0C 重建：破绽值不是 0 才补（官服只在变化时推这一位）
		s.activityProp(pl, "OfflineInteractStatus", entergen.Int32Value(run.flaw))
		sent++
	}
	s.activityProp(pl, "InteractStatus", entergen.Int64Value(int64(spyInteract)))
	return sent
}

// spyFlawMessage m368 [10, 破绽值]。
func spyFlawMessage(flaw int32) ([]byte, error) {
	return entergen.CustomMessageFrame(368, entergen.CustomInt(10), entergen.CustomInt(flaw))
}

// ---- 窃取 ----

// handleSpySkill m302 [9, d:0, 技能键]：对当前选中的目标用一次刺探技能（官服 748.591 成功 /
// 1002.169 失手）。冷却中 80077；没有可用目标只留痕（官服没有这种样本）。
func (s *Server) handleSpySkill(pl *Player, message entergen.CustomInbound) {
	run := pl.spy
	if run == nil || len(message.Values) < 4 {
		return
	}
	skill := message.Values[3].Text
	var cooldown time.Duration
	var gain, rate int
	switch skill {
	case spySkillTouch:
		cooldown, gain, rate = spyTouchCooldown, spyTouchIntel, spyTouchRate
	case spySkillRaid:
		cooldown, gain, rate = spyRaidCooldown, spyRaidIntel, 100
	default:
		return // 偷天换日没做
	}
	now := time.Now()
	if last, used := run.used[skill]; used && now.Sub(last) < cooldown {
		s.teamTip(pl, 20, "80077")
		return
	}
	target, ok := s.spyTargetOf(pl)
	if !ok || run.intel >= spyIntelCap {
		s.trace("spy: 没有可用目标 client=%d", pl.Conn1)
		return
	}
	run.used[skill] = now
	id := pl.wireIdent()
	if spyRoll(rate) {
		gain = min(gain, spyIntelCap-run.intel)
		run.intel += gain
		for i := 0; i < gain; i++ {
			s.activityOne(pl)(entergen.RecordAddRowTargetFrame(1, run.tokenView, run.tokenSlot, recordInteractList, uint16(run.listed),
				[]entergen.RecordCell{{Int64: &target}}))
			run.listed++
		}
		if run.intel >= spyIntelCap { // 官服满额（1192.035）：81030 + 追踪行删了再加
			s.teamTip(pl, 2, "81030")
			s.sendToClient(pl, entergen.RecordDelRowTargetFrame(0, id.objectID, id.ownerID, recordInteractTrace, 1))
			s.activityOne(pl)(entergen.RecordAddRowTargetFrame(0, id.objectID, id.ownerID, recordInteractTrace, 1, spyTraceCells(run)))
		} else {
			s.teamTip(pl, 20, "81029", entergen.CustomInt(int32(spyIntelCap-run.intel)))
			_, text, _ := spyTrace(run) // 官服只逐格写 c2（参数串）
			s.activityOne(pl)(entergen.RecordGridTargetFrame(0, id.objectID, id.ownerID, recordInteractTrace, 1,
				entergen.GridString(2, text)))
		}
		if skill == spySkillTouch {
			s.teamTip(pl, 20, "80072", entergen.CustomInt(int32(gain)))
		} else {
			s.teamTip(pl, 20, "80074")
		}
	} else {
		run.flaw += spyFlawAdd
		s.activityOne(pl)(spyFlawMessage(run.flaw))
		s.activityProp(pl, "OfflineInteractStatus", entergen.Int32Value(run.flaw))
		s.teamTip(pl, 20, "80069")
	}
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(9), entergen.CustomString(skill)))
	s.sendRoleSave(pl)
}

// spyTargetOf 当前选中的对象能不能当窃取目标：同场景、距离内的玩家类对象（机器人 / 离线化身 /
// 其他玩家），或潜伏 NPC。返回线缆对象值（obj | own<<32）。
func (s *Server) spyTargetOf(pl *Player) (int64, bool) {
	pl.combat.mu.Lock()
	selected := pl.combat.selected
	pl.combat.mu.Unlock()
	objectID, ownerID := uint32(selected), uint32(selected>>32)
	if objectID == 0 {
		return 0, false
	}
	scene := playerScene(pl)
	x, z := pl.roleState.Position[0], pl.roleState.Position[2]
	packed := int64(uint64(objectID) | uint64(ownerID)<<32)
	for _, other := range append(s.players.Snapshot(), s.shadowSnapshot()...) {
		if other == pl || playerScene(other) != scene || other.wireIdent() != (wireIdent{objectID, ownerID}) {
			continue
		}
		return packed, dist2D(x, z, other.roleState.Position[0], other.roleState.Position[2]) <= spyRange
	}
	spawn, ok := s.findNPCSpawn(scene, objectID)
	if !ok || spawn.OwnerID != ownerID || !strings.HasPrefix(strings.ToLower(spawn.ConfigID), "lurknpc_") {
		return 0, false
	}
	return packed, dist2D(x, z, float64(spawn.X), float64(spawn.Z)) <= spyRange
}

// ---- 交付 ----

// spyPreview 情报人菜单 501：回确认窗 m309 [2, NPC, 502, 标题, 按钮文案, 奖励串]（官服 2397.7）。
// 没攒满只留痕（官服没有不满额交付的样本）。
func (s *Server) spyPreview(pl *Player, objectID, ownerID uint32) {
	if pl.spy == nil || pl.spy.intel < spyIntelCap {
		s.trace("spy: 没攒满不能交付 client=%d", pl.Conn1)
		return
	}
	s.activityOne(pl)(entergen.CustomMessageFrame(309, entergen.CustomInt(2), entergen.CustomObject(objectID, ownerID),
		entergen.CustomInt(spyTurnInOK), entergen.CustomString("80019"), entergen.CustomString("80017"),
		entergen.CustomString(spyRewardText)))
}

// spyTurnInNow 确认窗的 502：交付发奖（官服 2398–2404）。奖励放不下背包时先不收，腾出格子再点。
func (s *Server) spyTurnInNow(pl *Player) {
	run := pl.spy
	if run == nil || run.intel < spyIntelCap {
		return
	}
	if s.spyBagFull(pl, run) {
		s.trace("spy: 奖励放不下背包，先不收 client=%d", pl.Conn1)
		return
	}
	pl.spy = nil
	st := &pl.roleState
	id := pl.wireIdent()
	s.closeNPCTalk(pl)
	s.clearNPCMenu(pl)
	s.activityOne(pl)(entergen.ObjectPropertyFrame(run.tokenView, run.tokenSlot, 1,
		[]entergen.IndexedProperty{entergen.NamedProperty("BindStatus", entergen.Int32Value(1))}))
	s.spyGive(pl, spyVoucher, spyVoucherCount)
	s.spyGive(pl, spyHerb, spyHerbCount)
	st.Money += int64(spyRewardCoin)
	s.pushCapitalFrame(pl, 1)
	s.activityOne(pl)(entergen.TaskMoneyNotice(int64(spyRewardCoin)))
	s.spyLive(pl)
	if s.grantItemUnits(pl, run.target.box, 1, "spy reward", func(row rolestate.BagItem, configID string) {
		s.pushBagRow(pl, row, configID)
	}) {
		s.teamTip(pl, 2, "sys_spy_prizeexitem_get", entergen.CustomString(run.target.box))
	}
	if s.consumeItemByConfigID(pl, spyToken, 1) {
		s.teamTip(pl, 2, "9697", entergen.CustomString(spyToken), entergen.CustomInt(1))
	}
	s.activityProp(pl, "OfflineInteractStatus", entergen.Int32Value(0))
	s.activityAdd(pl, spyActivityID, spyActivityValue, spyContribution)
	s.activityProp(pl, "InteractStatus", entergen.Int64Value(-1))
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(5), entergen.CustomInt(spyInteract), entergen.CustomInt(0)))
	s.activityProp(pl, "InteractCount1", entergen.Int64Value(1))
	s.sendToClient(pl, entergen.RecordDelRowTargetFrame(0, id.objectID, id.ownerID, recordInteractTrace, 1))
	s.sendRoleSave(pl)
	s.trace("spy: 交付 %s client=%d", run.target.school, pl.Conn1)
}

// spyGive 发一件奖励并发获得提示 m1 [1,'9645',物品,数量]。
func (s *Server) spyGive(pl *Player, item string, count int) {
	if s.grantItemUnits(pl, item, count, "spy reward", func(row rolestate.BagItem, configID string) {
		s.pushBagRow(pl, row, configID)
	}) {
		s.activityOne(pl)(entergen.TaskItemGainNotice(item, count))
	}
}

// spyBagFull 交付的道具放不下背包（没有目录条目的本来就不发，不挡）。
func (s *Server) spyBagFull(pl *Player, run *spyRun) bool {
	for _, g := range []struct {
		item  string
		count int
	}{{spyVoucher, spyVoucherCount}, {spyHerb, spyHerbCount}, {run.target.box, 1}} {
		entry, ok := s.itemCatalogOf().Lookup(g.item)
		if !ok || s.itemPointType(g.item) > 0 { // 没有目录条目的本来就不发；点数类物品进保管箱，不占背包
			continue
		}
		if pl.roleState.FreeBagSlots(entry.ViewID) < bagRowsNeeded(&pl.roleState, g.item, entry, g.count) {
			return true
		}
	}
	return false
}

// spyLive 历练进五级槽（官服 m1 8055「您获得历练 160 点」；槽满只回 8050）。
func (s *Server) spyLive(pl *Player) {
	st := &pl.roleState
	before := st.LiveGrooves
	addLiveGrooves(st, int64(spyRewardLive)*1000)
	ident := pl.entergenIdentity()
	noticed := false
	for index := grooveCount; index >= 1; index-- {
		delta := st.LiveGrooves[index] - before[index]
		if delta <= 0 {
			continue
		}
		if !noticed {
			if frames, err := entergen.LiveGrooveGainFrames(ident, index, delta, st.LiveGrooves[index]); err == nil {
				s.sendFrames(pl, frames)
			}
			noticed = true
			continue
		}
		s.activityOne(pl)(entergen.TaskLiveGrooveFrame(ident, index, st.LiveGrooves[index]))
	}
	if !noticed {
		s.teamTip(pl, 1, "8050")
	}
}

// activityAdd 一项活动的活跃度结算（刺探交付、三盟结算共用），序按官服刺探 2404：活动完成次数 +1
// （ActivityCompliteRec 逐格 / 加行）→ 周 / 日活跃度 → 功绩点（属性 + m1 sys_info_common_inc_prop）。
// value / contribution 是 0 的那一段不出帧。
func (s *Server) activityAdd(pl *Player, activityID, value, contribution int32) {
	st := &pl.roleState
	ident := pl.entergenIdentity()
	counted := false
	for row := range st.ActivityDone {
		if !counted && st.ActivityDone[row].ID == activityID {
			st.ActivityDone[row].Count++
			s.activityOne(pl)(entergen.RecordGridTargetFrame(0, ident.ObjectID, ident.OwnerID, entergen.RecordActivityComplite,
				uint16(row), entergen.ActivityCompliteCountGrid(st.ActivityDone[row].Count)))
			counted = true
		}
	}
	if !counted {
		st.ActivityDone = append(st.ActivityDone, rolestate.ActivityCount{ID: activityID, Count: 1})
		s.activityOne(pl)(entergen.ActivityCompliteAddFrame(ident, uint16(len(st.ActivityDone)-1), activityID, 1))
	}
	if value > 0 {
		st.WeekActivityValue += value
		st.DayActivityValue += value
		s.activityProp(pl, "WeekActivityValue", entergen.Int32Value(st.WeekActivityValue))
		s.activityProp(pl, "DayActivityValue", entergen.Int32Value(st.DayActivityValue))
	}
	if contribution > 0 {
		st.ContributionScore += contribution
		s.activityProp(pl, "ContributionScore", entergen.Int32Value(st.ContributionScore))
		s.teamTip(pl, 2, "sys_info_common_inc_prop", entergen.CustomString("sys_info_common_inc_prop_ContributionScore"),
			entergen.CustomInt(contribution))
	}
}
