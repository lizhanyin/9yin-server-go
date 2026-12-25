package fssoloworld

// chahill.go 龙门客栈（虚无之境）个人挑战赛的流程（设计：docs/combat/跨服场景本服化与商城类玩法设计书.md §三；
// 官服依据：docs/official/新号记录6与7刺探天气战三盟战果团购龙门客栈抓包定版.md §7.1）。成绩与星数奖
// 在 chahillrecord.go。
//
//	C2S m553 [0, 模式, 起始层] → m25 读条 3 秒 → m26 → 按人开一份实例切进 ini\scene\adv190
//	→ 就绪簇尾：大将计数行（末行起）→ m430 [4,1] → InteractStatus=206 → m368 [5,206,1]
//	  → 层数行 → 计时行 → 头一条大将行 → m252 / m250 / m252 × 行数 → 刷本层的怪
//	本层怪全灭 → 按用时定星、记成绩、星数过门槛发奖邮件 → 等 30 秒同场景重进到下一层
//	超时（每层 10 分钟）/ C2S m553 [2] / 打穿 → ChaHillModeLast → 撤怪撤行 → InteractStatus=-1
//	  → m368 [5,206,0] → m430 [5,0] → LastGenSceneID=2063 → 回锚点
//
// 官服是跨服玩法（进虚无之境前有一次交接）；本服地图 map\ter\adv190 在、只是没有 ini\Scene\adv190
// 摆放档——怪由关卡表自己刷，实例走 cloneEnter（目录是空的，正好）。LastGenSceneID 是「离开的
// 那个场景」的号：进场推来路场景号，退场推官服虚无之境的 2063。
// shortcut: 没做的——官服进场推的 SkillLimit=26 / EgWarSkillList（本层的技能限制）与退场的 PKMode=1；
// 周期 / 无限模式的周期清零（清零周期没拍到）；玩家死亡判负（只判每层超时）；官服 join_condition
// 121581 / 121582（本服不限）；无限模式的 cycle_star_prize 三轮轮换（只用 star_prize2 那两档）。

import (
	"os"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/chahilldata"
	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	chahillSceneResource       = "adv190"
	chahillSceneName           = "龙门客栈" // 0x0B 的 Name（scenes.ini 没登记，解析不出显示名）
	chahillInteract      int32 = 206    // m368 [5, 玩法号, 开关] / InteractStatus（运镖 5、刺探 0、天气战 45、遁入永夜 175）
	// 官服样本的计数行第 2 格恒是 1（暮色的救援村民 0→5 也是 0/1 起步）：当前值才有意义。
	chahillRowMax     = 1
	chahillLevelTitle = "ui_title_skyhill_level" // 「当前层数」
	chahillTimeTitle  = "sys_ui_chahill"         // 「剩余时间：」

	// serverCustomChallengeUI m430：进场 [4,1]、退场 [5,0]（字典里没名，含义没解，照官服发）。
	serverCustomChallengeUI int32 = 430
)

var (
	// 层数行 / 计时行的键（countlimit.ini / timelimit.ini；下标＝模式：0 固定 / 1 周期 / 2 无限）。
	chahillLevelKey = [3]string{"chahill_count_limit", "chahill_count_limit1", "chahill_count_limit2"}
	chahillTimeKey  = [3]string{"chahill_time_limit", "chahill_time_limit1", "chahill_time_limit2"}

	recordCountLimitForm = uint16(clientdata.MustRecordIndexByName("Count_Limit_Form_Rec"))

	chahillExitSceneID = rule.Int32("Chahill", "Exit", "SceneID", 2063, "退出时推的 LastGenSceneID（官服 2063＝虚无之境的场景号，本机 scenes.ini 没登记）")

	chahillMu        sync.Mutex
	chahillRootTried string
	chahillData      *chahilldata.Data
)

// chahillDataOf 龙门客栈的客户端表（exchangeCatalogOf 同款 root 锚定缓存）：env NINEYIN_CHAHILL_DIR
// 显式数据根 > 数据根。主配置读不到返回 nil（这个玩法整个不可用）；root 空时每次重试。
func (s *Server) chahillDataOf() *chahilldata.Data {
	chahillMu.Lock()
	defer chahillMu.Unlock()
	root := strings.TrimSpace(os.Getenv("NINEYIN_CHAHILL_DIR"))
	if root == "" {
		root = npcfeed.ResolveRoot()
	}
	if root != chahillRootTried {
		chahillRootTried, chahillData = root, nil
		if root != "" {
			if data, err := chahilldata.LoadRoot(root); err == nil {
				chahillData = data
			} else {
				s.trace("chahill: 客户端表装载失败，龙门客栈不可用: %v", err)
			}
		}
	}
	return chahillData
}

