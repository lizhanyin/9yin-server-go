package fssoloworld

// escort_test.go 运镖状态机（escort.go；官服 新号记录4 §二）：接镖菜单行 → m401 起步簇与镖车
// → m402 四个控制值的应答 → 点车不发 m25 → 位置上报到终点交付发奖 → 换场景 / 超时 / 散队收尾
// 不发奖 → 战斗中点走回 19973 → 劫匪 BOSS 与击杀提示。5 秒拍与劫匪计时在用例里手动驱动（间隔
// 调成一小时），不靠真时间等。模板合成换成数据根里现成的一只怪（镖车 / 劫匪的模板只在真数据根
// 里有）。

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/escortdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// escortTestCatalog 运镖五张表的小样例（212 号镖路＝官服那一趟）。
func escortTestCatalog() *escortdata.Catalog {
	return escortdata.Parse(
		[]byte("[212]\nAcceptNpc=EscortAcceptNpc002\nCarType=0,1,2\nGoodsNum=10\nNPCID=EscortNpc0212\n"+
			"StartposX=430\nStartposY=0.8\nStartposZ=631\nEndposX=791\nEndposZ=214\nStartscene=14\nEndscene=14\n"+
			"TimeLimit=1800\nRewardCoin=9000\nFluctuateCoin=8000\nRewardItem=pingzheng_escort_001\n"+
			"desc=desc_escortpath_0212\nType=0\n"),
		[]byte("[EscortAcceptNpc002]\nFixedEscortPath=212,213\nCDTime=10\n"),
		[]byte("[1]\nLevel=11\nHP=300\nMountRes=npc\\biaochept02\nBindpointName=biaoche_pt02_Point02\n"),
		[]byte("[config]\nboss_control_pre=100\nboss_limit_time=60\n\n[force_boss_id]\n"+
			"9=guild_biaoche_boss_009,buf_guild_biaoche_shp_022\n"),
		[]byte("[10]\nescort_count=escort_count1\n"))
}

// withEscort 成都里的一个在线玩家（单人队的队长，场景号 14＝镖路的起步场景；场景里摆着一只
// 他看得见的接镖 NPC），运镖表换成小样例。
func withEscort(t *testing.T) *companionFixture {
	t.Helper()
	f := withCompanion(t)
	f.pl.npcVisible = map[uint32]bool{}
	f.pl.sceneID = 14
	f.s.escortCat, f.s.escortCatTried = escortTestCatalog(), true
	accept := npcfeed.Spawn{ObjectID: 0x0E00E502, OwnerID: 0x2900, ConfigID: "EscortAcceptNpc002"}
	cat := f.s.sceneNPCCatalog(companionScene)
	cat.spawns = append(cat.spawns, accept)
	f.pl.npcVisible[accept.ObjectID] = true
	prevSpawn := escortSpawnFromTemplate
	templates, combat, err := npcfeed.LoadStore(npcfeed.ResolveRoot())
	if err != nil {
		t.Fatalf("装载 NPC 模板: %v", err)
	}
	escortSpawnFromTemplate = func(configID string, overrides map[string]string, maxHP int32, x, y, z float64) (npcfeed.Spawn, error) {
		return npcfeed.SpawnFromTemplate(templates, combat, taskSpawnThugID, overrides, nil, maxHP, float32(x), float32(y), float32(z), 0)
	}
	prevTick, prevRob, prevGap := escortTickInterval, escortRobberDelay, sceneSwitchGap
	escortTickInterval, escortRobberDelay, sceneSwitchGap = time.Hour, time.Hour, 5*time.Millisecond
	t.Cleanup(func() {
		escortSpawnFromTemplate = prevSpawn
		escortTickInterval, escortRobberDelay, sceneSwitchGap = prevTick, prevRob, prevGap
		cat.spawns = cat.spawns[:len(cat.spawns)-1]
		drainSceneSwitch(f.pl)
	})
	f.s.teamNew(f.pl)
	return f
}

// TestEscortStartNeedsNpcSeen m401 只在本人看得见接镖 NPC 时受理：站在终点隔空起镖、
// 一步就交付的路堵在这里。
func TestEscortStartNeedsNpcSeen(t *testing.T) {
	f := withEscort(t)
	delete(f.pl.npcVisible, 0x0E00E502)
	teamSend(t, f.s, f.pl, clientCustomStartEscort, entergen.CustomString("EscortAcceptNpc002"),
		entergen.CustomInt(212), entergen.CustomInt(1), entergen.CustomInt(0))
	if got := f.take(); f.pl.team.escort != nil || len(got) != 0 {
		t.Fatalf("看不见接镖 NPC 不该起镖：%s", strings.Join(sigsOf(got), " | "))
	}
	f.pl.npcVisible[0x0E00E502] = true // 回到它跟前（看得见）就能接
	run := escortStarted(t, f)
	if run.cart.ObjectID == 0 {
		t.Fatal("看得见接镖 NPC 该起镖")
	}
}

