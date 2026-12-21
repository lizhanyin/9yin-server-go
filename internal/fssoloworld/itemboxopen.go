package fssoloworld

// itemboxopen.go 礼盒开箱的官服给法（Box 族道具行）：两段式——先出到掉落箱
// 视图（80），玩家逐格拾取才入包，拾空才扣箱。
//
// 官服（资料\初始账号登陆-任务-入门3-跳过战斗引导.pcapng 2001 线 457.339 门派
// 武学箱 9 本书；资料\初始账号登陆-任务-入门.pcapng 8032 线 1175.130 / 1202.843）：
//
//	C2S 31 [2, 槽]
//	S2C m25[500,"flow_prepare","useitem_flow"] → 行 LockStatus=1 → State=stand
//	    → State=interact041 … m26 → State="" → 行 LockStatus=0 → 行 OpenBox=1
//	    → 0x15 建视图 80（容量 16）→ 0x18 × N 视图 80 的行
//	C2S 380 [槽]（全部拾取由客户端倒序连发；右键开的窗自动全部拾取）
//	S2C 0x19(80, 槽) → 0x18 背包行 → m1[2,"8910",物品,数量]
//	    背包满：m1[2,"8909"]，东西留在箱里、箱不扣（官服 459.739 七本书）
//	    拾空：末格 0x19(80, 槽) → 0x16 删视图 → 背包行 → m1 → 0x19(2, 槽) 扣箱
//
// 本仓口径（官服没样本的部分）：
//   - 窗口只有 16 格（客户端 form_droppick MAX_DROP_BOX_CAPACITY）。箱里的行超过
//     一页时，一页拾到只剩最后一格、后面还有：先把下一页推进其余空格，再摘这
//     一格——视图里始终有东西（不重建视图；官服大箱没有样本）。
//   - 箱子在拾空那一刻才扣（官服帧位）；读条没走完就断线＝没开，箱不动。
//   - 特殊行（名俊天数 / 修为 / 真气 / 碎银）不是物品、上不了视图：读条结束随
//     开箱帧直接落账（itembox.go applyBoxGrants）。
//
// 没拾完就关窗（m382 / 位移 / 出招 / 打坐 / 切图 / 下线，都走 closeCorpseLootBox；官服
// 8032 线 1206.716 m382 → 只回 0x16，1212.656 / 1518.234 重开只列剩下的 6 行、格号不变）：
// 箱子不扣。没拾的行（视图里的按格号＋续推队列里的）记在箱子行上（rolestate.BagItem.BoxRows，
// 随存档走）——开箱、每拾一格、关箱都同步，行上始终是「还剩什么」，哪一拍断了档都不丢；
// 重开不开第二次，只把这些行按原格号再列出来。剩行记在行上，所以半开的箱不并堆
//（itemarrange.go / equip.go 挪格）；拾取窗开着再右键同一只箱不重开（itemuse.go useItemOnce）。
// 开着窗把箱子丢了 / 卖了＝剩行随箱没了，留痕。
//
// NINEYIN_BOX_OPEN=direct 回到整单直接入包的旧口径（放不下整单拒收不扣件）。

import (
	"fmt"
	"os"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itembox"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// boxOpenModeEnv 开箱给法开关（缺省两段式；direct＝整单直接入包）。
const boxOpenModeEnv = "NINEYIN_BOX_OPEN"

// boxOpenDrop 这次开箱走官服两段式（缺省）。
func boxOpenDrop() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv(boxOpenModeEnv)), "direct")
}

// itemBoxSession 一次开箱（挂在 npcLootBox.item 上；那种箱 corpse 为空）。
type itemBoxSession struct {
	seq      int64               // 箱子行 Seq：拾空时按它重定位扣件、关箱时按它把剩行记回箱子上
	configID string              // 箱子 ConfigID（日志）
	view     uint16              // 箱子行的线缆视图号、行号（OpenBox 帧）
	slot     uint16              //
	queue    []rolestate.BagItem // 还没推进视图的行（窗口只有 16 格，逐页续推）
}

