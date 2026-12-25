package fssoloworld

// npcmenunode.go 官服对话树里的「菜单节点」与 NPC 商店根菜单（新号三包 21 个 NPC、
// 27 个商店逐次开窗定版，docs/official/新号三包…定版 §1.1/§1.3）。
//
// 客户端 NpcConfig 的商店ID 列只有 19 个模板、且与官服对不上：15 个官服商店 NPC
// 没这一列，TreasuryNpc / NpcCloneshop_xm 的多商店在服务端对话树里。所以这里按
// 抓包逐 NPC 写死；表里没有的 NPC 才回落模板商店ID 列（npcServicesOf）。
//
// 帧序（官服）：
//
//	点 NPC        m616 [2] · m4 · m6 [节点行 84xxxxxxx] · m5 标题 · m6 商店行 ·
//	              m6 [600000000,"ui_exit"] · m7
//	选节点行     m616 [2] · m4 · m5 标题 · m6 行×N · m6 [2,"ui_return"] · m7
//	选商店行     m616 [2] · m4 · m6 [2,"ui_return"] · m7 · 0x15/0x18 视图 61
//	点「返回」    m616 [2] · 0x16 删视图 61（商店开着时）· 重发所在层的菜单
//
// 商店行功能号＝805000000+seq（seq 是 NPC 服务列里的序号：单商店 NPC 恒 0，多商店
// NPC 每店一个号）；菜单行文案键逐 NPC 照官服。

import "github.com/lizhanyin/9yin-server-go/internal/entergen"

// npcMenuNode 一个菜单节点（根菜单的「下一层」）。
type npcMenuNode struct {
	title string       // m5 标题键
	rows  []npcService // 菜单行（官服顺序）
	back  int32        // 「返回」行功能号：0 不带；2 回上一层；其它＝跳到那个节点
}

// npcMenuLevel 菜单簿记里的下级菜单层（根菜单不入层，level=nil）。
type npcMenuLevel struct {
	node   npcMenuNode
	parent *npcMenuLevel
}

func npcShopRow(funcID int32, text, shopID string) npcService {
	return npcService{mark: npcMarkShop, label: "商店", value: shopID, funcID: funcID, textID: text}
}

func npcNodeRow(node int32, text string) npcService {
	return npcService{mark: npcMarkMenuNode, label: "菜单", value: "node", funcID: node, textID: text}
}

