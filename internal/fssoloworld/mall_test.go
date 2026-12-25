package fssoloworld

// mall_test.go 商城类（mall.go；官服 新号记录6 §4.5 / §5.2 / §5.3 / §5.4）：团购开页 / 进度 / 购买 /
// 重复买 / 换期，武林商店按周限次从保管箱扣代价，三盟兑换的记录行，三条查询应答。三张表换成夹具
// （寒鸦草当货品、凭证当代价），时钟拨到官服抓包的钟点。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// mallRule 官服 grouppurchase.ini 的 [Rule] 原样：购买窗周四 12 点 → 周日 24 点，基准 2012-12-19。
const mallRule = `[Rule]
BeginApplyWeek=2
BeginApplyHour=0
EndApplyWeek=4
EndApplyHour=0
BeginBuyWeek=4
BeginBuyHour=12
EndBuyWeek=7
EndBuyHour=24
BaseYear=2012
BaseMonth=12
BaseDay=19
`

// mallAt 本地时间里 2026-12 的某个钟点（抓包那年 12-24 是周四）。
func mallAt(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, time.Local)
}

// withMall 三张表换成夹具、时钟拨到购买窗里（周四 20:51，官服 6655 秒那条）的一个在线玩家。
func withMall(t *testing.T) *companionFixture {
	t.Helper()
	f := withCompanion(t)
	for _, id := range []string{spyHerb, spyVoucher} {
		if _, ok := f.s.itemCatalogOf().Lookup(id); !ok {
			t.Skipf("数据根的物品目录里没有 %s", id)
		}
	}
	if f.s.itemPointType(spyVoucher) <= 0 {
		t.Skip("数据根里凭证模板不带 ConvertType，保管箱用例没法跑")
	}
	root := t.TempDir()
	files := map[string]string{
		"share/rule/grouppurchase.ini": mallRule + "[Discount]\nr=0\nr=50\n[Shop]\n0=" + spyHerb + "|0|2|0|100;90\n[PageCount]\nCount=4\n",
		"share/rule/act_wlshop_exchange.ini": "[100]\nItemID=" + spyHerb + "\nExpendItem=" + spyVoucher + ",2\nExchangeType=2\nExchangeCount=3\n" +
			"[101]\nItemID=" + spyHerb + "\nExpendItem=" + spyVoucher + ",1\nExchangeType=0\nExchangeCount=\n" +
			"[102]\nItemID=" + spyHerb + "\nExchangeType=0\n" +
			"[103]\nItemID=" + spyHerb + "\nExpendItem=" + spyVoucher + ",1\nExchangeType=3\nExchangeCount=1\n",
		"share/item/item_exchange_sanmeng.ini": "[items]\n" +
			"2=3:" + spyHerb + ":1,3:" + spyVoucher + ":15,2,20,0\n" +
			"1=3:" + spyHerb + ":1,1:2:1000,0,0,0\n" +
			"5=3:" + spyHerb + ":1,3:" + spyHerb + ":3,2,2,0\n" + // 周限 2（真表限购的行都是类型 2）
			"9=3:" + spyHerb + ":1,3:" + spyVoucher + ":1,0,0,0\n" +
			"8=3:" + spyHerb + ":1,3:" + spyHerb + ":1,0,0,0\n",
	}
	for rel, text := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_MALL_DIR", root)
	resetMallTables()
	t.Cleanup(resetMallTables)
	prev := mallNow
	mallNow = func() time.Time { return mallAt(24, 20, 51) }
	t.Cleanup(func() { mallNow = prev })
	return f
}

