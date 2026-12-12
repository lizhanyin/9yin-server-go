// Package reputedata 声望等级表（share/rule/repute_level.ini）。
//
// 表的写法：
//
//	[Level]            缺省档：等级 → 该级的起始数值（1=0、2=700、3=5483…16 级）
//	[Repute]           r=声望名——走缺省档的声望
//	[repute_xxx]       某个声望自己的档（同 [Level] 的写法；缺的等级沿用缺省档）
//	[repute_max_value] 声望名=数值上限（表里注释：不配的以 repute_reduction.ini
//	                   的 max_repute 为准）
//
// Repute_Record 的第三格就是等级，不是标志位：接取条件 Type 5 Para1=2「声望等级
// ≥ N」读它，客户端 form_task_main 也按它显示等级；官服引导抓包里新声望行第三格
// 1、再战江湖奖励（江湖声望 700）第三格 2——700 正是缺省档的 2 级起点。此前本服
// 把它当标志列写死 1（任务奖励）/ 2（跳过引导），数值看着对，含义不对。
package reputedata

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// Table 一份声望等级表。
type Table struct {
	// levels 缺省档：下标＝等级-1，值＝该级的起始数值。
	levels []int64
	// byRepute 各声望自己的档（同 levels 的排法）。
	byRepute map[string][]int64
	// maxValues [repute_max_value]。
	maxValues map[string]int64
}

// Load 读 share/rule/repute_level.ini；表缺席返回错误。
func Load(root string) (*Table, error) {
	path := filepath.Join(root, "share", "rule", "repute_level.ini")
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil, fmt.Errorf("reputedata: 缺 repute_level.ini: %w", err)
	}
	t := &Table{byRepute: map[string][]int64{}, maxValues: map[string]int64{}}
	ladders := map[string][]int64{} // 各节（[Level] 与各声望）的档
	err = fskit.ParseItems(data, func(section, key, value string) error {
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if section == "repute_max_value" {
			if n, err := strconv.ParseInt(value, 10, 64); err == nil && key != "" {
				t.maxValues[key] = n
			}
			return nil
		}
		if section != "Level" && !strings.HasPrefix(section, "repute_") {
			return nil // [Repute]（走缺省档的名单）与注释行
		}
		level, err := strconv.Atoi(key)
		if err != nil || level < 1 || level > 64 {
			return nil
		}
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 0 {
			return nil
		}
		ladder := ladders[section]
		for len(ladder) < level {
			ladder = append(ladder, -1) // 该级没写：求等级时沿用缺省档
		}
		ladder[level-1] = n
		ladders[section] = ladder
		return nil
	})
	if err != nil {
		return nil, err
	}
	t.levels = ladders["Level"]
	if len(t.levels) == 0 {
		return nil, fmt.Errorf("reputedata: %s 没有 [Level] 档", path)
	}
	for section, ladder := range ladders {
		if section != "Level" {
			t.byRepute[section] = ladder
		}
	}
	return t, nil
}

// Level 声望数值对应的等级：最大的一个「起始数值 ≤ count」的档；没有记录按 1 级。
// 名字不认识（表里没有自己的档）走缺省档。nil 表按 1。
func (t *Table) Level(name string, count int64) int32 {
	thresholds := t.levelsOf(name)
	level := int32(1)
	for i, start := range thresholds {
		if start >= 0 && count >= start {
			level = int32(i + 1)
		}
	}
	return level
}

// Threshold 某级的起始数值；level 越界给最靠边那一级的。
func (t *Table) Threshold(name string, level int) int64 {
	thresholds := t.levelsOf(name)
	if level < 1 {
		level = 1
	}
	if level > len(thresholds) {
		level = len(thresholds)
	}
	return thresholds[level-1]
}

// Max 声望数值上限（[repute_max_value]）；没配 ok=false。
func (t *Table) Max(name string) (int64, bool) {
	if t == nil {
		return 0, false
	}
	n, ok := t.maxValues[name]
	return n, ok
}

// MaxLevels 缺省档的级数。
func (t *Table) MaxLevels() int { return len(t.levels) }

// levelsOf 某个声望的档：自己的档，缺的等级用缺省档补；都不够长的按最后一档。
func (t *Table) levelsOf(name string) []int64 {
	if t == nil {
		return []int64{0}
	}
	own := t.byRepute[name]
	if len(own) == 0 {
		return t.levels
	}
	out := make([]int64, max(len(own), len(t.levels)))
	for i := range out {
		switch {
		case i < len(own) && own[i] >= 0:
			out[i] = own[i]
		case i < len(t.levels):
			out[i] = t.levels[i]
		default:
			out[i] = -1
		}
	}
	return out
}

// Reputes 表里有自己的档的声望名（升序）——排查用。
func (t *Table) Reputes() []string {
	names := make([]string, 0, len(t.byRepute))
	for name := range t.byRepute {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
