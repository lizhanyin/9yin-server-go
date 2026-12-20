package entergen

// teamframe.go 组队官服帧族（docs\official\组队系统官服抓包定版.md：单人包＋双开包）：记录 91
// team_rec（玩家域、每队员一行）＋玩家属性块 352-360＋m29 / m395 / m396 / m681＋0x14 卸表帧。
// 列语义由客户端 lua64\define\team_rec_define.lua 定名。
//
//	team_rec 91 十三列 [8 7 1 1 1 4 7 1 1 7 7 3 3]：
//	  c0 NAME(宽) c1 SCENE c2 ISFIGHTING c3 TEAMPOSITION c4 TEAMWORK
//	  c5 ISOFFLINE(i64) c6 SIGN_STR c7 POWERLEVEL c8 CAMP c9 LEVELTITLE
//	  c10 SCHOOL c11 CHARACTERFLAG c12 CHARACTERVALUE
//	属性块：TeamID(352,i32 计数器) TeamCaptain(353,宽) TeamPickMode(354,byte
//	  0 自由/1 轮流/2 队伍/3 队长/4 需求/5 竞拍) TeamPickQuality(355,byte
//	  1 木..5 金) TeamType(358,byte 0 普通队 / 1 团队) TeamMemberCount(359,i32)
//	  TeamUniqueID(360,32 位十六进制串)

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// 组队消息路由号（客户端引擎侧 handler）。
const (
	ServerCustomRequest      int32 = 29  // 请求弹窗；16＝组队邀请 [16, w:邀请人, 队ID]
	ServerCustomTeamNotify   int32 = 395 // 队员名单 [0, (名,X,Z,HP%,MP%,SP%,buff 串)×队员] / 队伍清空 [4]
	ServerCustomTeamStatus   int32 = 396 // 队员状态 1 加入 / 2 更新 / 3 移出
	ServerCustomTeamRegister int32 = 681 // 建队/解散登记 [3|4, 渠道 4|19[, 串]]
)

var recordTeam = clientdata.MustRecordIndexByName("team_rec")

// TeamRecordIndex team_rec 官方下标（fssoloworld 推行用）。
func TeamRecordIndex() uint16 { return recordTeam }

// team_rec 列下标（客户端 team_rec_define.lua）。
const (
	TeamColScene    = 1  // SCENE（跨场景同步）
	TeamColPosition = 3  // TEAMPOSITION：客户端普通队不读它（队长认 TeamCaptain 属性），团队（TYPE_LARGE_TEAM）拿它 /10 当组号
	TeamColTeamwork = 4  // TEAMWORK（分配方式变更时写 0→1 两帧；模式 3 例外零帧）
	TeamColSign     = 6  // SIGN_STR 队标（m326）：只写在队长那一行
	TeamColPower    = 7  // POWERLEVEL
	TeamColLevelTtl = 9  // LEVELTITLE
	TeamColSchool   = 10 // SCHOOL（客户端拿它取队员头像的门派底图）
)

// NewTeamUniqueID TeamUniqueID 的 32 位十六进制串（官服样本 63009CC5…；每次
// 建队不同）。crypto/rand 16 字节大写十六进制。
func NewTeamUniqueID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000000000000000000000000000"
	}
	return strings.ToUpper(hex.EncodeToString(b[:]))
}

// TeamRecRowCells team_rec 一行 13 列的基准形（官服 m310 建队：队长一行、c3=0、c4=1，场景 /
// 称号等随后 0x13 补写）。
func TeamRecRowCells(captain string) []RecordCell {
	return []RecordCell{
		RecordString(captain), // c0 NAME（宽串列）
		RecordString(""),      // c1 SCENE
		RecordByte(0),         // c2 ISFIGHTING
		RecordByte(0),         // c3 TEAMPOSITION
		RecordByte(1),         // c4 TEAMWORK
		RecordInt64(0),        // c5 ISOFFLINE
		RecordString(""),      // c6 SIGN_STR
		RecordByte(0),         // c7 POWERLEVEL
		RecordByte(0),         // c8 CAMP
		RecordString(""),      // c9 LEVELTITLE
		RecordString(""),      // c10 SCHOOL
		RecordInt(0),          // c11 CHARACTERFLAG
		RecordInt(0),          // c12 CHARACTERVALUE
	}
}

// TeamRecDelRowFrame 0x12 删 team_rec 的某一行（队员离队）。
func TeamRecDelRowFrame(objectID, ownerID uint32, row uint16) []byte {
	return RecordDelRowTargetFrame(0, objectID, ownerID, recordTeam, row)
}

