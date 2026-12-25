package fssoloworld

// mall.go 商城类三件与三条查询应答（设计：docs/combat/跨服场景本服化与商城类玩法设计书.md §六；
// 官服 新号记录6 §4.5 / §5.2 / §5.3 / §5.4）：
//
//	团购     C2S 966 [3] → m460 [1,1,总页数]；[0] → m460 [0, 已购份数, 阶梯串, 1, 当前页, 离窗尾分钟, 总页数]；
//	         [2, 物品] 买：入包行 → 币种余额 → m1 [2,'9645',物品,1] → m1 [2,'80131',价]；本期买过回 m1 [2,'80097']
//	武林商店 C2S 843 [2, 节号, 份数]：扣代价（保管箱优先）→ 入包行 → m1 [1,'sys_act_wlshop_003',物品]
//	三盟兑换 C2S 1003 [6, 序号]：扣代价 → sanmeng_exchange_rec 加行 / 逐格改 → 入包行 → m1 [2,'sys_smzb_028']
//	查询     C2S 236 [0] → m636 [0,0]；187 [2, 表单, 属性名串] → m672 [2, 表单, '名,0,0; …']；368 [5] → m1 [1,'sys_myr_001']
//
// 官服同批还有 consum_capital_limit / TodayCapitalLeave2 / CompensateItemRec / ActiveWLShopExchangeRec 四张
// 表的行与限时道具的 BeginTime 属性，本服没建模，不发。团购买的币帧官服在入包行之前，本服照购销链
// 的口径「先入包后扣款」，币帧在入包行之后。

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/exchangedata"
	"github.com/lizhanyin/9yin-server-go/internal/malldata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const (
	clientCustomGroupPurchase   int32 = 966  // GROUP_PURCHASE
	serverCustomGroupPurchase   int32 = 460  // on_custom_group_purchase
	clientCustomWLShopExchange  int32 = 843  // 武林商店（字典里没名）
	clientCustomMatchSanmeng    int32 = 1003 // MATCH_SANMENG：这里只接 [6, 序号] 兑换；报名 / 查询是二期 E
	clientCustomRoyalTreasure   int32 = 236  // ROYAL_TREASURE
	serverCustomRoyalTreasure   int32 = 636  // on_royal_treasure
	clientCustomAttributeMall   int32 = 187  // ATTRIBUTE_MALL（S2C 同号是 custom_goto，不相干）
	serverCustomAttributeMall   int32 = 672  // on_custom_attribute_mall
	clientCustomMysteriousRealm int32 = 368  // MYSTERIOUS_REALM（S2C 同号是玩法开关，不相干）
)

// 文案键：成交三条与玄机秘境是官服原键；拒单（不在购买窗 / 限次 / 代价不够）官服没抓到，将就
// 1018「没有达到…条件」。shortcut: 抓到官服的拒单键再换。
const (
	mallTipReject      = "1018"
	mallTipGroupGot    = "9645"
	mallTipGroupPaid   = "80131"
	mallTipGroupAgain  = "80097"
	mallTipWLShopGot   = "sys_act_wlshop_003"
	mallTipSanmengGot  = "sys_smzb_028"
	mallTipRealmClosed = "sys_myr_001"
)

var (
	mallMu        sync.Mutex
	mallRootTried string
	mallGroup     *malldata.GroupPurchase
	mallWLShop    map[int32]malldata.WLShopItem
	mallSanmeng   map[int32]malldata.SanmengGoods
	// mallGroupSold 团购全服已购份数（定阶梯价）与它所在的周（periodKey）。
	// shortcut: 只存内存——重启归零、价回首档；要多进程一致再落档。
	mallGroupSold, mallGroupWeek int32
)

// mallTables 商城类三张表；nil / 空的那张对应功能不受理。
type mallTables struct {
	group   *malldata.GroupPurchase
	wlshop  map[int32]malldata.WLShopItem
	sanmeng map[int32]malldata.SanmengGoods
}