// newItemBoxSession 把箱子的道具行出成掉落箱的格：每格一件一槽，可堆叠物按模板行
// MaxAmount 分格（lootBoxAddItem 同口径）；行全部排在续推队列里，首屏由
// itemBoxOpenFrames 推进。不开 Lua 句柄（那是尸体箱的 HelperDropBox）。
//
// 箱子行上留着没拾的行（半开的箱，rolestate.BagItem.BoxRows）＝重开：不开第二次，
// 这些行按上次的格号回视图（没上过视图的进续推队列）——官服重开只列剩行、格号不变。
func (s *Server) newItemBoxSession(pl *Player, item rolestate.BagItem, view int32, grants []itembox.Grant) *npcLootBox {
	box := &npcLootBox{
		slots:   map[int]rolestate.BagItem{},
		viewers: map[uint64]*Player{},
		item: &itemBoxSession{
			seq: item.Seq, configID: item.ConfigID, view: uint16(view), slot: uint16(item.Slot),
		},
	}
	if left := item.BoxRows; len(left) > 0 {
		for _, row := range left {
			if row.Slot > 0 && row.Slot <= dropBoxCapacity {
				box.slots[row.Slot] = row
				box.nextSlot = max(box.nextSlot, row.Slot)
			} else {
				box.item.queue = append(box.item.queue, row)
			}
		}
		return box // 行上记的本就是「还剩什么」，不用再记
	}
	catalog := s.itemCatalogOf()
	for _, grant := range grants {
		entry, ok := catalog.Lookup(grant.Item)
		if !ok || grant.Amount <= 0 {
			continue
		}
		traits := s.itemTraitsOf(grant.Item)
		if traits.ColorLevel == 0 {
			traits.ColorLevel = entry.ColorLevel
		}
		base := rolestate.BagItem{
			ConfigID:   grant.Item,
			ItemType:   entry.ItemType,
			MaxAmount:  entry.MaxAmount,
			ViewID:     entry.ViewID,
			EquipType:  entry.EquipType,
			Photo:      entry.Photo,
			ItemTraits: traits,
		}
		s.treasureStamp(&base) // 宝物件入箱即烙权威行（拾取入包见已烙跳过重掷）
		per := grant.Amount
		// 金钱掉落物（add_money_item*）的 Amount 是铜币数额，不按 MaxAmount 拆格。
		if !isMoneyLootItem(catalog, grant.Item) && entry.MaxAmount > 0 && per > entry.MaxAmount {
			per = entry.MaxAmount
		}
		for remaining := grant.Amount; remaining > 0; {
			take := min(remaining, per)
			row := base
			row.Amount = take
			row.UID = fmt.Sprintf("box_%d_%d", item.Seq, len(box.item.queue)+1)
			box.item.queue = append(box.item.queue, row)
			remaining -= take
		}
	}
	return box
}

// boxRowsLeft 箱子里还没拾的行：视图里的按格号在前、续推队列里的在后（记回箱子行的顺序）。
func boxRowsLeft(box *npcLootBox) []rolestate.BagItem {
	rows := make([]rolestate.BagItem, 0, len(box.slots)+len(box.item.queue))
	for slot := 1; slot <= box.nextSlot; slot++ {
		if row, ok := box.slots[slot]; ok {
			rows = append(rows, row)
		}
	}
	return append(rows, box.item.queue...)
}

// syncItemBoxRows 箱子里还没拾的行记回箱子行（rolestate.BagItem.BoxRows，随存档走）：开箱、
// 每拾一格、关箱都同步，哪一拍断了档，行上留的都是「还剩什么」——重开只列这些，拾空＝空。
// ok＝箱子行还在背包（开着窗把它丢了 / 卖了就不在，剩行随箱没了）。
func (s *Server) syncItemBoxRows(pl *Player, box *npcLootBox) (left int, ok bool) {
	box.mu.Lock()
	rows := boxRowsLeft(box)
	box.mu.Unlock()
	cur := bagRowBySeq(&pl.roleState, box.item.seq)
	if cur < 0 {
		return len(rows), false
	}
	pl.roleState.BagItems[cur].BoxRows = rows
	return len(rows), true
}

// itemBoxFillPage 把续推队列里的行推进视图的空格（1..16）。keep 是先要留着的
// 那一格（本格还没摘掉——窗口不能出现空视图）；返回推进的格号（升序）。
func itemBoxFillPage(box *npcLootBox, keep int) []int {
	var filled []int
	for slot := 1; slot <= dropBoxCapacity && len(box.item.queue) > 0; slot++ {
		if slot == keep {
			continue
		}
		if _, busy := box.slots[slot]; busy {
			continue
		}
		row := box.item.queue[0]
		box.item.queue = box.item.queue[1:]
		row.Slot = slot
		box.slots[slot] = row
		box.nextSlot = max(box.nextSlot, slot)
		filled = append(filled, slot)
	}
	return filled
}

// itemViewFrames 视图 80 上一格的行帧（0x18 行 + 装备 / 宝物的 0x11）。
func (s *Server) itemViewFrames(box *npcLootBox, slots []int) [][]byte {
	var frames [][]byte
	for _, slot := range slots {
		push, err := entergen.ViewItemPushFrames(viewportDropBox, uint16(slot), box.slots[slot])
		if err != nil {
			s.trace("item box: %s 格 %d 行帧编码失败: %v", box.item.configID, slot, err)
			continue
		}
		frames = append(frames, push...)
	}
	return frames
}

