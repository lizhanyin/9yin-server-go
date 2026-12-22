package fssoloworld

// home_test.go 家园拜访（home.go）：面板应答 → 读条进园（adv120 实例、四属性 0x0B、
// 就绪簇家园尾）→ 建筑选项窗 / 小温泉互动 → 出口门两级菜单回锚点；清扫耐久拍。

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/homedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

const homeSampleUID = "3E2743013C014D0389B86030CA6943E6" // 丐帮百兽庄（样本家园）

// writeHomeTree 合成数据根：户型 105（户外门 / 管家 / 温泉 / 琴房两座建筑）、adv120
// 摆一只出口门、样本家园用到的一部分模板（温泉 / 管家 / 琴房 / 门 / 两件家具）。
func writeHomeTree(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("share/Home/homebaseconf.ini", "[105]\nstyle=4\nout_door_O=-1.570\nout_door_X=-2945.781\nout_door_Y=38.192\n"+
		"out_door_Z=-6337.355\nout_door_max_level=3\nhome_order_npc=npc_HomeOrder_01,-3080.358,27.000,-6378.613,1.005\n"+
		"building3=Qin,-2990.365,30.380,-6304.846,3.046,9833\nbuilding5=HotSpring,-2985.510,29.242,-6364.325,0.361,9828\n")
	write("share/Home/homebuilding.ini", "[HotSpring]\nnpc = home_out_xwq_01\nselect = ui_StartInter,ui_HotSpring\n"+
		"[Qin]\nnpc = npc_homelifejob_003\nselect = ui_select_qin\n")
	write("share/creator/npc_creator/adv120/commonnpc.xml", `
<root>
  <staticcreator>
    <item No="F" x="-3133.76" y="18.942" z="-6407.103" ay="0" id="door_01"/>
  </staticcreator>
</root>`)
	write("share/npc/npcconfig/homenpc/homenpc.txt",
		"NPC编号\tini注释名称\t脚本\t战斗编号\t模型\nSTRING\tSTRING\tSTRING\tSTRING\tSTRING\n"+
			"ID\tName\tscript\tFightID\tResource\n"+
			"door_01\t传送门\tCommonNpc\t\tnpc\\funcnpc019\n"+
			"home_out_xwq_01\t户外小温泉\tInterBuildingNpc\t\tnpc\\itemnpc1172\n"+
			"npc_homelifejob_003\t琴房\tHomeLifeNpc\t\tnpc\\box001\n"+
			"npc_HomeOrder_01\t管家\tHomeOrderNpc\t\tnpc\\worldnpc245\n"+
			"home_zhuangshi_sd_001\t装饰\tFurnitureNpc\t\tnpc\\npcitem912\n"+
			"home_tree_001\t树\tFurnitureNpc\t\tnpc\\npcitem1055\n")
	write("ini/Npc/NpcTemplate.xml", `<root/>`)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	npcfeed.ResetStore()
	t.Cleanup(npcfeed.ResetStore)
}

// homeFixture 玩家站在世界场景里，数据根是合成家园树；返回帧捕获。
func homeFixture(t *testing.T) (*Server, *Player, func() [][]byte) {
	t.Helper()
	writeHomeTree(t)
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(51, 0, "")
	pl.Name = "徐子兮"
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState.Scene = `ini\scene\born03_yanyuzhuang`
	pl.roleState.Resource = "born03_yanyuzhuang"
	pl.roleState.Position = [4]float64{100, 5, 200, 1.5}
	catalog := s.sceneNPCCatalog(pl.roleState.Resource)
	pl.npcMu.Lock()
	pl.npcScene, pl.npcVisible = catalog.dir, map[uint32]bool{}
	pl.npcMu.Unlock()
	prevGap, prevFlow := sceneSwitchGap, cloneFlowDuration
	sceneSwitchGap, cloneFlowDuration = 5*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() {
		sceneSwitchGap, cloneFlowDuration = prevGap, prevFlow
		drainSceneSwitch(pl)
	})
	var sent [][]byte
	clientSendObserver = func(_ *Player, frame []byte) { sent = append(sent, frame) }
	t.Cleanup(func() { clientSendObserver = nil })
	return s, pl, func() [][]byte { return append([][]byte(nil), sent...) }
}

