package fssoloworld

// escort.go 运镖（普通镖一条链）。设计：docs/combat/活动玩法设计书.md §三；官服依据：
// docs/official/新号记录4拉镖禁地遁入永夜跨服抓包定版.md §二。
//
//	点接镖 NPC「接镖」（功能号 500）→ 不在队提示并关窗；在队回 m325、菜单只剩退出
//	→ 客户端自己弹选路窗，C2S m401 [接镖 NPC, 镖路号, 车型, 0] → 起步簇 + 镖车
//	C2S m402 [镖车, 值]：5 初始化、2 起步、0 停、1 走并链接玩家
//	首次链接走 4.7 秒后劫匪 BOSS；位置上报判到达 → 交付发奖；5 秒拍推追踪记录
//
// 车是客户端沿镖路自己走的（官服全程没有给车的移动帧），服务端不做寻路；车的位置取
// 队长的位置上报（官服是服务端自己按路线推进的——交付前 6 秒没有任何上报；取上报
// 最多晚 6 秒到，少一整块路线推进）。押金、帮会、修理、车被打爆、接镖冷却、每日次数
// 都不做（设计书 §3.1 / §3.7）。

import (
	"encoding/binary"
	"math"
	"math/rand"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/escortdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

const (
	escortTalkAccept     int32  = 500 // 接镖菜单行的功能号（官服 m6 [500,'ui_escort_accept']）
	escortLimitGroup     int32  = 9   // m385 / m386 的组号（官服运镖恒 9）
	escortTraceIcon             = `gui\mainform\btn_up_down01.png`
	escortBuffDriver            = "buff_yunbiao_escortbuff" // 镖师 buff：起步挂、结束摘
	escortCartBuff       uint32 = 0x741                     // 镖车初始化后挂的 buff 槽（官服 BufferInfo1=1857）
	escortRobberCartBuff uint32 = 0x5D18                    // 劫匪停车时镖车上的 buff 槽（官服 BufferInfo2=5D18）
)

var (
	escortArriveRadius = rule.Float("Escort", "Arrive", "Radius", 10, "到点判定的水平半径（米；官服到达半径没依据，交付后第一条上报离终点 9.8 米）")
	escortCoinRatio    = rule.Float("Escort", "Reward", "FluctuateRatio", 0.5, "碎银里浮动部分的比例：RewardCoin＋FluctuateCoin×它（官服单样本 9000＋8000×0.5＝13000）")
	escortRewardCount  = rule.Int("Escort", "Reward", "ItemCount", 40, "收货凭证数量（官服单样本 40，公式没解）")
	escortRobberIndex  = rule.Int("Escort", "Robber", "BossIndex", 9, "劫匪 BOSS 取 escort_control_boss [force_boss_id] 的哪一行（官服样本 9）")
	escortRobberLevel  = rule.Int("Escort", "Robber", "Level", 0, "劫匪 BOSS 的等级（0＝取车型的 Level；官服样本 91 的来处没解——文案说随运镖人数变化）")
	escortTickInterval = rule.Duration("Escort", "Tick", "MS", 5*time.Second, "追踪记录全推的间隔（官服每 5 秒）")
	escortRobberDelay  = rule.Duration("Escort", "Robber", "DelayMS", 4700*time.Millisecond, "首次链接走到劫匪停车的间隔（官服 4.7 秒）")

	recordEscortTrack   = uint16(clientdata.MustRecordIndexByName("escort_record"))
	recordEscortTrace   = uint16(clientdata.MustRecordIndexByName("tvt_add_trace"))
	recordInteractTrace = uint16(clientdata.MustRecordIndexByName("InteractTraceRec"))

	// escortSpawnFromTemplate 按模板合成一条运行时对象（镖车 / 劫匪 BOSS）。测试缝：换成不依赖
	// 数据根的。
	escortSpawnFromTemplate = func(configID string, overrides map[string]string, maxHP int32, x, y, z float64) (npcfeed.Spawn, error) {
		templates, combat, err := npcfeed.LoadStore(npcfeed.ResolveRoot())
		if err != nil {
			return npcfeed.Spawn{}, err
		}
		return npcfeed.SpawnFromTemplate(templates, combat, configID, overrides, nil, maxHP, float32(x), float32(y), float32(z), 0)
	}
)

// escortRun 一次运镖，挂在职队 gameTeam.escort 上；只在事件循环上读写。队长每次从队伍取
//（队长易人不用改这里）。
type escortRun struct {
	team      *gameTeam
	npc       string // 接镖 NPC 模板名
	path      escortdata.Path
	carLevel  int           // 车型等级（劫匪等级的缺省）
	bossLimit time.Duration // 劫匪 BOSS 的击杀限时（boss_limit_time）
	scene     string        // 摆放目录名
	cart      npcfeed.Spawn // 镖车
	cartF     *npcFighter   // 镖车帧的载体：只带对象号与场景，不是战斗体
	moving    bool          // 车在走
	linked    bool          // 玩家链在车上
	tracked   bool          // 两条追踪记录已加行
	x, z      float64       // 车的坐标（取队长的位置上报）
	robberAt  time.Time     // 零值＝还没起劫匪计时
	robber    uint32        // 劫匪 BOSS 对象号（0＝没在场上）
	deadline  time.Time
}

// captain 这一趟的队长。
func (run *escortRun) captain() *Player { return run.team.captain }

// escortCatalog 运镖表（客户端 share/war/escort_*.ini；每个 Server 按数据根读一次，读不到
// 是空目录——菜单不出接镖行、m401 不受理）。
func (s *Server) escortCatalog() *escortdata.Catalog {
	if s.escortCat == nil && !s.escortCatTried {
		s.escortCatTried = true
		s.escortCat = escortdata.Of(npcfeed.ResolveRoot())
	}
	return s.escortCat
}

// escortRunOf 发消息 / 上报位置的这个人是不是在跑的运镖的队长。
func (s *Server) escortRunOf(pl *Player) *escortRun {
	if pl.team == nil || pl.team.escort == nil || pl.team.captain != pl {
		return nil
	}
	return pl.team.escort
}

// activityOne 单帧下发（编码失败只留痕；运镖 / 遁入永夜共用）。用法：
// s.activityOne(pl)(entergen.XxxFrame(...))——帧构造器的 (frame, err) 整体传进去。
func (s *Server) activityOne(pl *Player) func([]byte, error) {
	return func(frame []byte, err error) {
		if err != nil {
			s.trace("activity: 帧编码失败 client=%d: %v", pl.Conn1, err)
			return
		}
		s.sendToClient(pl, frame)
	}
}

// activityProp 给本人推一条属性（teamPropPushTo 的通用形；运镖 / 遁入永夜共用）。
func (s *Server) activityProp(pl *Player, name string, value entergen.PropertyValue) {
	s.teamPropPushTo(pl, name, value)
}

// escortAudio m332 运镖音效（走 7121_2 / 停 7121_3 / 交付 7121_5）。
func (s *Server) escortAudio(pl *Player, wav string) {
	s.activityOne(pl)(entergen.CustomMessageFrame(332, entergen.CustomString(wav)))
}

// ---- 菜单 ----

// escortMenuServices 接镖 NPC 根菜单的「接镖」行（官服另有一行「奖励兑换」，商店号没拍到，不加）。
func (s *Server) escortMenuServices(configID string) []npcService {
	if _, ok := s.escortCatalog().NPC(configID); !ok {
		return nil
	}
	return []npcService{{mark: npcMarkEscort, funcID: escortTalkAccept, textID: "ui_escort_accept", value: configID}}
}

// escortMenuSelect 「接镖」行的回执：不在队提示 80203 并关窗；在队回 m325，菜单换成只剩
// 退出（官服 13031 / 13038 两次）。
func (s *Server) escortMenuSelect(pl *Player, menu *npcActiveMenu, funcID int32) bool {
	if funcID != escortTalkAccept {
		return false
	}
	npcMenuMu.Lock()
	objectID, ownerID := menu.objectID, menu.ownerID
	npcName := ""
	for _, svc := range menu.services {
		if svc.mark == npcMarkEscort {
			npcName = svc.value
		}
	}
	npcMenuMu.Unlock()
	if npcName == "" {
		return false
	}
	if pl.team == nil {
		s.teamTip(pl, 25, "80203")
		s.closeNPCTalk(pl)
		s.clearNPCMenu(pl)
		return true
	}
	s.activityOne(pl)(entergen.CustomMessageFrame(325, entergen.CustomString(npcName), entergen.CustomString("")))
	if frames, err := npcCinematicTalkMenu(objectID, ownerID, npcName, nil, nil, false); err == nil {
		npcMenuMu.Lock()
		menu.services = nil // 菜单只剩退出：旧的服务列不再受理
		npcMenuMu.Unlock()
		s.sendFrames(pl, frames)
	}
	return true
}

// ---- 起步 ----

// handleStartEscort m401：校验 → 起步簇 → 建车 → 起 5 秒拍。官服没有拒绝样本：不过的只留痕，
// 只有「不在队」与「不是队长」有现成提示。
func (s *Server) handleStartEscort(pl *Player, message entergen.CustomInbound) {
	values := message.Values
	if len(values) < 4 {
		return
	}
	npcName, ok := customStringAt(message, 1)
	pathID, okP := values[2].ExactInt32()
	carType, okC := values[3].ExactInt32()
	if !ok || !okP || !okC {
		return
	}
	cat := s.escortCatalog()
	npc, okN := cat.NPC(npcName)
	path, okPath := cat.Path(int(pathID))
	car, okCar := cat.Carriage(int(carType))
	if !okN || !okPath || !okCar || path.Type != 0 || !slices.Contains(npc.FixedPaths, int(pathID)) ||
		!slices.Contains(path.CarTypes, int(carType)) {
		s.trace("escort: 接镖参数不成立 %s 镖路 %d 车型 %d client=%d", npcName, pathID, carType, pl.Conn1)
		return
	}
	if pl.team == nil {
		s.teamTip(pl, 25, "80203")
		return
	}
	if !s.teamCaptain(pl, clientCustomStartEscort) {
		return
	}
	scene := playerScene(pl)
	if pl.team.escort != nil || scene == "" || pl.npcVisible == nil ||
		(path.StartScene > 0 && pl.sceneID != path.StartScene) {
		s.trace("escort: 现在不能接镖（在跑 %t 场景 %d/%d）client=%d", pl.team.escort != nil, pl.sceneID, path.StartScene, pl.Conn1)
		return
	}
	if !s.escortNpcSeen(pl, scene, npcName) {
		s.trace("escort: %s 看不见接镖 NPC %s，不受理 client=%d", pl.Name, npcName, pl.Conn1)
		return
	}
	cart, err := escortSpawnFromTemplate(path.NPCID, map[string]string{
		"Level": strconv.Itoa(car.Level), "Resource": car.MountRes, "BindPointName": car.BindpointName,
		"EscortID": strconv.Itoa(path.ID), "GoodsNum": strconv.Itoa(path.GoodsNum),
		"TeamID": strconv.Itoa(int(pl.team.id)), "EscortName": pl.Name,
	}, int32(car.HP), path.StartX, path.StartY, path.StartZ)
	if err != nil {
		s.trace("escort: 镖车 %s 合成失败: %v", path.NPCID, err)
		return
	}
	now := time.Now()
	run := &escortRun{team: pl.team, npc: npcName, path: path, carLevel: car.Level, scene: scene,
		x: path.StartX, z: path.StartZ, deadline: now.Add(path.TimeLimit)}
	if _, limit := cat.BossControl(); limit > 0 {
		run.bossLimit = limit
	}
	// 起步簇（官服 13068.148；押金三帧与任务标记跳过）。
	id := pl.wireIdent()
	s.activityOne(pl)(entergen.CustomMessageFrame(328))
	s.teamTipAll(pl.team, nil, 25, "80234", entergen.CustomString(path.Desc),
		entergen.CustomInt(int32(path.GoodsNum)), entergen.CustomInt(int32(path.TimeLimit/time.Minute)))
	s.teamTipAll(pl.team, nil, 25, "80208")
	s.activityOne(pl)(entergen.RecordAddRowTargetFrame(0, id.objectID, id.ownerID, recordInteractTrace, 1,
		[]entergen.RecordCell{entergen.RecordInt(5), entergen.RecordInt(0),
			entergen.RecordString("6,80237;"), entergen.RecordInt(5000000)}))
	s.teamTip(pl, 2, "85112")
	s.sendFrames(pl, s.qgAddBuffFrames(pl, escortBuffDriver, int(run.deadline.Sub(now)/time.Millisecond), 1))
	s.activityProp(pl, "InteractStatus", entergen.Int64Value(5))
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(5), entergen.CustomInt(5), entergen.CustomInt(1)))
	s.activityOne(pl)(entergen.SingleLimitOpenFrame(1, escortLimitGroup, "ui_escort_timelimit", entergen.CustomInt64(filetimeMS(run.deadline))))
	if key, ok := cat.CountKey(int(s.powerLevelOf(pl).Level)); ok {
		s.activityOne(pl)(entergen.SingleLimitOpenFrame(2, escortLimitGroup, key, entergen.CustomInt(int32(path.GoodsNum))))
	}
	s.activityProp(pl, "MissionType", entergen.Int32Value(5))
	s.activityProp(pl, "MissionSide", entergen.Int32Value(5))
	s.activityOne(pl)(entergen.CustomMessageFrame(8))
	// 镖车：同场景公共的运行时对象（官服在 m8 后 0.3 秒）。
	if cart, err = s.spawnSceneObject(pl, cart); err != nil {
		s.trace("escort: 镖车建档失败: %v", err)
		s.qgRemoveBuff(pl, escortBuffDriver, false)
		s.activityProp(pl, "InteractStatus", entergen.Int64Value(-1))
		return
	}
	run.cart, run.cartF = cart, &npcFighter{spawn: cart, scene: scene}
	pl.team.escort = run
	s.trace("escort: 开始 镖路 %d 车型 %d 车 %X client=%d", path.ID, carType, cart.ObjectID, pl.Conn1)
	s.afterReal(escortTickInterval, func() { s.onEventLoop(func() { s.escortTick(run) }) })
}

