// Package escortdata 运镖（镖行天下）数据层：数据根 share\war 下五张客户端
// 表的装载与查询（internal/fssoloworld 的运镖实现读这里，设计书
// docs/combat/活动玩法设计书.md §3.3「数据」）。
//
//	escort_path.ini          [镖路号] 一条镖路的接镖 NPC、车型、起步 / 终点、限时与奖励
//	                         （[212]：起步 (430,0.8,631)、终点 (791,214)、货 10、限时 1800 秒、
//	                         车型 0,1,2、RewardCoin 9000 / FluctuateCoin 8000）
//	escort_npc.ini           [接镖NPC模板名] FixedEscortPath / ConditionPath / CDTime
//	                         （EscortAcceptNpc002：定路 212,213,219,222、CD 10 秒；同文件
//	                         还有 escort_born / escort_city / escort_school 节＝出生点 /
//	                         城里 / 门派的摆点行，只带 EscortNpc 与单条 ConditionPath，
//	                         不是接镖模板，这里不收）
//	escort_carriage.ini      [车型] 镖车等级、血量、资源与挂点（[1]：Level 11、
//	                         npc\biaochept02、biaoche_pt02_Point02、HP 300）
//	escort_control_boss.ini  [config] 反外挂触发率 boss_control_pre 与劫匪 BOSS 限时
//	                         boss_limit_time、[force_boss_id] 行号=「BOSS 模板,buff 名」；
//	                         [npc_level] / [boss_award] 本期不读（§3.1 的取舍）
//	escort_count.ini         [实力档] escort_count=次数表单键（[10]=escort_count1——官服
//	                         m385 [2,9,'escort_count1',货数] 推的就是这个键，按**人**的
//	                         实力档取，不是镖路的）
//
// 编码：五张表 UTF-8 / GBK 混杂（escort_control_boss.ini 的中文注释是 GBK，
// 其余是 UTF-8；escort_path.ini 无 BOM），统一走 sharedata.ReadTextFile
// 自适应（剥 BOM、合法 UTF-8 直通、否则 GBK 解码），行尾 CRLF 由 fskit 的
// 官方方言解析器吃掉。缺表 / 缺键容缺不报错：任何一张表缺席只影响它自己
// 那部分（各查询回 false），节名非数字 / 坏行直接跳过。
//
// 数据根由调用方传入（fssoloworld 惯例 npcfeed.ResolveRoot()，与 clonedata
// 同法）；Of 按数据根缓存，进程生命周期内只读。
package escortdata

