package fssoloworld

// taskprop_test.go 任务脚本步（taskprop.go）：1343 的 523「灭火」。新手副本 born_single_01
// 真数据——燃烧的房子（带火焰 buff）从任务轮得到起就一直在场上（接了在做、作废待重置都算；
// 用户 2026-12-20 口径），523 记满才撤，这一步不再占位推进；站在火旁用水桶 → 读条 → 办成
// 这一步（官服完整引导-女 #6485–#6526 / #6551）。核：物化帧、受理与完成簇的帧序、先撤房子
// 后刷韩枫、水桶不扣、不在火旁 / 不在这一步拒收、读条打断作废、切图与重登、作废后照旧烧着、
// 任务交了不再出、房子不在场上与开关关着时回到占位。

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const (
	taskPropHouseID = "Npcborn003101"    // 燃烧的房子（摆放表 523 行）
	taskPropRingID  = "museborn_ydtx_8a" // 523 的灭火圈（触发器那一行本身，随房子进场 / 撤）
	taskPropBossID  = "bossborn003002"   // 520 的猎杀目标（韩枫）
	taskPropBucket  = "useitem_museborn_2"
	// 523 的触发器 museborn_ydtx_8a：圆心 (103.211, 16.068, -121.870)，摆放行 radius=10。
	taskPropFireX, taskPropFireZ = 103.211, -121.870
	taskPropFireRadius           = 10.0
	// taskPropGiveNPC 575 发水桶的 NPC（官服 523 记满时 m18 的对象）。
	taskPropGiveNPC = "funnpcborn003042"
)

var (
	// taskPropFireSpot 官服玩家用水桶的位置（完整引导-女 #6498：103.74, 12.47, -121.92）。
	taskPropFireSpot = [4]float64{103.74, 12.47, -121.92, 3.08}
	// taskPropFireEdge 触发器圆的内沿（圆心正东、离圆沿半米）。
	taskPropFireEdge = [4]float64{taskPropFireX + taskPropFireRadius - 0.5, 12.4, taskPropFireZ, 0}
	// taskPropFireOut 触发器圆的外沿（圆心正东、出圆半米）。
	taskPropFireOut = [4]float64{taskPropFireX + taskPropFireRadius + 0.5, 12.4, taskPropFireZ, 0}
)

// taskPropAccept1343 接取 1343（前置都记成已交）。
func taskPropAccept1343(t *testing.T, s *Server, pl *Player) {
	t.Helper()
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
}

// taskPropToBucket 1343 从接取走到领水桶：杀三只护院 → 找 funnpcborn003042 点确认领水桶
// （应答帧收进 frames）。房子从接取起就在场上，这里不另刷。
func taskPropToBucket(t *testing.T, s *Server, pl *Player, frames *[][]byte) {
	t.Helper()
	for _, spawn := range taskSpawnMonsters(s, pl) {
		killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, spawn))
	}
	if track := pl.roleState.TaskTrackOf(1343); track == nil || track.Step != 2 {
		t.Fatalf("护院杀完应在第二步 575: %+v", track)
	}
	npc := taskResetSpawn(t, s, taskPropGiveNPC)
	taskTestClick(t, s, pl, npc, 0, frames)
	*frames = nil
	taskTestClick(t, s, pl, npc, taskMarkfunc(500, 1343), frames)
	if track := pl.roleState.TaskTrackOf(1343); track == nil || track.Step != 3 {
		t.Fatalf("领完水桶应在 523: %+v", track)
	}
	if taskBagCount(pl, taskPropBucket) != 1 {
		t.Fatalf("背包应有一只水桶: %d", taskBagCount(pl, taskPropBucket))
	}
}

// taskPropToFire 1343 走到灭火步（接取 → 领水桶）。返回场上燃烧的房子。
func taskPropToFire(t *testing.T, s *Server, pl *Player, frames *[][]byte) npcfeed.Spawn {
	t.Helper()
	taskPropAccept1343(t, s, pl)
	taskPropToBucket(t, s, pl, frames)
	return taskPropHouseOf(t, s, pl)
}

// taskPropIsProp 这个配置号是不是脚本步的场景物件（表 taskPropSteps 的 prop）。
func taskPropIsProp(configID string) bool {
	for _, script := range taskPropSteps {
		if strings.EqualFold(script.prop, configID) {
			return true
		}
	}
	return false
}

// taskPropHouseOf 场上燃烧的房子（taskprop.go 挂在玩家身上的那一个）。
func taskPropHouseOf(t *testing.T, s *Server, pl *Player) npcfeed.Spawn {
	t.Helper()
	if spawn, ok := s.dynamic.spawnOf(taskSpawnScene, pl.taskProps[523]); pl.taskProps[523] != 0 && ok {
		return spawn
	}
	t.Fatalf("场上应有燃烧的房子: props=%+v", pl.taskProps)
	return npcfeed.Spawn{}
}

// taskPropRingOf 场上的灭火圈（523 摆放里的引导标记行，随房子进场；taskmarks.go）。
func taskPropRingOf(t *testing.T, s *Server, pl *Player) npcfeed.Spawn {
	t.Helper()
	ids := pl.taskPropMarks[523]
	if len(ids) != 1 {
		t.Fatalf("场上应有一个灭火圈: %v", ids)
	}
	spawn, ok := s.dynamic.spawnOf(taskSpawnScene, ids[0])
	if !ok {
		t.Fatalf("灭火圈 %X 不在场", ids[0])
	}
	return spawn
}