// escortNpcSeen 本人当前看得见这个接镖 NPC：m401 只在点了它、选完镖路之后才发——站在终点
// 隔空起镖、一步就交付的路堵在这里。
func (s *Server) escortNpcSeen(pl *Player, scene, configID string) bool {
	spawns := s.sceneNPCCatalog(scene).spawns
	pl.npcMu.Lock()
	defer pl.npcMu.Unlock()
	for _, spawn := range spawns {
		if strings.EqualFold(spawn.ConfigID, configID) && pl.npcVisible[spawn.ObjectID] {
			return true
		}
	}
	return false
}

// ---- 控制 m402 ----

// handleEscortMove m402 [镖车, 值]：值带类型标签（整数 5、双精度 2.0 / 0.0 / 1.0），一律按整数取。
func (s *Server) handleEscortMove(pl *Player, message entergen.CustomInbound) {
	values := message.Values
	run := s.escortRunOf(pl)
	if run == nil || len(values) < 3 || values[1].Type != 8 {
		return
	}
	if binary.LittleEndian.Uint32(values[1].Raw[:]) != run.cart.ObjectID {
		return // 不是这辆车的控制
	}
	op, ok := values[2].ExactInt32()
	if !ok {
		return
	}
	switch op {
	case 5: // 初始化：m333 [车,1]，车挂 buff 槽（官服 +0.35 秒）
		s.activityOne(pl)(entergen.CustomMessageFrame(333, entergen.CustomObject(run.cart.ObjectID, run.cart.OwnerID), entergen.CustomInt(1)))
		s.npcBroadcast(run.cartF, npcAllProps(run.cartF, entergen.NamedProperty("BufferInfo1",
			entergen.StringValue(npcBuffSlot(escortCartBuff, run.cartF, nil, time.Time{})))))
	case 0:
		s.escortStop(run)
	case 1, 2:
		if op == 1 && facultyInFight(pl) {
			s.teamTip(pl, 1, "19973")
			return
		}
		s.escortGo(run, op == 1)
	}
}

