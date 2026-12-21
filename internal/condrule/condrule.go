// Package condrule 规则表条件的求值：rule/condition.ini 的基础条件经
// rule/condition_formula.ini 的公式组合（& 与、| 或、括号；& 优先于 |）。
//
// 数据根的 ini/rule/condition.xml / condition_formula.xml 是同一张表的 XML 写法（黑金客户端的写法，
// 引号里带没转义的 < > &，按宽松写法读），一并装上、只补 INI 没有的号：本服自己加的条件（状态类：
// InParry 格挡中、BufferContainer 在身状态、HPRatio …）写在那里，号段从 900001 起。
//
// 只收调用方直接引用的条件及其传递闭包（两张表四万多节，全装太浪费）。基础条件
// 按「Type + Name」归到一种读法（forms.go），读法决定从取值面的哪一接口取数：
//
//	属性比较   Type 1      玩家属性 Para1 "==" / "<>" / "!=" min[, max]（View.Prop）
//	容器       Type 2 / 3  容器里某个元素的个数 / 某个元素的某一列（Records.Container）
//	记录行     Type 4 / 5  记录表里键为 Para2 的那一行：主列（行不存在按 -1）/
//	                        第 Para1 列落在 [min,max]（Records.Cell）
//	位图       Type 8      Para1＝号；min=1 已置位、min=0 未置位（Records.Flag）
//	函数门     Type 19     Para1＝函数号、Para2＝参数（FuncView）
//	时间窗     Type 21/22/23 日期段 / 时刻段 / 星期段（Clock）
//
// Type 1 的三种比较：
//
//	Para1 "=="   属性值 == min
//	Para1 "<>"   区间：min ≤ 属性值 ≤ max（缺的一侧不设界——PowerLevel 分档
//	             1–10、11–20……91–100、101+）
//	Para1 "!="   属性值 != min
//	Not=1        结果取反；属性取不到＝不满足（再取反）
//
// 经脉域另有一套（internal/jingmaidata/condition.go，多了经脉容器的条件类型）；这里
// 不动它，两边公式语法相同。
//
// 记录类条件要取值面另行实现 Records 才求得了；没实现的取值面上它们同求不了的条件：
// Satisfied 恒假、Blocked 放行、Known 不认。几处行形态的语义（真表核对过，见 forms.go）：
//
//	Type 4  Task_Accepted   max=-1 是「行不存在」的写法（全表 1006 行里 938 行这么写
//	                       ——「拜入师门」41 要求其余七派的拜入任务 42..48 都未接）
//	Type 5  Task_Accepted   Para1＝列号（6＝accept_rec_status，0 进行中 / 2 可提交）
//	        Repute_Record   Para1＝列号（1 数值 / 2 等级），Para2＝声望名；
//	                       没有该行按 0（客户端 show_reputation_limit 同口径）
//	Type 8  Task_Completed  Para1＝任务号。min=1＝已交；min=0＝未交（互斥 / 一次性
//	                       的写法，不是「已交」的同义）：接取条件闭包里 min=0 的 2072
//	                       处引用有 1805 处反向也是 min=0（「海捕引导」1570~1573 /
//	                       1770~1774、「暑期狂欢」298↔299、八派校本任务 43882~43889
//	                       逐一互斥）、自引 83 处、没有一处当「前置已交」用；min=1
//	                       的 15601 处互指与自引皆 0。max=-1 不改这个意思
//
// 恒真条件：Load 的 allow 参数登记的条件（通常是本服没有的玩法开关，如倚天剑词条
// 的华山论剑开关）不论类型一律按满足算——Satisfied 真、Known 可求、Blocked 不拦；
// 按叶子对待，它的公式不展开；公式里引用它的那一支跟着成立，同一支里的其它条件照常求值。
package condrule

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/config"
	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// View 条件求值能看到的玩家属性（按属性名取原文）。
type View interface {
	Prop(name string) (string, bool)
}

// Records 记录类条件（容器 / 记录行 / 位图）的取值面——View 另行实现才求得了（见包
// 注释）。三处 ok=false 的含义各读法自己定：容器里没有这个元素、记录表里没有这一行。
type Records interface {
	// Container 容器 name 里元素 id 的个数（prop 空串），或这个元素的那一列属性
	// （Level / MaxLevel…）；没有这个元素 ok=false。
	Container(name, id, prop string) (int64, bool)
	// Cell 记录表 table 里键为 key 的那一行第 col 列；没有这一行 ok=false。
	Cell(table, key string, col int) (int64, bool)
	// Flag 位图表 table（Task_Completed / Origin_Completed…）的第 id 位。
	Flag(table string, id int64) bool
}