// escortStarted 接镖（m401）之后的这一趟。
func escortStarted(t *testing.T, f *companionFixture) *escortRun {
	t.Helper()
	teamSend(t, f.s, f.pl, clientCustomStartEscort, entergen.CustomString("EscortAcceptNpc002"),
		entergen.CustomInt(212), entergen.CustomInt(1), entergen.CustomInt(0))
	run := f.pl.team.escort
	if run == nil || run.cart.ObjectID == 0 {
		t.Fatalf("m401 之后该有一趟运镖与镖车：%+v", run)
	}
	return run
}

// ---- 断言面（运镖 / 遁入永夜用例共用）----

// actSig 一帧的短记号：自定义消息＝m 号(值…)（对象值＝obj/own 十六进制）；单属性 0x10＝p 位号=值；
// 0x2D＝a obj/own{位号=值…}；记录族＝r op/表/行；其余按 op 十六进制。
func actSig(frame []byte) string {
	if len(frame) == 0 {
		return ""
	}
	switch frame[0] {
	case 0x1E:
		msg, err := entergen.ParseCustomMessage(frame)
		if err != nil || len(msg.Values) == 0 || msg.Values[0].Type != 2 {
			return "m?"
		}
		parts := make([]string, 0, len(msg.Values))
		for _, v := range msg.Values[1:] {
			parts = append(parts, inboundText(v))
		}
		return fmt.Sprintf("m%d(%s)", msg.Values[0].Int32, strings.Join(parts, ","))
	case 0x10:
		if len(frame) < 14 || binary.LittleEndian.Uint16(frame[10:12]) != 1 {
			return "10"
		}
		text, _, ok := propTail(frame[12:])
		if !ok {
			return "10"
		}
		return "p" + text
	case 0x2D:
		if len(frame) < 15 {
			return "2D"
		}
		return fmt.Sprintf("a%X/%X{%s}", binary.LittleEndian.Uint32(frame[3:7]),
			binary.LittleEndian.Uint32(frame[7:11]), strings.Join(propsList(frame[13:]), " "))
	case 0x11, 0x12:
		return fmt.Sprintf("r%02X/%d/%d", frame[0], binary.LittleEndian.Uint16(frame[10:12]), binary.LittleEndian.Uint16(frame[12:14]))
	case 0x13:
		return fmt.Sprintf("r13/%d/%d", binary.LittleEndian.Uint16(frame[10:12]), binary.LittleEndian.Uint16(frame[14:16]))
	}
	return fmt.Sprintf("%02X", frame[0])
}

func sigsOf(sent [][]byte) []string {
	out := make([]string, len(sent))
	for i, frame := range sent {
		out[i] = actSig(frame)
	}
	return out
}

func inboundText(v entergen.CustomInboundValue) string {
	switch v.Type {
	case 8:
		return fmt.Sprintf("%X/%X", binary.LittleEndian.Uint32(v.Raw[:]), binary.LittleEndian.Uint32(v.Raw[4:]))
	case 6, 7:
		return v.Text
	case 3:
		return fmt.Sprintf("%d", v.Int64)
	}
	n, _ := v.ExactInt32()
	return fmt.Sprintf("%d", n)
}

// propTail 开头的一条「位号 + 值」：位号=值、余下的字节（值宽按官方属性表的线型）。
func propTail(b []byte) (string, []byte, bool) {
	if len(b) < 2 {
		return "", nil, false
	}
	idx := binary.LittleEndian.Uint16(b[:2])
	entry, ok := clientdata.PropertyByIndex(int(idx))
	if !ok {
		return "", nil, false
	}
	kind := clientdata.WireType(entry.Type)
	b = b[2:]
	skip := 0 // 值占的字节（串含 u32 线长）
	switch kind {
	case clientdata.WireByte:
		skip = 1
	case clientdata.WireWord:
		skip = 2
	case clientdata.WireInt32, clientdata.WireFloat32:
		skip = 4
	case clientdata.WireInt64, clientdata.WireObject:
		skip = 8
	case clientdata.WireString, clientdata.WireWideString:
		if len(b) < 4 {
			return "", nil, false
		}
		skip = 4 + int(binary.LittleEndian.Uint32(b[:4]))
	}
	if skip == 0 || len(b) < skip {
		return "", nil, false
	}
	var text string
	switch kind {
	case clientdata.WireByte:
		text = fmt.Sprintf("%d", b[0])
	case clientdata.WireWord:
		text = fmt.Sprintf("%d", binary.LittleEndian.Uint16(b[:2]))
	case clientdata.WireInt32:
		text = fmt.Sprintf("%d", int32(binary.LittleEndian.Uint32(b[:4])))
	case clientdata.WireInt64:
		text = fmt.Sprintf("%d", int64(binary.LittleEndian.Uint64(b[:8])))
	case clientdata.WireFloat32:
		text = fmt.Sprintf("%v", math.Float32frombits(binary.LittleEndian.Uint32(b[:4])))
	case clientdata.WireObject:
		text = fmt.Sprintf("%X/%X", binary.LittleEndian.Uint32(b[:4]), binary.LittleEndian.Uint32(b[4:8]))
	case clientdata.WireString:
		text = strings.TrimRight(string(b[4:skip]), "\x00")
	case clientdata.WireWideString:
		units := make([]uint16, 0, skip/2)
		for i := 4; i < skip; i += 2 {
			units = append(units, binary.LittleEndian.Uint16(b[i:i+2]))
		}
		text = strings.TrimRight(string(utf16.Decode(units)), "\x00")
	}
	return fmt.Sprintf("%d=%s", idx, text), b[skip:], true
}