// escortGo 起步（link＝true 是 1.0：玩家链到车上；2.0 只起步）。官服 13070.439 / 13083.465。
func (s *Server) escortGo(run *escortRun, link bool) {
	captain := run.captain()
	if captain == nil || captain.State != PlOnline {
		return
	}
	id := captain.wireIdent()
	run.moving = true
	s.activityOne(captain)(entergen.RecordGridTargetFrame(0, id.objectID, id.ownerID, recordInteractTrace, 1,
		entergen.GridString(2, "6,80238;")))
	if !link {
		s.escortAudio(captain, "7121_2.wav")
		s.npcBroadcast(run.cartF, npcAllProps(run.cartF, entergen.NamedProperty("AIEffect", entergen.StringValue(""))))
		return
	}
	s.sendToClient(captain, entergen.LinkFrame(id.objectID, id.ownerID, run.cart.ObjectID, run.cart.OwnerID))
	s.activityProp(captain, "OnTransToolState", entergen.ByteValue(3))
	s.activityProp(captain, "LinkObj", entergen.ObjectValue(run.cart.ObjectID, run.cart.OwnerID))
	s.escortAudio(captain, "7121_2.wav")
	s.npcBroadcast(run.cartF, npcProperty(run.cartF, "State", entergen.StringValue("walk")),
		npcAllProps(run.cartF, entergen.NamedProperty("LinkObj", entergen.ObjectValue(id.objectID, id.ownerID))))
	run.linked = true
	if run.robberAt.IsZero() {
		run.robberAt = time.Now().Add(escortRobberDelay)
		s.afterReal(escortRobberDelay, func() { s.onEventLoop(func() { s.escortRobber(run) }) })
	}
}