// homeSend 给玩家发一条 C2S 自定义消息，返回这次新收到的帧。
func homeSend(t *testing.T, s *Server, pl *Player, dump func() [][]byte, id int32, values ...entergen.CustomValue) [][]byte {
	t.Helper()
	frame, err := entergen.CustomMessageFrame(id, values...)
	if err != nil {
		t.Fatal(err)
	}
	before := len(dump())
	if !s.clientCustom(pl, frame) {
		t.Fatal("自定义消息被拒")
	}
	return dump()[before:]
}

// homeClickNPC 走真实的 op07 点击链（funcID 0＝开窗），返回这次新收到的帧。
func homeClickNPC(t *testing.T, s *Server, pl *Player, dump func() [][]byte, spawn npcfeed.Spawn, funcID int32) [][]byte {
	t.Helper()
	before := len(dump())
	if !s.handleNPCObjectRequest(pl, npcObjectRequest{ObjectID: spawn.ObjectID, OwnerID: spawn.OwnerID, FuncID: funcID}) {
		t.Fatal("NPC 点击被拒")
	}
	return dump()[before:]
}

// homeOpFrames 帧流里指定 op 的帧。
func homeOpFrames(sent [][]byte, op byte) [][]byte {
	var out [][]byte
	for _, frame := range sent {
		if len(frame) > 0 && frame[0] == op {
			out = append(out, frame)
		}
	}
	return out
}

// homeHasFrame 帧流里要有这一帧（逐字节）。
func homeHasFrame(t *testing.T, frames [][]byte, want []byte, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if !homeFramesHave(frames, want) {
		t.Fatalf("缺帧 % x", want)
	}
}

// homePropFrame 本人一条 0x10 的线型（与发帧同一套累加器）。
func homePropFrame(pl *Player, name string, value entergen.PropertyValue) []byte {
	b := newFrameBuilder(pl)
	b.prop(name, value)
	return b.frames[0]
}

// homeHasProp 帧流里要有本人的这条 0x10。
func homeHasProp(t *testing.T, pl *Player, frames [][]byte, name string, value entergen.PropertyValue) {
	t.Helper()
	homeHasFrame(t, frames, homePropFrame(pl, name, value), nil)
}

// homeWaitFrame 等帧流里出现这一帧（事件循环上的异步回调）。
func homeWaitFrame(t *testing.T, dump func() [][]byte, want []byte) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !homeFramesHave(dump(), want) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	homeHasFrame(t, dump(), want, nil)
}

// homeReady 等切图间隙过、驱动就绪簇（客户端 0x09 的等价物）。
func homeReady(t *testing.T, s *Server, pl *Player) {
	t.Helper()
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
}

// homeSpawn 实例目录里按 ConfigID 找摆放。
func homeSpawn(t *testing.T, s *Server, key, configID string) npcfeed.Spawn {
	t.Helper()
	for _, spawn := range s.sceneNPCCatalog(key).spawns {
		if spawn.ConfigID == configID {
			return spawn
		}
	}
	t.Fatalf("摆放 %s 不在 %s 目录", configID, key)
	return npcfeed.Spawn{}
}

// homeRecordRows 数视图对象上（target 3）某张记录的整行加帧：[起始行, 行数]。
func homeRecordRows(frames [][]byte, record uint16) [][2]uint16 {
	var out [][2]uint16
	for _, frame := range frames {
		if len(frame) >= 16 && frame[0] == 0x11 && frame[1] == 3 && binary.LittleEndian.Uint16(frame[10:]) == record {
			out = append(out, [2]uint16{binary.LittleEndian.Uint16(frame[12:]), binary.LittleEndian.Uint16(frame[14:])})
		}
	}
	return out
}