func TestMallGroupPurchase(t *testing.T) {
	f := withMall(t)
	st := &f.pl.roleState
	st.OfficialSilver = 200
	teamSend(t, f.s, f.pl, clientCustomGroupPurchase, entergen.CustomFloat64(3)) // 开页（首参客户端发 double）
	actOrder(t, f.take(), "m460(1,1,4)")
	// 进度＝官服 6659.028 那条：周四在第 3 页、离窗尾 4509 分钟。
	teamSend(t, f.s, f.pl, clientCustomGroupPurchase, entergen.CustomFloat64(0))
	actOrder(t, f.take(), "m460(0,0,0;50,1,3,4509,4)")
	buy := func() [][]byte {
		teamSend(t, f.s, f.pl, clientCustomGroupPurchase, entergen.CustomInt(2), entergen.CustomString(spyHerb))
		return f.take()
	}
	// 购买：入包行 → 官银余额 → 获得 → 扣款（官银 −100，首档价）。
	actOrder(t, buy(), "18", propSig("CapitalType2", 100), "m1(2,9645,growitem_1,1)", "m1(2,80131,100)")
	if bagCount(st, spyHerb) != 1 || st.OfficialSilver != 100 || len(st.GroupBuys) != 1 {
		t.Fatalf("该买到 1 件、扣 100 官银：包 %d 官银 %d 记录 %+v", bagCount(st, spyHerb), st.OfficialSilver, st.GroupBuys)
	}
	// 本期再买同一件（官服 6798.550）；没这件货。
	actOrder(t, buy(), "m1(2,80097)")
	teamSend(t, f.s, f.pl, clientCustomGroupPurchase, entergen.CustomInt(2), entergen.CustomString("no_such_box"))
	if got := f.take(); st.OfficialSilver != 100 || len(got) != 0 {
		t.Fatalf("重复买 / 没货不该再扣款：%s", strings.Join(sigsOf(got), " | "))
	}
	// 已购 1 份：进度条跟着走。
	teamSend(t, f.s, f.pl, clientCustomGroupPurchase, entergen.CustomFloat64(0))
	actOrder(t, f.take(), "m460(0,1,0;50,1,3,4509,4)")
	// 周一不在购买窗；余额不够。
	mallNow = func() time.Time { return mallAt(28, 10, 0) }
	actOrder(t, buy(), "m1(2,1018)")
	mallNow = func() time.Time { return mallAt(31, 20, 51) } // 下周四：新的一期
	st.OfficialSilver = 50
	actOrder(t, buy(), "m1(2,1018)")
	// 新的一期同一件能再买，已购份数换周清零。
	st.OfficialSilver = 200
	actOrder(t, buy(), propSig("CapitalType2", 100), "m1(2,80131,100)")
	if len(st.GroupBuys) != 1 || st.GroupBuys[0].Period != periodKey(2, mallAt(31, 20, 51)) {
		t.Fatalf("旧一期的购买记录该清掉：%+v", st.GroupBuys)
	}
	teamSend(t, f.s, f.pl, clientCustomGroupPurchase, entergen.CustomFloat64(0))
	actOrder(t, f.take(), "m460(0,1,0;50,1,0,4509,4)") // 12-31 那周是第 735 周 → 第 0 页
}

// TestMallQueryReplies 皇库 / 属性商城 / 玄机秘境三条照官服空态回；属性商城的别的子码不回。
func TestMallQueryReplies(t *testing.T) {
	f := withCompanion(t)
	teamSend(t, f.s, f.pl, clientCustomRoyalTreasure, entergen.CustomInt(0))
	actOrder(t, f.take(), "m636(0,0)")
	teamSend(t, f.s, f.pl, clientCustomAttributeMall, entergen.CustomInt(2),
		entergen.CustomString(`form_stage_main\form_attribute_mall\form_attribute_shop_myr`),
		entergen.CustomString("MyrPointC, MyrPointD, MyrPointE"))
	actOrder(t, f.take(), `m672(2,form_stage_main\form_attribute_mall\form_attribute_shop_myr,MyrPointC,0,0; MyrPointD,0,0; MyrPointE,0,0)`)
	teamSend(t, f.s, f.pl, clientCustomAttributeMall, entergen.CustomInt(1), entergen.CustomFloat64(98))
	teamSend(t, f.s, f.pl, clientCustomRoyalTreasure, entergen.CustomInt(7))
	if got := f.take(); len(got) != 0 {
		t.Fatalf("属性商城 [1,98] / 皇库别的子码不该回：%s", strings.Join(sigsOf(got), " | "))
	}
	teamSend(t, f.s, f.pl, clientCustomMysteriousRealm, entergen.CustomInt(5))
	actOrder(t, f.take(), "m1(1,sys_myr_001)")
}