// escortStop m402 0.0：官服只回停车的音效；在链上就解链（这一支官服没样本）。
func (s *Server) escortStop(run *escortRun) {
	run.moving = false
	if captain := run.captain(); captain != nil && captain.State == PlOnline {
		s.escortAudio(captain, "7121_3.wav")
	}
	if run.linked {
		s.escortUnlink(run, false, 0, false)
	}
}

// escortUnlink 解链簇：0x25 →（arrive）m24 车的到达动作 → 本人两条属性 →（sound）停车音效 →
// 镖车 LinkObj=0（carBuff 非 0 时另带 BufferInfo2 槽）→ 镖车站住。官服 13088.143（劫匪）/
// 13475.544（交付：到达动作紧跟 0x25，在解链属性之前）。
func (s *Server) escortUnlink(run *escortRun, sound bool, carBuff uint32, arrive bool) {
	if captain := run.captain(); captain != nil && captain.State == PlOnline {
		id := captain.wireIdent()
		s.sendToClient(captain, entergen.UnlinkFrame(id.objectID, id.ownerID))
		if arrive {
			s.activityOne(captain)(entergen.CustomMessageFrame(24, entergen.CustomObject(run.cart.ObjectID, run.cart.OwnerID),
				entergen.CustomInt(40), entergen.CustomString("biaoshi_daoda")))
		}
		s.activityProp(captain, "OnTransToolState", entergen.ByteValue(0))
		s.activityProp(captain, "LinkObj", entergen.ObjectValue(0, 0))
		if sound {
			s.escortAudio(captain, "7121_3.wav")
		}
	}
	props := []entergen.IndexedProperty{entergen.NamedProperty("LinkObj", entergen.ObjectValue(0, 0))}
	if carBuff != 0 {
		props = append(props, entergen.NamedProperty("BufferInfo2", entergen.StringValue(
			npcBuffSlot(carBuff, run.cartF, nil, time.Now().Add(run.bossLimit)))))
	}
	s.npcBroadcast(run.cartF, npcAllProps(run.cartF, props...), npcProperty(run.cartF, "State", entergen.StringValue("stand")))
	run.linked, run.moving = false, false
}