func propsList(b []byte) []string {
	var out []string
	for len(b) > 0 {
		text, rest, ok := propTail(b)
		if !ok {
			break
		}
		out = append(out, text)
		b = rest
	}
	return out
}

// actOrder want 的各记号按这个相对次序出现在 sent 里（中间可以夹别的帧）；记号里的 @ 是一段
// 通配（对象号、时刻这类用例里事先不知道的值）。
func actOrder(t *testing.T, sent [][]byte, want ...string) {
	t.Helper()
	sigs := sigsOf(sent)
	next := 0
	for _, w := range want {
		found := -1
		for j := next; j < len(sigs); j++ {
			if sigs[j] == w || (strings.Contains(w, "@") && actMatch(sigs[j], w)) {
				found = j
				break
			}
		}
		if found < 0 {
			t.Fatalf("帧序里对不上 %q（已对到第 %d 条）：%s", w, next, strings.Join(sigs, " | "))
		}
		next = found + 1
	}
}

// actMatch sig 是不是 pattern（按 @ 切开，第一段是前缀，其余段依次包含）。
func actMatch(sig, pattern string) bool {
	parts := strings.Split(pattern, "@")
	if !strings.HasPrefix(sig, parts[0]) {
		return false
	}
	rest := sig[len(parts[0]):]
	for _, part := range parts[1:] {
		k := strings.Index(rest, part)
		if k < 0 {
			return false
		}
		rest = rest[k+len(part):]
	}
	return true
}

// actCount 某记号（可带 @ 通配）出现的帧数。
func actCount(sent [][]byte, pattern string) int {
	n := 0
	for _, sig := range sigsOf(sent) {
		if sig == pattern || (strings.Contains(pattern, "@") && actMatch(sig, pattern)) {
			n++
		}
	}
	return n
}

// recordRowCells 0x11 行帧的各格（按官方表列型：int32 / f32 / 串）。
func recordRowCells(t *testing.T, frame []byte) []string {
	t.Helper()
	schema, ok := clientdata.RecordSchemaByIndex(int(binary.LittleEndian.Uint16(frame[10:12])))
	if !ok || len(frame) < 16 {
		t.Fatalf("不是行帧: % x", frame[:16])
	}
	b, out := frame[16:], []string{}
	for _, col := range schema.ColumnTypes {
		var text string
		switch col {
		case 1:
			text, b = fmt.Sprintf("%d", b[0]), b[1:]
		case 2:
			text, b = fmt.Sprintf("%d", binary.LittleEndian.Uint16(b[:2])), b[2:]
		case 3:
			text, b = fmt.Sprintf("%d", int32(binary.LittleEndian.Uint32(b[:4]))), b[4:]
		case 4:
			text, b = fmt.Sprintf("%d", int64(binary.LittleEndian.Uint64(b[:8]))), b[8:]
		case 5:
			text, b = fmt.Sprintf("%v", math.Float32frombits(binary.LittleEndian.Uint32(b[:4]))), b[4:]
		case 7, 8:
			text, b = recordString(col, b[:])
		default:
			t.Fatalf("用例没写的列型 %d", col)
		}
		out = append(out, text)
	}
	return out
}

// recordString 记录行里一格串（窄串 col 7 / 宽串 col 8；u32 线长含结尾 NUL）：文本与余下的字节。
func recordString(col byte, b []byte) (string, []byte) {
	n := int(binary.LittleEndian.Uint32(b[:4]))
	raw := b[4 : 4+n]
	if col == 8 {
		units := make([]uint16, 0, n/2)
		for i := 0; i+1 < n; i += 2 {
			units = append(units, binary.LittleEndian.Uint16(raw[i:i+2]))
		}
		return strings.TrimRight(string(utf16.Decode(units)), "\x00"), b[4+n:]
	}
	return strings.TrimRight(string(raw), "\x00"), b[4+n:]
}