// taskPropBucketRow 背包里的水桶行。
func taskPropBucketRow(t *testing.T, pl *Player) rolestate.BagItem {
	t.Helper()
	for _, row := range pl.roleState.BagItems {
		if strings.EqualFold(row.ConfigID, taskPropBucket) {
			return row
		}
	}
	t.Fatalf("背包里没有水桶: %+v", pl.roleState.BagItems)
	return rolestate.BagItem{}
}

// taskPropUseBucket 右键水桶（C2S m31 [view, slot, 1]）。
func taskPropUseBucket(s *Server, pl *Player, row rolestate.BagItem) {
	s.dispatchCustom(pl, useMsg(int32(entergen.BagViewOf(row.ViewID)), int32(row.Slot), 1))
}

// taskPropFlow 进行中的读条（没有＝nil）。
func taskPropFlow(pl *Player) *itemUseFlow {
	pl.itemUseMu.Lock()
	defer pl.itemUseMu.Unlock()
	return pl.itemUse
}

// taskPropTrack 1343 的进度行快照（步序、四步各记了多少；还没记过的步补 0）。
func taskPropTrack(t *testing.T, pl *Player) (step int, cur []int) {
	t.Helper()
	track := pl.roleState.TaskTrackOf(1343)
	if track == nil {
		t.Fatalf("1343 应在已接表里: %+v", pl.roleState.TaskAccepted)
	}
	cur = make([]int, 4)
	copy(cur, track.Cur)
	return track.Step, cur
}

// taskPropLines 一批帧的摘要：读条 / 行锁 / State（jmText 的写法）、记录帧（taskRecordLine）、
// 自定义消息（m 号＋值）、0x2D 属性批（2D <名字>{属性=值,…}）、0x28 建档 / 0x0E 注销（按
// 对象标名字：此刻场上的任务对象 ＋ extra）。m209 15 的 NPC 标记不计。
func taskPropLines(t *testing.T, s *Server, pl *Player, frames [][]byte, extra map[uint32]string) []string {
	t.Helper()
	names := map[uint32]string{}
	for id, name := range extra {
		names[id] = name
	}
	for _, spawn := range taskSpawnMonsters(s, pl) {
		names[spawn.ObjectID] = spawn.ConfigID
	}
	for _, ss := range pl.taskSpawns { // 引导标记（taskmarks.go）不标任务刷怪，上面的循环里没有
		for _, id := range ss.marks {
			if spawn, ok := s.dynamic.spawnOf(taskSpawnScene, id); ok {
				names[id] = spawn.ConfigID
			}
		}
	}
	for index, id := range pl.taskProps {
		names[id] = taskPropSteps[index].prop
		if spawn, ok := s.dynamic.spawnOf(taskSpawnScene, id); ok {
			names[id] = spawn.ConfigID
		}
	}
	for _, ids := range pl.taskPropMarks { // 脚本步的引导标记（灭火圈；taskmarks.go）
		for _, id := range ids {
			if spawn, ok := s.dynamic.spawnOf(taskSpawnScene, id); ok {
				names[id] = spawn.ConfigID
			}
		}
	}
	for _, m := range pl.taskStepMarks { // 没有会话的步骤的引导标记（taskmarks.go）
		for _, id := range m.ids {
			if spawn, ok := s.dynamic.spawnOf(taskSpawnScene, id); ok {
				names[id] = spawn.ConfigID
			}
		}
	}
	label := func(id uint32) string {
		if name, ok := names[id]; ok {
			return name
		}
		return fmt.Sprintf("%X", id)
	}
	var out []string
	for _, f := range frames {
		switch f[0] {
		case 0x1E:
			line := taskMessageLine(t, f)
			if strings.HasPrefix(line, "m209 15 ") {
				continue
			}
			out = append(out, line)
		case 0x11, 0x12, 0x13:
			if taskTestNames[binary.LittleEndian.Uint16(f[10:])] != "" {
				out = append(out, taskRecordLine(f))
			}
		case 0x2D:
			out = append(out, taskPropAllPropLine(t, f, label))
		case 0x28:
			out = append(out, "28 "+label(binary.LittleEndian.Uint32(f[10:])))
		case 0x0E:
			out = append(out, "0E "+label(binary.LittleEndian.Uint32(f[1:])))
		default:
			out = append(out, jmText(t, [][]byte{f})[0])
		}
	}
	return out
}

// taskPropAllPropLine 0x2D 多对象属性批：按属性表的线型逐个读值。
func taskPropAllPropLine(t *testing.T, f []byte, label func(uint32) string) string {
	t.Helper()
	le16 := func(off int) int { return int(binary.LittleEndian.Uint16(f[off:])) }
	le32 := func(off int) uint32 { return binary.LittleEndian.Uint32(f[off:]) }
	var objects []string
	off := 3
	for i, count := 0, le16(1); i < count; i++ {
		object := le32(off)
		off += 8
		var props []string
		n := le16(off)
		off += 2
		for j := 0; j < n; j++ {
			entry, ok := clientdata.PropertyByIndex(le16(off))
			if !ok {
				t.Fatalf("未知属性 idx=%d", le16(off))
			}
			off += 2
			var value string
			switch entry.Type {
			case clientdata.WireByte:
				value = fmt.Sprint(f[off])
				off++
			case clientdata.WireWord:
				value = fmt.Sprint(le16(off))
				off += 2
			case clientdata.WireInt32:
				value = fmt.Sprint(int32(le32(off)))
				off += 4
			case clientdata.WireInt64:
				value = fmt.Sprint(int64(binary.LittleEndian.Uint64(f[off:])))
				off += 8
			case clientdata.WireFloat32:
				value = fmt.Sprintf("%.3f", math.Float32frombits(le32(off)))
				off += 4
			case clientdata.WireString:
				length := int(le32(off))
				value = strings.TrimRight(string(f[off+4:off+4+length]), "\x00")
				off += 4 + length
			case clientdata.WireObject:
				value = fmt.Sprintf("o:%d/%d", le32(off), le32(off+4))
				off += 8
			default:
				t.Fatalf("属性 %s 未覆盖的线型 %v", entry.Name, entry.Type)
			}
			props = append(props, entry.Name+"="+value)
		}
		objects = append(objects, fmt.Sprintf("%s{%s}", label(object), strings.Join(props, ",")))
	}
	return "2D " + strings.Join(objects, " ")
}

