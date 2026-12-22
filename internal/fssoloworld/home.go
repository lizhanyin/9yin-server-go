package fssoloworld

// home.go 家园拜访（2026-12-23，官服「新号记录2」拜访抓包定版；数据面 internal/homedata）。
//
// 界面＝C2S m151（首参子令）/ S2C m200（首值子令），子令号取客户端
// form_home_msg.lua：
//
//	面板打开客户端自发 93 / 6 / 5 / 25 / 42 / 87——93、87 官服零应答；5 回 m200 3（概要
//	27 值）、25 回 16（雇佣）、42 回 23（已激活建筑数）、6 回 68（公开拜访列表）
//	7 [主人名] → m200 4；14 [家园UID] → m1 [1,"7911",主人名]；85 [名] → m1 [2,"ui_homehouse_deal_12"]
//	80 列表 → m200 60；81 → m200 61（空）
//	2 [家园UID, 方式] 进园：m25 [3000,flow_prepare,Enter_Home_Flow] → 3 秒 m26 → 旧对象上
//	  单发五条 0x10（CurHomeUID / CurHomeOwnerName / CurHomeGroup / EnterHomeType=2 /
//	  CurHomeInOutType=1）→ 0x0C → 0x0B（四属性，adv120「世界小场景」）
//
// 进园＝开一份 adv120 实例（复用副本实例：场景键 adv120#N、回锚点、存档锚点、断线销毁）。
// 实例目录＝adv120 静态摆放 ＋ 管家 / 已激活建筑 / 动物 / 家具（homedata）。就绪簇在
// 就绪信息之后推（homeEnterTail）：0x10 GroupID → 视图 112 [home_id, home_lvl, max_stay,
// cur_stay] → goods_rec / home_log_rec / homemine_main_rec（挂视图对象 target 3）→
// m504 [0,9,技能,槽…]（访客技能栏）→ buf_homeaddspeed → 进园日志行 → HomeEventMsgFlag=1。
//
// 园内：点建筑＝对话窗（只有离开）＋ m200 32 [建筑名,0,0,选项…]；m151 52 [HotSpring,1]
// ＝ 小温泉 60 秒互动（Cant* / interact600 / 泡泉服 / buf_xwq_people，每 10 秒 m200 35
// 进度拍，m151 55 中断）；m561 [9,槽] ＝ 访客技能（冷却行 → 1.1 秒后 m205 ＋ 清扫
// buf_home_sd，60 秒内每 6 秒 cur_stay +3）；点出口门 door_01 → 两级菜单 → 回锚点。
//
// shortcut: 每次进园各开一份实例（同园访客互不可见）、清单是抓包里的 20 处固定家园；
// 要同园互见 / 园主侧（布置、仓库、农场矿位）时改成按家园共享实例＋落库。