// gridCells 0x13 逐格帧的「列:值」串。
func gridCells(t *testing.T, frame []byte) string {
	t.Helper()
	schema, _ := clientdata.RecordSchemaByIndex(int(binary.LittleEndian.Uint16(frame[10:12])))
	b, out := frame[16:], []string{}
	for len(b) > 0 {
		col := int(b[0])
		b = b[1:]
		var text string
		switch schema.ColumnTypes[col] {
		case 3:
			text, b = fmt.Sprintf("%d", int32(binary.LittleEndian.Uint32(b[:4]))), b[4:]
		case 5:
			text, b = fmt.Sprintf("%v", math.Float32frombits(binary.LittleEndian.Uint32(b[:4]))), b[4:]
		case 7, 8:
			text, b = recordString(schema.ColumnTypes[col], b)
		default:
			t.Fatalf("用例没写的列型")
		}
		out = append(out, fmt.Sprintf("%d:%s", col, text))
	}
	return strings.Join(out, " ")
}

// ---- 用例 ----

// TestEscortMenuAcceptRow 接镖 NPC 的根菜单多一行「接镖」（功能号 500）；在队回 m325、菜单换成
// 只剩退出（官服 13038）；不在队提示 80203 并关窗（官服 13031）。
func TestEscortMenuAcceptRow(t *testing.T) {
	f := withEscort(t)
	s, pl := f.s, f.pl
	services := s.npcRootServices(pl, npcfeed.Spawn{ObjectID: 5, OwnerID: 6, ConfigID: "EscortAcceptNpc002"})
	if len(services) != 1 || services[0].mark != npcMarkEscort || services[0].funcID != escortTalkAccept ||
		services[0].textID != "ui_escort_accept" {
		t.Fatalf("接镖 NPC 的根菜单该只有「接镖」一行：%+v", services)
	}
	if other := s.npcRootServices(pl, npcfeed.Spawn{ConfigID: "WorldNpc00001"}); len(other) != 0 {
		t.Fatalf("别的 NPC 不该出接镖行：%+v", other)
	}
	npcMenuState[pl.Conn1] = &npcActiveMenu{objectID: 5, ownerID: 6, services: services}
	if !s.handleNPCMenuSelect(pl, npcObjectRequest{ObjectID: 5, OwnerID: 6, FuncID: escortTalkAccept}) {
		t.Fatal("接镖行该被受理")
	}
	sent := f.take()
	actOrder(t, sent, "m325(EscortAcceptNpc002,)", "m4()", "m5(task_EscortAcceptNpc002)",
		"m6(600000000,ui_exit)", "m7(5/6)")
	if actCount(sent, "m6(500,ui_escort_accept)") != 0 {
		t.Fatalf("重发的菜单不该再有接镖行：%s", strings.Join(sigsOf(sent), " | "))
	}
	// 不在队：只提示，对话照常关。
	s.teamDestroy(pl.team, "")
	npcMenuState[pl.Conn1] = &npcActiveMenu{objectID: 5, ownerID: 6, services: services}
	s.handleNPCMenuSelect(pl, npcObjectRequest{ObjectID: 5, OwnerID: 6, FuncID: escortTalkAccept})
	sent = f.take()
	actOrder(t, sent, "m1(25,80203)", "m8()", "m8()")
	if _, open := npcMenuState[pl.Conn1]; open || actCount(sent, "m325(@)") != 0 {
		t.Fatalf("不在队不该回 m325，且该关窗：open=%t %s", open, strings.Join(sigsOf(sent), " | "))
	}
}