// itemBoxOpenFrames 读条结束后的开箱帧（官服帧位）：行 OpenBox=1 → 0x15 建视图 80
// → 0x18 × N（视图里的行，按格号升序）。首屏的行在这里推进视图；重开回原格的行
// 已在视图里。开箱这一拍起，箱子行上记的就是「还剩什么」（syncItemBoxRows）。
func (s *Server) itemBoxOpenFrames(pl *Player, box *npcLootBox) [][]byte {
	var frames [][]byte
	if open, err := entergen.ObjectPropertyFrame(uint32(box.item.view), uint32(box.item.slot), 1,
		[]entergen.IndexedProperty{entergen.NamedProperty("OpenBox", entergen.Int32Value(1))}); err != nil {
		s.trace("item box: %s OpenBox 帧编码失败: %v", box.item.configID, err)
	} else {
		frames = append(frames, open)
	}
	if view, err := entergen.CreateViewFrame(viewportDropBox, dropBoxCapacity, nil); err != nil {
		s.trace("item box: %s 建视图帧编码失败: %v", box.item.configID, err)
	} else {
		frames = append(frames, view)
	}
	itemBoxFillPage(box, 0)
	s.syncItemBoxRows(pl, box)
	var shown []int
	for slot := 1; slot <= box.nextSlot; slot++ {
		if _, ok := box.slots[slot]; ok {
			shown = append(shown, slot)
		}
	}
	return append(frames, s.itemViewFrames(box, shown)...)
}

// attachItemBox 把开出来的箱挂到玩家身上：之前开着掉的落箱先关（它的帧先发）。
func (s *Server) attachItemBox(pl *Player, box *npcLootBox) {
	if pl.openLoot != nil {
		s.closeCorpseLootBox(pl, true)
	}
	box.mu.Lock()
	box.viewers[persistKey(pl.Conn1, pl.Conn2)] = pl
	box.mu.Unlock()
	pl.openLoot = box
	pl.openLootPos = pl.roleState.Position
	s.trace("item box: %s 开箱 %d 行（续推 %d 行）client=%d", box.item.configID, len(box.slots), len(box.item.queue), pl.Conn1)
}

// grantItemBoxRow 掉落箱的一格入包：装备（分类页 2）带着箱里烙好的词条整行落包，
// 其余叠堆或开新行。放不下一件不发、返回 false（背包不动）。返回入包帧。box 是这个
// 掉落箱出自的礼盒（箱子号）：里面卡牌道具跟着发的头发图纸按礼盒说明的张数发
// （cardhair.go）；装备页那条支路卡牌道具走不到（卡牌道具都落第 1 页），不带礼盒号。
func (s *Server) grantItemBoxRow(pl *Player, cur rolestate.BagItem, box string) ([][]byte, bool) {
	entry, has := s.itemCatalogOf().Lookup(cur.ConfigID)
	viewID := cur.ViewID
	if viewID < 1 || viewID > 4 {
		viewID = entry.ViewID
	}
	if viewID < 1 || viewID > 4 {
		viewID = 1
	}
	if viewID == 2 || !has {
		_, push, err := s.grantBagItemTraits(pl, cur.ConfigID, cur.Amount, viewID, cur.ItemTraits, func(bi *rolestate.BagItem) {
			if bi.ItemType == 0 {
				bi.ItemType = cur.ItemType
			}
			if bi.EquipType == "" {
				bi.EquipType = cur.EquipType
			}
			if bi.Photo == "" {
				bi.Photo = cur.Photo
			}
			if bi.MaxAmount == 0 {
				bi.MaxAmount = cur.MaxAmount
			}
		})
		return push, err == nil
	}
	var frames [][]byte
	ok := s.grantItemUnitsFrom(pl, cur.ConfigID, cur.Amount, "item box pickup", func(row rolestate.BagItem, _ string) {
		if push, err := entergen.BagItemPushFrames(row); err == nil {
			frames = append(frames, push...)
		}
	}, box)
	return frames, ok
}

// itemBoxMoneyFrames 金钱掉落物（add_money_item*）入账的帧：碎银属性位 + 官服
// 获得碎银提示 m1[1,"1303",数额]。
func itemBoxMoneyFrames(pl *Player, delta int64) [][]byte {
	var frames [][]byte
	b := newFrameBuilder(pl)
	b.prop("CapitalType1", entergen.Int64Value(pl.roleState.Money))
	frames = append(frames, b.frames...)
	if notice, err := entergen.TaskMoneyNotice(delta); err == nil {
		frames = append(frames, notice)
	}
	return frames
}

