package schooldata

// schooldata.go 门派数据面：数据根 share 下的六张表（路径式读取：散文件 > 高层 rep >
// 低层 rep；UTF-8 / GBK 自适应）。表缺席＝空目录——拜师任务照样按任务主表的
// EnterSchool 列入门（门派代码取不到的只留痕），其余查询面回落空。
//
//	task/task/task_school_lead.ini   [school_x] 门派引导：EnterTaskList 进入门派任务
//	                                 （完成即入门）、FirstTask 引导第一个任务、TaskList
//	                                 引导列表、PostID 奖励、SchoolFirstTask 剧情第一个任务
//	rule/school_leave_guide.ini      [school_x] <方式>=<任务号>：离开门派的指引任务
//	                                 （方式号＝玩家属性 LeaveSchoolType：1 叛师 / 2 下山；
//	                                 客户端文本 ui_leaveschool_1 叛师、_2 下山、_3 易容）
//	task/task/betrayschooltask.ini   [门派|势力|新门派] 叛出清理：UnCompleteTask 清完成位、
//	                                 UnCompletePlot 清剧情段、GiveupRound 放弃的环、
//	                                 5NeiTask 五内任务（清武学未建模，只装载）
//	task/task/joinschooltask.ini    [newschool_x] 入门删除任务：AcceptTask 删承接表、
//	                                 CompleteTask 删完成表
//	rule/new_school.ini              [newschool_x] school=<关联门派>
//	task/origin/origin_delete.ini    [<分组>] r=<身份号>：离开这个分组（门派 / 势力 /
//	                                 新门派；另有帮会、婚姻、师徒分组，未建模）时删的身份
//
// 门派代码就是节名：school_shaolin 一类是门派、newschool_gumu 一类是新门派、
// force_taohua 一类是势力（客户端 custom_handler.lua is_new_school / is_force 同一张
// 名单）。势力的入门 / 退出另有一套表（forceschool/joinforce.ini、leave.ini）未建模。

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// Guide 一个门派的引导行（task_school_lead.ini 的 [school_x] 节）。
type Guide struct {
	School     string  // 门派代码（节名）
	EnterTasks []int32 // EnterTaskList：进入门派任务，完成即入门
	FirstTask  int32   // FirstTask：门派引导第一个任务
	Tasks      []int32 // TaskList：门派引导任务列表
	PostID     int32   // PostID：奖励
	// SchoolFirstTask SchoolFirstTask：剧情第一个任务。
	SchoolFirstTask int32
}

// LeaveGuide 一个离开方式的指引任务（school_leave_guide.ini 的一行）。
type LeaveGuide struct {
	Way  int32 // 离开方式（LeaveSchoolType：1 叛师 / 2 下山）
	Task int32 // 指引任务号（承接它开始离开流程）
}

// Betray 一个分组的叛出清理行（betrayschooltask.ini 的节）。
type Betray struct {
	Group           string
	UnCompleteTasks []int32 // UnCompleteTask：清完成位
	UnCompletePlots []int32 // UnCompletePlot：清剧情段
	GiveupRounds    []int32 // GiveupRound：放弃的环
	FiveNeiTasks    []int32 // 5NeiTask：五内任务（只装载）
}

// JoinClean 一个新门派的入门清理行（joinschooltask.ini 的节）。
type JoinClean struct {
	Group         string
	AcceptTasks   []int32 // AcceptTask：删承接表
	CompleteTasks []int32 // CompleteTask：删完成表
}

// Catalog 门派表（nil 安全——查询面回落空）。
type Catalog struct {
	guides     []Guide
	bySchool   map[string]Guide
	enterTasks map[int32]string        // 进入门派任务号 → 门派代码
	leaveGuide map[string][]LeaveGuide // 门派代码 → 离开方式（按方式号升序）
	betrays    map[string]Betray       // 分组代码 → 叛出清理
	joinCleans map[string]JoinClean    // 新门派代码 → 入门清理
	related    map[string]string       // 新门派代码 → 关联门派
	originDel  map[string][]int32      // origin_delete.ini 分组 → 身份号（升序）
	known      map[string]bool         // 各表里出现过的代码
	source     string                  // 装载来源（trace 用）
}

