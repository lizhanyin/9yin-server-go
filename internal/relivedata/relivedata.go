// Package relivedata 复活与救治的数据面：数据根 share/relive 下的三张表（客户端
// form_stage_main\form_die_util.lua 读的是同一批文件，本包按同一方言解析）。
//
//	relive.ini        [<方式>] HPRate / MPRate＝复活后血 / 蓝回复比例（百分数）、NeedTime＝
//	                  复活需要的时间（秒）、ValidTime＝有效时间（秒，超出后不再允许此种方式）、
//	                  DebuffID＝复活添加的 buff（逗号分隔）、NeedItem＝复活要扣的道具
//	                  （「configid,个数」，多件按 / 分隔；官服 [CloneDieRelive] 的
//	                  NeedItem=relive_clone_001,1＝九转通冥丸一颗）
//	sencerelive.ini   [<场景号>] 键=场景号,x,y,z,朝向,界面名键,家园点键[,第 7 段,势力属地号]
//	                  ——「就近疗伤」在各场景的复活点
//	relive_info.ini   [init] noschool / school / force＝初始复活点串（没绑复活点的人回城复活去那里）
//
// 场景号＝scenes.ini 全局段号＝maplist.ini [MapList] 的键（1 born04 … 17 city05），号 ↔
// 资源名的换算走 npcdata.SceneGlobalIndex / SceneResourceOfIndex，这里不另读 maplist。
//
// 散文件与 rep 层经 internal/mpq/res 路径式读取（weatherdata 同款：合法 UTF-8 直通，否则
// GB18030 转码）。表缺席 / 缺节时规则回落内建（部署根 2026-12-18 的 relive.ini 同值），
// 复活点缺席就是没有（调用方按「附近没有复活点」处理）。
package relivedata

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 三张表在数据根下的相对路径。
const (
	FileRules  = "share/relive/relive.ini"
	FilePoints = "share/relive/sencerelive.ini"
	FileInfo   = "share/relive/relive_info.ini"
)

// Rule 一种复活 / 救治方式的规则（relive.ini 一节）。
type Rule struct {
	Name      string
	HPRate    int           // 复活生命比例（百分数）
	MPRate    int           // 复活内力比例（百分数）
	NeedTime  time.Duration // 复活需要的时间
	ValidTime time.Duration // 有效时间（0＝不限）
	DebuffIDs []string      // 复活添加的 buff
	NeedItem  []ItemNeed    // 复活要扣的道具（空＝不要道具）
}

// ItemNeed 复活需要的一种道具（relive.ini NeedItem 的一个条目）。
type ItemNeed struct {
	ConfigID string // 道具 configid（如 relive_clone_001＝九转通冥丸）
	Count    int    // 个数
}

// Point 一个复活点（sencerelive.ini 的一行 / relive_info.ini 的初始复活点）。
type Point struct {
	Scene  int // 场景号（scenes.ini 全局段号）
	X      float64
	Y      float64
	Z      float64
	Orient float64
	Name   string // 界面名键（ui_pos_…）
	Home   string // 家园点键（HomePoint…）
	// Camp 势力属地号（第 8 段；0＝不分势力）。客户端只认与自己属地一致的行，没有属地
	//（NewTerritoryCampIndex=0）的人只认 0 的行——这里同样只取 0 的行。
	Camp int
}

// Catalog 复活数据目录（装载一次，进程生命周期只读；nil 安全）。
type Catalog struct {
	Root   string
	rules  map[string]Rule
	points map[int][]Point
	init   *Point
}