// TestEscortStartCluster m401 [接镖 NPC, 212, 车型 1, 0]：起步簇的帧序与值（官服 13068.148；
// 押金三帧与 buff 跳过）、镖车的镖路 / 货物 / 队伍字段；首拍加两条追踪记录、再拍逐格全推。
func TestEscortStartCluster(t *testing.T) {
	f := withEscort(t)
	run := escortStarted(t, f)
	sent := f.take()
	actOrder(t, sent,
		"m328()", "m1(25,80234,desc_escortpath_0212,10,30)", "m1(25,80208)", "r11/101/1", "m1(2,85112)",
		"m169(0,buff_yunbiao_escortbuff,@)", "p369=5", "m368(5,5,1)", "m385(1,9,ui_escort_timelimit,@)",
		"m385(2,9,escort_count1,10)", "p442=5", "p443=5", "m8()", "28")
	// InteractTraceRec 行 1 的四格。
	for _, frame := range sent {
		if actSig(frame) == "r11/101/1" {
			if got := strings.Join(recordRowCells(t, frame), ","); got != "5,0,6,80237;,5000000" {
				t.Fatalf("InteractTraceRec 行 1：%s", got)
			}
		}
	}
	// 限时表单的值＝截止时刻的 FILETIME 毫秒。
	timers := entryCustomFrames(sent, 385)
	if len(timers) != 2 || timers[0].Values[3].Text != "ui_escort_timelimit" ||
		timers[0].Values[4].Int64 != filetimeMS(run.deadline) {
		t.Fatalf("m385 倒计时值不对：%+v", timers[0].Values)
	}
	// 镖车：镖路 212、货 10、队伍号、接镖人、车型的等级 / 资源 / 挂点叠在模板上，血量取车型的。
	cart := run.cart.Template
	for name, want := range map[string]string{"EscortID": "212", "GoodsNum": "10", "TeamID": fmt.Sprintf("%d", run.team.id),
		"EscortName": "测试侠", "Level": "11", "Resource": `npc\biaochept02`, "BindPointName": "biaoche_pt02_Point02"} {
		if cart[name] != want {
			t.Fatalf("镖车的 %s＝%q，要 %q", name, cart[name], want)
		}
	}
	if run.cart.MaxHP != 300 {
		t.Fatalf("镖车血量该取车型的 300：%d", run.cart.MaxHP)
	}
	if !f.pl.npcVisible[run.cart.ObjectID] {
		t.Fatal("队长该看得见镖车")
	}
	// 首拍：加两条追踪记录（官服起步后 5 秒）。
	f.s.escortTick(run)
	sent = f.take()
	actOrder(t, sent, "r11/99/0", "r11/100/0")
	if got := strings.Join(recordRowCells(t, sent[0]), ","); got != fmt.Sprintf("%d,430,631,0,14,100,212,0", run.team.id) {
		t.Fatalf("escort_record 行 0：%s", got)
	}
	if got := strings.Join(recordRowCells(t, sent[1]), "|"); got != "5|city05|EscortNpc0212|430|631|"+escortTraceIcon {
		t.Fatalf("tvt_add_trace 行 0：%s", got)
	}
	// 再拍：车走到 (500, 700)，两表逐格全推。
	run.x, run.z = 500, 700
	f.s.escortTick(run)
	sent = f.take()
	actOrder(t, sent, "r13/99/0", "r13/100/0")
	if got := gridCells(t, sent[0]); got != fmt.Sprintf("0:%d 1:500 2:700 3:0 4:14 5:100 6:212 7:0", run.team.id) {
		t.Fatalf("escort_record 逐格：%s", got)
	}
	if got := gridCells(t, sent[1]); got != "3:500 4:700" {
		t.Fatalf("tvt_add_trace 逐格：%s", got)
	}
}

// TestEscortMoveControls m402 [镖车, 值] 四个值的应答（官服 13068–13083）：5 初始化回 m333 并给车
// 挂 buff 槽；2.0 起步改追踪文案、走的音效、车 AIEffect 清空；0.0 停车音效；1.0 链接（0x24、玩家
// 两条属性、车 walk 与 LinkObj）；点车只回 m333 [车,4]，全程没有 m25。
func TestEscortMoveControls(t *testing.T) {
	f := withEscort(t)
	run := escortStarted(t, f)
	car, own := run.cart.ObjectID, run.cart.OwnerID
	id := f.pl.wireIdent()
	carText, slot := fmt.Sprintf("%X/%X", car, own), fmt.Sprintf("%X,%X", car, own)
	plText := fmt.Sprintf("%X/%X", id.objectID, id.ownerID)

	teamSend(t, f.s, f.pl, clientCustomEscortMove, entergen.CustomObject(car, own), entergen.CustomInt(5))
	actOrder(t, f.take(), "m333("+carText+",1)", "a"+carText+"{631=741,"+slot+",1,0,0}")

	teamSend(t, f.s, f.pl, clientCustomEscortMove, entergen.CustomObject(car, own), entergen.CustomFloat64(2))
	actOrder(t, f.take(), "r13/101/1", "m332(7121_2.wav)", "a"+carText+"{84=}")
	if !run.moving || run.linked {
		t.Fatalf("2.0 该是起步不链接：moving=%t linked=%t", run.moving, run.linked)
	}

	teamSend(t, f.s, f.pl, clientCustomEscortMove, entergen.CustomObject(car, own), entergen.CustomFloat64(0))
	actOrder(t, f.take(), "m332(7121_3.wav)")

	teamSend(t, f.s, f.pl, clientCustomEscortMove, entergen.CustomObject(car, own), entergen.CustomFloat64(1))
	actOrder(t, f.take(), "24", "p703=3", "p704="+carText, "m332(7121_2.wav)", "p183=walk", "a"+carText+"{704="+plText+"}")
	if !run.linked || !run.moving || run.robberAt.IsZero() {
		t.Fatalf("1.0 该链接并起劫匪计时：linked=%t moving=%t robberAt=%v", run.linked, run.moving, run.robberAt)
	}

	// 点车：m431 → m333 [车, 4]（车在走），没有 m25。
	f.s.handleNPCSelectTarget(f.pl, makeSelectTargetCustom(car, own))
	sent := f.take()
	actOrder(t, sent, "m333("+carText+",4)")
	if n := actCount(sent, "m25(@"); n != 0 {
		t.Fatalf("点镖车不该发 m25 skill_pause：%s", strings.Join(sigsOf(sent), " | "))
	}
	// 点别的对象照旧走选靶锁。
	f.s.handleNPCSelectTarget(f.pl, makeSelectTargetCustom(car+7, own))
	if n := actCount(f.take(), "m25(30000,skill_pause)"); n != 1 {
		t.Fatal("点别的对象照旧该发 m25")
	}
}