func TestHomePanelReplies(t *testing.T) {
	s, pl, dump := homeFixture(t)
	cat := s.homeCatalog()
	home, ok := cat.Find(homeSampleUID)
	if !ok {
		t.Fatal("样本家园不在清单")
	}
	// 概要 m200 3：消息号＋子令＋25 值（解码值列表打头是 200，下标＝子令后的位序＋2）；
	// 家园 UID / 名 / 户型 / 地契 / 等级 / 耐久。
	query := entryCustomFrames(homeSend(t, s, pl, dump, 151, entergen.CustomInt(5), entergen.CustomString(homeSampleUID)), 200)
	if len(query) != 1 {
		t.Fatalf("应回一帧 m200: %d", len(query))
	}
	q := query[0].Values
	if len(q) != 28 || q[1].Int32 != 3 || q[2].Text != homeSampleUID || q[3].Text != home.Name ||
		q[4].Int32 != int32(home.LayoutID) || q[8].Int32 != int32(home.SignID) || q[12].Text != homeSampleUID ||
		q[13].Int32 != int32(home.Level) || q[15].Int32 != int32(home.Stay) {
		t.Fatalf("m200 3 = %d 值 %v", len(q), q)
	}
	// 按主人名 m200 4：[4, 名, 7 值×N]。
	own := cat.ByOwner(home.OwnerName)
	role := entryCustomFrames(homeSend(t, s, pl, dump, 151, entergen.CustomInt(7), entergen.CustomWideString(home.OwnerName)), 200)
	if len(role) != 1 || len(role[0].Values) != 3+7*len(own) || role[0].Values[1].Int32 != 4 ||
		role[0].Values[2].Text != home.OwnerName || role[0].Values[3].Text != homeSampleUID {
		t.Fatalf("m200 4: %+v", role)
	}
	// 公开拜访 m200 68：[68, 0, 8 值×公开家园数]。
	pubHomes := 0
	for _, h := range cat.Homes() {
		if h.Pub != nil {
			pubHomes++
		}
	}
	pub := entryCustomFrames(homeSend(t, s, pl, dump, 151, entergen.CustomInt(6)), 200)
	if len(pub) != 1 || len(pub[0].Values) != 3+8*pubHomes || pub[0].Values[1].Int32 != 68 {
		t.Fatalf("m200 68: %+v", pub)
	}
	// 家园列表 m200 60：[60, 0, 总数, 页, 本包条数, 11 值×N]。客户端按页号自己从整包里
	// 切 8 行一页（form_home.lua receive_home_data），所以第 2 页也是整包；页号 0 只回头。
	list := entryCustomFrames(homeSend(t, s, pl, dump, 151, entergen.CustomInt(80), entergen.CustomInt(1)), 200)
	if len(list) != 1 || len(list[0].Values) != 6+11*len(cat.Homes()) ||
		list[0].Values[3].Int32 != int32(len(cat.Homes())) || list[0].Values[4].Int32 != 1 ||
		list[0].Values[5].Int32 != int32(len(cat.Homes())) {
		t.Fatalf("m200 60: %d 值 头 %v", len(list[0].Values), list[0].Values[:6])
	}
	homeListEntry(t, list[0].Values, home)
	page2 := entryCustomFrames(homeSend(t, s, pl, dump, 151, entergen.CustomInt(80), entergen.CustomInt(2)), 200)
	if len(page2) != 1 || len(page2[0].Values) != 6+11*len(cat.Homes()) || page2[0].Values[4].Int32 != 2 {
		t.Fatalf("第 2 页也应是整包: %d 值 头 %v", len(page2[0].Values), page2[0].Values[:6])
	}
	if page0 := entryCustomFrames(homeSend(t, s, pl, dump, 151, entergen.CustomInt(80), entergen.CustomInt(0)), 200); len(page0) != 1 ||
		len(page0[0].Values) != 6 || page0[0].Values[5].Int32 != 0 {
		t.Fatalf("页号 0 应只回头: %+v", page0)
	}
	// 加邻居 m1 [1,1,"7911",主人名]；搜索 m1 [1,2,"ui_homehouse_deal_12"]；93 零应答。
	add := entryCustomFrames(homeSend(t, s, pl, dump, 151, entergen.CustomInt(14), entergen.CustomString(homeSampleUID)), 1)
	if len(add) != 1 || add[0].Values[1].Int32 != 1 || add[0].Values[2].Text != "7911" ||
		add[0].Values[3].Text != home.OwnerName {
		t.Fatalf("m1 加邻居: %+v", add)
	}
	search := entryCustomFrames(homeSend(t, s, pl, dump, 151, entergen.CustomInt(85), entergen.CustomWideString(home.OwnerName)), 1)
	if len(search) != 1 || search[0].Values[1].Int32 != 2 || search[0].Values[2].Text != "ui_homehouse_deal_12" {
		t.Fatalf("m1 搜索: %+v", search)
	}
	if silent := homeSend(t, s, pl, dump, 151, entergen.CustomInt(93)); len(silent) != 0 {
		t.Fatalf("93 应零应答，收到 %d 帧", len(silent))
	}
}