// escortCartSelected 点车（m431）：只回 m333 [车, 走 4 | 停 1]，不走选靶的 m25 锁——官服点车
// 全程没有 m25。
func (s *Server) escortCartSelected(pl *Player, objectID, ownerID uint32) bool {
	if pl.team == nil || pl.team.escort == nil {
		return false
	}
	run := pl.team.escort
	if run.cart.ObjectID != objectID || run.cart.OwnerID != ownerID {
		return false
	}
	state := int32(1)
	if run.moving {
		state = 4
	}
	s.activityOne(pl)(entergen.CustomMessageFrame(333, entergen.CustomObject(objectID, ownerID), entergen.CustomInt(state)))
	return true
}

// ---- 位置与 5 秒拍 ----

// escortOnMove 队长的位置收编之后：记车的坐标，到终点就交付（背包放不下道具时先不收）。
func (s *Server) escortOnMove(pl *Player) {
	run := s.escortRunOf(pl)
	if run == nil {
		return
	}
	run.x, run.z = pl.roleState.Position[0], pl.roleState.Position[2]
	if math.Hypot(run.x-run.path.EndX, run.z-run.path.EndZ) <= escortArriveRadius && !s.escortBagFull(pl, run) {
		s.escortFinish(run, true)
	}
}

// escortBagFull 交付的道具放不下背包：这一趟先不收，腾出格子再走一步就交付（道具没有目录
// 条目＝本来就不发，不挡）。
func (s *Server) escortBagFull(pl *Player, run *escortRun) bool {
	if run.path.RewardItem == "" || escortRewardCount <= 0 {
		return false
	}
	entry, ok := s.itemCatalogOf().Lookup(run.path.RewardItem)
	return ok && pl.roleState.FreeBagSlots(entry.ViewID) < bagRowsNeeded(&pl.roleState, run.path.RewardItem, entry, escortRewardCount)
}