// TestEscortDeliverRewards 队长的位置上报进了终点半径：交付簇（官服 13475.544）与奖励——碎银
// 9000＋8000×50%＝13000；这一趟结束、镖车注销。
func TestEscortDeliverRewards(t *testing.T) {
	f := withEscort(t)
	run := escortStarted(t, f)
	carText := fmt.Sprintf("%X/%X", run.cart.ObjectID, run.cart.OwnerID)
	money := f.pl.roleState.Money
	f.take()
	f.s.absorbPlayerPosition(f.pl, [4]float64{791 + 3, 0.8, 214, 0})
	sent := f.take()
	actOrder(t, sent,
		"25", "m24("+carText+",40,biaoshi_daoda)", "p703=0", "p704=0/0", "a"+carText+"{704=0/0}", "p183=stand",
		"m386(1,9,ui_escort_timelimit)", "m386(1,9,ui_escort_repaietimelimit)", "m386(2,9,escort_count0)",
		"m386(2,9,escort_count5)", "m331()", "m24(@,40,yunbiao_complete)", "m1(25,80277,13000)",
		"p442=0", "p443=0", "p369=-1", "m368(5,5,0)", "p370=1073741824", "m1(25,80220,10)", "m332(7121_5.wav)", "0E")
	if got := f.pl.roleState.Money - money; got != 13000 {
		t.Fatalf("碎银该加 13000，实得 %d", got)
	}
	if f.pl.team.escort != nil {
		t.Fatal("交付后这一趟该结束")
	}
	if _, live := f.s.dynamic.spawnOf(run.scene, run.cart.ObjectID); live {
		t.Fatal("镖车该注销")
	}
}