import (
	"math"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/homedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// m151 子令（form_home_msg.lua CLIENT_SUB_*；这里只列有实现的）。
const (
	homeSubEntry         int32 = 2  // 进园 [家园UID, 方式]
	homeSubQuery         int32 = 5  // 概要
	homeSubNeighbour     int32 = 6  // 公开拜访列表
	homeSubRoleHomes     int32 = 7  // 按主人名查
	homeSubAddNeighbour  int32 = 14 // 加邻居
	homeSubHireInfo      int32 = 25 // 雇佣信息
	homeSubBuildingCount int32 = 42 // 已激活建筑数
	homeSubBuildingSel   int32 = 52 // 建筑选项 [建筑名, 选项号]
	homeSubInterBuilding int32 = 55 // 退出建筑互动
	homeSubHomeList      int32 = 80 // 家园列表
	homeSubSceneSell     int32 = 81 // 场景售卖信息
	homeSubSearch        int32 = 85 // 搜索
)

// 出口门菜单两级的回执号与文案键（官服 #52469 / #52486 / #52487）。
const (
	homeDoorOutFunc  int32 = 898000154
	homeDoorYesFunc  int32 = 898000155
	homeDoorSignFunc int32 = 898000156
	homeDoorConfig         = "door_01"
)

const (
	homeSceneConfig    = `ini\scene\adv120`
	homeSceneResource  = "adv120"
	homeBuffSpeed      = "buf_homeaddspeed"
	homeBuffSpring     = "buf_xwq_people"
	homeBuffSweep      = "buf_home_sd"
	homeSpringNPC      = "home_out_xwq_01"
	homeSpringCloth    = "origin_spa_cloth"
	homeSpringSelect   = 1                   // 选项号 1＝ui_HotSpring（0 是 ui_StartInter）
	homeSweepSkill     = "skill_home_gust01" // 访客技能里只有它有抓包（清扫）；02 / 04 是另两种带目标的技能
	homeStayPerTick    = 3
	homeSweepTickCount = 10
	homeLogEnter       = 5 // home_log_rec 子类型：进园
	homeLogSkill       = 1 // home_log_rec 子类型：用家园技能
)

// homeGuestSkills 访客技能栏（extra_skill.ini [9]：技能名, 槽位 1..3）。
var homeGuestSkills = []string{"skill_home_gust01", "skill_home_gust02", "skill_home_gust04"}

// 时长（包级变量：测试调短；官服实测值）。
var (
	homeSkillCastDelay = 1100 * time.Millisecond // 受理到 m205（官服 1.13 秒）
	homeSweepFirstTick = 7 * time.Second         // 清扫 buff 挂上到第一拍 cur_stay
	homeSweepTick      = 6 * time.Second
	homeSpringLife     = 60 * time.Second // 小温泉一次互动
	homeSpeedBuffLife  = 24 * time.Hour   // buf_homeaddspeed 表里没有生命期；离园时摘
)

// homeSpringTicks 小温泉进度拍（官服 #49679…#50088：时刻 / 进度 / 档 / 码 / 剩余秒）。
var homeSpringTicks = []struct {
	at                   time.Duration
	progress, tier, code int32
	countdown            int32
}{
	{0, 0, 4, 103, 57},
	{5 * time.Second, 7210, 4, 103, 51},
	{15 * time.Second, 14420, 4, 103, 41},
	{25 * time.Second, 21490, 2, 101, 31},
	{35 * time.Second, 28560, 2, 101, 22},
	{45 * time.Second, 35560, 1, 100, 11},
	{55 * time.Second, 42560, 1, 100, 1},
}

// homeVisit 一次家园拜访的实例态（cloneInstance.home；事件循环串行访问）。
type homeVisit struct {
	def       homedata.Home
	layout    homedata.Layout
	stay      int32
	buildings map[uint32]homedata.Building // 建筑 NPC 对象号 → 建筑
	goods     [][]entergen.RecordCell      // goods_rec 行（进园簇整推）
	logRows   int                          // home_log_rec 现有行数
	spring    bool                         // 小温泉互动在途
	sweeping  bool                         // 清扫技能 buff 在途
}

func (s *Server) homeCatalog() *homedata.Catalog {
	return homedata.Shared(npcfeed.ResolveRoot())
}

// homeOf 玩家此刻所在的家园拜访（nil＝不在园里）。
func (s *Server) homeOf(pl *Player) *homeVisit {
	if inst := pl.cloneInst; inst != nil && inst.home != nil && strings.EqualFold(inst.resource, pl.roleState.Resource) {
		return inst.home
	}
	return nil
}

// homeStateOf 本人 0x0D 的家园属性（enterContext；不在园里 nil）。
func (s *Server) homeStateOf(pl *Player) *entergen.HomeState {
	if v := s.homeOf(pl); v != nil {
		return &entergen.HomeState{UID: v.def.UID, OwnerName: v.def.OwnerName,
			Group: v.def.Group, EnterType: 2, InOutType: 1}
	}
	return nil
}

// ---- 界面（m151 → m200） ----

// homeMsg m200 一帧（子令打头）。
func homeMsg(sub int32, values ...entergen.CustomValue) []byte {
	frame, err := entergen.CustomMessageFrame(200, append([]entergen.CustomValue{entergen.CustomInt(sub)}, values...)...)
	if err != nil {
		return nil
	}
	return frame
}

// homeTip m1 提示帧（官服对加邻居 14 / 搜索 85 的应答）。
func (s *Server) homeTip(pl *Player, values ...entergen.CustomValue) {
	frame, err := entergen.CustomMessageFrame(1, values...)
	if err != nil {
		return
	}
	s.sendFrames(pl, [][]byte{frame})
}

func (s *Server) handleHomeCustom(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		return
	}
	sub, ok := message.Values[1].ExactInt32()
	if !ok {
		return
	}
	cat := s.homeCatalog()
	text := func(i int) string {
		if i < len(message.Values) {
			return message.Values[i].Text
		}
		return ""
	}
	switch sub {
	case homeSubEntry:
		s.homeEnter(pl, text(2))
	case homeSubQuery, homeSubHireInfo, homeSubBuildingCount:
		if home, ok := cat.Find(text(2)); ok {
			s.sendFrames(pl, homeInfoFrames(home, sub))
		}
	case homeSubNeighbour:
		s.sendFrames(pl, homePubFrames(cat))
	case homeSubRoleHomes:
		s.sendFrames(pl, homeRoleFrames(cat, text(2)))
	case homeSubAddNeighbour:
		if home, ok := cat.Find(text(2)); ok {
			s.homeTip(pl, entergen.CustomInt(1), entergen.CustomString("7911"), entergen.CustomWideString(home.OwnerName))
		}
	case homeSubHomeList:
		page := int32(1)
		if len(message.Values) > 2 {
			page, _ = message.Values[2].ExactInt32()
		}
		s.sendFrames(pl, homeListFrames(cat, page))
	case homeSubSceneSell:
		s.sendFrames(pl, [][]byte{homeMsg(61)})
	case homeSubSearch:
		s.homeTip(pl, entergen.CustomInt(2), entergen.CustomString("ui_homehouse_deal_12"))
	case homeSubBuildingSel:
		if len(message.Values) >= 4 {
			if index, ok := message.Values[3].ExactInt32(); ok {
				s.homeBuildingSelect(pl, text(2), index)
			}
		}
	case homeSubInterBuilding:
		s.homeSpringEnd(pl, s.homeOf(pl))
	default:
		s.trace("home: m151 子令 %d 零应答 client=%d", sub, pl.Conn1) // 93 / 87 官服也零应答
	}
}

