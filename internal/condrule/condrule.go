// Package condrule 规则表条件的求值：rule/condition.ini 的基础条件经
// rule/condition_formula.ini 的公式组合（& 与、| 或、括号；& 优先于 |）。
//
// 只收调用方直接引用的条件及其传递闭包（两张表四万多节，全装太浪费）。能求值的
// 基础条件只有 Type 1「玩家属性比较」——装备包条件闭包的 38 个叶子里 30 个是它
// （其余：Type 19 场景函数 6 个、Type 9 EquipBox 1 个，按不满足处理并计入 Stats）：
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
// 任务接取门槛（主表 AcceptLimit）的闭包里另有三种记录类行是大头，同样能求——
// 但要取值面另行实现 Records（已接 / 已交任务、声望）；没实现的取值面上它们
// 同求不了的条件：Satisfied 恒假、Blocked 放行、Known 不认。
//
//	Type 4  Task_Accepted   记录行存在：Para2＝任务号；max=-1 是「不存在」的写法
//	                       （真表 1006 行里 938 行这么写——「拜入师门」41 要求其余
//	                       七派的拜入任务 42..48 都未接）
//	Type 5  Task_Accepted   状态格在 [min,max]：Para1＝列号（6＝accept_rec_status，
//	                       0 进行中 / 2 可提交）
//	        Repute_Record   声望数值 ≥ min：Para1＝列号（只认 1 数值；2 等级格
//	                       本服存的是行标志、不是等级，不求），Para2＝声望名；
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
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// View 条件求值能看到的玩家属性（按属性名取原文）。
type View interface {
	Prop(name string) (string, bool)
}

// Records 记录类条件的取值面（View 另行实现才求得了，见包注释）。
type Records interface {
	// Repute 声望行的数值（Repute_Record 列 1）；没有该行按 0。
	Repute(name string) int64
	// TaskStatus 已接任务的状态（Task_Accepted 列 6：0 进行中 / 2 可提交）；
	// 不在已接表 ok=false。
	TaskStatus(taskID int) (status int64, ok bool)
	// TaskCompleted 任务是否已交。
	TaskCompleted(taskID int) bool
}

// Stats 装载统计。
type Stats struct {
	Conditions       int            // 闭包内能求值的条件数（含公式；记录类叶子算能求——要取值面实现 Records）
	Unsupported      int            // 闭包内求不了的条件数
	UnsupportedByKey map[string]int // 求不了的基础条件按「类型/名称」计数
}

// Evaluator 一个条件闭包的求值器。
type Evaluator struct {
	rows     map[string]*row
	formulas map[string]string
	nodes    map[string]*node
	bad      map[string]bool // 已计入 Stats 的求不了的条件
	// allowed 登记为恒真的条件 ID（Load 的 allow 参数）。
	allowed map[string]bool
	// Stats 装载统计。
	Stats Stats
}

// row 一条基础条件（字段保留原文，求值时再转数值）。
type row struct {
	typ, name, not string
	para           string
	// para2 Type 19 场景函数门的第二参数（Func 106「当前修炼武学类型」＝类型号；
	// 求值器自己不用，SceneFunc 原样给出去）。
	para2          string
	min, max       string
	hasMin, hasMax bool
	// desc 说明文案键（Desc 列，如 desc_condition_18800「非江湖名俊」）。
	desc string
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
	// always 恒真叶子（登记为恒真的条件）：不看 leaf，求值恒真、不拦。
	always bool
}

// Load 装两张规则表，只为 direct（及其公式闭包）建求值树；direct 为 nil 是全量模式
// （基础条件全收、建树按需，Stats 不预先统计）。allow 是登记为恒真的条件 ID（见包
// 注释）。规则表缺席返回错误。
func Load(root string, direct []string, allow ...string) (*Evaluator, error) {
	e := &Evaluator{rows: map[string]*row{}, formulas: map[string]string{}, nodes: map[string]*node{}, bad: map[string]bool{},
		allowed: map[string]bool{}}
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
	if err := e.load(filepath.Join(root, "share", "rule", "condition.ini"), func(section, key, value string) error {
		if direct != nil && (!need[section] || e.formulas[section] != "") {
			return nil
		}
		r := e.rows[section]
		if r == nil {
			r = &row{}
			e.rows[section] = r
		}
		switch key {
		case "Type":
			r.typ = strings.TrimSpace(value)
		case "Name":
			r.name = strings.TrimSpace(value)
		case "Not":
			r.not = strings.TrimSpace(value)
		case "Para1":
			r.para = strings.TrimSpace(value)
		case "Para2":
			r.para2 = strings.TrimSpace(value)
		case "min":
			r.min, r.hasMin = strings.TrimSpace(value), true
		case "max":
			r.max, r.hasMax = strings.TrimSpace(value), true
		case "Desc":
			r.desc = strings.TrimSpace(value)
		}
		return nil
	}); err != nil {
		return nil, err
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
	} else if r := e.rows[id]; r != nil && r.supported() {
		n = &node{id: id, leaf: r, records: r.typ != "1"}
	}
	if n == nil {
		e.unsupported(id)
		return nil
	}
	e.nodes[id] = n
	return n
}