// TestEscortAbortNoReward 战斗中点走回 19973、不链接；到时限、队长换场景（收尾在 m254 / m251 之后、
// 0x0C 之前）、整队解散都是同一个收尾——不发奖、不发 m331。
func TestEscortAbortNoReward(t *testing.T) {
	f := withEscort(t)
	run := escortStarted(t, f)
	money := f.pl.roleState.Money
	f.take()
	// 战斗中点走。
	f.pl.combat.mu.Lock()
	f.pl.combat.live.ready, f.pl.combat.live.logic = true, logicFighting
	f.pl.combat.mu.Unlock()
	teamSend(t, f.s, f.pl, clientCustomEscortMove, entergen.CustomObject(run.cart.ObjectID, run.cart.OwnerID), entergen.CustomFloat64(1))
	actOrder(t, f.take(), "m1(1,19973)")
	if run.linked {
		t.Fatal("战斗中不该链接")
	}
	f.pl.combat.mu.Lock()
	f.pl.combat.live.logic = 0
	f.pl.combat.mu.Unlock()

	// 到时限：拍里加行之后收尾（首拍先加两条追踪记录）。
	run.deadline = time.Now().Add(-time.Second)
	f.s.escortTick(run)
	sent := f.take()
	actOrder(t, sent, "r11/99/0", "r11/100/0", "m368(5,5,0)", "0E")
	assertNoReward(t, sent, f.pl.roleState.Money-money)

	// 再接一趟，队长换场景。
	run = escortStarted(t, f)
	dest := sceneDestination{Config: `ini\scene\city02_SuZhou`, Resource: "city02", Position: [4]float64{327, 3.7, 759, 0}}
	if err := f.s.transferPlayer(f.pl, dest, "test"); err != nil {
		t.Fatal(err)
	}
	sent = f.take()
	actOrder(t, sent, "m254()", "m251()", "m368(5,5,0)", "0C")
	assertNoReward(t, sent, f.pl.roleState.Money-money)
	if f.pl.team.escort != nil {
		t.Fatal("换场景后这一趟该结束")
	}
	// 整队没了也收。
	f.pl.sceneID = 14
	if _, live := f.s.dynamic.spawnOf(companionScene, run.cart.ObjectID); live {
		t.Fatal("换场景后镖车该注销")
	}
	f.s.teamDestroy(f.pl.team, "")
	f.s.teamNew(f.pl)
	run = escortStarted(t, f)
	f.s.teamDestroy(f.pl.team, "")
	sent = f.take()
	actOrder(t, sent, "m368(5,5,0)", "0E")
	assertNoReward(t, sent, f.pl.roleState.Money-money)
	if run.team.escort != nil {
		t.Fatal("解散队伍后这一趟该结束")
	}
	// 队长离队、队里还有队员：这一趟同样作废（不是留给新队长），镖车注销。
	mate := f.s.players.AddPlayer(60, 0, "")
	mate.State, mate.Name = PlOnline, "队员"
	f.s.teamNew(f.pl)
	f.s.teamAccept(f.pl, mate)
	run = escortStarted(t, f)
	f.take()
	f.s.teamQuit(f.pl.team, f.pl, "")
	sent = f.take()
	actOrder(t, sent, "m368(5,5,0)", "0E")
	assertNoReward(t, sent, f.pl.roleState.Money-money)
	if mate.team == nil || mate.team.captain != mate || mate.team.escort != nil {
		t.Fatalf("队长走了这一趟该结束、队留给队员：%+v", mate.team)
	}
	if _, live := f.s.dynamic.spawnOf(run.scene, run.cart.ObjectID); live {
		t.Fatal("队长走了镖车该注销")
	}
}

// TestEscortDeliverWaitsForBag 交付的道具放不下背包：这一趟先不收（车还在），腾出格子再走一步
// 才交付——道具不会因为包满就丢了。
func TestEscortDeliverWaitsForBag(t *testing.T) {
	f := withEscort(t)
	run := escortStarted(t, f)
	entry, ok := f.s.itemCatalogOf().Lookup("tool_kg_01")
	if !ok {
		t.Skip("测试物品目录里没有 tool_kg_01")
	}
	run.path.RewardItem = "tool_kg_01" // 小样例里的收货凭证在测试物品目录里没有
	st := &f.pl.roleState
	kept := len(st.BagItems)
	fillBagView(st, entry.ViewID)
	f.take()
	f.s.absorbPlayerPosition(f.pl, [4]float64{791 + 3, 0.8, 214, 0})
	if got := f.take(); f.pl.team.escort == nil || actCount(got, "m331()") != 0 {
		t.Fatalf("背包满不该交付：%s", strings.Join(sigsOf(got), " | "))
	}
	if _, live := f.s.dynamic.spawnOf(run.scene, run.cart.ObjectID); !live {
		t.Fatal("没交付镖车该还在")
	}
	st.BagItems = st.BagItems[:kept] // 腾出格子
	f.s.absorbPlayerPosition(f.pl, [4]float64{791 + 2, 0.8, 214, 0})
	actOrder(t, f.take(), "m331()", "m1(1,9645,tool_kg_01,40)", "m1(25,80277,13000)")
	if f.pl.team.escort != nil {
		t.Fatal("腾出格子后该交付")
	}
}

func assertNoReward(t *testing.T, sent [][]byte, gained int64) {
	t.Helper()
	if actCount(sent, "m331()") != 0 || actCount(sent, "m1(25,80277,@)") != 0 || gained != 0 {
		t.Fatalf("中止不该发奖（碎银变化 %d）：%s", gained, strings.Join(sigsOf(sent), " | "))
	}
}