// escortTick 5 秒拍：首拍加两条追踪记录，之后全推；到时限收尾；队长不在场也收尾。
func (s *Server) escortTick(run *escortRun) {
	if run.team.escort != run {
		return
	}
	captain := run.captain()
	if captain == nil || captain.State != PlOnline || playerScene(captain) != run.scene {
		s.escortFinish(run, false)
		return
	}
	id := captain.wireIdent()
	if !run.tracked {
		run.tracked = true
		s.activityOne(captain)(entergen.RecordAddRowTargetFrame(0, id.objectID, id.ownerID, recordEscortTrack, 0,
			[]entergen.RecordCell{entergen.RecordInt(uint32(run.team.id)), entergen.RecordInt(uint32(int32(run.x))),
				entergen.RecordInt(uint32(int32(run.z))), entergen.RecordInt(0), entergen.RecordInt(uint32(captain.sceneID)),
				entergen.RecordInt(100), entergen.RecordInt(uint32(run.path.ID)), entergen.RecordInt(0)}))
		s.activityOne(captain)(entergen.RecordAddRowTargetFrame(0, id.objectID, id.ownerID, recordEscortTrace, 0,
			[]entergen.RecordCell{entergen.RecordInt(5), entergen.RecordString(captain.roleState.Resource),
				entergen.RecordString(run.path.NPCID), entergen.RecordDouble(run.x), entergen.RecordDouble(run.z),
				entergen.RecordString(escortTraceIcon)}))
	} else {
		track := make([]entergen.RecordGridCell, 0, 8)
		for col, v := range []int32{run.team.id, int32(run.x), int32(run.z), 0, int32(captain.sceneID), 100, int32(run.path.ID), 0} {
			track = append(track, entergen.GridInt(col, uint32(v)))
		}
		s.activityOne(captain)(entergen.RecordGridTargetFrame(0, id.objectID, id.ownerID, recordEscortTrack, 0, track...))
		s.activityOne(captain)(entergen.RecordGridTargetFrame(0, id.objectID, id.ownerID, recordEscortTrace, 0,
			entergen.GridDouble(3, run.x), entergen.GridDouble(4, run.z)))
	}
	if !time.Now().Before(run.deadline) {
		s.escortFinish(run, false)
		return
	}
	s.afterReal(escortTickInterval, func() { s.onEventLoop(func() { s.escortTick(run) }) })
}

