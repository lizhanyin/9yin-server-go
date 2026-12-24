package escortdata

// escortdata_test.go 解析钉值：内嵌样例文本走 Parse（不依赖数据根），覆盖
// 镖路 212 / 接镖 NPC / 车型 1 / 劫匪 BOSS 三读 / 实力档键 / BOM 与 CRLF /
// 缺键回 false；真档钉值用 NINEYIN_ESCORT_LIVE_ROOT 指到数据根跑（缺席
// 跳过），口径照 clonedata 的 NINEYIN_CLONE_LIVE_ROOT。
//
// 样例照部署根 share\war（2026-12）的原文节选：escort_path.ini [212]、
// escort_npc.ini [EscortAcceptNpc002]（外加一个 escort_city 摆点节）、
// escort_carriage.ini [0][1]、escort_control_boss.ini（// 注释夹在键行中间
// 的形态）、escort_count.ini（节乱序的形态）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const samplePaths = `//运镖路线配置（原表无注释，这里验注释行不入流）
[212]
AcceptNpc=EscortAcceptNpc002
CarType=0,1,2
Deposit=4500
desc=desc_escortpath_0212
EndposX=791
EndposZ=214
Endscene=14
FluctuateCoin=8000
GoodsNum=10
NPCID=EscortNpc0212
PowerLevel=11
RewardCoin=9000
RewardItem=pingzheng_escort_001
StartposX=430
StartposY=0.8
StartposZ=631
Startscene=14
TimeLimit=1800
Type=0

[213]
AcceptNpc=EscortAcceptNpc002
EndposX=100
EndposZ=200
NPCID=EscortNpc0213
StartposX=1.5
StartposY=2
StartposZ=2.5
Startscene=14
`

const sampleNpcs = `[EscortAcceptNpc002]
CDTime=10
ConditionPath=215,220,214,216,218,221,223,306,307,308,315,316,317,318,319
FixedEscortPath=212,213,219,222
Icon=gui\language\ChineseS\tvt\yunbiao\icon_weiyuan.png
PathCount=5

[escort_city001]
ConditionPath=213
EscortNpc=EscortAcceptNpc002
`

const sampleCarriages = `[0]
BindpointName=biaoche_pt01_Point02
HP=200
Level=6
MountRes=npc\biaochept01
MoveSpeed=4.7

[1]
BindpointName=biaoche_pt02_Point02
HP=300
Level=11
MountRes=npc\biaochept02
MoveSpeed=3.8
`

const sampleBossControl = `[config]

//boss击杀限制时间S
boss_limit_time=60

//boss反外挂的触发几率。百分
boss_control_pre=100

//bossnpc实力（本期不读）
[npc_level]
1_1=1,1500;2,3000

//不同boss ID
[force_boss_id]
1=guild_biaoche_boss_001,buf_guild_biaoche_shp_014
9=guild_biaoche_boss_009,buf_guild_biaoche_shp_022
bad=guild_biaoche_boss_bad,buf_bad
20=guild_biaoche_boss_020,buf_guild_biaoche_shp_033
21=only_one_field

//boss奖励（本期不读）
[boss_award]
1_1=10000,-1
`

const sampleCount = `[10]
escort_count=escort_count1

[12]
escort_count=escort_count2

[15]
escort_count=escort_count3

[16]
escort_count=escort_count4

[18]
escort_count=escort_count5