// mallTablesOf 商城类三张表（chahillDataOf 同款 root 锚定缓存）：env NINEYIN_MALL_DIR 显式数据根 >
// 数据根。读不到的表留空并留痕；root 空时每次重试。
func (s *Server) mallTablesOf() mallTables {
	mallMu.Lock()
	defer mallMu.Unlock()
	root := strings.TrimSpace(os.Getenv("NINEYIN_MALL_DIR"))
	if root == "" {
		root = npcfeed.ResolveRoot()
	}
	if root != mallRootTried {
		mallRootTried, mallGroup, mallWLShop, mallSanmeng = root, nil, nil, nil
		if root != "" {
			if g, err := malldata.LoadGroupPurchase(root); err == nil {
				mallGroup = g
			} else {
				s.trace("mall: 团购表装载失败，团购不可用: %v", err)
			}
			if items, err := malldata.LoadWLShop(root); err == nil {
				mallWLShop = items
			} else {
				s.trace("mall: 武林商店表装载失败: %v", err)
			}
			if goods, err := malldata.LoadSanmeng(root); err == nil {
				mallSanmeng = goods
			} else {
				s.trace("mall: 三盟兑换表装载失败: %v", err)
			}
		}
	}
	return mallTables{mallGroup, mallWLShop, mallSanmeng}
}

// resetMallTables 清缓存与团购已购份数（测试缝；换数据根后强制重装载）。
func resetMallTables() {
	mallMu.Lock()
	mallRootTried, mallGroup, mallWLShop, mallSanmeng = "", nil, nil, nil
	mallGroupSold, mallGroupWeek = 0, 0
	mallMu.Unlock()
}

// mallNow 商城类的当前时刻（购买窗 / 周期 / 分页都按它算；测试缝）。
var mallNow = time.Now

// periodKey 限次周期标识：1 日 / 2 周 / 3 活动期 / 其余 0（不限次，标识恒 0）。标识变了，那一行的次数
// 从头数。
// shortcut: 「本期活动」没有活动日历，按周算〔推定〕——真表里带限次的类型 3 节（玄玉粉、开观券）要是
// 永不清零，换过一次的人就再也换不了；按周最多是多放几次便宜货。有了活动表再按活动期。
func periodKey(kind int32, now time.Time) int32 {
	now = now.In(time.Local)
	switch kind {
	case 1:
		return int32(now.Year()*1000 + now.YearDay())
	case 2, 3:
		monday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
		return int32(monday.Unix() / 86400)
	}
	return 0
}

// ---- 团购 ----

// handleGroupPurchase C2S 966 团购：[3] 开页、[0] 刷新进度、[2, 物品] 购买（前两种的首参客户端发 double）。
func (s *Server) handleGroupPurchase(pl *Player, message entergen.CustomInbound) {
	v := message.Values
	if len(v) < 2 {
		return
	}
	op, ok := v[1].ExactInt32()
	if !ok {
		return
	}
	g := s.mallTablesOf().group
	if g == nil {
		return
	}
	now := mallNow()
	switch op {
	case 3:
		s.activityOne(pl)(entergen.CustomMessageFrame(serverCustomGroupPurchase,
			entergen.CustomInt(1), entergen.CustomInt(1), entergen.CustomInt(int32(g.Pages))))
	case 0:
		sold, tiers := s.groupSold(g, now)
		// 第 4 位官服恒 1，含义没解，照抄。
		s.activityOne(pl)(entergen.CustomMessageFrame(serverCustomGroupPurchase, entergen.CustomInt(0), entergen.CustomInt(sold),
			entergen.CustomString(tiers), entergen.CustomInt(1), entergen.CustomInt(int32(g.PageOf(now))),
			entergen.CustomInt(int32(g.MinutesLeft(now))), entergen.CustomInt(int32(g.Pages))))
	case 2:
		if item, ok := customStringAt(message, 2); ok {
			s.groupBuy(pl, g, item, now)
		}
	}
}

// groupSold 全服已购份数与阶梯串（官服 '0;50;100;150;200;300'）；换周清零。
func (s *Server) groupSold(g *malldata.GroupPurchase, now time.Time) (int32, string) {
	mallMu.Lock()
	if week := periodKey(2, now); week != mallGroupWeek {
		mallGroupWeek, mallGroupSold = week, 0
	}
	sold := mallGroupSold
	mallMu.Unlock()
	parts := make([]string, len(g.Tiers))
	for i, r := range g.Tiers {
		parts[i] = strconv.Itoa(r)
	}
	return sold, strings.Join(parts, ";")
}