// escortOnEnterScene 队员进到镖车所在的场景：补发车的建档帧（公共对象不随进场物化）。
func (s *Server) escortOnEnterScene(pl *Player) {
	if pl.team == nil || pl.team.escort == nil || pl.npcVisible == nil {
		return
	}
	run := pl.team.escort
	if playerScene(pl) != run.scene || pl.npcVisible[run.cart.ObjectID] {
		return
	}
	frames, err := npcfeed.Frames([]npcfeed.Spawn{run.cart}, npcForm())
	if err != nil {
		return
	}
	pl.npcVisible[run.cart.ObjectID] = true
	s.sendFrames(pl, frames)
}

// ---- 劫匪 ----

// escortRobber 首次链接走后 4.7 秒：停车、刷劫匪 BOSS 去打队长（官服 13088.143）。只在还链着
// 的时候出；概率取 [config] boss_control_pre。
func (s *Server) escortRobber(run *escortRun) {
	if run.team.escort != run || !run.linked || run.robberAt.IsZero() || time.Now().Before(run.robberAt) {
		return
	}
	run.robberAt = time.Time{}
	captain := run.captain()
	pre, _ := s.escortCatalog().BossControl()
	boss, ok := s.escortCatalog().Boss(escortRobberIndex)
	if captain == nil || captain.State != PlOnline || !ok || pre <= 0 || rand.Intn(100) >= pre {
		return
	}
	level := escortRobberLevel
	if level <= 0 {
		level = run.carLevel
	}
	// shortcut: 劫匪等级取规则项 / 车型等级，官服样本 91 级、文案说「随运镖人数变化」，公式没解。
	spawn, err := escortSpawnFromTemplate(boss.ConfigID, map[string]string{"Level": strconv.Itoa(level)}, 0,
		run.x+3, captain.roleState.Position[1], run.z)
	if err != nil || !attackable(spawn) {
		s.trace("escort: 劫匪 %s 合成失败: %v", boss.ConfigID, err)
		return
	}
	spawn = s.taskSpawnAligned(spawn)
	if run.bossLimit > 0 {
		s.sendFrames(captain, s.qgAddBuffFrames(captain, boss.BuffID, int(run.bossLimit/time.Millisecond), 1))
	}
	s.teamTipAll(run.team, nil, 2, "19904")
	s.escortUnlink(run, true, escortRobberCartBuff, false)
	if spawn, err = s.spawnSceneObject(captain, spawn); err != nil {
		s.trace("escort: 劫匪建档失败: %v", err)
		return
	}
	run.robber = spawn.ObjectID
	f := s.fighterFor(run.scene, spawn)
	s.npcWake(f, persistKey(captain.Conn1, captain.Conn2))
	s.npcFoundPlayer(f, captain)
	s.trace("escort: 劫匪 %s %X 进场 client=%d", boss.ConfigID, spawn.ObjectID, captain.Conn1)
	if run.bossLimit > 0 { // 表里没给限时：打到死或这一趟结束
		s.afterReal(run.bossLimit, func() { s.onEventLoop(func() { s.escortRobberGone(run) }) })
	}
}

// escortOnNpcDeath 劫匪 BOSS 倒了：全队提示 19943（官服 13106.6；帮贡奖励属帮会，不发）。
// 尸体与注销走 npcDeathFollowUp（运行时对象都是 Once）。
func (s *Server) escortOnNpcDeath(f *npcFighter, killer *Player) {
	for _, t := range s.teams {
		if t.escort != nil && t.escort.robber == f.spawn.ObjectID {
			t.escort.robber = 0
			s.teamTipAll(t, nil, 25, "19943")
			return
		}
	}
}

// escortRobberGone boss_limit_time 没打完：BOSS 离场（这一支官服没拍到，按击杀支的离场处理）。
func (s *Server) escortRobberGone(run *escortRun) {
	if run.team.escort == run && run.robber != 0 {
		s.releaseDynamic(run.robber, true)
		run.robber = 0
	}
}

// ---- 结束 ----

// escortAbort 队长换场景：这一趟作废（不发奖）。队长离队 / 下线那条在 teamRemove / teamDestroy 里。
func (s *Server) escortAbort(pl *Player) {
	if run := s.escortRunOf(pl); run != nil {
		s.escortFinish(run, false)
	}
}