// taskPropReadBar 受理段的帧序（官服 #6485–#6488）：读条流 → 行上锁 → 站姿 → 读条动作。
func taskPropReadBar(row rolestate.BagItem) []string {
	player := fmt.Sprintf("P[%d/%d]{", uint32(0x350000F3), uint32(0x102A))
	return []string{
		`m25 1000 "flow_prepare" "useitem_flow"`,
		fmt.Sprintf("V%d/%d{LockStatus=1}", entergen.BagViewOf(row.ViewID), row.Slot),
		player + "State=stand}",
		player + "State=interact020b}",
	}
}

// 任务轮得到它房子就在场上：接取 1343 的对账里燃烧的房子进场（建档 → 碰撞体 / 不可攻击 /
// 火焰 buff / 缩放，官服 #6407 那几项），灭火圈跟在房子后头（同一批、房子在前），都排在护院
// 之前；领完水桶翻到 523 不另刷。523 刷得出，不占位推进。
func TestTaskPropHouseSpawnsBurning(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 53)
	taskPropAccept1343(t, s, pl)
	house := taskPropHouseOf(t, s, pl)
	var created []string
	for _, line := range taskPropLines(t, s, pl, *frames, nil) {
		if strings.HasPrefix(line, "28 ") || strings.HasPrefix(line, "2D ") {
			created = append(created, line)
		}
	}
	want := []string{
		"28 " + taskPropHouseID,
		fmt.Sprintf("2D %s{CollideRadius=0.375,CantBeAttack=1,BufferInfo1=2B3,%X,%X,0,0,0,Level=1,Scale=0.750,0.750,0.750}",
			taskPropHouseID, house.ObjectID, house.OwnerID),
		"28 " + taskPropRingID,
	}
	if len(created) < len(want) {
		t.Fatalf("接取后燃烧的房子应进场:\n%s", strings.Join(created, "\n"))
	}
	assertLines(t, created[:len(want)], want, "接取时房子进场")
	rest := created[len(want):]
	for len(rest) > 0 && !strings.HasPrefix(rest[0], "28 ") {
		rest = rest[1:]
	}
	if len(rest) == 0 || rest[0] != "28 "+taskResetGuardID {
		t.Fatalf("房子之后应是护院建档: %v", created)
	}
	// 灭火圈刷在触发器圆心（官服 #6405 那一条的摆点），建档值对与官服同形；不是战斗体、不算任务怪。
	ring := taskPropRingOf(t, s, pl)
	if math.Abs(float64(ring.X)-103.211) > 1e-3 || math.Abs(float64(ring.Y)-16.068) > 1e-3 ||
		math.Abs(float64(ring.Z)+121.87) > 1e-3 {
		t.Fatalf("灭火圈应刷在摆点 (103.211, 16.068, -121.870): %+v", ring)
	}
	at := taskSpawnFrameIndex(*frames, ring, 0x28)
	if at < 0 {
		t.Fatalf("灭火圈应物化一条: ops=% x", opOf(*frames))
	}
	assertLines(t, mark0x28Props(t, (*frames)[at]), []string{
		"CollideRadius=0.5", "State=stand", "Type=4", `Resource=npc\itemnpc057_tg2`, "RotatePara=0.0,0.0,0.0",
		"ConfigID=museborn_ydtx_8a", `Photo=icon\monster\fbboss00169.png`, "NpcType=202", "ActionSpeed=1",
		"Level=1", "BossLevel=1", "IDCard=null,null,null,null,null", "BornAction=stand", "WeaponMode=hand_0",
		"HPRatio=100", "ParryRatio=100", "HitHPRatio=100",
	}, "灭火圈的建档帧")
	if s.existingFighter(taskSpawnScene, ring.ObjectID) != nil {
		t.Fatal("灭火圈不是战斗体，不该建战斗体")
	}
	for _, spawn := range s.dynamic.taskSpawnsOf(persistKey(pl.Conn1, pl.Conn2), taskSpawnScene) {
		if strings.EqualFold(spawn.ConfigID, taskPropRingID) {
			t.Fatal("灭火圈不该标成任务刷怪生成的")
		}
	}

	// 房子只对本人物化、是一次性对象；不是战斗体、不带怪物档的警戒 / 追击。
	spawn, ok := s.dynamic.spawnOf(taskSpawnScene, house.ObjectID)
	if !ok || !spawn.Once || spawn.Monster || spawn.Aggressive || spawn.Wake != 0 || spawn.Chase != 0 {
		t.Fatalf("登记的房子不对: ok=%t %+v", ok, spawn)
	}
	if math.Abs(float64(spawn.X)-103.999) > 1e-3 || math.Abs(float64(spawn.Z)-(-126.524)) > 1e-3 ||
		math.Abs(float64(spawn.Orient)-1.84) > 1e-3 {
		t.Fatalf("房子应刷在摆放点上: %+v", spawn)
	}
	if s.existingFighter(taskSpawnScene, house.ObjectID) != nil {
		t.Fatal("房子不是战斗体，不该建战斗体")
	}
	pl.npcMu.Lock()
	seen := pl.npcVisible[house.ObjectID]
	pl.npcMu.Unlock()
	if !seen {
		t.Fatal("视口簿记里应有房子")
	}
	// 这一步刷得出：不占位推进。
	task := catalogTask(s.npcTaskCatalogOf(), 1343)
	if immediate, scheduled := s.npcTaskAutoStepKind(pl, task, taskSpawnStep(t, s, 1343, 523)); immediate || scheduled {
		t.Fatalf("523 刷得出物件，不该占位推进: %t/%t", immediate, scheduled)
	}
	// 领完水桶翻到 523：房子已经在场上，不另刷（应答以 m24 → m18 → m8 收尾，后面没有建档帧）。
	taskPropToBucket(t, s, pl, frames)
	got := taskPropLines(t, s, pl, *frames, nil)
	if len(got) < 3 {
		t.Fatalf("领水桶的应答帧不够:\n%s", strings.Join(got, "\n"))
	}
	assertLines(t, got[len(got)-3:], []string{
		`m24 obj(350000f3/102a) 40 "task_ok"`,
		"m18 " + taskTestIdent(taskResetSpawn(t, s, taskPropGiveNPC)) + ` ""`,
		"m8",
	}, "领水桶的应答尾段")
	s.npcTaskStubTick(pl, 1343)
	if step, cur := taskPropTrack(t, pl); step != 3 || cur[2] != 0 {
		t.Fatalf("占位推进不该动 523: step=%d cur=%v", step, cur)
	}
}