// groupBuy 团购买一件：购买窗内、本期没买过这件、付得起、放得下才成交。每人每期（购买窗所在的周）
// 每商品一次；价按全服已购份数所在的档。
func (s *Server) groupBuy(pl *Player, g *malldata.GroupPurchase, item string, now time.Time) {
	goods, ok := g.Lookup(item)
	if !ok {
		s.trace("mall: 团购没有货品 %s client=%d", item, pl.Conn1)
		return
	}
	if !g.InBuyWindow(now) {
		s.trace("mall: 团购不在购买窗，%s 不卖 client=%d", item, pl.Conn1)
		s.teamTip(pl, 2, mallTipReject)
		return
	}
	st := &pl.roleState
	week := periodKey(2, now)
	for _, bought := range st.GroupBuys {
		if bought.Item == item && bought.Period == week {
			s.teamTip(pl, 2, mallTipGroupAgain)
			return
		}
	}
	sold, _ := s.groupSold(g, now)
	price, ok := g.Price(goods, int(sold))
	if !ok || !shopCanPay(st, goods.PayType, price) {
		s.trace("mall: 团购 %s 需%s %d 现有 %d client=%d", item, shopCapitalName(goods.PayType), price,
			shopBalance(st, goods.PayType), pl.Conn1)
		s.teamTip(pl, 2, mallTipReject)
		return
	}
	if !s.grantShopItemUnits(pl, goods.Item, 1) {
		return // 满包 / 物品未知（已 trace）；不扣款
	}
	shopPay(st, goods.PayType, price)
	s.pushCapitalFrame(pl, goods.PayType)
	kept := st.GroupBuys[:0]
	for _, bought := range st.GroupBuys {
		if bought.Period == week {
			kept = append(kept, bought)
		}
	}
	st.GroupBuys = append(kept, rolestate.GroupBuy{Item: item, Period: week})
	mallMu.Lock()
	mallGroupSold++
	mallMu.Unlock()
	s.teamTip(pl, 2, mallTipGroupGot, entergen.CustomString(goods.Item), entergen.CustomInt(1))
	s.teamTip(pl, 2, mallTipGroupPaid, entergen.CustomInt64(price))
	s.sendRoleSave(pl)
	s.trace("mall: 团购 %s ×1（已购 %d 份、档价 %d %s）client=%d", item, sold, price, shopCapitalName(goods.PayType), pl.Conn1)
}

// ---- 武林商店 ----

// handleWLShopExchange C2S 843 [2, 节号, 份数]（后两参客户端发 double）：武林商店兑换。节号是
// act_wlshop_exchange.ini 的节；限次按节的兑换类型分周期。
func (s *Server) handleWLShopExchange(pl *Player, message entergen.CustomInbound) {
	v := message.Values
	if len(v) < 4 {
		return
	}
	op, okOp := v[1].ExactInt32()
	section, okSection := v[2].ExactInt32()
	count, okCount := v[3].ExactInt32()
	if !okOp || op != 2 || !okSection || !okCount || count < 1 || count > shopBuyMaxCount {
		return
	}
	item, ok := s.mallTablesOf().wlshop[section]
	if !ok {
		s.trace("mall: 武林商店没有节 %d client=%d", section, pl.Conn1)
		return
	}
	st := &pl.roleState
	period := periodKey(item.ExchangeType, mallNow())
	row := -1
	for i := range st.WLShop {
		if st.WLShop[i].Section == section {
			if st.WLShop[i].Period != period {
				st.WLShop[i].Count, st.WLShop[i].Period = 0, period // 上个周期的行：从头数
			}
			row = i
			break
		}
	}
	used := int32(0)
	if row >= 0 {
		used = st.WLShop[row].Count
	}
	if item.ExchangeCount > 0 && used+count > item.ExchangeCount {
		s.trace("mall: 武林商店节 %d 限 %d 份、本期已换 %d client=%d", section, item.ExchangeCount, used, pl.Conn1)
		s.teamTip(pl, 2, mallTipReject)
		return
	}
	if item.CostItem == "" {
		s.trace("mall: 武林商店节 %d 没写代价，白拿，拒兑 client=%d", section, pl.Conn1)
		return
	}
	if shopHave(st, item.CostItem) < int(item.CostCount)*int(count) {
		s.trace("mall: 武林商店节 %d 需 %s ×%d 现有 %d client=%d", section, item.CostItem,
			int(item.CostCount)*int(count), shopHave(st, item.CostItem), pl.Conn1)
		s.teamTip(pl, 2, mallTipReject)
		return
	}
	if !s.mallFits(pl, item.ItemID, int(count)) {
		s.teamTip(pl, 2, mallTipReject)
		return
	}
	// 官服序（7071.539）：扣代价的帧 → 入包行 → 提示（发帧顺序与下面两步的先后无关）。
	consumed, delivered, ok := s.mallDeal(pl, func() {
		s.shopConsume(pl, []exchangedata.Cost{{Item: item.CostItem, Count: item.CostCount}}, count)
	}, item.ItemID, count)
	if !ok {
		return // 发不出去：代价一分没扣（原因 grantItemUnits 已留痕）
	}
	s.sendFrames(pl, consumed)
	if row < 0 {
		st.WLShop = append(st.WLShop, rolestate.WLShopExchange{Section: section, Period: period})
		row = len(st.WLShop) - 1
	}
	st.WLShop[row].Count += count
	s.sendFrames(pl, delivered)
	s.teamTip(pl, 1, mallTipWLShopGot, entergen.CustomString(item.ItemID))
	s.sendRoleSave(pl)
	s.trace("mall: 武林商店节 %d %s ×%d ← %s ×%d client=%d", section, item.ItemID, count, item.CostItem,
		int(item.CostCount)*int(count), pl.Conn1)
}