import (
	"bytes"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// 五张表在数据根下的相对路径（\ / 皆可，读时 FromSlash）。
const (
	FilePaths       = "share/war/escort_path.ini"
	FileNpc         = "share/war/escort_npc.ini"
	FileCarriage    = "share/war/escort_carriage.ini"
	FileControlBoss = "share/war/escort_control_boss.ini"
	FileCount       = "share/war/escort_count.ini"
)

// Path 一条镖路（escort_path.ini 的一节；字段值对照 [212] 样例）。
type Path struct {
	ID            int           // 镖路号（节名）
	AcceptNpc     string        // AcceptNpc＝接镖 NPC 模板名（EscortAcceptNpc002，escort_npc.ini 的节）
	CarTypes      []int         // CarType＝可选车型（0,1,2，escort_carriage.ini 的节号）
	GoodsNum      int           // GoodsNum＝货物数（10；交付时逐件发，m385 的计数上限）
	NPCID         string        // NPCID＝镖车模板名（EscortNpc0212，NpcConfig 的节；服务端建车用）
	StartX        float64       // StartposX＝起步点 x（430）
	StartY        float64       // StartposY＝起步点 y（0.8）
	StartZ        float64       // StartposZ＝起步点 z（631）
	EndX          float64       // EndposX＝终点 x（791）
	EndZ          float64       // EndposZ＝终点 z（214；表里没有 EndposY，到达判 x/z）
	StartScene    int           // Startscene＝起步场景号（14）
	EndScene      int           // Endscene＝终点场景号（14）
	TimeLimit     time.Duration // TimeLimit＝运镖限时（1800＝30 分钟，秒）
	RewardCoin    int64         // RewardCoin＝基础报酬铜钱（9000）
	FluctuateCoin int64         // FluctuateCoin＝报酬浮动幅度（8000）
	RewardItem    string        // RewardItem＝交付奖励物品模板（pingzheng_escort_001）
	Desc          string        // desc＝文案键（desc_escortpath_0212＝「苏州 拥翠山庄」）
	Type          int           // Type＝镖型（0＝普通镖；一期只放行 Type=0，§3.1）
	PowerLevel    int           // PowerLevel＝接镖实力门槛（212 档 11；供接镖校验，缺键＝0 不设门）
}

// Npc 一个接镖 NPC 模板（escort_npc.ini 的 EscortAcceptNpcNNN 节）。
type Npc struct {
	ID             string        // 模板名（节名原文）
	FixedPaths     []int         // FixedEscortPath＝定路镖路号（212,213,219,222；一期接镖只认这些）
	ConditionPaths []int         // ConditionPath＝条件镖路号（同形；§3.1 一期不做条件镖路，只留数据）
	CDTime         time.Duration // CDTime＝该 NPC 的接镖冷却（10＝10 秒，秒）
}

// Carriage 一个车型（escort_carriage.ini 的一节）。
type Carriage struct {
	Type          int    // 车型号（节名；镖路 CarType 里的 0,1,2）
	Level         int    // Level＝车型等级（11，与镖路 PowerLevel 同档）
	HP            int    // HP＝镖车血量（300）
	MountRes      string // MountRes＝模型资源（npc\biaochept02）
	BindpointName string // BindpointName＝挂点名（biaoche_pt02_Point02；特效 / 上镖位点）
}

// Boss 一个劫匪 BOSS 行（escort_control_boss.ini [force_boss_id] 的一行）。
type Boss struct {
	ConfigID string // BOSS 模板名（guild_biaoche_boss_009）
	BuffID   string // 随行 buff 名（buf_guild_biaoche_shp_022）
}

// countTier 实力档一档（escort_count.ini 的一节）。
type countTier struct {
	threshold int    // 实力档门槛（节名，如 [10]）
	key       string // 次数表单键（escort_count1）
}

// Catalog 运镖数据目录（按数据根缓存；nil 安全——各查询对 nil 回 false）。
type Catalog struct {
	root      string
	paths     map[int]Path     // 镖路号 → 镖路
	npcs      map[string]Npc   // 接镖 NPC 模板名小写 → 模板
	carriages map[int]Carriage // 车型号 → 车型
	bosses    map[int]Boss     // [force_boss_id] 行号 → BOSS
	bossPre   int              // [config] boss_control_pre（反外挂触发率，百分数）
	bossLimit time.Duration    // [config] boss_limit_time（劫匪 BOSS 击杀限时）
	counts    []countTier      // 实力档（threshold 升序；[8]=escort_count0 … [18]=escort_count5）
}

var (
	catalogMu    sync.Mutex
	catalogCache = map[string]*Catalog{}
)

// Of 按数据根取目录（缓存；读不到的根＝空目录，容缺不报错——数据没铺的
// 机器上运镖入口自然全关，同 clonedata.Of 的口径）。
func Of(root string) *Catalog {
	if root == "" {
		return &Catalog{}
	}
	catalogMu.Lock()
	defer catalogMu.Unlock()
	key := strings.ToLower(filepath.Clean(root))
	if c, ok := catalogCache[key]; ok {
		return c
	}
	c := Load(root)
	catalogCache[key] = c
	return c
}

// ResetCache 清目录缓存（测试面）。
func ResetCache() {
	catalogMu.Lock()
	catalogCache = map[string]*Catalog{}
	catalogMu.Unlock()
}

// Load 全量装载数据根的五张表（不缓存；一般走 Of）。任何一张缺席 / 读败
// 都只影响它自己那部分，恒不报错。
func Load(root string) *Catalog {
	c := newCatalog()
	c.root = root
	if data, ok := loadText(root, FilePaths); ok {
		c.loadPaths(data)
	}
	if data, ok := loadText(root, FileNpc); ok {
		c.loadNpcs(data)
	}
	if data, ok := loadText(root, FileCarriage); ok {
		c.loadCarriages(data)
	}
	if data, ok := loadText(root, FileControlBoss); ok {
		c.loadBossControl(data)
	}
	if data, ok := loadText(root, FileCount); ok {
		c.loadCount(data)
	}
	return c
}

// Parse 按字节装载五张表（测试与工具面）：镖路、接镖 NPC、车型、劫匪 BOSS
// 控制、实力档计数键；nil 参数＝该表缺席。文本应已是 UTF-8（带 BOM 也认；
// GBK 转码在 Load 面的 sharedata.ReadTextFile 里做）。
func Parse(paths, npcs, carriages, controlBoss, count []byte) *Catalog {
	c := newCatalog()
	if paths != nil {
		c.loadPaths(stripBOM(paths))
	}
	if npcs != nil {
		c.loadNpcs(stripBOM(npcs))
	}
	if carriages != nil {
		c.loadCarriages(stripBOM(carriages))
	}
	if controlBoss != nil {
		c.loadBossControl(stripBOM(controlBoss))
	}
	if count != nil {
		c.loadCount(stripBOM(count))
	}
	return c
}

// Root 数据根。
func (c *Catalog) Root() string { return c.root }

// Path 按镖路号查（缺＝false）。
func (c *Catalog) Path(id int) (Path, bool) {
	if c == nil {
		return Path{}, false
	}
	p, ok := c.paths[id]
	return p, ok
}

// NPC 按接镖 NPC 模板名查（大小写不敏感；缺＝false——escort_born / escort_city
// / escort_school 那些摆点节不是接镖模板，同样查不到）。
func (c *Catalog) NPC(configID string) (Npc, bool) {
	if c == nil {
		return Npc{}, false
	}
	n, ok := c.npcs[strings.ToLower(strings.TrimSpace(configID))]
	return n, ok
}

// Carriage 按车型号查（缺＝false）。
func (c *Catalog) Carriage(carType int) (Carriage, bool) {
	if c == nil {
		return Carriage{}, false
	}
	car, ok := c.carriages[carType]
	return car, ok
}

// BossControl 劫匪 BOSS 的 [config] 两个键：反外挂触发率（boss_control_pre，
// 百分数，样例 100）与击杀限时（boss_limit_time，秒，样例 60）。表缺席＝(0,0)。
func (c *Catalog) BossControl() (prePercent int, limitTime time.Duration) {
	if c == nil {
		return 0, 0
	}
	return c.bossPre, c.bossLimit
}

// Boss 按 [force_boss_id] 行号查（1–20；缺＝false）。
func (c *Catalog) Boss(index int) (Boss, bool) {
	if c == nil {
		return Boss{}, false
	}
	b, ok := c.bosses[index]
	return b, ok
}

// CountKey 按人的实力档取运镖次数表单键（m385 [2,9,键,货数] 推给客户端）：
// 取「不超过实力的最大档」，低于最低档（[8]=escort_count0）落最低档。
// 表缺席 / 没有任何有效档＝false。
func (c *Catalog) CountKey(powerLevel int) (string, bool) {
	if c == nil || len(c.counts) == 0 {
		return "", false
	}
	best := c.counts[0]
	for _, tier := range c.counts {
		if tier.threshold > powerLevel {
			break
		}
		best = tier
	}
	return best.key, true
}

// ---- 装载 ----

// newCatalog 空目录（maps 就绪，装载面直接写）。
func newCatalog() *Catalog {
	return &Catalog{
		paths:     map[int]Path{},
		npcs:      map[string]Npc{},
		carriages: map[int]Carriage{},
		bosses:    map[int]Boss{},
	}
}

// loadText 读数据根下的一份文本表（sharedata.ReadTextFile 口径：剥 BOM、
// UTF-8 直通 / GBK 解码）。缺席 / 读败＝false（容缺）。
func loadText(root, rel string) ([]byte, bool) {
	if root == "" {
		return nil, false
	}
	data, err := sharedata.ReadTextFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, false
	}
	return data, true
}

