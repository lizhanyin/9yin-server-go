package fssoloworld

// gmswitch.go gm switch：全服函数门开关的读数与开关（无目标玩家）——运维面板
// 「功能开关」页（gmpanel pages/switch.js）的数据源。两类开关都是进程级热值、不落盘，
// world 重启回各自 env：
//
//	gm switch                              全量读数（行协议，面板用；见 gmSwitchDump）
//	gm switch list                         活动开关的人读清单
//	gm switch open <号>… | close <号>…|*   活动开关（函数门 27；一次可带多个号，close * 全关）
//	gm switch jyz [stage <阶段>] [active <章>]   九阴志全服阶段（函数门 22 / 33）读数 / 设定
//
// 开关名取客户端字表 text/chineses/*.idres 的 desc_switch_<号>：desc.idres 为主，同目录
// desc2 / desc3 / interface 三张同键字表补缺（四张表的键互不重叠，2026-12 清点共 712 个键：
// 701 个数字号 + 11 个字母键）；字表里没登、只在任务条件里出现的开关只列号。字表大的
// 近二十万条，只留
// desc_switch_ 前缀的行，按（数据根, 四张表的 mtime + size）缓存——改了字表不用重启。

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// gmSwitchUsage gm switch 的用法行；带 >end 收尾（面板的应答读取见 end 即回，不等空闲窗口）。
const gmSwitchUsage = ">usage: gm switch [list | open <号>… | close <号>…|* | jyz [stage <阶段>] [active <章>]]\r>end\r"

// gmSwitchCommand 见文件头。
func (s *Server) gmSwitchCommand(nc net.Conn, fields []string) {
	if len(fields) < 2 {
		s.gmSwitchDump(nc)
		return
	}
	switch strings.ToLower(fields[1]) {
	case "list":
		s.gmSwitchList(nc)
	case "open", "close":
		s.gmSwitchToggle(nc, strings.ToLower(fields[1]), fields[2:])
	case "jyz":
		s.gmSwitchJyz(nc, fields[2:])
	default:
		fmt.Fprint(nc, gmSwitchUsage)
	}
}

/* ---------------- 活动开关（函数门 27） ---------------- */

// gmSwitchToggle gm switch open / close <号>…：换一套开着的活动开关，开了 / 关了之后在线
// 玩家按新开关重判带函数门 27 条件的任务。close * 全关。
func (s *Server) gmSwitchToggle(nc net.Conn, action string, ids []string) {
	if len(ids) == 0 {
		fmt.Fprint(nc, gmSwitchUsage)
		return
	}
	next := slices.Clone(openActivitySwitches())
	if action == "close" && slices.Contains(ids, "*") {
		next = next[:0]
	}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id == "" || strings.ContainsAny(id, "*\t") { // * 只认 close 单独一个；tab 不是号
			continue
		}
		next = slices.DeleteFunc(next, func(v string) bool { return v == id })
		if action == "open" {
			next = append(next, id)
		}
	}
	sort.Strings(next)
	s.activitySwitchesSet(next)
	fmt.Fprintf(nc, ">gm switch %s %s：现在开着 %v\r>end\r", action, strings.Join(ids, " "), next)
}

// switchRow 一个活动开关的读数行。
type switchRow struct {
	id    string // 开关号（函数门 27 的 Para2）
	name  string // 字表名（没登为空）
	tasks int    // 带它的条件的任务数
	open  bool   // 开着
}

// switchRows 活动开关的读数行：字表里的全部开关 ∪ 任务条件里带而字表没登的开关号；数字号
// 按数值升序在前，其余按字典序在后。
func switchRows(names map[string]string, counts map[string]int, open []string) []switchRow {
	ids := map[string]bool{}
	for id := range names {
		ids[id] = true
	}
	lowered := make(map[string]int, len(counts))
	for id, n := range counts {
		lowered[strings.ToLower(id)] += n
		ids[strings.ToLower(id)] = true
	}
	rows := make([]switchRow, 0, len(ids))
	for id := range ids {
		rows = append(rows, switchRow{id: id, name: names[id], tasks: lowered[id], open: slices.Contains(open, id)})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, aerr := strconv.Atoi(rows[i].id)
		b, berr := strconv.Atoi(rows[j].id)
		if aerr != nil || berr != nil {
			if aerr != berr {
				return berr != nil // 数字号在前
			}
			return rows[i].id < rows[j].id
		}
		return a < b
	})
	return rows
}

