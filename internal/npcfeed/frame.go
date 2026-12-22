package npcfeed

// frame.go 2433 帧配方（cmd/protocol-probe npcAddObject/officialNPC0x28Frame）：
//
// 0x0D：63B 头（obj/own/x/y/z/orient + 36B 保留 + u16 属性数@61）+
//   头行块（OrderedProperties）+ 官方 16-prop 追加块（c.pcapng #1777
//   逐项定版）：CollideRadius（寻路避障关键；宝箱 NpcType=161/采集
//   NpcType=153 不发碰撞体，尾行改交互半径 OpenRange=2.0/GatherRange=3.0）
//   /State/BornAction（两者同值=出生姿态，姿态 NPC 是动作名、普通为
//   stand、行进中进视口为 walk，见 pose.go）/Type=4/Resource+ConfigID+
//   Photo 三件套/ActionSpeed=1.0/Level/BossLevel/IDCard 五空槽/
//   WeaponMode=hand1_1/三比例=100。索引一律按名经 clientdata 解析
//   （表漂移免疫）。
//
// 0x28 mode=0x46：官方 19 字段明文形态（npc.pcapng #1841/#1898 罗塞塔），
//   ConfigID/Resource/NpcType/Level/CollideRadius 喂解析真值。

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// npc0x28BaseScale 变换块速度槽的旧基线（2026-11-11 的 npc.pcapng 三例：NPC 1.25 / 玩家形
// 1.28 / Boss 5.0——是建档那一刻的移动速度，不是缩放；官服静止建档的 NPC 这一槽是 0）。
// 官服开关关着时沿用。
const npc0x28BaseScale = float32(1.25)

// npcOfficialFrameOn 建档帧的官服形态开关（env NINEYIN_NPC_OFFICIAL_FRAME，缺省开）：开着＝RotatePara
// 取摆放行三元组、朝向归一到 [0, 2π)、静止建档速度槽 0 / 标志 0；关着（=off）＝旧固定值
// "0.0,1.000,0.0"、朝向原值、速度槽 1.25 / 标志 1。
var npcOfficialFrameOn = sync.OnceValue(func() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("NINEYIN_NPC_OFFICIAL_FRAME")), "off")
})

// OfficialFrameOn 建档帧的官服形态开着没（npcOfficialFrameOn）：玩法侧据此决定还要不要自己
// 补缩放帧（引导标记）。
func OfficialFrameOn() bool { return npcOfficialFrameOn() }

// headerTransform 变换块的朝向、速度槽与标志（官服形态，见 npcOfficialFrameOn）。
func (s Spawn) headerTransform() (yaw, speed float32, flags uint32) {
	if !npcOfficialFrameOn() {
		return s.Orient, npc0x28BaseScale, 1
	}
	yaw = float32(math.Mod(math.Mod(float64(s.Orient), 2*math.Pi)+2*math.Pi, 2*math.Pi))
	if s.materialState() == "walk" {
		// 走着建档（巡逻采样在走）：速度槽＝步速，标志位 0 置 1（官服跑动进场的 3.5 / 1）。
		speed = 1.25
		if v, err := strconv.ParseFloat(strings.TrimSpace(s.Template["WalkSpeed"]), 32); err == nil && v > 0 && v < 100 {
			speed = float32(v)
		}
		return yaw, speed, 1
	}
	return yaw, 0, 0
}

// rotatePara 官服建档帧的 RotatePara：摆放行 ax,ay,az 三段原文（缺省 "0.0"）；官服开关关着＝
// 旧固定值 "0.0,1.000,0.0"。
func (s Spawn) rotatePara() string {
	if !npcOfficialFrameOn() {
		return "0.0,1.000,0.0"
	}
	parts := [...]string{"0.0", "0.0", "0.0"}
	for i, v := range s.Rotate {
		if v != "" {
			parts[i] = v
		}
	}
	return strings.Join(parts[:], ",")
}

// Form 物化帧形态。
type Form int

const (
	// FormDual 双发（默认，2433 真机成功会话 56232 形态）：每条 NPC 先发
	// 0x0D 大档（头行块——Name/NpcNickName/Photo/BornAction/ActionSet 等
	// 头顶 UI 与动作驱动字段）再发 0x28 v3（官方建档通道）。
	FormDual Form = iota
	// Form0x28Only 仅 0x28 v3（旧默认）。
	Form0x28Only
	// Form0DOnly 仅裸 0x0D 大档（判别/对照）。
	Form0DOnly
)

