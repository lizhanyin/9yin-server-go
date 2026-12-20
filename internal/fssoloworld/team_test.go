package fssoloworld

// team_test.go 组队面（team.go；docs\official\组队系统官服抓包定版.md）：
// 建队簇（0x11 行＋m395＋属性块六条＋m681×2＋m1 三连＋三帧 0x13＋m396）、
// 分配方式 / 品质下限、解散与退队簇（清零＋0x14 卸表＋m395 4）、重入重推、
// 断线清队；真人多人队（邀请 / 应答 / 成队 / 入队 / 踢人 / 转让 / 成员设置 / 状态拍）按官服
// 双开包的簇序。

import (
	"encoding/binary"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// teamFixture 一个站姑苏的在线玩家（带 roleState 与名字）。
func teamFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(51, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.Name = "测试侠"
	pl.roleState.Scene = `ini\scene\city02_SuZhou`
	pl.roleState.Resource = "city02_SuZhou"
	pl.roleState.Position = [4]float64{327, 3.7, 759, 1.5}
	return s, pl
}

// teamSend 发一条自定义消息。
func teamSend(t *testing.T, s *Server, pl *Player, id int32, values ...entergen.CustomValue) {
	t.Helper()
	frame, err := entergen.CustomMessageFrame(id, values...)
	if err != nil {
		t.Fatal(err)
	}
	if !s.clientCustom(pl, frame) {
		t.Fatalf("m%d 被拒", id)
	}
}

// teamFramesOfType 数指定 op 的帧（全 target）。
func teamFramesOfType(sent [][]byte, opcode byte) int {
	n := 0
	for _, frame := range sent {
		if len(frame) > 0 && frame[0] == opcode {
			n++
		}
	}
	return n
}

// teamGridCells 收集 rec91 的 0x13 逐格写 (col, byte 值)。
func teamGridCells(sent [][]byte) [][2]int {
	idx := uint16(clientdata.MustRecordIndexByName("team_rec"))
	var out [][2]int
	for _, frame := range sent {
		if len(frame) < 17 || frame[0] != 0x13 || frame[1] != 0 {
			continue
		}
		if binary.LittleEndian.Uint16(frame[10:12]) != idx {
			continue
		}
		col := int(frame[16])
		val := int(frame[17]) // byte 列的值
		out = append(out, [2]int{col, val})
	}
	return out
}

// TestTeamCreateCluster 建队簇：帧形与官服序（0x11 行 → m395 → 0x10×6 →
// m681×2 → m1 三连 → 0x13 c1/c7/c9 → m396）。
func TestTeamCreateCluster(t *testing.T) {
	s, pl := teamFixture(t)
	dump := entryCapture(t)
	teamSend(t, s, pl, 310)
	if pl.team == nil {
		t.Fatal("m310 未建队")
	}
	team := pl.team
	if team.id != 1 || len(team.unique) != 32 {
		t.Fatalf("TeamID/UniqueID: %d/%q", team.id, team.unique)
	}
	sent := dump()
	idx := uint16(clientdata.MustRecordIndexByName("team_rec"))
	// 0x11 rec91 行 0 一条。
	n := 0
	for _, frame := range sent {
		if len(frame) >= 14 && frame[0] == 0x11 && frame[1] == 0 &&
			binary.LittleEndian.Uint16(frame[10:12]) == idx {
			n++
		}
	}
	if n != 1 {
		t.Errorf("应推一条 rec91 行: %d", n)
	}
	// 属性块六条（TeamID 352 / Captain 353 / PickMode 354 / Quality 355 /
	// MemberCount 359 / UniqueID 360）。
	for _, prop := range []uint16{352, 353, 354, 355, 359, 360} {
		if !teamHasPropFrame(sent, prop) {
			t.Errorf("缺属性 %d 帧", prop)
		}
	}
	// m395 [0, 名] 一条；m681 两条（[3,4]/[3,19]）；m396 一条。
	if got := entryCustomFrames(sent, 395); len(got) != 1 {
		t.Errorf("m395 应一条: %d", len(got))
	}
	reg := entryCustomFrames(sent, 681)
	if len(reg) != 2 {
		t.Fatalf("m681 应两条: %d", len(reg))
	}
	if reg[0].Values[1].Int32 != 3 || reg[0].Values[2].Int32 != 4 ||
		reg[1].Values[2].Int32 != 19 {
		t.Errorf("m681 建队形 [3,4]/[3,19]: %+v", reg)
	}
	if got := entryCustomFrames(sent, 396); len(got) != 1 {
		t.Errorf("m396 应一条: %d", len(got))
	} else {
		status := got[0]
		if status.Values[3].Int32 != 1 || status.Values[4].Float32 != 327 ||
			status.Values[5].Int32 != 2 || status.Values[6].Float32 != 759 {
			t.Errorf("m396 坐标键值对: %+v", status.Values)
		}
	}
	// m1 三连：7307（kind 2）→ 默认方式 7325（kind 1）→ 默认品质 7339（kind 1）。
	tips := entryCustomFrames(sent, 1)
	wantKeys := []string{"7307", "7325", "7339"}
	wantKind := []int32{2, 1, 1}
	for i, key := range wantKeys {
		found := false
		for _, tip := range tips {
			if len(tip.Values) >= 3 && tip.Values[2].Text == key && tip.Values[1].Int32 == wantKind[i] {
				found = true
			}
		}
		if !found {
			t.Errorf("建队 m1 三连缺 %s（kind %d）", key, wantKind[i])
		}
	}
	// 三帧 0x13：c1 场景 / c7 实力 / c9 称号（c7 是 byte 列可从 teamGridCells 验）。
	cells := teamGridCells(sent)
	hasC7 := false
	for _, c := range cells {
		if c[0] == 7 {
			hasC7 = true
		}
	}
	if !hasC7 {
		t.Error("建队应 0x13 补 c7 实力")
	}
}

// teamHasPropFrame 0x10 单属性帧里有没有该属性。
func teamHasPropFrame(sent [][]byte, prop uint16) bool {
	for _, frame := range sent {
		if len(frame) < 15 || frame[0] != 0x10 || frame[1] != 0 {
			continue
		}
		if binary.LittleEndian.Uint16(frame[10:12]) != 1 {
			continue // 只看单属性帧
		}
		if binary.LittleEndian.Uint16(frame[12:14]) == prop {
			return true
		}
	}
	return false
}

// TestTeamPickModeAndQuality 分配方式：0x10 prop354＋（≠3）c4 写 0→1 两帧＋m1
// 文案；模式 3 零 c4 帧。品质：只回 m1（官服形）。
func TestTeamPickModeAndQuality(t *testing.T) {
	s, pl := teamFixture(t)
	dump := entryCapture(t)
	teamSend(t, s, pl, 310)
	// 官服试遍 0/1/5/3/2：模式 3（队长分配）例外零 c4 帧。
	for _, mode := range []int32{0, 1, 5, 3, 2} {
		before := len(teamGridCells(dump()))
		teamSend(t, s, pl, 315, entergen.CustomInt(mode))
		cells := teamGridCells(dump())
		added := cells[before:]
		if mode == 3 {
			if len(added) != 0 {
				t.Errorf("模式 3 应零 c4 帧: %+v", added)
			}
		} else if len(added) != 2 || added[0] != [2]int{4, 0} || added[1] != [2]int{4, 1} {
			t.Errorf("模式 %d 应 c4 写 0→1 两帧: %+v", mode, added)
		}
	}
	if pl.team.pickMode != 2 {
		t.Errorf("最终模式应 2（队伍分配）: %d", pl.team.pickMode)
	}
	// 文案键逐档。
	for _, c := range []struct {
		mode int32
		key  string
	}{{0, "7323"}, {1, "7324"}, {5, "7364"}, {3, "7326"}, {2, "7325"}} {
		teamSend(t, s, pl, 315, entergen.CustomInt(c.mode))
		tips := entryCustomFrames(dump(), 1)
		last := tips[len(tips)-1]
		if last.Values[2].Text != c.key {
			t.Errorf("模式 %d 文案应 %s: %s", c.mode, c.key, last.Values[2].Text)
		}
	}
	// 品质 3 → 7340，只回 m1（无 0x10/0x13）。
	propsBefore := teamFramesOfType(dump(), 0x10)
	gridsBefore := len(teamGridCells(dump()))
	teamSend(t, s, pl, 314, entergen.CustomInt(3))
	if pl.team.pickQuality != 3 {
		t.Errorf("品质应 3: %d", pl.team.pickQuality)
	}
	if got := teamFramesOfType(dump(), 0x10); got != propsBefore {
		t.Errorf("品质变更不应推属性帧: %d→%d", propsBefore, got)
	}
	if got := len(teamGridCells(dump())); got != gridsBefore {
		t.Errorf("品质变更不应推 0x13: %d→%d", gridsBefore, got)
	}
	tips := entryCustomFrames(dump(), 1)
	if tips[len(tips)-1].Values[2].Text != "7340" {
		t.Errorf("品质 3 文案应 7340（铜）: %s", tips[len(tips)-1].Values[2].Text)
	}
}

// TestTeamDissolveAndLeave 解散与退队簇同形：属性块清零＋0x14 卸表＋m395 4＋
// m681 [4,4]/[4,19]＋m1；不在队里再发零应答。
func TestTeamDissolveAndLeave(t *testing.T) {
	s, pl := teamFixture(t)
	dump := entryCapture(t)
	send := func(id int32) {
		frame, err := entergen.CustomMessageFrame(id)
		if err != nil {
			t.Fatal(err)
		}
		s.clientCustom(pl, frame)
	}
	// 不在队里：m444/m312/m309/m314/m315 全零应答。
	for _, id := range []int32{444, 312, 309, 314, 315} {
		before := len(dump())
		send(id)
		if len(dump()) != before {
			t.Errorf("无队时 m%d 应零应答", id)
		}
	}
	// 建队 → 解散。
	teamSend(t, s, pl, 310)
	before := len(dump())
	send(444)
	sent := dump()[before:]
	idx := uint16(clientdata.MustRecordIndexByName("team_rec"))
	unmounted := false
	for _, frame := range sent {
		if len(frame) == 12 && frame[0] == 0x14 && frame[1] == 0 &&
			binary.LittleEndian.Uint16(frame[10:12]) == idx {
			unmounted = true
		}
	}
	if !unmounted {
		t.Error("解散应发 0x14 sub=0 rec=91 卸表帧")
	}
	// 属性块清零：TeamID=0（单属性帧 idx 352 值 0）。
	if !teamHasZeroProp(sent, 352) {
		t.Error("解散应清 TeamID=0")
	}
	if got := entryCustomFrames(sent, 395); len(got) != 1 || got[0].Values[1].Int32 != 4 {
		t.Errorf("解散应 m395 [4]: %+v", got)
	}
	reg := entryCustomFrames(sent, 681)
	if len(reg) != 2 || reg[0].Values[1].Int32 != 4 {
		t.Errorf("解散 m681 应 [4,4]/[4,19]: %+v", reg)
	}
	tips := entryCustomFrames(sent, 1)
	if tips[len(tips)-1].Values[2].Text != "7312" {
		t.Errorf("解散文案应 7312: %s", tips[len(tips)-1].Values[2].Text)
	}
	if pl.team != nil {
		t.Error("解散后应出队")
	}
	// 再建 → 退队（29351）。
	teamSend(t, s, pl, 310)
	before = len(dump())
	send(312)
	sent = dump()[before:]
	tips = entryCustomFrames(sent, 1)
	if tips[len(tips)-1].Values[2].Text != "29351" {
		t.Errorf("退队文案应 29351: %s", tips[len(tips)-1].Values[2].Text)
	}
	if pl.team != nil {
		t.Error("退队后应出队")
	}
}

// teamHasZeroProp 属性帧里该属性值是否为 0（[10 t obj4 own4 count2 idx2
// value]——int32 线型值在 [14:18]）。
func teamHasZeroProp(sent [][]byte, prop uint16) bool {
	for _, frame := range sent {
		if len(frame) < 18 || frame[0] != 0x10 || frame[1] != 0 {
			continue
		}
		if binary.LittleEndian.Uint16(frame[10:12]) != 1 ||
			binary.LittleEndian.Uint16(frame[12:14]) != prop {
			continue
		}
		if binary.LittleEndian.Uint32(frame[14:18]) == 0 {
			return true
		}
	}
	return false
}

// TestTeamReentryPush 在队切场景：重入簇重推 rec91 行（含现场景）与属性块。
func TestTeamReentryPush(t *testing.T) {
	s, pl := teamFixture(t)
	dump := entryCapture(t)
	prevGap := sceneSwitchGap
	sceneSwitchGap = 5 * time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	teamSend(t, s, pl, 310)
	// 同场景传送不走重入簇——切去出生村再回姑苏（世界场景往返）。
	dest := sceneDestination{Config: `ini\scene\born03_yanyuzhuang`, Resource: "born03_yanyuzhuang",
		Position: [4]float64{100, 5, 200, 1.5}}
	if err := s.transferPlayer(pl, dest, "test"); err != nil {
		t.Fatal(err)
	}
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	sent := dump()
	idx := uint16(clientdata.MustRecordIndexByName("team_rec"))
	rows := 0
	for _, frame := range sent {
		if len(frame) >= 14 && frame[0] == 0x11 && frame[1] == 0 &&
			binary.LittleEndian.Uint16(frame[10:12]) == idx {
			rows++
		}
	}
	if rows != 2 { // 建队 1 ＋ 重入 1
		t.Fatalf("建队＋重入应共 2 条 rec91 行: %d", rows)
	}
	if !teamHasPropFrame(sent, 352) {
		t.Error("重入应重推属性块")
	}
	// 重入行的 c1＝新场景（暮色包就绪簇 0x13 rec=91 c1 的本服对位——一步到位）。
	if scene := teamRowScene(t, sent, idx, 2); scene != `ini\scene\born03_yanyuzhuang` {
		t.Errorf("重入行 c1 应新场景: %q", scene)
	}
	// 断线清队（含 s.teams 表项——漏删会无限累积）。
	s.teamDropOnDisconnect(pl)
	if pl.team != nil || len(s.teams) != 0 {
		t.Errorf("断线应清队并删表项: team=%v teams=%d", pl.team, len(s.teams))
	}
}

// teamRowScene 解第 n 条 rec91 0x11 行的 c1 SCENE（布局 [11 t obj4 own4 rec2
// 行2 数2 列…]：c0 宽串 u32 长度（含 2B NUL）＋数据，随后 c1 窄串）。
func teamRowScene(t *testing.T, sent [][]byte, idx uint16, want int) string {
	t.Helper()
	n := 0
	for _, frame := range sent {
		if len(frame) < 22 || frame[0] != 0x11 || frame[1] != 0 ||
			binary.LittleEndian.Uint16(frame[10:12]) != idx {
			continue
		}
		n++
		if n != want {
			continue
		}
		nameLen := int(binary.LittleEndian.Uint32(frame[16:20]))
		off := 20 + nameLen // c0 宽串数据尾
		if off+4 > len(frame) {
			t.Fatalf("行帧太短: %d", len(frame))
		}
		sceneLen := int(binary.LittleEndian.Uint32(frame[off : off+4]))
		if sceneLen == 0 || off+4+sceneLen > len(frame) {
			t.Fatalf("c1 长度异常: %d", sceneLen)
		}
		return string(frame[off+4 : off+4+sceneLen-1]) // 去 NUL
	}
	t.Fatalf("没有第 %d 条 rec91 行", want)
	return ""
}

// ---- 真人多人队（官服双开包定版） ----

// teamSink 抓发给这个玩家的帧；teamTake 取走并清空。
func teamSink(t *testing.T, pl *Player) *[][]byte {
	t.Helper()
	var frames [][]byte
	pl.outSink = &frames
	t.Cleanup(func() { pl.outSink = nil })
	return &frames
}

func teamTake(frames *[][]byte) [][]byte {
	out := *frames
	*frames = nil
	return out
}

// teamPlayer 名册里挂了名字的一个在线真人（m445 按名字找得到人）＋它的下行帧捕获。
func teamPlayer(t *testing.T, s *Server, conn uint32, name string, x, z float64) (*Player, *[][]byte) {
	t.Helper()
	id := wireIdent{objectID: 0x0E000300 + conn, ownerID: uint32(0x3000 + conn)}
	pl := presenceJoin(s, conn, name, id, [4]float64{x, 3.7, z, 1.5})
	return pl, teamSink(t, pl)
}

// teamClock 可拨的战斗时钟（邀请过期、状态拍都挂在它上面）；teamAdvance 拨 d 并跑到点的事件。
func teamClock(t *testing.T) *time.Time {
	t.Helper()
	prev := combatNow
	now := time.Unix(1_700_000_000, 0)
	combatNow = func() time.Time { return now }
	t.Cleanup(func() { combatNow = prev })
	return &now
}

func teamAdvance(clock *time.Time, s *Server, d time.Duration) {
	*clock = clock.Add(d)
	s.CombatPump()
}

// teamRecruit a 邀请 b、b 答应（a 没队＝成队；有队＝入队），返回答应这一拍两边收到的帧。
func teamRecruit(t *testing.T, s *Server, a, b *Player, fa, fb *[][]byte) (sentA, sentB [][]byte) {
	t.Helper()
	var teamID int32
	if a.team != nil {
		teamID = a.team.id
	}
	teamSend(t, s, a, 445, entergen.CustomWideString(b.Name))
	teamTake(fa)
	if req := entryCustomFrames(teamTake(fb), 29); len(req) != 1 || req[0].Values[3].Int32 != teamID {
		t.Fatalf("应收到 m29 [16, %s, %d]: %+v", a.Name, teamID, req)
	}
	teamSend(t, s, b, 101, entergen.CustomInt(16), entergen.CustomWideString(a.Name), entergen.CustomInt(1),
		entergen.CustomFloat64(float64(teamID)))
	return teamTake(fa), teamTake(fb)
}

// teamTips m1 提示的文案键（按发出顺序）；teamTipHas 有没有这条带名字参数的提示。
func teamTips(sent [][]byte) []string {
	var keys []string
	for _, tip := range entryCustomFrames(sent, 1) {
		keys = append(keys, tip.Values[2].Text)
	}
	return keys
}

func teamTipHas(sent [][]byte, key, name string) bool {
	for _, tip := range entryCustomFrames(sent, 1) {
		if tip.Values[2].Text == key && (name == "" || len(tip.Values) >= 4 && tip.Values[3].Text == name) {
			return true
		}
	}
	return false
}

// teamPropU32 单属性帧里该属性的整数 / 字节值（字节型的帧值区只有 1 字节）；teamUnmounted 有没有
// rec91 的 0x14 卸表帧。
func teamPropU32(sent [][]byte, prop uint16) (uint32, bool) {
	for _, frame := range sent {
		if len(frame) < 15 || frame[0] != 0x10 || frame[1] != 0 ||
			binary.LittleEndian.Uint16(frame[10:12]) != 1 || binary.LittleEndian.Uint16(frame[12:14]) != prop {
			continue
		}
		var v uint32
		for i := 14; i < len(frame) && i < 18; i++ {
			v |= uint32(frame[i]) << (8 * (i - 14))
		}
		return v, true
	}
	return 0, false
}

func teamUnmounted(sent [][]byte) bool {
	idx := uint16(clientdata.MustRecordIndexByName("team_rec"))
	for _, frame := range sent {
		if len(frame) == 12 && frame[0] == 0x14 && binary.LittleEndian.Uint16(frame[10:12]) == idx {
			return true
		}
	}
	return false
}

// teamCooldownCells 收 cooldown_rec 的 0x13 逐格写 (行, 列, 值)——四列 [u32 u64 u64 u16]。
func teamCooldownCells(sent [][]byte) [][3]uint64 {
	rec := uint16(clientdata.MustRecordIndexByName("cooldown_rec"))
	var out [][3]uint64
	for _, frame := range sent {
		if len(frame) < 18 || frame[0] != 0x13 || binary.LittleEndian.Uint16(frame[10:12]) != rec {
			continue
		}
		var v uint64
		switch col := int(frame[16]); col {
		case 0:
			v = uint64(binary.LittleEndian.Uint32(frame[17:]))
		case 1, 2:
			v = binary.LittleEndian.Uint64(frame[17:])
		case 3:
			v = uint64(binary.LittleEndian.Uint16(frame[17:]))
		}
		out = append(out, [3]uint64{uint64(binary.LittleEndian.Uint16(frame[14:16])), uint64(frame[16]), v})
	}
	return out
}

// teamFlow 帧流的大类序列（连续同类并成一个字母）：R＝rec91 行、D＝删行、C＝逐格写、P＝队伍
// 属性帧、U＝卸表、L＝m395 名单、S＝m396 状态、G＝m681、T＝m1 提示——对照官服簇的先后。
func teamFlow(sent [][]byte) string {
	rec := uint16(clientdata.MustRecordIndexByName("team_rec"))
	var flow strings.Builder
	last := byte(0)
	for _, frame := range sent {
		if len(frame) < 12 {
			continue
		}
		kind := byte(0)
		switch frame[0] {
		case 0x1E:
			if msg, err := entergen.ParseCustomMessage(frame); err == nil && len(msg.Values) > 0 {
				kind = map[int32]byte{395: 'L', 396: 'S', 681: 'G', 1: 'T'}[msg.Values[0].Int32]
			}
		case 0x11, 0x12, 0x13, 0x14:
			if binary.LittleEndian.Uint16(frame[10:12]) == rec {
				kind = map[byte]byte{0x11: 'R', 0x12: 'D', 0x13: 'C', 0x14: 'U'}[frame[0]]
			}
		case 0x10:
			if prop := binary.LittleEndian.Uint16(frame[12:14]); binary.LittleEndian.Uint16(frame[10:12]) == 1 && prop >= 352 && prop <= 360 {
				kind = 'P'
			}
		}
		if kind != 0 && kind != last {
			flow.WriteByte(kind)
			last = kind
		}
	}
	return flow.String()
}

// teamFormed 收整份队伍态那一拍的断言：行→名单→属性块→m681→提示→补写→m396；fresh＝这一拍才
// 进队的人，他的 TeamID 排在最前（PRLPGTCS）；subs＝应收的 m396 各条首参。
func teamFormed(t *testing.T, sent [][]byte, who, tip string, fresh bool, subs []int32, names ...string) {
	t.Helper()
	want := "RLPGTCS"
	if fresh {
		want = "P" + want
	}
	if flow := teamFlow(sent); flow != want {
		t.Errorf("%s：整份队伍态的簇应为 %s: %s", who, want, flow)
	}
	if tips := teamTips(sent); strings.Join(tips, ",") != tip+",7325,7339" {
		t.Errorf("%s：提示应 %s/7325/7339: %v", who, tip, tips)
	}
	rows, _ := companionTeamRows(t, sent)
	if len(rows) != len(names) {
		t.Fatalf("%s：应收 %d 行: %+v", who, len(names), rows)
	}
	for i, name := range names {
		if rows[i].row != uint16(i) || rows[i].name != name {
			t.Errorf("%s：行 %d = %+v, want %s", who, i, rows[i], name)
		}
	}
	if list := entryCustomFrames(sent, 395); len(list) != 1 || len(list[0].Values) != 2+7*len(names) || list[0].Values[1].Int32 != 0 {
		t.Errorf("%s：m395 应一条带全员（每人 7 值）: %d 条", who, len(list))
	}
	if n, ok := teamPropU32(sent, 359); !ok || n != uint32(len(names)) {
		t.Errorf("%s：TeamMemberCount = %d（发过 %v）, want %d", who, n, ok, len(names))
	}
	if _, ok := teamPropU32(sent, 358); ok {
		t.Errorf("%s：普通队不该带 TeamType 帧", who)
	}
	if reg := entryCustomFrames(sent, 681); len(reg) != 2 || reg[0].Values[1].Int32 != 3 {
		t.Errorf("%s：m681 应建队两条: %+v", who, reg)
	}
	if st := entryCustomFrames(sent, 396); len(st) != len(subs) {
		t.Errorf("%s：m396 应 %d 条: %d 条", who, len(subs), len(st))
	} else {
		for i, sub := range subs {
			if st[i].Values[1].Int32 != sub {
				t.Errorf("%s：第 %d 条 m396 首参 = %d, want %d", who, i, st[i].Values[1].Int32, sub)
			}
		}
	}
}

// 邀请→拒绝→成队→再邀入队（官服双开包 t=1958.5 / 1963.4 / 1973.8 / 2366.8）。
func TestTeamInviteFlow(t *testing.T) {
	s := newNpcTestServer(t)
	clock := teamClock(t)
	a, fa := teamPlayer(t, s, 61, "羿楚楚", 327, 759)
	b, fb := teamPlayer(t, s, 62, "徐傠囃辭睼", 321, 713)
	// 找不到的人 / 自己：只回提示，不建队。
	for name, key := range map[string]string{"路人甲": "7910", a.Name: "7356"} {
		teamSend(t, s, a, 445, entergen.CustomWideString(name))
		if tips := teamTips(teamTake(fa)); a.team != nil || len(tips) != 1 || tips[0] != key {
			t.Fatalf("邀请 %s 应只回 %s: 提示 %v 队 %v", name, key, tips, a.team)
		}
	}
	// 邀请：A 收冷却表（追加 60016 行＋窗口行同秒）＋7314＋7911，B 收 m29 [16, A, 0]；此时还没有队。
	teamSend(t, s, a, 445, entergen.CustomWideString(b.Name))
	sentA, sentB := teamTake(fa), teamTake(fb)
	cells := teamCooldownCells(sentA)
	if tips := teamTips(sentA); len(cells) != 8 || cells[0] != [3]uint64{0, 0, 60016} || cells[1][1] != 1 ||
		cells[3] != [3]uint64{0, 3, 0xFFFF} || cells[2][2]-cells[1][2] != 1000 || cells[4] != [3]uint64{1, 0, 1} ||
		cells[5][2] != cells[1][2] || strings.Join(tips, ",") != "7314,7911" {
		t.Errorf("邀请人应收冷却表（60016 行＋窗口行同秒）＋7314＋7911: 格 %+v 提示 %v", cells, tips)
	}
	// 过了 1 秒再邀请：上次那行 60016 先删（表有界），窗口行只改起止。
	later := s.teamInviteCooldown(a, filetimeMS(time.Now().Add(2*time.Second)))
	cells = teamCooldownCells(later)
	if len(later) != 8 || later[0][0] != 0x12 || binary.LittleEndian.Uint16(later[0][12:14]) != 0 ||
		cells[0] != [3]uint64{1, 0, 60016} || cells[4][0] != 0 || cells[4][1] != 1 || cells[4][2] != cells[1][2] ||
		len(a.combat.cooldowns) != 2 {
		t.Errorf("过期邀请行应先删、窗口行只改起止: 帧 %d 格 %+v 行表 %+v", len(later), cells, a.combat.cooldowns)
	}
	if req := entryCustomFrames(sentB, 29); len(req) != 1 || req[0].Values[1].Int32 != 16 ||
		req[0].Values[2].Text != a.Name || req[0].Values[3].Int32 != 0 {
		t.Errorf("被邀请人应收 m29 [16, 邀请人, 0]: %+v", req)
	}
	if a.team != nil || b.team != nil {
		t.Fatalf("发出邀请时不该建队: %v %v", a.team, b.team)
	}
	// 拒绝：A 收 7913；那条邀请随之作废，再答应零帧。
	teamSend(t, s, b, 101, entergen.CustomInt(16), entergen.CustomWideString(a.Name), entergen.CustomInt(0))
	if tips := teamTips(teamTake(fa)); len(tips) != 1 || tips[0] != "7913" || len(teamTake(fb)) != 0 {
		t.Fatalf("拒绝后邀请人应收 7913: %v", tips)
	}
	teamSend(t, s, b, 101, entergen.CustomInt(16), entergen.CustomWideString(a.Name), entergen.CustomInt(1), entergen.CustomFloat64(0))
	if len(teamTake(fa)) != 0 || len(teamTake(fb)) != 0 || a.team != nil {
		t.Fatal("没有挂着的邀请，答应应零帧")
	}
	// 邀请过期（一分钟）再答应：零帧。
	teamSend(t, s, a, 445, entergen.CustomWideString(b.Name))
	teamTake(fa)
	teamTake(fb)
	teamAdvance(clock, s, teamInviteTTL+time.Second)
	teamSend(t, s, b, 101, entergen.CustomInt(16), entergen.CustomWideString(a.Name), entergen.CustomInt(1), entergen.CustomFloat64(0))
	if len(teamTake(fa)) != 0 || len(teamTake(fb)) != 0 || a.team != nil {
		t.Fatal("过期的邀请答应了应零帧")
	}
	// 再邀请 → 答应：成队簇，两边同形，建队人 7307、被邀请人 7308。
	teamSend(t, s, a, 445, entergen.CustomWideString(b.Name))
	teamTake(fa)
	teamTake(fb)
	teamSend(t, s, b, 101, entergen.CustomInt(16), entergen.CustomWideString(a.Name), entergen.CustomInt(1), entergen.CustomFloat64(0))
	team := a.team
	if team == nil || b.team != team || team.captain != a || len(team.members) != 2 ||
		a.teamPos != 1 || a.teamWork != 0 || b.teamPos != 1 || b.teamWork != 0 {
		t.Fatalf("应成队，队长 A、两行 c3=1 c4=0: %+v", team)
	}
	// 答应的那位 TeamID 在行之前；m396：建队人那行首参 2、新进来的那行 1。
	teamFormed(t, teamTake(fa), "建队人", "7307", false, []int32{2, 1}, a.Name, b.Name)
	teamFormed(t, teamTake(fb), "被邀请人", "7308", true, []int32{2, 1}, a.Name, b.Name)
	// 队已在：A 再邀还在队里的 B → 7302；把 B 踢出去再邀 → 弹窗带队 ID，答应后走入队簇。
	teamSend(t, s, a, 445, entergen.CustomWideString(b.Name))
	if tips := teamTips(teamTake(fa)); strings.Join(tips, ",") != "7302" {
		t.Fatalf("已是队员再邀应 7302: %v", tips)
	}
	teamTake(fb)
	teamSend(t, s, a, 311, entergen.CustomWideString(b.Name))
	teamTake(fa)
	teamTake(fb)
	// B：整份队伍态（名单里老队员带现值、新人零值）＋7308；A：新行 → 人数 → 7309 → 补写 → m396 [1]。
	sentA, sentB = teamRecruit(t, s, a, b, fa, fb)
	if b.team != team || team.rows() != 2 {
		t.Fatalf("应入回原队: %v", team)
	}
	teamFormed(t, sentB, "入队的人", "7308", true, []int32{1}, a.Name, b.Name)
	if list := entryCustomFrames(sentB, 395)[0].Values; list[3].Float32 != 327 || list[10].Float32 != 0 {
		t.Errorf("入队名单应老队员带现值、新人零值: %+v", list)
	}
	if flow := teamFlow(sentA); flow != "RPTCS" {
		t.Errorf("老队员的入队簇应 新行→人数→7309→补写→m396（RPTCS）: %s", flow)
	}
	if tips := teamTips(sentA); len(tips) != 1 || !teamTipHas(sentA, "7309", b.Name) {
		t.Errorf("老队员应收 7309「XX加入队伍」: %v", tips)
	}
	if st := entryCustomFrames(sentA, 396); len(st) != 1 || st[0].Values[1].Int32 != 1 || st[0].Values[2].Text != b.Name || st[0].Values[4].Float32 != 321 {
		t.Errorf("老队员应一条 m396 [1, 新人, 现值]: %+v", st)
	}
}

// 踢人 / 转让 / 转团队 / 解散（官服双开包 t=2337.5 / 2164.5 / 2277.8 / 2377.8）：队长收 m396 3 →
// 行删 → 人数 → 7311，被踢者收清队簇＋7313；转让两边收 TeamCaptain、旧队长 7333 / 新队长
// 7334（带了队标：队标格在前，团队态文案 7335 / 7336）；309 全体收 TeamType=1＋30205；成员
// 设置：位序只回格、助理先 7331 再回格；解散全体收七条清零（含 TeamType=0）＋7312；非队长
// 动队长权限回 7318、队不动。
func TestTeamKickTransferTypeDestroy(t *testing.T) {
	s := newNpcTestServer(t)
	a, fa := teamPlayer(t, s, 61, "羿楚楚", 327, 759)
	b, fb := teamPlayer(t, s, 62, "徐傠囃辭睼", 321, 713)
	teamRecruit(t, s, a, b, fa, fb)
	team := a.team
	for _, c := range []struct {
		id     int32
		values []entergen.CustomValue
	}{{444, nil}, {311, []entergen.CustomValue{entergen.CustomWideString(a.Name)}}, {313, []entergen.CustomValue{entergen.CustomWideString(b.Name)}}, {309, []entergen.CustomValue{entergen.CustomInt(1)}}} {
		teamSend(t, s, b, c.id, c.values...)
		if tips := teamTips(teamTake(fb)); len(tips) != 1 || tips[0] != "7318" || b.team != team || team.captain != a || team.teamType != 0 {
			t.Fatalf("非队长的 m%d 应只回 7318: %v", c.id, tips)
		}
	}
	// 队长踢自己：不当踢人（那会走移交），零帧、队不动。
	teamSend(t, s, a, 311, entergen.CustomWideString(a.Name))
	if sent := teamTake(fa); len(sent) != 0 || team.captain != a || team.rows() != 2 {
		t.Errorf("队长踢自己应零帧、队不动: 队长 %s 行 %d 帧 %d", team.captain.Name, team.rows(), len(sent))
	}
	// 踢人。
	teamSend(t, s, a, 311, entergen.CustomWideString(b.Name))
	sentA, sentB := teamTake(fa), teamTake(fb)
	rows, dels := companionTeamRows(t, sentA)
	if teamFlow(sentA) != "SDPT" || len(rows) != 0 || len(dels) != 1 || dels[0] != 1 || !teamTipHas(sentA, "7311", b.Name) {
		t.Errorf("踢人的队长应 m396 3→行删→人数→7311（SDPT）: %s 行 %+v 删 %v", teamFlow(sentA), rows, dels)
	}
	if st := entryCustomFrames(sentA, 396); len(st) != 1 || st[0].Values[1].Int32 != 3 || st[0].Values[2].Text != b.Name {
		t.Errorf("应一条 m396 [3, 被踢者]: %+v", st)
	}
	if n, _ := teamPropU32(sentA, 359); n != 1 || b.team != nil || len(team.members) != 1 {
		t.Errorf("踢后应剩队长一人: 人数 %d 队 %v 成员 %d", n, b.team, len(team.members))
	}
	if teamFlow(sentB) != "PULGT" || !teamTipHas(sentB, "7313", "") || !teamUnmounted(sentB) {
		t.Errorf("被踢者应清队簇＋7313: %s", teamFlow(sentB))
	}
	// 重邀入队 → 转让给 B：两边 TeamCaptain，旧队长 7333、新队长 7334。
	teamRecruit(t, s, a, b, fa, fb)
	teamSend(t, s, a, 313, entergen.CustomWideString(b.Name))
	sentA, sentB = teamTake(fa), teamTake(fb)
	if team.captain != b || teamFlow(sentA) != "PT" || teamFlow(sentB) != "PT" ||
		!teamTipHas(sentA, "7333", b.Name) || !teamTipHas(sentB, "7334", "") {
		t.Errorf("转让：队长 %s A=%s B=%s", team.captain.Name, teamFlow(sentA), teamFlow(sentB))
	}
	// 转团队：两边 TeamType=1＋30205；此刻入队的 B 再看一次属性块（带 TeamType）。
	teamSend(t, s, b, 309, entergen.CustomInt(1))
	sentA, sentB = teamTake(fa), teamTake(fb)
	for who, sent := range map[string][][]byte{"A": sentA, "B": sentB} {
		if ty, ok := teamPropU32(sent, 358); teamFlow(sent) != "PT" || !ok || ty != 1 || !teamTipHas(sent, "30205", "") {
			t.Errorf("%s 应 TeamType=1＋30205: %s", who, teamFlow(sent))
		}
	}
	// 队标（m326 窄串）：全体只收队长行（此刻是 B）的 c6。teamGridCells 只认 byte 列的值，c6 是
	// 串列：只看列号。
	teamSend(t, s, b, 326, entergen.CustomString("-1,"+b.Name))
	sentA = teamTake(fa)
	if cells := teamGridCells(sentA); teamFlow(sentA) != "C" || len(cells) != 1 || cells[0][0] != 6 {
		t.Errorf("队标应只写队长行的 c6: %s 格 %+v", teamFlow(sentA), cells)
	}
	teamTake(fb)
	// 成员设置（m308）：位序只回该员行的格；设助理先给全体 m1 7331，再写 c4。
	teamSend(t, s, b, 308, entergen.CustomInt(0), entergen.CustomInt(10), entergen.CustomWideString(a.Name))
	sentA = teamTake(fa)
	if cells := teamGridCells(sentA); teamFlow(sentA) != "C" || len(cells) != 1 || cells[0] != [2]int{3, 10} {
		t.Errorf("位序应只写该员行的 c3=10: %s 格 %+v", teamFlow(sentA), cells)
	}
	teamTake(fb)
	teamSend(t, s, b, 308, entergen.CustomInt(1), entergen.CustomInt(2), entergen.CustomWideString(a.Name))
	sentA, sentB = teamTake(fa), teamTake(fb)
	for who, sent := range map[string][][]byte{"A": sentA, "B": sentB} {
		if cells := teamGridCells(sent); teamFlow(sent) != "TC" || len(cells) != 1 || cells[0] != [2]int{4, 2} ||
			!teamTipHas(sent, "7331", a.Name) {
			t.Errorf("%s 应 m1 7331「你成为助理」→ c4=2: %s 格 %+v", who, teamFlow(sent), cells)
		}
	}
	if a.teamPos != 10 || a.teamWork != 2 || team.sign != "-1,"+b.Name {
		t.Errorf("成员设置 / 队标应记下: pos %d work %d sign %q", a.teamPos, a.teamWork, team.sign)
	}
	// 带着队标再转让回 A：队标先落在新队长那一行，再 TeamCaptain，再 7336 / 7335（团队态）。
	teamSend(t, s, b, 313, entergen.CustomWideString(a.Name))
	sentA, sentB = teamTake(fa), teamTake(fb)
	if team.captain != a || teamFlow(sentA) != "CPT" || teamFlow(sentB) != "CPT" ||
		len(teamGridCells(sentA)) != 1 || teamGridCells(sentA)[0][0] != 6 ||
		!teamTipHas(sentA, "7336", "") || !teamTipHas(sentB, "7335", a.Name) {
		t.Errorf("带队标转让：队长 %s A=%s B=%s", team.captain.Name, teamFlow(sentA), teamFlow(sentB))
	}
	// 解散（队长 A）：两边七条清零（TeamType=0 夹在 PickQuality 与 MemberCount 之间）＋7312。
	teamSend(t, s, a, 444)
	sentA, sentB = teamTake(fa), teamTake(fb)
	for who, sent := range map[string][][]byte{"A": sentA, "B": sentB} {
		var props []uint16
		for _, frame := range sent {
			if len(frame) >= 14 && frame[0] == 0x10 && binary.LittleEndian.Uint16(frame[10:12]) == 1 {
				props = append(props, binary.LittleEndian.Uint16(frame[12:14]))
			}
		}
		if teamFlow(sent) != "PULGT" || !teamTipHas(sent, "7312", "") ||
			!slices.Equal(props, []uint16{352, 353, 354, 355, 358, 359, 360}) || !teamUnmounted(sent) {
			t.Errorf("%s 的解散簇应七条清零→卸表→m395 4→m681→7312: %s 属性 %v", who, teamFlow(sent), props)
		}
	}
	if a.team != nil || b.team != nil || len(s.teams) != 0 {
		t.Errorf("解散后应无队: %v %v 队伍表 %d", a.team, b.team, len(s.teams))
	}
}

// 退队 / 队长下线 / 状态拍：队员退队自己收 29351、其余收行删＋7310；队长下线移交给剩下的
// 队员（TeamCaptain＋7334）；队员坐标变了过一拍全体收 m396 [2]，没变不推；三人队踢中间那行
// 时后面的行前移重推。
func TestTeamLeaveCaptainGoneAndTick(t *testing.T) {
	s := newNpcTestServer(t)
	clock := teamClock(t)
	a, fa := teamPlayer(t, s, 61, "羿楚楚", 327, 759)
	b, fb := teamPlayer(t, s, 62, "徐傠囃辭睼", 321, 713)
	c, fc := teamPlayer(t, s, 63, "路人丙", 330, 720)
	teamRecruit(t, s, a, b, fa, fb)
	teamRecruit(t, s, a, c, fa, fc)
	teamTake(fb)
	team := a.team
	// 状态拍：没变不推；A 挪了，下一拍三个人各收一条 m396 [2, A]。
	teamAdvance(clock, s, teamStep)
	if n := len(entryCustomFrames(teamTake(fa), 396)) + len(entryCustomFrames(teamTake(fb), 396)) + len(entryCustomFrames(teamTake(fc), 396)); n != 0 {
		t.Fatalf("状态没变不应推 m396: %d 条", n)
	}
	a.roleState.Position = [4]float64{400, 3.7, 759, 1.5}
	teamAdvance(clock, s, teamStep)
	for who, frames := range map[string]*[][]byte{"A": fa, "B": fb, "C": fc} {
		if st := entryCustomFrames(teamTake(frames), 396); len(st) != 1 || len(st[0].Values) != 7 || st[0].Values[1].Int32 != 2 ||
			st[0].Values[2].Text != a.Name || st[0].Values[3].Int32 != 1 || st[0].Values[4].Float32 != 400 {
			t.Errorf("%s 应收一条 m396 [2, A, 新坐标]: %+v", who, st)
		}
	}
	// 踢中间的 B（行 1）：A、C 收「m396 3 → 删行 2 → 删行 1 → 人数 → 行 1 重推（丙）→ 7311」。
	teamSend(t, s, a, 311, entergen.CustomWideString(b.Name))
	for who, frames := range map[string]*[][]byte{"A": fa, "C": fc} {
		sent := teamTake(frames)
		rows, dels := companionTeamRows(t, sent)
		if teamFlow(sent) != "SDPRT" || len(dels) != 2 || dels[0] != 2 || dels[1] != 1 ||
			len(rows) != 1 || rows[0] != (companionRow{row: 1, name: c.Name}) || !teamTipHas(sent, "7311", b.Name) {
			t.Errorf("%s：踢中间行应删到该行再重推后行: %s 行 %+v 删 %v", who, teamFlow(sent), rows, dels)
		}
		if n, _ := teamPropU32(sent, 359); n != 2 {
			t.Errorf("%s：踢后人数 = %d, want 2", who, n)
		}
	}
	teamTake(fb)
	// C 退队：C 收 29351；A 收 m396 3 → 行删 → 人数 → 7310。
	teamSend(t, s, c, 312)
	if sent := teamTake(fc); teamFlow(sent) != "PULGT" || !teamTipHas(sent, "29351", "") || c.team != nil {
		t.Errorf("退队的人应清队簇＋29351: %s", teamFlow(sent))
	}
	if sent := teamTake(fa); teamFlow(sent) != "SDPT" || !teamTipHas(sent, "7310", c.Name) || len(team.members) != 1 {
		t.Errorf("队长应按 m396 3→行删→人数→7310（SDPT）: %s", teamFlow(sent))
	}
	// 只剩队长：退队＝队没了。
	teamRecruit(t, s, a, b, fa, fb)
	s.teamDropOnDisconnect(a)
	if sent := teamTake(fb); team.captain != b || a.team != nil || len(team.members) != 1 ||
		teamFlow(sent) != "PTSDPRT" || !teamTipHas(sent, "7334", "") || !teamTipHas(sent, "7310", a.Name) {
		t.Errorf("队长下线应移交给 B: 队长 %v 成员 %d 帧 %s", team.captain, len(team.members), teamFlow(sent))
	}
	teamSend(t, s, b, 312)
	if sent := teamTake(fb); b.team != nil || len(s.teams) != 0 || teamFlow(sent) != "PULGT" || !teamTipHas(sent, "29351", "") {
		t.Errorf("最后一人退队应队没了＋29351: 队 %v 队伍表 %d 帧 %s", b.team, len(s.teams), teamFlow(sent))
	}
}