// npcShopRoots NPC 根菜单的商店 / 节点行（接在模板其它业务列之前；菜单行序照官服）。
var npcShopRoots = map[string][]npcService{
	"cs_shejian_npc01":        {npcShopRow(805000000, "ui_buycs_shejian_npc01", "Shop_cs_shejian_01")},
	"EventNpcClone019043":     {npcShopRow(805004919, "ui_npcclonetl_talk_shop01", "Shop_xmqy_00001")}, // 另有两行对话 10000/30000（客户端台词，未接）
	"FuncNpcTianti":           {npcShopRow(805000000, "ui_buyFuncNpcTianti", "Shop_tianti_01")},
	"hd_npc_zdyl_001":         {npcShopRow(805000000, "ui_buyhd_npc_zdyl_001", "Shop_zdyl_01")},
	"hd_wyhd_001":             {npcShopRow(805000000, "ui_buyhd_wyhd_001", "shop_hd_wyhd_001")},
	"jindi_wuxue_duihuan_001": {npcShopRow(805000000, "ui_buyjindi_wuxue_duihuan_001", "Shop_xcc_001")},
	"newmp_sjh_jzdh":          {npcShopRow(805000000, "ui_buynewmp_sjh_jzdh", "shop_sjh_jz")},
	"newmp_sjh_ngdh":          {npcShopRow(805000000, "ui_buynewmp_sjh_ngdh", "shop_sjh_ng")},
	"newmp_sjh_wxdh02":        {npcShopRow(805000000, "ui_buynewmp_sjh_wxdh02", "shop_sjh_wx02")},
	"newmp_sjh_zwdh":          {npcShopRow(805000000, "ui_buynewmp_sjh_zwdh", "shop_sjh_zw")},
	"newmp_sjh_zxdh":          {npcShopRow(805000000, "ui_buynewmp_sjh_zxdh", "shop_sjh_zx")},
	"npc_gaiming":             {npcShopRow(805000000, "ui_buynpc_gaiming", "shop_20201105_fc_nxjm_001")},
	"npc_jindi_shop_001":      {npcShopRow(805000000, "ui_buynpc_jindi_shop_001", "Shop_jindi_001")},
	"npc_jindi_shop_002":      {npcShopRow(805000000, "ui_buynpc_jindi_shop_002", "Shop_jindi_002")},
	// 根行的「日月令牌商店」官服没开窗，商店号取客户端模板列。
	"npc_shop_dy_20216":       {npcNodeRow(841009890, "menu_dy_202106"), npcShopRow(805000000, "ui_buynpc_shop_dy_20216", "shop_npc_shop_dy_20216")},
	"npc_tongyong_jhngcj_man": {npcShopRow(805000000, "ui_buynpc_tongyong_jhngcj_man", "shop_jhngcj_luck_001")},
	"NpcCloneshop_fc_pjcl":    {npcShopRow(805000000, "ui_buyNpcCloneshop_fc_pjcl", "Shop_fc_pjcl_exchange01")},
	"NpcCloneshop_xm":         {npcNodeRow(841005905, "talk_npccloneshop_xm_01"), npcShopRow(805000000, "ui_buyNpcCloneshop_xm", "shop_dazaotai_01")},
	"sz466":                   {npcShopRow(805000000, "ui_buysz466", "Shop_20190501_shp_001")},
	// 根行「密宗宝库」官服没开窗，商店号取客户端模板列。
	"TreasuryNpc": {npcNodeRow(841009830, "TreasuryNpc_menu"), npcShopRow(805000000, "ui_buyTreasuryNpc", "Shop_Treasury_001")},
	"yqd_npc_002": {npcShopRow(805000000, "ui_buyyqd_npc_002", "Shop_xlg_qd")},
	// 陆学（巫墟刺探兑换）：官服根菜单「刺探商店」节点 → 「刺探道具」商店（新号记录6 §2.6）。
	"offline_xunluo_shenjihui": {npcNodeRow(841010817, "spyshop_01")},
}

// npcMenuNodes 菜单节点（键＝根菜单里那一行的功能号）。官服没开窗的商店行：ShopID
// 按店名 / 物品名对上 shop.ini 节的照写（标「推断」），对不上的不列。
var npcMenuNodes = map[int32]npcMenuNode{
	// 周逸仙：灵枢遗策等 9 个兑换商店（…006 中阶 / …007 高阶 / …010 逆脉低阶 推断；…011 逆脉中阶无对应节）。
	841005905: {title: "talk_npccloneshop_xm_02", back: 2, rows: []npcService{
		npcShopRow(805000004, "talk_npccloneshop_xm_03", "Shop_xm_exchange"),
		npcShopRow(805000005, "talk_npccloneshop_xm_04", "Shop_xmexchange_01"),
		npcShopRow(805000006, "talk_npccloneshop_xm_05", "Shop_xmexchange_02"),
		npcShopRow(805000007, "talk_npccloneshop_xm_07", "Shop_xmexchange_03"),
		npcShopRow(805000008, "talk_npccloneshop_xm_09", "Shop_xm_exchange_01"),
		npcShopRow(805000009, "talk_npccloneshop_xm_08", "shop_qygp_hddh"),
		npcShopRow(805000010, "talk_npccloneshop_xm_10", "Shop_xmexchange_06"),
		npcShopRow(805000012, "talk_npccloneshop_201904syjqjl", "Shop_201904_syjqjl_001"),
	}},
	// 生活兑换商店：「我需要兑换成材料」→ 日月令牌商店（…011）；另一行「我需要兑换成品」
	// （841009892）官服没开窗，未定版，不列。
	841009890: {title: "title_dy_202106", back: 2, rows: []npcService{npcNodeRow(841009891, "menu_dy_202106_1")}},
	841009891: {title: "title_dy_202106_1", back: 841009890, rows: []npcService{npcShopRow(805000011, "menu_dy_202106_2", "Shop_dy_20216")}},
	// 魔教宝库看守人：势力 / 江湖武学 / 江湖绝学武技兑换（…015 绝学 推断）。
	841009830: {title: "TreasuryNpc_title", back: 2, rows: []npcService{
		npcShopRow(805000013, "menu_shop_yyddg_shiliwuxue", "shop_yyddg_shiliwuxue"),
		npcShopRow(805000014, "menu_shop_yyddg_jianghuwuxue", "shop_yyddg_jianghuwuxue"),
		npcShopRow(805000015, "menu_shop_yyddg_jianghujuexue", "shop_yyddg_jianghujuexue"),
	}},
	// 巫墟刺探兑换：「刺探道具」→ 刺探商店（凭证兑换；官服 2511–2513 秒）。
	841010817: {title: "spyshop_shenjihui", back: 2, rows: []npcService{npcShopRow(805000030, "spyshop_item", "Shop_spy_sjh_dh_001")}},
}