// TeamRecGridFrame 0x13 逐格写某一行。
func TeamRecGridFrame(objectID, ownerID uint32, row uint16, column int, value RecordCell) ([]byte, error) {
	return RecordGridTargetFrame(0, objectID, ownerID, recordTeam, row, RecordGridCell{Column: column, Value: value})
}

// TeamRecUnmountFrame 0x14 sub=0 记录卸载（解散/退队簇的整表清；12B 官服形）。
func TeamRecUnmountFrame(objectID, ownerID uint32) []byte {
	msg := make([]byte, 12)
	msg[0] = 0x14
	msg[1] = 0
	binary.LittleEndian.PutUint32(msg[2:], objectID)
	binary.LittleEndian.PutUint32(msg[6:], ownerID)
	binary.LittleEndian.PutUint16(msg[10:], recordTeam)
	return msg
}

// TeamPropFrame 单推一条队伍属性（TeamMemberCount / TeamPickMode / TeamCaptain / TeamType）。
func TeamPropFrame(objectID, ownerID uint32, name string, value PropertyValue) ([]byte, error) {
	return ObjectPropertyFrame(objectID, ownerID, 0, []IndexedProperty{NamedProperty(name, value)})
}

// TeamProps 建 / 入 / 清队要推的属性块取值面。TeamType<0＝不带 TeamType 帧（普通队）；
// 0＝团队清队；1＝团队。
type TeamProps struct {
	TeamID      int32
	Captain     string
	PickMode    byte
	PickQuality byte
	MemberCount int32
	UniqueID    string
	TeamType    int32
}