// homeInfoFrames m200 3（概要 27 值）/ 16（雇佣）/ 23（已激活建筑数），按子令挑一帧。
func homeInfoFrames(h homedata.Home, sub int32) [][]byte {
	switch sub {
	case homeSubQuery:
		return [][]byte{homeMsg(3,
			entergen.CustomString(h.UID), entergen.CustomWideString(h.Name), entergen.CustomInt(int32(h.LayoutID)),
			entergen.CustomString(h.OwnerGUID), entergen.CustomWideString("-1"), entergen.CustomInt(int32(h.Scene)),
			entergen.CustomInt(int32(h.SignID)), entergen.CustomInt(int32(h.Group)), entergen.CustomObject(0, 0),
			entergen.CustomInt(0), entergen.CustomString(h.UID), entergen.CustomInt(int32(h.Level)),
			entergen.CustomInt(2), entergen.CustomInt(int32(h.Stay)), entergen.CustomInt(int32(h.Pretty)),
			entergen.CustomInt(int32(rolestate.OLEDayOf(time.Now()))), entergen.CustomInt64(0), entergen.CustomInt(0), // home_des＝当天
			entergen.CustomInt(int32(h.FengShui)), entergen.CustomInt(int32(h.OutLevel)),
			entergen.CustomInt(int32(h.OutPretty)), entergen.CustomInt(2),
			entergen.CustomInt(0), entergen.CustomInt(0), entergen.CustomInt(0), entergen.CustomInt(0))}
	case homeSubHireInfo:
		return [][]byte{homeMsg(16, entergen.CustomString(h.UID), entergen.CustomInt(0), entergen.CustomInt(1),
			entergen.CustomInt(0), entergen.CustomInt(1), entergen.CustomInt(0), entergen.CustomInt(40),
			entergen.CustomInt(0), entergen.CustomInt(0), entergen.CustomInt(0))}
	}
	return [][]byte{homeMsg(23, entergen.CustomString(h.UID), entergen.CustomInt(int32(len(h.Buildings))))}
}

// homePubFrames m200 68 公开拜访列表：[68, 0, (家园UID, 名, 主人GUID, 主人名, 公开四值)×N]。
func homePubFrames(cat *homedata.Catalog) [][]byte {
	values := []entergen.CustomValue{entergen.CustomInt(0)}
	for _, h := range cat.Homes() {
		if h.Pub == nil {
			continue
		}
		values = append(values, entergen.CustomString(h.UID), entergen.CustomWideString(h.Name),
			entergen.CustomString(h.OwnerGUID), entergen.CustomWideString(h.OwnerName))
		for _, n := range h.Pub {
			values = append(values, entergen.CustomInt(n))
		}
	}
	return [][]byte{homeMsg(68, values...)}
}

// homeRoleFrames m200 4 按主人名查：[4, 查询名, (家园UID, 名, 主人名, 状态 2, 地契, 等级, 室外等级)×N]。
func homeRoleFrames(cat *homedata.Catalog, owner string) [][]byte {
	values := []entergen.CustomValue{entergen.CustomWideString(owner)}
	for _, h := range cat.ByOwner(owner) {
		values = append(values, entergen.CustomString(h.UID), entergen.CustomWideString(h.Name),
			entergen.CustomWideString(h.OwnerName), entergen.CustomInt(2), entergen.CustomInt(int32(h.SignID)),
			entergen.CustomInt(int32(h.Level)), entergen.CustomInt(int32(h.OutLevel)))
	}
	return [][]byte{homeMsg(4, values...)}
}

// homeListFrames m200 60 家园列表：[60, 0, 总数, 页, 本包条数, (11 值)×N]。客户端按页号
// 自己从整包里切 8 行一页（form_home.lua receive_home_data），所以页号 ≥1 每包都给全量。
// 每条＝家园UID / 名 / 等级 / 户型风格 / 地契 / 华丽 / 风水 / 废弃期 / 主人名 / 室外等级 / 室外华丽。
func homeListFrames(cat *homedata.Catalog, page int32) [][]byte {
	homes, total := cat.Homes(), int32(len(cat.Homes()))
	if page < 1 {
		homes = nil
	}
	values := []entergen.CustomValue{entergen.CustomInt(0), entergen.CustomInt(total), entergen.CustomInt(page),
		entergen.CustomInt(int32(len(homes)))}
	for _, h := range homes {
		style := 0
		if lay, ok := cat.Layout(h.LayoutID); ok {
			style = lay.Style
		}
		values = append(values, entergen.CustomString(h.UID), entergen.CustomWideString(h.Name),
			entergen.CustomInt(int32(h.Level)), entergen.CustomInt(int32(style)), entergen.CustomInt(int32(h.SignID)),
			entergen.CustomInt(int32(h.Pretty)), entergen.CustomInt(int32(h.FengShui)), entergen.CustomInt(0),
			entergen.CustomWideString(h.OwnerName), entergen.CustomInt(int32(h.OutLevel)),
			entergen.CustomInt(int32(h.OutPretty)))
	}
	return [][]byte{homeMsg(60, values...)}
}