// npcTalkTitles 根菜单标题键的例外（缺省 task_<NPC 配置号>）。
var npcTalkTitles = map[string]string{
	"EventNpcClone019043": "ui_npcclonetl_menu_01",
}

func npcTalkTitleID(configID string) string {
	if title, ok := npcTalkTitles[configID]; ok {
		return title
	}
	return "task_" + configID
}

// npcMenuNodeFrames 节点菜单帧族：m616 [2] · m4 · m5 标题 · m6 行×N · m6 [返回] · m7。
func npcMenuNodeFrames(objectID, ownerID uint32, node npcMenuNode) ([][]byte, error) {
	info, err := npcShopSingleShopInfo()
	if err != nil {
		return nil, err
	}
	out := [][]byte{info}
	add := func(frame []byte, err error) error {
		if err != nil {
			return err
		}
		out = append(out, frame)
		return nil
	}
	if err := add(entergen.CustomMessageFrame(4)); err != nil {
		return nil, err
	}
	if node.title != "" {
		if err := add(entergen.CustomMessageFrame(5, entergen.CustomString(node.title))); err != nil {
			return nil, err
		}
	}
	for _, row := range node.rows {
		if err := add(entergen.CustomMessageFrame(6, entergen.CustomInt(row.funcID), entergen.CustomString(row.textID))); err != nil {
			return nil, err
		}
	}
	if node.back != 0 {
		if err := add(entergen.CustomMessageFrame(6, entergen.CustomInt(node.back), entergen.CustomString("ui_return"))); err != nil {
			return nil, err
		}
	}
	if err := add(entergen.CustomMessageFrame(7, entergen.CustomObject(objectID, ownerID))); err != nil {
		return nil, err
	}
	return out, nil
}

// openNPCMenuNode 选节点行：下一层菜单入簿记（services 换成节点行，供后续行匹配）。
func (s *Server) openNPCMenuNode(pl *Player, menu *npcActiveMenu, nodeID int32) {
	node, ok := npcMenuNodes[nodeID]
	if !ok {
		s.trace("npc menu: 节点 %d 未定版 id=%d client=%d", nodeID, menu.objectID, pl.Conn1)
		return
	}
	frames, err := npcMenuNodeFrames(menu.objectID, menu.ownerID, node)
	if err != nil {
		s.trace("npc menu: 节点 %d 帧编码失败: %v", nodeID, err)
		return
	}
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	menu.level = &npcMenuLevel{node: node, parent: menu.level}
	menu.services = node.rows
	s.trace("npc menu: 节点 %d（%d 行）id=%d client=%d", nodeID, len(node.rows), menu.objectID, pl.Conn1)
}

// npcMenuBack 下级菜单的「返回」行：回上一层（返回行功能号不是 2 的，官服写成
// 「跳到那个节点」，如 npc_shop_dy_20216 的 841009891 → 841009890）。
func (s *Server) npcMenuBack(pl *Player, menu *npcActiveMenu) {
	target := menu.level.node.back
	menu.level = menu.level.parent
	if target != 2 {
		s.openNPCMenuNode(pl, menu, target)
		return
	}
	s.sendNPCMenuLevel(pl, menu)
}

// sendNPCMenuLevel 重发当前层的菜单（根菜单走 refreshNPCTalkMenu）。
func (s *Server) sendNPCMenuLevel(pl *Player, menu *npcActiveMenu) {
	if menu.level == nil {
		s.refreshNPCTalkMenu(pl, menu)
		return
	}
	frames, err := npcMenuNodeFrames(menu.objectID, menu.ownerID, menu.level.node)
	if err != nil {
		s.trace("npc menu: 重发菜单帧编码失败: %v", err)
		return
	}
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	menu.services = menu.level.node.rows
}