func TestHomeVisitFlow(t *testing.T) {
	s, pl, dump := homeFixture(t)
	home, _ := s.homeCatalog().Find(homeSampleUID)
	// 读条 m25 [3000, flow_prepare, Enter_Home_Flow]；到点前不建实例。
	frames := homeSend(t, s, pl, dump, 151, entergen.CustomInt(2), entergen.CustomString(homeSampleUID), entergen.CustomInt(2))
	if bar := entryCustomFrames(frames, 25); len(bar) != 1 || bar[0].Values[1].Int32 != 3000 ||
		bar[0].Values[2].Text != "flow_prepare" || bar[0].Values[3].Text != "Enter_Home_Flow" {
		t.Fatalf("进园读条 m25: %+v", bar)
	}
	if pl.cloneInst != nil {
		t.Fatal("读条未到点不应先建实例")
	}
	waitCloneEnter(t, s, pl)
	homeReady(t, s, pl)
	inst := pl.cloneInst
	if inst == nil || inst.home == nil {
		t.Fatal("读条到点应建家园实例")
	}
	v := inst.home
	// 落点＝户型户外门，朝向归一到 [0, 2π)；场景 adv120。
	want := homeLayoutDoor(t, s, home.LayoutID)
	if pl.roleState.Resource != homeSceneResource || pl.roleState.Scene != homeSceneConfig || pl.roleState.Position != want {
		t.Fatalf("进园后 %q / %q 落点 %v，want %v", pl.roleState.Scene, pl.roleState.Resource, pl.roleState.Position, want)
	}
	frames = dump()
	// 切图前旧对象上五条 CurHome*。
	for _, svc := range []struct {
		name  string
		value entergen.PropertyValue
	}{
		{"CurHomeUID", entergen.StringValue(homeSampleUID)},
		{"CurHomeOwnerName", entergen.WideValue(home.OwnerName)},
		{"CurHomeGroup", entergen.Int32Value(int32(home.Group))},
		{"EnterHomeType", entergen.Int32Value(2)},
		{"CurHomeInOutType", entergen.Int32Value(1)},
	} {
		homeHasProp(t, pl, frames, svc.name, svc.value)
	}
	// 0x0B 四属性带「世界小场景」；本人 0x0D 带 CurHomeUID。
	if entry := homeOpFrames(frames, 0x0B); len(entry) != 1 || binary.LittleEndian.Uint16(entry[0][13:]) != 4 ||
		!bytes.Contains(entry[0], homeUTF16("世界小场景")) || !bytes.Contains(entry[0], []byte(homeSceneResource)) {
		t.Fatalf("家园 0x0B = % x", entry)
	}
	materialized := false
	for _, frame := range homeOpFrames(frames, 0x0D) {
		materialized = materialized || bytes.Contains(frame, []byte(homeSampleUID))
	}
	if !materialized {
		t.Fatal("园内 0x0D 没带 CurHomeUID")
	}
	// 就绪簇家园尾：视图 112 [home_id, home_lvl, max_stay, cur_stay] → 三张记录挂视图
	// 对象（goods 整推 / 日志只有进园那一行 / 矿位 5 行）→ HomeEventMsgFlag。
	created, err := entergen.HomeViewCreateFrame(int32(home.LayoutID), int32(home.Level), int32(home.MaxStay), int32(home.Stay))
	homeHasFrame(t, frames, created, err)
	flag, err := entergen.HomeViewEventFlagFrame()
	homeHasFrame(t, frames, flag, err)
	for _, record := range []uint16{entergen.HomeRecordGoods(), entergen.HomeRecordLog(), entergen.HomeRecordMine()} {
		homeHasFrame(t, frames, entergen.HomeRecordMountFrame(record), nil)
	}
	if goods := homeRecordRows(frames, entergen.HomeRecordGoods()); len(goods) != 1 || goods[0] != [2]uint16{0, uint16(len(v.goods))} {
		t.Fatalf("goods_rec 整推: %v（目录 %d 行）", goods, len(v.goods))
	}
	if logs := homeRecordRows(frames, entergen.HomeRecordLog()); len(logs) != 1 || logs[0] != [2]uint16{0, 1} || v.logRows != 1 {
		t.Fatalf("home_log_rec 进园行: %v logRows=%d", logs, v.logRows)
	}
	if mine := homeRecordRows(frames, entergen.HomeRecordMine()); len(mine) != 1 || mine[0] != [2]uint16{0, 5} {
		t.Fatalf("homemine_main_rec: %v", mine)
	}
	// 访客技能栏 m504 [0, 9, 技能, 槽…]（逐字节）。
	skills := []entergen.CustomValue{entergen.CustomInt(0), entergen.CustomInt(9)}
	for i, skill := range homeGuestSkills {
		skills = append(skills, entergen.CustomString(skill), entergen.CustomInt(int32(i+1)))
	}
	skillBar, err := entergen.CustomMessageFrame(504, skills...)
	homeHasFrame(t, frames, skillBar, err)
	// 实例目录：管家＋温泉＋琴房三座建筑；家具（有模板的那两种）各一行 goods_rec。
	if len(v.buildings) != 3 {
		t.Fatalf("建筑表 = %d，want 3", len(v.buildings))
	}
	furniture := 0
	for _, f := range home.Furniture {
		if f.ConfigID == "home_zhuangshi_sd_001" || f.ConfigID == "home_tree_001" {
			furniture++
		}
	}
	if len(v.goods) != furniture || furniture == 0 {
		t.Fatalf("goods_rec 行 = %d，want %d", len(v.goods), furniture)
	}
	// 访客技能 m561 [9, 槽 1]：受理＝CurSkillID ＋ m20 ＋ 日志行（子类型 1）；homeSkillCastDelay
	// 后 m205 ＋ 锁动作 offact001 ＋ 清扫起拍（第一拍 7 秒后，耐久此刻不动）。
	prevCast := homeSkillCastDelay
	homeSkillCastDelay = 5 * time.Millisecond
	t.Cleanup(func() { homeSkillCastDelay = prevCast })
	frames = homeSend(t, s, pl, dump, 561, entergen.CustomInt(9), entergen.CustomInt(1))
	homeHasProp(t, pl, frames, "CurSkillID", entergen.StringValue("skill_home_gust01"))
	if cast := entryCustomFrames(frames, 20); len(cast) != 1 || cast[0].Values[2].Text != "logoin_stand_2" {
		t.Fatalf("技能起手 m20: %+v", cast)
	}
	if logs := homeRecordRows(frames, entergen.HomeRecordLog()); len(logs) != 1 || logs[0] != [2]uint16{1, 1} || v.logRows != 2 {
		t.Fatalf("home_log_rec 技能行: %v logRows=%d", logs, v.logRows)
	}
	// sweeping 是回调的最后一笔（帧都发完才置位），等它即等整簇。
	deadline := time.Now().Add(2 * time.Second)
	for !v.sweeping && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	frames = dump()
	if burst := entryCustomFrames(frames, 205); len(burst) != 1 || burst[0].Values[2].Text != "skill_home_gust01" {
		t.Fatalf("技能 m205: %+v", burst)
	}
	homeHasProp(t, pl, frames, "CurSkillID", entergen.StringValue(""))
	homeHasProp(t, pl, frames, "CantAttack", entergen.ByteValue(1))
	homeHasProp(t, pl, frames, "CantUseQingGong", entergen.ByteValue(1))
	homeHasProp(t, pl, frames, "State", entergen.StringValue("offact001"))
	if !v.sweeping || v.stay != int32(home.Stay) {
		t.Fatalf("清扫应在途且耐久未动：sweeping=%v stay=%d", v.sweeping, v.stay)
	}
	// 访客技能 02 / 04 没有抓包（另两种带目标的技能）：零应答、不挂清扫。
	if cast := homeSend(t, s, pl, dump, 561, entergen.CustomInt(9), entergen.CustomInt(2)); len(cast) != 0 {
		t.Fatalf("skill_home_gust02 未接应零应答，收到 %d 帧", len(cast))
	}
	// 园里发副本重置 131：家园实例没有副本定义，不能崩、不应答。
	if reset := homeSend(t, s, pl, dump, 131, entergen.CustomString("clone003"), entergen.CustomInt(1)); len(reset) != 0 {
		t.Fatalf("园里的副本重置应零应答，收到 %d 帧", len(reset))
	}
	// 点温泉：对话窗之后追加建筑选项窗 m200 32 [HotSpring, 0, 0, 选项…]。
	spring := homeSpawn(t, s, inst.key, homeSpringNPC)
	frames = homeClickNPC(t, s, pl, dump, spring, 0)
	if sel := entryCustomFrames(frames, 200); len(sel) != 1 || sel[0].Values[1].Int32 != 32 || sel[0].Values[2].Text != "HotSpring" ||
		len(sel[0].Values) != 7 || sel[0].Values[5].Text != "ui_StartInter" || sel[0].Values[6].Text != "ui_HotSpring" ||
		len(entryCustomFrames(frames, 6)) == 0 {
		t.Fatalf("点温泉: %+v", sel)
	}
	s.clearNPCMenu(pl)
	// m151 52 选「泡温泉」：0x1F ＋ 锁动作 / interact600 / 泡泉服 ＋ 首拍进度 m200 35。
	frames = homeSend(t, s, pl, dump, 151, entergen.CustomInt(52), entergen.CustomString("HotSpring"), entergen.CustomInt(homeSpringSelect))
	if !v.spring || len(homeOpFrames(frames, 0x1F)) != 1 {
		t.Fatalf("温泉互动应在途：spring=%v 0x1F=%d", v.spring, len(homeOpFrames(frames, 0x1F)))
	}
	homeHasProp(t, pl, frames, "CantMove", entergen.ByteValue(1))
	homeHasProp(t, pl, frames, "State", entergen.StringValue("interact600"))
	homeHasProp(t, pl, frames, "WorkCloth", entergen.StringValue(homeSpringCloth))
	first := homeSpringTicks[0]
	homeHasFrame(t, frames, homeMsg(35, entergen.CustomInt(0), entergen.CustomInt(first.progress),
		entergen.CustomInt(100000), entergen.CustomInt(first.tier), entergen.CustomInt(first.code), entergen.CustomInt(first.countdown)), nil)
	// m151 55 中断：还原＋关进度窗 m200 [35,1]。
	frames = homeSend(t, s, pl, dump, 151, entergen.CustomInt(55))
	if v.spring {
		t.Fatal("温泉互动应已收束")
	}
	homeHasFrame(t, frames, homeMsg(35, entergen.CustomInt(1)), nil)
	homeHasProp(t, pl, frames, "CantMove", entergen.ByteValue(0))
	homeHasProp(t, pl, frames, "State", entergen.StringValue(""))
	// 出口门第一级：真实点击链里带出「离开家园」行。
	door := homeSpawn(t, s, inst.key, homeDoorConfig)
	frames = homeClickNPC(t, s, pl, dump, door, 0)
	if out := entryCustomFrames(frames, 6); !homeMenuHas(out, homeDoorOutFunc, "ui_home_out") {
		t.Fatalf("出口门第一级菜单: %+v", out)
	}
	// 第二级确认窗：「去找签到 NPC」只关窗，人还在园里。
	frames = homeClickNPC(t, s, pl, dump, door, homeDoorOutFunc)
	if second := entryCustomFrames(frames, 5); len(second) != 1 || second[0].Values[1].Text != "ui_home_out_title" {
		t.Fatalf("第二级菜单: %+v", second)
	}
	if out := entryCustomFrames(frames, 6); !homeMenuHas(out, homeDoorYesFunc, "ui_home_out_yes") ||
		!homeMenuHas(out, homeDoorSignFunc, "ui_home_out_to_sign_npc") {
		t.Fatalf("第二级选项: %+v", out)
	}
	homeClickNPC(t, s, pl, dump, door, homeDoorSignFunc)
	npcMenuMu.Lock()
	closed := npcMenuState[pl.Conn1] == nil
	npcMenuMu.Unlock()
	if pl.cloneInst == nil || !closed {
		t.Fatal("「去找签到 NPC」应只关窗、不离园")
	}
	// 重开门 → 确认离开：先撤技能栏 m504 [1,8/9/10]，再切回锚点。
	homeClickNPC(t, s, pl, dump, door, 0)
	homeClickNPC(t, s, pl, dump, door, homeDoorOutFunc)
	frames = homeClickNPC(t, s, pl, dump, door, homeDoorYesFunc)
	revoked := entryCustomFrames(frames, 504)
	if pl.cloneInst != nil || len(revoked) != 3 {
		t.Fatalf("离园：inst=%v m504=%+v", pl.cloneInst, revoked)
	}
	for i, kind := range []int32{8, 9, 10} {
		if revoked[i].Values[1].Int32 != 1 || revoked[i].Values[2].Int32 != kind {
			t.Fatalf("离园 m504 第 %d 帧: %+v", i, revoked[i])
		}
	}
	// 清扫在途时离园：收束、还原动作；视图 112 删掉（官服 #52513：16 70 00）。
	homeHasFrame(t, frames, homePropFrame(pl, "CantUseQingGong", entergen.ByteValue(0)), nil)
	homeHasFrame(t, frames, entergen.DeleteViewFrame(entergen.HomeViewID), nil)
	if v.sweeping {
		t.Fatal("离园应收束清扫")
	}
	homeReady(t, s, pl)
	if pl.roleState.Resource != "born03_yanyuzhuang" || pl.roleState.Position != [4]float64{100, 5, 200, 1.5} {
		t.Fatalf("离园后应回锚点：scene=%q pos=%v", pl.roleState.Resource, pl.roleState.Position)
	}
	if entry := homeOpFrames(dump(), 0x0B); bytes.Contains(entry[len(entry)-1], homeUTF16("世界小场景")) {
		t.Fatalf("离园后 0x0B 不应还是家园: % x", entry[len(entry)-1])
	}
	npcCatalogMu.Lock()
	_, cached := npcCatalogCache[strings.ToLower(inst.key)]
	npcCatalogMu.Unlock()
	if cached {
		t.Fatal("离园后实例目录应出缓存")
	}
	// 0x10 CurHome* 不再带（不在园里）。
	if s.homeStateOf(pl) != nil {
		t.Fatal("离园后不应再带家园属性")
	}
}