// Load 数据根装载（root 空＝空目录）。
func Load(root string) *Catalog {
	c := &Catalog{
		bySchool:   map[string]Guide{},
		enterTasks: map[int32]string{},
		leaveGuide: map[string][]LeaveGuide{},
		betrays:    map[string]Betray{},
		joinCleans: map[string]JoinClean{},
		related:    map[string]string{},
		originDel:  map[string][]int32{},
		known:      map[string]bool{},
	}
	if strings.TrimSpace(root) == "" {
		c.source = "empty"
		return c
	}
	share := filepath.Join(root, "share")
	c.loadGuides(readRoot(filepath.Join(share, "task", "task"), "task_school_lead.ini"))
	c.loadLeaveGuides(readRoot(filepath.Join(share, "rule"), "school_leave_guide.ini"))
	c.loadBetrays(readRoot(filepath.Join(share, "task", "task"), "betrayschooltask.ini"))
	c.loadJoinCleans(readRoot(filepath.Join(share, "task", "task"), "joinschooltask.ini"))
	c.loadRelated(readRoot(filepath.Join(share, "rule"), "new_school.ini"))
	c.loadOriginDeletes(readRoot(filepath.Join(share, "task", "origin"), "origin_delete.ini"))
	c.source = root
	if len(c.known) == 0 {
		c.source = "empty"
	}
	return c
}

// loadGuides task_school_lead.ini：每节一行；EnterTaskList 另建「入门任务 → 门派」索引。
func (c *Catalog) loadGuides(raw string) {
	guides := map[string]*Guide{}
	for row := range namedSections(raw) {
		g := guides[row.group]
		if g == nil {
			g = &Guide{School: row.group}
			guides[row.group] = g
		}
		switch row.key {
		case "entertasklist":
			g.EnterTasks = append(g.EnterTasks, parseIDs(row.value)...)
		case "firsttask":
			g.FirstTask = firstID(row.value)
		case "tasklist":
			g.Tasks = append(g.Tasks, parseIDs(row.value)...)
		case "postid":
			g.PostID = firstID(row.value)
		case "schoolfirsttask":
			g.SchoolFirstTask = firstID(row.value)
		}
	}
	for _, group := range sortedKeys(guides) {
		g := guides[group]
		c.guides = append(c.guides, *g)
		c.bySchool[group] = *g
		c.known[group] = true
		for _, id := range g.EnterTasks {
			if _, taken := c.enterTasks[id]; !taken {
				c.enterTasks[id] = group
			}
		}
	}
}

// loadLeaveGuides school_leave_guide.ini：[school_x] <方式>=<任务号>。
func (c *Catalog) loadLeaveGuides(raw string) {
	for row := range namedSections(raw) {
		way, err := strconv.ParseInt(row.key, 10, 32)
		task := firstID(row.value)
		if err != nil || way <= 0 || task <= 0 {
			continue
		}
		list := c.leaveGuide[row.group]
		if slices.ContainsFunc(list, func(g LeaveGuide) bool { return g.Way == int32(way) }) {
			continue // 同方式写多行只留第一条
		}
		c.leaveGuide[row.group] = append(list, LeaveGuide{Way: int32(way), Task: task})
		c.known[row.group] = true
	}
	for group, list := range c.leaveGuide {
		slices.SortFunc(list, func(a, b LeaveGuide) int { return int(a.Way - b.Way) })
		c.leaveGuide[group] = list
	}
}