// ---- 进园 ----

// homeEnter m151 2 [家园UID, 方式]：官服读条 m25 → cloneFlowDuration 后 m26 才切图。
func (s *Server) homeEnter(pl *Player, uid string) {
	uid = strings.TrimSpace(uid)
	cat := s.homeCatalog()
	home, ok := cat.Find(uid)
	if !ok {
		s.trace("home: 进园拒：%q 不在清单 client=%d", uid, pl.Conn1)
		return
	}
	lay, ok := cat.Layout(home.LayoutID)
	if !ok || lay.Door == [4]float64{} {
		s.trace("home: 进园拒：%s 户型 %d 无落点 client=%d", home.Name, home.LayoutID, pl.Conn1)
		return
	}
	if pl.cloneInst != nil || pl.cloneFlow != nil || s.sceneSwitchInFlight(pl) {
		s.trace("home: 进园拒：读条 / 实例 / 切图在途 client=%d", pl.Conn1)
		return
	}
	flow, err := entergen.CustomMessageFrame(entergen.ServerCustomBeginCurse,
		entergen.CustomInt(3000), entergen.CustomString("flow_prepare"), entergen.CustomString("Enter_Home_Flow"))
	if err != nil {
		return
	}
	s.sendToClient(pl, flow)
	state := &cloneFlowState{source: "home:" + uid, at: time.Now()}
	pl.cloneFlow = state
	s.afterReal(cloneFlowDuration, func() {
		s.onEventLoop(func() {
			if pl.cloneFlow != state {
				return // 已被断线 / 后续请求摘除
			}
			pl.cloneFlow = nil
			if end, err := entergen.CustomMessageFrame(entergen.ServerCustomEndCurse); err == nil {
				s.sendToClient(pl, end)
			}
			s.homeEnterNow(pl, home, lay)
		})
	})
}

// homeEnterNow 读条到点：建实例（锚点＝此刻位置）→ 旧对象上五条 CurHome* 0x10 → 切图。
func (s *Server) homeEnterNow(pl *Player, home homedata.Home, lay homedata.Layout) {
	dest := sceneDestination{Config: homeSceneConfig, Resource: homeSceneResource,
		Position: [4]float64{lay.Door[0], lay.Door[1], lay.Door[2], math.Mod(lay.Door[3]+2*math.Pi, 2*math.Pi)}}
	inst := s.cloneCreate(pl, dest, 0)
	inst.home = &homeVisit{def: home, layout: lay, stay: int32(home.Stay), buildings: map[uint32]homedata.Building{}}
	s.homeBuildCatalog(inst)
	b := newFrameBuilder(pl)
	b.prop("CurHomeUID", entergen.StringValue(home.UID))
	b.prop("CurHomeOwnerName", entergen.WideValue(home.OwnerName))
	b.prop("CurHomeGroup", entergen.Int32Value(int32(home.Group)))
	b.prop("EnterHomeType", entergen.Int32Value(2))
	b.prop("CurHomeInOutType", entergen.Int32Value(1))
	s.sendFrames(pl, b.frames)
	dest.Instance = inst.no
	if err := s.transferPlayer(pl, dest, "home 151-2"); err != nil {
		s.trace("home: 进园 %s 切图失败 client=%d: %v", home.Name, pl.Conn1, err)
		cloneDropInstance(pl)
		s.cloneDestroyInstance(inst)
	}
}