// Frames 批量帧出口。每条 NPC 的双发保持 0x0D 在前、0x28 在后
// （同 2433 物化序：AddObject 建档→属性头行跟进）。
func Frames(spawns []Spawn, form Form) ([][]byte, error) {
	frames := make([][]byte, 0, len(spawns)*2)
	for i, s := range spawns {
		if form == FormDual || form == Form0DOnly {
			frame, err := s.Frame0D()
			if err != nil {
				return nil, fmt.Errorf("npcfeed: 条 %d (%s): %w", i, s.ConfigID, err)
			}
			frames = append(frames, frame)
		}
		if form == FormDual || form == Form0x28Only {
			frames = append(frames, s.Frame0x28())
		}
	}
	return frames, nil
}

// Frame0D 单条 0x0D 物化帧。
func (s Spawn) Frame0D() ([]byte, error) {
	if s.ObjectID == 0 || s.OwnerID == 0 {
		return nil, fmt.Errorf("zero ident (%x,%x)", s.ObjectID, s.OwnerID)
	}
	head := s.OrderedProperties()
	official := officialProps(s)
	msg := make([]byte, 63, 64+len(head)*8+len(official)*8)
	msg[0] = 0x0D
	binary.LittleEndian.PutUint32(msg[1:], s.ObjectID)
	binary.LittleEndian.PutUint32(msg[5:], s.OwnerID)
	binary.LittleEndian.PutUint32(msg[9:], math.Float32bits(s.X))
	binary.LittleEndian.PutUint32(msg[13:], math.Float32bits(s.Y))
	binary.LittleEndian.PutUint32(msg[17:], math.Float32bits(s.Z))
	binary.LittleEndian.PutUint32(msg[21:], math.Float32bits(s.Orient))
	for _, prop := range head {
		msg = appendProp(msg, prop)
	}
	for _, prop := range official {
		msg = appendProp(msg, prop)
	}
	binary.LittleEndian.PutUint16(msg[61:], uint16(len(head)+len(official)))
	return msg, nil
}