// TestEscortRobber 首次链接后到点：劫匪提示 19904、解链簇（镖车带 BufferInfo2 与站住）、BOSS 建档
// 并去打队长（官服 13088.143）；BOSS 倒了全队提示 19943（13106.6）。
func TestEscortRobber(t *testing.T) {
	f := withEscort(t)
	run := escortStarted(t, f)
	carText, slot := fmt.Sprintf("%X/%X", run.cart.ObjectID, run.cart.OwnerID), fmt.Sprintf("%X,%X", run.cart.ObjectID, run.cart.OwnerID)
	teamSend(t, f.s, f.pl, clientCustomEscortMove, entergen.CustomObject(run.cart.ObjectID, run.cart.OwnerID), entergen.CustomFloat64(1))
	f.take()
	run.robberAt = time.Now().Add(-time.Second) // 到点（间隔在夹具里调成了一小时）
	f.s.escortRobber(run)
	actOrder(t, f.take(), "m1(2,19904)", "25", "p703=0", "p704=0/0", "m332(7121_3.wav)",
		"a"+carText+"{704=0/0 632=5D18,"+slot+",1,@}", "p183=stand", "28")
	if run.robber == 0 || run.linked || run.moving {
		t.Fatalf("劫匪该在场、车该停下：robber=%X linked=%t moving=%t", run.robber, run.linked, run.moving)
	}
	// 只出一次：再到点空转。
	f.s.escortRobber(run)
	if got := f.take(); len(got) != 0 {
		t.Fatalf("劫匪只出一次：%s", strings.Join(sigsOf(got), " | "))
	}
	boss := f.s.existingFighter(run.scene, run.robber)
	if boss == nil {
		t.Fatal("劫匪该有战斗体")
	}
	f.s.escortOnNpcDeath(boss, f.pl)
	actOrder(t, f.take(), "m1(25,19943)")
	if run.robber != 0 {
		t.Fatal("劫匪倒了该从这一趟里摘掉")
	}
}

// TestSpawnSceneObjectIsScenePublic 场景公共的运行时对象：同场景已进场的人都收到建档帧并记进
// 视口簿记，别的场景的人收不到；注销必发移除帧；生成者没进场不建档。
func TestSpawnSceneObjectIsScenePublic(t *testing.T) {
	f := withEscort(t)
	s := f.s
	other, spectator := s.players.AddPlayer(52, 0, ""), s.players.AddPlayer(53, 0, "")
	var otherFrames, farFrames [][]byte
	for pl, scene := range map[*Player]*[][]byte{other: &otherFrames, spectator: &farFrames} {
		pl.State = PlOnline
		pl.outSink = scene
		pl.npcMu.Lock()
		pl.npcScene = map[*Player]string{other: companionScene, spectator: "born03_yanyuzhuang"}[pl]
		pl.npcVisible = map[uint32]bool{}
		pl.npcMu.Unlock()
		t.Cleanup(func() { pl.outSink = nil })
	}
	spawn, err := escortSpawnFromTemplate("x", nil, 0, 430, 0.8, 631)
	if err != nil {
		t.Fatal(err)
	}
	spawn, err = s.spawnSceneObject(f.pl, spawn)
	if err != nil {
		t.Fatal(err)
	}
	for _, pl := range []*Player{f.pl, other} {
		pl.npcMu.Lock()
		seen := pl.npcVisible[spawn.ObjectID]
		pl.npcMu.Unlock()
		if !seen {
			t.Fatalf("client %d 该看得见", pl.Conn1)
		}
	}
	if actCount(otherFrames, "28") != 1 || len(farFrames) != 0 {
		t.Fatalf("建档帧该发给同场景的人、不发给别的场景：other=%s far=%d",
			strings.Join(sigsOf(otherFrames), " | "), len(farFrames))
	}
	s.releaseDynamic(spawn.ObjectID, true)
	if actCount(otherFrames, "0E") != 1 {
		t.Fatal("注销该给看得见的人发移除帧")
	}
	// 没进场的生成者：不建档。
	f.pl.npcMu.Lock()
	f.pl.npcVisible = nil
	f.pl.npcMu.Unlock()
	if _, err = s.spawnSceneObject(f.pl, spawn); err == nil {
		t.Fatal("没进场该回 error")
	}
}

// TestSceneEntryExtras 0x0B 的可选属性：没人在馆里不带 TiGuanGroupCount，有人才带（组数）；
// 永夜城战场带 FIN_AreaNums=1；位号按场景表取。
func TestSceneEntryExtras(t *testing.T) {
	f := withCompanion(t)
	if got := f.s.sceneEntryExtras(sceneDestination{Resource: "city05"}); len(got) != 0 {
		t.Fatalf("没人在馆里不该带可选属性：%+v", got)
	}
	f.pl.tiguan = &tiguanSession{}
	extras := f.s.sceneEntryExtras(sceneDestination{Resource: "city05"})
	tiguan := clientdata.MustSceneProperty("TiGuanGroupCount")
	if len(extras) != 1 || extras[0].Index != tiguan.Index || extras[0].Value.Word != 1 {
		t.Fatalf("该带 TiGuanGroupCount=1：%+v", extras)
	}
	extras = f.s.sceneEntryExtras(sceneDestination{Resource: "groupscene044"})
	fin := clientdata.MustSceneProperty("FIN_AreaNums")
	if len(extras) != 1 || extras[0].Index != fin.Index || extras[0].Value.Int32 != 1 {
		t.Fatalf("永夜城战场该带 FIN_AreaNums=1（人不在那个场景，没有踢馆组数）：%+v", extras)
	}
}
