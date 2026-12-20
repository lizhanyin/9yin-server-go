package fssoloworld

// ammostack.go 可堆叠暗器：针 / 弹丸 / 飞刀 / 飞镖 / 机括 / 毒虫 / 箭（物品表 EquipType=ShotWeapon
// 且 MaxAmount>1，498 行）。它是装备行里唯一能叠的一族——整叠穿在暗器槽 23，出一次招扣几件。
//
// 官服定版（初始账号登陆-完整引导-女，tmp/spawn59635/official_girl_s2c.raw）：
//   - 入包 #5509：装备页行 Amount=60 MaxAmount=60；
//   - 穿戴 #5549 / #5550：背包行整行删，槽 23 的装备行带 Amount=60 MaxAmount=60（同一 UniqueID）；
//   - 每次受理（被闪的那次 #6011 也算）在交手帧之后、m20 之前发 0x10 视图 1 槽 23 的 Amount=n−1
//    （#5921 / #5964 / #6011 / #6136 / #6932）。
// 没有样本：打到 0、脱下、并堆、别的暗器技每招扣几件——按「脱下帧组」「叠上限 MaxAmount」推。
//
// 扣几件是数据驱动的：招式消耗包 ConsumeItemCount（skilldata.Consume.ItemCount）。
//
// 打空后的自动填充（设置页「自动填充暗器」勾选框）：开关两处落点——C2S 272 [272, 0|1]（官服
// 完整引导-女 #1174，零应答）与 107 配置串 [33]；登录段 S2C 683 [683, 0|1] 排在 m705 前
// （更改快捷键 #79→#83、大号登陆 #134→#232、入门2 #4860→#4871），切图随 m705 同位补发。
// 打空后怎么填官服没有样本：规则取客户端文案，帧按一次普通穿戴（见 ammoAutoFill）。