// escortTeamGone 整队没了：作废（teamDestroy 一开头调，队员还没出队）。
func (s *Server) escortTeamGone(t *gameTeam) {
	if t.escort != nil {
		s.escortFinish(t.escort, false)
	}
}

// escortFinish 交付（delivered）与一切中止共用的收尾。官服交付簇 13475.544；中止那一支没拍到，
// 按交付去掉奖励的形收。
func (s *Server) escortFinish(run *escortRun, delivered bool) {
	if run.team.escort != run {
		return
	}
	run.team.escort = nil
	if captain := run.captain(); captain != nil && captain.State == PlOnline && captain.haveRoleState {
		id := captain.wireIdent()
		s.escortUnlink(run, false, 0, delivered)
		s.sendFrames(captain, s.qgRemoveBuffFrames(captain, escortBuffDriver))
		for _, key := range []string{"ui_escort_timelimit", "ui_escort_repaietimelimit"} {
			s.activityOne(captain)(entergen.SingleLimitCloseFrame(1, escortLimitGroup, key))
		}
		for i := 0; i <= 5; i++ {
			s.activityOne(captain)(entergen.SingleLimitCloseFrame(2, escortLimitGroup, "escort_count"+strconv.Itoa(i)))
		}
		if delivered {
			s.activityOne(captain)(entergen.CustomMessageFrame(331))
			s.activityOne(captain)(entergen.CustomMessageFrame(24, playerValue(captain), entergen.CustomInt(40), entergen.CustomString("yunbiao_complete")))
			s.escortReward(captain, run)
		}
		if run.tracked {
			s.sendToClient(captain, entergen.RecordDelRowTargetFrame(0, id.objectID, id.ownerID, recordEscortTrack, 0))
		}
		s.activityProp(captain, "MissionType", entergen.Int32Value(0))
		s.activityProp(captain, "MissionSide", entergen.Int32Value(0))
		if run.tracked {
			s.sendToClient(captain, entergen.RecordDelRowTargetFrame(0, id.objectID, id.ownerID, recordEscortTrace, 0))
		}
		s.activityProp(captain, "InteractStatus", entergen.Int64Value(-1))
		s.activityOne(captain)(entergen.CustomMessageFrame(368, entergen.CustomInt(5), entergen.CustomInt(5), entergen.CustomInt(0)))
		s.sendToClient(captain, entergen.RecordDelRowTargetFrame(0, id.objectID, id.ownerID, recordInteractTrace, 1))
		if delivered {
			s.activityProp(captain, "InteractCount1", entergen.Int64Value(1<<30))
			s.teamTip(captain, 25, "80220", entergen.CustomInt(int32(run.path.GoodsNum)))
			s.escortAudio(captain, "7121_5.wav")
		}
		s.sendRoleSave(captain)
	}
	s.releaseDynamic(run.cart.ObjectID, true)
	s.escortRobberGone(run)
	s.trace("escort: 结束 交付=%t 镖路 %d", delivered, run.path.ID)
}

// escortReward 交付奖励：凭证 ×N（背包放得下才发）＋碎银。
func (s *Server) escortReward(pl *Player, run *escortRun) {
	if run.path.RewardItem != "" && escortRewardCount > 0 &&
		s.grantItemUnits(pl, run.path.RewardItem, escortRewardCount, "escort reward", func(row rolestate.BagItem, configID string) {
			s.pushBagRow(pl, row, configID)
		}) {
		s.activityOne(pl)(entergen.TaskItemGainNotice(run.path.RewardItem, escortRewardCount))
		s.activityOne(pl)(entergen.TaskItemListNotice([]taskdata.PrizeItem{{ID: run.path.RewardItem, Num: escortRewardCount}}))
	}
	coin := run.path.RewardCoin + int64(float64(run.path.FluctuateCoin)*escortCoinRatio)
	pl.roleState.Money += coin
	s.teamTip(pl, 25, "80277", entergen.CustomInt(int32(coin)))
	s.pushCapitalFrame(pl, 1)
}