func homeMenuHas(frames []entergen.CustomInbound, funcID int32, textID string) bool {
	for _, frame := range frames {
		for i := 1; i+1 < len(frame.Values); i += 2 {
			if frame.Values[i].Int32 == funcID && frame.Values[i+1].Text == textID {
				return true
			}
		}
	}
	return false
}

func homeLayoutDoor(t *testing.T, s *Server, layoutID int) [4]float64 {
	t.Helper()
	lay, ok := s.homeCatalog().Layout(layoutID)
	if !ok {
		t.Fatal("户型不在表里")
	}
	lay.Door[3] = math.Mod(lay.Door[3]+2*math.Pi, 2*math.Pi)
	return lay.Door
}

func homeUTF16(s string) []byte {
	var out []byte
	for _, r := range s {
		out = binary.LittleEndian.AppendUint16(out, uint16(r))
	}
	return out
}

// TestHomeSweepStayTicks 清扫耐久拍：每拍 +3、封顶 max_stay、十拍收束还原动作。
func TestHomeSweepStayTicks(t *testing.T) {
	s, pl, dump := homeFixture(t)
	home, _ := s.homeCatalog().Find(homeSampleUID)
	v := &homeVisit{def: home, stay: int32(home.MaxStay) - 4}
	prevFirst, prevTick := homeSweepFirstTick, homeSweepTick
	homeSweepFirstTick, homeSweepTick = time.Millisecond, time.Millisecond
	t.Cleanup(func() { homeSweepFirstTick, homeSweepTick = prevFirst, prevTick })
	s.homeSweepStart(pl, v)
	// 等收束帧（还原 CantUseQingGong）出现——v.sweeping 在收束函数第一行就翻 false，
	// 轮询它会抢在还原帧发出之前。
	homeWaitFrame(t, dump, homePropFrame(pl, "CantUseQingGong", entergen.ByteValue(0)))
	if v.sweeping || v.stay != int32(home.MaxStay) {
		t.Fatalf("清扫收束后 sweeping=%v 耐久 = %d，应封顶 %d", v.sweeping, v.stay, home.MaxStay)
	}
	stays := homeOpFrames(dump(), 0x17)
	if len(stays) != homeSweepTickCount {
		t.Fatalf("cur_stay 帧 = %d，want %d", len(stays), homeSweepTickCount)
	}
	// 十拍：第一拍到 max_stay-1，其余九拍封顶 max_stay。
	first, err := entergen.HomeViewStayFrame(int32(home.MaxStay) - 1)
	homeHasFrame(t, stays[:1], first, err)
	capped, err := entergen.HomeViewStayFrame(int32(home.MaxStay))
	homeHasFrame(t, stays[1:], capped, err)
	for _, stay := range stays[1:] {
		if !bytes.Equal(stay, capped) {
			t.Fatalf("封顶后的拍 = % x，want % x", stay, capped)
		}
	}
}