// switchCounts 读数行里开着的个数与带任务条件的个数。
func switchCounts(rows []switchRow) (on, gated int) {
	for _, r := range rows {
		if r.open {
			on++
		}
		if r.tasks > 0 {
			gated++
		}
	}
	return on, gated
}

// gmSwitchList gm switch list：活动开关的人读清单（全量，带任务数与字表名）。
func (s *Server) gmSwitchList(nc net.Conn) {
	open := openActivitySwitches()
	rows := switchRows(switchNameTable(), s.funcGateTasks().switches, open)
	on, gated := switchCounts(rows)
	var b strings.Builder
	fmt.Fprintf(&b, ">gm switch：开着 %v（启动环境变量 NINEYIN_ACTIVITY_SWITCHES=%q；缺省全关）\r", open,
		strings.TrimSpace(os.Getenv("NINEYIN_ACTIVITY_SWITCHES")))
	fmt.Fprintf(&b, ">  共 %d 个开关（开 %d，带任务条件的 %d）；名字取 %s 的 %s<号>\r", len(rows), on, gated,
		gmSwitchNamesSource(), switchNamePrefix)
	for _, r := range rows {
		state := "关"
		if r.open {
			state = "开"
		}
		fmt.Fprintf(&b, ">  开关 %s [%s] 带它的条件的任务 %d 条", r.id, state, r.tasks)
		if r.name != "" {
			b.WriteString("  " + r.name)
		}
		b.WriteString("\r")
	}
	b.WriteString(">end\r")
	fmt.Fprint(nc, b.String())
}

/* ---------------- 函数门任务计数 ---------------- */

// funcGateCounts 带本服认得的函数门条件的任务数：接取与提交条件都算，一条任务对同一参数
// 只记一次。
type funcGateCounts struct {
	switches map[string]int // 活动开关：开关号（函数门 27 的 Para2）→ 任务数
	chapters map[string]int // 九阴志：章号（函数门 22 / 33 的 Para2，两门并计）→ 任务数
}

// funcGateTasks 任务目录里带函数门 27（活动开关）/ 22、33（九阴志）条件的任务数。任务目录
// 或规则表缺席回空表。
func (s *Server) funcGateTasks() funcGateCounts {
	out := funcGateCounts{switches: map[string]int{}, chapters: map[string]int{}}
	catalog := s.npcTaskCatalogOf()
	evaluator := s.taskGateEvaluator(catalog)
	if catalog == nil || evaluator == nil {
		return out
	}
	catalog.EachTask(func(task taskdata.Task) bool {
		seen := map[string]bool{}
		for _, id := range append(append([]string(nil), task.AcceptLimits...), task.SubmitLimits...) {
			for _, leafID := range evaluator.Leaves(id) {
				leaf, ok := evaluator.Leaf(leafID)
				if !ok || leaf.Type != "19" {
					continue
				}
				var table map[string]int
				key := leaf.Para[0] + " " + strings.TrimSpace(leaf.Para[1])
				switch leaf.Para[0] {
				case "27":
					table = out.switches
				case "22", "33":
					table, key = out.chapters, "jyz "+strings.TrimSpace(leaf.Para[1]) // 两门同指一章：一条任务只记一次
				default:
					continue
				}
				arg := strings.TrimSpace(leaf.Para[1])
				if arg == "" || seen[key] {
					continue
				}
				seen[key] = true
				table[arg]++
			}
		}
		return true
	})
	return out
}

/* ---------------- 全量读数（面板「功能开关」页） ---------------- */