// TestMallWLShopExchange 武林商店 m843 [2, 节号, 份数]：代价从保管箱扣（官服 7071.539 的序：保管箱格 →
// 入包行 → 提示）；按节限次（100 周限 3 份、101 不限）；换周从头数；代价不够 / 没写的节零成交。
func TestMallWLShopExchange(t *testing.T) {
	f := withMall(t)
	st := &f.pl.roleState
	st.ItemPoints = []rolestate.ItemPoint{{ID: spyVoucher, Count: 10}}
	pointGrid := fmt.Sprintf("r13/%d/0", entergen.RecordItemPoint)
	got := "m1(1,sys_act_wlshop_003,growitem_1)"
	exchange := func(section, count int32) [][]byte {
		teamSend(t, f.s, f.pl, clientCustomWLShopExchange, entergen.CustomInt(2), entergen.CustomFloat64(float64(section)),
			entergen.CustomFloat64(float64(count)))
		return f.take()
	}
	sent := exchange(100, 2)
	actOrder(t, sent, pointGrid, "18", got)
	if g := chahillGrid(t, chahillFrame(t, sent, pointGrid)); g != "1:6" {
		t.Fatalf("保管箱该扣到 6：%s", g)
	}
	if itemPointCount(st, spyVoucher) != 6 || bagCount(st, spyHerb) != 2 ||
		len(st.WLShop) != 1 || st.WLShop[0] != (rolestate.WLShopExchange{Section: 100, Count: 2, Period: periodKey(2, mallAt(24, 20, 51))}) {
		t.Fatalf("成交不对：保管箱 %d 包 %d 记录 %+v", itemPointCount(st, spyVoucher), bagCount(st, spyHerb), st.WLShop)
	}
	// 周限 3 份：再换 2 份超限；换 1 份正好到顶；再换拒。
	actOrder(t, exchange(100, 2), "m1(2,1018)")
	actOrder(t, exchange(100, 1), pointGrid, got)
	if itemPointCount(st, spyVoucher) != 4 || st.WLShop[0].Count != 3 {
		t.Fatalf("到顶该是 3 份、保管箱 4：记录 %+v 保管箱 %d", st.WLShop, itemPointCount(st, spyVoucher))
	}
	actOrder(t, exchange(100, 1), "m1(2,1018)")
	// 不限次的那节（代价 1）：换到保管箱空为止。
	actOrder(t, exchange(101, 1), pointGrid, got)
	actOrder(t, exchange(101, 1), pointGrid, got)
	if itemPointCount(st, spyVoucher) != 2 || len(st.WLShop) != 2 || st.WLShop[1].Count != 2 {
		t.Fatalf("不限次的那节：%+v 保管箱 %d", st.WLShop, itemPointCount(st, spyVoucher))
	}
	// 代价没写的节是白拿，拒；没这个节零帧。
	if got := exchange(102, 1); len(got) != 0 {
		t.Fatalf("代价没写该零成交：%s", strings.Join(sigsOf(got), " | "))
	}
	if got := exchange(999, 1); len(got) != 0 {
		t.Fatalf("没这个节该零帧：%s", strings.Join(sigsOf(got), " | "))
	}
	// 换周：限次从头数；「本期活动」类型（没有活动日历）也按周算。
	mallNow = func() time.Time { return mallAt(31, 20, 51) }
	st.ItemPoints[0].Count = 10
	actOrder(t, exchange(100, 2), pointGrid, got)
	actOrder(t, exchange(103, 1), pointGrid, got)
	actOrder(t, exchange(103, 1), "m1(2,1018)")
	if itemPointCount(st, spyVoucher) != 5 || st.WLShop[0].Count != 2 || st.WLShop[0].Period != periodKey(2, mallAt(31, 20, 51)) {
		t.Fatalf("换周该从头数：%+v 保管箱 %d", st.WLShop, itemPointCount(st, spyVoucher))
	}
	// 代价不够（保管箱扣空、背包里也没有凭证）：拒。
	st.ItemPoints[0].Count = 0
	actOrder(t, exchange(101, 1), "m1(2,1018)")
}

