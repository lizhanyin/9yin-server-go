package malldata

// malldata.go 商城类的三张客户端表（设计：docs/combat/跨服场景本服化与商城类玩法设计书.md §六）：
//
//	share/rule/grouppurchase.ini         团购：[Rule] 周期与基准日、[Discount] 已购份数阶梯、[Shop] 页号=物品|?|币种|条件号|阶梯价、[PageCount]
//	share/rule/act_wlshop_exchange.ini   武林商店：[节号] ItemID / ExpendItem=物品,数量 / Bind / ExchangeType / ExchangeCount / ConditionID
//	share/item/item_exchange_sanmeng.ini 三盟兑换：[items] 序号=3:物品:数量 或 1:币种:数量,3:物品:数量,类型,限购,条件号
//
// 散文件经 internal/mpq/res 读取（各数据包同款：合法 UTF-8 直通，否则 GB18030 转码）。

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	groupPurchaseFile = "share/rule/grouppurchase.ini"
	wlShopFile        = "share/rule/act_wlshop_exchange.ini"
	sanmengFile       = "share/item/item_exchange_sanmeng.ini"
)

// WeekHour 一周里的一个时刻：星期 1–7、钟点 0–24（24＝当天结束）。
type WeekHour struct {
	Weekday, Hour int
}

// iniWeekday t 的星期，按表里的记法：1 周一 … 7 周日。
func iniWeekday(t time.Time) int { return (int(t.Weekday())+6)%7 + 1 }

// after t 是不是过了这个点（星期 × 钟点，窗不跨周）。
func (w WeekHour) after(t time.Time) bool {
	return iniWeekday(t) > w.Weekday || (iniWeekday(t) == w.Weekday && t.Hour() >= w.Hour)
}

// GroupGoods 团购的一件货品（[Shop] 一行）。
type GroupGoods struct {
	Item      string
	PayType   int32 // 0 黄金 / 1 碎银 / 2 官银（与 CapitalType 同号）
	Condition int32
	Prices    []int64 // 原价;折1;…——下标＝已购份数所在的档
}

// GroupPurchase 团购表。
type GroupPurchase struct {
	BeginBuy, EndBuy WeekHour // 购买窗
	Base             time.Time
	Tiers            []int // 已购份数阶梯（升序）
	Pages            int
	Goods            []GroupGoods
}

// Goods 按物品名找货品（本地表只有第 0 页的货，不按页过滤）。
func (g *GroupPurchase) Lookup(item string) (*GroupGoods, bool) {
	for i := range g.Goods {
		if g.Goods[i].Item == item {
			return &g.Goods[i], true
		}
	}
	return nil, false
}

// Price 已购 sold 份时的价（阶梯最后一档是底）。
func (g *GroupPurchase) Price(goods *GroupGoods, sold int) (int64, bool) {
	tier := 0
	for i, r := range g.Tiers {
		if sold >= r {
			tier = i
		}
	}
	if tier >= len(goods.Prices) {
		return 0, false
	}
	return goods.Prices[tier], true
}

// PageOf now 是第几页（0 起）：基准日所在的那一周（按周一到周日算）是第 0 周，每周换一页、
// 循环。官服样本：基准 2012-12-19，2026-12-24（周四）在第 731 周 → 第 3 页、共 4 页。
func (g *GroupPurchase) PageOf(now time.Time) int {
	if g.Pages <= 1 || g.Base.IsZero() {
		return 0
	}
	week := monday(now).Sub(monday(g.Base)).Hours() / (24 * 7)
	page := int(week) % g.Pages
	if page < 0 {
		page += g.Pages
	}
	return page
}

// monday t 所在那一周的周一 0 点。
func monday(t time.Time) time.Time {
	t = t.In(time.Local)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
	return day.AddDate(0, 0, 1-iniWeekday(t))
}

// InBuyWindow 现在是不是购买窗。
func (g *GroupPurchase) InBuyWindow(now time.Time) bool {
	return g.BeginBuy.after(now) && !g.EndBuy.after(now)
}