// itemBoxTakeRow 一格入包（金钱直接入账）；成帧与是否成功。box 同 grantItemBoxRow。
func (s *Server) itemBoxTakeRow(pl *Player, cur rolestate.BagItem, box string) ([][]byte, bool) {
	if isMoneyLootItem(s.itemCatalogOf(), cur.ConfigID) {
		pl.roleState.Money += int64(cur.Amount)
		return itemBoxMoneyFrames(pl, int64(cur.Amount)), true
	}
	return s.grantItemBoxRow(pl, cur, box)
}

// pickGotNotice 官服拾取获得提示 m1[2,"8910",configID,amount]。
func pickGotNotice(configID string, amount int) []byte {
	notice, err := entergen.CustomMessageFrame(1,
		entergen.CustomInt(2),
		entergen.CustomString("8910"),
		entergen.CustomString(configID),
		entergen.CustomInt(int32(amount)),
	)
	if err != nil {
		return nil
	}
	return notice
}

// pickItemBox C2S m380 [槽] 拾取礼盒掉落箱的一格（全部拾取由客户端倒序连发）。
//
//	还有别的格：   0x19(80, 槽) → 背包行 → m1
//	本页最后一格、后面还有：下一页的 0x18 行 → 0x19(80, 槽) → 背包行 → m1
//	全部拾完：   0x19(80, 槽) → 0x16 → 背包行 → m1 → 扣箱
//
// 背包放不下：m1[2,"8909"]，东西留在原格（官服 459.739）。
func (s *Server) pickItemBox(pl *Player, box *npcLootBox, slot int) {
	box.mu.Lock()
	cur, exists := box.slots[slot]
	if exists {
		delete(box.slots, slot)
	}
	box.mu.Unlock()
	if !exists {
		return // 空槽静默忽略（客户端全拾倒序循环会扫到已空槽）
	}
	bagFrames, ok := s.itemBoxTakeRow(pl, cur, box.item.configID)
	if !ok {
		box.mu.Lock()
		box.slots[slot] = cur
		box.mu.Unlock()
		s.trace("item box: %s 格 %d %s x%d 背包放不下 client=%d", box.item.configID, slot, cur.ConfigID, cur.Amount, pl.Conn1)
		s.sendLootBagFull(pl)
		return
	}
	var frames [][]byte
	box.mu.Lock()
	left := len(box.slots)
	more := len(box.item.queue)
	if left == 0 && more > 0 {
		// 下一页先上（这一格还占着，推进的是其余空格），窗口里始终有东西。
		frames = s.itemViewFrames(box, itemBoxFillPage(box, slot))
	}
	box.mu.Unlock()
	s.syncItemBoxRows(pl, box) // 行上记的「还剩什么」跟着走；拾空＝空（堆叠箱的余量行就此回到没开过）
	frames = append(frames, entergen.ViewRemoveFrame(viewportDropBox, uint16(slot)))
	done := left == 0 && more == 0
	if done {
		frames = append(frames, entergen.DeleteViewFrame(viewportDropBox))
	}
	frames = append(frames, bagFrames...)
	if notice := pickGotNotice(cur.ConfigID, cur.Amount); notice != nil {
		frames = append(frames, notice)
	}
	if done {
		frames = append(frames, s.consumeItemBySeq(pl, box.item.seq)...)
		pl.openLoot = nil
		box.mu.Lock()
		box.viewers = map[uint64]*Player{}
		box.mu.Unlock()
		s.trace("item box: %s 拾空 client=%d", box.item.configID, pl.Conn1)
	}
	s.sendFrames(pl, frames)
	s.sendRoleSave(pl)
}

// closeItemBox 关礼盒的掉落箱（m382 / 位移 / 出招 / 打坐 / 切图 / 下线 / 开别的箱）：只撤
// 视图，箱子不扣——没拾的行记回箱子行（syncItemBoxRows），重开只列这些（官服 8032 线
// 1206.716：m382 → 只回 0x16，箱留着）。
func (s *Server) closeItemBox(pl *Player, notify bool) {
	box := pl.openLoot
	sess := box.item
	pl.openLoot = nil
	left, ok := s.syncItemBoxRows(pl, box)
	box.mu.Lock()
	box.slots = map[int]rolestate.BagItem{}
	box.viewers = map[uint64]*Player{}
	box.mu.Unlock()

	var frames [][]byte
	if notify {
		frames = append(frames, entergen.DeleteViewFrame(viewportDropBox))
	}
	s.sendFrames(pl, frames)
	s.sendRoleSave(pl)
	switch {
	case left > 0 && ok:
		s.trace("item box: %s 关箱，剩 %d 行留在箱里 client=%d", sess.configID, left, pl.Conn1)
	case !ok:
		s.trace("item box: %s 关箱时箱子已不在背包，剩 %d 行随箱没了 client=%d", sess.configID, left, pl.Conn1)
	}
}