// 在火旁用水桶：受理只起读条（官服 #6485–#6488）；读完 → 读条收尾三帧 → 灭火横幅 →
// 一步完成簇（记录格 curnum → 步序 → flags×2 → 头目横幅 → 帮助窗 → 下一行 flags → task_ok
// → m18 [发水桶的 NPC]，官服 #6501–#6522）→ 撤房子 → 韩枫建档。水桶不扣，没有 m8。
func TestTaskPropUseBucketPutsOutFire(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 54)
	house := taskPropToFire(t, s, pl, frames)
	ring := taskPropRingOf(t, s, pl)
	row := taskPropBucketRow(t, pl)
	pl.roleState.Position = taskPropFireSpot
	*frames = nil
	taskPropUseBucket(s, pl, row)
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), taskPropReadBar(row), "受理")
	if step, cur := taskPropTrack(t, pl); step != 3 || cur[2] != 0 {
		t.Fatalf("受理只起读条，这一步还不该记: step=%d cur=%v", step, cur)
	}
	// 读条进行中再点：静默。
	*frames = nil
	taskPropUseBucket(s, pl, row)
	if len(*frames) != 0 {
		t.Fatalf("读条进行中应零应答: %v", taskPropLines(t, s, pl, *frames, nil))
	}
	flow := taskPropFlow(pl)
	if flow == nil {
		t.Fatal("读条应在进行中")
	}
	// 读完。
	*frames = nil
	s.finishItemUse(pl, flow)
	player := fmt.Sprintf("P[%d/%d]", uint32(0x350000F3), uint32(0x102A))
	want := []string{
		"m26", player + "{State=}", fmt.Sprintf("V%d/%d{LockStatus=0}", entergen.BagViewOf(row.ViewID), row.Slot),
		`m1 2 "museborn_succdelfire"`,
		"13 Record row=2 c4=1", "13 Accepted row=0 c8=4", "13 Record row=2 c9=33", "13 Record row=2 c9=49",
		`m1 2 "Borninfo_1343_31"`, `m371 "voice_pofang_help"`, "13 Record row=3 c9=1",
		`m24 obj(350000f3/102a) 40 "task_ok"`,
		"m18 " + taskTestIdent(taskResetSpawn(t, s, taskPropGiveNPC)) + ` ""`,
		"0E " + taskPropHouseID,
		"0E " + taskPropRingID, // 灭火圈与房子同批撤（官服 #6525 / #6526）
		"28 " + taskPropBossID,
		// 指着韩枫的箭头跟着韩枫进场（官服 S#6551 同批、怪在前；taskmarks.go）：缩放在建档帧里。
		"28 museborn_ydtx_9",
	}
	assertLines(t, taskPropLines(t, s, pl, *frames, map[uint32]string{house.ObjectID: house.ConfigID, ring.ObjectID: ring.ConfigID}),
		want, "读完")
	if step, cur := taskPropTrack(t, pl); step != 4 || cur[2] != 1 {
		t.Fatalf("灭火后应翻到 520: step=%d cur=%v", step, cur)
	}
	if taskBagCount(pl, taskPropBucket) != 1 {
		t.Fatalf("水桶不扣: %d", taskBagCount(pl, taskPropBucket))
	}
	if taskPropFlow(pl) != nil {
		t.Fatal("读条应已结束")
	}
	assertTaskMonsterGone(t, s, pl, house, "步骤过了")
	live := taskSpawnLiveMonsters(s, pl)
	if len(live) != 1 || !strings.EqualFold(live[0].ConfigID, taskPropBossID) {
		t.Fatalf("520 应刷出韩枫一只: %+v", live)
	}
	// 再用：火已经灭了——提示「附近没有熊熊燃烧的火焰」（不是「只有在暮色初章场景才能使用」：
	// 人就在这一幕），不读条、不记进度。
	*frames = nil
	taskPropUseBucket(s, pl, row)
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{`m1 2 "museborn_nofireinrange"`}, "步骤过了再用")
	if step, _ := taskPropTrack(t, pl); step != 4 {
		t.Fatalf("步骤不该再动: %d", step)
	}
	// 火灭了之后（520 在做）切图再回来：韩枫重刷，房子不再出。
	s.taskSpawnAbort(pl)
	*frames = nil
	s.npcTaskLocked(pl, func() { s.taskSpawnReconcile(pl) })
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{"28 " + taskPropBossID,
		"28 museborn_ydtx_9"}, "火灭后切图回来")
	// 杀了韩枫、1343 自动提交（末步；进度行清掉、进已交表）：之后也不再出——进度行没了，
	// 只剩「任务交了」这一条拦着（taskPropWanted）。
	boss := taskSpawnLiveMonsters(s, pl)
	if len(boss) != 1 || !strings.EqualFold(boss[0].ConfigID, taskPropBossID) {
		t.Fatalf("切图回来应只有韩枫: %+v", boss)
	}
	killTaskMonster(s, pl, s.existingFighter(taskSpawnScene, boss[0].ObjectID))
	if !pl.taskCompletedContains(1343) || pl.roleState.TaskTrackOf(1343) != nil {
		t.Fatalf("杀了韩枫 1343 应自动提交: completed=%v track=%+v", pl.roleState.TaskCompleted, pl.roleState.TaskTrackOf(1343))
	}
	s.taskSpawnAbort(pl)
	*frames = nil
	s.npcTaskLocked(pl, func() { s.taskSpawnReconcile(pl) })
	lines := taskPropLines(t, s, pl, *frames, nil)
	if len(pl.taskProps) != 0 {
		t.Fatalf("任务交了不该再出燃烧的房子: %v", lines)
	}
	for _, line := range lines {
		if strings.Contains(line, taskPropHouseID) {
			t.Fatalf("任务交了不该再出燃烧的房子: %v", lines)
		}
	}
}