// FuncView 函数门（Type 19）的取值面：id、arg 是 Para1、Para2 原文；known=false＝这个
// 函数本服不认（按求不了）。
type FuncView interface {
	Func(id, arg string) (satisfied, known bool)
}

// Clock 时间窗（Type 21 / 22 / 23）的取值面。
type Clock interface {
	Now() time.Time
}

// Stats 装载统计。
type Stats struct {
	Conditions       int            // 闭包内能求值的条件数（含公式；记录类叶子算能求——要取值面实现 Records）
	Unsupported      int            // 闭包内求不了的条件数
	UnsupportedByKey map[string]int // 求不了的基础条件按「类型/名称」计数
	// Broken ini/rule/condition*.xml 读不了的原因（空＝没事）：它是补充表，坏了不连累正表——
	// INI 的条件照常求值，这一份不读，原因记在这里由装载方打出来。
	Broken string
}

// Evaluator 一个条件闭包的求值器。
type Evaluator struct {
	rows     map[string]*row
	formulas map[string]string
	nodes    map[string]*node
	bad      map[string]bool // 已计入 Stats 的求不了的条件
	// allowed 登记为恒真的条件 ID（Load 的 allow 参数）。
	allowed map[string]bool
	// exprs Compile 编译过的临时表达式（按原文缓存）。
	exprMu sync.Mutex
	exprs  map[string]*Expr
	// Stats 装载统计。
	Stats Stats
}

// Leaf 一条基础条件的原文（排查 / 量化用；字段名同 condition.ini 的列）。
type Leaf struct {
	ID             string
	Type, Name     string
	Not            bool
	Para           [6]string // Para1..Para6
	Min, Max       string
	HasMin, HasMax bool
	// Desc 说明文案键（Desc 列，如 desc_condition_18800「非江湖名俊」）。
	Desc string
}

// row 一条基础条件（字段保留原文，求值时再转数值）。
type row struct {
	typ, name, not string
	// para Para1：属性比较是比较符；容器是元素号；记录行是列号（Type 4 的 0＝主列）；
	// 函数门是函数号；日期段是起始年、时刻段是起始时。
	para string
	// para2 Para2：函数门的参数 / 记录行的键 / 容器元素的列 / 起始月（时）。
	para2 string
	// para3..para6 Para3..Para6：日期段的其余四个数（Para1..Para6＝起始年月日、
	// 结束年月日），时刻段是起始分秒、结束时分秒。
	para3, para4, para5, para6 string
	min, max                   string
	hasMin, hasMax             bool
	// desc 说明文案键（Desc 列，如 desc_condition_18800「非江湖名俊」）。
	desc string
	// form 读法（建树时按「类型/名称」查 forms.go；求不了的行不建树，留着零值）。
	form form
}

// node 求值树：叶子（基础条件）或 & / | 组合。
type node struct {
	op   byte // 0 叶子；'&' 全部满足；'|' 任一满足
	id   string
	leaf *row
	kids []*node
	// unknown 含求不了的叶子（整支可建但那一支恒假）——求值照旧，Known 不认它可求。
	unknown bool
	// records 含记录类叶子——要取值面实现 Records 才求得了；Known 不带取值面，
	// 同样不认它可求。
	records bool
	// funcs 含函数门叶子——要取值面实现 FuncView；Known 同样不认它可求。
	funcs bool
	// always 恒真叶子（登记为恒真的条件）：不看 leaf，求值恒真、不拦。
	always bool
}

