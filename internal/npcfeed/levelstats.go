package npcfeed

// levelstats.go 战斗行的等级对齐：把 NpcTemplate（战斗表）当「等级标准表」用，
// 给一条战斗行换算出它在别的等级上的数值列。
//
// 为什么需要：NPC 模板行（NpcConfig）的 Level 与它 FightID 指的战斗行 Level 大多
// 不是一回事——CloneNpc 12,706 行里 11,594 行不等。新手副本的打手 / 护院是 1 级、
// 迟谷 9 级、韩枫 11 级，FightID 都是 280（61 级的尉迟九骏：MaxLife 38056、Dodge
// 236、近战基值 1055）。官服抓包（初始账号登陆-完整引导-女，8032）里这几只的血量
// 是各自等级的标准值：打手 / 护院约 51、迟谷约 126、韩枫 198（8 点伤害一发掉 4%），
// 打手上限约 20 秒——官服按 NPC 行的等级取数，不是 38056。
//
// 标准值取法：同等级、普通强度（Intensity=3）的行，等级相关列逐列取众数；众数占比
// 到一半以上、且没与次高打平的等级是锚点。其余等级（行少、或几族怪各占一半——11 级
// 就有一族 MaxMana=0 的与普通族打平）按上下两个锚点插值，取占比过四分之一的候选值
// 里最接近的那个，没有候选就取低一侧锚点的值。只换数值列，AI、技能、掉落、标记
// 那些列不动。
//
// 缺省只有任务刷怪（fssoloworld/taskspawn.go）走这条对齐——常驻怪的属性仍按战斗行
// 原值；全量放开要先拿官服中高等级怪物对拍（新手村这三点是 1 / 9 / 11 级的低等级
// 样本）。

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// levelStatColumns 随等级走的战斗列（血蓝上限、命中 / 闪避 / 暴击、内外防、武器伤害、经验）。
var levelStatColumns = []string{
	"MaxLife", "MaxMana",
	"Dodge", "PhysicsAttackHit", "HitBase",
	"PhysicsCriticalStrike", "SolarCriticalStrike", "NeutralCriticalStrike", "LunarCriticalStrike", "PoisonCriticalStrike",
	"PhysicsShieldBase", "SolarMagicDefence", "NeutralMagicDefence", "LunarMagicDefence", "PoisonMagicDefence",
	"MeleeWeaponDamageBase", "MeleeWeaponDamageRand", "RangeWeaponDamageBase", "RangeWeaponDamageRand",
	"NpcExp",
}

const (
	// levelStatAnchorShare 众数占比到了就是锚点等级。
	levelStatAnchorShare = 0.5
	// levelStatCandidateShare 非锚点等级里，占比过这条线的值才算候选。
	levelStatCandidateShare = 0.25
)

// LevelStats 等级 → 列 → 标准值。
type LevelStats map[int]map[string]string

// AtLevel 战斗行在 level 级上的数值列：等级相同 / 这个等级没有标准值 / 没有哪一列
// 要换都原样返回；否则返回换过数值列的副本（Level 一并写成 level）。
func (st LevelStats) AtLevel(row CombatRow, level int) CombatRow {
	std, ok := st[level]
	if !ok || row.Int("Level") == level {
		return row
	}
	out := CombatRow{ID: row.ID, Attrs: make(map[string]string, len(row.Attrs)+2)}
	for name, value := range row.Attrs {
		out.Attrs[name] = value
	}
	changed := false
	for _, col := range levelStatColumns {
		if value, ok := std[col]; ok && out.Attrs[col] != value {
			out.Attrs[col], changed = value, true
		}
	}
	if !changed {
		return row
	}
	out.Attrs["Level"] = strconv.Itoa(level)
	if _, ok := out.Attrs["_EquipLevel"]; ok {
		out.Attrs["_EquipLevel"] = strconv.Itoa(level)
	}
	return out
}

// levelStatColumn 某等级的行在一列上的取值分布（整数列；缺席 / 非数值的行不计）。
type levelStatColumn struct {
	counts map[string]int
	total  int
}