func homeFramesHave(frames [][]byte, want []byte) bool {
	for _, frame := range frames {
		if bytes.Equal(frame, want) {
			return true
		}
	}
	return false
}

// homeListEntry 列表整包里样本家园那一条的 11 值：风格列是户型表的 style。
func homeListEntry(t *testing.T, values []entergen.CustomInboundValue, home homedata.Home) {
	t.Helper()
	for i := 6; i+10 < len(values); i += 11 {
		if values[i].Text != home.UID {
			continue
		}
		got := []entergen.CustomInboundValue{values[i+1], values[i+2], values[i+3], values[i+4], values[i+8], values[i+9], values[i+10]}
		if got[0].Text != home.Name || got[1].Int32 != int32(home.Level) || got[2].Int32 != 4 ||
			got[3].Int32 != int32(home.SignID) || got[4].Text != home.OwnerName ||
			got[5].Int32 != int32(home.OutLevel) || got[6].Int32 != int32(home.OutPretty) {
			t.Fatalf("样本家园列表项 = 名 %q 等级 %d 风格 %d 地契 %d 主人 %q 室外 %d/%d", got[0].Text, got[1].Int32,
				got[2].Int32, got[3].Int32, got[4].Text, got[5].Int32, got[6].Int32)
		}
		return
	}
	t.Fatal("样本家园不在列表整包里")
}