// gmSwitchDump gm switch（裸命令）：面板「功能开关」页的全量读数。行协议（面板 echocli 已
// 剥前导 >；data.js parseSwitchLines）：
//
//	gm switch: 开关 N 个（开 K，带任务条件的 J）；九阴志 T 章，阶段 S   计数头（以它为界：旧版
//	                                                       world 的用法行、面板的错误文本不成清单）
//	jyz|章数|阶段|进行中章|设阶段|设进行中章|env|下发章数     九阴志（前两个是生效值；env 未设为空）
//	chapter|章|名|开启条件条数|完成结果条数|任务数           一行一章
//	switch|号|开 1/0|任务数|名                             一行一个开关（名在末列：名里不带 |）
//	end
func (s *Server) gmSwitchDump(nc net.Conn) {
	gates := s.funcGateTasks()
	rows := switchRows(switchNameTable(), gates.switches, openActivitySwitches())
	on, gated := switchCounts(rows)
	c := s.jyzCatalog()
	stage, active := jyzStageOf(c.Len())
	jyzMu.Lock()
	setStage, setActive := jyzStage, jyzActive // 设值（回显要打设的那个；0 / -1＝没设）
	jyzMu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, ">gm switch: 开关 %d 个（开 %d，带任务条件的 %d）；九阴志 %d 章，阶段 %d\r", len(rows), on, gated, c.Len(), stage)
	fmt.Fprintf(&b, ">jyz|%d|%d|%d|%d|%d|%s|%d\r", c.Len(), stage, active, setStage, setActive,
		strings.TrimSpace(os.Getenv(jyzStageEnv)), jyzEmitted(c.Len(), stage, active))
	for _, ch := range c.Chapters {
		fmt.Fprintf(&b, ">chapter|%d|%s|%d|%d|%d\r", ch.Index, switchSafeName(ch.Name), ch.Events, ch.Results, gates.chapters[strconv.Itoa(ch.Index)])
	}
	for _, r := range rows {
		fmt.Fprintf(&b, ">switch|%s|%d|%d|%s\r", r.id, onOff(r.open), r.tasks, r.name)
	}
	b.WriteString(">end\r")
	fmt.Fprint(nc, b.String())
}

func onOff(on bool) int {
	if on {
		return 1
	}
	return 0
}

/* ---------------- 九阴志阶段（函数门 22 / 33） ---------------- */

// gmSwitchJyz gm switch jyz [stage <阶段>] [active <章>]：九阴志全服阶段的读数 / 设定（无目标
// 玩家；阶段本就是进程级的一个数，gm jyz 只是改完只给目标重收 419）。两个动作可同给、
// 一并生效；没给动作只读数。设定后在线玩家按新阶段重判带九阴志函数门（22 / 33）条件的
// 任务并重收 419（jiuyinzhi.go jyzStageApplied）。
func (s *Server) gmSwitchJyz(nc net.Conn, args []string) {
	jyzMu.Lock()
	stage, active := jyzStage, jyzActive
	jyzMu.Unlock()
	setStage, setActive := false, false
	for i := 0; i < len(args); i++ {
		if i+1 >= len(args) {
			fmt.Fprint(nc, gmSwitchUsage)
			return
		}
		value, err := strconv.ParseInt(args[i+1], 10, 32)
		if err != nil {
			fmt.Fprintf(nc, ">gm switch jyz: %q 不是整数\r>end\r", args[i+1])
			return
		}
		switch strings.ToLower(args[i]) {
		case "stage":
			stage, setStage = int32(value), true
		case "active":
			active, setActive = int32(value), true
		default:
			fmt.Fprint(nc, gmSwitchUsage)
			return
		}
		i++
	}
	if setStage || setActive {
		jyzMu.Lock()
		jyzStage, jyzActive = stage, active
		jyzMu.Unlock()
		s.jyzStageApplied(nil)
	}
	fmt.Fprintf(nc, ">gm switch jyz: %s\r>end\r", s.jyzStatusText())
}

/* ---------------- 开关名字表（desc_switch_<号>） ---------------- */

// switchNameTables 开关名字表（客户端 text/chineses 下；先到的表胜出，键不分大小写）。
var switchNameTables = []string{"desc.idres", "desc2.idres", "desc3.idres", "interface.idres"}

// switchNamePrefix 字表里开关名的键前缀：desc_switch_<号>=<名>。
const switchNamePrefix = "desc_switch_"

