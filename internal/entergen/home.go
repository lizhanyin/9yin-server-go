package entergen

// home.go 家园拜访的帧族（官服「新号记录2」拜访抓包定版，2026-12-23）：
//
//	0x0B 四属性：Name 宽串「世界小场景」/ MaxVisuals=100 / ConfigID / Resource
//	本人 0x0D 带 CurHomeUID / CurHomeOwnerName / CurHomeGroup / EnterHomeType / CurHomeInOutType
//	视图 112：home_id / home_lvl / max_stay / cur_stay（建视图）；cur_stay、HomeEventMsgFlag 走 0x17
//	园内记录 goods_rec / home_log_rec / homemine_main_rec 挂在视图对象上：target 3，obj=112

import (
	"encoding/binary"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// HomeViewID 家园视图号（记录表的宿主对象号也是它）。
const HomeViewID uint16 = 112

// homeRecordTarget 记录帧 target 位：挂在视图对象上的记录（官服 #48455：14 03 70 00 …）。
const homeRecordTarget byte = 3

// 园内三张记录表（官方 0x0A 表按名取下标；缺名 panic——编码期暴露）。
func HomeRecordGoods() uint16 { return clientdata.MustRecordIndexByName("goods_rec") }
func HomeRecordLog() uint16   { return clientdata.MustRecordIndexByName("home_log_rec") }
func HomeRecordMine() uint16  { return clientdata.MustRecordIndexByName("homemine_main_rec") }

// HomeState 本人 0x0D 的家园属性（Context.Home；nil＝不在园里，不带）。
type HomeState struct {
	UID, OwnerName string
	Group          int64
	EnterType      int32 // 官服拜访样本 2
	InOutType      int32 // 1＝在园里（园外 -1）
}

func homeProps(h HomeState) []IndexedProperty {
	return []IndexedProperty{
		NamedProperty("CurHomeUID", StringValue(h.UID)),
		NamedProperty("CurHomeOwnerName", WideValue(h.OwnerName)),
		NamedProperty("CurHomeGroup", Int32Value(int32(h.Group))),
		NamedProperty("EnterHomeType", Int32Value(h.EnterType)),
		NamedProperty("CurHomeInOutType", Int32Value(h.InOutType)),
	}
}

// HomeEntrySceneFrame 0x0B 家园进场帧（四属性，#47986）。MaxVisuals 取本服世界
// 场景口径 10000 而非官服的 100：本服园内 138 个对象按全局视口物化，客户端按
// 这个值建对象池，100 会池满拒建（世界场景改 10000 的同一场真机定案）。
func HomeEntrySceneFrame(id Identity, config, resource string) ([]byte, error) {
	entry := make([]byte, 15, 96)
	entry[0] = 0x0B
	binary.LittleEndian.PutUint32(entry[1:], id.Sequence)
	binary.LittleEndian.PutUint32(entry[5:], id.ObjectID)
	binary.LittleEndian.PutUint32(entry[9:], id.OwnerID)
	binary.LittleEndian.PutUint16(entry[13:], 4)
	entry = appendProperty(entry, NamedProperty("Name", WideValue("世界小场景")))
	entry = appendProperty(entry, IndexedProperty{Index: clientdata.MustSceneProperty("MaxVisuals").Index,
		Name: "MaxVisuals", Value: WordValue(maxVisualsValue)})
	entry = appendProperty(entry, NamedProperty("ConfigID", StringValue(config)))
	entry = appendProperty(entry, NamedProperty("Resource", StringValue(resource)))
	return entry, nil
}

// HomeViewCreateFrame 0x15 建家园视图：[home_id, home_lvl, max_stay, cur_stay]（#48454，容量 1）。
func HomeViewCreateFrame(homeID, level, maxStay, curStay int32) ([]byte, error) {
	return CreateViewFrame(HomeViewID, 1, []ViewProperty{
		{Index: playerIdx("home_id"), Value: Int32Value(homeID)},
		{Index: playerIdx("home_lvl"), Value: Int32Value(level)},
		{Index: playerIdx("max_stay"), Value: Int32Value(maxStay)},
		{Index: playerIdx("cur_stay"), Value: Int32Value(curStay)},
	})
}

// HomeViewStayFrame 0x17 视图 112 的 cur_stay（官服每 6 秒 +3）。
func HomeViewStayFrame(curStay int32) ([]byte, error) {
	return ViewPropertyFrame(HomeViewID, []ViewProperty{{Index: playerIdx("cur_stay"), Value: Int32Value(curStay)}})
}

// HomeViewEventFlagFrame 0x17 视图 112 的 HomeEventMsgFlag=1（进园簇尾，#48474）。
func HomeViewEventFlagFrame() ([]byte, error) {
	return ViewPropertyFrame(HomeViewID, []ViewProperty{{Index: playerIdx("HomeEventMsgFlag"), Value: Int32Value(1)}})
}

// HomeRecordMountFrame 0x14 园内记录表的挂载帧（target 3，宿主＝视图对象 112）。
func HomeRecordMountFrame(record uint16) []byte {
	msg := make([]byte, 12)
	msg[0] = 0x14
	msg[1] = homeRecordTarget
	binary.LittleEndian.PutUint32(msg[2:], uint32(HomeViewID))
	binary.LittleEndian.PutUint16(msg[10:], record)
	return msg
}

// HomeRecordRowsFrame 0x11 视图对象上的多行整行加（target 3；官服 goods_rec 121 行一帧）。
func HomeRecordRowsFrame(record uint16, rowStart int, rows [][]RecordCell) ([]byte, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	return recordRowsFrame(homeRecordTarget, uint32(HomeViewID), 0, record, rowStart, rows)
}

// HomeRecordRowFrame 0x11 视图对象上追加一行（home_log_rec 的进园 / 用技能行）。
func HomeRecordRowFrame(record uint16, row int, cells []RecordCell) ([]byte, error) {
	return recordRowsFrame(homeRecordTarget, uint32(HomeViewID), 0, record, row, [][]RecordCell{cells})
}