// TeamPropsFrames 属性块 0x10 单属性帧（官服序：TeamID / TeamCaptain / TeamPickMode /
// TeamPickQuality / [TeamType] / TeamMemberCount / TeamUniqueID）。
func TeamPropsFrames(objectID, ownerID uint32, p TeamProps) ([][]byte, error) {
	props := []IndexedProperty{
		NamedProperty("TeamID", Int32Value(p.TeamID)),
		NamedProperty("TeamCaptain", WideValue(p.Captain)),
		NamedProperty("TeamPickMode", ByteValue(p.PickMode)),
		NamedProperty("TeamPickQuality", ByteValue(p.PickQuality)),
	}
	if p.TeamType >= 0 {
		props = append(props, NamedProperty("TeamType", ByteValue(byte(p.TeamType))))
	}
	props = append(props,
		NamedProperty("TeamMemberCount", Int32Value(p.MemberCount)),
		NamedProperty("TeamUniqueID", StringValue(p.UniqueID)))
	frames := make([][]byte, 0, len(props))
	for _, prop := range props {
		frame, err := ObjectPropertyFrame(objectID, ownerID, 0, []IndexedProperty{prop})
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// TeamStatus 一名队员的状态七值（m395 名单里的一组与 m396 的键值对同口径）。
type TeamStatus struct {
	Name  string
	X, Z  float32
	HP    int
	MP    int
	SP    float32
	Buffs string
}

func statusValues(st TeamStatus) []CustomValue {
	return []CustomValue{CustomWideString(st.Name), CustomFloat32(st.X), CustomFloat32(st.Z),
		CustomInt(int32(st.HP)), CustomInt(int32(st.MP)), CustomFloat32(st.SP), CustomString(st.Buffs)}
}

// statusGroups 六个键按官服的分组（键序＝客户端 TEAM_SUB_REC_COL_*）：坐标两键一组，血 / 蓝 /
// 怒 / buff 串各一组。
func statusGroups(st TeamStatus) [][]CustomValue {
	return [][]CustomValue{
		{CustomInt(1), CustomFloat32(st.X), CustomInt(2), CustomFloat32(st.Z)},
		{CustomInt(3), CustomInt(int32(st.HP))},
		{CustomInt(4), CustomInt(int32(st.MP))},
		{CustomInt(5), CustomFloat32(st.SP)},
		{CustomInt(6), CustomString(st.Buffs)},
	}
}

// statusPairs m396 加入 / 成队那两条的键值对（六组连发）。
func statusPairs(st TeamStatus) []CustomValue {
	var pairs []CustomValue
	for _, group := range statusGroups(st) {
		pairs = append(pairs, group...)
	}
	return pairs
}

// TeamListFrame m395 [0, (名,X,Z,HP%,MP%,SP%,buff 串)×队员]：队员名单一帧带全员（官服建队
// 一人、邀请成队两人都是零值；入队时老队员带现值、新人零值）。
func TeamListFrame(members ...TeamStatus) ([]byte, error) {
	values := []CustomValue{CustomInt(0)}
	for _, m := range members {
		values = append(values, statusValues(m)...)
	}
	return CustomMessageFrame(ServerCustomTeamNotify, values...)
}

// TeamClearNotifyFrame m395 [4]（队伍清空）。
func TeamClearNotifyFrame() ([]byte, error) {
	return CustomMessageFrame(ServerCustomTeamNotify, CustomInt(4))
}

// TeamMemberJoinFrame m396 [1, 名, (1,X)(2,Z)(3,HP%)(4,MP%)(5,SP%)(6,buff 串)]：队员加入（官服
// 双开包入队簇；后来者走这条，官服从不发第二条 m395 [0,…]）。
func TeamMemberJoinFrame(st TeamStatus) ([]byte, error) {
	return CustomMessageFrame(ServerCustomTeamStatus, append([]CustomValue{CustomInt(1), CustomWideString(st.Name)}, statusPairs(st)...)...)
}

// TeamMemberLeaveFrame m396 [3, 名]：队员移出。
func TeamMemberLeaveFrame(name string) ([]byte, error) {
	return CustomMessageFrame(ServerCustomTeamStatus, CustomInt(3), CustomWideString(name))
}

// TeamStatusFrame m396 [2, 名, (1,X)(2,Z)(3,HP%)(4,MP%)(5,SP%)(6,buff 串)]——成队时建队人那条
// 带全部键值。
func TeamStatusFrame(st TeamStatus) ([]byte, error) {
	return CustomMessageFrame(ServerCustomTeamStatus, append([]CustomValue{CustomInt(2), CustomWideString(st.Name)}, statusPairs(st)...)...)
}

// TeamStatusChanges 状态更新（m396 [2]）只带变了的组，每组一帧：官服的更新帧是 [2,名,1,X,2,Z]
// 一条、[2,名,3,HP%] / [2,名,4,MP%] / [2,名,5,SP%] / [2,名,6,buff 串] 各一条，同一拍变了两组
// 就是两条帧（双开包 2403–2540 秒几百条）。返回变了的组，没变＝空。
func TeamStatusChanges(prev, cur TeamStatus) [][]CustomValue {
	var changed [][]CustomValue
	for i, group := range statusGroups(cur) {
		var changedGroup bool
		switch i {
		case 0:
			changedGroup = prev.X != cur.X || prev.Z != cur.Z
		case 1:
			changedGroup = prev.HP != cur.HP
		case 2:
			changedGroup = prev.MP != cur.MP
		case 3:
			changedGroup = prev.SP != cur.SP
		case 4:
			changedGroup = prev.Buffs != cur.Buffs
		}
		if changedGroup {
			changed = append(changed, group)
		}
	}
	return changed
}

// TeamStatusChangeFrames m396 [2, 名, 这一组键值对]，每组一帧。
func TeamStatusChangeFrames(name string, groups [][]CustomValue) ([][]byte, error) {
	frames := make([][]byte, 0, len(groups))
	for _, group := range groups {
		frame, err := CustomMessageFrame(ServerCustomTeamStatus, append([]CustomValue{CustomInt(2), CustomWideString(name)}, group...)...)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// TeamRegisterFrames m681 两条（建队 [3,4]/[3,19]、解散 [4,4]/[4,19]）。官服建队
// 各带 152 字符的 Base64 加密串（通用渠道登记，客户端不转发给聊天服；语义未定）——本服
// 发空参。
func TeamRegisterFrames(create bool) ([][]byte, error) {
	sub := int32(4)
	if create {
		sub = 3
	}
	frames := make([][]byte, 0, 2)
	for _, channel := range []int32{4, 19} {
		frame, err := CustomMessageFrame(ServerCustomTeamRegister, CustomInt(sub), CustomInt(channel))
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// TeamPickModeTip 分配方式 → m1 文案键（官服 7323/7324/7325/7326/7364；模式 4
// 无专属文案——返回空＝不发）。
func TeamPickModeTip(mode byte) string {
	switch mode {
	case 0:
		return "7323" // 自由分配
	case 1:
		return "7324" // 轮流分配
	case 2:
		return "7325" // 队伍分配
	case 3:
		return "7326" // 队长分配
	case 5:
		return "7364" // 竞拍分配
	}
	return ""
}

// TeamPickQualityTip 品质下限 → m1 文案键（1 木 7338 / 2 铁 7339 / 3 铜 7340 /
// 4 银 7341 / 5 金 7342；官服样本 2→7339、3→7340，其余按品质序推定）。
func TeamPickQualityTip(quality byte) string {
	switch quality {
	case 1:
		return "7338"
	case 2:
		return "7339"
	case 3:
		return "7340"
	case 4:
		return "7341"
	case 5:
		return "7342"
	}
	return ""
}