// resetChahillData 清客户端表缓存（测试缝；换数据根后强制重装载）。
func resetChahillData() {
	chahillMu.Lock()
	chahillRootTried, chahillData = "", nil
	chahillMu.Unlock()
}

// chahillRun 一次挑战，挂在 Player.chahill 上；只在事件循环上读写。
type chahillRun struct {
	mode     int             // 0 固定 / 1 周期 / 2 无限
	floor    int             // 当前层（1 起）
	floorAt  time.Time       // 本层开打时刻
	flowing  bool            // 读条已起、还没进到场里
	start    bool            // 下一拍就绪簇尾开层（进场 / 换层）
	pending  time.Time       // 非零：到点进下一层（next）或退出（超时）
	next     bool            // pending 那一拍是进下一层
	alive    map[uint32]bool // 本层在场的怪（对象号）
	generals map[uint32]int  // 是大将的怪 → 它在实例计数行里的行号
}

// handleChallengeHill m553：[0, 模式, 起始层] 进、[2] 退（官服 71.6 / 254.6）。
func (s *Server) handleChallengeHill(pl *Player, message entergen.CustomInbound) {
	v := message.Values
	if len(v) < 2 {
		return
	}
	op, ok := v[1].ExactInt32()
	if !ok {
		return
	}
	if op == 0 && len(v) >= 4 {
		mode, okMode := v[2].ExactInt32()
		floor, okFloor := v[3].ExactInt32()
		if okMode && okFloor {
			s.chahillEnter(pl, int(mode), int(floor))
		}
	} else if op == 2 {
		s.chahillExit(pl, "chahill quit")
	}
}

// chahillEnter 报名进虚无之境：读条 3 秒后进本。已在挑战里 / 在实例里 / 读条在途 / 切图在途不受理。
func (s *Server) chahillEnter(pl *Player, mode, floor int) {
	data := s.chahillDataOf()
	if data == nil || mode < 0 || mode > 2 || len(data.Floors[mode]) == 0 {
		s.trace("chahill: 模式 %d 不可用（客户端表 %v）client=%d", mode, data != nil, pl.Conn1)
		return
	}
	if pl.chahill != nil || pl.cloneInst != nil || pl.cloneFlow != nil || s.sceneSwitchInFlight(pl) {
		s.trace("chahill: 现在不能进（在跑 %t 在实例里 %t）client=%d", pl.chahill != nil, pl.cloneInst != nil, pl.Conn1)
		return
	}
	run := &chahillRun{mode: mode, floor: max(min(floor, len(data.Floors[mode])), 1), flowing: true, start: true,
		alive: map[uint32]bool{}, generals: map[uint32]int{}}
	chaHillStars(&pl.roleState, mode, data) // 星数奖的档位行第一次进这种模式时建齐（就绪簇的记录行族重放）
	pl.chahill = run
	frame, err := entergen.CustomMessageFrame(entergen.ServerCustomBeginCurse,
		entergen.CustomInt(3000), entergen.CustomString("flow_prepare"), entergen.CustomString("chahill_join_flow"))
	s.activityOne(pl)(frame, err)
	s.afterReal(cloneFlowDuration, func() { s.onEventLoop(func() { s.chahillEnterNow(pl, run) }) })
}