// MinutesLeft 离购买窗结束还有几分钟（不在窗里 0）。
func (g *GroupPurchase) MinutesLeft(now time.Time) int {
	if !g.InBuyWindow(now) {
		return 0
	}
	now = now.In(time.Local)
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).
		AddDate(0, 0, g.EndBuy.Weekday-iniWeekday(now)).Add(time.Duration(g.EndBuy.Hour) * time.Hour)
	return int(end.Sub(now).Minutes() + 0.5)
}

// LoadGroupPurchase 团购表。表读不到报错。
func LoadGroupPurchase(root string) (*GroupPurchase, error) {
	raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(groupPurchaseFile)))
	if err != nil {
		return nil, fmt.Errorf("malldata: read %s: %w", groupPurchaseFile, err)
	}
	g := &GroupPurchase{Pages: 1}
	var year, month, day int
	for _, sec := range parseSections(decode(raw)) {
		switch sec.name {
		case "rule":
			for _, row := range sec.rows {
				n, _ := strconv.Atoi(row[1])
				switch row[0] {
				case "beginbuyweek":
					g.BeginBuy.Weekday = n
				case "beginbuyhour":
					g.BeginBuy.Hour = n
				case "endbuyweek":
					g.EndBuy.Weekday = n
				case "endbuyhour":
					g.EndBuy.Hour = n
				case "baseyear":
					year = n
				case "basemonth":
					month = n
				case "baseday":
					day = n
				}
			}
		case "discount":
			for _, row := range sec.rows {
				if r, err := strconv.Atoi(row[1]); err == nil {
					g.Tiers = append(g.Tiers, r)
				}
			}
		case "pagecount":
			for _, row := range sec.rows {
				if row[0] == "count" {
					if n, err := strconv.Atoi(row[1]); err == nil && n > 0 {
						g.Pages = n
					}
				}
			}
		case "shop":
			for _, row := range sec.rows {
				if _, err := strconv.Atoi(row[0]); err != nil {
					continue
				}
				f := strings.Split(row[1], "|")
				if len(f) < 5 {
					continue
				}
				goods := GroupGoods{Item: strings.TrimSpace(f[0])}
				n, _ := strconv.Atoi(strings.TrimSpace(f[2]))
				goods.PayType = int32(n)
				n, _ = strconv.Atoi(strings.TrimSpace(f[3]))
				goods.Condition = int32(n)
				for _, p := range strings.Split(f[4], ";") {
					if v, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil {
						goods.Prices = append(goods.Prices, v)
					}
				}
				g.Goods = append(g.Goods, goods)
			}
		}
	}
	sort.Ints(g.Tiers)
	if year > 0 {
		g.Base = time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.Local)
	}
	return g, nil
}

// WLShopItem 武林商店的一节（节号＝客户端 m843 发的行号）。
type WLShopItem struct {
	Section       int32
	ItemID        string
	CostItem      string // ExpendItem 的物品
	CostCount     int32
	ExchangeType  int32 // 0 不限 / 1 每天 / 2 每周 / 3 本期活动
	ExchangeCount int32 // 限换份数（空＝不限）
	ConditionID   int32
}

// SanmengGoods 三盟兑换的一行。
type SanmengGoods struct {
	No           int32
	Item         string
	Count        int32
	CostItem     string // 代价 3:物品:数量（从背包＋保管箱扣）
	CostCapital  int32  // 代价 1:币种:数量 时的币种（CapitalType 同号）；-1＝代价不是钱币
	CostCount    int32
	ExchangeType int32 // 0 不限 / 2 每周（推定）
	Limit        int32 // 限换份数（0＝不限）
	Condition    int32
}

