package fssoloworld

// itempoint.go 保管箱（设计：docs/combat/跨服场景本服化与商城类玩法设计书.md §2.2；官服依据：
// docs/official/新号记录6与7刺探天气战三盟战果团购龙门客栈抓包定版.md §4.4 / §4.5）。
//
//	模板带 ConvertType 的点数类物品（战币 item_lzy_smzb_dh001 2642/91、工艺通券 equip_duihuan_002 1206/124、
//	门派荣誉凭证 item_honor_school14 1200/161…）入包即转存：不占背包，记在存档 ItemPoints
//	（ItemPointRec 两列 [物品号, 数量]，行号＝首次转存的先后）。真表里这样的模板有 272 个——不只是
//	凭证 / 战币，采集物（铁矿 kuangshi_* 2021、松林石 ore_* 2022、木柄 mubing1_*、树 tre_*）、布料、
//	分解料也在内：官服重登重放的 46 行里就有它们（新号记录6 173.566）。
//	  刺探交付发凭证 → rec 0x11 ItemPointRec 行46 ['item_honor_school14',2] → m1 [2,'sys_inc_item_point',物品号,2]
//	                 → 发奖那条链自己的 m1 [1,'9645',物品,2]（2404.036）
//	  开三盟奖励包   → rec 0x11 ItemPointRec 行47 ['item_lzy_smzb_dh001',20] → m1 [2,'sys_inc_item_point',物品号,20]
//	                 → 开包拾取那条链自己的 m1 [2,'8910',物品,20]（6445.086）
//	  兑换           → rec 0x13 ItemPointRec 行47 c1 39→27
//
// 两个发放口都过这里：grantItemUnitsFrom（开包 / 兑换 / 任务 / 商店 / 奖励…）与 grantBagItemTraits
// （掉落箱拾取 / 邮件领附件 / GM 发物）。转存只发保管箱行与 sys_inc_item_point；「获得」提示归各条链
// 自己（背包行走 sink，进保管箱的不走——采集在 grantGatherItem 里补）。
//
// 身上「有几件」与「扣几件」跟着分两处口径：按背包行号扣的（点右键用物、卖商店、丢、寄附件）只认背包；
// 按物品号核料 / 扣料的要连保管箱一起算，否则这些材料进了保管箱就用不上——shopHave / shopConsume
// （兑换）、taskBagCount / stateBagCount（任务收集、条件）、consumeItemByConfigID（开光、珍宝、复活药）、
// npcTaskTakeItems（任务上交）都已连上。新写按物品号扣料的地方记得走这几处。
// shortcut: 官服是先进背包再转存（视图 125 加行 → 记录行 → 存入提示 → 视图 125 删行），这里不演那两帧
// 背包行；ConvertPoint 上限不拦；保管箱的界面协议没做（客户端自己读记录表）。

import (
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// itemPointType 点数类物品的保管箱页（模板的 ConvertType；0＝不是点数类物品）。
func (s *Server) itemPointType(configID string) int {
	def, ok := s.itemCatalogOf().Definition(configID)
	if !ok {
		return 0
	}
	return def.Int("ConvertType")
}

// itemPointCount 保管箱里某件的余量。
func itemPointCount(st *rolestate.RoleState, configID string) int32 {
	for i := range st.ItemPoints {
		if strings.EqualFold(st.ItemPoints[i].ID, configID) {
			return st.ItemPoints[i].Count
		}
	}
	return 0
}

// itemPointFrames 在帧暂存里跑一遍 add（下行都收进返回值，不落线路）——发放口要把这些帧并进
// 自己的帧序时用。
func (s *Server) itemPointFrames(pl *Player, configID string, total int) [][]byte {
	var out [][]byte
	prev := pl.outSink
	pl.outSink = &out
	s.itemPointAdd(pl, configID, total)
	pl.outSink = prev
	return out
}

// itemPointAdd 进保管箱：已有这种就改第 2 列（0x13），没有就加行（0x11）；随后官服的转存提示
// （sys_inc_item_point）。
func (s *Server) itemPointAdd(pl *Player, configID string, total int) {
	st := &pl.roleState
	id := pl.wireIdent()
	for row := range st.ItemPoints {
		if !strings.EqualFold(st.ItemPoints[row].ID, configID) {
			continue
		}
		st.ItemPoints[row].Count += int32(total)
		s.activityOne(pl)(entergen.RecordGridTargetFrame(0, id.objectID, id.ownerID, entergen.RecordItemPoint,
			uint16(row), entergen.ItemPointCountGrid(st.ItemPoints[row].Count)))
		s.itemPointNotice(pl, configID, total)
		return
	}
	st.ItemPoints = append(st.ItemPoints, rolestate.ItemPoint{ID: configID, Count: int32(total)})
	s.activityOne(pl)(entergen.ItemPointRowFrame(pl.entergenIdentity(), uint16(len(st.ItemPoints)-1),
		st.ItemPoints[len(st.ItemPoints)-1]))
	s.itemPointNotice(pl, configID, total)
}

// itemPointNotice 转存提示 m1 [2,'sys_inc_item_point',物品号,n]（官服五处原帧都是这一条紧跟记录行，
// 第二个参数是物品号——和 9645 / 8910 一样由客户端自己取名字）。「获得」提示不在这里：官服那条归发奖 /
// 拾取 / 采集各自的链。
func (s *Server) itemPointNotice(pl *Player, configID string, total int) {
	s.teamTip(pl, 2, "sys_inc_item_point", entergen.CustomString(configID), entergen.CustomInt(int32(total)))
}

// itemPointTake 从保管箱扣至多 n 件（0x13 改第 2 列），返回实扣——0＝保管箱里没有。
func (s *Server) itemPointTake(pl *Player, configID string, n int32) int32 {
	st := &pl.roleState
	for row := range st.ItemPoints {
		if !strings.EqualFold(st.ItemPoints[row].ID, configID) {
			continue
		}
		take := min(st.ItemPoints[row].Count, n)
		st.ItemPoints[row].Count -= take
		id := pl.wireIdent()
		s.activityOne(pl)(entergen.RecordGridTargetFrame(0, id.objectID, id.ownerID, entergen.RecordItemPoint,
			uint16(row), entergen.ItemPointCountGrid(st.ItemPoints[row].Count)))
		return take
	}
	return 0
}