// chahillEnterNow 读条到点：m26 → 建实例 → 切进本层落点（cloneEnterFromClient 那条路的形）。
func (s *Server) chahillEnterNow(pl *Player, run *chahillRun) {
	if pl.chahill != run {
		return // 已被别的切图 / 下线摘除
	}
	run.flowing = false
	s.activityOne(pl)(entergen.CustomMessageFrame(entergen.ServerCustomEndCurse))
	dest := sceneDestination{Config: `ini\scene\` + chahillSceneResource, Resource: chahillSceneResource,
		Position: s.chahillDataOf().Floors[run.mode][run.floor-1].Pos}
	s.activityProp(pl, "LastGenSceneID", entergen.Int32Value(int32(pl.sceneID))) // 官服 71.6：来路的场景号（286 桃花岛）
	if err := s.cloneEnter(pl, dest, run.mode, "chahill"); err != nil {
		pl.chahill = nil
		s.trace("chahill: 进场失败 模式 %d 层 %d client=%d: %v", run.mode, run.floor, pl.Conn1, err)
	}
}

// chahillEnterTail 就绪簇尾（官服 75.4–82.8）：进场 / 换层后开层；同场景里别的重进只把被重入的
// 物理流拨回 -1 的 InteractStatus 拨回 206。返回帧数。
func (s *Server) chahillEnterTail(pl *Player) int {
	run := pl.chahill
	if run == nil || !strings.EqualFold(pl.roleState.Resource, chahillSceneResource) {
		return 0
	}
	if !run.start {
		s.chahillStatus(pl, 1)
		return 2
	}
	run.start = false
	s.chahillFloorStart(pl, run)
	return 6 + 2*len(pl.cloneInst.countRows)
}

// chahillStatus 玩法开关：InteractStatus → m368 [5,206,开关]（官服同序）。
func (s *Server) chahillStatus(pl *Player, on int32) {
	s.activityProp(pl, "InteractStatus", entergen.Int64Value(int64(chahillInteract)))
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(5), entergen.CustomInt(chahillInteract), entergen.CustomInt(on)))
}

// chahillFloorStart 开一层：计数行 / 计时行（官服 80.67）→ 刷本层的怪（官服 82.8 物化）。
func (s *Server) chahillFloorStart(pl *Player, run *chahillRun) {
	data, inst := s.chahillDataOf(), pl.cloneInst
	if data == nil || inst == nil {
		return
	}
	floor := data.Floors[run.mode][run.floor-1]
	spawns := make([]npcfeed.Spawn, 0, len(floor.NPCs))
	for _, npc := range floor.NPCs {
		spawn, err := escortSpawnFromTemplate(npc.NPC, nil, 0, npc.X, npc.Y, npc.Z)
		if err != nil || !attackable(spawn) {
			s.trace("chahill: %s 合成失败: %v", npc.NPC, err)
			continue
		}
		spawn.Orient = float32(npc.Orient)
		spawns = append(spawns, spawn)
	}
	// 行簿记：层号在行 0，本层的大将（关卡表的出场序）各占一行——官服第 1 层是阎魔行 1 / 乌森行 2。
	rows := []cloneCountRow{{Key: chahillLevelKey[run.mode], Title: chahillLevelTitle, Cur: run.floor, Max: chahillRowMax}}
	generalRow := map[string]int{} // 大将的配置号 → 行号
	for _, spawn := range spawns {
		if _, seen := generalRow[spawn.ConfigID]; seen {
			continue
		}
		g, ok := data.Generals[spawn.Template["Name"]]
		if !ok {
			continue
		}
		rows = append(rows, cloneCountRow{Key: g.Key, Title: g.Title, Max: chahillRowMax})
		generalRow[spawn.ConfigID] = len(rows) - 1
	}
	inst.countRows, run.generals = rows, map[uint32]int{}
	push := func(i int) { // 第 6 格是 countlimit.ini 的 Flag（byte 列）：层数行 0、大将行 1
		cells := entergen.CloneCountRowCells(rows[i].Key, rows[i].Title, rows[i].Cur, rows[i].Max)
		if i > 0 {
			cells[5] = entergen.RecordByte(1)
		}
		s.activityOne(pl)(entergen.RecordAddRowTargetFrame(2, 0, 0, recordCountLimitForm, uint16(i), cells))
	}
	for i := len(rows) - 1; i >= 1; i-- { // 官服先推末行（乌森）
		push(i)
	}
	s.activityOne(pl)(entergen.CustomMessageFrame(serverCustomChallengeUI, entergen.CustomInt(4), entergen.CustomInt(1)))
	s.chahillStatus(pl, 1)
	push(0)
	run.floorAt = time.Now()
	seconds := data.Config.GameTime * 60
	s.activityOne(pl)(entergen.TimeLimitRowTextFrame(chahillTimeKey[run.mode], chahillTimeTitle, seconds, 1,
		run.floorAt.Add(time.Duration(seconds)*time.Second)))
	if len(rows) > 1 {
		push(1)
	}
	s.chahillShows(pl, len(rows))
	for i, spawn := range spawns {
		registered, err := s.spawnSceneObject(pl, s.taskSpawnAligned(spawn))
		if err != nil {
			s.trace("chahill: %s 建档失败: %v", spawn.ConfigID, err)
			continue
		}
		spawns[i] = registered
	}
	for _, spawn := range spawns {
		if spawn.ObjectID == 0 {
			continue
		}
		run.alive[spawn.ObjectID] = true
		if row, ok := generalRow[spawn.ConfigID]; ok {
			run.generals[spawn.ObjectID] = row
		}
		f := s.fighterFor(playerScene(pl), spawn)
		s.npcWake(f, persistKey(pl.Conn1, pl.Conn2))
		s.npcFoundPlayer(f, pl)
	}
	s.trace("chahill: 模式 %d 第 %d 层开层，怪 %d 只 client=%d", run.mode, run.floor, len(run.alive), pl.Conn1)
	if len(run.alive) == 0 {
		s.chahillFloorClear(pl, run) // 这一层没有能出的怪：按过层算
	}
}

// chahillOnNpcDeath 本层的怪倒了：大将行计数 +1；全灭 = 过层。
func (s *Server) chahillOnNpcDeath(f *npcFighter, killer *Player) {
	if f == nil || f.catalog == nil || !f.catalog.instance {
		return
	}
	pl := killer
	if pl == nil { // 持续伤害致死没有击杀者：回落实例首位成员
		if inst := s.cloneInstanceOfKey(f.catalog.dir); inst != nil {
			pl = inst.firstMember()
		}
	}
	if pl == nil {
		return
	}
	run := pl.chahill
	if run == nil || !run.alive[f.spawn.ObjectID] {
		return
	}
	delete(run.alive, f.spawn.ObjectID)
	if inst := pl.cloneInst; inst != nil {
		if row, ok := run.generals[f.spawn.ObjectID]; ok && row < len(inst.countRows) {
			inst.countRows[row].Cur++
			s.activityOne(pl)(entergen.CloneCountGridFrame(uint16(row), inst.countRows[row].Cur))
		}
	}
	if len(run.alive) == 0 {
		s.chahillFloorClear(pl, run)
	}
}

// chahillFloorClear 过层：按用时定星、记成绩、星数过门槛发信；不是顶层就等 wait_next_time 进下一层。
func (s *Server) chahillFloorClear(pl *Player, run *chahillRun) {
	data := s.chahillDataOf()
	if data == nil {
		s.chahillExit(pl, "chahill clear")
		return
	}
	seconds := int(time.Since(run.floorAt).Seconds())
	stars := int32(data.Config.StarsFor(seconds))
	s.chahillRecord(pl, run.mode, run.floor, stars, seconds)
	if run.mode == 2 {
		pl.roleState.ChaHillRunStars += stars // 无限模式：每过一层加当层实得星，星数奖 432 / 864 按它算
	}
	s.chahillPrizes(pl, run.mode)
	s.activityOne(pl)(entergen.CloneTimeLimitRowDelFrame(), nil) // 等下一层期间本层的计时停掉
	s.trace("chahill: 模式 %d 第 %d 层过层 %d 秒 %d 星 client=%d", run.mode, run.floor, seconds, stars, pl.Conn1)
	if run.floor >= len(data.Floors[run.mode]) {
		s.chahillExit(pl, "chahill clear")
		return
	}
	run.pending, run.next = time.Now().Add(time.Duration(data.Config.WaitNext)*time.Second), true
}

// chahillTick 每秒：到点的进下一层 / 退出；在层里超时了排一次失败退出。
func (s *Server) chahillTick(now time.Time) {
	for _, pl := range s.players.Snapshot() {
		run := pl.chahill
		if run == nil || pl.State != PlOnline || run.flowing {
			continue
		}
		if !run.pending.IsZero() {
			if !now.Before(run.pending) {
				run.pending = time.Time{}
				if run.next {
					s.chahillNextFloor(pl, run)
				} else {
					s.chahillExit(pl, "chahill fail")
				}
			}
			continue
		}
		data := s.chahillDataOf()
		if run.start || data == nil || data.Config.GameTime <= 0 {
			continue
		}
		if limit := time.Duration(data.Config.GameTime) * time.Minute; now.Sub(run.floorAt) >= limit {
			run.pending, run.next = now.Add(time.Duration(data.Config.DelayExit)*time.Second), false
			s.trace("chahill: 模式 %d 第 %d 层超时 client=%d", run.mode, run.floor, pl.Conn1)
		}
	}
}

// chahillNextFloor 进下一层：撤本层的行，同场景重进到新层落点（就绪簇尾再开层）。
func (s *Server) chahillNextFloor(pl *Player, run *chahillRun) {
	data := s.chahillDataOf()
	if data == nil || pl.cloneInst == nil || run.floor >= len(data.Floors[run.mode]) {
		s.chahillExit(pl, "chahill next floor")
		return
	}
	s.chahillRowsClear(pl)
	run.floor++
	run.start = true
	dest := sceneDestination{Config: pl.roleState.Scene, Resource: pl.roleState.Resource,
		Position: data.Floors[run.mode][run.floor-1].Pos, Instance: pl.cloneInst.no}
	if err := s.transferPlayerOpt(pl, dest, "chahill next floor", true); err != nil {
		// 没走成（上一趟切图还没收完之类）：还站在原来那层，一秒后再试
		run.floor, run.start = run.floor-1, false
		run.pending, run.next = time.Now().Add(time.Second), true
		s.trace("chahill: 换层没走成，一秒后再试 client=%d: %v", pl.Conn1, err)
	}
}

// chahillExit 退出（m553 [2] / 打穿 / 超时；官服 254.6）：撤怪、撤行、关玩法开关，回锚点。
func (s *Server) chahillExit(pl *Player, source string) {
	run := pl.chahill
	if run == nil {
		return
	}
	if run.flowing { // 读条里点退出：摘掉这一趟，读条到点的回调见状态没了就不进
		pl.chahill = nil
		return
	}
	if !strings.EqualFold(pl.roleState.Resource, chahillSceneResource) {
		return
	}
	if s.sceneSwitchInFlight(pl) { // 上一趟切图还没收完（客户端没回 0x09）：一秒后再退
		run.pending, run.next = time.Now().Add(time.Second), false
		return
	}
	if pl.cloneInst == nil {
		pl.chahill = nil
		return
	}
	count := len(pl.cloneInst.countRows)
	s.activityProp(pl, "ChaHillModeLast", entergen.Int32Value(int32(run.mode)))
	for id := range run.alive {
		s.releaseDynamic(id, true) // 官服 254.702：在场的怪各一条 0x0E
	}
	s.sendToClient(pl, entergen.CloneCountRowDelFrame(0)) // 官服先删层数行（行 0）、再删计时行
	s.sendToClient(pl, entergen.CloneTimeLimitRowDelFrame())
	s.activityProp(pl, "InteractStatus", entergen.Int64Value(-1))
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(5), entergen.CustomInt(chahillInteract), entergen.CustomInt(0)))
	for i := count - 2; i >= 0; i-- { // 剩下的大将行：客户端删行后上移，自末行起删到空（官服「行 1、行 0」）
		s.sendToClient(pl, entergen.CloneCountRowDelFrame(uint16(i)))
	}
	pl.cloneInst.countRows = nil
	s.activityOne(pl)(entergen.CustomMessageFrame(serverCustomChallengeUI, entergen.CustomInt(5), entergen.CustomInt(0)))
	s.activityProp(pl, "LastGenSceneID", entergen.Int32Value(chahillExitSceneID))
	s.chahillShows(pl, 2) // 官服收尾：行删完又刷一遍两窗（m252 / m250 / m252 × 2）
	pl.chahill = nil
	s.cloneLeave(pl, source)
}

// chahillShows 刷两窗：m252 / m250 / m252 × n（官服进场 n＝计数行数，退场 n＝2）。
func (s *Server) chahillShows(pl *Player, n int) {
	s.activityOne(pl)(entergen.CountLimitShowFrame())
	s.activityOne(pl)(entergen.TimeLimitShowFrame())
	for ; n > 0; n-- {
		s.activityOne(pl)(entergen.CountLimitShowFrame())
	}
}

// chahillRowsClear 换层前撤本层的行：计时行，计数行自末行起删到空（客户端删行后上移）。
func (s *Server) chahillRowsClear(pl *Player) {
	inst := pl.cloneInst
	if inst == nil {
		return
	}
	s.sendToClient(pl, entergen.CloneTimeLimitRowDelFrame())
	for i := len(inst.countRows) - 1; i >= 0; i-- {
		s.sendToClient(pl, entergen.CloneCountRowDelFrame(uint16(i)))
	}
	inst.countRows = nil
}

// chahillLeave 被别的切图带离（transferPlayer 调）：这一趟作废——行随 0x0C 清场，实例由切图销毁。
// 换层自己的重进不算。
func (s *Server) chahillLeave(pl *Player, dest sceneDestination) {
	if pl.chahill != nil && !strings.EqualFold(dest.Resource, chahillSceneResource) {
		pl.chahill = nil
	}
}