// 内建规则（部署根 relive.ini，2026-12-18）：表缺席 / 缺节时用。
var builtinRules = map[string]Rule{
	"ReturnCityRelive": {Name: "ReturnCityRelive", HPRate: 100, MPRate: 100, DebuffIDs: []string{"buf_Relive_Safe", "buf_Relive_Liaoshang"}},
	"LocalRelive":      {Name: "LocalRelive", HPRate: 50, MPRate: 50, DebuffIDs: []string{"buf_Relive_Weakness"}},
	"NearRelive":       {Name: "NearRelive", HPRate: 25, MPRate: 10, NeedTime: 5 * time.Second, DebuffIDs: []string{"buf_Relive_Safe", "buf_Relive_Liaoshang"}},
	"StrongRelive":     {Name: "StrongRelive", HPRate: 100, MPRate: 100},
	"CureRelive":       {Name: "CureRelive", HPRate: 50, MPRate: 30, NeedTime: 5 * time.Second, ValidTime: 60 * time.Second},
	// 禁地疗伤（官服 relive.ini [CloneDieRelive]，新号记录4 §3.5；本内复活 8 / 11 共用这一节，
	// 表缺席时回落这里的官服数值）。
	"CloneDieRelive": {Name: "CloneDieRelive", HPRate: 50, MPRate: 10, NeedTime: 5 * time.Second,
		NeedItem: []ItemNeed{{ConfigID: "relive_clone_001", Count: 1}}},
	// 遁入永夜（官服 relive.ini [FleeInNightRelive]，新号记录4 §4；复活类型 50，表缺席时回落）。
	"FleeInNightRelive": {Name: "FleeInNightRelive", HPRate: 100, MPRate: 100, NeedTime: 3 * time.Second,
		DebuffIDs: []string{"eternanightwar_jh_relive_protect"}},
}

// 内建初始复活点（部署根 relive_info.ini [init]，成都浣花溪百草堂）。
var builtinInit = Point{Scene: 17, X: 911.073, Y: 31.192, Z: 537.350, Orient: 1.742, Name: "ui_pos_ReliveCJ101702", Home: "HomePointcity05B"}

var (
	cacheMu     sync.Mutex
	cacheRoot   string
	cacheLoaded bool
	cached      *Catalog
)

// Shared 数据根的目录（进程级缓存：首次取用时装载）。
func Shared(root string) *Catalog {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if cacheLoaded && strings.EqualFold(cacheRoot, root) {
		return cached
	}
	cached = Load(root)
	cacheRoot, cacheLoaded = root, true
	return cached
}

// Load 装载数据根的三张表（任何一张缺席都只影响它自己那部分）。
func Load(root string) *Catalog {
	c := &Catalog{Root: root, rules: map[string]Rule{}, points: map[int][]Point{}}
	if data, ok := readRoot(root, FileRules); ok {
		c.parseRules([]byte(data))
	}
	if data, ok := readRoot(root, FilePoints); ok {
		c.parsePoints([]byte(data))
	}
	if data, ok := readRoot(root, FileInfo); ok {
		c.parseInfo([]byte(data))
	}
	return c
}

// Parse 按字节装载（测试与工具面）。
func Parse(rules, points, info []byte) *Catalog {
	c := &Catalog{rules: map[string]Rule{}, points: map[int][]Point{}}
	c.parseRules(rules)
	c.parsePoints(points)
	c.parseInfo(info)
	return c
}

func readRoot(root, rel string) (string, bool) {
	if root == "" {
		return "", false
	}
	raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return "", false
	}
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	return string(raw), true
}

// parseRules relive.ini：节名 → 规则。
func (c *Catalog) parseRules(data []byte) {
	var rule *Rule
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		if rule == nil || rule.Name != section {
			rule = &Rule{Name: section}
			c.rules[section] = *rule
		}
		v := strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "hprate":
			rule.HPRate = atoi(v)
		case "mprate":
			rule.MPRate = atoi(v)
		case "needtime":
			rule.NeedTime = time.Duration(atoi(v)) * time.Second
		case "validtime":
			rule.ValidTime = time.Duration(atoi(v)) * time.Second
		case "debuffid":
			rule.DebuffIDs = splitList(v)
		case "needitem":
			rule.NeedItem = parseItemNeeds(v)
		}
		c.rules[section] = *rule
		return nil
	})
}

// parsePoints sencerelive.ini：场景号 → 复活点（按文件序）。
func (c *Catalog) parsePoints(data []byte) {
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		scene := atoi(strings.TrimSpace(section))
		p, ok := parsePoint(value)
		if scene <= 0 || !ok {
			return nil
		}
		p.Scene = scene
		c.points[scene] = append(c.points[scene], p)
		return nil
	})
}