// Frame0x28 单条 0x28 mode=0x46 明文物化帧——2433 线 npc_detail_v3.go
// 分形态方言（官服建档帧逐属性定版：npc.pcapng #0/#1（2026-11-11）＋完整引导-女 /
// 入门等五份官服抓取 2,000 余帧（2026-12-21，tmp/guide9/off_*_births.txt））：
//
//	帧 = [0x28][0x46][u32 帧长-1][u32 体长][体]
//	体 = [obj u32][own u32][12×f32 变换块 posA/posB 同值＋朝向（归一到 [0,2π)）
//	     ＋速度槽][u32 标志][u16 字段数][值对]
//
//	值对序（三种形共用一条，方括号＝有值才发）：
//	  CollideRadius [Fixed] State Type=4 [Resource [Scale] RotatePara ConfigID [CantBeAttack]
//	  [Photo]] NpcType [CursorShape] [Camp] [NeedRotate] ActionSpeed=1 [AIEffect] [Master
//	  MasterObj] [NotPositive] [Level] BossLevel IDCard BornAction [WeaponName]
//	  WeaponMode [WeaponType] [TaskSubId TaskSubType] [SummonPlayer] [FixedBeHitAct]
//	  [SelfForceID] HPRatio [MPRatio] ParryRatio HitHPRatio [Character] [业报族]
//
//	带武器（WeaponName 非空）：CursorShape / MPRatio / 业报族不发，Character 在三比例
//	  之后（迟谷 Character=2）；TaskSubId 两行只给杀怪步刷出来的怪；FixedBeHitAct 照发。
//	未持武器：CursorShape 照发（特效对象 202 与 164 除外——官服不发）/ MPRatio 照发；
//	  业报族只对模板带业报列的 NPC 发（Character / KarmaLevel 有值），三比例之后；Character
//	  在族内。
//	摆放缩放（sx/sy/sz）不是 1 的：Resource 之后带 Scale，CollideRadius＝底数×缩放（官服
//	  引导箭头 40 余帧：2.45 倍 → CollideRadius 1.225）；官服开关关着＝不带。
//	Photo / BossLevel / WeaponType 来自 share 模板列（图片 / 怪物强度 / 武器类型，
//	  load_share.go 绑定），ini 模板没有；RotatePara 是摆放行 ax,ay,az 原文。
//	变换块速度槽与标志：官服静止建档 0 / 0，走着建档（巡逻）步速 / 1。
//
// 串值=[u32 含NUL][GBK+NUL]（身份串全 ASCII，GBK==原文）；整数值按
// 0x09 表条目线型定宽（byte/word/int32 分派）。
func (s Spawn) Frame0x28() []byte {
	tpl := s.Template
	body := make([]byte, 0, 360)
	body = binary.LittleEndian.AppendUint32(body, s.ObjectID)
	body = binary.LittleEndian.AppendUint32(body, s.OwnerID)
	yaw, speed, moving := s.headerTransform()
	walking := s.materialState() == "walk"
	for _, f := range []float32{s.X, s.Y, s.Z, yaw, s.X, s.Y, s.Z, yaw, speed, 0, 0, 0} {
		body = binary.LittleEndian.AppendUint32(body, math.Float32bits(f))
	}
	body = binary.LittleEndian.AppendUint32(body, moving)
	countAt := len(body)
	body = binary.LittleEndian.AppendUint16(body, 0) // count 占位

	count := 0
	putStr := func(name, val string) {
		body = binary.LittleEndian.AppendUint16(body, clientdata.MustPlayerProperty(name).Index)
		raw := append([]byte(nil), val...)
		raw = append(raw, 0)
		body = binary.LittleEndian.AppendUint32(body, uint32(len(raw)))
		body = append(body, raw...)
		count++
	}
	putFloat := func(name string, val float32) {
		body = binary.LittleEndian.AppendUint16(body, clientdata.MustPlayerProperty(name).Index)
		body = binary.LittleEndian.AppendUint32(body, math.Float32bits(val))
		count++
	}
	// putInt 按表线型定宽（byte/word/int32）——官方 0x46 样本字段宽度
	// 跟表走，硬编码宽度换表即错位。
	putInt := func(name string, val int32) {
		entry := clientdata.MustPlayerProperty(name)
		body = binary.LittleEndian.AppendUint16(body, entry.Index)
		switch entry.Type {
		case clientdata.WireByte:
			body = append(body, byte(val))
		case clientdata.WireWord:
			body = binary.LittleEndian.AppendUint16(body, uint16(val))
		default:
			body = binary.LittleEndian.AppendUint32(body, uint32(val))
		}
		count++
	}
	// tryInt 表内缺席名跳过（fork 表 AIEffect 教训：缺席名 Must 即 panic）。
	tryInt := func(name string, val int32) {
		if _, ok := clientdata.PlayerProperty(name); ok {
			putInt(name, val)
		}
	}
	// putSceneInt/putSceneWStr 按场景域首现解析——头行字段
	//（Name@178/NPCCanSelect@2445/CantShowHeadInfo@2444 等尾追段名）与
	// 玩家域末现位不同，必须走 SceneProperty。
	putSceneInt := func(name string, val int32) {
		entry := clientdata.MustSceneProperty(name)
		body = binary.LittleEndian.AppendUint16(body, entry.Index)
		switch entry.Type {
		case clientdata.WireByte:
			body = append(body, byte(val))
		case clientdata.WireWord:
			body = binary.LittleEndian.AppendUint16(body, uint16(val))
		default:
			body = binary.LittleEndian.AppendUint32(body, uint32(val))
		}
		count++
	}
	trySceneInt := func(name string, val int32) {
		if _, ok := clientdata.SceneProperty(name); ok {
			putSceneInt(name, val)
		}
	}
	putSceneWStr := func(name, val string) {
		entry := clientdata.MustSceneProperty(name)
		body = binary.LittleEndian.AppendUint16(body, entry.Index)
		units := utf16.Encode([]rune(val))
		body = binary.LittleEndian.AppendUint32(body, uint32((len(units)+1)*2))
		for _, unit := range units {
			body = binary.LittleEndian.AppendUint16(body, unit)
		}
		body = binary.LittleEndian.AppendUint16(body, 0)
		count++
	}
	// putObj 对象值（obj u32 + own u32，同 appendProp 的 WireObject）：召唤物的主人两行。
	putObj := func(name string, obj, own uint32) {
		body = binary.LittleEndian.AppendUint16(body, clientdata.MustPlayerProperty(name).Index)
		body = binary.LittleEndian.AppendUint32(body, obj)
		body = binary.LittleEndian.AppendUint32(body, own)
		count++
	}
	tplInt := func(name string) int {
		v, err := strconv.Atoi(strings.TrimSpace(tpl[name]))
		if err != nil {
			return 0
		}
		return v
	}

	// 形态判据（2433 v3 同款）：WeaponName 非空=带武器 #1 形。
	weaponName := tpl["WeaponName"]
	armed := weaponName != ""

	// 数值真值（模板列 > 战斗行 > 官方常量基线）。
	npcType := int32(14)
	if v := tplInt("NpcType"); v > 0 {
		npcType = int32(v)
	}
	// 等级：模板「级别」列优先，战斗行兜底（官服迟谷 Level=9、护院 1、杀手 20 都是模板值；
	// 战斗行里是另一套等级）。
	level := int32(0)
	if lv := tplInt("Level"); lv > 0 && lv < 256 {
		level = int32(lv)
	}
	if level == 0 && s.Combat != nil {
		if lv := s.Combat.Int("Level"); lv > 0 && lv < 256 {
			level = int32(lv)
		}
	}
	// 怪物强度（share 模板列「怪物强度」＝官服 BossLevel：迟谷 4、赵子亟 5、护院 1；ini 模板
	// 没有这一列，缺省 1）。
	bossLevel := int32(1)
	if b := tplInt("BossLevel"); b > 0 && b < 256 {
		bossLevel = int32(b)
	}
	collide := float32(0.905) // 2433 v3 兼容层基线；schema 真值界内透传
	if npcOfficialFrameOn() {
		collide = 0.5 // 官服：模板没有模型半径列的 NPC 一律 0.5（赵子亟 / 引导标记 / 城里 NPC 同值）
	}
	if c, err := strconv.ParseFloat(strings.TrimSpace(tpl["CollideRadius"]), 32); err == nil && c > 0.1 && c < 16 {
		collide = float32(c)
	}
	if s.Summon != nil {
		// 召唤物不带碰撞体：官服魅影分身建档帧没有 CollideRadius 这一行，而它就落在目标身上
		//（带着基线 0.905 等于把目标套进一个碰撞圆柱）。
		collide = 0
	}
	// 摆放缩放不是 1 的：官服在 Resource 之后带 Scale，碰撞体跟着放大（引导箭头 2.45 倍 →
	// CollideRadius 1.225）。官服开关关着＝不带（玩法侧自己补缩放帧）。
	scaled := npcOfficialFrameOn() && s.Scale != [3]float32{1, 1, 1} && s.Scale != [3]float32{}
	if scaled {
		extent := s.Scale[0]
		for _, v := range s.Scale[1:] {
			if v > extent {
				extent = v
			}
		}
		collide *= extent
	}
	resource, configID, photo := s.resourceTrio()
	// 官服「有值才发」的几列（模板列；怪物的 NotPositive 已叠上摆放层的值，monster.go）。
	positive := func(name string) int32 {
		if v := tplInt(name); v > 0 {
			return int32(v)
		}
		return 0
	}
	fixed, camp, needRotate := positive("Fixed"), positive("Camp"), positive("NeedRotate")
	notPositive, weaponType, force := positive("NotPositive"), positive("WeaponType"), positive("Force")
	character, karmaLevel := positive("Character"), positive("KarmaLevel")
	script := strings.ToLower(strings.TrimSpace(tpl["script"]))
	isBoss, isAttack := script == "bossnpc", script == "attacknpc"
	// 带势力归属的非战斗类 NPC 要带一行 CantBeAttack（见下方 SelfForceID 处的说明）。
	shield := force > 0 && !IsCombatScript(script)

	// ---- 值对序（官服建档帧逐属性定版；静态 NPC / 会跑的 AI NPC / 带武器怪三种形） ----
	putFloat("CollideRadius", collide)
	if fixed > 0 {
		tryInt("Fixed", fixed) // 固定不动标记（三种形都可能有：迟谷、赵子亟 Fixed=1）
	}
	putStr("State", s.materialState())
	putInt("Type", 4)
	if resource != "" {
		putStr("Resource", resource)
		if scaled {
			putStr("Scale", fmt.Sprintf("%.3f,%.3f,%.3f", s.Scale[0], s.Scale[1], s.Scale[2]))
		}
		// RotatePara＝摆放行 ax,ay,az 三段原文（官服 "0.0,0.953,0.0" / "0.071,0.092,-0.253"；
		// 缺省 "0.0"）。官服开关关着＝旧固定值 "0.0,1.000,0.0"（2026-11-22 那次真机 NPC 全不
		// 显示的是少了第三段的 "0.0,%.3f,"，同格式的三段串官服帧里比比皆是）。
		putStr("RotatePara", s.rotatePara())
		putStr("ConfigID", configID)
		if shield {
			putInt("CantBeAttack", 1)
		}
		// Photo：模板「图片」列有值才发（官服迟谷 icon\monster\monster065.png、杀手 …\monster555.png，
		// 赵子亟这列空 → 不发）；召唤物例外——官服魅影分身带武器也有 Photo 行。
		if photo != "" || s.Summon != nil {
			putStr("Photo", photo)
		}
	} else if shield {
		putInt("CantBeAttack", 1)
	}
	putInt("NpcType", npcType)
	if !armed && npcType != 202 && npcType != 164 {
		// #0：CursorShape=2 紧随 NpcType（鼠标形态，schema 真值优先）。特效对象（202，官服 58 帧）
		// 与 164（官服 6 帧）官服不发。
		cursor := int32(2)
		if v := tplInt("CursorShape"); v > 0 {
			cursor = int32(v)
		}
		tryInt("CursorShape", cursor)
	}
	if camp > 0 {
		tryInt("Camp", camp)
	}
	if needRotate > 0 {
		tryInt("NeedRotate", needRotate)
	}
	putFloat("ActionSpeed", 1.0)
	// AIEffect 可选行：官服只给「走着建档」的 NPC 发（巡逻中的 003006：State=run、AIEffect="nil"、
	// MPRatio 同批），静止建档的一行都没有；表里没这个名就不发（fork 表玩家域缺席——真机教训
	// 2026-11-11：Must 在缺席方言 panic 致会话静默关闭）。
	if _, ok := clientdata.PlayerProperty("AIEffect"); ok && walking {
		putStr("AIEffect", "nil")
	}
	if sum := s.Summon; sum != nil {
		// 召唤物的主人两行：官服魅影分身建档帧 ActionSpeed → Master → MasterObj → Level。
		putSceneWStr("Master", sum.Master)
		putObj("MasterObj", sum.MasterObjectID, sum.MasterOwnerID)
	}
	if notPositive > 0 {
		// 被动怪（护院 NotPositive=1 → 客户端黄名）；官服 0 不发。
		tryInt("NotPositive", notPositive)
	}
	if level > 0 {
		putInt("Level", level)
	}
	putInt("BossLevel", bossLevel)
	putStr("IDCard", "null,null,null,null,null")
	// 出生姿态：State 与 BornAction 同值（官服两包实证，见 pose.go）。
	putStr("BornAction", s.RestAction())
	if armed {
		// #1：WeaponName 在 WeaponMode 前（武器模型窄串）。
		if _, ok := clientdata.PlayerProperty("WeaponName"); ok {
			putStr("WeaponName", weaponName)
		}
	}
	weaponMode := tpl["WeaponMode"]
	if weaponMode == "" {
		weaponMode = "hand1_1"
	}
	putStr("WeaponMode", weaponMode)
	if armed && weaponType > 0 {
		tryInt("WeaponType", weaponType) // 普通怪有（护院 / 杀手 =1）；迟谷这列空、不发
	}
	if isAttack && s.TaskStep > 0 && s.TaskStepType == TaskSubTypeHunter {
		// 官服杀怪步刷出来的普通怪带这两行（护院 TaskSubId=519 / 杀手 521）；迟谷 / 韩枫这类
		// BossNpc 与引导标记不带。
		tryInt("TaskSubId", int32(s.TaskStep))
		tryInt("TaskSubType", int32(s.TaskStepType))
	}
	if sum := s.Summon; sum != nil {
		putObj("SummonPlayer", sum.MasterObjectID, sum.MasterOwnerID) // 官服序：WeaponMode → SummonPlayer → SelfForceID
	}
	if isBoss {
		// BossNpc：WeaponMode 后 FixedBeHitAct=1（迟谷 / 韩枫）；普通怪（护院 / 杀手）官服没有这一行。
		tryInt("FixedBeHitAct", 1)
	}
	if force > 0 {
		// 势力归属：模板「势力归属」列有值才发（迟谷 1、官服城里也有 999 / 1039 这种值）；此前带武器的
		// 怪一律写 999，官服护院 / 杀手这一行是没有的。
		//
		// 客户端判「能不能打」（fxgamelogic CanAttackNpc 0x12844a40）：CantBeAttack>0 不能打；script 是
		// AttackNpc 族能打；其余看目标带不带 SelfForceID——带了就查玩家 ForceRec（entergen/forcerec.go，
		// 12-21 起登录整表下发），该势力标志 0 即敌对可打。官服城里功能 NPC（WorldNpc01107、sz489 这类）
		// 也发 SelfForceID=1（表里 1|0），同一帧必另有一行说清能不能打：可切磋的带 CanQiecuo=1（按这条
		// 判据客户端可打，官服服务端怎么结算没样本），其余带 CantBeAttack（位序 ConfigID 之后，值 1 / 2）。
		// 本服只发 SelfForceID，ForceRec 表到位后这批 NPC 在客户端全变可打，而战斗体只给战斗类建
		//（fssoloworld.attackable），打了没任何结算（2026-12-22 真机：奇遇审核，模板形态同上）。
		// 切磋没做之前，非战斗类一律按不可打补 CantBeAttack=1（上方 shield）；BossNpc 是战斗类，照旧可打。
		tryInt("SelfForceID", force)
	}
	// 出生比值：召唤物带了自己的就发它的（魅影分身随主招层数），没带（0）与其余 NPC 发 100。
	hpRatio, parryRatio, hitHPRatio := int32(100), int32(100), int32(100)
	if sum := s.Summon; sum != nil {
		if sum.HPRatio > 0 {
			hpRatio = sum.HPRatio
		}
		if sum.ParryRatio > 0 {
			parryRatio = sum.ParryRatio
		}
		if sum.HitHPRatio > 0 {
			hitHPRatio = sum.HitHPRatio
		}
	}
	putInt("HPRatio", hpRatio)
	if !armed && walking {
		// MPRatio：官服跟着 AIEffect 一起，只给走着建档的 NPC 发（样本值 11）。
		mpRatio := int32(11)
		if v := tplInt("MPRatio"); v > 0 {
			mpRatio = int32(v)
		}
		tryInt("MPRatio", mpRatio)
	}
	putInt("ParryRatio", parryRatio)
	putInt("HitHPRatio", hitHPRatio)
	if armed && character > 0 {
		tryInt("Character", character) // 官服迟谷 / 韩枫三比例之后 Character=2
	}
	if !armed && (character > 0 || karmaLevel > 0) {
		// #0 尾部业报族：官服只对模板带业报列（善恶参数 / 地位评分有值）的 NPC 发（城里
		// WorldNpc09624 = 1 / 1 / 5，赵子亟这种没有列的一行都不发）。OriginPara 三段与
		// HasKarma 的数据列不在客户端树里，沿用常量；Character / KarmaLevel 取模板。
		for _, row := range []struct {
			name     string
			fallback int32
		}{
			{"HasKarma", 1}, {"Character", 1}, {"KarmaLevel", 3},
			{"OriginPara1", 7}, {"OriginPara2", 1}, {"OriginPara3", 5},
		} {
			val := row.fallback
			if v := tplInt(row.name); v > 0 {
				val = int32(v)
			}
			tryInt(row.name, val)
		}
	}
	// ---- 头行字段追加块（本仓扩展；场景域首现位）----
	// 三形态实验定案：用户客户端（外服版 fxnet2）NPC 建档/渲染只认 0x28
	//（0x0D 对 NPC 不建视觉对象），选中/头顶名字等管线字段补进 0x28 值对
	//（NPCCanSelect@2445 word=可选中、SelectState@1568 byte、
	// CantShowHeadInfo@2444、Name@178 宽串=头顶名、NpcNickName@2460 宽串）。
	// 官方基线（captures/local #2189）26 字段不含此块——曾按官方逐字段
	// 对齐删除过一轮，用户拍板撤回恢复（2026-11-22）。
	if name := tpl["Name"]; name != "" {
		putSceneWStr("Name", name)
	}
	trySceneInt("NPCCanSelect", 1) // 可选中（LastObject/选靶前提）
	selectState := int32(2)        // 模板列真值优先（2=可交互态）
	if v := tplInt("SelectState"); v > 0 {
		selectState = int32(v)
	}
	trySceneInt("SelectState", selectState)
	trySceneInt("CantShowHeadInfo", 0)
	if _, ok := clientdata.SceneProperty("NpcNickName"); ok {
		putSceneWStr("NpcNickName", "") // 头顶昵称行（空=只显名字）
	}
	// 运行时生成对象的追加段（SpawnFromTemplate）：自定义血量——客户端本地
	// 表对不上这个值，不带则血条口径错。NINEYIN_RUNTIME_EXTRAS=off 关停
	//（真机 A/B）。
	if s.MaxHP > 0 && extrasEnabled() {
		putInt("MaxHP", s.MaxHP)
		putInt("HP", s.MaxHP)
	}
	binary.LittleEndian.PutUint16(body[countAt:], uint16(count))

	frame := make([]byte, 0, len(body)+10)
	frame = append(frame, 0x28, 0x46)
	frame = binary.LittleEndian.AppendUint32(frame, uint32(len(body)+9)) // len-1
	frame = binary.LittleEndian.AppendUint32(frame, uint32(len(body)))
	return append(frame, body...)
}