// Load 装两张规则表，只为 direct（及其公式闭包）建求值树；direct 为 nil 是全量模式
// （基础条件全收、建树按需，Stats 不预先统计）。allow 是登记为恒真的条件 ID（见包
// 注释）。规则表缺席返回错误。数据根里另有 ini/rule/condition.xml / condition_formula.xml
// （同一张表的 XML 写法）时一并装上，只补 INI 没有的号（见 Load 里的注释）。
func Load(root string, direct []string, allow ...string) (*Evaluator, error) {
	e := &Evaluator{rows: map[string]*row{}, formulas: map[string]string{}, nodes: map[string]*node{}, bad: map[string]bool{},
		allowed: map[string]bool{}, exprs: map[string]*Expr{}}
	xmlFormulas := map[string]bool{} // 公式来自 XML 的号
	for _, id := range allow {
		if id = strings.TrimSpace(id); id != "" {
			e.allowed[id] = true
		}
	}
	e.Stats.UnsupportedByKey = map[string]int{}
	if err := e.load(filepath.Join(root, "share", "rule", "condition_formula.ini"), func(section, key, value string) error {
		if key == "Formula" {
			e.formulas[section] = strings.TrimSpace(value)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// ini/rule/condition*.xml 是同一张表的 XML 写法（有才读）：只补 INI 没有的号，同一个号两边都有
	// 的以 INI 为准——仓里那份 2026-12-21 已按 share 对齐；别的版本的 XML 拷进来同号不同义，这一条兜住。
	if err := e.loadXML(filepath.Join(root, "ini", "rule", "condition_formula.xml"), func(section, key, value string) error {
		if strings.EqualFold(key, "Formula") && e.formulas[section] == "" {
			xmlFormulas[section] = true
			e.formulas[section] = strings.TrimSpace(value)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	need := map[string]bool{}
	queue := append([]string(nil), direct...)
	if direct == nil { // 不指定：全量（基础条件全收，建树按需）
		for id := range e.formulas {
			queue = append(queue, id)
		}
	}
	for len(queue) > 0 {
		id := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if id == "" || id == "0" || need[id] {
			continue
		}
		need[id] = true
		// 恒真的条件按叶子对待：公式不展开——求值在它那里就停了，里面引用的条件走不到。
		if formula, ok := e.formulas[id]; ok && !e.allowed[id] {
			queue = append(queue, formulaIDs(formula)...)
		}
	}
	var xmlRows map[string]*row
	if err := e.loadXML(filepath.Join(root, "ini", "rule", "condition.xml"), func(section, key, value string) error {
		if direct != nil && (!need[section] || e.formulas[section] != "") {
			return nil
		}
		if xmlRows == nil {
			xmlRows = map[string]*row{}
		}
		r := xmlRows[section]
		if r == nil {
			r = &row{}
			xmlRows[section] = r
		}
		r.set(key, value)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := e.load(filepath.Join(root, "share", "rule", "condition.ini"), func(section, key, value string) error {
		delete(xmlRows, section)  // INI 有这个号：以 INI 为准
		if xmlFormulas[section] { // INI 里它是基础条件：XML 的公式不顶它
			delete(e.formulas, section)
			delete(xmlFormulas, section)
		}
		if direct != nil && (!need[section] || e.formulas[section] != "") {
			return nil
		}
		r := e.rows[section]
		if r == nil {
			r = &row{}
			e.rows[section] = r
		}
		r.set(key, value)
		return nil
	}); err != nil {
		return nil, err
	}
	for id, r := range xmlRows {
		e.rows[id] = r
	}
	if direct != nil { // 指定了直接引用：闭包全部建树并统计；全量模式按需建树
		ids := make([]string, 0, len(need))
		for id := range need {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			e.compile(id, map[string]bool{})
		}
		e.Stats.Conditions = len(e.nodes)
	}
	return e, nil
}

// load 读一张规则表并逐条目回调；缺席返回错误。
func (e *Evaluator) load(path string, cb func(section, key, value string) error) error {
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return fmt.Errorf("condrule: 缺 %s: %w", filepath.Base(path), err)
	}
	return fskit.ParseItems(data, cb)
}

// loadXML 同 load，读 Object/Property XML（黑金宽松写法：引号里的 < > &，config.ParseObjectLenient）。
// 文件不在不算错——XML 是补充，INI 才是正表；读不了也不算错，原因记进 Stats.Broken。
func (e *Evaluator) loadXML(path string, cb func(section, key, value string) error) error {
	if _, err := res.Stat(path); err != nil {
		return nil
	}
	raw, err := res.ReadFile(path)
	if err != nil {
		return e.xmlBroken(path, err)
	}
	doc, err := config.ParseObjectLenient(raw)
	if err != nil {
		return e.xmlBroken(path, err)
	}
	for _, props := range doc.Rows {
		id := ""
		for key, value := range props {
			if strings.EqualFold(key, "ID") {
				id = strings.TrimSpace(value)
			}
		}
		if id == "" {
			continue
		}
		for key, value := range props {
			if err := cb(id, key, value); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Evaluator) xmlBroken(path string, err error) error {
	if e.Stats.Broken != "" {
		e.Stats.Broken += "；"
	}
	e.Stats.Broken += filepath.Base(path) + ": " + err.Error()
	return nil
}

// set 一列原文进行（列名同 condition.ini）。不分大小写：XML 是手写的，`Min="1"` 不能悄悄当没写。
func (r *row) set(key, value string) {
	switch strings.ToLower(key) {
	case "type":
		r.typ = strings.TrimSpace(value)
	case "name":
		r.name = strings.TrimSpace(value)
	case "not":
		r.not = strings.TrimSpace(value)
	case "para1":
		r.para = strings.TrimSpace(value)
	case "para2":
		r.para2 = strings.TrimSpace(value)
	case "para3":
		r.para3 = strings.TrimSpace(value)
	case "para4":
		r.para4 = strings.TrimSpace(value)
	case "para5":
		r.para5 = strings.TrimSpace(value)
	case "para6":
		r.para6 = strings.TrimSpace(value)
	case "min":
		r.min, r.hasMin = strings.TrimSpace(value), true
	case "max":
		r.max, r.hasMax = strings.TrimSpace(value), true
	case "desc":
		r.desc = strings.TrimSpace(value)
	}
}

// compile 为一个条件建树；求不了的记入 Stats（每个 ID 只记一次）。
func (e *Evaluator) compile(id string, stack map[string]bool) *node {
	if n, ok := e.nodes[id]; ok {
		return n
	}
	if e.allowed[id] {
		n := &node{id: id, always: true}
		e.nodes[id] = n
		return n
	}
	if stack[id] || e.bad[id] { // 公式自引用 / 已知求不了
		e.unsupported(id)
		return nil
	}
	var n *node
	if formula, ok := e.formulas[id]; ok {
		stack[id] = true
		n = (&parser{text: formula, eval: e, stack: stack}).parseOr()
		delete(stack, id)
		if n != nil {
			n.id = id
		}
	} else if r := e.rows[id]; r != nil {
		if f, ok := r.reading(); ok {
			r.form, n = f, &node{id: id, leaf: r}
			n.records, n.funcs = f.kind.needsRecords(), f.kind == kindFunc
		}
	}
	if n == nil {
		e.unsupported(id)
		return nil
	}
	e.nodes[id] = n
	return n
}

func (e *Evaluator) unsupported(id string) {
	if e.bad[id] {
		return
	}
	e.bad[id] = true
	e.Stats.Unsupported++
	e.Stats.UnsupportedByKey[e.Key(id)]++
}

// Key 条件的归类键：基础条件给「type 类型/名称」，公式给 "formula"，两张表里都
// 没有这个号给 "missing"。Stats.UnsupportedByKey 按它计数。
func (e *Evaluator) Key(id string) string {
	if r := e.rows[id]; r != nil {
		return "type " + r.typ + "/" + r.name
	}
	if _, ok := e.formulas[id]; ok {
		return "formula"
	}
	return "missing"
}

// Leaf 一条基础条件的原文；公式、闭包外 → false。
func (e *Evaluator) Leaf(id string) (Leaf, bool) {
	if e == nil {
		return Leaf{}, false
	}
	id = strings.TrimSpace(id)
	r := e.rows[id]
	if r == nil || e.formulas[id] != "" {
		return Leaf{}, false
	}
	return Leaf{ID: id, Type: r.typ, Name: r.name, Not: r.not == "1",
		Para: [6]string{r.para, r.para2, r.para3, r.para4, r.para5, r.para6},
		Min:  r.min, Max: r.max, HasMin: r.hasMin, HasMax: r.hasMax, Desc: r.desc}, true
}

// KnownLeaf 一个基础条件在这个取值面上判不判得了：求值器认得这种读法，取值面也给
// 得出值（属性取得到、函数门认得）。求不了的行、公式、闭包外 → false。排查用：把
// 「没满足」与「本服判不了」分开报（gm task why）——与不带取值面的 Known 相对。
func (e *Evaluator) KnownLeaf(view View, id string) bool {
	if e == nil || view == nil {
		return false
	}
	id = strings.TrimSpace(id)
	r := e.rows[id]
	if r == nil || e.formulas[id] != "" {
		return false
	}
	if r.form.kind == kindFunc {
		fv, is := view.(FuncView)
		if !is {
			return false
		}
		_, known := fv.Func(r.para, r.para2)
		return known
	}
	return r.form.kind != kindNone && r.known(view)
}

// Satisfied 条件是否满足。空条件与占位 "0" 恒真；求不了的条件恒假。
func (e *Evaluator) Satisfied(view View, id string) bool {
	if e == nil || view == nil {
		return false
	}
	id = strings.TrimSpace(id)
	if id == "" || id == "0" {
		return true
	}
	n := e.compile(id, map[string]bool{})
	if n == nil {
		return false
	}
	return n.eval(view)
}

// Known 条件是否能求值（整支可建且不含求不了的叶子；空条件与占位 "0" 恒真）。
// 调用方要把「求不了」当「不拦」而不是「不满足」时先问这里——如 NPC 对话行上的
// 活动函数门（Type 19）：求值时它恒假，不能拿 Satisfied 的结果当「不满足」。
// 记录类叶子要取值面实现 Records 才求得了，这里不带取值面，不认它可求；函数门
// 同理（要 FuncView）。
func (e *Evaluator) Known(id string) bool {
	if e == nil {
		return false
	}
	id = strings.TrimSpace(id)
	if id == "" || id == "0" {
		return true
	}
	n := e.compile(id, map[string]bool{})
	return n != nil && !n.unknown && !n.records && !n.funcs
}

// Desc 条件的说明文案键（condition.ini 的 Desc 列）：拦下时随拒收提示下发
// （m1[1, Desc]——官服门槛不过的应答形态）。公式组合 / 缺行 / 没写 Desc 给空串。
func (e *Evaluator) Desc(id string) string {
	if e == nil {
		return ""
	}
	id = strings.TrimSpace(id)
	if r := e.rows[id]; r != nil && e.formulas[id] == "" {
		return r.desc
	}
	return ""
}

// Props 条件闭包里出现的玩家属性名（去重、升序）——调用方据此认「这个条件只看某几个
// 属性」（如倚天剑 / 镇派兵器词条的波段条件只看 PowerLevel）。求不了的叶子与恒真条件
// 不带属性名——「只看得到的那几个属性」要配 Known 一起问，否则求不了的部分被漏数。
// 空条件与占位 "0" 不建树、给空；全树没有属性比较的也给空。
func (e *Evaluator) Props(id string) []string {
	if e == nil {
		return nil
	}
	id = strings.TrimSpace(id)
	if id == "" || id == "0" { // 空条件与占位 "0"：没有属性比较，也不去建树
		return nil
	}
	set := map[string]bool{}
	var walk func(n *node)
	walk = func(n *node) {
		if n == nil {
			return
		}
		if n.op == 0 {
			if n.leaf != nil && n.leaf.form.kind == kindProp && n.leaf.name != "" { // 记录类叶子的 Name 是表名，不是属性
				set[n.leaf.name] = true
			}
			return
		}
		for _, kid := range n.kids {
			walk(kid)
		}
	}
	walk(e.compile(id, map[string]bool{}))
	if len(set) == 0 {
		return nil
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Blocked 门槛口径：只认「求得了、且确实不满足」的那部分，求不了的不拦。给客户端
// 先替玩家判过一遍的条件用（穿戴：60501 家族的 EquipConditionID=200202 是 Type 19
// 活动函数门，全树带穿戴条件的 5267 件里 5215 件是它）——这种门服务端求不了，
// 但客户端判不过就不让拖，能收到穿戴上行的都是客户端放行的；再拿 Satisfied
// 当「不满足」等于把这些件全锁死。与 Satisfied 的差别只在求不了的两处：求不了
// 的叶子、取不到的玩家属性，在 Satisfied 里恒假，这里恒真。函数门一律不在这里拦
// （客户端判过的门，本服认得的函数也不拿来二次锁）。
func (e *Evaluator) Blocked(view View, id string) bool {
	if e == nil || view == nil {
		return false
	}
	id = strings.TrimSpace(id)
	if id == "" || id == "0" {
		return false
	}
	n := e.compile(id, map[string]bool{})
	return n != nil && n.blocked(view)
}

// blocked 求值树的「只拦可求部分」：叶子＝求不了 / 属性取不到不拦（恒真的叶子不挂
// 条件行，同样落在这里），否则取 eval 的反；& 任一支被拦即拦；| 每一支都被拦才拦
// （求不了的那支恒放行）。
func (n *node) blocked(view View) bool {
	switch n.op {
	case 0:
		if n.unknown || n.leaf == nil || !n.leaf.known(view) {
			return false
		}
		return !n.leaf.eval(view)
	case '&':
		for _, kid := range n.kids {
			if kid.blocked(view) {
				return true
			}
		}
	case '|':
		for _, kid := range n.kids {
			if !kid.blocked(view) {
				return false
			}
		}
		return len(n.kids) > 0
	}
	return false
}

// Static 静态可达性：不看玩家，只看条件树——求得了的叶子一律当满足，求不了的一律
// 当不满足。satisfiable 为假＝这个条件在本服没有谁能满足（接取条件是它，任务就永远
// 出不来）；blockers 是因此卡住的条件号：& 里每一支卡住的都算，| 里要每一支都
// 卡住才假，这时各支的都给。空条件与占位 "0" 可满足。
func (e *Evaluator) Static(id string) (satisfiable bool, blockers []string) {
	if e == nil {
		return false, nil
	}
	id = strings.TrimSpace(id)
	if id == "" || id == "0" {
		return true, nil
	}
	n := e.compile(id, map[string]bool{})
	if n == nil {
		return false, []string{id}
	}
	return n.static()
}

func (n *node) static() (bool, []string) {
	var blockers []string
	switch n.op {
	case 0:
		if n.always {
			return true, nil
		}
		if n.unknown || n.leaf == nil {
			return false, []string{n.id}
		}
		return true, nil
	case '&':
		ok := true
		for _, kid := range n.kids {
			if sat, b := kid.static(); !sat {
				ok = false
				blockers = append(blockers, b...)
			}
		}
		return ok, blockers
	case '|':
		for _, kid := range n.kids {
			if sat, _ := kid.static(); sat {
				return true, nil
			}
		}
		for _, kid := range n.kids {
			_, b := kid.static()
			blockers = append(blockers, b...)
		}
		return false, blockers
	}
	return false, nil
}

// Leaves 条件树里的全部叶子条件号（升序去重）——不看玩家，量化 / 建索引用：
// 「哪些条件引用了某类叶子」靠它。空条件与占位 "0" 给空；恒真叶子与求不了的
// 公式号也算叶子（后者的 Leaf / Key 查得到是什么）。
func (e *Evaluator) Leaves(id string) []string {
	if e == nil {
		return nil
	}
	id = strings.TrimSpace(id)
	if id == "" || id == "0" {
		return nil
	}
	n := e.compile(id, map[string]bool{})
	if n == nil {
		return []string{id}
	}
	return tidyIDs(n.leafIDs())
}

// leafIDs 树里的叶子条件号。
func (n *node) leafIDs() []string {
	switch n.op {
	case 0:
		return []string{n.id}
	case '&', '|':
		var ids []string
		for _, kid := range n.kids {
			ids = append(ids, kid.leafIDs()...)
		}
		return ids
	}
	return nil
}

// Explain 条件在这个取值面上没满足的叶子条件号（升序去重；排查用）：& 里每一支
// 没满足的都列，| 里整支都没满足才列、各支的都给；求不了的叶子也算没满足。条件
// 本身满足、空条件与占位 "0" 给空。
func (e *Evaluator) Explain(view View, id string) []string {
	if e == nil || view == nil {
		return nil
	}
	id = strings.TrimSpace(id)
	if id == "" || id == "0" {
		return nil
	}
	n := e.compile(id, map[string]bool{})
	if n == nil {
		return []string{id}
	}
	return tidyIDs(n.explain(view))
}

func (n *node) explain(view View) []string {
	switch n.op {
	case 0:
		if n.always || n.leaf != nil && n.leaf.eval(view) {
			return nil
		}
		return []string{n.id}
	case '&':
		var ids []string
		for _, kid := range n.kids {
			ids = append(ids, kid.explain(view)...)
		}
		return ids
	case '|':
		if n.eval(view) {
			return nil
		}
		var ids []string
		for _, kid := range n.kids {
			ids = append(ids, kid.explain(view)...)
		}
		return ids
	}
	return nil
}

// tidyIDs 条件号去重升序。
func tidyIDs(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func (n *node) eval(view View) bool {
	switch n.op {
	case 0:
		return n.always || n.leaf != nil && n.leaf.eval(view)
	case '&':
		for _, kid := range n.kids {
			if !kid.eval(view) {
				return false
			}
		}
		return true
	case '|':
		for _, kid := range n.kids {
			if kid.eval(view) {
				return true
			}
		}
	}
	return false
}

// eval 基础条件。求不了＝不满足，Not 也不翻：取值面没实现这一读法要的接口、本服
// 不认的函数（Not=1 的「不在场景 X」在认不了场景的取值面上同样不成立）。属性比较
// 除外——属性取不到按 false 走完再取反（Not=1 的「不是男号」在女号 / 取不到时都
// 成立，既有口径）。求得了的 Not=1 取反。
func (r *row) eval(view View) bool {
	ok, known := r.satisfied(view)
	if !known {
		return false
	}
	if r.not == "1" {
		return !ok
	}
	return ok
}

// satisfied 不看 Not 的基础条件本体；known=false＝这个取值面上求不了。
func (r *row) satisfied(view View) (ok, known bool) {
	switch r.form.kind {
	case kindProp:
		cur, has := view.Prop(r.name)
		return has && r.compare(cur), true
	case kindFunc:
		fv, is := view.(FuncView)
		if !is {
			return false, false
		}
		ok, known = fv.Func(r.para, r.para2)
		return ok, known
	case kindDateRange, kindClockRange, kindWeekdayRange:
		c, is := view.(Clock)
		if !is {
			return false, false
		}
		return r.inWindow(c.Now()), true
	default:
		rec, is := view.(Records)
		if !is {
			return false, false
		}
		return r.record(rec), true
	}
}

// known 在这个取值面上求不求得了：属性比较看属性取不取得到，其余读法看取值面
// 有没有实现它要的接口。函数门不算（门槛口径不拿它拦）。
func (r *row) known(view View) bool {
	switch r.form.kind {
	case kindProp:
		_, has := view.Prop(r.name)
		return has
	case kindFunc:
		return false
	default:
		if r.form.kind.isWindow() {
			_, has := view.(Clock)
			return has
		}
		_, has := view.(Records)
		return has
	}
}

// compare Type 1 的三种比较。
func (r *row) compare(cur string) bool {
	switch r.para {
	case "==":
		return sameValue(cur, r.min)
	case "!=":
		return !sameValue(cur, r.min)
	case "<>": // 区间：min ≤ 属性值 ≤ max，缺的一侧不设界
		v, err := strconv.ParseFloat(strings.TrimSpace(cur), 64)
		return err == nil && r.bounded(v)
	}
	return false
}

// bounded 数值落在 [min, max]：缺的一侧不设界；给了却不是数字的那侧不成立。
func (r *row) bounded(v float64) bool {
	if r.hasMin {
		if lo, err := strconv.ParseFloat(r.min, 64); err != nil || v < lo {
			return false
		}
	}
	if r.hasMax {
		if hi, err := strconv.ParseFloat(r.max, 64); err != nil || v > hi {
			return false
		}
	}
	return true
}

// condInt 条件行的数值列；非数字按 0（查不到任何东西）。
func condInt(value string) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0
	}
	return n
}

// sameValue 玩家属性与比较值相等：两边都是数值按数值比，否则按串比。
func sameValue(cur, want string) bool {
	cur, want = strings.TrimSpace(cur), strings.TrimSpace(want)
	if a, err1 := strconv.ParseFloat(cur, 64); err1 == nil {
		if b, err2 := strconv.ParseFloat(want, 64); err2 == nil {
			return a == b
		}
	}
	return cur == want
}

// formulaIDs 公式里出现的条件 ID（公式只由数字 ID 与 & | ( ) 组成）。
func formulaIDs(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r < '0' || r > '9' })
}

// Expr 一段编译过的临时布尔表达式（Evaluator.Compile）。
type Expr struct {
	node *node
	// unknown 表达式里不在装载范围的条件号（升序去重）：那一支恒假。
	unknown []string
}

// Compile 编译一段临时布尔表达式（语法同 condition_formula.ini 的 Formula 列：
// 数字条件号与 & | ( )）——身份主表 ActiveConditions / GetConditions 这类直接写
// 表达式、没有公式号的地方用。表达式里的条件号要在这个求值器的装载范围里（Load
// 的 direct 带上它们）：不在的那一支按求不了（恒假、Unknown 列出），不在这里建新树
// ——装载后求值器只读，多个玩家并发求值。括号不配对、式子没走完返回错误。
// 同一段原文只编译一次。
func (e *Evaluator) Compile(expr string) (*Expr, error) {
	if e == nil {
		return nil, fmt.Errorf("condrule: 没有求值器")
	}
	expr = strings.TrimSpace(expr)
	e.exprMu.Lock()
	defer e.exprMu.Unlock()
	if x, ok := e.exprs[expr]; ok {
		return x, nil
	}
	p := &parser{text: expr, eval: e, stack: map[string]bool{}, lookupOnly: true}
	n := p.parseOr()
	p.skip()
	if n == nil || p.pos != len(p.text) {
		return nil, fmt.Errorf("condrule: 表达式 %q 语法不对", expr)
	}
	x := &Expr{node: n}
	x.unknown = tidyIDs(n.unknownLeaves())
	e.exprs[expr] = x
	return x, nil
}

// Satisfied 表达式是否满足（求不了的那一支恒假）。
func (x *Expr) Satisfied(view View) bool { return x != nil && view != nil && x.node.eval(view) }

// Known 表达式里有没有求不了的条件（没有＝这个求值器判得了它的全部）。
func (x *Expr) Known() bool { return x != nil && !x.node.unknown }

// Unknown 求不了的条件号（升序去重；空＝都求得了）。
func (x *Expr) Unknown() []string {
	if x == nil {
		return nil
	}
	return x.unknown
}

// Explain 表达式在这个取值面上没满足的叶子条件号（口径同 Evaluator.Explain）。
func (x *Expr) Explain(view View) []string {
	if x == nil || view == nil {
		return nil
	}
	return tidyIDs(x.node.explain(view))
}

// parser 公式解析：or := and ('|' and)* ；and := atom ('&' atom)* ；
// atom := ID | '(' or ')'。& 优先于 |。
type parser struct {
	text  string
	pos   int
	eval  *Evaluator
	stack map[string]bool
	// lookupOnly 临时表达式（Compile）：条件号只查已建好的树，不建新树。
	lookupOnly bool
}

func (p *parser) skip() {
	for p.pos < len(p.text) && p.text[p.pos] == ' ' {
		p.pos++
	}
}

func (p *parser) parseOr() *node {
	left := p.parseAnd()
	for left != nil {
		p.skip()
		if p.pos >= len(p.text) || p.text[p.pos] != '|' {
			return left
		}
		p.pos++
		if right := p.parseAnd(); right != nil {
			left = p.join('|', left, right)
		} else {
			return nil
		}
	}
	return nil
}

func (p *parser) parseAnd() *node {
	left := p.parseAtom()
	for left != nil {
		p.skip()
		if p.pos >= len(p.text) || p.text[p.pos] != '&' {
			return left
		}
		p.pos++
		if right := p.parseAtom(); right != nil {
			left = p.join('&', left, right)
		} else {
			return nil
		}
	}
	return nil
}

// join 把两个同层节点接起来：left 已经是这种组合就直接追加，否则新起一层；
// 三个「含…」标志取并（新起一层前先留下 left 原来的标志）。
func (p *parser) join(op byte, left, right *node) *node {
	flags := *left
	if left.op != op {
		left = &node{op: op, kids: []*node{left}}
	}
	left.unknown = flags.unknown || right.unknown
	left.records = flags.records || right.records
	left.funcs = flags.funcs || right.funcs
	left.kids = append(left.kids, right)
	return left
}

func (p *parser) parseAtom() *node {
	p.skip()
	if p.pos >= len(p.text) {
		return nil
	}
	if p.text[p.pos] == '(' {
		p.pos++
		inner := p.parseOr()
		p.skip()
		if inner == nil || p.pos >= len(p.text) || p.text[p.pos] != ')' {
			return nil
		}
		p.pos++
		return inner
	}
	start := p.pos
	for p.pos < len(p.text) && p.text[p.pos] >= '0' && p.text[p.pos] <= '9' {
		p.pos++
	}
	if p.pos == start {
		return nil
	}
	id := p.text[start:p.pos]
	if p.lookupOnly {
		if n := p.eval.nodes[id]; n != nil {
			return detach(n)
		}
		return &node{id: id, unknown: true}
	}
	if n := p.eval.compile(id, p.stack); n != nil {
		return detach(n) // 缓存节点交给上层拍平前先拷贝：公式引用公式时不改写被引用者的树
	}
	return &node{id: id, unknown: true} // 求不了的叶子：恒假（& 里拖垮整支，| 里不碍事）；Known 不认
}

// detach 节点的私有拷贝（kids 另拷一份）。compile 给的可能是另一个公式的缓存节点，
// 而 join 会往 left.kids 追加——不拷贝的话 B = A & x 建树后 A 自己也多出 x
// （unknown 标志同样会串）。
func detach(n *node) *node {
	d := *n
	d.kids = append([]*node(nil), n.kids...)
	return &d
}

// unknownLeaves 树里求不了的叶子条件号。
func (n *node) unknownLeaves() []string {
	switch n.op {
	case 0:
		if n.unknown {
			return []string{n.id}
		}
	case '&', '|':
		var ids []string
		for _, kid := range n.kids {
			ids = append(ids, kid.unknownLeaves()...)
		}
		return ids
	}
	return nil
}