// homeBuildCatalog 实例目录：adv120 静态摆放 ＋ 管家 / 已激活建筑 / 动物 / 家具，
// 家具同时落 goods_rec 行（对象号取本实例的分号）。
func (s *Server) homeBuildCatalog(inst *cloneInstance) {
	v := inst.home
	proto := s.sceneNPCCatalog(inst.dir)
	catalog := &npcCatalog{dir: inst.key, sceneID: proto.sceneID, stats: proto.stats, bind: proto.bind, instance: true}
	if proto.ident != nil {
		catalog.ident = npcfeed.SceneIdentFrom(proto.sceneID, proto.identBaseIndex, proto.identBaseSerial)
	}
	catalog.owners = make(map[uint32]uint32, len(proto.owners))
	spawns := append([]npcfeed.Spawn(nil), proto.spawns...)
	templates, combat, err := npcfeed.LoadStore(npcfeed.ResolveRoot())
	if err != nil {
		s.trace("home: NPC 模板装载失败，%s 只有静态摆放: %v", inst.key, err)
	}
	place := func(npc homedata.NPC, building *homedata.Building, furniture *homedata.Furniture) {
		if err != nil {
			return
		}
		spawn, serr := npcfeed.SpawnFromTemplate(templates, combat, npc.ConfigID, nil, nil, 0,
			float32(npc.X), float32(npc.Y), float32(npc.Z), float32(npc.Orient))
		if serr != nil {
			s.trace("home: %s 模板生成失败: %v", npc.ConfigID, serr)
			return
		}
		if catalog.ident != nil {
			spawn.ObjectID, spawn.OwnerID, _ = catalog.ident.Alloc(npcfeed.SceneIdentNPCUnits)
		} else if spawn.ObjectID, spawn.OwnerID, serr = s.dynamic.allocFixed(); serr != nil {
			s.trace("home: 动态对象号耗尽: %v", serr)
			return
		}
		spawns = append(spawns, spawn)
		if building != nil {
			v.buildings[spawn.ObjectID] = *building
		}
		if furniture != nil {
			v.goods = append(v.goods, []entergen.RecordCell{
				entergen.RecordString(furniture.UID), entergen.RecordString(furniture.ConfigID),
				entergen.RecordFloat32(float32(furniture.X)), entergen.RecordFloat32(float32(furniture.Y)),
				entergen.RecordFloat32(float32(furniture.Z)), entergen.RecordFloat32(float32(furniture.Orient)),
				entergen.RecordInt64(int64(spawn.ObjectID) | int64(spawn.OwnerID)<<32), entergen.RecordByte(uint32(furniture.Flag))})
		}
	}
	lay := v.layout
	if lay.Order.NPC != "" { // 111 / 112 两种大户型表里没有管家
		place(homedata.NPC{ConfigID: lay.Order.NPC, X: lay.Order.X, Y: lay.Order.Y, Z: lay.Order.Z, Orient: lay.Order.Orient}, &lay.Order, nil)
	}
	for _, name := range v.def.Buildings {
		if b, ok := lay.Buildings[name]; ok {
			place(homedata.NPC{ConfigID: b.NPC, X: b.X, Y: b.Y, Z: b.Z, Orient: b.Orient}, &b, nil)
		}
	}
	for _, npc := range v.def.Extras {
		place(npc, nil, nil)
	}
	for i := range v.def.Furniture {
		f := &v.def.Furniture[i]
		place(homedata.NPC{ConfigID: f.ConfigID, X: f.X, Y: f.Y, Z: f.Z, Orient: f.Orient}, nil, f)
	}
	catalog.spawns = spawns
	for _, spawn := range spawns {
		catalog.owners[spawn.ObjectID] = spawn.OwnerID
	}
	npcCatalogMu.Lock()
	npcCatalogCache[strings.ToLower(inst.key)] = catalog
	npcCatalogMu.Unlock()
	s.trace("home: 实例 %s 就绪 %s（家具 %d / 建筑 %d）", inst.key, v.def.Name, len(v.goods), len(v.buildings))
}

// homeMineRows homemine_main_rec 五行 [号, 0, 1]（官服 #48460）。
func homeMineRows() [][]entergen.RecordCell {
	rows := make([][]entergen.RecordCell, 5)
	for i := range rows {
		rows[i] = []entergen.RecordCell{entergen.RecordInt(uint32(i + 1)), entergen.RecordInt(0), entergen.RecordInt(1)}
	}
	return rows
}

// homeEnterTail 进园就绪簇（sceneswitch.go reentryReady：就绪信息之后）：返回发出帧数。
func (s *Server) homeEnterTail(pl *Player) int {
	v := s.homeOf(pl)
	if v == nil {
		return 0
	}
	b := newFrameBuilder(pl)
	b.prop("GroupID", entergen.Int32Value(int32(v.def.Group)))
	b.add(entergen.HomeViewCreateFrame(int32(v.def.LayoutID), int32(v.def.Level), int32(v.def.MaxStay), v.stay))
	for _, table := range []struct {
		record uint16
		rows   [][]entergen.RecordCell
	}{
		{entergen.HomeRecordGoods(), v.goods},
		{entergen.HomeRecordLog(), nil},
		{entergen.HomeRecordMine(), homeMineRows()},
	} {
		b.frames = append(b.frames, entergen.HomeRecordMountFrame(table.record))
		b.add(entergen.HomeRecordRowsFrame(table.record, 0, table.rows))
	}
	skills := []entergen.CustomValue{entergen.CustomInt(0), entergen.CustomInt(9)}
	for i, skill := range homeGuestSkills {
		skills = append(skills, entergen.CustomString(skill), entergen.CustomInt(int32(i+1)))
	}
	b.custom(504, skills...)
	sent := len(b.frames)
	s.sendFrames(pl, b.frames)
	s.sendFrames(pl, s.rideAddBuffFrames(pl, homeBuffSpeed, int(homeSpeedBuffLife/time.Millisecond), 0))
	s.homeVisitOnlyBuff(pl, homeBuffSpeed)
	sent += s.homeLogPush(pl, v, homeLogEnter, "", "")
	if frame, err := entergen.HomeViewEventFlagFrame(); err == nil {
		s.sendFrames(pl, [][]byte{frame})
		sent++
	}
	return sent
}