// resourceTrio Resource/ConfigID/Photo 三件套：模板 Resource 直用 /
// Material 列拼 npc\world 前缀族两分支（2433 官方形）；Photo 只取模板「图片」
// 列（官服口径：列空就不发，不按资源名派生——赵子亟 worldnpc999 官服没有
// Photo，杀手的图片 monster555.png 也推不出来）；ConfigID 模板列 > 摆放 id 兜底。
func (s Spawn) resourceTrio() (resource, configID, photo string) {
	tpl := s.Template
	configID = tpl["ConfigID"]
	if r := tpl["Resource"]; r != "" {
		resource = r
		if configID == "" {
			configID = s.ConfigID
		}
		photo = tpl["Photo"]
	} else if m := tpl["Material"]; m != "" {
		resource = `npc\world` + m
		configID = m
		photo = tpl["Photo"]
	}
	if configID == "" {
		configID = s.ConfigID // 兜底摆放 id
	}
	return resource, configID, photo
}

// officialProps 0x0D 官方 16-prop 追加块（按名解析索引；宝箱/采集分族方言）。
func officialProps(s Spawn) []Prop {
	collide := clientdata.MustPlayerProperty("CollideRadius")
	openRange := clientdata.MustPlayerProperty("OpenRange")
	gatherRange := clientdata.MustPlayerProperty("GatherRange")
	state := clientdata.MustPlayerProperty("State")
	propType := clientdata.MustPlayerProperty("Type")
	resource := clientdata.MustPlayerProperty("Resource")
	configID := clientdata.MustPlayerProperty("ConfigID")
	photo := clientdata.MustPlayerProperty("Photo")
	actionSpeed := clientdata.MustPlayerProperty("ActionSpeed")
	level := clientdata.MustPlayerProperty("Level")
	bossLevel := clientdata.MustPlayerProperty("BossLevel")
	idCard := clientdata.MustPlayerProperty("IDCard")
	bornAction := clientdata.MustPlayerProperty("BornAction")
	weaponMode := clientdata.MustPlayerProperty("WeaponMode")
	hpRatio := clientdata.MustPlayerProperty("HPRatio")
	parryRatio := clientdata.MustPlayerProperty("ParryRatio")
	hitHPRatio := clientdata.MustPlayerProperty("HitHPRatio")

	tpl := s.Template
	tplInt := func(name string) int {
		v, err := strconv.Atoi(strings.TrimSpace(tpl[name]))
		if err != nil {
			return 0
		}
		return v
	}
	resourceVal, configIDVal, photoVal := s.resourceTrio()
	npcTypeVal := int32(0)
	if v := tplInt("NpcType"); v > 0 {
		npcTypeVal = int32(v)
	}
	levelVal := int32(0)
	if s.Combat != nil {
		if lv := s.Combat.Int("Level"); lv > 0 && lv < 256 {
			levelVal = int32(lv)
		}
	}
	if levelVal == 0 {
		if lv := tplInt("Level"); lv > 0 && lv < 256 {
			levelVal = int32(lv)
		}
	}
	bossLevelVal := int32(1)
	if b := tplInt("BossLevel"); b > 0 && b < 256 {
		bossLevelVal = int32(b)
	}
	collideVal := float32(0.9)
	if c, err := strconv.ParseFloat(strings.TrimSpace(tpl["CollideRadius"]), 32); err == nil && c > 0.1 && c < 16 {
		collideVal = float32(c)
	}

	boxKind := npcTypeVal == 161 || strings.HasPrefix(configIDVal, "BoxNpc")
	gatherKind := npcTypeVal == 153 || strings.HasPrefix(configIDVal, "GatherClone")

	props := make([]Prop, 0, 20)
	if !boxKind && !gatherKind {
		props = append(props, Prop{Index: collide.Index, Name: collide.Name, Value: floatVal(collideVal)})
	}
	props = append(props,
		Prop{Index: state.Index, Name: state.Name, Value: stringVal(s.materialState())},
		intProp(propType, 4), // 外服 #1777 Type=4（NPC 对象类别）
	)
	if resourceVal != "" {
		props = append(props,
			Prop{Index: resource.Index, Name: resource.Name, Value: stringVal(resourceVal)},
			Prop{Index: configID.Index, Name: configID.Name, Value: stringVal(configIDVal)},
		)
		if photoVal != "" {
			props = append(props, Prop{Index: photo.Index, Name: photo.Name, Value: stringVal(photoVal)})
		}
	}
	props = append(props, floatProp(actionSpeed, 1.0))
	if levelVal > 0 {
		props = append(props, intProp(level, levelVal))
	}
	props = append(props,
		intProp(bossLevel, bossLevelVal),
		// 外服 #1777 IDCard 五槽空身份卡。
		Prop{Index: idCard.Index, Name: idCard.Name, Value: stringVal("null,null,null,null,null")},
		Prop{Index: bornAction.Index, Name: bornAction.Name, Value: stringVal(s.RestAction())},
		Prop{Index: weaponMode.Index, Name: weaponMode.Name, Value: stringVal("hand1_1")},
		intProp(hpRatio, 100),
		intProp(parryRatio, 100),
		intProp(hitHPRatio, 100),
	)
	// 宝箱/采集族尾行=交互半径（npc.pcapng 定版 2.0/3.0）。
	if boxKind {
		props = append(props, floatProp(openRange, 2.0))
	} else if gatherKind {
		props = append(props, floatProp(gatherRange, 3.0))
	}
	return props
}

