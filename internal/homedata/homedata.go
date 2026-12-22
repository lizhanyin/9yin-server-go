// Package homedata 家园拜访的数据面（2026-12-23，官服「新号记录2」拜访样本定版）。
//
// 家园清单是官服面板里出现过的 20 处（sample.go，tmp/home/gendata.py 从抓包生成）：
// 布置数据只有丐帮百兽庄一处，其余进园是户型的空院子。户型 / 建筑取客户端
// share/Home 两张表（客户端 HomeManager 读的是同一批文件，服务端按同一方言解析）：
//
//	homebaseconf.ini  [<户型>] out_door_X/Y/Z/O 户外门（进园落点）、
//	                  home_order_npc=模板,x,y,z,朝向、buildingN=建筑名,x,y,z,朝向,条件
//	homebuilding.ini  [<建筑名>] npc＝建筑 NPC 模板、select＝点击后的选项文案键
//
// 散文件与 rep 层经 internal/mpq/res 路径式读取（合法 UTF-8 直通，否则 GB18030）。
// 表缺席 / 缺节时该户型进不了园。
package homedata

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 两张表在数据根下的相对路径。
const (
	FileBase     = "share/Home/homebaseconf.ini"
	FileBuilding = "share/Home/homebuilding.ini"
)

// NPC 园内一只摆放（动物等；抓包样本）。
type NPC struct {
	ConfigID        string
	X, Y, Z, Orient float64
}

// Furniture 一件摆好的家具（goods_rec 行）。
type Furniture struct {
	UID, ConfigID   string
	X, Y, Z, Orient float64
	Flag            int
}

// Home 一处可拜访的家园。
type Home struct {
	UID, Name            string
	OwnerGUID, OwnerName string
	SignID               int      // 地契号（m200 3 第 8 值）
	LayoutID             int      // 户型（homebaseconf 节号 102–112）
	Level, Stay, MaxStay int      // home_lvl / cur_stay / max_stay
	Pretty, FengShui     int      // 华丽度 / 风水
	OutLevel, OutPretty  int      // 室外等级 / 室外华丽度
	Group                int64    // CurHomeGroup
	Scene                int      // m200 3 第 7 值
	Pub                  []int32  // 公开拜访列表的尾四值；nil＝不在这张列表里
	Buildings            []string // 已激活的建筑名（homebuilding.ini 节名）
	Extras               []NPC
	Furniture            []Furniture
}

// Building 一座建筑：模板 + 落点 + 点击选项。
type Building struct {
	Name, NPC       string
	Select          []string
	X, Y, Z, Orient float64
}

// Layout 一种户型。
type Layout struct {
	ID        int
	Style     int        // 户型风格（m200 60 每条第 4 值；客户端 GetHomeStyle 的 1–12）
	Door      [4]float64 // 户外门＝进园落点
	Order     Building   // home_order_npc（管家）
	Buildings map[string]Building
}

// Catalog 户型 / 建筑表 + 家园清单（装载一次，进程生命周期只读；nil 安全）。
type Catalog struct {
	Root    string
	layouts map[int]*Layout
	defs    map[string]Building
	homes   []Home
	byUID   map[string]Home
}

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

// Load 装载数据根的两张表（表缺席只有布局数据受影响，家园清单照常）。
func Load(root string) *Catalog {
	c := &Catalog{Root: root, layouts: map[int]*Layout{}, defs: map[string]Building{}}
	if data, ok := readRoot(root, FileBuilding); ok {
		_ = fskit.ParseItems([]byte(data), func(section, key, value string) error {
			def := c.defs[section]
			def.Name = section
			switch key {
			case "npc":
				def.NPC = strings.TrimSpace(value)
			case "select":
				for _, item := range strings.Split(value, ",") {
					if item = strings.TrimSpace(item); item != "" {
						def.Select = append(def.Select, item)
					}
				}
			}
			c.defs[section] = def
			return nil
		})
	}
	if data, ok := readRoot(root, FileBase); ok {
		_ = fskit.ParseItems([]byte(data), func(section, key, value string) error {
			id, err := strconv.Atoi(section)
			if err != nil {
				return nil
			}
			lay := c.layouts[id]
			if lay == nil {
				lay = &Layout{ID: id, Buildings: map[string]Building{}}
				c.layouts[id] = lay
			}
			head, nums := splitRow(value)
			switch {
			case key == "style":
				if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
					lay.Style = n
				}
			case strings.HasPrefix(key, "out_door_") && len(key) == 10 && nums != nil:
				// out_door_X / Y / Z / O 四件（out_door_max_level 不是坐标）。
				lay.Door[strings.IndexByte("XYZO", key[len(key)-1])] = nums[0]
			case key == "home_order_npc" && len(nums) >= 4:
				lay.Order = Building{Name: "home_order_npc", NPC: head, X: nums[0], Y: nums[1], Z: nums[2], Orient: nums[3]}
			case strings.HasPrefix(key, "building") && len(nums) >= 4:
				lay.Buildings[head] = Building{Name: head, NPC: c.defs[head].NPC, Select: c.defs[head].Select,
					X: nums[0], Y: nums[1], Z: nums[2], Orient: nums[3]}
			}
			return nil
		})
	}
	c.homes = make([]Home, 0, len(panelHomes)+1)
	c.byUID = make(map[string]Home, len(panelHomes)+1)
	for _, h := range append(append([]Home{}, panelHomes...), sampleHome) {
		if h.MaxStay == 0 {
			h.MaxStay = sampleHome.MaxStay
		}
		c.homes = append(c.homes, h)
		c.byUID[h.UID] = h
	}
	return c
}

// splitRow 「名,数,数,…」→ 名与后面的数；整值是一个数（落点四件）→ 空名与这一个数。
// 没有可解的数＝nil。
func splitRow(value string) (string, []float64) {
	name, rest, found := strings.Cut(value, ",")
	if !found {
		if f, err := strconv.ParseFloat(strings.TrimSpace(name), 64); err == nil {
			return "", []float64{f}
		}
		return strings.TrimSpace(name), nil
	}
	var nums []float64
	for _, p := range strings.Split(rest, ",") {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			break
		}
		nums = append(nums, f)
	}
	return strings.TrimSpace(name), nums
}

// Layout 户型（缺表 / 缺节 false）。
func (c *Catalog) Layout(id int) (Layout, bool) {
	if c == nil {
		return Layout{}, false
	}
	lay := c.layouts[id]
	if lay == nil {
		return Layout{}, false
	}
	return *lay, true
}

// Find 按家园 UID 查。
func (c *Catalog) Find(uid string) (Home, bool) {
	if c == nil {
		return Home{}, false
	}
	h, ok := c.byUID[uid]
	return h, ok
}

// ByOwner 按主人名查（同主多处按清单序）。
func (c *Catalog) ByOwner(name string) []Home {
	if c == nil {
		return nil
	}
	var out []Home
	for _, h := range c.homes {
		if h.OwnerName == name && name != "" {
			out = append(out, h)
		}
	}
	return out
}

// Homes 全部家园（清单序；内部切片，调用方勿改）。
func (c *Catalog) Homes() []Home {
	if c == nil {
		return nil
	}
	return c.homes
}

// readRoot 读数据根下的散文件 / rep 层文件并转 UTF-8。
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