// loadBetrays betrayschooltask.ini。
func (c *Catalog) loadBetrays(raw string) {
	for row := range namedSections(raw) {
		b := c.betrays[row.group]
		b.Group = row.group
		switch row.key {
		case "uncompletetask":
			b.UnCompleteTasks = append(b.UnCompleteTasks, parseIDs(row.value)...)
		case "uncompleteplot":
			b.UnCompletePlots = append(b.UnCompletePlots, parseIDs(row.value)...)
		case "giveupround":
			b.GiveupRounds = append(b.GiveupRounds, parseIDs(row.value)...)
		case "5neitask":
			b.FiveNeiTasks = append(b.FiveNeiTasks, parseIDs(row.value)...)
		default:
			continue
		}
		c.betrays[row.group] = b
		c.known[row.group] = true
	}
}

// loadJoinCleans joinschooltask.ini。
func (c *Catalog) loadJoinCleans(raw string) {
	for row := range namedSections(raw) {
		j := c.joinCleans[row.group]
		j.Group = row.group
		switch row.key {
		case "accepttask":
			j.AcceptTasks = append(j.AcceptTasks, parseIDs(row.value)...)
		case "completetask":
			j.CompleteTasks = append(j.CompleteTasks, parseIDs(row.value)...)
		default:
			continue
		}
		c.joinCleans[row.group] = j
		c.known[row.group] = true
	}
}

// loadRelated new_school.ini：[newschool_x] school=<关联门派>。
func (c *Catalog) loadRelated(raw string) {
	for row := range namedSections(raw) {
		if row.key != "school" || row.value == "" {
			continue
		}
		c.related[row.group] = row.value
		c.known[row.group] = true
		c.known[row.value] = true
	}
}

// loadOriginDeletes origin_delete.ini：[<分组>] 多行 r=<身份号>。
func (c *Catalog) loadOriginDeletes(raw string) {
	for row := range namedSections(raw) {
		if row.key != "r" {
			continue
		}
		if id := firstID(row.value); id > 0 && !slices.Contains(c.originDel[row.group], id) {
			c.originDel[row.group] = append(c.originDel[row.group], id) // 分组含帮会 / 婚姻 / 师徒，不算门派代码
		}
	}
	for group, ids := range c.originDel {
		slices.Sort(ids)
		c.originDel[group] = ids
	}
}

// Guides 全部门派引导行（按门派代码升序）。
func (c *Catalog) Guides() []Guide {
	if c == nil {
		return nil
	}
	return c.guides
}

// Guide 按门派代码查引导行。
func (c *Catalog) Guide(code string) (Guide, bool) {
	if c == nil {
		return Guide{}, false
	}
	g, ok := c.bySchool[norm(code)]
	return g, ok
}

// SchoolOfEnterTask 一个任务是不是进某个门派的任务（EnterTaskList）；是的话给出
// 门派代码。同一任务写在两个门派下时取代码升序在前的。
func (c *Catalog) SchoolOfEnterTask(taskID int) (string, bool) {
	if c == nil || taskID <= 0 {
		return "", false
	}
	code, ok := c.enterTasks[int32(taskID)]
	return code, ok
}

// LeaveGuides 一个门派的离开指引（按方式号升序）。
func (c *Catalog) LeaveGuides(code string) []LeaveGuide {
	if c == nil {
		return nil
	}
	return c.leaveGuide[norm(code)]
}

// LeaveTask 一个门派某种离开方式的指引任务号。
func (c *Catalog) LeaveTask(code string, way int32) (int32, bool) {
	for _, g := range c.LeaveGuides(code) {
		if g.Way == way {
			return g.Task, true
		}
	}
	return 0, false
}

// Betray 一个分组（门派 / 势力 / 新门派）的叛出清理行。
func (c *Catalog) Betray(code string) (Betray, bool) {
	if c == nil {
		return Betray{}, false
	}
	b, ok := c.betrays[norm(code)]
	return b, ok
}

// JoinClean 一个新门派的入门清理行。
func (c *Catalog) JoinClean(code string) (JoinClean, bool) {
	if c == nil {
		return JoinClean{}, false
	}
	j, ok := c.joinCleans[norm(code)]
	return j, ok
}