// parseInfo relive_info.ini [init]：初始复活点取 noschool（没写依次退 school / force）。
func (c *Catalog) parseInfo(data []byte) {
	for _, key := range []string{"noschool", "school", "force"} {
		var found *Point
		_ = fskit.ParseItems(data, func(section, k, value string) error {
			if found == nil && strings.EqualFold(strings.TrimSpace(section), "init") && strings.EqualFold(strings.TrimSpace(k), key) {
				if p, ok := parsePoint(value); ok {
					found = &p
				}
			}
			return nil
		})
		if found != nil {
			c.init = found
			return
		}
	}
}

// ParsePoint 复活点串「场景号,x,y,z,朝向,界面名键,家园点键[,…,势力属地号]」；玩家的复活点串
// （RelivePositon，"<场景号>,x,y,z,朝向,ui_pos_…"）同一方言。
func ParsePoint(value string) (Point, bool) { return parsePoint(value) }

// parsePoint ParsePoint 的实现。
func parsePoint(value string) (Point, bool) {
	fields := strings.Split(value, ",")
	if len(fields) < 5 {
		return Point{}, false
	}
	var p Point
	var nums [5]float64
	for i := range nums {
		n, err := strconv.ParseFloat(strings.TrimSpace(fields[i]), 64)
		if err != nil {
			return Point{}, false
		}
		nums[i] = n
	}
	p.Scene = int(nums[0])
	p.X, p.Y, p.Z, p.Orient = nums[1], nums[2], nums[3], nums[4]
	if len(fields) >= 7 {
		p.Name, p.Home = strings.TrimSpace(fields[5]), strings.TrimSpace(fields[6])
	}
	if len(fields) >= 8 {
		p.Camp = atoi(strings.TrimSpace(fields[7]))
	}
	return p, true
}

// Rule 某种方式的规则：表里有那一节以表为准（逐字段缺省 0），没有回落内建。
func (c *Catalog) Rule(name string) (Rule, bool) {
	if c != nil {
		if r, ok := c.rules[name]; ok {
			return r, true
		}
	}
	r, ok := builtinRules[name]
	return r, ok
}

// Points 某场景的全部复活点（不分势力的那些）。
func (c *Catalog) Points(scene int) []Point {
	if c == nil {
		return nil
	}
	var out []Point
	for _, p := range c.points[scene] {
		if p.Camp == 0 {
			out = append(out, p)
		}
	}
	return out
}

// Nearest 某场景里离 (x, z) 最近的不分势力的复活点（客户端 getNearRelivePosInfo 同款：
// 只比水平距离）。没有回 false——客户端文案「附近没有复活点」。
func (c *Catalog) Nearest(scene int, x, z float64) (Point, bool) {
	best, bestDist, found := Point{}, 0.0, false
	for _, p := range c.Points(scene) {
		dist := (p.X-x)*(p.X-x) + (p.Z-z)*(p.Z-z)
		if !found || dist < bestDist {
			best, bestDist, found = p, dist, true
		}
	}
	return best, found
}

// Init 初始复活点（relive_info.ini [init]；表缺席用内建）。
func (c *Catalog) Init() (Point, bool) {
	if c == nil || c.init == nil {
		return builtinInit, true
	}
	return *c.init, true
}

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// parseItemNeeds NeedItem 列的条目（与 NeedMoney 同形）：「configid,个数」，
// 多件按 / 分隔；逗号全半角都认，configid 空或个数 ≤0（含解析不出）的条目
// 丢弃，整列为空＝不要道具。
func parseItemNeeds(value string) []ItemNeed {
	var out []ItemNeed
	for _, part := range strings.Split(value, "/") {
		fields := strings.Split(strings.ReplaceAll(part, "，", ","), ",")
		if len(fields) < 2 {
			continue
		}
		id := strings.TrimSpace(fields[0])
		count := atoi(fields[1])
		if id == "" || count <= 0 {
			continue
		}
		out = append(out, ItemNeed{ConfigID: id, Count: count})
	}
	return out
}