// TestMallSanmengExchange 三盟兑换 m1003 [6, 序号]：序照官服 7405.156（保管箱格 → 加行全 0 → 逐格
// c0/c1/c2 → 入包行 → 提示）；同一件再换只改 c1；官银价的走余额帧；限购 2 的换两次后拒；换周从头数。
func TestMallSanmengExchange(t *testing.T) {
	f := withMall(t)
	st := &f.pl.roleState
	st.ItemPoints = []rolestate.ItemPoint{{ID: spyVoucher, Count: 20}}
	st.OfficialSilver = 5000
	herbs := bagCount(st, spyHerb)
	f.s.grantItemUnits(f.pl, spyHerb, 12, "test", func(rolestate.BagItem, string) {})
	pointGrid := fmt.Sprintf("r13/%d/0", entergen.RecordItemPoint)
	row := func(op byte, n int) string { return fmt.Sprintf("r%02X/%d/%d", op, entergen.RecordSanmengExchange, n) }
	got := "m1(2,sys_smzb_028)"
	exchange := func(no int32) [][]byte {
		teamSend(t, f.s, f.pl, clientCustomMatchSanmeng, entergen.CustomFloat64(6), entergen.CustomInt(no))
		return f.take()
	}
	week := periodKey(2, mallAt(24, 20, 51))
	sent := exchange(2)
	actOrder(t, sent, pointGrid, row(0x11, 0), row(0x13, 0), row(0x13, 0), row(0x13, 0), "18", got)
	if cells := recordRowCells(t, chahillFrame(t, sent, row(0x11, 0))); strings.Join(cells, " ") != "0 0 0" {
		t.Fatalf("新行该是全 0：%v", cells)
	}
	grids := chahillFrames(t, sent, row(0x13, 0))
	if len(grids) != 3 || chahillGrid(t, grids[0]) != "0:2" || chahillGrid(t, grids[1]) != "1:1" || chahillGrid(t, grids[2]) != "2:2" {
		t.Fatalf("逐格该是 序号 2 / 已换 1 / 类型 2")
	}
	if itemPointCount(st, spyVoucher) != 5 || bagCount(st, spyHerb) != herbs+13 ||
		len(st.Sanmeng) != 1 || st.Sanmeng[0] != (rolestate.SanmengExchange{No: 2, Count: 1, Type: 2, Period: week}) {
		t.Fatalf("成交不对：保管箱 %d 包 %d 记录 %+v", itemPointCount(st, spyVoucher), bagCount(st, spyHerb), st.Sanmeng)
	}
	// 代价不够（只剩 5 个凭证）：拒、不动。
	actOrder(t, exchange(2), "m1(2,1018)")
	// 官银价的序号 1：余额帧 → 新行（全 0 + 逐格）→ 入包行 → 提示。
	sent = exchange(1)
	actOrder(t, sent, propSig("CapitalType2", 4000), row(0x11, 1), row(0x13, 1), "18", got)
	if st.OfficialSilver != 4000 || len(st.Sanmeng) != 2 || st.Sanmeng[1].Count != 1 {
		t.Fatalf("官银价：%d 记录 %+v", st.OfficialSilver, st.Sanmeng)
	}
	// 同一件再换：只改 c1。
	sent = exchange(1)
	actOrder(t, sent, propSig("CapitalType2", 3000), row(0x13, 1), "18", got)
	if g := chahillGrid(t, chahillFrame(t, sent, row(0x13, 1))); g != "1:2" {
		t.Fatalf("再换只该改已换次数：%s", g)
	}
	// 限购 2 的序号 5（代价寒鸦草 ×3，周限）：换两次后拒，包不动。
	before := bagCount(st, spyHerb)
	actOrder(t, exchange(5), row(0x11, 2), got)
	actOrder(t, exchange(5), row(0x13, 2), got)
	actOrder(t, exchange(5), "m1(2,1018)")
	if bagCount(st, spyHerb) != before-6+2 || st.Sanmeng[2].Count != 2 {
		t.Fatalf("限购该停在 2：包 %d（原 %d）记录 %+v", bagCount(st, spyHerb), before, st.Sanmeng)
	}
	// 换周：限购从头数。
	mallNow = func() time.Time { return mallAt(31, 20, 51) }
	actOrder(t, exchange(5), row(0x13, 2), got)
	if st.Sanmeng[2].Count != 1 || st.Sanmeng[2].Period != periodKey(2, mallAt(31, 20, 51)) {
		t.Fatalf("换周该从头数：%+v", st.Sanmeng[2])
	}
	// 别的子码（报名 / 查询是二期）、没这个序号：零帧。
	teamSend(t, f.s, f.pl, clientCustomMatchSanmeng, entergen.CustomInt(3))
	if got := f.take(); len(got) != 0 {
		t.Fatalf("查询子码没做，该零帧：%s", strings.Join(sigsOf(got), " | "))
	}
	if got := exchange(7); len(got) != 0 {
		t.Fatalf("没这个序号该零帧：%s", strings.Join(sigsOf(got), " | "))
	}
	// 别的子码不动状态：记录还是三行。
	if len(st.Sanmeng) != 3 {
		t.Fatalf("记录该是三行：%+v", st.Sanmeng)
	}
}
