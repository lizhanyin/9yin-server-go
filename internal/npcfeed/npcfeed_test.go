package npcfeed

// npcfeed_test.go 真档集成测试（构建产物在仓根 testdata/ini，cwd 探测
// ../../testdata 命中）+ 帧配方/闸门单测。

import (
	"bytes"
	"encoding/binary"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// testRoot 解析测试数据根（仓内构建产物）。
func testRoot(t *testing.T) string {
	t.Helper()
	root := ResolveRoot()
	if root == "" {
		t.Skip("数据根缺席（testdata/ini 不在探测链上）")
	}
	return root
}

func TestBuildCatalogBorn03(t *testing.T) {
	root := testRoot(t)
	spawns, stats, err := BuildCatalog(root, "born03")
	if err != nil {
		t.Fatalf("BuildCatalog: %v", err)
	}
	if len(spawns) == 0 {
		t.Fatal("born03 目录为空（真档缺席或联查全败——见 stats 样本）")
	}
	seen := map[uint32]bool{}
	for i, s := range spawns {
		if s.ObjectID>>24 != 0x0E {
			t.Fatalf("条 %d objectID %x 不在官方 0x0E 段", i, s.ObjectID)
		}
		if s.OwnerID>>16 != 0x00 {
			t.Fatalf("条 %d ownerID %x 不在小值段", i, s.OwnerID)
		}
		if seen[s.ObjectID] {
			t.Fatalf("objectID %x 重复", s.ObjectID)
		}
		seen[s.ObjectID] = true
		if s.Script == "EventNpc" {
			t.Fatalf("条 %d (%s) EventNpc 漏闸", i, s.ConfigID)
		}
		if s.Template["Resource"] == "" {
			t.Fatalf("条 %d (%s) 模板无 Resource", i, s.ConfigID)
		}
	}
	if stats.CombatHit == 0 {
		t.Error("born03 战斗联查 0 命中（NpcTemplate.xml/FightID 链断裂？）")
	}
	t.Logf("born03: 摆放 %d 联查 %d 战斗命中 %d 闸拦 %d；样本 %v",
		stats.Placements, stats.Resolved, stats.CombatHit, stats.Skipped, stats.Samples)
}

func TestBuildCatalogUnknownScene(t *testing.T) {
	root := testRoot(t)
	if _, _, err := BuildCatalog(root, "scene_no_such"); err == nil {
		t.Fatal("未知场景应报错")
	}
}

// TestSceneIdentFormula 官服形态公式锚点（四抓包实证，2026-11-24）：obj
// 高 8 位=场景 ID 低字节、低 24 位=序号（自 2 起步长 5），own=序号+5。
func TestSceneIdentFormula(t *testing.T) {
	// born_single_01 节号 317=0x13D → 0x3D 段（≥256 取低字节）；第 12/15/23
	// 个 NPC 为女号（8032 线）与男号（7114 线）抓包逐值相同的三对。
	alloc := NewSceneIdent(317)
	want := map[int][2]uint32{12: {0x3E, 0x43}, 15: {0x4D, 0x52}, 23: {0x75, 0x7A}}
	for i := 0; i < 48; i++ { // 官服 born_single_01 可见静态 NPC 止于第 47 块
		objectID, ownerID, ok := alloc.Alloc(sceneIdentNPCUnits)
		if !ok {
			t.Fatalf("alloc %d 失败", i)
		}
		if w, hit := want[i]; hit && (objectID != 0x3D000000|w[0] || ownerID != w[1]) {
			t.Fatalf("npc %d ident=%x/%x want %x/%x", i, objectID, ownerID, 0x3D000000|w[0], w[1])
		}
	}
	// 静态目录之后进场玩家占 1 个序号单位：序号 242（官服该场景玩家序号
	// 0xF3 即静态目录之后的下一块）、序列号 247；第二个玩家各 +1。
	for i, w := range [][2]uint32{{0x3D0000F2, 247}, {0x3D0000F3, 248}} {
		objectID, ownerID, ok := alloc.Alloc(1)
		if !ok || objectID != w[0] || ownerID != w[1] {
			t.Fatalf("player %d ident=%x/%x,%v want %x/%x", i, objectID, ownerID, ok, w[0], w[1])
		}
	}
	// 漠河镇 [4]、姑苏 [14]：段号即高字节。
	if got := SceneObjectIDAt(4, 2); got != 0x04000002 {
		t.Fatalf("scene 4 base=%x", got)
	}
	if got := SceneObjectIDAt(14, 0x140C); got != 0x0E00140C {
		t.Fatalf("scene 14 obj=%x", got)
	}
	// 序号越出 24 位拒绝（不溢进场景 ID 字节）。
	full := &SceneIdent{sceneID: 14, index: sceneIndexLimit, serial: 1}
	if _, _, ok := full.Alloc(1); ok {
		t.Fatal("序号耗尽应拒绝")
	}
	if _, _, ok := (*SceneIdent)(nil).Alloc(1); ok {
		t.Fatal("nil 分配器应拒绝")
	}
}

// TestBuildCatalogDirScene 真档 born03（scenes.ini [3]）官服形态：全部
// 落 0x03 段（与项目早先 golden 样本 obj 0x03002091… 同段），own=序号+5；
// 返回的分配器从静态目录之后续分。
func TestBuildCatalogDirScene(t *testing.T) {
	root := testRoot(t)
	spawns, _, alloc, err := BuildCatalogDirScene(root, "born03_yanyuzhuang", 3)
	if err != nil {
		t.Fatalf("BuildCatalogDirAs: %v", err)
	}
	if len(spawns) == 0 || alloc == nil {
		t.Fatalf("born03 目录为空或无分配器（n=%d）", len(spawns))
	}
	seen := map[uint32]bool{}
	for i, s := range spawns {
		index := s.ObjectID & 0xFFFFFF
		if s.ObjectID>>24 != 0x03 || index != uint32(2+5*i) || s.OwnerID != index+5 {
			t.Fatalf("条 %d ident=%x/%x 不符官服形态（want 0x03:%x/%x）", i, s.ObjectID, s.OwnerID, 2+5*i, 7+5*i)
		}
		if seen[s.ObjectID] {
			t.Fatalf("objectID %x 重复", s.ObjectID)
		}
		seen[s.ObjectID] = true
	}
	objectID, ownerID, ok := alloc.Alloc(1)
	if !ok || objectID>>24 != 0x03 || objectID&0xFFFFFF != uint32(2+5*len(spawns)) || ownerID != uint32(7+5*len(spawns)) {
		t.Fatalf("续分 ident=%x/%x,%v（n=%d）", objectID, ownerID, ok, len(spawns))
	}
	// 固定段工具形态（BuildCatalogDir）与场景条数一致、无分配器。
	fixed, _, err := BuildCatalogDir(root, "born03_yanyuzhuang")
	if err != nil {
		t.Fatalf("BuildCatalogDir: %v", err)
	}
	if len(fixed) != len(spawns) || fixed[0].ObjectID != ObjectIDAt(0) {
		t.Fatalf("固定段目录首条 ident=%x", fixed[0].ObjectID)
	}
	// 场景 ID 未知（不在 scenes.ini）：回落固定段、无分配器。
	unknown, _, unknownAlloc, err := BuildCatalogDirScene(root, "born03_yanyuzhuang", -1)
	if err != nil || unknownAlloc != nil || len(unknown) == 0 || unknown[0].ObjectID != ObjectIDAt(0) {
		t.Fatalf("未知场景应回落固定段：err=%v alloc=%v first=%x", err, unknownAlloc, unknown[0].ObjectID)
	}
}

func TestCombatLayerOverrides(t *testing.T) {
	ResetStore()
	defer ResetStore()
	s := Spawn{
		ObjectID: ObjectIDAt(0), OwnerID: OwnerIDOf(ObjectIDAt(0)),
		ConfigID: "test",
		Template: map[string]string{"ID": "test", "Resource": "npc\\t", "Level": "2"},
		Combat:   &CombatRow{ID: "114", Attrs: map[string]string{"ID": "114", "MaxLife": "108678", "MaxMana": "97810", "Level": "70"}},
	}
	props := s.OrderedProperties()
	byName := map[string]PropValue{}
	for _, p := range props {
		byName[p.Name] = p.Value
	}
	lv, ok := byName["Level"]
	if !ok {
		t.Fatal("Level 缺席官方表场景域")
	}
	var levelGot int32
	switch lv.Type {
	case clientdata.WireByte:
		levelGot = int32(lv.U8)
	case clientdata.WireWord:
		levelGot = int32(lv.U16)
	case clientdata.WireInt32:
		levelGot = lv.I32
	}
	if levelGot != 70 {
		t.Errorf("Level 战斗真值未生效: %d (type=%v), want 70", levelGot, lv.Type)
	}
	maxHP, ok := byName["MaxHP"]
	if !ok {
		t.Fatal("MaxHP 缺席官方表（默认层未注入？）")
	}
	if maxHP.I32 != 108678 {
		t.Errorf("MaxHP = %d, want 108678", maxHP.I32)
	}
	if hp := byName["HP"]; hp.I32 != 108678 {
		t.Errorf("HP = %d, want 108678", hp.I32)
	}
}

func TestEligibleGates(t *testing.T) {
	cases := []struct {
		name   string
		p      Placement
		script string
		want   bool
	}{
		{"普通", Placement{Attrs: map[string]string{}}, "CommonNpc", true},
		{"EventNpc 类", Placement{Attrs: map[string]string{}}, "EventNpc", false},
		{"任务闸", Placement{Attrs: map[string]string{"TaskSubId": "11034"}}, "AttackNpc", false},
		{"子场景+战斗类", Placement{Attrs: map[string]string{"SubSceneNo": "8961"}}, "AttackNpc", false},
		{"子场景+平民", Placement{Attrs: map[string]string{"SubSceneNo": "8961"}}, "CommonNpc", true},
		{"类名大小写", Placement{Attrs: map[string]string{}}, " eventnpc ", false},
	}
	for _, c := range cases {
		if got := eligible(c.p, c.script); got != c.want {
			t.Errorf("%s: eligible = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestFrame0DShape(t *testing.T) {
	s := Spawn{
		ObjectID: ObjectIDAt(1), OwnerID: OwnerIDOf(ObjectIDAt(1)),
		X: 1.5, Y: 2.5, Z: 3.5, Orient: 0.25,
		ConfigID: "t1",
		Template: map[string]string{"ID": "t1", "Resource": `npc\worldnpc001`, "NpcType": "62", "CollideRadius": "0.9"},
	}
	frame, err := s.Frame0D()
	if err != nil {
		t.Fatalf("Frame0D: %v", err)
	}
	if frame[0] != 0x0D {
		t.Fatalf("op = %#x, want 0x0D", frame[0])
	}
	if got := binary.LittleEndian.Uint32(frame[1:]); got != s.ObjectID {
		t.Errorf("objectID = %x", got)
	}
	if got := binary.LittleEndian.Uint32(frame[5:]); got != s.OwnerID {
		t.Errorf("ownerID = %x", got)
	}
	count := binary.LittleEndian.Uint16(frame[61:63])
	if int(count) < 16 {
		t.Fatalf("属性数 %d < 16（官方块缺席？）", count)
	}
	// 官方块必备行按名在场：解码全部值对找 State/Type。
	hasState, hasType := false, false
	off := 63
	for i := 0; i < int(count); i++ {
		idx := binary.LittleEndian.Uint16(frame[off:])
		off += 2
		entry, ok := clientdata.PropertyByIndex(int(idx))
		if !ok {
			t.Fatalf("值对 %d 索引 %d 不在官方表", i, idx)
		}
		switch entry.Name {
		case "State":
			hasState = true
		case "Type":
			hasType = true
		}
		n := 0
		switch entry.Type {
		case clientdata.WireByte:
			n = 1
		case clientdata.WireWord:
			n = 2
		case clientdata.WireInt32, clientdata.WireFloat32:
			n = 4
		case clientdata.WireInt64, clientdata.WireObject:
			n = 8
		case clientdata.WireString, clientdata.WireWideString:
			n = int(binary.LittleEndian.Uint32(frame[off:]))
			off += 4
		}
		off += n
	}
	if !hasState || !hasType {
		t.Errorf("官方块 State/Type 缺席（state=%v type=%v）", hasState, hasType)
	}
	if off != len(frame) {
		t.Errorf("值对走查终点 %d ≠ 帧长 %d（编码不一致）", off, len(frame))
	}
}

func TestFrame0x28Shape(t *testing.T) {
	s := Spawn{
		ObjectID: ObjectIDAt(2), OwnerID: OwnerIDOf(ObjectIDAt(2)),
		X: 10, Y: 20, Z: 30, Orient: 1,
		ConfigID: "t2",
		Template: map[string]string{"ID": "t2", "Resource": `npc\funcnpc001`, "NpcType": "62"},
		Combat:   &CombatRow{ID: "9", Attrs: map[string]string{"ID": "9", "Level": "6", "MaxLife": "77"}},
	}
	frame := s.Frame0x28()
	if frame[0] != 0x28 || frame[1] != 0x46 {
		t.Fatalf("op/mode = %#x/%#x, want 0x28/0x46", frame[0], frame[1])
	}
	if got := binary.LittleEndian.Uint32(frame[6:]); int(got) != len(frame)-10 {
		t.Errorf("体长 = %d, want %d", got, len(frame)-10)
	}
	if seg := binary.LittleEndian.Uint32(frame[10:]); seg>>24 != 0x0E {
		t.Errorf("obj 段异常 %x", seg)
	}
}

func TestOfficialPropsBoxDialect(t *testing.T) {
	box := Spawn{Template: map[string]string{"ID": "b", "NpcType": "161"}}
	props := officialProps(box)
	found := map[string]bool{}
	for _, p := range props {
		found[p.Name] = true
	}
	if found["CollideRadius"] {
		t.Error("宝箱族不应发 CollideRadius")
	}
	if !found["OpenRange"] {
		t.Error("宝箱族尾行应发 OpenRange=2.0")
	}

	gather := Spawn{Template: map[string]string{"ID": "g", "ConfigID": "GatherClone001"}}
	props = officialProps(gather)
	found = map[string]bool{}
	for _, p := range props {
		found[p.Name] = true
	}
	if found["CollideRadius"] {
		t.Error("采集族不应发 CollideRadius")
	}
	if !found["GatherRange"] {
		t.Error("采集族尾行应发 GatherRange=3.0")
	}
}

func TestFilterByRadius(t *testing.T) {
	spawns := []Spawn{
		{ObjectID: ObjectIDAt(0), X: 0, Z: 0},
		{ObjectID: ObjectIDAt(1), X: 10, Z: 0},
		{ObjectID: ObjectIDAt(2), X: 100, Z: 0},
	}
	got := FilterByRadius(spawns, 0, 0, 50, 0)
	if len(got) != 2 {
		t.Fatalf("半径 50 命中 %d, want 2", len(got))
	}
	got = FilterByRadius(spawns, 0, 0, 0, 1)
	if len(got) != 1 {
		t.Fatalf("上限 1 截断 %d, want 1", len(got))
	}
	if got = FilterByRadius(spawns, 0, 0, 0, 0); len(got) != 3 {
		t.Fatalf("全量 %d, want 3", len(got))
	}
}

func TestFramesBothForms(t *testing.T) {
	spawns := []Spawn{{
		ObjectID: ObjectIDAt(3), OwnerID: OwnerIDOf(ObjectIDAt(3)),
		ConfigID: "f", Template: map[string]string{"ID": "f", "Resource": `npc\x`},
	}}
	as28, err := Frames(spawns, Form0x28Only)
	if err != nil || len(as28) != 1 || as28[0][0] != 0x28 {
		t.Fatalf("0x28 形态异常: %v", err)
	}
	as0d, err := Frames(spawns, Form0DOnly)
	if err != nil || len(as0d) != 1 || as0d[0][0] != 0x0D {
		t.Fatalf("0x0D 形态异常: %v", err)
	}
}

// decode0x28Fields 解 0x28 mode=0x46 体值对（idx 按官方表反查名）。
func decode0x28Fields(t *testing.T, frame []byte) map[string][]byte {
	t.Helper()
	if frame[0] != 0x28 || frame[1] != 0x46 {
		t.Fatalf("非 0x28/0x46 帧")
	}
	body := frame[10:]
	count := int(binary.LittleEndian.Uint16(body[60:62]))
	fields := map[string][]byte{}
	off := 62
	for i := 0; i < count; i++ {
		idx := binary.LittleEndian.Uint16(body[off:])
		off += 2
		entry, ok := clientdata.PropertyByIndex(int(idx))
		if !ok {
			t.Fatalf("值对 %d 索引 %d 不在官方表", i, idx)
		}
		n := 0
		switch entry.Type {
		case clientdata.WireByte:
			n = 1
		case clientdata.WireWord:
			n = 2
		case clientdata.WireInt32, clientdata.WireFloat32:
			n = 4
		case clientdata.WireInt64, clientdata.WireObject:
			n = 8
		case clientdata.WireString, clientdata.WireWideString:
			n = int(binary.LittleEndian.Uint32(body[off:]))
			off += 4
		}
		fields[entry.Name] = body[off : off+n]
		off += n
	}
	if off != len(body) {
		t.Fatalf("值对走查终点 %d ≠ 体长 %d", off, len(body))
	}
	return fields
}

// TestFrame0x28OfficialDialect 建档帧值对序按官服逐属性定版（2026-12-21；官服帧见
// tmp/guide9/off_girl_births.txt）：迟谷（BossNpc 带武器）、护院（AttackNpc 杀怪步）、
// 赵子亟（静态、未持武器）、引导标记（CommonNpc 202；缩放的那只带 Scale）。头行追加块
// （本仓扩展）跟在后面。
func TestFrame0x28OfficialDialect(t *testing.T) {
	ext := map[string]bool{"Name": true, "NPCCanSelect": true, "SelectState": true, "CantShowHeadInfo": true, "NpcNickName": true}
	cases := []struct {
		name  string
		spawn Spawn
		want  []string
	}{
		{name: "迟谷", spawn: Spawn{ObjectID: ObjectIDAt(0), OwnerID: OwnerIDOf(ObjectIDAt(0)), ConfigID: "bossborn003001",
			Rotate: [3]string{"", "2.147", ""}, TaskStep: 518, TaskStepType: TaskSubTypeHunter,
			Template: map[string]string{
				"script": "BossNpc", "ID": "bossborn003001", "Resource": `npc\monster065`, "NpcType": "4",
				"Level": "9", "CollideRadius": "1.030654", "Fixed": "1", "WeaponName": "dk_rl_npcitem479",
				"WeaponMode": "dknife1_1", "Force": "1", "Character": "2", "BossLevel": "4",
				"Photo": `icon\monster\monster065.png`,
			},
			Combat: &CombatRow{ID: "280", Attrs: map[string]string{"ID": "280", "Level": "61"}}},
			want: []string{"CollideRadius", "Fixed", "State", "Type", "Resource", "RotatePara", "ConfigID", "Photo",
				"NpcType", "ActionSpeed", "Level", "BossLevel", "IDCard", "BornAction", "WeaponName", "WeaponMode",
				"FixedBeHitAct", "SelfForceID", "HPRatio", "ParryRatio", "HitHPRatio", "Character"}},
		{name: "护院", spawn: Spawn{ObjectID: ObjectIDAt(1), OwnerID: OwnerIDOf(ObjectIDAt(1)), ConfigID: "Npcborn003005",
			Rotate: [3]string{"", "0.630", ""}, TaskStep: 519, TaskStepType: TaskSubTypeHunter,
			Template: map[string]string{
				"script": "AttackNpc", "ID": "Npcborn003005", "Resource": `npc\monster036`, "NpcType": "2",
				"Level": "1", "CollideRadius": "0.909767", "Fixed": "0", "WeaponName": "b_r_npcitem167",
				"WeaponMode": "blade1_1", "WeaponType": "1", "NotPositive": "1", "BossLevel": "1",
				"Photo": `icon\monster\monster036.png`,
			}},
			want: []string{"CollideRadius", "State", "Type", "Resource", "RotatePara", "ConfigID", "Photo",
				"NpcType", "ActionSpeed", "NotPositive", "Level", "BossLevel", "IDCard", "BornAction",
				"WeaponName", "WeaponMode", "WeaponType", "TaskSubId", "TaskSubType",
				"HPRatio", "ParryRatio", "HitHPRatio"}},
		{name: "赵子亟", spawn: Spawn{ObjectID: ObjectIDAt(2), OwnerID: OwnerIDOf(ObjectIDAt(2)), ConfigID: "funnpcborn003033",
			Rotate: [3]string{"", "0.953", ""},
			Template: map[string]string{
				"script": "CommonNpc", "ID": "funnpcborn003033", "Resource": `npc\worldnpc999`, "NpcType": "166",
				"Level": "10", "Fixed": "1", "Camp": "1", "NeedRotate": "1", "WeaponMode": "hand1_1",
				"BossLevel": "5", "Name": "赵子亟",
			}},
			want: []string{"CollideRadius", "Fixed", "State", "Type", "Resource", "RotatePara", "ConfigID",
				"NpcType", "CursorShape", "Camp", "NeedRotate", "ActionSpeed", "Level", "BossLevel", "IDCard",
				"BornAction", "WeaponMode", "HPRatio", "ParryRatio", "HitHPRatio"}},
		{name: "引导标记", spawn: Spawn{ObjectID: ObjectIDAt(3), OwnerID: OwnerIDOf(ObjectIDAt(3)), ConfigID: "museborn_ydtx_2a",
			TaskStep: 522, TaskStepType: TaskSubTypeHunter,
			Template: map[string]string{
				"script": "CommonNpc", "ID": "museborn_ydtx_2a", "Resource": `npc\itemnpc057_tg2`, "NpcType": "202",
				"Level": "1", "WeaponMode": "hand_0", "BossLevel": "1", "Photo": `icon\monster\fbboss00169.png`,
			}},
			want: []string{"CollideRadius", "State", "Type", "Resource", "RotatePara", "ConfigID", "Photo",
				"NpcType", "ActionSpeed", "Level", "BossLevel", "IDCard", "BornAction",
				"WeaponMode", "HPRatio", "ParryRatio", "HitHPRatio"}},
		{name: "缩放箭头", spawn: Spawn{ObjectID: ObjectIDAt(4), OwnerID: OwnerIDOf(ObjectIDAt(4)), ConfigID: "museborn_ydtx_10",
			TaskStep: 522, TaskStepType: TaskSubTypeHunter, Scale: [3]float32{2.45, 2.45, 2.45},
			Template: map[string]string{
				"script": "CommonNpc", "ID": "museborn_ydtx_10", "Resource": `npc\itemnpc057djyd`, "NpcType": "202",
				"Level": "1", "WeaponMode": "hand_0", "BossLevel": "1", "Photo": `icon\monster\fbboss00169.png`,
			}},
			want: []string{"CollideRadius", "State", "Type", "Resource", "Scale", "RotatePara", "ConfigID", "Photo",
				"NpcType", "ActionSpeed", "Level", "BossLevel", "IDCard", "BornAction",
				"WeaponMode", "HPRatio", "ParryRatio", "HitHPRatio"}},
	}
	text := func(fields map[string][]byte, name string) string {
		return strings.TrimRight(string(fields[name]), "\x00")
	}
	for _, tc := range cases {
		frame := tc.spawn.Frame0x28()
		names := names0x28(t, frame)
		if len(names) < len(tc.want) || strings.Join(names[:len(tc.want)], ",") != strings.Join(tc.want, ",") {
			t.Errorf("%s：值对序 %v，want 前缀 %v", tc.name, names, tc.want)
			continue
		}
		for _, n := range names[len(tc.want):] {
			if !ext[n] {
				t.Errorf("%s：官服值对之后只该跟头行追加块，多出 %s：%v", tc.name, n, names)
			}
		}
		fields := decode0x28Fields(t, frame)
		gotRotate := text(fields, "RotatePara")
		wantRotate := strings.Join([]string{orDefault(tc.spawn.Rotate[0]), orDefault(tc.spawn.Rotate[1]), orDefault(tc.spawn.Rotate[2])}, ",")
		if gotRotate != wantRotate {
			t.Errorf("%s：RotatePara = %q, want %q（摆放行三元组原文）", tc.name, gotRotate, wantRotate)
		}
		// 模板等级优先于战斗行（迟谷 9 不是战斗行的 61）。
		wantLevel, _ := strconv.Atoi(tc.spawn.Template["Level"])
		if got := fields["Level"]; len(got) != 1 || int(got[0]) != wantLevel {
			t.Errorf("%s：Level = %x, want %d", tc.name, got, wantLevel)
		}
		wantCollide := map[string]float32{"迟谷": 1.030654, "护院": 0.909767, "赵子亟": 0.5, "引导标记": 0.5, "缩放箭头": 1.225}[tc.name]
		if got := math.Float32frombits(binary.LittleEndian.Uint32(fields["CollideRadius"])); got != wantCollide {
			t.Errorf("%s：CollideRadius = %v, want %v", tc.name, got, wantCollide)
		}
		wantBoss := map[string]byte{"迟谷": 4, "护院": 1, "赵子亟": 5, "引导标记": 1, "缩放箭头": 1}[tc.name]
		if got := fields["BossLevel"]; len(got) < 1 || got[0] != wantBoss {
			t.Errorf("%s：BossLevel = %x, want %d（怪物强度列）", tc.name, got, wantBoss)
		}
		// 摆放缩放：官服在 Resource 之后带 Scale（三段三位小数）；没缩放的不带。
		wantScale := map[string]string{"缩放箭头": "2.450,2.450,2.450"}[tc.name]
		if got := text(fields, "Scale"); got != wantScale {
			t.Errorf("%s：Scale = %q, want %q", tc.name, got, wantScale)
		}
		// CursorShape：功能 NPC 才有（赵子亟 166）；特效对象 202 官服不发。
		if _, ok := fields["CursorShape"]; ok != (tc.name == "赵子亟") {
			t.Errorf("%s：CursorShape 在场 = %v，want %v", tc.name, ok, tc.name == "赵子亟")
		}
		if tc.name == "赵子亟" { // 图片列空 → 不发；头行追加块照发（Name 在最前）
			if _, ok := fields["Photo"]; ok {
				t.Error("赵子亟：图片列空不应有 Photo（官服不发）")
			}
			if names[len(tc.want)] != "Name" {
				t.Errorf("赵子亟：头行追加块应以 Name 开头：%v", names)
			}
		}
		if _, ok := fields["NotPositive"]; ok != (tc.name == "护院") {
			t.Errorf("%s：NotPositive 在场 = %v，want %v（被动怪才发）", tc.name, ok, tc.name == "护院")
		}
		if _, ok := fields["MPRatio"]; ok {
			t.Errorf("%s：静止建档不应有 MPRatio（官服只给走着建档的发）", tc.name)
		}
		// 变换块：静止建档速度槽 0 / 标志 0；朝向归一到 [0, 2π)。
		body := frame[10:]
		if got := math.Float32frombits(binary.LittleEndian.Uint32(body[40:])); got != 0 {
			t.Errorf("%s：速度槽 = %v, want 0", tc.name, got)
		}
		if got := binary.LittleEndian.Uint32(body[56:]); got != 0 {
			t.Errorf("%s：标志 = %d, want 0", tc.name, got)
		}
	}

	// 走着建档（巡逻采样在走）：速度槽＝步速、标志 1，AIEffect / MPRatio 跟着发；朝向 -1 归一成 5.2831855。
	walker := Spawn{ObjectID: ObjectIDAt(5), OwnerID: OwnerIDOf(ObjectIDAt(5)), Orient: -1, State: "walk",
		Template: map[string]string{"ID": "cd469", "Resource": `npc\worldnpc009`, "NpcType": "98", "WalkSpeed": "1.5",
			"Camp": "1", "NeedRotate": "1", "Character": "1", "KarmaLevel": "0"}}
	frame := walker.Frame0x28()
	body := frame[10:]
	if got := math.Float32frombits(binary.LittleEndian.Uint32(body[40:])); got != 1.5 {
		t.Errorf("走着建档：速度槽 = %v, want 1.5", got)
	}
	if got := binary.LittleEndian.Uint32(body[56:]); got != 1 {
		t.Errorf("走着建档：标志 = %d, want 1", got)
	}
	if yaw := math.Float32frombits(binary.LittleEndian.Uint32(body[20:])); math.Abs(float64(yaw)-5.2831855) > 1e-5 {
		t.Errorf("朝向 -1 应归一成 5.2831855，得 %v", yaw)
	}
	fields := decode0x28Fields(t, frame)
	for _, name := range []string{"AIEffect", "MPRatio", "Camp", "NeedRotate"} {
		if _, ok := fields[name]; !ok {
			t.Errorf("走着建档缺 %s", name)
		}
	}
	// 模板带业报列（Character 有值、KarmaLevel 0）：三比例之后 Character 与常量段都在（官服 cd469）。
	names := names0x28(t, frame)
	at := -1
	for i, n := range names {
		if n == "HPRatio" {
			at = i
		}
	}
	wantTail := "HPRatio,MPRatio,ParryRatio,HitHPRatio,HasKarma,Character,KarmaLevel,OriginPara1,OriginPara2,OriginPara3"
	if at < 0 || at+10 > len(names) || strings.Join(names[at:at+10], ",") != wantTail {
		t.Errorf("业报族应在三比例之后：%v", names)
	}
}

// names0x28 0x28 mode=0x46 帧里值对的属性名（按帧内顺序）。
func names0x28(t *testing.T, frame []byte) []string {
	t.Helper()
	body := frame[10:]
	count := int(binary.LittleEndian.Uint16(body[60:62]))
	var names []string
	off := 62
	for i := 0; i < count; i++ {
		entry, ok := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(body[off:])))
		if !ok {
			t.Fatalf("值对 %d 索引不在官方表", i)
		}
		off += 2
		switch entry.Type {
		case clientdata.WireByte:
			off++
		case clientdata.WireWord:
			off += 2
		case clientdata.WireInt32, clientdata.WireFloat32:
			off += 4
		case clientdata.WireInt64, clientdata.WireObject:
			off += 8
		case clientdata.WireString, clientdata.WireWideString:
			off += 4 + int(binary.LittleEndian.Uint32(body[off:]))
		}
		names = append(names, entry.Name)
	}
	return names
}

// TestFrame0x28SummonBlock 召唤物建档帧的附加段（Summon）：主人两行按官服魅影分身建档帧的
// 序插在原有行之间，出生比值取 Summon 给的；普通对象不带这几行、比值仍是 100。
func TestFrame0x28SummonBlock(t *testing.T) {
	// before：帧里 a 排在 b 前面。
	before := func(names []string, a, b string) bool {
		ia, ib := -1, -1
		for i, n := range names {
			switch n {
			case a:
				ia = i
			case b:
				ib = i
			}
		}
		if ia < 0 || ib < 0 {
			t.Fatalf("帧里缺 %s / %s：%v", a, b, names)
		}
		return ia < ib
	}
	summoned := Spawn{
		ObjectID: ObjectIDAt(4), OwnerID: OwnerIDOf(ObjectIDAt(4)),
		X: 101, Y: 5, Z: 200, Orient: 0,
		ConfigID: "NPC_myjf",
		Template: map[string]string{"ID": "NPC_myjf", "Resource": `npc\worldnpc1183`, "NpcType": "305",
			"WeaponName": "s_r_225", "WeaponMode": "hand1_1", "Force": "1"},
		Combat: &CombatRow{ID: "141", Attrs: map[string]string{"ID": "141", "Level": "8"}},
		Summon: &SummonInfo{Master: "甲乙丙", MasterObjectID: 0x0E000201, MasterOwnerID: 0x2001,
			HPRatio: 52, ParryRatio: 59, HitHPRatio: 51},
	}
	frame := summoned.Frame0x28()
	// 官服序：ActionSpeed → Master → MasterObj → Level；WeaponMode → SummonPlayer → SelfForceID。
	names := names0x28(t, frame)
	if !(before(names, "ActionSpeed", "Master") && before(names, "Master", "MasterObj") && before(names, "MasterObj", "Level")) {
		t.Errorf("主人两行应夹在 ActionSpeed 与 Level 之间：%v", names)
	}
	if !(before(names, "WeaponMode", "SummonPlayer") && before(names, "SummonPlayer", "SelfForceID")) {
		t.Errorf("SummonPlayer 应在 WeaponMode 与 SelfForceID 之间：%v", names)
	}
	fields := decode0x28Fields(t, frame)
	var wantMaster []byte
	for _, unit := range utf16.Encode([]rune("甲乙丙")) {
		wantMaster = binary.LittleEndian.AppendUint16(wantMaster, unit)
	}
	wantMaster = binary.LittleEndian.AppendUint16(wantMaster, 0)
	if !bytes.Equal(fields["Master"], wantMaster) {
		t.Errorf("Master = %x, want 宽串「甲乙丙」", fields["Master"])
	}
	for _, name := range []string{"MasterObj", "SummonPlayer"} {
		v := fields[name]
		if len(v) != 8 || binary.LittleEndian.Uint32(v) != 0x0E000201 || binary.LittleEndian.Uint32(v[4:]) != 0x2001 {
			t.Errorf("%s = %x, want 对象 0E000201/2001", name, v)
		}
	}
	if len(fields["Photo"]) == 0 {
		t.Error("召唤物带武器也应有 Photo 行（官服魅影分身建档帧）；带武器形本不发")
	}
	// 召唤物不带碰撞体（官服帧没有 CollideRadius；它落在目标身上）；普通对象仍是基线 0.905。
	if got := math.Float32frombits(binary.LittleEndian.Uint32(fields["CollideRadius"])); got != 0 {
		t.Errorf("召唤物 CollideRadius = %v, want 0", got)
	}
	if len(fields["Level"]) != 1 || fields["Level"][0] != 8 { // Level 线型是 byte
		t.Errorf("Level = %x, want 8（战斗行覆写＝主招层数）", fields["Level"])
	}
	for name, want := range map[string]uint32{"HPRatio": 52, "ParryRatio": 59, "HitHPRatio": 51} {
		if got := binary.LittleEndian.Uint32(fields[name]); got != want {
			t.Errorf("%s = %d, want %d", name, got, want)
		}
	}

	// 普通对象：没有主人三行与 Photo（带武器形），比值 100。
	plain := summoned
	plain.Summon = nil
	fields = decode0x28Fields(t, plain.Frame0x28())
	for _, name := range []string{"Master", "MasterObj", "SummonPlayer", "Photo"} {
		if _, ok := fields[name]; ok {
			t.Errorf("普通对象不应有 %s", name)
		}
	}
	for _, name := range []string{"HPRatio", "ParryRatio", "HitHPRatio"} {
		if got := binary.LittleEndian.Uint32(fields[name]); got != 100 {
			t.Errorf("普通对象 %s = %d, want 100", name, got)
		}
	}
	// 普通对象：模板没有模型半径列 → 官服缺省 0.5（召唤物才不带碰撞体）。
	if got := math.Float32frombits(binary.LittleEndian.Uint32(fields["CollideRadius"])); got != 0.5 {
		t.Errorf("普通对象 CollideRadius = %v, want 0.5（召唤物才不带碰撞体）", got)
	}
}

// orDefault 旋转三元组一段的缺省（"0.0"）。
func orDefault(part string) string {
	if part == "" {
		return "0.0"
	}
	return part
}

// TestFrame0x28ForceShield 带势力归属的非战斗类 NPC 补一行 CantBeAttack=1（2026-12-22 真机回归：
// ForceRec 整表下发后，客户端按 SelfForceID 查表判敌对，城里功能 NPC 全变可打，而本服的战斗体只给
// 战斗类建）。官服位序：ConfigID 之后、Photo 之前。战斗类（迟谷这类 BossNpc、护院这类 AttackNpc）
// 与不带势力的功能 NPC 不带这一行；SelfForceID 照发。
func TestFrame0x28ForceShield(t *testing.T) {
	cases := []struct {
		name, script, force string
		shield              bool
	}{
		{"奇遇审核（CommonNpc，势力 1）", "CommonNpc", "1", true},
		{"城里功能 NPC（CommonNpc，势力 999）", "CommonNpc", "999", true},
		{"迟谷（BossNpc，势力 1）", "BossNpc", "1", false},
		{"护院（AttackNpc，势力 1）", "AttackNpc", "1", false},
		{"不带势力的功能 NPC", "CommonNpc", "", false},
	}
	for _, tc := range cases {
		sp := Spawn{ObjectID: ObjectIDAt(20), OwnerID: OwnerIDOf(ObjectIDAt(20)), ConfigID: "npc_tianya_kyf_006",
			Template: map[string]string{
				"script": tc.script, "ID": "npc_tianya_kyf_006", "Resource": `npc\composite_npc037`,
				"NpcType": "1120", "Level": "10", "WeaponMode": "handR_01", "BossLevel": "1",
				"Photo": `icon\funcnpc\worldnpc224.png`, "Force": tc.force,
			}}
		frame := sp.Frame0x28()
		names := names0x28(t, frame)
		fields := decode0x28Fields(t, frame)
		if got, ok := fields["CantBeAttack"]; ok != tc.shield || ok && (len(got) != 1 || got[0] != 1) {
			t.Errorf("%s：CantBeAttack = %x（在场 %v）, want 在场 %v 值 1：%v", tc.name, got, ok, tc.shield, names)
		}
		for i, n := range names {
			if n != "CantBeAttack" {
				continue
			}
			if i == 0 || names[i-1] != "ConfigID" || i+1 >= len(names) || names[i+1] != "Photo" {
				t.Errorf("%s：CantBeAttack 应在 ConfigID 与 Photo 之间：%v", tc.name, names)
			}
		}
		got, has := fields["SelfForceID"]
		if tc.force == "" {
			if has {
				t.Errorf("%s：不带势力不应有 SelfForceID", tc.name)
			}
			continue
		}
		want, _ := strconv.Atoi(tc.force)
		if !has || len(got) != 4 || int32(binary.LittleEndian.Uint32(got)) != int32(want) {
			t.Errorf("%s：SelfForceID = %x（在场 %v）, want %d", tc.name, got, has, want)
		}
	}

	// 没有资源三件套的摆放（模板缺席）：ConfigID 不发，标记仍要发——否则客户端照旧按势力判可打。
	bare := Spawn{ObjectID: ObjectIDAt(21), OwnerID: OwnerIDOf(ObjectIDAt(21)), ConfigID: "x",
		Template: map[string]string{"ID": "x", "script": "CommonNpc", "NpcType": "96", "Force": "1"}}
	names := names0x28(t, bare.Frame0x28())
	if len(names) < 3 || strings.Join(names[:3], ",") != "CollideRadius,State,Type" || !slices.Contains(names, "CantBeAttack") {
		t.Errorf("无资源摆放：值对序 %v，want 含 CantBeAttack", names)
	}
}