// 不在触发器里用水桶：单帧提示「您附近没有熊熊燃烧的火焰」，不读条、不扣件、不记进度；
// 走进圆里再用才受理。
func TestTaskPropUseBucketAwayFromFireDenied(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 53)
	house := taskPropToFire(t, s, pl, frames)
	row := taskPropBucketRow(t, pl)
	for _, spot := range [][4]float64{taskSpawnAway, taskPropFireOut} {
		pl.roleState.Position = spot
		*frames = nil
		taskPropUseBucket(s, pl, row)
		assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{`m1 2 "museborn_nofireinrange"`}, "不在火旁")
		if taskPropFlow(pl) != nil {
			t.Fatal("不在火旁不该起读条")
		}
	}
	if step, cur := taskPropTrack(t, pl); step != 3 || cur[2] != 0 || taskBagCount(pl, taskPropBucket) != 1 {
		t.Fatalf("拒绝不该记进度、不该扣件: step=%d cur=%v 水桶=%d", step, cur, taskBagCount(pl, taskPropBucket))
	}
	if _, ok := s.dynamic.spawnOf(taskSpawnScene, house.ObjectID); !ok {
		t.Fatal("房子应还在场上")
	}
	pl.roleState.Position = taskPropFireEdge
	*frames = nil
	taskPropUseBucket(s, pl, row)
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), taskPropReadBar(row), "走进圆里")
}

// 这一步没在做（水桶到手之前 / 开关关着物件进不了场）：同一条「您附近没有熊熊燃烧的
// 火焰」，不读条。
func TestTaskPropUseBucketOutsideStepDenied(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 53)
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	// 519 还没打完就拿着水桶（575 的奖励提前发）：这一步没在做。
	if !s.grantItemUnits(pl, taskPropBucket, 1, "test", func(rolestate.BagItem, string) {}) {
		t.Fatal("发水桶失败")
	}
	row := taskPropBucketRow(t, pl)
	pl.roleState.Position = taskPropFireSpot
	*frames = nil
	taskPropUseBucket(s, pl, row)
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{`m1 2 "museborn_nofireinrange"`}, "523 还没到")
	if step, _ := taskPropTrack(t, pl); step != 1 {
		t.Fatalf("步骤不该动: %d", step)
	}
	// 开关关着（从头关）：房子不出，523 照旧占位推进（1.5 秒后翻过去），水桶用不出去。
	t.Setenv("NINEYIN_TASK_SPAWN", "off")
	s, pl, frames = newTaskSpawnFixture(t, 54)
	taskPropAccept1343(t, s, pl)
	for i := 0; i < 3; i++ { // 519 占位：三只护院
		s.npcTaskStubTick(pl, 1343)
	}
	if track := pl.roleState.TaskTrackOf(1343); track == nil || track.Step != 2 {
		t.Fatalf("519 占位完应在 575: %+v", pl.roleState.TaskTrackOf(1343))
	}
	npc := taskResetSpawn(t, s, taskPropGiveNPC)
	taskTestClick(t, s, pl, npc, 0, frames)
	taskTestClick(t, s, pl, npc, taskMarkfunc(500, 1343), frames)
	if step, _ := taskPropTrack(t, pl); step != 3 {
		t.Fatalf("领完水桶应在 523: %d", step)
	}
	if s.taskPropOnField(pl, 523) || len(pl.taskProps) != 0 {
		t.Fatalf("开关关着不该刷房子: %+v", pl.taskProps)
	}
	row = taskPropBucketRow(t, pl)
	pl.roleState.Position = taskPropFireSpot
	*frames = nil
	taskPropUseBucket(s, pl, row)
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{`m1 2 "museborn_nofireinrange"`}, "开关关着")
	if immediate, scheduled := s.npcTaskAutoStepKind(pl, catalogTask(s.npcTaskCatalogOf(), 1343), taskSpawnStep(t, s, 1343, 523)); !scheduled || immediate {
		t.Fatalf("开关关着 523 应回到占位推进: %t/%t", immediate, scheduled)
	}
	s.npcTaskStubTick(pl, 1343)
	if step, cur := taskPropTrack(t, pl); step != 4 || cur[2] != 1 {
		t.Fatalf("开关关着 523 应占位推进到 520: step=%d cur=%v", step, cur)
	}
}

