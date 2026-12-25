package fssoloworld

// itempoint_test.go 保管箱（itempoint.go；官服 新号记录6 §4.4 / §4.5）：点数类物品经两个发放口进保管箱
// （加行 / 改格 + 两条提示）、不占背包；从保管箱扣；兑换的代价是点数类物品时按背包＋保管箱核料、
// 从保管箱扣。凭证 item_honor_school14 的模板带 ConvertType，要数据根里有它的目录条目。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestItemPointGrantAndTake(t *testing.T) {
	f := withSpy(t)
	pointRow := fmt.Sprintf("r11/%d/0", entergen.RecordItemPoint)
	pointGrid := fmt.Sprintf("r13/%d/0", entergen.RecordItemPoint)
	if !f.s.grantItemUnits(f.pl, spyVoucher, spyVoucherCount, "test", func(row rolestate.BagItem, _ string) {
		t.Fatalf("点数类物品不该进背包： %+v", row)
	}) {
		t.Fatal("转存保管箱该算发放成功")
	}
	sent := f.take()
	// 官服 2404.036：记录行 → 转存提示（第二个参数是物品号，不是中文名）；「获得」提示归发奖那条链，
	// 转存自己不发 8910。
	actOrder(t, sent, pointRow, "m1(2,sys_inc_item_point,item_honor_school14,2)")
	if actCount(sent, "m1(2,8910,@,@)") != 0 || actCount(sent, pointRow) != 1 {
		t.Fatalf("转存只该发记录行与转存提示：%s", strings.Join(sigsOf(sent), " | "))
	}
	if got := recordRowCells(t, chahillFrame(t, sent, pointRow)); strings.Join(got, " ") != "item_honor_school14 2" {
		t.Fatalf("保管箱行 = %q（官服 ['item_lzy_smzb_dh001',20] 同形）", got)
	}
	if bagCount(&f.pl.roleState, spyVoucher) != 0 || itemPointCount(&f.pl.roleState, spyVoucher) != 2 {
		t.Fatal("凭证该在保管箱里、背包里没有")
	}
	f.s.grantItemUnits(f.pl, spyVoucher, 3, "test", func(rolestate.BagItem, string) {})
	sent = f.take()
	actOrder(t, sent, pointGrid, "m1(2,sys_inc_item_point,@,3)")
	if got := chahillGrid(t, chahillFrame(t, sent, pointGrid)); got != "1:5" {
		t.Fatalf("同一种再进该改第 2 列：%s", got)
	}
	// 邮件领附件 / GM 发物那个口（grantBagItem）：也进保管箱，帧随返回值走。
	item, frames, err := f.s.grantBagItem(f.pl, spyVoucher, 7, 1)
	if err != nil || item.ConfigID != "" || len(frames) == 0 || itemPointCount(&f.pl.roleState, spyVoucher) != 12 {
		t.Fatalf("grantBagItem 该把点数类物品转存：item=%+v frames=%d err=%v 余 %d", item, len(frames), err, itemPointCount(&f.pl.roleState, spyVoucher))
	}
	if got := f.take(); actCount(got, pointRow)+actCount(got, pointGrid) != 0 {
		t.Fatalf("这一口的帧该随返回值走、不落线路：%s", strings.Join(sigsOf(got), " | "))
	}
	// 扣：够就扣、不够扣到 0、没有的 0。
	if got := f.s.itemPointTake(f.pl, spyVoucher, 10); got != 10 {
		t.Fatalf("该扣 10，得 %d", got)
	}
	actOrder(t, f.take(), pointGrid)
	if got := f.s.itemPointTake(f.pl, spyVoucher, 5); got != 2 || itemPointCount(&f.pl.roleState, spyVoucher) != 0 {
		t.Fatalf("只剩 2 该只扣 2，得 %d", got)
	}
	if f.s.itemPointTake(f.pl, "no_such_item", 1) != 0 || f.s.itemPointType(spyHerb) != 0 || f.s.itemPointType(spyVoucher) <= 0 {
		t.Fatal("没有的扣不到；寒鸦草不是点数类物品，凭证是")
	}
}