// intProp 按表线型分派整数值（byte/word/int32）。
func intProp(entry clientdata.PropertyEntry, value int32) Prop {
	switch entry.Type {
	case clientdata.WireByte:
		return Prop{Index: entry.Index, Name: entry.Name, Value: byteVal(uint8(value))}
	case clientdata.WireWord:
		return Prop{Index: entry.Index, Name: entry.Name, Value: wordVal(uint16(value))}
	default:
		return Prop{Index: entry.Index, Name: entry.Name, Value: int32Val(value)}
	}
}

func floatProp(entry clientdata.PropertyEntry, value float32) Prop {
	return Prop{Index: entry.Index, Name: entry.Name, Value: floatVal(value)}
}

// appendProp 按线型追加 [idx u16][值]。
func appendProp(msg []byte, prop Prop) []byte {
	msg = binary.LittleEndian.AppendUint16(msg, prop.Index)
	switch prop.Value.Type {
	case clientdata.WireByte:
		return append(msg, prop.Value.U8)
	case clientdata.WireWord:
		return binary.LittleEndian.AppendUint16(msg, prop.Value.U16)
	case clientdata.WireInt32:
		return binary.LittleEndian.AppendUint32(msg, uint32(prop.Value.I32))
	case clientdata.WireInt64:
		return binary.LittleEndian.AppendUint64(msg, prop.Value.U64)
	case clientdata.WireFloat32:
		return binary.LittleEndian.AppendUint32(msg, math.Float32bits(prop.Value.F32))
	case clientdata.WireString:
		msg = binary.LittleEndian.AppendUint32(msg, uint32(len(prop.Value.Text)+1))
		msg = append(msg, prop.Value.Text...)
		return append(msg, 0)
	case clientdata.WireWideString:
		units := utf16.Encode([]rune(prop.Value.Text))
		msg = binary.LittleEndian.AppendUint32(msg, uint32((len(units)+1)*2))
		for _, unit := range units {
			msg = binary.LittleEndian.AppendUint16(msg, unit)
		}
		return binary.LittleEndian.AppendUint16(msg, 0)
	case clientdata.WireObject:
		return binary.LittleEndian.AppendUint64(msg, prop.Value.U64)
	default:
		return msg
	}
}