// 读条中途走动 / 腾空打断（interruptItemUse）：只补收尾三帧，这一步不记、房子不撤；
// 再用照常受理。
func TestTaskPropReadInterruptedVoidsUse(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 53)
	house := taskPropToFire(t, s, pl, frames)
	row := taskPropBucketRow(t, pl)
	pl.roleState.Position = taskPropFireSpot
	*frames = nil
	taskPropUseBucket(s, pl, row)
	flow := taskPropFlow(pl)
	if flow == nil {
		t.Fatal("读条应在进行中")
	}
	*frames = nil
	s.interruptItemUse(pl, flow)
	player := fmt.Sprintf("P[%d/%d]", uint32(0x350000F3), uint32(0x102A))
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{
		"m26", player + "{State=}", fmt.Sprintf("V%d/%d{LockStatus=0}", entergen.BagViewOf(row.ViewID), row.Slot),
	}, "打断")
	if step, cur := taskPropTrack(t, pl); step != 3 || cur[2] != 0 {
		t.Fatalf("打断不该记进度: step=%d cur=%v", step, cur)
	}
	if _, ok := s.dynamic.spawnOf(taskSpawnScene, house.ObjectID); !ok {
		t.Fatal("打断不该撤房子")
	}
	// 迟到的读条结束定时器：空转。
	*frames = nil
	s.finishItemUse(pl, flow)
	if len(*frames) != 0 {
		t.Fatalf("打断后的读条结束应空转: %v", taskPropLines(t, s, pl, *frames, nil))
	}
	// 再用。
	*frames = nil
	taskPropUseBucket(s, pl, row)
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), taskPropReadBar(row), "再用")
	if flow = taskPropFlow(pl); flow == nil {
		t.Fatal("读条应在进行中")
	}
	*frames = nil
	s.finishItemUse(pl, flow)
	if step, cur := taskPropTrack(t, pl); step != 4 || cur[2] != 1 {
		t.Fatalf("再用读完应办成: step=%d cur=%v\n%s", step, cur, strings.Join(taskPropLines(t, s, pl, *frames, nil), "\n"))
	}
}

// 读条期间这一步已经过了（GM 直接记满）：落定作废，只有读条收尾三帧。
func TestTaskPropReadEndsAfterStepChanged(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 53)
	taskPropToFire(t, s, pl, frames)
	row := taskPropBucketRow(t, pl)
	pl.roleState.Position = taskPropFireSpot
	*frames = nil
	taskPropUseBucket(s, pl, row)
	flow := taskPropFlow(pl)
	if flow == nil {
		t.Fatal("读条应在进行中")
	}
	s.npcTaskLocked(pl, func() {
		track := pl.roleState.TaskTrackOf(1343)
		track.Cur = append(track.Cur, 0, 0)[:3]
		track.Cur[2] = 1
		track.Step = 4
	})
	*frames = nil
	s.finishItemUse(pl, flow)
	player := fmt.Sprintf("P[%d/%d]", uint32(0x350000F3), uint32(0x102A))
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{
		"m26", player + "{State=}", fmt.Sprintf("V%d/%d{LockStatus=0}", entergen.BagViewOf(row.ViewID), row.Slot),
	}, "步骤已过")
	if step, cur := taskPropTrack(t, pl); step != 4 || cur[2] != 1 {
		t.Fatalf("落定不该再记一遍: step=%d cur=%v", step, cur)
	}
}