var (
	switchNameRoots  = skillDataRoots // 数据根候选（测试缝：夹具只给自己的临时根）
	switchNamesMu    sync.Mutex
	switchNamesStamp string            // 缓存对应的数据根与各表的 mtime + size（空 = 还没装）
	switchNames      map[string]string // 开关号（小写）→ 名
)

// switchNamesRoot 有开关名字表的数据根（先到的、带 desc.idres 的根胜出）；没有回空。
func switchNamesRoot() string {
	for _, root := range switchNameRoots() {
		if st, err := res.Stat(filepath.Join(root, "text", "chineses", switchNameTables[0])); err == nil && !st.IsDir() {
			return root
		}
	}
	return ""
}

// gmSwitchNamesSource 开关名字表所在（面板提示用）：数据根的 text/chineses；没有回「（字表缺席）」。
func gmSwitchNamesSource() string {
	if root := switchNamesRoot(); root != "" {
		return filepath.ToSlash(filepath.Join(root, "text", "chineses"))
	}
	return "（字表缺席）"
}

// switchNameTable 开关名表：开关号（小写）→ 名。按（数据根, 各表 mtime + size）缓存，没装过 /
// 字表动过就重扫；一张表都读不到回空表且不缓存（数据根可能稍后才可解析）。
func switchNameTable() map[string]string {
	root := switchNamesRoot()
	stamp := root
	dir := filepath.Join(root, "text", "chineses")
	for _, name := range switchNameTables {
		mtime, size := int64(0), int64(0)
		if st, err := res.Stat(filepath.Join(dir, name)); err == nil {
			mtime, size = st.ModTime().UnixNano(), st.Size()
		}
		stamp += fmt.Sprintf("\x00%s:%d:%d", name, mtime, size)
	}
	switchNamesMu.Lock()
	defer switchNamesMu.Unlock()
	if switchNames != nil && switchNamesStamp == stamp {
		return switchNames
	}
	names := scanSwitchNames(dir)
	if names == nil {
		return map[string]string{}
	}
	switchNames, switchNamesStamp = names, stamp
	return names
}

// warmSwitchNames 启动预热开关名表（StartEcho 起协程跑）：头一回 gm switch 不在事件循环上
// 现扫四张字表（共四十余 MB）。字表缺席 / 早已装好都是空转。
func warmSwitchNames() {
	if switchNamesRoot() == "" {
		return
	}
	switchNameTable()
}

// switchNamesReset 清开关名表缓存（测试缝）。
func switchNamesReset() {
	switchNamesMu.Lock()
	switchNamesStamp, switchNames = "", nil
	switchNamesMu.Unlock()
}

// scanSwitchNames 扫一个目录下的开关名字表：只留 desc_switch_ 前缀的行，键统一小写、先到的
// 表胜出；行口径同 sharedata.MergeIDresLines。一张都读不到回 nil。
func scanSwitchNames(dir string) map[string]string {
	names := map[string]string{}
	read := 0
	for _, name := range switchNameTables {
		data, err := sharedata.ReadTextFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		read++
		for len(data) > 0 {
			end := bytes.IndexByte(data, '\n')
			var line []byte
			if end < 0 {
				line, data = data, nil
			} else {
				line, data = data[:end], data[end+1:]
			}
			line = bytes.TrimSpace(bytes.TrimSuffix(line, []byte("\r")))
			if !bytes.HasPrefix(line, []byte(switchNamePrefix)) {
				continue
			}
			key, value, ok := bytes.Cut(line, []byte("="))
			if !ok {
				continue
			}
			id := strings.ToLower(string(bytes.TrimSpace(bytes.TrimPrefix(key, []byte(switchNamePrefix)))))
			if _, exists := names[id]; id != "" && !exists {
				names[id] = switchSafeName(string(bytes.TrimSpace(value)))
			}
		}
	}
	if read == 0 {
		return nil
	}
	return names
}

// switchSafeName 字表名进行协议：| 换成全角（列分隔符），控制字符去掉。
func switchSafeName(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '|':
			return '｜'
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, strings.TrimSpace(name))
}