// supported 能求值的基础条件：Type 1 玩家属性比较，与任务接取门槛里的三种
// 记录类行（Type 4 Task_Accepted / Type 5 Task_Accepted、Repute_Record /
// Type 8 Task_Completed——见包注释；同名其它 Type 不认，仍按求不了）。
func (r *row) supported() bool {
	if r.typ == "1" { // Name 是属性名
		return true
	}
	switch r.typ + "/" + r.name {
	case "4/Task_Accepted", "8/Task_Completed":
		return true
	case "5/Task_Accepted":
		return r.para == "6" // 只认状态格
	case "5/Repute_Record":
		return r.para == "1" // 只认数值格
	}
	return false
}

func (e *Evaluator) unsupported(id string) {
	if e.bad[id] {
		return
	}
	e.bad[id] = true
	e.Stats.Unsupported++
	key := "missing"
	if r := e.rows[id]; r != nil {
		key = "type " + r.typ + "/" + r.name
	} else if _, ok := e.formulas[id]; ok {
		key = "formula"
	}
	e.Stats.UnsupportedByKey[key]++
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
// 记录类叶子要取值面实现 Records 才求得了，这里不带取值面，不认它可求。
func (e *Evaluator) Known(id string) bool {
	if e == nil {
		return false
	}
	id = strings.TrimSpace(id)
	if id == "" || id == "0" {
		return true
	}
	n := e.compile(id, map[string]bool{})
	return n != nil && !n.unknown && !n.records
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
			if n.leaf != nil && n.leaf.typ == "1" && n.leaf.name != "" { // 记录类叶子的 Name 是表名，不是属性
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
// 的叶子、取不到的玩家属性，在 Satisfied 里恒假，这里恒真。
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

// eval 基础条件。Type 1 玩家属性比较：属性取不到＝不满足。记录类：取值面没实现
// Records＝不满足。Not=1 时再取反。
func (r *row) eval(view View) bool {
	var ok bool
	if r.typ == "1" {
		if cur, has := view.Prop(r.name); has {
			ok = r.compare(cur)
		}
	} else {
		ok = r.evalRecord(view)
	}
	if r.not == "1" {
		return !ok
	}
	return ok
}

// known 在这个取值面上求不求得了：属性比较看属性取不取得到，记录类看取值面
// 有没有实现 Records。
func (r *row) known(view View) bool {
	if r.typ == "1" {
		_, has := view.Prop(r.name)
		return has
	}
	_, has := view.(Records)
	return has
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

// evalRecord 记录类条件（行形态见包注释）。
func (r *row) evalRecord(view View) bool {
	rec, ok := view.(Records)
	if !ok {
		return false
	}
	switch r.name {
	case "Task_Completed":
		done := rec.TaskCompleted(condInt(r.para))
		if r.min == "0" { // 未交的写法（见包注释）；当成已交的话互斥的几个变体互相等对方交，整族接不到
			return !done
		}
		return done
	case "Task_Accepted":
		status, accepted := rec.TaskStatus(condInt(r.para2))
		if r.typ == "4" { // 行存在；max=-1 是「行不存在」的写法
			if r.max == "-1" {
				return !accepted
			}
			return accepted
		}
		return accepted && r.bounded(float64(status))
	case "Repute_Record":
		return r.bounded(float64(rec.Repute(r.para2)))
	}
	return false
}

// condInt 条件行的任务号列；非数字按 0（查不到任何任务）。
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

// parser 公式解析：or := and ('|' and)* ；and := atom ('&' atom)* ；
// atom := ID | '(' or ')'。& 优先于 |。
type parser struct {
	text  string
	pos   int
	eval  *Evaluator
	stack map[string]bool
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
			unknown, records := left.unknown || right.unknown, left.records || right.records
			if left.op == '|' {
				left.kids = append(left.kids, right)
			} else {
				left = &node{op: '|', kids: []*node{left, right}}
			}
			left.unknown, left.records = unknown, records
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
			unknown, records := left.unknown || right.unknown, left.records || right.records
			if left.op == '&' {
				left.kids = append(left.kids, right)
			} else {
				left = &node{op: '&', kids: []*node{left, right}}
			}
			left.unknown, left.records = unknown, records
		} else {
			return nil
		}
	}
	return nil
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
	if n := p.eval.compile(p.text[start:p.pos], p.stack); n != nil {
		return detach(n) // 缓存节点交给上层拍平前先拷贝：公式引用公式时不改写被引用者的树
	}
	return &node{unknown: true} // 求不了的叶子：恒假（& 里拖垮整支，| 里不碍事）；Known 不认
}

// detach 节点的私有拷贝（kids 另拷一份）。compile 给的可能是另一个公式的缓存节点，
// 而 parseAnd / parseOr 会往 left.kids 追加——不拷贝的话 B = A & x 建树后 A 自己也多出 x
// （unknown 标志同样会串）。
func detach(n *node) *node {
	d := *n
	d.kids = append([]*node(nil), n.kids...)
	return &d
}