// homeLogPush home_log_rec 追加一行 [时刻, 名, 2, 子类型, 键, 名]（进园 / 用家园技能）。
func (s *Server) homeLogPush(pl *Player, v *homeVisit, subtype int32, key, name string) int {
	frame, err := entergen.HomeRecordRowFrame(entergen.HomeRecordLog(), v.logRows, []entergen.RecordCell{
		entergen.RecordInt64(time.Now().Unix()), entergen.RecordString(pl.Name), entergen.RecordInt(2),
		entergen.RecordInt(uint32(subtype)), entergen.RecordString(key), entergen.RecordString(name)})
	if err != nil {
		s.trace("home: home_log_rec 行编码失败 client=%d: %v", pl.Conn1, err)
		return 0
	}
	v.logRows++
	s.sendFrames(pl, [][]byte{frame})
	return 1
}

// homeExit 离园收尾（cloneLeave / transferPlayer 把人从家园实例切走时调）：互动收束 →
// 摘 buf_homeaddspeed → 删视图 112 → 撤访客技能栏 m504 [1,8/9/10]（官服 #52509–52516）。
func (s *Server) homeExit(pl *Player, inst *cloneInstance) {
	v := inst.home
	if v == nil {
		return
	}
	s.homeSpringEnd(pl, v)
	s.homeSweepEnd(pl, v)
	b := newFrameBuilder(pl)
	b.frames = append(b.frames, s.qgRemoveBuffFrames(pl, homeBuffSpeed)...)
	b.frames = append(b.frames, entergen.DeleteViewFrame(entergen.HomeViewID))
	for _, kind := range []int32{8, 9, 10} {
		b.custom(504, entergen.CustomInt(1), entergen.CustomInt(kind))
	}
	s.sendFrames(pl, b.frames)
}

// homeVisitOnlyBuff 把一条家园 buff 标成下线清：表里 buf_homeaddspeed / buf_home_sd 是
// OffLineClear=0（跨登录保留），但它们属于这次拜访——园里下线不切图，存档会带着它，
// 重登人回在园外却挂着近一天的加速。
func (s *Server) homeVisitOnlyBuff(pl *Player, id string) {
	s.withBuffs(playerHandle(pl), func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == id {
				(*list)[i].offLineClear = true
			}
		}
	})
	s.syncPanelBuffs(pl)
}

// ---- 园内交互 ----

// homeMenuServices 出口门的「离开家园」行（npcinteract.go 菜单服务列）。
func (s *Server) homeMenuServices(pl *Player, spawn npcfeed.Spawn) []npcService {
	if s.homeOf(pl) == nil || !strings.EqualFold(spawn.ConfigID, homeDoorConfig) {
		return nil
	}
	return []npcService{{funcID: homeDoorOutFunc, textID: "ui_home_out"}}
}

// homeMenuSelect 出口门菜单第二段：第一级「离开家园」→ 第二级确认窗；「确认」→ 回锚点。
func (s *Server) homeMenuSelect(pl *Player, menu *npcActiveMenu, funcID int32) bool {
	if s.homeOf(pl) == nil {
		return false
	}
	switch funcID {
	case homeDoorOutFunc:
		s.closeNPCTalk(pl)
		menu.services = []npcService{
			{funcID: homeDoorYesFunc, textID: "ui_home_out_yes"},
			{funcID: homeDoorSignFunc, textID: "ui_home_out_to_sign_npc"},
		}
		s.sendFrames(pl, homeTalkFrames(menu, "ui_home_out_title", menu.services))
		return true
	case homeDoorYesFunc:
		s.closeNPCTalk(pl)
		s.clearNPCMenu(pl)
		if inst := pl.cloneInst; inst != nil && inst.home != nil {
			if err := s.cloneLeave(pl, "home door"); err != nil {
				s.trace("home: 离园失败 client=%d: %v", pl.Conn1, err)
			}
		}
		return true
	case homeDoorSignFunc:
		// 「去找签到 NPC」：官服后续未拍到，按关窗处理。
		s.closeNPCTalk(pl)
		s.clearNPCMenu(pl)
		return true
	}
	return false
}

// homeTalkFrames 对话窗帧族：m4 / m5 文案键 / m6 选项×N / m6 离开 / m7 对象。
func homeTalkFrames(menu *npcActiveMenu, title string, services []npcService) [][]byte {
	frames := [][]byte{mustHome(entergen.CustomMessageFrame(4)), mustHome(entergen.CustomMessageFrame(5, entergen.CustomString(title)))}
	for _, svc := range services {
		frames = append(frames, mustHome(entergen.CustomMessageFrame(6,
			entergen.CustomInt(svc.funcID), entergen.CustomString(svc.textID))))
	}
	frames = append(frames, mustHome(entergen.CustomMessageFrame(6, entergen.CustomInt(600000000), entergen.CustomString("ui_exit"))),
		mustHome(entergen.CustomMessageFrame(7, entergen.CustomObject(menu.objectID, menu.ownerID))))
	return frames
}

func mustHome(frame []byte, err error) []byte {
	if err != nil {
		return nil
	}
	return frame
}