// levelStatsOf 从战斗表归纳等级标准表（见文件头「标准值取法」）。
func levelStatsOf(combat map[string]CombatRow) LevelStats {
	type group map[string]*levelStatColumn
	groups := map[int]group{}
	for _, row := range combat {
		if strings.TrimSpace(row.Attrs["Intensity"]) != "3" {
			continue // 精英 / 首领档与没写强度的手调行不参与
		}
		level := row.Int("Level")
		if level <= 0 {
			continue
		}
		g := groups[level]
		if g == nil {
			g = group{}
			groups[level] = g
		}
		for _, col := range levelStatColumns {
			value := strings.TrimSpace(row.Attrs[col])
			if _, err := strconv.Atoi(value); err != nil {
				continue
			}
			if g[col] == nil {
				g[col] = &levelStatColumn{counts: map[string]int{}}
			}
			g[col].counts[value]++
			g[col].total++
		}
	}
	levels := make([]int, 0, len(groups))
	for level := range groups {
		levels = append(levels, level)
	}
	sort.Ints(levels)

	out := LevelStats{}
	for _, level := range levels {
		out[level] = map[string]string{}
	}
	for _, col := range levelStatColumns {
		// 锚点：众数占比达标的等级。
		anchor := map[int]int{} // 等级 → 标准值
		for _, level := range levels {
			if c := groups[level][col]; c != nil {
				if value, ok := c.mode(); ok && float64(c.counts[value]) >= levelStatAnchorShare*float64(c.total) {
					anchor[level], _ = strconv.Atoi(value)
				}
			}
		}
		if len(anchor) == 0 {
			continue
		}
		for i, level := range levels {
			if value, ok := anchor[level]; ok {
				out[level][col] = strconv.Itoa(value)
				continue
			}
			// 上下锚点与插值期望。
			low, high := -1, -1
			for j := i - 1; j >= 0 && low < 0; j-- {
				if _, ok := anchor[levels[j]]; ok {
					low = levels[j]
				}
			}
			for j := i + 1; j < len(levels) && high < 0; j++ {
				if _, ok := anchor[levels[j]]; ok {
					high = levels[j]
				}
			}
			switch {
			case low < 0:
				out[level][col] = strconv.Itoa(anchor[high])
				continue
			case high < 0:
				out[level][col] = strconv.Itoa(anchor[low])
				continue
			}
			expected := float64(anchor[low]) + (float64(anchor[high]-anchor[low]))*(float64(level-low)/float64(high-low))
			value := anchor[low]
			if c := groups[level][col]; c != nil {
				if nearest, ok := c.nearest(expected); ok {
					value = nearest
				}
			}
			out[level][col] = strconv.Itoa(value)
		}
	}
	for level, std := range out {
		if len(std) == 0 {
			delete(out, level)
		}
	}
	return out
}

// mode 占比最高的值（众数与次高打平的不算——两族怪各占一半时留给上下锚点插值去判；
// 没有取值返回 false）。
func (c *levelStatColumn) mode() (string, bool) {
	if c.total == 0 {
		return "", false
	}
	values := make([]string, 0, len(c.counts))
	for value := range c.counts {
		values = append(values, value)
	}
	sort.Slice(values, func(i, j int) bool {
		if c.counts[values[i]] != c.counts[values[j]] {
			return c.counts[values[i]] > c.counts[values[j]]
		}
		a, _ := strconv.Atoi(values[i])
		b, _ := strconv.Atoi(values[j])
		return a < b
	})
	if len(values) > 1 && c.counts[values[0]] == c.counts[values[1]] {
		return "", false
	}
	return values[0], true
}

// nearest 占比过 levelStatCandidateShare 的值里离 expected 最近的一个（相对距离；
// 平局取数值小的）；没有候选返回 false。
func (c *levelStatColumn) nearest(expected float64) (int, bool) {
	type candidate struct {
		value, count int
	}
	var list []candidate
	for value, count := range c.counts {
		if float64(count) >= levelStatCandidateShare*float64(c.total) {
			n, _ := strconv.Atoi(value)
			list = append(list, candidate{n, count})
		}
	}
	if len(list) == 0 {
		return 0, false
	}
	weight := math.Max(1, math.Abs(expected))
	sort.Slice(list, func(i, j int) bool {
		di, dj := math.Abs(float64(list[i].value)-expected)/weight, math.Abs(float64(list[j].value)-expected)/weight
		if di != dj {
			return di < dj
		}
		return list[i].value < list[j].value
	})
	return list[0].value, true
}

// ---- 进程级缓存（随 LoadStore 的数据根） ----

var (
	levelStatsOnce sync.Once
	levelStatsRoot string
	levelStats     LevelStats
	levelStatsErr  error
)

// LoadLevelStats 等级标准表（进程级缓存；数据根以首载为准，与 LoadStore 同锚：
// 换了数据根再来要，报错而不是给上一份的）。
func LoadLevelStats(root string) (LevelStats, error) {
	levelStatsOnce.Do(func() {
		if root == "" {
			levelStatsErr = fmt.Errorf("npcfeed: 数据根缺席")
			return
		}
		_, combatRows, err := LoadStore(root)
		if err != nil {
			levelStatsErr = err
			return
		}
		levelStatsRoot = root
		levelStats = levelStatsOf(combatRows)
		if len(levelStats) == 0 {
			levelStatsErr = fmt.Errorf("npcfeed: 战斗表里归纳不出等级标准值")
		}
	})
	if levelStatsErr != nil {
		return levelStats, levelStatsErr
	}
	if root != levelStatsRoot {
		return nil, fmt.Errorf("npcfeed: 等级标准表已锚定 %s（进程级缓存），拒绝改载 %s", levelStatsRoot, root)
	}
	return levelStats, nil
}