// stripBOM 剥 UTF-8 BOM（Parse 字节入口用；ReadTextFile 已剥过一遍，重复无害）。
func stripBOM(data []byte) []byte { return bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}) }

// iniRows 一份 ini → {节 → {键 → 值}}（fskit.ParseItems 官方方言：注释 /
// 空行不入流，节名 / 键保留原文大小写）。
func iniRows(data []byte) map[string]map[string]string {
	out := map[string]map[string]string{}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		if section == "" {
			return nil
		}
		row := out[section]
		if row == nil {
			row = map[string]string{}
			out[section] = row
		}
		row[key] = value
		return nil
	})
	return out
}

// loadPaths escort_path.ini：节 [镖路号] → Path（节名非数字的跳过）。
func (c *Catalog) loadPaths(data []byte) {
	for section, row := range iniRows(data) {
		id, ok := atoiOK(section)
		if !ok {
			continue
		}
		c.paths[id] = Path{
			ID:            id,
			AcceptNpc:     strings.TrimSpace(row["AcceptNpc"]),
			CarTypes:      splitIntList(row["CarType"]),
			GoodsNum:      atoiDefault(row["GoodsNum"], 0),
			NPCID:         strings.TrimSpace(row["NPCID"]),
			StartX:        atofDefault(row["StartposX"], 0),
			StartY:        atofDefault(row["StartposY"], 0),
			StartZ:        atofDefault(row["StartposZ"], 0),
			EndX:          atofDefault(row["EndposX"], 0),
			EndZ:          atofDefault(row["EndposZ"], 0),
			StartScene:    atoiDefault(row["Startscene"], 0),
			EndScene:      atoiDefault(row["Endscene"], 0),
			TimeLimit:     time.Duration(atoiDefault(row["TimeLimit"], 0)) * time.Second,
			RewardCoin:    atoi64Default(row["RewardCoin"], 0),
			FluctuateCoin: atoi64Default(row["FluctuateCoin"], 0),
			RewardItem:    strings.TrimSpace(row["RewardItem"]),
			Desc:          strings.TrimSpace(row["desc"]),
			Type:          atoiDefault(row["Type"], 0),
			PowerLevel:    atoiDefault(row["PowerLevel"], 0),
		}
	}
}