// 撤场与作废：切图前作废发 0x0E 注销房子；对账时任务没交就再刷出来（切回来 / 重登）。
// 灭火这一步在做时下线：这一场作废（taskreset.go），但房子照旧烧着——作废待重置、重登
// 进来对账再刷出来（用户 2026-12-20「没做完就下线，任务作废、需重新接；但房子的燃烧状态
// 在未完成任务时应该一直在」）。
func TestTaskPropHouseLeavesAndReturns(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 53)
	house := taskPropToFire(t, s, pl, frames)
	ring := taskPropRingOf(t, s, pl)
	*frames = nil
	s.taskSpawnAbort(pl)
	assertLines(t, taskPropLines(t, s, pl, *frames, map[uint32]string{house.ObjectID: house.ConfigID, ring.ObjectID: ring.ConfigID}),
		[]string{"0E " + taskPropHouseID, "0E " + taskPropRingID}, "切图前作废")
	assertTaskMonsterGone(t, s, pl, house, "作废后")
	if step, _ := taskPropTrack(t, pl); step != 3 {
		t.Fatalf("作废会话不动任务进度: %d", step)
	}
	// 重登 / 切回来：对账把房子与灭火圈再刷出来。
	*frames = nil
	s.npcTaskLocked(pl, func() { s.taskSpawnReconcile(pl) })
	house2 := taskPropHouseOf(t, s, pl)
	got := taskPropLines(t, s, pl, *frames, nil)
	want := []string{
		"28 " + taskPropHouseID,
		fmt.Sprintf("2D %s{CollideRadius=0.375,CantBeAttack=1,BufferInfo1=2B3,%X,%X,0,0,0,Level=1,Scale=0.750,0.750,0.750}",
			taskPropHouseID, house2.ObjectID, house2.OwnerID),
		"28 " + taskPropRingID,
	}
	assertLines(t, got, want, "重登对账")
	// 灭火这一步在做时下线：这一场按失败收掉，房子不动——任务没交、火没灭。
	s.taskResetExitDrop(pl)
	if pl.taskAcceptedContains(1343) || pl.roleState.TaskTrackOf(1343) != nil {
		t.Fatalf("灭火这一步在下线时应按失败收掉: %+v", pl.roleState.TaskAccepted)
	}
	if _, ok := s.dynamic.spawnOf(taskSpawnScene, house2.ObjectID); !ok {
		t.Fatal("作废不动房子")
	}
	// 重登（离场链清运行时对象与登记 → 进场对账）：作废待重置，房子照旧烧着。
	s.taskSpawnDrop(pl)
	s.releasePlayerDummies(pl)
	if s.taskPropOnField(pl, 523) {
		t.Fatal("前提：离场链清掉房子")
	}
	*frames = nil
	s.npcTaskLocked(pl, func() { s.taskSpawnReconcile(pl) })
	house3 := taskPropHouseOf(t, s, pl)
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{
		"28 " + taskPropHouseID,
		fmt.Sprintf("2D %s{CollideRadius=0.375,CantBeAttack=1,BufferInfo1=2B3,%X,%X,0,0,0,Level=1,Scale=0.750,0.750,0.750}",
			taskPropHouseID, house3.ObjectID, house3.OwnerID),
		"28 " + taskPropRingID,
	}, "作废待重置重登")
}

// 轮得到才出：前置（1342）没交时对账不出房子；交了（1343 还没接）就出——任务没交就一直在，
// 不看接没接。作废待重置那一段见 TestTaskPropHouseLeavesAndReturns。
func TestTaskPropHouseOnceReachable(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 53)
	*frames = nil
	s.npcTaskLocked(pl, func() { s.taskSpawnReconcile(pl) })
	if len(pl.taskProps) != 0 {
		t.Fatalf("前置没交不该出房子: %+v", pl.taskProps)
	}
	completePreTasks(s, pl, 1343)
	*frames = nil
	s.npcTaskLocked(pl, func() { s.taskSpawnReconcile(pl) })
	house := taskPropHouseOf(t, s, pl)
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{
		"28 " + taskPropHouseID,
		fmt.Sprintf("2D %s{CollideRadius=0.375,CantBeAttack=1,BufferInfo1=2B3,%X,%X,0,0,0,Level=1,Scale=0.750,0.750,0.750}",
			taskPropHouseID, house.ObjectID, house.OwnerID),
		"28 " + taskPropRingID,
	}, "前置交了、任务还没接：房子出场")
}

// taskPropDrainIDs 让这一场景的动态对象号耗尽：场景内序号推到上限、固定段推到尾——之后
// taskSpawnOne 分不到号。返回的函数还原固定段（场景内序号回不去：之后这一场的动态对象走
// 固定段）。
func taskPropDrainIDs(s *Server) (restore func()) {
	catalog := s.sceneNPCCatalog(taskSpawnScene)
	npcCatalogMu.Lock()
	for {
		if _, _, ok := catalog.ident.Alloc(1 << 20); !ok {
			break
		}
	}
	npcCatalogMu.Unlock()
	s.dynamic.mu.Lock()
	next := s.dynamic.next
	s.dynamic.next = dynamicObjectBase + dynamicObjectSpan
	s.dynamic.mu.Unlock()
	return func() {
		s.dynamic.mu.Lock()
		s.dynamic.next = next
		s.dynamic.mu.Unlock()
	}
}

// 房子不在场上（刷失败那种：进场后物件没了、动态对象号也耗尽、对账刷不出来）：到 523 这
// 一步办不成——成为当前步那一下就回占位推进（npcTaskAutoSteps 排定时器），任务不卡死；
// 人在火旁用水桶只回「附近没有火焰」。
func TestTaskPropSpawnFailureFallsBackToStub(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 53)
	taskPropAccept1343(t, s, pl)
	house := taskPropHouseOf(t, s, pl)
	if seq := pl.taskStubSeq[1343]; seq != 0 {
		t.Fatalf("前提：523 刷得出，成为当前步之前没排过占位定时器: %+v", pl.taskStubSeq)
	}
	// 对账刷不出物件：场景内序号与固定段的动态对象号都耗尽，场上那一个也没了。
	restore := taskPropDrainIDs(s)
	defer restore()
	s.releaseDynamic(house.ObjectID, false)
	delete(pl.taskProps, 523)
	taskPropToBucket(t, s, pl, frames)
	if s.taskPropOnField(pl, 523) {
		t.Fatal("前提：对账刷不出房子")
	}
	pl.roleState.Position = taskPropFireSpot
	*frames = nil
	taskPropUseBucket(s, pl, taskPropBucketRow(t, pl))
	assertLines(t, taskPropLines(t, s, pl, *frames, nil), []string{`m1 2 "museborn_nofireinrange"`}, "房子不在场上用水桶")
	task := catalogTask(s.npcTaskCatalogOf(), 1343)
	if immediate, scheduled := s.npcTaskAutoStepKind(pl, task, taskSpawnStep(t, s, 1343, 523)); !scheduled || immediate {
		t.Fatalf("物件不在场上，523 应回到占位推进: %t/%t", immediate, scheduled)
	}
	if seq := pl.taskStubSeq[1343]; seq == 0 {
		t.Fatalf("成为当前步那一下应排上占位定时器，不然这一步没人推进: %+v", pl.taskStubSeq)
	}
	restore()
	s.npcTaskStubTick(pl, 1343)
	if step, cur := taskPropTrack(t, pl); step != 4 || cur[2] != 1 {
		t.Fatalf("应占位推进到 520: step=%d cur=%v", step, cur)
	}
	if live := taskSpawnLiveMonsters(s, pl); len(live) != 1 || !strings.EqualFold(live[0].ConfigID, taskPropBossID) {
		t.Fatalf("520 应刷出韩枫一只: %+v", live)
	}
}