// homeBuildingWindow 点家园建筑：对话窗之后追加建筑选项窗 m200 32（官服 #49645）。
func (s *Server) homeBuildingWindow(pl *Player, spawn npcfeed.Spawn) {
	inst := pl.cloneInst
	if inst == nil || inst.home == nil {
		return
	}
	b, ok := inst.home.buildings[spawn.ObjectID]
	if !ok || len(b.Select) == 0 {
		return
	}
	values := []entergen.CustomValue{entergen.CustomString(b.Name), entergen.CustomInt(0), entergen.CustomInt(0)}
	for _, item := range b.Select {
		values = append(values, entergen.CustomString(item))
	}
	s.sendFrames(pl, [][]byte{homeMsg(32, values...)})
}

// homeBuildingSelect m151 52 [建筑名, 选项号]：只接小温泉的 ui_HotSpring。
func (s *Server) homeBuildingSelect(pl *Player, name string, index int32) {
	v := s.homeOf(pl)
	if v == nil {
		return
	}
	if b, ok := v.layout.Buildings[name]; ok && b.NPC == homeSpringNPC && index == homeSpringSelect {
		s.homeSpringStart(pl, v)
	}
}

// ---- 小温泉 ----

func (s *Server) homeSpringStart(pl *Player, v *homeVisit) {
	if v.spring {
		return
	}
	v.spring = true
	pos := pl.roleState.Position
	b := newFrameBuilder(pl)
	b.location(float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3]))
	b.prop("CantBeAttack", entergen.ByteValue(1))
	b.prop("CantAttack", entergen.ByteValue(1))
	b.prop("CantMove", entergen.ByteValue(1))
	b.prop("State", entergen.StringValue("interact600"))
	b.prop("WorkCloth", entergen.StringValue(homeSpringCloth))
	s.sendFrames(pl, b.frames)
	s.sendFrames(pl, s.rideAddBuffFrames(pl, homeBuffSpring, int(homeSpringLife/time.Millisecond), 0))
	s.homeSpringProgress(pl, 0)
	for i := 1; i < len(homeSpringTicks); i++ {
		i := i
		s.afterReal(homeSpringTicks[i].at, func() {
			s.onEventLoop(func() {
				if v.spring && s.homeOf(pl) == v {
					s.homeSpringProgress(pl, i)
				}
			})
		})
	}
	s.afterReal(homeSpringLife, func() {
		s.onEventLoop(func() {
			if v.spring && s.homeOf(pl) == v {
				s.homeSpringEnd(pl, v)
			}
		})
	})
}

func (s *Server) homeSpringProgress(pl *Player, i int) {
	t := homeSpringTicks[i]
	s.sendFrames(pl, [][]byte{homeMsg(35, entergen.CustomInt(0), entergen.CustomInt(t.progress),
		entergen.CustomInt(100000), entergen.CustomInt(t.tier), entergen.CustomInt(t.code), entergen.CustomInt(t.countdown))})
}

// homeSpringEnd 互动收束：摘 buf_xwq_people、还原动作 / 泡泉服 / Cant*、关进度窗 m200 [35,1]。
func (s *Server) homeSpringEnd(pl *Player, v *homeVisit) {
	if v == nil || !v.spring {
		return
	}
	v.spring = false
	b := newFrameBuilder(pl)
	b.frames = append(b.frames, s.qgRemoveBuffFrames(pl, homeBuffSpring)...)
	b.prop("State", entergen.StringValue(""))
	b.prop("WorkCloth", entergen.StringValue(""))
	b.prop("CantBeAttack", entergen.ByteValue(0))
	b.prop("CantAttack", entergen.ByteValue(0))
	b.prop("CantMove", entergen.ByteValue(0))
	s.sendFrames(pl, b.frames)
	s.sendFrames(pl, [][]byte{homeMsg(35, entergen.CustomInt(1))})
}

// ---- 访客技能（m561） ----

// handleExtraSkill C2S 561 [561, 类型, 槽位]：只接家园访客技能栏（类型 9；8＝园主、
// 10＝梁上君子未做）。
func (s *Server) handleExtraSkill(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 3 {
		return
	}
	kind, ok1 := message.Values[1].ExactInt32()
	slot, ok2 := message.Values[2].ExactInt32()
	if !ok1 || !ok2 || kind != 9 || s.homeOf(pl) == nil || slot < 1 || slot > int32(len(homeGuestSkills)) {
		return
	}
	s.homeSkillUse(pl, homeGuestSkills[slot-1])
}