// mallFits 发货预检（与 grantItemUnits 的闸同口径）：兑出物要在物品目录里；点数类物品进保管箱不看
// 背包；其余背包要放得下。
func (s *Server) mallFits(pl *Player, configID string, total int) bool {
	entry, ok := s.itemCatalogOf().Lookup(configID)
	if !ok {
		s.trace("mall: 兑出物 %s 无目录条目", configID)
		return false
	}
	if s.itemPointType(configID) > 0 || bagFitsUnits(&pl.roleState, configID, entry, total) {
		return true
	}
	s.trace("mall: %s ×%d 背包放不下 client=%d", configID, total, pl.Conn1)
	return false
}

// ---- 三盟兑换 ----

// handleMatchSanmeng C2S 1003：这里只接 [6, 序号] 兑换（首参客户端发 double）。报名 [0,1] / 查询 [3]
// 是二期 E（本服战场），没做。
func (s *Server) handleMatchSanmeng(pl *Player, message entergen.CustomInbound) {
	v := message.Values
	if len(v) < 3 {
		return
	}
	op, okOp := v[1].ExactInt32()
	no, okNo := v[2].ExactInt32()
	if !okOp || op != 6 || !okNo {
		return
	}
	goods, ok := s.mallTablesOf().sanmeng[no]
	if !ok {
		s.trace("mall: 三盟兑换没有序号 %d client=%d", no, pl.Conn1)
		return
	}
	st := &pl.roleState
	period := periodKey(goods.ExchangeType, mallNow())
	row := -1
	for i := range st.Sanmeng {
		if st.Sanmeng[i].No == no {
			if st.Sanmeng[i].Period != period {
				st.Sanmeng[i].Count, st.Sanmeng[i].Period = 0, period
			}
			row = i
			break
		}
	}
	if goods.Limit > 0 && row >= 0 && st.Sanmeng[row].Count >= goods.Limit {
		s.trace("mall: 三盟兑换 %d 限购 %d 已换 %d client=%d", no, goods.Limit, st.Sanmeng[row].Count, pl.Conn1)
		s.teamTip(pl, 2, mallTipReject)
		return
	}
	switch {
	case goods.CostItem != "":
		if shopHave(st, goods.CostItem) < int(goods.CostCount) {
			s.trace("mall: 三盟兑换 %d 需 %s ×%d 现有 %d client=%d", no, goods.CostItem, goods.CostCount,
				shopHave(st, goods.CostItem), pl.Conn1)
			s.teamTip(pl, 2, mallTipReject)
			return
		}
	case goods.CostCapital >= 0:
		if !shopCanPay(st, goods.CostCapital, int64(goods.CostCount)) {
			s.trace("mall: 三盟兑换 %d 需%s %d 现有 %d client=%d", no, shopCapitalName(goods.CostCapital),
				goods.CostCount, shopBalance(st, goods.CostCapital), pl.Conn1)
			s.teamTip(pl, 2, mallTipReject)
			return
		}
	default:
		s.trace("mall: 三盟兑换 %d 没写代价，白拿，拒兑 client=%d", no, pl.Conn1)
		return
	}
	if !s.mallFits(pl, goods.Item, int(goods.Count)) {
		s.teamTip(pl, 2, mallTipReject)
		return
	}
	consumed, delivered, ok := s.mallDeal(pl, func() {
		if goods.CostItem != "" {
			s.shopConsume(pl, []exchangedata.Cost{{Item: goods.CostItem, Count: goods.CostCount}}, 1)
		} else {
			shopPay(st, goods.CostCapital, int64(goods.CostCount))
			s.pushCapitalFrame(pl, goods.CostCapital)
		}
	}, goods.Item, goods.Count)
	if !ok {
		return // 发不出去：代价一分没扣
	}
	// 官服序（7405.156）：扣代价的帧 → 记录行 → 入包行 → 提示。记录行第一次换这件加一行全 0、
	// 再逐格改 c0/c1/c2；同一件再换只改 c1。
	s.sendFrames(pl, consumed)
	if row < 0 {
		st.Sanmeng = append(st.Sanmeng, rolestate.SanmengExchange{No: no, Type: goods.ExchangeType, Period: period})
		row = len(st.Sanmeng) - 1
		s.activityOne(pl)(entergen.SanmengExchangeZeroRowFrame(pl.entergenIdentity(), uint16(row)))
	}
	e := &st.Sanmeng[row]
	e.Count++
	if e.Count == 1 {
		s.sanmengGrid(pl, row, 0, no)
	}
	s.sanmengGrid(pl, row, 1, e.Count)
	if e.Count == 1 {
		s.sanmengGrid(pl, row, 2, goods.ExchangeType)
	}
	s.sendFrames(pl, delivered)
	s.teamTip(pl, 2, mallTipSanmengGot)
	s.sendRoleSave(pl)
	s.trace("mall: 三盟兑换 %d %s ×%d ← %s client=%d", no, goods.Item, goods.Count, goods.CostItem, pl.Conn1)
}