// writeTaskPropItemTree 只有一只水桶的物品微型产物：功能包 1503 不读条（瞬时）。
func writeTaskPropItemTree(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"path_config.xml": `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`,
		"ItemUse.xml": `<Object>
	<Property ID="useitem_museborn_2" script="ToolItem" ItemType="60" ViewID="4" Name="水桶(满)" MaxAmount="1" LogicPack="1" FuncPack="1503"/>
</Object>`,
		"item_func_static.xml": `<Object><Property ID="1503" PrepareAction="interact020b"/></Object>`,
		"item_logic_pack.xml": `<Object>
	<Property ID="1" BindType="0" SpecialItem="0" CantDepot="0" CantExchange="0" CantDelete="0" CantChuck="0" CantMove="0" CantSell="0" DropRatio="0"/>
</Object>`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_ITEM_XML", dir)
	t.Cleanup(resetItemCatalog)
	resetItemCatalog()
}

// 功能包不读条的脚本步物品：受理即办成——横幅 → 完成簇 → 撤房子 → 韩枫，没有读条帧。
func TestTaskPropUseBucketInstant(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 53)
	writeTaskPropItemTree(t)
	if def, ok := s.itemCatalogOf().Definition(taskPropBucket); !ok {
		t.Fatal("微型物品树里没有水桶")
	} else if pack, has := def.FuncPack(); !has || pack.PrepareTimeMS != 0 {
		t.Fatalf("微型产物的功能包应不读条: %+v", pack)
	}
	house := taskPropToFire(t, s, pl, frames)
	ring := taskPropRingOf(t, s, pl)
	row := taskPropBucketRow(t, pl)
	pl.roleState.Position = taskPropFireSpot
	*frames = nil
	taskPropUseBucket(s, pl, row)
	want := []string{
		`m1 2 "museborn_succdelfire"`,
		"13 Record row=2 c4=1", "13 Accepted row=0 c8=4", "13 Record row=2 c9=33", "13 Record row=2 c9=49",
		`m1 2 "Borninfo_1343_31"`, `m371 "voice_pofang_help"`, "13 Record row=3 c9=1",
		`m24 obj(350000f3/102a) 40 "task_ok"`,
		"m18 " + taskTestIdent(taskResetSpawn(t, s, taskPropGiveNPC)) + ` ""`,
		"0E " + taskPropHouseID,
		"0E " + taskPropRingID,
		"28 " + taskPropBossID,
		// 指着韩枫的箭头跟着韩枫进场（官服 S#6551 同批、怪在前；taskmarks.go）：缩放在建档帧里。
		"28 museborn_ydtx_9",
	}
	assertLines(t, taskPropLines(t, s, pl, *frames, map[uint32]string{house.ObjectID: house.ConfigID, ring.ObjectID: ring.ConfigID}), want, "瞬时")
	if step, cur := taskPropTrack(t, pl); step != 4 || cur[2] != 1 || taskBagCount(pl, taskPropBucket) != 1 {
		t.Fatalf("瞬时使用应办成且不扣件: step=%d cur=%v 水桶=%d", step, cur, taskBagCount(pl, taskPropBucket))
	}
}

// 开关 NINEYIN_TASK_HINTS=off：523 记满后不出头目横幅与帮助窗，其余帧序不变。
func TestTaskPropDoneHintsFollowSwitch(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 53)
	taskPropToFire(t, s, pl, frames)
	row := taskPropBucketRow(t, pl)
	pl.roleState.Position = taskPropFireSpot
	t.Setenv("NINEYIN_TASK_HINTS", "off")
	*frames = nil
	taskPropUseBucket(s, pl, row)
	flow := taskPropFlow(pl)
	if flow == nil {
		t.Fatal("读条应在进行中")
	}
	*frames = nil
	s.finishItemUse(pl, flow)
	lines := taskPropLines(t, s, pl, *frames, nil)
	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, "Borninfo_1343_31") || strings.Contains(joined, "voice_pofang_help") {
		t.Fatalf("提示开关关着不该出头目横幅与帮助窗:\n%s", joined)
	}
	if !strings.Contains(joined, `m1 2 "museborn_succdelfire"`) {
		t.Fatalf("灭火横幅是脚本步自己的，不受提示开关管:\n%s", joined)
	}
	if step, cur := taskPropTrack(t, pl); step != 4 || cur[2] != 1 {
		t.Fatalf("开关只管提示，步骤照常办成: step=%d cur=%v", step, cur)
	}
}