// LoadWLShop 武林商店表，按节号。没有 ItemID 的节（空壳 / 全注释）不算。表读不到报错。
func LoadWLShop(root string) (map[int32]WLShopItem, error) {
	raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(wlShopFile)))
	if err != nil {
		return nil, fmt.Errorf("malldata: read %s: %w", wlShopFile, err)
	}
	items := map[int32]WLShopItem{}
	for _, sec := range parseSections(decode(raw)) {
		no, err := strconv.Atoi(sec.name)
		if err != nil {
			continue
		}
		item := WLShopItem{Section: int32(no)}
		for _, row := range sec.rows {
			switch row[0] {
			case "itemid":
				item.ItemID = row[1]
			case "expenditem":
				name, count, _ := strings.Cut(row[1], ",")
				item.CostItem, item.CostCount = strings.TrimSpace(name), int32(atoi(count))
			case "exchangetype":
				n, _ := strconv.Atoi(row[1])
				item.ExchangeType = int32(n)
			case "exchangecount":
				n, _ := strconv.Atoi(row[1])
				item.ExchangeCount = int32(n)
			case "conditionid":
				n, _ := strconv.Atoi(row[1])
				item.ConditionID = int32(n)
			}
		}
		if item.ItemID != "" {
			items[item.Section] = item
		}
	}
	return items, nil
}

// LoadSanmeng 三盟兑换表，按序号。表读不到报错。
func LoadSanmeng(root string) (map[int32]SanmengGoods, error) {
	raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(sanmengFile)))
	if err != nil {
		return nil, fmt.Errorf("malldata: read %s: %w", sanmengFile, err)
	}
	goods := map[int32]SanmengGoods{}
	for _, sec := range parseSections(decode(raw)) {
		if sec.name != "items" {
			continue
		}
		for _, row := range sec.rows {
			no, err := strconv.Atoi(row[0])
			f := strings.Split(row[1], ",")
			if err != nil || len(f) < 3 {
				continue
			}
			g := SanmengGoods{No: int32(no), CostCapital: -1}
			// 前两格：3:物品:数量 是道具、1:币种:数量 是钱币（真表只有「物品, 道具币」与「道具, 官银」两种搭配）。
			for _, cell := range f[:2] {
				parts := strings.Split(cell, ":")
				if len(parts) != 3 {
					continue
				}
				n, _ := strconv.Atoi(parts[2])
				switch parts[0] {
				case "3":
					if g.Item == "" {
						g.Item, g.Count = parts[1], int32(n)
					} else {
						g.CostItem, g.CostCount = parts[1], int32(n)
					}
				case "1":
					g.CostCapital, g.CostCount = int32(atoi(parts[1])), int32(n)
				}
			}
			for i, dst := range []*int32{&g.ExchangeType, &g.Limit, &g.Condition} {
				if len(f) > i+2 {
					*dst = int32(atoi(f[i+2]))
				}
			}
			goods[g.No] = g
		}
	}
	return goods, nil
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// decode 合法 UTF-8 直通，否则 GB18030 转码。
func decode(raw []byte) string {
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	return string(raw)
}

type section struct {
	name string
	rows [][2]string // 键（小写）＝值
}

// parseSections INI 方言：[节] 与 key=value（值不改大小写）。不在任何节里的行丢弃。
func parseSections(text string) []section {
	var out []section
	current := -1
	for line := range splitLines(strings.TrimPrefix(text, "\uFEFF")) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if end := strings.IndexByte(line, ']'); end > 1 {
				out = append(out, section{name: strings.ToLower(strings.TrimSpace(line[1:end]))})
				current = len(out) - 1
				continue
			}
			current = -1
			continue
		}
		if current < 0 {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		out[current].rows = append(out[current].rows, [2]string{strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)})
	}
	return out
}

// splitLines 按行迭代（\r\n/\n）。
func splitLines(s string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for len(s) > 0 {
			i := strings.IndexByte(s, '\n')
			var line string
			if i < 0 {
				line, s = s, ""
			} else {
				line, s = s[:i], s[i+1:]
			}
			line = strings.TrimSuffix(line, "\r")
			if !yield(line) {
				return
			}
		}
	}
}
