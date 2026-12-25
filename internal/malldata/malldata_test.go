package malldata

// malldata_test.go 三张表的读法与团购的页码 / 阶梯价 / 购买窗（官服样本：基准 2012-12-19，
// 2026-12-24 周四在第 3 页 / 共 4 页，已购 329 份，离窗尾 4509 分钟）。

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// writeGBK 把夹具按 GB18030 写到数据根下的相对路径（目录一并建）。
func writeGBK(t *testing.T, root, rel, text string) {
	t.Helper()
	raw, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

const groupPurchaseFixture = `[Rule]
BeginApplyWeek=2
BeginApplyHour=0
EndApplyWeek=4
EndApplyHour=0
BeginBuyWeek=4
BeginBuyHour=12
EndBuyWeek=7
EndBuyHour=24
ApplyRate=1
BaseYear=2012
BaseMonth=12
BaseDay=19
[Discount]
r=0
r=50
r=100
r=150
r=200
r=300
[Shop]
0=box_20210111tggj_fc_001|0|2|0|100000;93000;86000;80000;73000;66000
0=box_20190529tg_fc_010|0|2|17377|75000;70000;65000;60000;55000;50000
[PageCount]
Count=4
[ItemDrop]
box_20210111tggj_fc_001=item_jh_20201013_gongji_tuangou/1
`

func TestLoadGroupPurchase(t *testing.T) {
	root := t.TempDir()
	// 真表是 GBK：夹具带一行中文注释，按 GB18030 写盘。
	writeGBK(t, root, groupPurchaseFile, "// 注：团购表\n"+groupPurchaseFixture)
	g, err := LoadGroupPurchase(root)
	if err != nil {
		t.Fatal(err)
	}
	if g.Pages != 4 || g.Base.Day() != 19 || g.Base.Month() != time.December || g.Base.Year() != 2012 ||
		!reflect.DeepEqual(g.Tiers, []int{0, 50, 100, 150, 200, 300}) || len(g.Goods) != 2 {
		t.Fatalf("团购表: %+v 阶梯 %v", g, g.Tiers)
	}
	goods, ok := g.Lookup("box_20210111tggj_fc_001")
	if !ok || goods.PayType != 2 || goods.Condition != 0 || len(goods.Prices) != 6 {
		t.Fatalf("货品: %+v", goods)
	}
	// 货品与条件号。
	other, _ := g.Lookup("box_20190529tg_fc_010")
	if other == nil || other.Condition != 17377 {
		t.Fatalf("条件号: %+v", other)
	}
	// 页码：基准周第 0 页，每周换一页、循环。
	for now, want := range map[string]int{
		"2012-12-17": 0, "2012-12-23": 0, "2012-12-24": 1, "2012-12-16": 3, "2026-12-24": 3, "2026-12-28": 0,
	} {
		day, _ := time.ParseInLocation("2006-01-02", now, time.Local)
		if got := g.PageOf(day); got != want {
			t.Errorf("%s 该在第 %d 页，得 %d", now, want, got)
		}
	}
	// 阶梯价：已购份数到哪档取哪档，最后一档是底。
	for sold, want := range map[int]int64{0: 100000, 49: 100000, 50: 93000, 100: 86000, 299: 73000, 300: 66000, 329: 66000} {
		if got, ok := g.Price(goods, sold); !ok || got != want {
			t.Errorf("已购 %d 份该卖 %d，得 %d", sold, want, got)
		}
	}
	// 购买窗：周四 12:00 到周日 24:00。
	at := func(day, clock string) time.Time {
		ts, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-"+day+" "+clock, time.Local)
		return ts
	}
	for _, ts := range []time.Time{at("21", "11:59"), at("24", "11:59"), at("28", "00:00")} {
		if g.InBuyWindow(ts) || g.MinutesLeft(ts) != 0 {
			t.Errorf("%s 不在购买窗里", ts.Format("周一 15:04"))
		}
	}
	if !g.InBuyWindow(at("24", "12:00")) || g.MinutesLeft(at("24", "12:00")) != 3*24*60+12*60 {
		t.Errorf("周四 12:00 开窗、离窗尾 5040 分钟，得 %d", g.MinutesLeft(at("24", "12:00")))
	}
	if !g.InBuyWindow(at("27", "23:59")) || g.MinutesLeft(at("27", "23:59")) != 1 {
		t.Errorf("周日 23:59 还在窗里、离窗尾 1 分钟，得 %d", g.MinutesLeft(at("27", "23:59")))
	}
	if _, err := LoadGroupPurchase(filepath.Join(root, "nope")); err == nil {
		t.Fatal("表读不到该报错")
	}
}

func TestLoadWLShopAndSanmeng(t *testing.T) {
	root := t.TempDir()
	writeGBK(t, root, wlShopFile, `[100]
ItemID=box_dsdh_dazaotai001
ExpendItem=equip_duihuan_002,11
Bind=1
ExchangeType=0
ExchangeCount=
ConditionID=106646
ConditionDesc=ui_condition_106646
[105]
//ItemID=commented_out
[110]
ItemID=item_kaiguan_duihuan_001
ExpendItem=equip_duihuan_002,6
ExchangeType=3
ExchangeCount=2
ConditionID=17377
`)
	shop, err := LoadWLShop(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(shop) != 2 || shop[100] != (WLShopItem{Section: 100, ItemID: "box_dsdh_dazaotai001", CostItem: "equip_duihuan_002", CostCount: 11, ExchangeType: 0, ConditionID: 106646}) ||
		shop[110].ExchangeType != 3 || shop[110].ExchangeCount != 2 || shop[110].ConditionID != 17377 {
		t.Fatalf("武林商店: %+v", shop)
	}

	sanmeng := "\uFEFF[root]\nnodes = node1\n[node1]\nitems=2,3\n[items]\n" +
		"1=3:item_laba_battlefield:1,1:2:200000,0,0,0\n" +
		"2=3:faculty_event_fc_02_c:1,3:item_lzy_smzb_dh001:15,2,20,0\n" +
		"319=3:box_lzy_smzb_xwgz_ys:1,3:item_lzy_smzb_dh001:12,2,20,101380\n"
	path := filepath.Join(root, filepath.FromSlash(sanmengFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(sanmeng), 0o644); err != nil {
		t.Fatal(err)
	}
	goods, err := LoadSanmeng(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(goods) != 3 || goods[1] != (SanmengGoods{No: 1, Item: "item_laba_battlefield", Count: 1, CostCapital: 2, CostCount: 200000}) ||
		goods[2] != (SanmengGoods{No: 2, Item: "faculty_event_fc_02_c", Count: 1, CostItem: "item_lzy_smzb_dh001", CostCount: 15, CostCapital: -1, ExchangeType: 2, Limit: 20}) ||
		goods[319].Condition != 101380 || goods[319].Limit != 20 {
		t.Fatalf("三盟兑换: %+v", goods)
	}
	if _, err := LoadSanmeng(filepath.Join(root, "nope")); err == nil {
		t.Fatal("表读不到该报错")
	}
}