[8]
escort_count=escort_count0
`

// sampleCatalog 五张样例一起装（各单表测试也用它，钉值集中）。
func sampleCatalog(t *testing.T) *Catalog {
	t.Helper()
	return Parse([]byte(samplePaths), []byte(sampleNpcs), []byte(sampleCarriages), []byte(sampleBossControl), []byte(sampleCount))
}

func TestParsePath212(t *testing.T) {
	c := sampleCatalog(t)
	p, ok := c.Path(212)
	if !ok {
		t.Fatal("212 号镖路查不到")
	}
	if p.StartX != 430 || p.StartY != 0.8 || p.StartZ != 631 {
		t.Errorf("起步点: %+v", p)
	}
	if p.EndX != 791 || p.EndZ != 214 {
		t.Errorf("终点: %+v", p)
	}
	if p.StartScene != 14 || p.EndScene != 14 {
		t.Errorf("起终点场景: %d/%d", p.StartScene, p.EndScene)
	}
	if p.TimeLimit != 1800*time.Second {
		t.Errorf("限时: %v", p.TimeLimit)
	}
	if len(p.CarTypes) != 3 || p.CarTypes[0] != 0 || p.CarTypes[1] != 1 || p.CarTypes[2] != 2 {
		t.Errorf("车型列表: %v", p.CarTypes)
	}
	if p.GoodsNum != 10 || p.NPCID != "EscortNpc0212" || p.AcceptNpc != "EscortAcceptNpc002" {
		t.Errorf("货物 / 镖车模板 / 接镖 NPC: %+v", p)
	}
	if p.RewardCoin != 9000 || p.FluctuateCoin != 8000 || p.RewardItem != "pingzheng_escort_001" {
		t.Errorf("奖励: %+v", p)
	}
	if p.Desc != "desc_escortpath_0212" || p.Type != 0 || p.PowerLevel != 11 {
		t.Errorf("文案 / 镖型 / 门槛: %+v", p)
	}
	// 213 缺 CarType / PowerLevel 等键 → 零值；表里写了 Deposit 不收。
	p213, ok := c.Path(213)
	if !ok || p213.CarTypes != nil || p213.PowerLevel != 0 || p213.TimeLimit != 0 {
		t.Errorf("213 缺键应零值: %+v ok=%v", p213, ok)
	}
	if _, ok := c.Path(999); ok {
		t.Error("缺镖路号应回 false")
	}
	// nil 目录不炸。
	var none *Catalog
	if _, ok := none.Path(212); ok {
		t.Error("nil 目录应回 false")
	}
}

func TestParseNpc(t *testing.T) {
	c := sampleCatalog(t)
	n, ok := c.NPC("EscortAcceptNpc002")
	if !ok {
		t.Fatal("EscortAcceptNpc002 查不到")
	}
	wantFixed := []int{212, 213, 219, 222}
	if len(n.FixedPaths) != len(wantFixed) || n.FixedPaths[0] != 212 || n.FixedPaths[3] != 222 {
		t.Errorf("定路列表: %v", n.FixedPaths)
	}
	if len(n.ConditionPaths) != 15 || n.ConditionPaths[0] != 215 {
		t.Errorf("条件列表: %v", n.ConditionPaths)
	}
	if n.CDTime != 10*time.Second {
		t.Errorf("CDTime: %v", n.CDTime)
	}
	// 模板名大小写不敏感。
	if _, ok := c.NPC("escortacceptnpc002"); !ok {
		t.Error("小写模板名应命中")
	}
	// escort_city001 是摆点节（只有 EscortNpc + 单条 ConditionPath），不是接镖模板。
	if _, ok := c.NPC("escort_city001"); ok {
		t.Error("摆点节不该被收进接镖模板")
	}
	if _, ok := c.NPC("NoSuchNpc"); ok {
		t.Error("缺模板应回 false")
	}
}

func TestParseCarriage(t *testing.T) {
	c := sampleCatalog(t)
	car, ok := c.Carriage(1)
	if !ok {
		t.Fatal("车型 1 查不到")
	}
	if car.Type != 1 || car.Level != 11 || car.HP != 300 {
		t.Errorf("等级 / 血量: %+v", car)
	}
	if car.MountRes != `npc\biaochept02` || car.BindpointName != "biaoche_pt02_Point02" {
		t.Errorf("资源 / 挂点: %+v", car)
	}
	if car, ok := c.Carriage(0); !ok || car.Level != 6 {
		t.Errorf("车型 0: %+v ok=%v", car, ok)
	}
	if _, ok := c.Carriage(99); ok {
		t.Error("缺车型应回 false")
	}
}

func TestParseBossControl(t *testing.T) {
	c := sampleCatalog(t)
	// 三读：触发率、限时、按行号取 BOSS（// 注释夹在键行中间不影响取值）。
	pre, limit := c.BossControl()
	if pre != 100 || limit != 60*time.Second {
		t.Errorf("BossControl: pre=%d limit=%v", pre, limit)
	}
	b, ok := c.Boss(9)
	if !ok || b.ConfigID != "guild_biaoche_boss_009" || b.BuffID != "buf_guild_biaoche_shp_022" {
		t.Errorf("Boss(9): %+v ok=%v", b, ok)
	}
	if b, ok := c.Boss(20); !ok || b.ConfigID != "guild_biaoche_boss_020" {
		t.Errorf("Boss(20): %+v ok=%v", b, ok)
	}
	// 坏行跳过：非数字行号 / 值缺 buff 段的都不收。
	if _, ok := c.Boss(21); ok {
		t.Error("值缺 buff 段的行不该收")
	}
	if _, ok := c.Boss(2); ok {
		t.Error("样例里没有的行号应回 false")
	}
}

func TestParseCountKey(t *testing.T) {
	c := sampleCatalog(t)
	// 钉值：实力档 10 → escort_count1（官服 m385 推的就是它）。
	if key, ok := c.CountKey(10); !ok || key != "escort_count1" {
		t.Errorf("CountKey(10): %s ok=%v", key, ok)
	}
	// 分档边界：最大不超过实力的档；低于最低档落最低档。
	cases := map[int]string{8: "escort_count0", 9: "escort_count0", 11: "escort_count1",
		12: "escort_count2", 14: "escort_count2", 15: "escort_count3", 17: "escort_count4",
		18: "escort_count5", 30: "escort_count5", 5: "escort_count0"}
	for level, want := range cases {
		if key, _ := c.CountKey(level); key != want {
			t.Errorf("CountKey(%d)=%s, want %s", level, key, want)
		}
	}
	// 空表回 false。
	if key, ok := Parse(nil, nil, nil, nil, nil).CountKey(10); ok || key != "" {
		t.Errorf("空表 CountKey: %s ok=%v", key, ok)
	}
}

// TestBOMAndCRLF 真表有的形态：UTF-8 BOM 打头 + CRLF 行尾（escort_path.ini
// 无 BOM、escort_control_boss.ini 是 GBK——GBK 面在 Load 的 ReadTextFile
// 里转码，字节面只验 BOM / CRLF 不影响解析）。
func TestBOMAndCRLF(t *testing.T) {
	bom := string([]byte{0xEF, 0xBB, 0xBF})
	crlf := func(s string) []byte { return []byte(bom + strings.ReplaceAll(s, "\n", "\r\n")) }
	c := Parse(crlf(samplePaths), crlf(sampleNpcs), crlf(sampleCarriages), crlf(sampleBossControl), crlf(sampleCount))
	if p, ok := c.Path(212); !ok || p.StartX != 430 || p.TimeLimit != 1800*time.Second || len(p.CarTypes) != 3 {
		t.Errorf("BOM+CRLF 镖路 212: %+v ok=%v", p, ok)
	}
	if n, ok := c.NPC("EscortAcceptNpc002"); !ok || n.CDTime != 10*time.Second || len(n.FixedPaths) != 4 {
		t.Errorf("BOM+CRLF 接镖 NPC: %+v ok=%v", n, ok)
	}
	if car, ok := c.Carriage(1); !ok || car.HP != 300 {
		t.Errorf("BOM+CRLF 车型 1: %+v ok=%v", car, ok)
	}
	if pre, limit := c.BossControl(); pre != 100 || limit != 60*time.Second {
		t.Errorf("BOM+CRLF BossControl: %d %v", pre, limit)
	}
	if b, ok := c.Boss(9); !ok || b.BuffID != "buf_guild_biaoche_shp_022" {
		t.Errorf("BOM+CRLF Boss(9): %+v ok=%v", b, ok)
	}
	if key, ok := c.CountKey(10); !ok || key != "escort_count1" {
		t.Errorf("BOM+CRLF CountKey(10): %s ok=%v", key, ok)
	}
}

// TestMissingTablesQueriesFalse 表缺席＝空目录：各查询回 false，不 panic。
func TestMissingTablesQueriesFalse(t *testing.T) {
	c := Parse(nil, nil, nil, nil, nil)
	if _, ok := c.Path(212); ok {
		t.Error("缺表 Path 应回 false")
	}
	if _, ok := c.NPC("EscortAcceptNpc002"); ok {
		t.Error("缺表 NPC 应回 false")
	}
	if _, ok := c.Carriage(1); ok {
		t.Error("缺表 Carriage 应回 false")
	}
	if pre, limit := c.BossControl(); pre != 0 || limit != 0 {
		t.Errorf("缺表 BossControl 应零值: %d %v", pre, limit)
	}
	if _, ok := c.Boss(9); ok {
		t.Error("缺表 Boss 应回 false")
	}
	if _, ok := c.CountKey(10); ok {
		t.Error("缺表 CountKey 应回 false")
	}
}

// TestOfMissingRootAndCache Of 的容缺与缓存：读不到的根＝空目录（各查询回
// false）；同根同目录（指针相等），ResetCache 清掉。
func TestOfMissingRootAndCache(t *testing.T) {
	ResetCache()
	empty := Of("")
	if empty == nil {
		t.Fatal("Of(\"\") 应返回空目录而不是 nil")
	}
	if _, ok := empty.Path(212); ok {
		t.Error("空根 Path 应回 false")
	}
	missing := Of("testdata-definitely-missing")
	if _, ok := missing.NPC("EscortAcceptNpc002"); ok {
		t.Error("缺席根 NPC 应回 false")
	}
	if _, ok := missing.Carriage(1); ok {
		t.Error("缺席根 Carriage 应回 false")
	}
	if _, ok := missing.Boss(9); ok {
		t.Error("缺席根 Boss 应回 false")
	}
	if _, ok := missing.CountKey(10); ok {
		t.Error("缺席根 CountKey 应回 false")
	}
	if Of("testdata-definitely-missing") != missing {
		t.Error("同根应命中缓存（同一指针）")
	}
	ResetCache()
	if Of("testdata-definitely-missing") == missing {
		t.Error("ResetCache 后应重新装载")
	}
}

// TestLiveCatalog 真档钉值（部署根 / 客户端树 share\war，2026-12）：
// NINEYIN_ESCORT_LIVE_ROOT 指到数据根时跑；缺席跳过。
func TestLiveCatalog(t *testing.T) {
	root := os.Getenv("NINEYIN_ESCORT_LIVE_ROOT")
	if root == "" {
		t.Skip("NINEYIN_ESCORT_LIVE_ROOT 未指（客户端数据根）")
	}
	ResetCache()
	c := Of(root)
	if c.Root() == "" {
		t.Fatal("目录没记数据根")
	}
	if len(c.paths) != 99 {
		t.Errorf("镖路节数 = %d, want 99", len(c.paths))
	}
	p, ok := c.Path(212)
	if !ok {
		t.Fatal("212 号镖路查不到")
	}
	if p.StartX != 430 || p.StartY != 0.8 || p.StartZ != 631 || p.EndX != 791 || p.EndZ != 214 {
		t.Errorf("212 起终点: %+v", p)
	}
	if p.StartScene != 14 || p.EndScene != 14 || p.TimeLimit != 1800*time.Second || p.GoodsNum != 10 {
		t.Errorf("212 场景 / 限时 / 货物: %+v", p)
	}
	if len(p.CarTypes) != 3 || p.RewardCoin != 9000 || p.FluctuateCoin != 8000 ||
		p.RewardItem != "pingzheng_escort_001" || p.Desc != "desc_escortpath_0212" || p.Type != 0 {
		t.Errorf("212 车型 / 奖励: %+v", p)
	}
	n, ok := c.NPC("EscortAcceptNpc002")
	if !ok || len(n.FixedPaths) != 4 || n.FixedPaths[0] != 212 || n.CDTime != 10*time.Second || len(n.ConditionPaths) != 15 {
		t.Errorf("EscortAcceptNpc002: %+v ok=%v", n, ok)
	}
	if car, ok := c.Carriage(1); !ok || car.Level != 11 || car.HP != 300 ||
		car.MountRes != `npc\biaochept02` || car.BindpointName != "biaoche_pt02_Point02" {
		t.Errorf("车型 1: %+v ok=%v", car, ok)
	}
	if pre, limit := c.BossControl(); pre != 100 || limit != 60*time.Second {
		t.Errorf("BossControl: %d %v", pre, limit)
	}
	if b, ok := c.Boss(9); !ok || b.ConfigID != "guild_biaoche_boss_009" || b.BuffID != "buf_guild_biaoche_shp_022" {
		t.Errorf("Boss(9): %+v ok=%v", b, ok)
	}
	if _, ok := c.Boss(20); !ok {
		t.Error("Boss(20) 应在")
	}
	if _, ok := c.Boss(21); ok {
		t.Error("force_boss_id 只有 1–20 行")
	}
	if key, ok := c.CountKey(10); !ok || key != "escort_count1" {
		t.Errorf("CountKey(10): %s ok=%v", key, ok)
	}
	// 缓存面：同根同一目录；再 Of 一把别的根不串。
	if Of(root) != c || Of(filepath.Join(root, "..")) == c {
		t.Error("Of 缓存判定不对")
	}
}