// mallDeal 一单兑换：先发货、再扣代价（consume 里做）——发货失败时代价一分没扣。两步的帧分两批暂存，
// 调用方按官服序落线路（扣代价在前），与做的先后无关。
func (s *Server) mallDeal(pl *Player, consume func(), configID string, total int32) (consumed, granted [][]byte, ok bool) {
	prevSink := pl.outSink
	defer func() { pl.outSink = prevSink }()
	pl.outSink = &granted
	ok = s.grantShopItemUnits(pl, configID, total)
	if !ok {
		return nil, nil, false
	}
	pl.outSink = &consumed
	consume()
	return consumed, granted, true
}

// sanmengGrid 三盟兑换记录行的一格（0x13）。
func (s *Server) sanmengGrid(pl *Player, row, column int, value int32) {
	id := pl.wireIdent()
	s.activityOne(pl)(entergen.RecordGridTargetFrame(0, id.objectID, id.ownerID, entergen.RecordSanmengExchange,
		uint16(row), entergen.SanmengExchangeGrid(column, value)))
}

// ---- 查询类应答（照官服空态）----

// handleRoyalTreasure C2S 236 [0]：皇库。官服三次都回 m636 [0,0]，照抄。
func (s *Server) handleRoyalTreasure(pl *Player, message entergen.CustomInbound) {
	if op, ok := customIntAt(message, 1); ok && op == 0 {
		s.activityOne(pl)(entergen.CustomMessageFrame(serverCustomRoyalTreasure, entergen.CustomInt(0), entergen.CustomInt(0)))
	}
}

// handleAttributeMall C2S 187 [2, 表单, '属性名,…']：属性商城。官服回 m672 [2, 表单, '名,0,0; …']——
// 属性名取请求里那串，值全零。
func (s *Server) handleAttributeMall(pl *Player, message entergen.CustomInbound) {
	if op, ok := customIntAt(message, 1); !ok || op != 2 {
		return
	}
	form, okForm := customStringAt(message, 2)
	props, okProps := customStringAt(message, 3)
	if !okForm || !okProps {
		return
	}
	cells := []string{}
	for _, name := range strings.Split(props, ",") {
		if name = strings.TrimSpace(name); name != "" {
			cells = append(cells, name+",0,0")
		}
	}
	s.activityOne(pl)(entergen.CustomMessageFrame(serverCustomAttributeMall, entergen.CustomInt(2),
		entergen.CustomString(form), entergen.CustomString(strings.Join(cells, "; "))))
}

// handleMysteriousRealm C2S 368 [5]：玄机秘境没开，官服回 m1 [1,'sys_myr_001']。
func (s *Server) handleMysteriousRealm(pl *Player, message entergen.CustomInbound) {
	if op, ok := customIntAt(message, 1); ok && op == 5 {
		s.teamTip(pl, 1, mallTipRealmClosed)
	}
}

// customIntAt 第 i 个参数当整数（double 编码的整数也算）。
func customIntAt(message entergen.CustomInbound, i int) (int32, bool) {
	if i >= len(message.Values) {
		return 0, false
	}
	return message.Values[i].ExactInt32()
}
