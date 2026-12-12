package taskdata

// plot.go 剧情表（share/task/plot.ini）：一段剧情的关键任务。接取条件 Type 8
// Name=Plot_Completed「剧情 N 已完成」读的就是它——剧情表每节给 BeginTask /
// KeyTask（或 KeyTaskList）/ SubTaskList，关键任务交了这段剧情才算走完
// （真表 2026-12-11：1012 行、两百余节；[1]~[4] 是 KeyTaskList 写法，其余
// KeyTask 单值）。只给 share 源读；XML 产物根没有这张表，Plot_Completed 按
// 未置位。

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// LoadPlots 读 share/task/plot.ini：剧情号 → 关键任务号（升序去重）。
func LoadPlots(root string) (map[int][]int, error) {
	path := filepath.Join(root, "share", "task", "plot.ini")
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil, fmt.Errorf("taskdata: 缺 plot.ini: %w", err)
	}
	plots := map[int]map[int]bool{}
	err = fskit.ParseItems(data, func(section, key, value string) error {
		if key != "KeyTask" && key != "KeyTaskList" {
			return nil
		}
		plot, err := strconv.Atoi(strings.TrimSpace(section))
		if err != nil || plot <= 0 {
			return nil
		}
		if plots[plot] == nil {
			plots[plot] = map[int]bool{}
		}
		for _, id := range parseIDList(value) {
			plots[plot][id] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make(map[int][]int, len(plots))
	for plot, ids := range plots {
		if len(ids) == 0 {
			continue
		}
		out[plot] = make([]int, 0, len(ids))
		for id := range ids {
			out[plot] = append(out[plot], id)
		}
	}
	return out, nil
}

// SetPlots 给目录挂剧情表（LoadQuest 装载时调；夹具目录也可挂）。
func (c *Catalog) SetPlots(plots map[int][]int) {
	if c != nil {
		c.plots = plots
	}
}

// PlotKeyTasks 一段剧情的关键任务号（升序）；表里没有这段剧情给 nil。nil 接收者安全。
func (c *Catalog) PlotKeyTasks(plot int) []int {
	if c == nil {
		return nil
	}
	return c.plots[plot]
}

// PlotCount 目录里带关键任务的剧情段数。
func (c *Catalog) PlotCount() int {
	if c == nil {
		return 0
	}
	return len(c.plots)
}