// loadNpcs escort_npc.ini：节 [接镖NPC模板名] → Npc。判据＝节里带
// FixedEscortPath 或 CDTime 键（escort_born / escort_city / escort_school
// 摆点节只有 EscortNpc + 单条 ConditionPath，不收）。
func (c *Catalog) loadNpcs(data []byte) {
	for section, row := range iniRows(data) {
		_, hasFixed := row["FixedEscortPath"]
		_, hasCD := row["CDTime"]
		if !hasFixed && !hasCD {
			continue
		}
		c.npcs[strings.ToLower(section)] = Npc{
			ID:             section,
			FixedPaths:     splitIntList(row["FixedEscortPath"]),
			ConditionPaths: splitIntList(row["ConditionPath"]),
			CDTime:         time.Duration(atoiDefault(row["CDTime"], 0)) * time.Second,
		}
	}
}

// loadCarriages escort_carriage.ini：节 [车型] → Carriage（节名非数字的跳过）。
func (c *Catalog) loadCarriages(data []byte) {
	for section, row := range iniRows(data) {
		carType, ok := atoiOK(section)
		if !ok {
			continue
		}
		c.carriages[carType] = Carriage{
			Type:          carType,
			Level:         atoiDefault(row["Level"], 0),
			HP:            atoiDefault(row["HP"], 0),
			MountRes:      strings.TrimSpace(row["MountRes"]),
			BindpointName: strings.TrimSpace(row["BindpointName"]),
		}
	}
}

// loadBossControl escort_control_boss.ini：[config] 两个键 + [force_boss_id]
// 行号=「BOSS 模板,buff 名」；[npc_level] / [boss_award] 本期不读（§3.1）。
func (c *Catalog) loadBossControl(data []byte) {
	for section, row := range iniRows(data) {
		switch {
		case strings.EqualFold(section, "config"):
			c.bossPre = atoiDefault(row["boss_control_pre"], 0)
			c.bossLimit = time.Duration(atoiDefault(row["boss_limit_time"], 0)) * time.Second
		case strings.EqualFold(section, "force_boss_id"):
			for key, value := range row {
				index, ok := atoiOK(key)
				if !ok {
					continue
				}
				configID, buffID, ok := splitPair(value)
				if !ok {
					continue // 坏行（没写全「模板,buff」）跳过
				}
				c.bosses[index] = Boss{ConfigID: configID, BuffID: buffID}
			}
		}
	}
}

// loadCount escort_count.ini：节 [实力档] escort_count=次数表单键。文件里节
// 是乱序的（[10] [12] [15] [16] [18] [8]），装完按门槛升序排好供档查找。
func (c *Catalog) loadCount(data []byte) {
	for section, row := range iniRows(data) {
		threshold, ok := atoiOK(section)
		if !ok {
			continue
		}
		key := strings.TrimSpace(row["escort_count"])
		if key == "" {
			continue
		}
		c.counts = append(c.counts, countTier{threshold: threshold, key: key})
	}
	sort.Slice(c.counts, func(i, j int) bool { return c.counts[i].threshold < c.counts[j].threshold })
}

// ---- 内部 ----

// atoiOK 严格整数（节名 / 行号用；带空白可以，非数字＝false）。
func atoiOK(v string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	return n, err == nil
}

// atoiDefault 容错整数（缺键 / 坏值＝def）。
func atoiDefault(v string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
		return n
	}
	return def
}

// atoi64Default 容错整数（铜钱面，缺键 / 坏值＝def）。
func atoi64Default(v string, def int64) int64 {
	if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
		return n
	}
	return def
}

// atofDefault 容错浮点（坐标面，缺键 / 坏值＝def）。
func atofDefault(v string, def float64) float64 {
	if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
		return f
	}
	return def
}

// splitIntList 逗号整数清单 → 去空段（坏段跳过；空串＝nil）。
func splitIntList(v string) []int {
	var out []int
	for _, field := range strings.Split(v, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(field)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// splitPair 「a,b」→ 两段（去空白，任一段空＝false）。
func splitPair(v string) (string, string, bool) {
	fields := strings.SplitN(v, ",", 2)
	if len(fields) != 2 {
		return "", "", false
	}
	a, b := strings.TrimSpace(fields[0]), strings.TrimSpace(fields[1])
	return a, b, a != "" && b != ""
}