// homeSkillUse 访客技能受理（坐骑技的同款冷却闸）：冷却行 → CurSkillID → m20 →
// 日志行；homeSkillCastDelay 后 m205 ＋ 锁动作 ＋ 清扫 buff，随后 cur_stay 每拍 +3。
// 只有 skill_home_gust01（清扫）有抓包；02 / 04 是另两种带目标的技能，效果未知，先不接。
func (s *Server) homeSkillUse(pl *Player, skill string) {
	inst := pl.cloneInst
	def, ok := s.skillDefinition(pl, skill)
	if !ok || inst == nil || inst.home == nil {
		return
	}
	if skill != homeSweepSkill {
		s.trace("home: 访客技能 %s 未接 client=%d", skill, pl.Conn1)
		return
	}
	st := &pl.combat
	nowMS := filetimeMS(combatNow())
	self := playerHandle(pl).ID
	b := newFrameBuilder(pl)
	st.mu.Lock()
	if st.curSkill != "" || st.locked {
		st.mu.Unlock()
		s.rideTip(pl, rideTipCooldown)
		return
	}
	sweep, rows := sweepCooldowns(b.ident.objectID, b.ident.ownerID, st.cooldowns, def, nowMS)
	st.cooldowns = rows
	if cooldownGate(st.cooldowns, st.lastTaoLu, def, nowMS) != "" {
		st.mu.Unlock()
		s.rideTip(pl, rideTipCooldown)
		return
	}
	rowFrames, rows, err := writeCooldownRows(b.ident.objectID, b.ident.ownerID, st.cooldowns, def, nowMS)
	if err != nil {
		st.mu.Unlock()
		s.trace("home: 技能 %s 冷却行编码失败 client=%d: %v", skill, pl.Conn1, err)
		return
	}
	st.cooldowns = rows
	st.lastTaoLu, st.curSkill = def.TaoLu, def.ID
	st.castSeq++
	seq := st.castSeq
	b.frames = append(b.frames, sweep...)
	b.frames = append(b.frames, rowFrames...)
	b.prop("CurSkillID", entergen.StringValue(skill))
	b.skillTarget(self, st)
	st.mu.Unlock()
	b.custom(20, b.selfValue(), entergen.CustomString("logoin_stand_2"), b.selfValue(),
		entergen.CustomInt(0), entergen.CustomFloat64(0))
	s.sendFrames(pl, b.frames)
	s.homeLogPush(pl, inst.home, homeLogSkill, skill, pl.Name)
	v := inst.home
	s.afterReal(homeSkillCastDelay, func() {
		s.onEventLoop(func() {
			// 这一招已被别的出招顶掉（被打断后马上出下一招）就不碰 curSkill——
			// 坐骑冲锋收束的同款守卫（mount.go）。
			st.mu.Lock()
			same := st.curSkill == skill && st.castSeq == seq
			if same {
				st.curSkill = ""
			}
			st.mu.Unlock()
			if !same || s.homeOf(pl) != v {
				return
			}
			b := newFrameBuilder(pl)
			b.custom(205, b.selfValue(), entergen.CustomString(skill), b.selfValue())
			b.prop("CurSkillID", entergen.StringValue(""))
			b.prop("CantAttack", entergen.ByteValue(1))
			b.prop("CantMove", entergen.ByteValue(1))
			b.prop("CantUseQingGong", entergen.ByteValue(1))
			b.prop("State", entergen.StringValue("offact001"))
			b.frames = append(b.frames, s.rideAddBuffFrames(pl, homeBuffSweep, 0, 1)...)
			s.homeVisitOnlyBuff(pl, homeBuffSweep)
			b.prop("CurSkillTarget", entergen.ObjectValue(0, 0))
			s.sendFrames(pl, b.frames)
			markSkillTarget(pl, 0)
			s.homeSweepStart(pl, v)
		})
	})
}

// homeSweepStart 清扫的耐久拍：homeSweepFirstTick 后第一拍，每 homeSweepTick 一拍。
func (s *Server) homeSweepStart(pl *Player, v *homeVisit) {
	if v.sweeping {
		return
	}
	v.sweeping = true
	s.afterReal(homeSweepFirstTick, func() { s.homeSweepTick(pl, v, 1) })
}

func (s *Server) homeSweepTick(pl *Player, v *homeVisit, n int) {
	s.onEventLoop(func() {
		if !v.sweeping || pl.State != PlOnline {
			return
		}
		v.stay = min(v.stay+homeStayPerTick, int32(v.def.MaxStay))
		if frame, err := entergen.HomeViewStayFrame(v.stay); err == nil {
			s.sendFrames(pl, [][]byte{frame})
		}
		if n < homeSweepTickCount {
			s.afterReal(homeSweepTick, func() { s.homeSweepTick(pl, v, n+1) })
			return
		}
		s.homeSweepEnd(pl, v)
	})
}

// homeSweepEnd 清扫收束：摘 buf_home_sd、还原动作与 Cant*（官服 #50641–50646）。
func (s *Server) homeSweepEnd(pl *Player, v *homeVisit) {
	if v == nil || !v.sweeping {
		return
	}
	v.sweeping = false
	b := newFrameBuilder(pl)
	b.frames = append(b.frames, s.qgRemoveBuffFrames(pl, homeBuffSweep)...)
	b.prop("State", entergen.StringValue(""))
	b.prop("CantAttack", entergen.ByteValue(0))
	b.prop("CantMove", entergen.ByteValue(0))
	b.prop("CantUseQingGong", entergen.ByteValue(0))
	s.sendFrames(pl, b.frames)
}