// TestItemPointExchangeCost 兑换的代价是点数类物品：按背包＋保管箱核料，从保管箱扣；不够拒兑。
func TestItemPointExchangeCost(t *testing.T) {
	if _, ok := newNpcTestServer(t).itemCatalogOf().Lookup("box_lzy_citan_01_010"); !ok {
		t.Skip("数据根的物品目录里没有 box_lzy_citan_01_010")
	}
	s := newNpcTestServer(t)
	dir := t.TempDir()
	files := map[string]string{
		"shop.ini":         "[" + exchangeTestShop + "]\nNameID=保管箱测试\nType=1\n0=box_lzy_citan_01_010,1,3,0,0,1,0,9001,0\n",
		"exchangeitem.ini": "[9001]\nItem=" + spyVoucher + ",2\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_SHOP_INI", filepath.Join(dir, "shop.ini"))
	t.Setenv("NINEYIN_EXCHANGE_INI", filepath.Join(dir, "exchangeitem.ini"))
	resetShopCachesForTest()
	t.Cleanup(resetShopCachesForTest)
	pl := exchangeTestPlayer()
	pl.roleState.ItemPoints = []rolestate.ItemPoint{{ID: spyVoucher, Count: 3}}
	frames := captureFrames(t)
	pointGrid := fmt.Sprintf("r13/%d/0", entergen.RecordItemPoint)

	s.handleShopExchange(pl, shopExchangeMsg(exchangeTestShop, 0, 1, 1))
	if itemPointCount(&pl.roleState, spyVoucher) != 1 || bagCountOf(pl, "box_lzy_citan_01_010") != 1 {
		t.Fatalf("该从保管箱扣 2 个凭证并发货：保管箱 %d 包 %d", itemPointCount(&pl.roleState, spyVoucher), bagCountOf(pl, "box_lzy_citan_01_010"))
	}
	sigs := sigsOf(*frames)
	if len(sigs) == 0 || sigs[0] != pointGrid {
		t.Fatalf("成交的第一帧该是保管箱扣料：%s", strings.Join(sigs, " | "))
	}
	*frames = nil
	s.handleShopExchange(pl, shopExchangeMsg(exchangeTestShop, 0, 1, 1)) // 只剩 1 个：拒兑
	if itemPointCount(&pl.roleState, spyVoucher) != 1 || bagCountOf(pl, "box_lzy_citan_01_010") != 1 || len(*frames) != 0 {
		t.Fatalf("不够该拒兑、零帧：保管箱 %d 包 %d 帧 %s", itemPointCount(&pl.roleState, spyVoucher),
			bagCountOf(pl, "box_lzy_citan_01_010"), strings.Join(sigsOf(*frames), " | "))
	}
}

// TestItemPointCountAndConsume 「身上有几件」连保管箱一起算（任务收集、条件、开光核料都走这两处）；
// 按物品号扣料先扣保管箱再扣背包，背包＋保管箱不够时一个不扣、零帧。
func TestItemPointCountAndConsume(t *testing.T) {
	f := withSpy(t)
	st := &f.pl.roleState
	st.ItemPoints = []rolestate.ItemPoint{{ID: spyVoucher, Count: 2}}
	st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: 3, ConfigID: spyVoucher, ItemType: 1200, ViewID: 1, Amount: 3, MaxAmount: 9999, Seq: 1})
	if taskBagCount(f.pl, spyVoucher) != 5 || stateBagCount(st, spyVoucher) != 5 || taskBagCount(f.pl, "no_such_item") != 0 {
		t.Fatalf("身上件数该是背包 3 ＋ 保管箱 2：%d / %d", taskBagCount(f.pl, spyVoucher), stateBagCount(st, spyVoucher))
	}
	pointGrid := fmt.Sprintf("r13/%d/0", entergen.RecordItemPoint)
	if !f.s.consumeItemByConfigID(f.pl, spyVoucher, 4) {
		t.Fatal("背包＋保管箱 5 件该扣得起 4")
	}
	actOrder(t, f.take(), pointGrid, "19", "18") // 先保管箱格，再背包行（清行 0x19 后重推 0x18）
	if itemPointCount(st, spyVoucher) != 0 || bagCount(st, spyVoucher) != 1 {
		t.Fatalf("该先扣光保管箱、背包剩 1：保管箱 %d 背包 %d", itemPointCount(st, spyVoucher), bagCount(st, spyVoucher))
	}
	if f.s.consumeItemByConfigID(f.pl, spyVoucher, 2) || itemPointCount(st, spyVoucher) != 0 || bagCount(st, spyVoucher) != 1 {
		t.Fatal("只剩 1 件扣不起 2：一个都不该扣")
	}
	if got := f.take(); len(got) != 0 {
		t.Fatalf("扣不起该零帧：%s", strings.Join(sigsOf(got), " | "))
	}
}