// RelatedSchool 新门派的关联门派（new_school.ini）。
func (c *Catalog) RelatedSchool(newSchool string) (string, bool) {
	if c == nil {
		return "", false
	}
	code, ok := c.related[norm(newSchool)]
	return code, ok
}

// OriginDeletes 离开一个分组时删掉的身份号（升序）。
func (c *Catalog) OriginDeletes(group string) []int32 {
	if c == nil {
		return nil
	}
	return c.originDel[norm(group)]
}

// Known 这个代码是门派表里的一个门派 / 新门派 / 势力（引导行、进门派任务、离开指引、
// 叛出清理、入门清理、关联门派里出现过；origin_delete.ini 的帮会 / 婚姻 / 师徒分组
// 不算）。入门时认不认看它。
func (c *Catalog) Known(code string) bool {
	return c != nil && c.known[norm(code)]
}

// Len 门派引导表的行数。
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.guides)
}

// Source 装载来源（数据根；空目录＝"empty"）。
func (c *Catalog) Source() string {
	if c == nil {
		return "empty"
	}
	return c.source
}

var (
	cacheMu   sync.Mutex
	cacheKey  string
	cacheInst *Catalog
)

// LoadCached 进程级缓存（按根串键；重复根直接返回）。
func LoadCached(root string) *Catalog {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if cacheInst != nil && cacheKey == root {
		return cacheInst
	}
	cacheKey, cacheInst = root, Load(root)
	return cacheInst
}

// ResetCache 清缓存（测试缝）。
func ResetCache() {
	cacheMu.Lock()
	cacheKey, cacheInst = "", nil
	cacheMu.Unlock()
}

// LeaveTypeName 离开方式的读数名（客户端文本 ui_leaveschool_<方式号>；0＝在门）。
func LeaveTypeName(way int32) string {
	switch way {
	case 1:
		return "叛师"
	case 2:
		return "下山"
	case 3:
		return "易容"
	}
	return "在门"
}

func norm(code string) string { return strings.ToLower(strings.TrimSpace(code)) }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// iniRow ini 的一行：节名（小写）、键（小写）、值。
type iniRow struct{ group, key, value string }

// namedSections 逐节逐行迭代。注释行（// ; #）跳过；同一键写多行的逐行给出
// （origin_delete.ini 的 r=<身份号> 就是这么写的）。
func namedSections(raw string) func(yield func(iniRow) bool) {
	return func(yield func(iniRow) bool) {
		group := ""
		for line := range splitLines(raw) {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
				continue
			}
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				group = norm(line[1 : len(line)-1])
				continue
			}
			key, value, found := strings.Cut(line, "=")
			if !found || group == "" {
				continue
			}
			if !yield(iniRow{group, strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)}) {
				return
			}
		}
	}
}

// isIDSep 任务号列表的分隔符（分号 / 逗号 / 竖线，表里三种都出现过）。
func isIDSep(r rune) bool { return r == ';' || r == ',' || r == '|' }

// parseIDs 任务号列表里的全部正整数。
func parseIDs(value string) []int32 {
	var out []int32
	for _, part := range strings.FieldsFunc(value, isIDSep) {
		if id := firstID(part); id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// firstID 一格里的第一个正整数（没有给 0）。
func firstID(value string) int32 {
	for _, part := range strings.FieldsFunc(value, isIDSep) {
		if n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 32); err == nil && n > 0 {
			return int32(n)
		}
	}
	return 0
}

// readRoot 数据根表读取（res 路径式；UTF-8 直通否则 GB18030；去 BOM）。缺席返回
// 空串（调用方按空面降级）。
func readRoot(dir, name string) string {
	raw, err := res.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	// 表头的 BOM（U+FEFF）去掉：它粘在第一行注释前面，注释判定认不出来。
	return strings.TrimPrefix(string(raw), string(rune(0xFEFF)))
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