import (
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// ammoStackMax 可堆叠暗器的叠上限（不是这种武器 0）：EquipType=ShotWeapon 且模板 MaxAmount>1。
// 行值 > 物品目录；行上没带 EquipType 的查目录补。
func (s *Server) ammoStackMax(configID, equipType string, rowMax int) int {
	if equipType == "" {
		if entry, ok := s.itemCatalogOf().Lookup(configID); ok {
			equipType = entry.EquipType
		}
	}
	if !strings.EqualFold(equipType, "ShotWeapon") {
		return 0
	}
	if rowMax > 1 {
		return rowMax
	}
	if entry, ok := s.itemCatalogOf().Lookup(configID); ok && entry.MaxAmount > 1 {
		return entry.MaxAmount
	}
	return 0
}

// ammoWorn 暗器槽上那叠暗器在装备表里的下标（没穿、或穿的不是一叠 -1）。
func ammoWorn(st *rolestate.RoleState) int {
	for i := range st.Equips {
		if st.Equips[i].Slot == entergen.EquipSlotShotWeapon && st.Equips[i].Amount > 0 {
			return i
		}
	}
	return -1
}

// ammoCost 这一招要从身上那叠暗器扣几件（0＝不扣）：消耗包写了件数又没点名物品的招式
// （暗器普攻 hw_normal_*、zs_hiddenwp_*、暗器套路）。点了名的（火药 / 花粉 / 任务道具）扣的是
// 背包里的东西，不在这一条上。AI 玩家是克隆档、身上那件多半只有 1 枚，不扣。
// 全目录核过（2026-12-19，17,755 招）：这类行共 87 招——暗器普攻 5、tl_hiddenwp 20、各派暗器套路
// （wx_tm_* / wx_jl_* / wx_jh_* / wx_em_*）48，其余 14 招是 NPC / 副本 / test 技，玩家放不出。
// shortcut: 不按招式族收窄，别的兵器系出现这种行再收。
func ammoCost(pl *Player, def skilldata.Definition) int {
	if pl.bot != nil || def.Consume.ItemID != "" {
		return 0
	}
	return max(def.Consume.ItemCount, 0)
}

// ammoStackLoginRepair 登录自愈（静默，帧由随后的整推带出）：包里的可堆叠暗器散行并叠、
// 挤在同一格的挨开——旧版穿戴只抽 1 枚、换装退件又落回源格，一格能攒下十几行（真机抓包
// 60112：装备页 1 格先后推 57 和 1）。
func (s *Server) ammoStackLoginRepair(pl *Player) {
	st := &pl.roleState
	before := len(st.BagItems)
	var loose []rolestate.BagItem
	kept := make([]rolestate.BagItem, 0, before)
	for _, row := range st.BagItems {
		if s.ammoStackMax(row.ConfigID, row.EquipType, row.MaxAmount) > 0 {
			loose = append(loose, row)
		} else {
			kept = append(kept, row)
		}
	}
	if len(loose) < 2 {
		return
	}
	st.BagItems = kept
	moved := 0
	for _, row := range loose {
		if bagRowIndex(st, row.ViewID, row.Slot) >= 0 {
			if free := st.FreeBagSlot(row.ViewID); free != 0 {
				row.Slot = free
				moved++
			}
		}
		s.stackOrAddBagItemRaw(pl, row)
	}
	if merged := before - len(st.BagItems); merged > 0 || moved > 0 {
		s.trace("ammo stack login: 并掉 %d 行、挪开 %d 行 client=%d", merged, moved, pl.Conn1)
	}
}

// ammoStackExhausted 暗器那叠打空（受理帧发出之后）：槽 23 的行已删，补脱下那一组帧
// （moveUnequip 同序，不入包）＋落档。
func (s *Server) ammoStackExhausted(pl *Player) {
	s.sendToClient(pl, entergen.ViewRemoveFrame(uint16(equipViewWire), uint16(entergen.EquipSlotShotWeapon)))
	s.pushEquipCanUse(pl)
	s.pushEquipAppearance(pl)
	s.pushEquipSlotModel(pl, entergen.EquipSlotShotWeapon)
	s.pushEquipPanel(pl)
	s.sendRoleSave(pl)
	s.trace("ammo stack: 暗器打空，槽 %d 删行 client=%d", entergen.EquipSlotShotWeapon, pl.Conn1)
}

// handleAutoEquipShotWeapon C2S 272 [272, 0|1]：设置页「自动填充暗器」勾选框（lua custom_sender
// custom_auto_equip_shotweapon；值有 int / double 两种线型）。官服零应答，开关在登录段由 S2C 683
// 下发（entergen/shotautofill.go）。落两处：开关字段＋个性配置串 [33]（entergen.CustomizingAutoFill）。
func (s *Server) handleAutoEquipShotWeapon(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		s.trace("auto fill shotweapon: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	flag, ok := message.Values[1].ExactInt32()
	if !ok {
		s.trace("auto fill shotweapon: 非整型参数 client=%d", pl.Conn1)
		return
	}
	pl.roleState.AutoEquipShotWeapon = flag != 0
	setCustomizingAutoFill(&pl.roleState, flag != 0)
	s.sendRoleSave(pl)
	s.trace("auto fill shotweapon: %t client=%d", flag != 0, pl.Conn1)
}

// setCustomizingAutoFill 开关写回个性配置串的 [33]（值 = 配置值 + 1）：272 是用户最新的动作，串里
// 留着旧值的话，下次进场的 705 会把勾选框带回去、读串判开关（老存档）也会读错。串没到 [33]
// （空档 / 在它之前截断）就不写，开关只记在字段上——客户端随后的那份上传会把它带上。
func setCustomizingAutoFill(st *rolestate.RoleState, on bool) {
	config := st.Customizing
	if len(config) <= 33 || config[33] == 0 {
		return
	}
	value := byte(1) // 字段表里是裸值（配置值 + 1）：官服串 #16 / #1175 这一格是 \x01 / \x02，不是 ASCII 数字
	if on {
		value = 2
	}
	st.Customizing = config[:33] + rolestate.BinaryString([]byte{value}) + config[34:]
}

// ammoAutoFill 暗器打空后的自动填充：开了开关，按背包格号取第一叠已绑的可堆叠暗器穿上（客户端
// 文案 ui_hw_auto_2「暗器完全消耗后会按背包内装备栏位顺序自动填充，未被绑定的暗器不会被自动填充」）。
// 穿上了 true——帧就是一次普通穿戴（moveEquip）；没开 / 没得填 / 穿不上（moveEquip 拒收）false，
// 调用方按打空处理。
// shortcut: 官服没有打空后填充的帧样本，填充按一次普通穿戴发，真机帧形不对再调。
func (s *Server) ammoAutoFill(pl *Player) bool {
	if !entergen.ShotWeaponAutoFillOn(pl.roleState) {
		return false
	}
	st := &pl.roleState
	pick := -1
	for i, row := range st.BagItems {
		if row.Bind == 0 || row.Amount <= 0 || s.ammoStackMax(row.ConfigID, row.EquipType, row.MaxAmount) == 0 {
			continue
		}
		if pick < 0 || row.Slot < st.BagItems[pick].Slot {
			pick = i
		}
	}
	if pick < 0 {
		return false
	}
	s.moveEquip(pl, int32(entergen.BagViewOf(st.BagItems[pick].ViewID)), int32(st.BagItems[pick].Slot), entergen.EquipSlotShotWeapon)
	return ammoWorn(st) >= 0
}