// TestHomeBuffNotPersisted 家园 buff 属于这次拜访：表里 buf_homeaddspeed 是跨登录保留的
// （OffLineClear=0），园里下线不切图，不标成下线清就会随存档带到园外。
func TestHomeBuffNotPersisted(t *testing.T) {
	s, pl, _ := homeFixture(t)
	self := playerHandle(pl)
	s.withBuffs(self, func(list *[]combatBuff) {
		*list = append(*list, combatBuff{id: homeBuffSpeed, caster: self, casterName: pl.Name})
	})
	s.syncPanelBuffs(pl)
	if len(pl.roleState.Buffs) != 1 || !pl.roleState.Buffs[0].Persistent {
		t.Fatalf("夹具不成立：加速 buff 应按表语义跨登录保留 %+v", pl.roleState.Buffs)
	}
	s.homeVisitOnlyBuff(pl, homeBuffSpeed)
	if pl.roleState.Buffs[0].Persistent {
		t.Fatal("家园加速 buff 不应进存档")
	}
}

// homeEnterVisit 走读条进到样本家园（只要进得去，不核帧）。
func homeEnterVisit(t *testing.T, s *Server, pl *Player, dump func() [][]byte) *homeVisit {
	t.Helper()
	homeSend(t, s, pl, dump, 151, entergen.CustomInt(2), entergen.CustomString(homeSampleUID), entergen.CustomInt(2))
	waitCloneEnter(t, s, pl)
	homeReady(t, s, pl)
	if pl.cloneInst == nil || pl.cloneInst.home == nil {
		t.Fatal("读条到点应建家园实例")
	}
	return pl.cloneInst.home
}

// TestHomeSkillStaleCallback 清扫起手的那一秒多里这一招被别的出招顶掉：到点回调不碰
// curSkill、不发 m205、不起拍（坐骑冲锋收束的同款守卫）。
func TestHomeSkillStaleCallback(t *testing.T) {
	s, pl, dump := homeFixture(t)
	v := homeEnterVisit(t, s, pl, dump)
	prev := homeSkillCastDelay
	homeSkillCastDelay = 150 * time.Millisecond
	t.Cleanup(func() { homeSkillCastDelay = prev })
	homeSend(t, s, pl, dump, 561, entergen.CustomInt(9), entergen.CustomInt(1))
	before := len(dump())
	pl.combat.mu.Lock()
	pl.combat.curSkill, pl.combat.castSeq = "CS_other", pl.combat.castSeq+1
	pl.combat.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	pl.combat.mu.Lock()
	cur := pl.combat.curSkill
	pl.combat.mu.Unlock()
	if cur != "CS_other" || len(dump()) != before || v.sweeping {
		t.Fatalf("被顶掉的清扫不该收束：curSkill=%q 新帧 %d sweeping=%v", cur, len(dump())-before, v.sweeping)
	}
}
