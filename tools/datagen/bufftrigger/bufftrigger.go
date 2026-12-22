// Package bufftrigger 按状态描述与招式配置生成「事件触发表」。tools/datagen 的 bufftrigger
// 构建器：输入输出路径由统一入口解析后经 Options 传入，本包不做路径探测。
//
// 输入：
//
//	-client  客户端资源根的 text/chineses/string_buff_desc.idres（状态名 buf_<ID>=<名>、
//	         逐级描述 desc_buf_<ID>_<级>=<富文本>）与 string_skill_desc.idres（招式描述
//	         desc_<招式>_<层>：同名状态行按它核条件，缺席时同名状态行全关着）
//	-data    服务端数据根（缺省同输出根）：ini/Skill 的技能 / buff 产物（tools/datagen skill）
//	-out     输出根的 ini/Skill/Skill_HitEffect.xml（命中控制表：已经由它挂上的状态不再挂一遍）
//
// 两类行：
//
//	Source=desc    载体是状态（内功 / 套路状态，逐级行带 EventProcess、文本里有触发句）。
//	               解析在 internal/skilldesc（buffdesc.go）：事件、几率、条件、冷却来自描述；
//	               挂哪个状态＝行首带色的效果名 / 引号里的状态名对族内（buf_<根>_…）状态的显示
//	               名，族里对不上再找全表唯一的同名状态；冷却状态＝族里的 _cd 状态（文本的秒数
//	               对得上它逐级行 LifeTime 的优先）；数值（时长、周期回复）都在那个状态的配置里，
//	               描述里的数只在没点名的直接回复（Heal / MP）上用。
//	Source=config  载体是招式：伤害计算行（damage_calculate 的 r 行）带 buff 实参的，命中的目标
//	               挂那个状态。
//	Source=config-name
//	               招式的同名状态（buf_<招式> 与族里数字尾缀的后续状态 buf_<招式>_01）伤害行没点名的：
//	               2026-12-18 裁决「增益给自身、负面给目标」。负面＝状态带 IsDamage（客户端状态栏
//	               分增益 / 负面用的就是它）、或状态自己的名字 / 描述写着对持有者有害的控制、减益；
//	               招式描述里引号点名这一状态的那一句写明给谁的，以它为准（全文里的对象词常是在说
//	               别的状态，不取；只写了一边又与状态的负面 / 增益相反的关着）。只开伤害技（有命中
//	               事件）；描述里有表达不了的条件照样关着；写「未招架 / 击破招架」
//	               的落 Cond，几率是数值的落 Chance、只写几率词的按档取配置表（有概率 10 / 大概率 50 /
//	               极大概率 70，Buff_Trigger_Chance.xml）；增益写「使用 / 施展后」的挂出招（cast），其余
//	               挂命中（hit）。见 sameNameRow。
//
// 伤害动作（解析器记成「附加 / 直接伤害没做」的行）：只有真是「事件一发生就对对手方造成一次
// 伤害」的才算（skilldesc.DamageAction；持续伤害、受到伤害增减、一段时间里才生效的改判原因）。
// 对得上伤害计算行的开着：Skill_DamageCalculate 带设计注释的行按载体的 ID / 显示名、等级找，
// 描述写了伤害系 / 点数 / 百分比的还要跟那一行对得上，行号写进 Calc、Lua 写兜底脚本——引擎按
// 招式命中的同一条结算算出伤害，交给脚本打出去（fssoloworld/bufftrigger.go）。对不上、或行上
// 还挂着状态的照样关着；注释点的是族里上一级的状态时由上一级接，下级关着写明（两个都接会
// 打两份）。
//
// 等级：各等级行都一样的落一行 Level=0；不同的逐级落行，每个等级先落一行 Event="*" 的标记
// （这一等级只认自己的行）。描述里没有触发词的（属性、被动、周期）只进审计表；判不出的
// （盾、附加伤害、计次、带条件）照样入表但关着，Why 写明原因；几率只写了词的按档取配置表的
// 百分比开着（chance.go）。
//
// 产物 ini/Skill/Buff_Trigger.xml；全量解析结果另落审计表 TSV。服务端只读产物与手维护订正
// （装载器 internal/bufftrigger，引擎 fssoloworld/bufftrigger.go）。
package bufftrigger

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	tables "github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
	"github.com/lizhanyin/9yin-server-go/tools/datagen/genutil"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// Options 一次事件触发表构建的输入输出。
type Options struct {
	Client     string // 客户端资源根（含 text/chineses）
	Data       string // 服务端数据根（含 ini/Skill 产物）；空 = Out
	Out        string // 输出根：产物落 <out>/ini/Skill
	ReportPath string // 审计报告 JSON；空 = 不落
	AuditPath  string // 审计表 TSV（全量解析结果）；空 = 不落
	Verify     bool   // 生成后用服务端装载器回读校验
}

// 描述文件（相对客户端资源根）。
const (
	DescFile = "text/chineses/string_buff_desc.idres"
	// SkillDescFile 招式描述：同名状态行的条件闸用。
	SkillDescFile = "text/chineses/string_skill_desc.idres"
)

// needsState 没点名的状态、却要挂一个才成立的原因：族里只有一个候选状态时用它。
var needsState = map[string]bool{"挂哪个状态定不了": true}

type report struct {
	Input            string         `json:"input"`
	Data             string         `json:"data"`
	Out              string         `json:"out"`
	DescribedBuffs   int            `json:"described_buffs"`
	Carriers         int            `json:"carriers"`
	NotEventful      int            `json:"described_without_eventprocess"`
	CarriersWithRows int            `json:"carriers_with_rows"`
	SkillRows        int            `json:"skill_rows"`
	Rows             int            `json:"rows"`
	RowsEnabled      int            `json:"rows_enabled"`
	RowsDisabled     int            `json:"rows_disabled"`
	Why              map[string]int `json:"why"`
	NoEvent          map[string]int `json:"lines_without_trigger"`
	Lookups          map[string]int `json:"state_lookups"`
	Unresolved       map[string]int `json:"unresolved_state_names,omitempty"`
	Audit            string         `json:"audit,omitempty"`
	Verify           *verifyRpt     `json:"verify,omitempty"`
}

type verifyRpt struct {
	Rows     int      `json:"rows"`
	Failures []string `json:"failures,omitempty"`
}

// Run 生成事件触发表：落盘 + 报告 + 控制台摘要。
func Run(opt Options) error {
	if opt.Data == "" {
		opt.Data = opt.Out
	}
	descPath := filepath.Join(opt.Client, filepath.FromSlash(DescFile))
	raw, err := res.ReadFile(descPath)
	if err != nil {
		return fmt.Errorf("状态描述缺席 %s（-client 指定客户端资源解压根）: %w", descPath, err)
	}
	skills, err := skilldata.Load(opt.Data)
	if err != nil {
		return fmt.Errorf("技能 / buff 产物不可用 %s（-data 指定服务端数据根）: %w", opt.Data, err)
	}
	// 几率词配置表（描述只写「有几率 / 大概率」没给数值的行按档取百分比；chance.go）。
	if words, err := loadChanceWords(opt.Data); err != nil {
		return err
	} else {
		chanceWords = words
	}
	g := newGen(skills.BuffIDsWithPrefix(""))
	// 取值面留在这里，gen 里只留闭包（单测直接喂）。
	g.defOf = func(id string, level int) (skilldata.BuffDefinition, bool) {
		def, err := skills.Buff(id, level)
		return def, err == nil
	}
	g.eventful = func(id string, levels int) bool {
		for level := 1; level <= levels; level++ {
			if def, ok := g.defOf(id, level); ok && def.EventProcess != 0 {
				return true
			}
		}
		return false
	}
	g.config = func(yield func(string, int, []configRow)) {
		for _, skill := range skills.IDs() {
			def, err := skills.Definition(skill, 1)
			if err != nil || def.Levels < 1 {
				continue
			}
			for level := 1; level <= def.Levels; level++ {
				yield(skill, level, configRows(skills, g, skill, level))
			}
		}
	}
	// 命中控制表已经给这一招挂上的状态不再挂一遍。
	g.mounted = hitMounted(opt.Data)
	if hit, err := hiteffect.LoadProduct(opt.Data); err == nil {
		hit.Each(func(e hiteffect.Effect) bool {
			if e.Buff != "" {
				g.hitBuffs[e.Skill+"|"+e.Buff] = true
			}
			return true
		})
	}
	// 同名状态行的 buff: / tbuff: 条件引用的状态得有人挂（closeDeadConds）：订正表里开着的行会挂的记上（产物自己的现算）。
	if cat, err := tables.Load(opt.Data); err == nil {
		cat.Each(func(t tables.Trigger) bool {
			if t.FromOverride() && t.Enabled && t.Add != "" {
				g.mounted[t.Add] = true
			}
			return true
		})
	}
	// 带注释的伤害计算行：事件触发的「伤害动作」按注释找自己那条（damageCalc）。
	comments := skills.DamageCalcComments()
	ids := make([]int, 0, len(comments))
	for id := range comments {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if entries := skills.DamageCalculate(id); len(entries) > 0 {
			g.calcs = append(g.calcs, damageRef{calc: id, comment: comments[id], entry: entries[0]})
		}
	}
	g.parseText(raw)
	g.armored = armorFlags(opt.Client) // 出招霸体：状态带不带霸体位（armor.go；share 缺席时按状态名认）
	// 招式描述：同名状态行按它核条件。读不到时同名状态行全关着（条件没法核，宁可少一个效果）。
	if skillRaw, err := res.ReadFile(filepath.Join(opt.Client, filepath.FromSlash(SkillDescFile))); err == nil {
		g.skillDescs = parseSkillText(skillRaw)
		g.skillNames = parseSkillNames(skillRaw) // 招式的名字：状态名是别的招式的名字时用（giver.go）
	}

	outDir := filepath.Join(opt.Out, "ini", "Skill")
	out := filepath.Join(outDir, tables.TriggerFile)
	rows, stats := g.build()
	if err := genutil.WriteFile(out, render(rows)); err != nil {
		return err
	}
	rep := &report{Input: descPath, Data: opt.Data, Out: outDir, DescribedBuffs: len(g.descs),
		Carriers: stats.carriers, NotEventful: stats.notEventful, CarriersWithRows: stats.carriersWithRows,
		SkillRows: stats.skillRows, Why: stats.why, NoEvent: stats.noEvent, Lookups: stats.lookup, Unresolved: g.unresolved}
	markers := 0
	for _, row := range rows {
		if row.Event == "*" {
			markers++
			continue
		}
		rep.Rows++
		if row.Enabled {
			rep.RowsEnabled++
		} else {
			rep.RowsDisabled++
		}
	}
	if opt.AuditPath != "" {
		if err := writeReport(opt.AuditPath, g.auditTSV()); err != nil {
			return err
		}
		rep.Audit = opt.AuditPath
	}
	if opt.Verify {
		rep.Verify = verify(opt.Out, rows, rep.Rows, markers)
		for _, failure := range rep.Verify.Failures {
			fmt.Fprintln(os.Stderr, "bufftrigger: verify 失败:", failure)
		}
		if n := len(rep.Verify.Failures); n > 0 {
			return fmt.Errorf("bufftrigger: verify 失败 %d 项", n)
		}
	}
	if opt.ReportPath != "" {
		blob, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return err
		}
		if err := writeReport(opt.ReportPath, append(blob, '\n')); err != nil {
			return err
		}
	}
	fmt.Printf("bufftrigger: 有描述的状态 %d 个，带事件包的载体 %d 个、入表 %d 个；招式行 %d；共 %d 行（生效 %d / 关着 %d / 等级标记 %d）→ %s\n",
		rep.DescribedBuffs, rep.Carriers, rep.CarriersWithRows, rep.SkillRows, rep.Rows, rep.RowsEnabled, rep.RowsDisabled, markers, out)
	printHistogram("关着", stats.why)
	printHistogram("不入表", stats.noEvent)
	printHistogram("状态落点", stats.lookup)
	if rep.Audit != "" {
		fmt.Printf("bufftrigger: 审计表 %s\n", rep.Audit)
	}
	if opt.ReportPath != "" {
		fmt.Printf("bufftrigger: 报告 %s\n", opt.ReportPath)
	}
	if rep.Verify != nil {
		fmt.Printf("bufftrigger: verify 通过（%d 行经 bufftrigger 回读一致）\n", rep.Verify.Rows)
	}
	return nil
}

func printHistogram(title string, hist map[string]int) {
	keys := make([]string, 0, len(hist))
	for key := range hist {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if hist[keys[i]] != hist[keys[j]] {
			return hist[keys[i]] > hist[keys[j]]
		}
		return keys[i] < keys[j]
	})
	for _, key := range keys {
		fmt.Printf("  %-8s %-40s %6d\n", title, key, hist[key])
	}
}

func writeReport(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// verify 用服务端装载器回读产物（不并订正表）：行数对得上，生成的每行（含等级标记）都在。
func verify(root string, rows []tables.Trigger, want, markers int) *verifyRpt {
	v := &verifyRpt{}
	cat, err := tables.LoadProduct(root)
	if err != nil {
		v.Failures = append(v.Failures, err.Error())
		return v
	}
	// 整行属性全同的出两遍的要报错：回读核对是对称的（产物和生成的行各有一份重复也对得上），拦不住——v1.13 抽 withTwin 时
	// 每一行都被追加了两遍，是收尾比对上一次产物才看出来的。
	seenRow := map[tables.Trigger]bool{}
	for _, row := range rows {
		if row.Event == "*" {
			continue
		}
		row.ResetOrd()
		if seenRow[row] {
			v.Failures = append(v.Failures, fmt.Sprintf("行 %s L%d %s %s→%s 出了两遍", row.ID, row.Level, row.Event, row.Target, row.Add))
			break
		}
		seenRow[row] = true
	}
	gotMarkers := map[string]bool{} // 等级标记不进取行面，按（载体, 等级）记
	cat.Each(func(t tables.Trigger) bool {
		if t.Event == "*" {
			gotMarkers[t.ID+"\x00"+strconv.Itoa(t.Level)] = true
		} else {
			v.Rows++
		}
		return true
	})
	if v.Rows != want || len(gotMarkers) != markers {
		v.Failures = append(v.Failures, fmt.Sprintf("回读 %d 行 / %d 标记 != 期望 %d / %d", v.Rows, len(gotMarkers), want, markers))
	}
	// 逐行回读：同一载体同一等级有几行同键的（都是直接回复、没有状态）按出现次序对。
	used := map[string]map[int]bool{}
	for _, row := range rows {
		slot := row.ID + "\x00" + strconv.Itoa(row.Level)
		if row.Event == "*" {
			if !gotMarkers[slot] {
				v.Failures = append(v.Failures, fmt.Sprintf("标记 %s L%d 回读缺席", row.ID, row.Level))
			}
			continue
		}
		merged := cat.All(row.ID, max(row.Level, 1))
		if used[slot] == nil {
			used[slot] = map[int]bool{}
		}
		at := -1
		for i, got := range merged {
			if !used[slot][i] && sameRow(got, row) {
				at = i
				break
			}
		}
		if at < 0 {
			if len(v.Failures) < 8 {
				v.Failures = append(v.Failures, fmt.Sprintf("行 %s L%d %s 回读缺席或不符", row.ID, row.Level, row.Event))
			} else {
				v.Failures = append(v.Failures, "…")
			}
			continue
		}
		used[slot][at] = true
	}
	return v
}

// sameRow 两行除等级序号（装载器按文件次序给的 ord）外是否相同。
func sameRow(a, b tables.Trigger) bool {
	a.ResetOrd()
	b.ResetOrd()
	return a == b
}

// configRow 配置里招式 → 状态的一处。target / event / chance 零值 = 伤害行的缺省（受击者、命中、100）。
type configRow struct {
	add      string
	addLevel int
	why      string // 非空 = 入表但关着
	source   string
	target   string
	event    string
	cond     string
	chance   int
	cost     string // 消耗（状态号:N / :all / hp:N / mp:N）
	word     string // 依据：状态名
	clause   string // 依据：招式描述里管它的那一句
	also     string // 这同一个状态还要挂给谁（v1.13：挂给选中的那一个人的、描述写着「与队友一起」的，自己也一份）
	remove   string // 摘状态（armor.go：出招霸体收招 / 被打断那一拍摘）
	durMS    int    // Add 的兜底时长（0 = 状态逐级行的时长）
}

type buildStats struct {
	carriers, notEventful, carriersWithRows, skillRows int
	why, noEvent, lookup                               map[string]int
}

type auditLine struct {
	carrier string
	level   int
	t       skilldesc.BuffTrigger
	row     tables.Trigger
}

// gen 一次构建的全部取值面。
type gen struct {
	ids      []string        // 全部 buff（字典序）
	known    map[string]bool // 全部 buff
	names    map[string]string
	byName   map[string][]string // 显示名 → buff
	byCore   map[string][]string // 显示名去掉间隔号 / 括号注记 → buff（stateByName；首次用时建）
	descs    map[string]map[int]string
	hitBuffs map[string]bool // 命中控制表已经挂上的（技能|buff）
	// mounted 订正表 / 命中控制表里开着的行会挂的状态（nil = 不判）：同名状态行的 buff: / tbuff: 条件引用的状态得有人挂
	// （closeDeadConds）。产物自己的行在 closeDeadConds 里现算。
	mounted map[string]bool
	// 取值面（Run 里接真实数据根；单测直接喂）。
	defOf    func(id string, level int) (skilldata.BuffDefinition, bool)
	eventful func(id string, levels int) bool // 逐级行带 EventProcess
	config   func(yield func(skill string, level int, rows []configRow))
	familyOf map[string][]string
	calcs    []damageRef // 带设计注释的伤害计算行（行号升序；Run 里接真实数据根，单测直接喂）
	audit    []auditLine
	// 同名状态行（sameNameRow）：招式描述（键小写；nil = 文案表没读到）与数字尾缀状态的族。
	skillDescs map[string]map[int]string
	// skillNames 招式的名字（键小写；nil = 文案表没读到）与名字 → 招式号：状态名是别的招式的名字时用（giver.go）。
	skillNames  map[string]string
	bySkillName map[string][]string
	// unresolved 条件句里对不上状态号的名字（「若目标存在“泽”」的泽）→ 出现次数；报告里列出来看是哪些对不上。
	unresolved map[string]int
	numeric    map[string][]string // 去掉数字尾缀的 ID → 带尾缀的 ID（尾缀的数升序）；首次用时建
	// 出招霸体（armor.go）：状态带不带霸体位（nil = 只看状态名）；别的招的描述点名的（nil = 还没扫）。
	armored         func(id string) bool
	armorGiven      map[string][]armorGiven
	armorUnresolved map[string]bool // 记过一次的对不上号的名字（招式|名字）
}

// noteUnresolved 条件句里的状态名对不上状态号（「若目标存在“泽”」的泽）：记一笔，报告里列出来。
func (g *gen) noteUnresolved(name string) {
	if g.unresolved == nil {
		g.unresolved = map[string]int{}
	}
	g.unresolved[name]++
}

func newGen(ids []string) *gen {
	g := &gen{ids: ids, known: map[string]bool{}, names: map[string]string{}, byName: map[string][]string{},
		descs: map[string]map[int]string{}, hitBuffs: map[string]bool{}, familyOf: map[string][]string{}}
	for _, id := range ids {
		g.known[id] = true
	}
	return g
}

// parseText 读状态名与逐级描述。键 desc_<buff>_<级>[_<尾缀>]：取最长的已知 buff ID 当前缀
// （desc_buf_ng_wd_003_1_0 是 buf_ng_wd_003_1 的 0 级，不是 buf_ng_wd_003 的 1 级）。值等于
// 键名的是占位。
func (g *gen) parseText(raw []byte) {
	sc := bufio.NewScanner(bytes.NewReader(toUTF8(raw)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		key, text, ok := strings.Cut(sc.Text(), "=")
		if !ok || text == key {
			continue
		}
		if g.known[key] {
			g.names[key] = text
			continue
		}
		rest, ok := strings.CutPrefix(key, "desc_")
		if !ok {
			continue
		}
		for n := len(rest); n > 0; n-- {
			if rest[n-1] != '_' || !g.known[rest[:n-1]] {
				continue
			}
			level, tail, _ := strings.Cut(rest[n:], "_")
			if _, err := strconv.Atoi(level); err != nil || (tail != "" && tail != "0") {
				break
			}
			lv, _ := strconv.Atoi(level)
			if g.descs[rest[:n-1]] == nil {
				g.descs[rest[:n-1]] = map[int]string{}
			}
			g.descs[rest[:n-1]][lv] = text
			break
		}
	}
	for id, name := range g.names {
		g.byName[name] = append(g.byName[name], id)
	}
	for name := range g.byName {
		sort.Strings(g.byName[name])
	}
}

// build 全部载体 → 产物行（状态字典序，再接配置来的招式行）。
func (g *gen) build() ([]tables.Trigger, buildStats) {
	stats := buildStats{why: map[string]int{}, noEvent: map[string]int{}, lookup: map[string]int{}}
	carriers := make([]string, 0, len(g.descs))
	for id := range g.descs {
		carriers = append(carriers, id)
	}
	sort.Strings(carriers)
	var out []tables.Trigger
	for _, id := range carriers {
		top := 0
		perLevel := map[int][]tables.Trigger{}
		for level, text := range g.descs[id] {
			if level == 0 { // 0 级是总述（各等级相同的数在这里没写，冷却也不写）
				continue
			}
			perLevel[level] = g.carrierRows(id, level, text, &stats)
			top = max(top, level)
		}
		if len(perLevel) == 0 {
			continue
		}
		if !g.eventful(id, top) {
			stats.notEventful++
			continue
		}
		stats.carriers++
		rows := collapse(id, perLevel, top)
		if len(rows) > 0 {
			stats.carriersWithRows++
		}
		out = append(out, rows...)
	}
	skillLevels := map[string]map[int][]tables.Trigger{}
	g.config(func(skill string, level int, rows []configRow) {
		if len(rows) == 0 {
			return
		}
		if skillLevels[skill] == nil {
			skillLevels[skill] = map[int][]tables.Trigger{}
		}
		for _, r := range rows {
			t := tables.Trigger{ID: skill, Level: level, Event: r.event, Enabled: r.why == "", Why: r.why, Chance: r.chance,
				Cond: r.cond, Target: r.target, Add: r.add, AddLevel: r.addLevel, Cost: r.cost, Source: r.source, Word: r.word, Clause: r.clause,
				DurMS: r.durMS, Remove: r.remove}
			if t.Event == "" { // 伤害行的缺省：命中、挂给受击者
				t.Event = tables.EventHit
			}
			if t.Chance == 0 {
				t.Chance = 100
			}
			if t.Target == "" {
				t.Target = skilldesc.TargetVictim
			}
			skillLevels[skill][level] = append(skillLevels[skill][level], t)
			stats.skillRows++
			if r.why != "" {
				stats.why["关："+r.why]++
			}
		}
	})
	skills := make([]string, 0, len(skillLevels))
	for skill := range skillLevels {
		skills = append(skills, skill)
	}
	sort.Strings(skills)
	for _, skill := range skills {
		top := 0
		for level := range skillLevels[skill] {
			top = max(top, level)
		}
		out = append(out, collapse(skill, skillLevels[skill], top)...)
	}
	out = g.closeDeadConds(out, &stats)
	return out, stats
}

// hitMounted 命中控制表开着会挂的状态——读的是并了订正表的（只挂在订正行上的状态也是有人挂的）。
func hitMounted(data string) map[string]bool {
	m := map[string]bool{}
	if hit, err := hiteffect.Load(data); err == nil {
		hit.Each(func(e hiteffect.Effect) bool {
			if e.Buff != "" {
				m[e.Buff] = true
			}
			return true
		})
	}
	return m
}

// closeDeadConds 同名状态行里「自身 / 对方带着“X”状态」的 X，得有别的开着的一行会挂它（产物、订正表、命中控制表）；
// 没有的这一行条件永远不成立——关着写明，挂它的行开了下次生成跟着开。自己挂的就是自己要带着的不算（都没有别的行挂
// 它的话，这一行一次也成立不了）；连着的（挂它的那一行也这么关了）一轮一轮关到不再变为止。出招霸体行（armor.go）
// 也过这一道；出招那一行关了的，给它配的收招 / 被打断摘的那两行不出。返回过滤后的行。
func (g *gen) closeDeadConds(rows []tables.Trigger, stats *buildStats) []tables.Trigger {
	if g.mounted == nil {
		return rows
	}
	for changed := true; changed; {
		mounted := map[string]int{} // 状态号 → 开着的行里挂它的有几行
		for id := range g.mounted {
			mounted[id] = 1 << 20 // 订正表 / 命中控制表来的，不随产物里的行关掉
		}
		for _, r := range rows {
			if r.Add != "" && (r.Enabled || strings.HasPrefix(r.Why, whySameSelfLand)) { // 引擎在判定帧挂的（selfland）也算有人挂
				mounted[r.Add]++
			}
		}
		changed = false
		for i := range rows {
			r := &rows[i]
			if !r.Enabled || r.Source != "config-name" && r.Source != "cast-armor" {
				continue
			}
			for _, part := range r.CondList() {
				var id string
				switch {
				case strings.HasPrefix(part, tables.CondBuff):
					id = part[len(tables.CondBuff):]
				case strings.HasPrefix(part, tables.CondBuffN):
					id, _, _ = strings.Cut(part[len(tables.CondBuffN):], ":")
				case strings.HasPrefix(part, tables.CondTargetBuff):
					id = part[len(tables.CondTargetBuff):]
				default:
					continue
				}
				others := mounted[id]
				if r.Add == id { // 自己挂的就是自己要带着的：不算
					others--
				}
				if others > 0 {
					continue
				}
				r.Enabled, r.Why = false, whySameCondState+"（"+stateName(g.names[id])+" "+id+"）"
				stats.why["关："+whySameCondState]++
				changed = true
				break
			}
		}
	}
	live := map[string]bool{} // 还开着的出招霸体行：招式|等级|挂的状态
	for _, r := range rows {
		if r.Enabled && r.Source == "cast-armor" && r.Add != "" {
			live[r.ID+"|"+strconv.Itoa(r.Level)+"|"+r.Add] = true
		}
	}
	kept := rows[:0]
	for _, r := range rows {
		if r.Source == "cast-armor" && r.Remove != "" && !live[r.ID+"|"+strconv.Itoa(r.Level)+"|"+r.Remove] {
			continue
		}
		kept = append(kept, r)
	}
	return kept
}

// carrierRows 一个载体一个等级的描述 → 产物行。没有触发词的只进审计。
func (g *gen) carrierRows(carrier string, level int, text string, stats *buildStats) []tables.Trigger {
	var out []tables.Trigger
	for _, t := range skilldesc.ParseBuffTriggers(text, g.names[carrier]) {
		if t.Event == "" {
			stats.noEvent[t.Why]++
			g.audit = append(g.audit, auditLine{carrier, level, t, tables.Trigger{}})
			continue
		}
		row := g.row(carrier, level, t, stats)
		g.audit = append(g.audit, auditLine{carrier, level, t, row})
		out = append(out, row)
	}
	return out
}

// row 一处触发 → 产物行：定挂哪个状态、冷却状态；定不了的关着写原因。
func (g *gen) row(carrier string, level int, t skilldesc.BuffTrigger, stats *buildStats) tables.Trigger {
	row := tables.Trigger{ID: carrier, Level: level, Event: t.Event, Enabled: true, Cond: t.Cond, Target: skilldesc.TargetSelf,
		Chance: max(t.Chance, 0), Heal: t.Heal, MP: t.MP, CDMS: t.CDMS, Count: t.Count, Source: "desc", Word: t.State, Clause: t.Clause}
	if t.Target == skilldesc.TargetAttacker {
		row.Target = skilldesc.TargetAttacker // hit 的对手方是受击者
		if t.Event == "hit" {
			row.Target = skilldesc.TargetVictim
		}
	}
	why := t.Why
	wordChance := 0
	if t.Chance < 0 { // 提了几率没给数值：按档取配置表的百分比（chance.go），解析器加的那一段原因去掉；
		why = dropWhyPart(why, chanceWhy) // 几率说的是属性的（被暴击几率提高）不开，原因换成它
		if !chanceProc(t.Clause) {        // 几率说的是属性的（被暴击几率提高）不开，原因换成它
			why = joinWhy(why, whyChanceAttr)
		} else {
			if n, ok := chanceOfGrade(t.Chance); ok {
				wordChance = n
			} else { // 「极低概率」这种没定数值的档：关着等人配
				why = joinWhy(why, whyChanceNoGrade+"（"+chanceGradeName(t.Chance)+"）")
			}
		}
	}
	switch {
	case t.State != "":
		var w string
		row.Add, w = g.resolveState(carrier, t.State, t.Quoted, level)
		why = joinWhy(why, w)
	case needsState[why] && t.Heal == "" && t.MP == "" && stateWanted(t.Clause):
		// 没点名、也没有直接的数：族里只有一个候选状态时就是它。
		if id := g.soleState(carrier, level); id != "" {
			row.Add = id
			why = ""
			stats.lookup["族内唯一候选状态"]++
		}
	}
	if t.CondState != "" {
		// 「若自身存在“X”」：条件点名的状态对成 buff:<状态号>；对不上的按原文关着。
		if id, w := g.resolveState(carrier, t.CondState, true, level); w == "" {
			if row.Cond == "" {
				row.Cond = tables.CondBuff + id
			} else {
				row.Cond += "," + tables.CondBuff + id
			}
		} else {
			why = joinWhy(why, "带条件：自身存在“"+t.CondState+"”")
		}
	}
	if row.Add != "" && why == "" {
		// 挂得上的才开：引擎不挂没有时长、又不叠层的状态（挂上就是永久的），开着只是每次事件留一行痕。
		if def, ok := g.defOf(row.Add, max(row.AddLevel, level)); ok && def.LifeTimeMS == 0 && def.OverlayCount == 0 {
			why = "状态没有时长、也不叠层，挂不上"
		}
	}
	if t.CDMS > 0 {
		row.CD = g.cdOf(carrier, level, t.CDMS)
	}
	if head := damageHead(why); head != "" {
		why = replaceHead(why, g.damageRow(&row, carrier, level, t, stats))
	}
	if why == "" && row.Add == "" && row.Heal == "" && row.MP == "" && row.Lua == "" && row.Ctrl == "" && row.Remove == "" {
		// 什么都不挂、也不回复的行不能开着：解析器没认出写法的（「命中目标时有几率注入一股“绛雪真气”」没抽出状态）
		// 此前靠「几率没给数值」那一段原因关着——几率按档取到了数以后（v1.13），这里补上原因。
		why = "挂哪个状态定不了"
	}
	row.Why, row.Enabled = why, why == ""
	if row.Enabled && t.Chance < 0 { // 关着的行几率照旧记 0
		row.Chance = wordChance
	}
	if !row.Enabled {
		stats.why["关："+why]++
	}
	return row
}

var (
	addVerbRe  = regexp.MustCompile(`添加|获得|赋予|施加|陷入|激发|进入|成为|一层|[一二两四五六七八九十\d]+层`)
	propVerbRe = regexp.MustCompile(`提高|提升|增加|降低|减少|增强|削弱`)
	durationRe = regexp.MustCompile(`[一二两四五六七八九十\d]+\s*秒`)
)

// stateWanted 这一句读着像在挂一个状态：有挂状态的动词，或是「N 秒内提高…」这种带时长的
// 属性变化。只说属性变化、又没时长的（「攻击时降低目标内功防御」「增加 5% 消耗」）不定。
func stateWanted(clause string) bool {
	return addVerbRe.MatchString(clause) || (propVerbRe.MatchString(clause) && durationRe.MatchString(clause))
}

func joinWhy(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "；" + b
}

// family 状态的族：根（buf_ng_wd_003）自己和 buf_ng_wd_003_… 全部（字典序）。载体自己就是
// 根的（buf_CS_wd_tjj04）族是它的 _01 这类后续状态。
func (g *gen) family(id string) []string {
	if ids, ok := g.familyOf[id]; ok {
		return ids
	}
	root := id
	for {
		i := strings.LastIndex(root, "_")
		if i < 0 || !g.known[root[:i]] {
			break
		}
		root = root[:i]
	}
	ids := []string{root}
	for _, other := range g.ids {
		if len(other) > len(root) && strings.HasPrefix(other, root) && other[len(root)] == '_' {
			ids = append(ids, other)
		}
	}
	g.familyOf[id] = ids
	return ids
}

func isCD(id string) bool { return strings.Contains(id, "_cd") }

// lookupFamily 找状态用的族：自己的族；会心版（mind_buf_…）的载体没有自己的后续状态，借
// 本体（去掉 mind_）那一族的。
func (g *gen) lookupFamily(carrier string) []string {
	ids := append([]string(nil), g.family(carrier)...)
	if twin, ok := strings.CutPrefix(carrier, "mind_"); ok && g.known[twin] {
		seen := map[string]bool{}
		for _, id := range ids {
			seen[id] = true
		}
		for _, id := range g.family(twin) {
			if !seen[id] {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

var subNameRe = regexp.MustCompile(`^\s*<font[^>]*>\s*([^<]{1,16}?)\s*[：:]?\s*</font>`)

// orderOf 行首带色的子效果名在这一级描述里的次序 ↔ 族里没单独起名的状态（没有显示名、或
// 就叫载体自己的名字）按 ID 的次序；两边个数一样才配（太极神功的「化气」「引劲」↔ _01 / _02）。
func (g *gen) orderOf(carrier string, level int) map[string]string {
	text := g.descs[carrier][level]
	title := g.names[carrier]
	var names, cands []string
	for _, line := range brRe.Split(text, -1) {
		if m := subNameRe.FindStringSubmatch(line); m != nil && m[1] != title {
			names = append(names, strings.TrimRight(m[1], "：:"))
		}
	}
	named := map[string]bool{}
	for _, member := range g.family(carrier) {
		if member == carrier || isCD(member) {
			continue
		}
		if name := g.names[member]; name == "" || name == title {
			cands = append(cands, member) // 没单独起名的
		} else {
			named[name] = true // 族里按显示名就对得上的（太极为道），不占次序
		}
	}
	var unnamed []string
	for _, name := range names {
		if !named[name] {
			unnamed = append(unnamed, name)
		}
	}
	names = unnamed
	if len(names) == 0 || len(names) != len(cands) {
		return nil
	}
	out := map[string]string{}
	for i, name := range names {
		out[name] = cands[i]
	}
	return out
}

// resolveState 点名的效果名 → 状态：族内按显示名（冷却状态不算）；行首带色的子效果名再按
// 次序配族里没起名的状态；引号里的状态名族里没有时对全表唯一的同名状态。都对不上返回原因。
func (g *gen) resolveState(carrier, name string, quoted bool, level int) (id, why string) {
	var hits []string
	selfHit := false // 点名只对上载体自己的：常驻的被动机不是挂上去的状态
	for _, member := range g.lookupFamily(carrier) {
		if g.names[member] != name || isCD(member) {
			continue
		}
		if carrierSelf(carrier, member) {
			selfHit = true
			continue
		}
		hits = append(hits, member)
	}
	if len(hits) == 1 {
		return hits[0], ""
	}
	if len(hits) > 1 {
		return "", "「" + name + "」在族里对上几个状态"
	}
	if !quoted {
		if id := g.orderOf(carrier, level)[name]; id != "" {
			return id, ""
		}
		return "", "「" + name + "」对不上族里的状态"
	}
	// 族里对不上：全表唯一的同名状态（冷却状态不是挂上去的效果）。
	var global []string
	for _, id := range g.byName[name] {
		if !isCD(id) && !carrierSelf(carrier, id) {
			global = append(global, id)
		}
	}
	switch {
	case len(global) == 1:
		return global[0], ""
	case len(global) > 1:
		return "", "「" + name + "」重名，对不上是哪个状态"
	}
	if selfHit {
		return "", "「" + name + "」只对上载体自己（常驻的被动机不是挂上去的状态）"
	}
	return "", "「" + name + "」对不上状态"
}

// carrierSelf id 是不是载体自己（或它的 mind_ 孪生：同一个被动机的两个写法）。描述里点名
// 的名字常常就是载体自己的显示名（「招架成功后，自身获得“五岳排山惊天势”状态」），挂上去
// 的状态是族里同名的那个，不是载体。
func carrierSelf(carrier, id string) bool {
	return strings.TrimPrefix(id, "mind_") == strings.TrimPrefix(carrier, "mind_")
}

// soleState 族里（除自己）可见、有时长、不是冷却状态的候选；只有一个才是它。
func (g *gen) soleState(carrier string, level int) string {
	var hits []string
	for _, member := range g.family(carrier) {
		if member == carrier || isCD(member) {
			continue
		}
		if def, ok := g.defOf(member, level); ok && def.Visible && def.LifeTimeMS > 0 {
			hits = append(hits, member)
		}
	}
	if len(hits) == 1 {
		return hits[0]
	}
	return ""
}

// cdOf 冷却状态：族里的 _cd 状态里，逐级 LifeTime 与描述的秒数对得上的优先（上清无极功
// 的 200 秒是「丹气过盛」、15 秒是「金丹回气」）；对不上而只有一个的用它；时长都由它带，
// 对不上时按 CDMS 记。
func (g *gen) cdOf(carrier string, level, cdms int) string {
	var cands []string
	for _, member := range g.family(carrier) {
		if isCD(member) {
			cands = append(cands, member)
		}
	}
	if len(cands) == 0 {
		return ""
	}
	if len(cands) == 1 {
		return cands[0]
	}
	for _, id := range cands {
		if def, ok := g.defOf(id, level); ok && def.LifeTimeMS == cdms {
			return id
		}
	}
	return ""
}

// ---- 伤害动作 ----

const (
	// whyNoCalc 是伤害动作、但对不上伤害计算行。
	whyNoCalc = "伤害计算行对不上"
	// whyStateDamage 行上挂着状态：伤害归那个状态带；一行里又挂状态又结算，表不表达。
	whyStateDamage = "带着状态：伤害由那个状态带（又挂状态又结算，表不表达）"
	// whyNamedOther 伤害计算行点名的码是族里上一级的状态，由它接（两个都接，同时在身打两份）。
	whyNamedOther = "伤害计算行点的是族里上一级的状态，由它接（两个都接会打两份）"
)

// damageRef 一条带设计注释的伤害计算行（Skill_DamageCalculate 的 r 列第一条：公式号、伤害系、实参）。
type damageRef struct {
	calc    int
	comment string
	entry   skilldata.DamageEntry
}

// damageHead 关行原因的头一段是解析器那两句「伤害没做」时的那一句；空 = 不是。
func damageHead(why string) string {
	head, _, _ := strings.Cut(why, "；")
	if head == "附加伤害没做" || head == "直接造成伤害没做" {
		return head
	}
	return ""
}

// replaceHead 把「；」连起来原因的头一段换成 head。
func replaceHead(why, head string) string {
	_, rest, _ := strings.Cut(why, "；")
	if head == "" {
		return rest
	}
	if rest == "" {
		return head
	}
	return head + "；" + rest
}

// damageRow 解析器记成「附加 / 直接伤害没做」的行怎么落：
//   - 不是「事件一发生就对对手方造成一次伤害」的（持续伤害、受到伤害增减、一段时间里才生效…）
//     改判，原因换成那一种（skilldesc.DamageAction）；
//   - 是的：行上挂着状态的不接（伤害归那个状态带）；其余按伤害计算行的注释找自己那条——
//     对上了写 Calc 与兜底脚本、去掉这条原因（别的关行原因照留），对不上换成「伤害计算行对不上」。
func (g *gen) damageRow(row *tables.Trigger, carrier string, level int, t skilldesc.BuffTrigger, stats *buildStats) string {
	spec, why := skilldesc.DamageAction(t)
	if why != "" {
		stats.lookup["伤害行改判："+why]++
		return why
	}
	if row.Add != "" {
		return whyStateDamage
	}
	calc, other := g.damageCalc(carrier, level, spec)
	if calc > 0 {
		// 伤害打给对手方：hit 是受击者，被打 / 招架住的是攻击者（句子里没点名的也照此写明）。
		row.Calc, row.Lua, row.Target = calc, tables.ExtraDamageLua, skilldesc.TargetVictim
		if t.Event != tables.EventHit {
			row.Target = skilldesc.TargetAttacker
		}
		stats.lookup["伤害计算行（按注释对上）"]++
		return ""
	}
	if other {
		return whyNamedOther
	}
	return whyNoCalc
}

var (
	// 等级写法：「等级1」「Lv1 / L1」「…伤害1」「1级」。小写 l 单独带数字不算（注释尾巴上的招式码
	// 「-wx_jh_xl06」）。
	dcLevelRe   = regexp.MustCompile(`(?:等级|[Ll][Vv]|L|伤害)[\s:：-]*(\d{1,2})(?:[^0-9]|$)|(\d{1,2})\s*级`)
	dcNotHurtRe = regexp.MustCompile(`回血|回蓝|回复|恢复|治疗|怒气|修为|经验|吸蓝|减伤|减免|护盾|耐力|耐久|防御|内防|命中|轻功`)
)

// damageCalc 这一行走哪条伤害计算行：官服的链（EventProcess 行 → 伤害计算行号）拿不到，
// 只有伤害计算行的设计注释点得名——注释里有载体的 ID（自己的、族里上一级的）或显示名；
// 注释写了等级的要等于载体等级；描述写了伤害系 / 点数 / 百分比的，还要跟那一行的伤害系 /
// 实参对得上。同一等级恰有一条才算，其次注释没写等级的恰有一条才算；都没有、或有几条返回 0。
// 对不上、且有伤害计算行点的是族里上一级的状态时 other 为真（whyNamedOther）。
func (g *gen) damageCalc(carrier string, level int, spec skilldesc.DamageSpec) (calc int, other bool) {
	var leveled, plain []int
	for _, ref := range g.calcs {
		byID, ok, namedOther := g.damageNamed(ref.comment, carrier)
		other = other || namedOther
		// 只按显示名对上的要描述里有伤害系 / 点数 / 百分比可核（两个字的显示名太容易撞）。
		if !ok || !byID && !spec.Checkable() || !damageAgrees(ref, spec) {
			continue
		}
		switch commentLevel(ref.comment) {
		case level:
			leveled = append(leveled, ref.calc)
		case 0:
			plain = append(plain, ref.calc)
		}
	}
	if len(leveled) == 1 {
		return leveled[0], false
	}
	if len(leveled) == 0 && len(plain) == 1 {
		return plain[0], false
	}
	return 0, other
}

// damageNamed 伤害计算行的注释点没点名这个载体：按 ID（byID）或显示名。注释点名的码若是
// 表里别的状态（族里上一级 buf_xxx 自己就是状态），那是它的，不算到这个载体头上——两个都接，
// 同时在身就打两份；namedOther 为真说明有这样的码被跳过了。
func (g *gen) damageNamed(comment, carrier string) (byID, ok, namedOther bool) {
	codes := damageCodes(carrier)
	own := min(2, len(codes)) // 自己的两种写法；其后是族里上一级的
	for _, code := range codes[:own] {
		if tokenIn(comment, code) {
			return true, true, false
		}
	}
	for _, code := range codes[own:] {
		if tokenIn(comment, code) {
			if g.known["buf_"+strings.TrimPrefix(code, "buf_")] || g.known["mind_buf_"+strings.TrimPrefix(code, "buf_")] {
				namedOther = true
			} else {
				return true, true, false
			}
		}
	}
	for _, code := range codes {
		if name := g.names[code]; len([]rune(name)) >= 2 && strings.Contains(comment, name) {
			return false, true, false
		}
	}
	return false, false, namedOther
}

// damageCodes 载体在伤害计算行的注释里可能出现的写法，长在前：自己的 ID、去掉 mind_ 的、族里
// 上一级的 ID（buf_ng_bh_001_01 → buf_ng_bh_001）；带 buf_ / buff_ 前缀的另给去掉前缀的写法
// （招式的状态 buf_CS_x_y_01 → CS_x_y）。再往上就只剩门派那种两段的短码，不要。
func damageCodes(carrier string) []string {
	var out []string
	for c := strings.TrimPrefix(carrier, "mind_"); ; {
		out = append(out, c)
		switch {
		case strings.HasPrefix(c, "buf_"):
			out = append(out, c[4:])
		case strings.HasPrefix(c, "buff_"):
			out = append(out, c[5:])
		}
		i := strings.LastIndex(c, "_")
		need := 2
		if strings.HasPrefix(c, "buf_") || strings.HasPrefix(c, "buff_") {
			need = 3
		}
		if i < 0 || strings.Count(c[:i], "_") < need {
			return out
		}
		c = c[:i]
	}
}

// tokenIn code 在 s 里作为一个完整的记号出现（前后不是字母数字下划线）。
func tokenIn(s, code string) bool {
	for at := 0; ; {
		i := strings.Index(s[at:], code)
		if i < 0 {
			return false
		}
		i += at
		if (i == 0 || !isWordByte(s[i-1])) && (i+len(code) == len(s) || !isWordByte(s[i+len(code)])) {
			return true
		}
		at = i + 1
	}
}

func isWordByte(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// commentLevel 注释里的等级（「等级1」「1级」「Lv1」「…伤害1」）；没写是 0。说的是回血、
// 怒气这类不是伤害的，等级当 -1（不取）。
func commentLevel(comment string) int {
	if dcNotHurtRe.MatchString(comment) && !strings.Contains(comment, "伤害") {
		return -1
	}
	m := dcLevelRe.FindStringSubmatch(comment)
	if m == nil {
		return 0
	}
	if m[2] != "" {
		m[1] = m[2]
	}
	level, _ := strconv.Atoi(m[1])
	return level
}

// damageAgrees 描述里的伤害系 / 点数 / 百分比跟伤害计算行对得上（没写的不核）。
func damageAgrees(ref damageRef, spec skilldesc.DamageSpec) bool {
	if spec.Type >= 0 && spec.Type != ref.entry.DamageType {
		return false
	}
	if spec.Points == "" && spec.Percent == "" {
		return true
	}
	for _, arg := range ref.entry.Args[:min(3, len(ref.entry.Args))] {
		if a, err1 := strconv.ParseFloat(arg, 64); err1 == nil {
			if b, err2 := strconv.ParseFloat(spec.Points, 64); err2 == nil && a == b {
				return true
			}
			if b, err2 := strconv.ParseFloat(spec.Percent, 64); err2 == nil && a == b/100 { // 「N%…伤害」对实参的小数
				return true
			}
		}
	}
	return false
}

// configRows 配置里招式一个等级 → 状态：伤害计算行带 buff 实参的；同名状态族（sameNameRow）。
// withTwin 这一行之外还要出的那一份（v1.13：挂给选中的那一个人的、描述写着「与队友一起」「目标与自身互相共鸣」的，
// 自己也一份）；没有的另一份时就只有它自己。
func withTwin(row configRow) []configRow {
	if row.also == "" {
		return []configRow{row}
	}
	twin := row
	twin.target, twin.also = row.also, ""
	return []configRow{row, twin}
}

func configRows(skills *skilldata.Catalog, g *gen, skill string, level int) []configRow {
	def, err := skills.Definition(skill, level)
	if err != nil {
		return nil
	}
	var out []configRow
	seen := map[string]bool{}
	armor := g.castArmorRows(skill, level) // 出招霸体（armor.go）：不受下面同名状态那几道闸
	add := func(row configRow) {
		if !g.known[row.add] || seen[row.add] || g.hitBuffs[skill+"|"+row.add] {
			return
		}
		seen[row.add] = true
		for _, r := range withTwin(row) { // 同一个状态还要挂给别人的那一份（不去重：它就是这一行的另一半）
			out = append(out, r)
		}
	}
	for _, e := range skills.DamageCalculate(def.DamageCalculate) {
		for i, arg := range e.Args {
			if !strings.HasPrefix(arg, "buf_") {
				continue
			}
			addLevel := 0
			if i+1 < len(e.Args) {
				addLevel, _ = strconv.Atoi(e.Args[i+1])
			}
			add(configRow{add: arg, addLevel: addLevel, source: "config"})
		}
	}
	// 同名状态：架招 / 被动技的不算；族员可见、有时长的才是挂在身上的状态。
	if def.EffectType == 3 || def.LaunchType != 0 { // 架招 / 被动技描述里的出招霸体说的是它自动施展的那一招（_hide，自己有行），不出招霸体行
		return out
	}
	ids, root := g.sameNameIDs(skill), "buf_"+skill
	// 本招的名字命名的状态挂在别的招式的号下的（魅影幢幢的 buf_CS_jh_myjf02）：补进族里（giver.go）。本招按号没有根的
	// 只看补进来的——号下的数字尾缀是别的状态（野球拳·壹号下的「石化 / 突击」），族照旧不铺。
	extra := g.displacedStates(skill, ids)
	if !g.known[root] {
		if len(extra) == 0 {
			return append(out, armor...)
		}
		ids, root = extra, extra[0]
	} else {
		ids = append(ids, extra...)
	}
	extraOf := map[string]bool{}
	for _, id := range extra {
		extraOf[id] = true
	}
	if def.IsDamage != 1 { // 非伤害技没有命中事件：只留根那一行关着写明原因，不铺族
		ids = ids[:1]
	}
	// 分档 / 分段：后续状态与根同名又同性质（负面 / 增益），或自己的描述去掉数字后与别的成员一样
	// （wx_ 一族的「化解内力毒瓶 _02…_04」「阳关三叠（减速） _01…_09」）——同一个状态的好几档，不是另一种效果。
	rootNegative := g.harmfulState(root)
	if rb, err := skills.Buff(root, max(level, 1)); err == nil {
		rootNegative = rb.IsDamage || rootNegative
	}
	keys := map[string]int{}
	for _, id := range ids {
		if key := g.descKey(id); key != "" {
			keys[key]++
		}
	}
	for _, id := range ids {
		buff, err := skills.Buff(id, max(level, 1))
		if err != nil || !buff.Visible || buff.LifeTimeMS <= 0 {
			continue
		}
		negative := buff.IsDamage || g.harmfulState(id)
		// 补进来的名字就是本招的名字，与根同名说明不了什么：只按说明判是不是同一个状态的几档。
		staged := id != root && (g.names[id] != "" && g.names[id] == g.names[root] && negative == rootNegative && !extraOf[id] ||
			keys[g.descKey(id)] >= 2 && extraOf[id] == extraOf[root])
		add(g.sameNameRow(skill, level, def, id, buff, staged))
	}
	return append(out, armor...)
}

// ---- 同名状态 ----

// 同名状态行关着的原因。头一段都是「招式的同名状态」——待裁决清单（tools/skilltext/
// bufftrigger_pending_doc.py）按它归节。
const (
	whySameNoHit     = "招式的同名状态：非伤害技，没有命中事件可挂（出招即挂自身只开了无条件的增益；这一行是负面状态或带条件的，给谁没逐行读）"
	whySameNoHitAim  = "招式的同名状态：非伤害技要选目标（状态是给选中的那个人还是给自己，没逐行读）"
	whySameNoHitBare = "招式的同名状态：非伤害技没名没说明（招式描述没点到它、状态自己的说明又是空的，只认时长对得上的）"
	whySameSelfLand  = "招式的同名状态：不用开——落在自己身上那一拍由引擎挂同名 buff（selfland.go，官服帧序），触发表不出出招行"
	// 同名 buff 在 skilldata 的跳过表里：引擎的自身落点不挂它，这一行也不能按「无条件自身增益」开出招行。
	whySameSelfLandSkip = "招式的同名状态：不对号——同名 buff 不是招式直接给的那一个（标记 / 给敌人的 / 有条件的），引擎的自身落点也不挂它；要开得换成描述里的那一个状态"
	whySameFamily       = "招式的同名状态：不是玩家武学（CS_ / wx_ / wuji_ 以外的技能族），给谁没核"
	whySameNoText       = "招式的同名状态：招式描述缺席，条件没法核"
	whySameTwin         = "招式的同名状态：族里的后续状态，描述里没点名、也没写它的效果——是哪一招、哪一拍挂的说不准"
	whySameStage        = "招式的同名状态：后续状态与根同名同性质、或与别的成员描述相同——同一个状态的分档 / 分段，不是另一种效果"
	whySameChance       = "招式的同名状态：描述写了几率没给数值"
	whySameChance2      = "招式的同名状态：几处几率写的数不一样"
	whySameParry        = "招式的同名状态：招架条件两可"
	whySameParry0       = "招式的同名状态：带条件：招架"
	whySameFeintParried = "招式的同名状态：带条件：招架（虚招不会被招架住——举架的人挨虚招是破架；这里写的是不是「破防成功」要人读一句）"
	whySameCond         = "招式的同名状态：带条件："
	whySameCondSelf     = "招式的同名状态：带条件：招架 / 暴击写的是对目标的效果，自身这一份带不带这个条件没写"
	whySameCondFar      = "招式的同名状态：没点名，招架 / 几率写的是对%s那一份的——这一份带不带没写"
	whySameSide         = "招式的同名状态：全文只写了给%s，状态又是%s、自己又没写效果——给谁两可"
	whySameHarmSelf     = "招式的同名状态：状态的名字就是控制 / 负面（定身、眩晕…），点名的几句却把它写给自己——给谁两可"
	whySameOtherSkill   = "招式的同名状态：状态名是别的招式的名字（%s＝%s），本招的名字和描述都没提它——是那一招给的，本招不挂"
	whySameDisplaced    = "招式的同名状态：名字是本招的名字、却挂在别的招式号下——描述没点名、也没写它的效果，是哪一拍挂的说不准"
	// 整句进报告的 why 统计；行上写的是整句加括号里的状态（closeDeadConds）。
	whySameCondState = "招式的同名状态：带条件：要带着的状态本服没有开着的行挂它——条件永远不成立"
	// 给谁的三种引擎还没有的挂法（2026-12-18 用户补的口径：己方＝队伍 / 同阵营多人；敌方在阵法 / 琴里是影响范围内的
	// 敌对目标；「敌方单个」只给一个目标）。
	whySameAlly   = "招式的同名状态：给的是己方（队伍 / 同阵营多人）——引擎没有按队伍挂的通路"
	whySameRange  = "招式的同名状态：给的是范围内 / 阵法 / 琴影响的敌对目标，不是被这一击打到的——引擎没有按范围挂的通路"
	whySameSingle = "招式的同名状态：只给一个目标（第一个命中 / 进入的）——引擎按每个被打到的各挂一份"
)

// sameClauseMax 行上依据原文留的字数。
const sameClauseMax = 160

var (
	numTailRe = regexp.MustCompile(`^(.+)_([0-9]+)$`)
	// 点名：引号里的名字与状态名（去间隔号、括号注记）相同，或（≥3 字的状态名）是引号里那个的开头；
	// 或没加引号、后面跟着「状态 / 效果」的（「为其添加5秒的风煞状态」）。
	stateQuoteRe = regexp.MustCompile(`[“‘"『]([^”’"』]{1,24})[”’"』]`)
	stateCoreRe  = regexp.MustCompile(`[·\s]|（[^）]*）|\([^)]*\)`)
	sentenceRe   = regexp.MustCompile(`[。；;\n]`)
	// 招式描述里的时长（秒 / s / 分钟，可带小数：1.5秒）；冷却 / 调息 / 回气 / 蓄力这些是别的时长，不是状态的。
	otherDurRe = regexp.MustCompile(`(?:冷却|调息|回气|蓄力|引导|读条|运功|吟唱|施法|间隔)(?:时间)?\s*(?:为|是|[:：])?\s*[0-9]+(?:\.[0-9]+)?\s*(?:秒|s|S|分钟|分)`)
	durRe      = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*(秒|s|S|分钟|分)`)
	// 点名的那一小句里，名字前头的挂状态动词（主语是出招的人：「进入鸣刀状态」）；这一句里的主语词。
	stateVerbRe    = regexp.MustCompile(`(进入|获得|添加|叠加|染上|附上)[^，。；、：]{0,6}$`)
	stateSubjectRe = regexp.MustCompile(`自身|自己|目标|敌人|敌方|对方`)
	// 对象词（只看名字所在的那一小句）。给对方的：带「给其 / 为目标 / 使敌人」的、或「目标 / 敌人」后头
	// 紧跟着挂的动词、或隔着一个伤害短语（「对身前敌人造成伤害包并添加」）——中间隔了「时 / 后 / 则」的不算
	// （「命中敌人时可获得一层“云愁”」：敌人是被打的，获得的是自己）；给自己的：自身获得、给自身添加
	// （「根据自身星图状态层数添加」的自身是数量的依据，先去掉）。
	sideOtherRe = regexp.MustCompile(`(?:给|为|使|令|让)[^，。；、：]{0,10}(?:其|目标|敌人|敌方|对方)|(?:目标|敌人|敌方|对方)(?:将|会|立即|随即)?(?:获得|添加|进入|陷入)|(?:目标|敌人|敌方|对方)[^，。；、：时后则]{0,12}(?:获得|添加|陷入)`)
	sideSelfRe  = regexp.MustCompile(`(?:自身|自己)[^，。；、：]{0,6}(?:获得|添加|进入|叠加)|(?:给|为)(?:自身|自己)(?:添加|赋予|获得|施加|挂|加上)`)
	sideBasisRe = regexp.MustCompile(`(根据|按照|依照|按|以|用|凭借|借助|通过)(?:自身|自己)`)
	// 对象词（2026-12-18 用户的尺子：给自身 / 使自身 / 自身 / 给自己 / 以自己为目标 → 给自己；给目标 / 为目标 /
	// 目标 / 给其 / 给敌方 → 给目标）。只认小句里单边的：「以自己为目标」的目标是打谁、不是获得者（先换成自身）；
	// 时间句里的对方是被打的（「命中未招架目标时为自己添加」），「对方词 … 时 / 后」整段不算；「自己 …，则」的自己
	// 是条件的当事人（「自己前5秒内发生闪避，则造成击倒效果」），也不算；「根据 / 以 / 用 + 自身」的自身是数量的
	// 依据，先去掉。己方（队友 / 友方）是另一类（sideAlly）：队伍 / 同阵营多人，不算自身。
	kwSelfRe       = regexp.MustCompile(`自身|自己|本人`)
	kwOtherRe      = regexp.MustCompile(`(?:给|为|使|令|让|将|对|向|把)其|目标|敌人|敌方|对方`)
	kwAllyRe       = regexp.MustCompile(`己方|友方|队友|队伍|小队|同伴|同阵营|友军|队员`)
	kwAimRe        = regexp.MustCompile(`(?:以|将)(?:自身|自己|本人)(?:设定|设置)?为目标`)
	kwTimedRe      = regexp.MustCompile(`(?:目标|敌人|敌方|对方)[^，。；、：时后]{0,12}(?:时|后([^方面果边])?)`)
	kwCondSelfRe   = regexp.MustCompile(`(?:自身|自己)[^。；，]{0,14}，?则`)
	kwEnterOtherRe = regexp.MustCompile(`(?:目标|敌人|敌方|对方|其)[^，。；、：]{0,4}$`)
	// 给己方的：名字那一小句写了队友 / 友方；没点名的看状态自己的描述与招式描述（allyState）。
	// 给范围内的敌对目标的（不是被这一击打到的）：烟雾 / 毒雾 / 屏障 / 风区 / 陷阱 / 阵这些持续的一片地方里的敌人
	// （「使烟雾范围内的敌人不断流失气血」「每2秒给处于风区内的敌人添加1层」「敌人在屏障范围内会不断流失气血」），
	// 阵法（「在天盘剑阵中：…敌人获得天缺」）。「对前方6米范围内敌人造成伤害包」是被打到的，不算。
	// 只给一个目标的：「第一个命中的 / 进入的」。
	stateZoneRe = regexp.MustCompile(`(?:处于|在|进入|位于)[^，。；、：]{0,14}(?:屏障|烟雾|毒雾|毒瓶|阵|结界|领域|风区|毒区|陷阱|剑气|光环|火海|音波|琴音|箫声|琴声|音律|乐音)(?:范围)?(?:内|中)的?(?:所有|敌方|敌人|目标|单位)` +
		`|(?:敌人|敌方|目标|单位)(?:将|会|处于|在|进入|位于)[^，。；、：]{0,14}(?:屏障|烟雾|毒雾|毒瓶|阵|结界|领域|风区|毒区|陷阱|剑气|光环|火海|音波|琴音|箫声|琴声|音律|乐音)(?:范围)?(?:内|中)` +
		`|(?:屏障|烟雾|毒雾|毒瓶|阵|结界|领域|风区|毒区|陷阱|剑气|光环|火海|音波|琴音|箫声|琴声|音律|乐音)(?:范围)?(?:内|中)(?:的)?(?:所有|敌方|敌人|目标|单位)` +
		`|阵法|阵中|阵内|结阵|布阵|入阵|阵眼|阵势`)
	stateSingleRe = regexp.MustCompile(`(?:第一个|首个)[^，。；、：]{0,6}(?:目标|敌人|敌方)`)
	// 没点名的状态带着招架 / 几率开着时，找写条件的那些小句。
	condFarRe = regexp.MustCompile(`招架|格挡|击破|破防|暴击|会心|几率|概率|机会|可能`)
	// 几率与招架条件：引擎有的（Cond / Chance）。「N%几率 / 概率」，或「18%的眩晕」这种带效果词的。
	chanceWordRe = regexp.MustCompile(`几率|概率|可能|机会`)
	chanceNumRe  = regexp.MustCompile(`([0-9]{1,3})\s*[%％]\s*的?\s*(?:几率|概率|机会|可能)`)
	chanceNum2Re = regexp.MustCompile(`([0-9]{1,3})\s*[%％]\s*的(?:眩晕|定身|封招|昏迷|减速|致盲|流血|中毒|内伤|外伤|僵直|击倒|击飞|封穴|麻痹|冰冻|沉默|缴械)`)
	unparriedRe  = regexp.MustCompile(`未招架|未格挡|没有招架|不招架|未及招架|未及时招架|未能及时招架|未能招架|来不及招架|未被招架|未被格挡|非招架|未处于招架|没招架`)
	// 被招架住的那一击（「招架成功 / 招架住」）；「妄图招架 / 招架之敌」另记（parryTryRe）：实招的照旧落 parried，
	// 虚招的当破防（sameNameGate——虚招不会被招架住，想招架的人就是被破架的那一个，skillclass.go）。
	// 「击破 / 破防」是破防（Cond=broke，condTakes），摘不干净的见 sameConds「破防」。
	parriedRe  = regexp.MustCompile(`招架成功|格挡成功|招架住|被招架`)
	parryTryRe = regexp.MustCompile(`妄图招架|招架之敌`)
	parryAnyRe = regexp.MustCompile(`招架|格挡`)
	// 不算招架条件的：「无视招架」、招架忽视这类属性名。
	parryIgnoreRe = regexp.MustCompile(`无视[^，。；、]{0,4}(?:招架|格挡)|(?:外功|内功)?(?:招架|化解|格挡)(?:忽视|耐力|值|力)`)
	critRe        = regexp.MustCompile(`(?:暴击|会心)(?:时|后|，|则)`)
	// 「如果 / 假如 / 一旦 …，」都是条件；「若 …，」要是句首或标点后头的、后头不是诗的动词（「若见诸相」）
	// 才是；只关招架的（若目标未招架 → 落 Cond）不算别的条件。
	ifRe       = regexp.MustCompile(`(如果|假如|一旦|若)([^，。；：则]{1,20})(?:，|则|：)`)
	ifChargeRe = regexp.MustCompile(`^蓄力(?:成功|完成|满)?$`)
	// 描述开头的「蓄力招式，／冲锋招式，」是招式类型标签（string_skill_desc 里开头的标签就这几种），不是条件；
	// 不抹掉的话「蓄力」二字会让下面的时序闸关行。
	typeLabelRe = regexp.MustCompile(`^(?:蓄力|高速冲锋|冲锋|追击|合体|空中|单体攻击)招式[，,：:]`)
	ifMagRe     = regexp.MustCompile(`^[^。；]{0,24}?(?:更佳|更强|更高|更大|更快|更慢|越高|越大|越多|越强|越久|效果为|加成)`)
	// 连同它所在的那一小段（到上一个 。；／ 为止）一起抹：那一段整个说的是升级版（「招式变更为远程单体，招式可拉近未招架目标
	// （激活此效果需…）」）；括注后头的（「出招时为黄霸体效果且可自由移动」）是原招的，留着。
	activateNoteRe   = regexp.MustCompile(`[^。；／/\n]*[（(]激活此效果需(?:[^（）()]|[（(][^（）()]*[）)])*[）)]`) // 括注里套一层括号的（「巫莎琪（77,-124）咨询获取」）也算
	recastMechanicRe = regexp.MustCompile(`可(?:以)?再次(?:施展|使用)`)
	ifPoemRe         = regexp.MustCompile(`^(?:见|隐|现|显|乎|干|同|似|如|即)`)
	ifParryOnlyRe    = regexp.MustCompile(`^(?:目标|敌|敌人|敌方|对方)?(?:命中|击中)?(?:未招架|未格挡|未被招架|未被格挡|未及招架|没有招架|来不及招架|未及时招架|未来得及招架|招架)[^，。；]{0,6}$|^(?:成功)?(?:击破|破防|破招|破除|打破)[^，。；]{0,8}$|^(?:暴击|会心)$`)
	// 增益的事件：提了命中（或招架、暴击这类命中才有的）挂命中；只提使用 / 施展 / 出手 / 进入的挂出招。
	sameHitRe  = regexp.MustCompile(`命中|击中|打中|破防|击破|招架|格挡|暴击|会心`)
	sameCastRe = regexp.MustCompile(`使用|施展|施放|出招|出手|释放|发动|进入`)
)

// sameConds 引擎表达不了的条件：依据里命中一个就关着，原因写是哪一个（括号里是原文）。
var sameConds = []struct {
	word string
	re   *regexp.Regexp
}{
	{"当…时", regexp.MustCompile(`当[^，。；、]{1,16}(?:时|后)`)},
	{"背后", regexp.MustCompile(`背后|身后|背面`)},
	{"计次/叠层", regexp.MustCompile(`每[一二两三四五六七八九十\d]+次|第[一二三四五六七八九十\d]+次|[一二两三四五六七八九十\d]+次(?:后|以上|以下)|(?:命中|击中)[^，。；]{0,8}[0-9]+\s*次|连击|连招|叠(?:加)?(?:到|满|至)|满[一二两三四五六七八九十\d]+层`)},
	{"消耗/需要", regexp.MustCompile(`消耗[一二两三四五六七八九十\d]+层|消耗“|消耗自身|消耗一[层张]|消耗(?:该|此|这个)?状态|消耗全部|消耗所有|需要[^，。；]{0,12}(?:才|方|可|层|状态)|必须|习得|学会|激活`)},
	{"目标带着别的状态", regexp.MustCompile(`目标(?:处于|带有|身上有|存在|已)|已(?:处于|存在|有)|身上(?:带有|存在)|不存在|被[^，。；、]{1,6}的(?:目标|敌人)|(?:存在|处于|带有|身带)[^，。；、]{0,10}(?:“[^”]{1,12}”[^，。；、]{0,6}|状态|效果)[^，。；、]{0,4}的?(?:目标|敌人)|(?:自身|自己)(?:存在|处于|带有|身带|拥有)|”[^，。；、\p{Han}]{0,2}(?:状态|效果)?下`)},
	{"目标姿态", regexp.MustCompile(`(?:倒地|浮空|空中|眩晕|冰冻|昏迷|定身|起身|受控)[^，。；、]{0,6}(?:目标|敌人)|命中(?:空中|倒地|浮空)|对(?:空中|倒地|浮空)[^，。；、]{0,4}(?:目标|敌人)`)},
	{"对手动作才触发", regexp.MustCompile(`(?:被打|受击|受到攻击|被攻击|被打断|被击|被闪避)[^，。；、]{0,12}(?:时|后|则)|闪避后|格挡后|(?:目标|敌人|敌方)[^，。；、]{0,8}(?:出招|施展|使用|移动|攻击)[^，。；、]{0,10}(?:时|后|则)`)}, // 「被招架」归 parried（parriedRe）
	{"气血阈值", regexp.MustCompile(`低于|高于|不足|超过`)},
	{"限定对象/场合", regexp.MustCompile(`仅对|只对|无效|不生效|仅限|禁地|副本|战场|心魔|为(?:男|女)性`)}, // 性别：引擎没有这个条件
	{"时序", regexp.MustCompile(`第一击|最后一击|收招|结束后|持续期间|蓄力|引导|再次施展|再次使用|重复施展|依次`)},
	{"移除才触发", regexp.MustCompile(`移除成功|成功(?:移除|清除|驱散|解除)`)},
	// 破防：引擎判得了（broke＝虚招破招架，2026-12-20 裁决），摘干净了就不到这里；这里剩的是写法没认出来的——实招里
	// 「击破」后头不是招架的（虚招的已认，condTakes 的 feintOnly 两条）。命中控制层对同样的写法还是关着的。
	{"破防", regexp.MustCompile(`击破|破防|破招|破守|破除[^，。；]{0,4}招架|破敌招架|破其招架|打破[^，。；]{0,4}招架|挑碎[^，。；]{0,4}招架`)},
}

var (
	// 状态对持有者有害的写法：名字就是控制 / 减益，或自己的描述开头是控制、带掉血 / 流失 / 减速 /
	// 降属性。说的是反制攻击者、下一招附带、无法被控制、降的是自己受到的伤害的不是（那些是增益）。
	stateHarmNameRe = regexp.MustCompile(`减速|定身|封招|眩晕|昏迷|中毒|流血|撕裂|束缚|缴械|灼烧|烧伤|冰冻|麻痹|沉默|虚弱|破甲|碎甲|迟钝|迟缓|缠身|冰封|霜冻|致盲|失明`)
	// 「受到的伤害提高 / 增加」单列：带「受到的」的其余写法多是减伤的增益。
	stateHarmTakenRe = regexp.MustCompile(`受[^，。；]{0,6}伤害(?:增加|提高|提升)`)
	stateHarmRe      = regexp.MustCompile(`^[^，。；]{0,14}(?:定身|封招|缴械|眩晕|昏迷|沉默|冰冻|麻痹|睡眠|击倒|倒地|禁轻功|无法使用轻功|缠住|无法行动|无法移动|无法使用|无法出招|不可使用|不能使用|不能移动)` +
		`|掉血|流失|按键混乱|停止回复|减速|迟钝|迟缓` +
		`|(?:降低|减少|下降|削弱)[^，。；]{0,14}(?:防御|命中|攻击力|闪避|移动速度|招式伤害|气血|内力|回复|抗性)` +
		`|(?:命中率|闪避率|闪避|攻击力|防御力|外功防御|内功防御|移动速度|回复速率|恢复速率|招式伤害|攻击速度)[^，。；]{0,4}(?:降低|减少|下降)` +
		`|内力消耗(?:提高|增加|提升)|怒气消耗(?:提高|增加|提升)`)
	stateHarmNotRe = regexp.MustCompile(`攻击者|使目标|下一招|下次|下一击|附带|无法被|不能被|不会被|会被|将被|免疫|失效|抵御|抵挡|受到的|所受的|被攻击时|受到攻击时|反弹`)
	// 明确的害处（掉血 / 流失 / 停止回复），写着「提高 / 增加」也是负面（「气血和内力停止回复」）。
	stateStrongHarmRe = regexp.MustCompile(`掉血|流失|停止回复`)
	// 同时写着好处的（「降低200气血上限，使招式伤害提高20%」）是带代价的自身增益。
	stateBenefitRe = regexp.MustCompile(`提升|提高|增加|回复|免疫|减免`)
	// 「不再获得“X”状态」「清除“X”」：这一句不是在挂它。
	stateNegateRe = regexp.MustCompile(`不再|清除|移除|失去|无法获得|不能获得|不会获得`)
	// 状态自己的描述里写到效果的词：去掉名字后一个都没有的只算名字（nameOnly）。
	stateEffectRe = regexp.MustCompile(`[0-9０-９%％]|提升|提高|增加|降低|减少|下降|无法|不能|不可|使|受到|每|回复|恢复|持续|秒|点|层|免疫|减免|附加|` +
		`获得|添加|进入|状态|效果|攻击|伤害|防御|速度|命中|闪避|暴击|招式|轻功|内力|气血|怒气|锁定|缠住`)
	// 几率与招架条件只看整段描述：红字（激活后才有的那一段）也是条件闸的依据。
)

// playerFamily 玩家武学的技能族（门派 CS_ / 江湖 wx_ / 无忌 wuji_）：别族的（阵法、副本、NPC、测试…）
// 状态的 IsDamage 标得乱，给谁没核，不开。
func playerFamily(skill string) bool {
	return strings.HasPrefix(skill, "CS_") || strings.HasPrefix(skill, "wx_") || strings.HasPrefix(skill, "wuji_")
}

// sameNameIDs 招式的同名状态族里当「招式挂的状态」看的：buf_<招式>（有才列）与数字尾缀的后续状态
// buf_<招式>_01 / _1（按尾缀的数排）。_cd / _mark / _hide / _sky 这类专用状态不算。
func (g *gen) sameNameIDs(skill string) []string {
	root := "buf_" + skill
	ids := append([]string(nil), g.numericTails()[root]...)
	if g.known[root] {
		ids = append([]string{root}, ids...)
	}
	return ids
}

// numericTails 全部 buff 里带数字尾缀的，按去掉尾缀的 ID 归族（首次用时建一遍）。
func (g *gen) numericTails() map[string][]string {
	if g.numeric == nil {
		g.numeric = map[string][]string{}
		for _, id := range g.ids {
			if m := numTailRe.FindStringSubmatch(id); m != nil {
				g.numeric[m[1]] = append(g.numeric[m[1]], id)
			}
		}
		for _, ids := range g.numeric {
			sort.SliceStable(ids, func(i, j int) bool { return tailNum(ids[i]) < tailNum(ids[j]) })
		}
	}
	return g.numeric
}

// tailNum ID 最后一段的数字（_2 排在 _10 前）；不是数字是 0。
func tailNum(id string) int {
	n, _ := strconv.Atoi(id[strings.LastIndexByte(id, '_')+1:])
	return n
}

// sameNameRow 伤害技挂自己同名状态族一员的行（族员可见、有时长）。裁决（2026-12-18）：增益给
// 自身、负面给目标。只开玩家武学（playerFamily）。
//
//	负面  状态带 IsDamage（客户端状态栏分增益 / 负面用的就是它），或状态对持有者明显有害
//	      （harmfulState：IsDamage 没标的封招、定身这类不少；同时写着好处的——「降低200气血上限，使
//	      招式伤害提高20%」——是带代价的自身增益，不算）。
//	对象  招式描述里点名这一状态的句子（引号里的，或「风煞状态」这种名字后跟状态的）按名字所在的那一小句里的对象词
//	      （kwSide，2026-12-18 用户的尺子：给自身 / 使自身 / 自身 / 给自己 / 以自己为目标 → 自身；给目标 / 为目标 /
//	      目标 / 给其 / 给敌方 → 对方）；小句里两边都写、都没写的看挂的动词与这一句前头的主语（sideOf），都说不上的
//	      按状态的负面 / 增益。「命中敌人时可获得」的敌人、「根据自身星图状态层数添加」的自身，都不是获得者。
//	      没点名的：全文一个对方词都没有、只写了自身的，负面也在自己身上；全文的对象词（sideWords）与负面 / 增益
//	      相反的，状态自己写了效果的按负面 / 增益（对面的对象词是别的效果的：「并添加封招和键位错乱效果；自身获得
//	      “狂乱”」），只写了名字的（一弹指顷、破军）没法判，关着（两可）。
//	三类  给己方（队伍 / 同阵营多人，含自己——「自身及队友获得」也算）、给范围内 / 阵法 / 琴的敌对目标（烟雾 / 毒雾 /
//	      屏障 / 风区 / 陷阱 / 阵里的敌人：「使烟雾范围内的敌人不断流失气血」；「对…范围内的敌人造成伤害包」是被打到
//	      的，不算）、只给第一个目标（「第一个命中的敌方目标」）——引擎只有「自身」与「这一击的对方」两种挂法，关着写明
//	      （allyState、stateZoneRe、stateSingleRe；2026-12-18 用户补的口径）。技能这一种不用改：命中事件逐个目标各发一次。
//	条件  依据（点名时只到名字为止：后头是状态自己的说明；没点名的用全文）里有表达不了的条件、
//	      几率没给数值的关着；写「未招架」的落 Cond=unparried，「妄图招架之敌」落 parried，「暴击时」落
//	      crit，几率是数值的落 Chance。「击破 / 破防」落 broke（破防＝虚招破招架，用户 2026-12-20 裁决；2026-12-18 v1.7
//	      先按「招架值被打空」推定开，产物里带 broke 的 91 个载体全是虚招；虚招里的「妄图招架之敌」也是它），对方的姿态 / 带着的状态 / 仅对玩家同理（takeConds / takeNamedConds；点名的只认系在这一行
//	      要挂的状态上的——condTie）。自身状态，招架 / 暴击条件要描述里系在自身上的才取（condTiedToSelf：
//	      「命中未招架敌人自身可获得…」「若目标未招架，则为自身添加…」）；「招式可击飞未招架目标」说的
//	      是对目标的效果——没点名的关着，点了名的不带这个条件（「击倒未招架的敌人，并且给自身添加“因
//	      果定”」）。没点名的带着招架 / 几率开着的，条件要写在它这一边的小句里（condOnSide）；全写在对面
//	      那一份的（「有30%几率为自身添加“花意”」之于给目标的花袭）关着。
//	族员  根（buf_<招式>）是这一招自己的状态。数字尾缀的后续状态：与根同名又同性质、或与别的成员
//	      描述相同的是同一个状态的分档 / 分段（wx_ 一族的「化解内力毒瓶 _02…_04」「阳关三叠（减速）
//	      _01…_09」），关着；其余的要描述里点了名（名字与根不同：「凌虚（敌）」「逆转七星」）、或招式
//	      描述里写到了它的效果（twinEvidence：「锋霜影雪 _01」「星落九霄 _01」「漫天风雪（减速） _01」——
//	      显示名就是招式名、或描述只点了根的名）才同根开着——没点名的常是别的招、别的拍挂的（风月
//	      无边、形消、野球拳·壹），关着。
//	事件  负面挂命中；增益有一句只提使用 / 施展 / 出招 / 进入、没提命中的挂出招（cast），其余挂命中。
//	非伤害技  不带目标出招时落在自己身上、引擎在判定帧已经挂同名 buff 的那一类（selfland.go）不用开；其余的
//	      无条件自身增益出招即挂（函数末尾，另过 noHitWhy 的闸）。
func (g *gen) sameNameRow(skill string, level int, def skilldata.Definition, buffID string, buff skilldata.BuffDefinition, staged bool) configRow {
	row := configRow{add: buffID, source: "config-name", word: g.names[buffID], chance: 100, event: tables.EventHit,
		target: skilldesc.TargetSelf}
	root := buffID == "buf_"+skill
	if buff.IsDamage || g.harmfulState(buffID) {
		row.target = skilldesc.TargetVictim
	}
	noHit := def.IsDamage != 1 // 非伤害技没有命中事件：增益状态出招即挂自身（函数末尾），其余照旧关
	switch {
	case !playerFamily(skill):
		row.why = whySameFamily
		return row
	case staged:
		row.why = whySameStage
		return row
	}
	// 落在自己身上那一类（不带目标出招时判定帧落在出招人身上）。要选目标的不算——带着目标出招不落在自己身上。
	//   引擎已经挂了同名 buff 的：触发表再出「出招即挂」就是受理那一刻挂一次、判定帧又挂一次（带着完整产物出
	//   三环套月实测：受理簇多出槽串与 m169）——不用开；
	//   同名 buff 在跳过表里的（是标记 / 给敌人的 / 有条件的，skilldata）：引擎不挂，这一行也不能按函数末尾的
	//   「无条件自身增益」开——开了就是从触发表这边把它挂回去（2026-12-19 逐招核后的重出里出过：敬思、落疏雨）。
	if noHit && def.SelfLandTarget() && def.TargetShape.Kind == 0 {
		if skilldata.SelfLandBuffSkipped(buffID) {
			row.why = whySameSelfLandSkip
			return row
		}
		if buffID == g.selfLandBuffID(skill, level) {
			row.why = whySameSelfLand
			return row
		}
	}
	text := g.skillText(skill, level)
	if text == "" {
		row.why = whySameNoText
		return row
	}
	plain := skilldesc.Normalize(text)
	// 状态名是别的招式的名字、本招的名字和描述都没提它（buf_CS_jh_myjf02「魅影幢幢」之于敛影逃形）：那一招给的，本招不挂。
	// 描述写了它的效果的照旧（sharedNumber：状态说明里带单位的数招式描述里也有，giver.go）。只看根那一行：族里的后续
	// 状态本来就关着，换个原因只会把各等级拆开。
	if root {
		if owner, owners := g.otherOwners(skill, buffID, plain); len(owners) > 0 && !sharedNumber(g.stateDescAll(buffID), plain) {
			if owner == "" {
				owner = strings.Join(owners, " / ") // 同名的招式有好几套，认不出是哪一招的：都列上
			}
			row.clause, row.why = clipRunes(plain, sameClauseMax), fmt.Sprintf(whySameOtherSkill, g.names[buffID], owner)
			return row
		}
	}
	scan, side, named := stateScan(text, g.names[buffID])
	harmful := row.target == skilldesc.TargetVictim
	// 给己方 / 范围内的敌对目标 / 单个目标：引擎只有「自身」与「这一击的对方」两种挂法，这三种关着写明。
	relevant := plain // 范围 / 单个：点名的只看点名的那几句（别处的烟雾 / 陷阱是别的效果），没点名的看全文
	if named {
		relevant = scan
	}
	switch {
	case stateZoneRe.MatchString(relevant):
		row.clause, row.why = clipRunes(relevant, sameClauseMax), whySameRange
		return row
	case named && side == sideAlly, !named && g.allyState(plain, buffID, harmful) && !g.allyNamesOther(plain, buffID):
		return g.allyRow(skill, def, row, relevant, named) // v1.13：引擎有按队伍挂的通路了（giver.go）
	case harmful && stateSingleRe.MatchString(relevant):
		row.clause, row.why = clipRunes(relevant, sameClauseMax), whySameSingle
		return row
	}
	if named && side != "" {
		row.target = side
	}
	switch {
	case !root && !named && !g.twinEvidence(text, buffID):
		row.why = whySameTwin
		if g.names[buffID] != "" && g.names[buffID] == g.skillLabel(skill) && !g.inFamily(skill, buffID) {
			row.why = whySameDisplaced
		}
		return row
	case harmful && kwSide(plain) == skilldesc.TargetSelf:
		row.target = skilldesc.TargetSelf // 全文一个对方词都没有、只写了自身：负面也在自己身上
	case side != "" && side != row.target && g.nameOnly(buffID):
		row.why = fmt.Sprintf(whySameSide, sideName(side), sideName(row.target))
		return row
	}
	row.clause = clipRunes(scan, sameClauseMax)
	// 引擎判得了的条件（破防 / 姿态 / 仅对玩家 / 「存在“X”状态」）：点名的只认系在这一行要挂的状态上的（留着的照旧让下面的闸关）。
	tie := condTie{named: named, core: stateName(g.names[buffID]), feint: def.EffectType == skilldata.SkillEffectTypeFeint}
	scan, row.cost = g.takeCost(skill, scan, stateName(g.names[buffID]), named) // 「消耗 N 层“X”」→ Cost（giver.go）
	gated, taken := g.takeNamedConds(skill, scan, buffID, nil, tie)             // 「自身 / 目标存在“X”」：名字对得上状态号的记成条件
	row.cond, row.chance, row.why = sameNameGate(gated, tie, taken...)
	// 「（此效果仅对玩家有效）」写在名字后头的：名字后的字不进依据，按点名的那一句补上。
	if row.why == "" && named && row.target == skilldesc.TargetVictim && !condAny(row.cond, tables.CondPlayer) && tie.playerOnName(plain) {
		row.cond = strings.Join(append(condParts(row.cond), tables.CondPlayer), ",")
	}
	if row.target == skilldesc.TargetSelf && (parryCond(row.cond) || row.why == whySameParry || row.why == whySameParry0) &&
		!condTiedToSelf(scan) {
		if named { // 招架写的是同一句里别的效果（「击倒未招架的敌人，并且给自身添加“因果定”」）：这一份不带招架条件
			row.cond, row.why = dropParryCond(row.cond), ""
		} else {
			row.why = whySameCondSelf
		}
	}
	// 状态的名字就是控制 / 负面（定身、眩晕…），点名的几句却把它写给自己（迅风振叶的「自身存在“独霸”状态时定身
	// 效果为5秒」说的是效果多久）：给谁两可，关着。
	if row.why == "" && named && row.target == skilldesc.TargetSelf && stateHarmNameRe.MatchString(g.names[buffID]) {
		row.why = whySameHarmSelf
	}
	if row.why != "" {
		return row
	}
	// 没点名的自身那一份：破防 / 姿态 / 对方带着的状态说的是对目标的效果（「击破目标招架时：额外造成2倍伤害，同时恢复自身
	// 10点怒气」之于记着最近一招的棹青罗），自身这一份带不带没写 → 关着；条件后头写了自身添加的才算（condTiedToSelf）。
	if !named && row.target == skilldesc.TargetSelf && hitFactCond(row.cond) && !condTiedToSelf(scan) {
		row.why = whySameCondSelf
		return row
	}
	if !named && (row.cond != "" || row.chance != 100) && !condOnSide(scan, row.target) {
		row.why = fmt.Sprintf(whySameCondFar, sideName(otherSide(row.target)))
		return row
	}
	// v1.8：带着「禁地 / 再次施展」这种只关出招的人的条件，写「出招后」的也挂出招（招架 / 姿态那些看的是打中的
	// 那一击，带着它们的照旧挂命中）。
	if row.target == skilldesc.TargetSelf && castSentence(scan) && (row.cond == "" || onlyConds(row.cond, tables.CondClone, tables.CondRecast)) {
		row.event = tables.EventCast
	}
	if noHit {
		// 非伤害技没有命中事件：无条件挂给自身的增益出招即挂，另过 noHitWhy 的两道闸；负面状态（要给出招时
		// 选中的目标）和带条件的增益没逐行读，照旧关着。
		if aim := aimRuling[skill]; aim != "" { // v1.13：逐行读过的 5 招——状态给选中的那个人（aimed）还是给自己（giver.go）
			row.target = aim
		}
		switch {
		case row.why != "":
		case aimRuling[skill] == "" && (row.target != skilldesc.TargetSelf || row.cond != "" || row.chance != 100):
			row.why = whySameNoHit
		default:
			if row.why = g.noHitWhy(skill, def, buffID, named); row.why == "" {
				row.event = tables.EventCast
			}
		}
	}
	return row
}

// selfLandBuffID 引擎落在自己身上那一拍挂的同名 buff（同 selfland.go 的 selfLandBuff：候选里第一个在目录里的，
// 按这一层的行带时限才挂）；不挂的返回空。跳过表不在这里看——调用它的闸先把在跳过表里的那一行关了（不对号）。
func (g *gen) selfLandBuffID(skill string, level int) string {
	for _, id := range skilldata.SameNameBuffCandidates(skill) {
		if bd, ok := g.defOf(id, level); ok {
			if bd.LifeTimeMS > 0 {
				return id
			}
			return ""
		}
	}
	return ""
}

// textDurations 招式描述里写到的时长（毫秒）：秒 / s / 分钟，可带小数（1.5秒）；冷却 / 调息 / 蓄力这些是
// 别的时长，先去掉。
func textDurations(plain string) []int {
	var out []int
	for _, m := range durRe.FindAllStringSubmatch(otherDurRe.ReplaceAllString(plain, ""), -1) {
		sec, _ := strconv.ParseFloat(m[1], 64)
		unit := 1000.0
		if m[2] == "分钟" || m[2] == "分" {
			unit = 60000
		}
		if ms := int(sec*unit + 0.5); ms > 0 {
			out = append(out, ms)
		}
	}
	return out
}

// noHitWhy 非伤害技的同名状态当「出招即挂」的自身增益还要过的闸；开着返回空。
//
//	要选目标的（TargetShape 有形状）不开：状态是给选中的那个人还是给自己，没逐行读；
//	招式描述没点到它、状态自己的说明又是空的，两头都没凭据说挂的就是它：描述里写了时长、与状态表的时长对得上的
//	才算（差半秒内算对：7 秒的写成 6800）。凭据只看 1 级的描述与状态行——逐级的数会变（风行无极 2 级起写
//	11–20 秒、状态表各级都是 10 秒），不能升一级就丢了。时长对不上本身不关（描述里的数常是旧的，同名状态另按
//	状态自己的说明逐行核过，不对的在订正表里关）。
func (g *gen) noHitWhy(skill string, def skilldata.Definition, buffID string, named bool) string {
	if def.TargetShape.Kind != 0 && aimRuling[skill] == "" { // 要选目标的只开逐行读过的那几招（giver.go）
		return whySameNoHitAim
	}
	if aimRuling[skill] != "" { // 逐行读过的：裁决本身就是凭据，不再要描述点名 / 时长对得上
		return ""
	}
	if named || strings.Trim(g.stateDesc(buffID), "“”‘’\" ：:，,。.") != "" {
		return ""
	}
	root, ok := g.defOf(buffID, 1)
	if !ok {
		return whySameNoHitBare
	}
	for _, ms := range textDurations(skilldesc.Normalize(g.skillText(skill, 1))) {
		if root.LifeTimeMS > ms-500 && root.LifeTimeMS < ms+500 {
			return ""
		}
	}
	return whySameNoHitBare
}

// onlyConds 行上的条件是不是只有这几个里的（空的不算）。
func onlyConds(cond string, want ...string) bool {
	parts := condParts(cond)
	if len(parts) == 0 {
		return false
	}
	for _, part := range parts {
		if !slices.Contains(want, part) {
			return false
		}
	}
	return true
}

// castSentence 依据里有一句提了使用 / 施展 / 出招 / 出手 / 进入、这一句又没提命中的（负面挂命中，只给自身状态用）：
// 锋霜影雪的根「每次使用招式后，提升自身冲锋速度和距离」，同文另一句的「招式命中目标后」说的是 _01。
// 「招架忽视」这类属性名里的招架不是命中条件（天工合卷 9 层起「出招时自身获得“剑律”状态：…外功招架忽视…」）。
func castSentence(scan string) bool {
	for _, s := range sentenceRe.Split(scan, -1) {
		if sameCastRe.MatchString(s) && !sameHitRe.MatchString(parryIgnoreRe.ReplaceAllString(s, "")) {
			return true
		}
	}
	return false
}

// descKey 状态的描述去掉数字、空白与自己的名字：同一个状态的几档写的只是数不同（「每3秒减少12点内力」
// /「每3秒减少25点内力」），去了数就一样。
func (g *gen) descKey(id string) string {
	text := oneLine(skilldesc.Normalize(firstDesc(g.descs[id])))
	text = strings.ReplaceAll(text, stateName(g.names[id]), "")
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '%' || r == '.' || r == ' ' || r == '％' {
			return -1
		}
		return r
	}, text)
}

// twinEvidence 招式描述写到了这一后续状态的效果，才算点名：状态自己的描述去掉名字，与招式描述有两个以上
// 不是通用词（genericGrams）的相同二字组（「自动冲锋速度和距离降低」对「降低目标冲锋速度和距离」；「移动
// 速度大幅下降，速度随时间慢慢恢复」对「大幅下降其移动速度（速度随时间慢慢恢复）」）。后续状态的显示名常
// 就是招式名、或招式描述只点了根的名（锋霜影雪 _01、星落九霄 _01、漫天风雪（减速） _01），点不到它的名，
// 只能看效果对不对得上；通用词（自身、伤害、无法…）对得上的不算（风月无边、天各一方）。
func (g *gen) twinEvidence(text, buffID string) bool {
	desc := g.stateDesc(buffID)
	if utf8.RuneCountInString(desc) < 2 {
		return false
	}
	return sharedGrams(clipRunes(oneLine(skilldesc.Normalize(text)), 400), desc) >= 2
}

// sharedGrams 两段文字相同的、不是通用词（genericGrams）的二字组数。
func sharedGrams(a, b string) int {
	grams := bigrams(a)
	shared := 0
	for gram := range bigrams(b) {
		if !genericGrams[gram] && grams[gram] {
			shared++
		}
	}
	return shared
}

// genericGrams 通用词的二字组：招式描述里到处都是，对得上不算证据。
var genericGrams = gramSet("自身 自己 目标 敌人 敌方 对方 伤害 招式 造成 获得 添加 移动 速度 状态 效果 持续 降低 减少 提升 提高 命中 施展 使用 出招 无法 " +
	"击退 击飞 击倒 定身 封招 内力 气血 攻击 防御 恢复 时间 大幅 小幅 同时 周围 范围 进入 叠加 之后 以后 每秒 秒内 层数")

func gramSet(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

var (
	clauseSplitRe = regexp.MustCompile(`[，、：；;。:]`)
	// 自身上的一份：自身获得 / 为自身添加 / 使自身…提升。
	selfTiedRe = regexp.MustCompile(`(?:自身|自己)[^，。；、：]{0,6}(?:获得|添加|叠加|进入|提升|提高|增加|变为|成为)|(?:为|使|给|令|让)(?:自身|自己)`)
	condWordRe = regexp.MustCompile(`招架|格挡|击破|破防|破招|暴击|会心`)
	// 条件的小句是个话头（「命中未招架目标时：自身添加3层“缓劲”」——管到句尾）；并列的小句（同时、
	// 并且）是另一个效果。话头后头直接是「获得 / 添加」的，主语就是出招的人（「命中未招架敌方时，获得
	// 一层开锋」）。
	condHeadRe = regexp.MustCompile(`(?:时|后)$`)
	gainLeadRe = regexp.MustCompile(`^(?:则|便|就|会|可)*(?:获得|添加|进入|叠加|得到)`)
	parallelRe = regexp.MustCompile(`^(?:同时|并且|并|且|也|而且|亦)`)
)

// condTiedToSelf 依据里的招架 / 暴击条件是不是系在自身这一份上的：
//
//	同一小句   「命中未招架敌人自身可获得人遥海深状态」「破防成功为自己添加‘凝心慌’」
//	紧跟在后   「若目标未招架，则为自身添加一层星图状态」「每次命中未招架目标，自身叠加1层“金针”」
//	           ——后一小句是并列的（同时、并且）不算；
//	话头       「命中未招架目标时：自身添加3层“缓劲”」「命中未招架敌方时，获得一层开锋」——带条件词的
//	           小句以「时 / 后」收尾，后头那一小句写了自身、或直接是获得 / 添加。
//
// 「招式可击飞未招架目标」「击倒未招架的敌人，并且给自身添加“因果定”」的招架说的是对目标的效果，不算。
func condTiedToSelf(scan string) bool {
	parts := clauseSplitRe.Split(parryIgnoreRe.ReplaceAllString(scan, ""), -1)
	for i, part := range parts {
		if !condWordRe.MatchString(part) {
			continue
		}
		if selfTiedRe.MatchString(part) {
			return true
		}
		if i+1 >= len(parts) {
			continue
		}
		if next := parts[i+1]; !parallelRe.MatchString(next) && selfTiedRe.MatchString(next) {
			return true
		}
		if condHeadRe.MatchString(part) {
			if gainLeadRe.MatchString(parts[i+1]) {
				return true
			}
			for _, after := range parts[i+1:] {
				if selfTiedRe.MatchString(after) {
					return true
				}
			}
		}
	}
	return false
}

// condParts 行上的条件拆成一个个（空的去掉）。
func condParts(cond string) []string {
	var parts []string
	for _, part := range strings.Split(cond, ",") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

// condAny 行上的条件里有没有这几个里的一个。
func condAny(cond string, want ...string) bool {
	for _, part := range condParts(cond) {
		if slices.Contains(want, part) {
			return true
		}
	}
	return false
}

// parryCond 行上的条件里有没有招架 / 暴击这一种（condTiedToSelf 只认得这一种）。
func parryCond(cond string) bool {
	return condAny(cond, tables.CondUnparried, tables.CondParried, tables.CondCrit)
}

// hitFactCond 行上的条件里有没有说的是这一击 / 对方的那几种（破防、姿态、对方带着的状态、仅对玩家）。
func hitFactCond(cond string) bool {
	return condAny(cond, tables.CondGuardBreak, tables.CondTargetDown, tables.CondTargetAir, tables.CondPlayer) ||
		strings.Contains(cond, tables.CondTargetBuff)
}

// dropParryCond 行上的条件去掉招架 / 暴击那几种，别的（破防 / 姿态 / 状态）留着。
func dropParryCond(cond string) string {
	var keep []string
	for _, part := range condParts(cond) {
		if !parryCond(part) {
			keep = append(keep, part)
		}
	}
	return strings.Join(keep, ",")
}

// condOnSide 没点名的状态带着招架 / 几率开着，这个条件是不是写在它这一边的小句里：带条件词的小句有一个对象词
// 是它这一边的、或没写对象的就算；全写在对面那一份的不算（「有30%几率为自身添加“花意”」之于给目标的花袭、
// 「使未招架敌人3秒内无法招架」之于给自己的拆斧标记）。
func condOnSide(scan, side string) bool {
	scan = parryIgnoreRe.ReplaceAllString(scan, "")
	seen := false
	for _, part := range clauseSplitRe.Split(scan, -1) {
		if !condFarRe.MatchString(part) {
			continue
		}
		seen = true
		if s := kwSide(part); s == "" || s == side {
			return true
		}
	}
	return !seen
}

// bigrams 相邻两个字（只算汉字）。
func bigrams(s string) map[string]bool {
	runes := []rune(s)
	out := map[string]bool{}
	for i := 0; i+1 < len(runes); i++ {
		if unicode.Is(unicode.Han, runes[i]) && unicode.Is(unicode.Han, runes[i+1]) {
			out[string(runes[i:i+2])] = true
		}
	}
	return out
}

// harmfulState 状态是不是对持有者明显有害的负面（IsDamage 没标的那部分）。
func (g *gen) harmfulState(id string) bool {
	if stateHarmNameRe.MatchString(g.names[id]) {
		return true
	}
	text := oneLine(skilldesc.Normalize(firstDesc(g.descs[id])))
	if text == "" {
		return false
	}
	if stateHarmTakenRe.MatchString(text) {
		return true
	}
	if !stateHarmRe.MatchString(text) {
		return false
	}
	if stateBenefitRe.MatchString(text) && !stateStrongHarmRe.MatchString(text) {
		return false // 同时写着好处的（「降低200气血上限，使招式伤害提高20%」）是带代价的自身增益
	}
	return !stateHarmNotRe.MatchString(text)
}

// firstDesc 状态的描述取一条（各层措辞一样）：1 层，其次 0 层，其次最低的一层。
func firstDesc(per map[int]string) string {
	if text := per[1]; text != "" {
		return text
	}
	if text := per[0]; text != "" {
		return text
	}
	levels := make([]int, 0, len(per))
	for level := range per {
		levels = append(levels, level)
	}
	sort.Ints(levels)
	for _, level := range levels {
		if text := per[level]; text != "" {
			return text
		}
	}
	return ""
}

// stateName 显示名里用来对引号的核：去掉间隔号、空白与括号里的注记（血·饮 → 血饮；阳关三叠（减速）→
// 阳关三叠）。
func stateName(name string) string { return stateCoreRe.ReplaceAllString(name, "") }

// stateScan 招式描述里管这一状态的依据与它写明的对象。点名的句子：引号里写着它的名字；或没加引号、
// 名字后头跟着「状态 / 效果」（「为其添加5秒的风煞状态」）、或名字前头紧挨着挂的动词（「给其添加孽：」）。
// 依据只取到名字为止（后头是状态自己的说明，里头的几率 / 条件不是挂它的），对象只看名字所在的那一小句
// （sideOf）。写「不再获得 / 清除」它的句子不算点名。一句或多句（用「；」接起来）；各句的对象一致才取，
// 否则 ""。没点名的用全文、对象看全文（named 为假）。
func stateScan(text, name string) (scan, side string, named bool) {
	plain := skilldesc.Normalize(text)
	core := stateName(name)
	type mention struct{ text, side string }
	var hits []mention
	if core != "" {
		tail, lead := stateTailRe(core), stateLeadRe(core)
		for _, sentence := range sentenceRe.Split(plain, -1) {
			sentence = strings.Trim(sentence, "。；; \t")
			var found []mention
			add := func(at, nameEnd int) {
				from := strings.LastIndexAny(sentence[:at], "，,") + 1
				m := mention{sentence[:nameEnd], sideOf(sentence[:at], sentence[from:at], at-from)}
				if !stateNegateRe.MatchString(m.text[from:]) { // 「不再获得“X”状态」不是在挂它
					found = append(found, m)
				}
			}
			for _, m := range stateQuoteRe.FindAllStringSubmatchIndex(sentence, -1) {
				if quoted := stateName(sentence[m[2]:m[3]]); quoted == core || len([]rune(core)) >= 3 && strings.HasPrefix(quoted, core) {
					add(m[2], m[1])
					break
				}
			}
			if len(found) == 0 {
				for _, m := range tail.FindAllStringIndex(sentence, -1) {
					add(m[0], m[1])
				}
			}
			if len(found) == 0 {
				for _, m := range lead.FindAllStringIndex(sentence, -1) {
					at := m[0] + strings.Index(sentence[m[0]:m[1]], core)
					add(at, at+len(core))
				}
			}
			hits = append(hits, found...)
		}
	}
	if len(hits) == 0 {
		return plain, sideWords(plain), false
	}
	var texts []string
	for _, m := range hits {
		texts = append(texts, m.text)
		if m.side == "" {
			continue
		}
		if side == "" {
			side = m.side
		} else if side != m.side {
			side = "!"
		}
	}
	if side == "!" {
		side = ""
	}
	return strings.Join(texts, "；"), side, true
}

// sideOf 名字（prefix 是到名字为止的这一句，sub 是名字所在的那一小句，nameStart 是名字在 sub 里的
// 起点）写明给谁的：「进入 … 状态」是出招的人自己进入（「使目标进入」的除外）；小句里的对象词只写了一边的
// （kwSide）是那一边；带挂的动词的对象词写法（sideWords）；没带、名字前头是挂的动词的，主语是这一句里名字
// 前头最近的那个（「若目标未招架，则额外添加1层移山填海」给目标）。时间句里的主语词不算（「命中未招架
// 敌方时，获得一层开锋」：敌方是被打的）。都说不上的 ""（「添加"啄目争珠"」没写给谁——按状态的负面 / 增益）。
func sideOf(prefix, sub string, nameStart int) string {
	before := sub[:nameStart]
	if verb := stateVerbRe.FindStringSubmatch(before); verb != nil && verb[1] == "进入" && !kwEnterOtherRe.MatchString(before) {
		return skilldesc.TargetSelf
	}
	if side := kwSide(sub); side != "" {
		return side
	}
	if side := sideWords(sub); side != "" {
		return side
	}
	verb := stateVerbRe.FindStringSubmatch(before)
	if verb == nil {
		return ""
	}
	prefix = sideBasisRe.ReplaceAllString(prefix, "$1")
	subjects := stateSubjectRe.FindAllStringIndex(prefix, -1)
	if len(subjects) == 0 {
		return ""
	}
	last := subjects[len(subjects)-1]
	if !strings.ContainsAny(prefix[last[0]:last[1]], "目标敌对") {
		return skilldesc.TargetSelf
	}
	seg := prefix[last[1]:]
	if at := strings.IndexAny(seg, "，,"); at >= 0 {
		seg = seg[:at]
	}
	if strings.ContainsAny(seg, "时后") {
		return "" // 时间句里的对手是被打的（「命中未招架敌方时，获得一层开锋」），不是获得者
	}
	return skilldesc.TargetVictim
}

var stateReCache = map[string][2]*regexp.Regexp{}

// stateTailRe / stateLeadRe 没加引号的点名：「风煞状态」「噬阳状态」；「给其添加孽：」「并造成内伤」
// （名字前头紧挨着挂的动词，后头是标点或句尾）。
func stateTailRe(core string) *regexp.Regexp {
	if re := stateReCache[core]; re[0] != nil {
		return re[0]
	}
	tail := regexp.MustCompile(regexp.QuoteMeta(core) + `(?:状态|效果)`)
	lead := regexp.MustCompile(`(?:添加|获得|进入|叠加|赋予|施加|附加|陷入|染上)[^，。；、：]{0,4}` + regexp.QuoteMeta(core) + `(?:[:：，,。；;）)]|$)`)
	stateReCache[core] = [2]*regexp.Regexp{tail, lead}
	return tail
}

func stateLeadRe(core string) *regexp.Regexp {
	stateTailRe(core)
	return stateReCache[core][1]
}

// sideWords 依据里写明的对象：只写了给对方（给其 / 使其 / 为目标添加、敌人获得…）是 victim，只写了给
// 自己（自身获得、给自身添加）是 self；都写了或都没写是 ""。「根据 / 以 / 用 + 自身」里的自身是数量
// 的依据，先去掉（「根据自身星图状态层数添加对应层数的截江状态」）。
func sideWords(scan string) string {
	scan = sideBasisRe.ReplaceAllString(scan, "$1")
	other, self := sideOtherRe.MatchString(scan), sideSelfRe.MatchString(scan)
	switch {
	case other && !self:
		return skilldesc.TargetVictim
	case self && !other:
		return skilldesc.TargetSelf
	}
	return ""
}

// kwSide 一段文字里的对象词（kwSelfRe / kwOtherRe / kwAllyRe）：只写了自身的 self、只写了对方的 victim、写了队友 /
// 友方的 sideAlly（「自身及队友获得」也是己方）；都写了或都没写 ""。
const sideAlly = "ally"

func kwSide(clause string) string {
	clause = kwAimRe.ReplaceAllString(clause, "自身")
	clause = sideBasisRe.ReplaceAllString(clause, "$1")
	clause = kwCondSelfRe.ReplaceAllString(clause, "则")
	clause = kwTimedRe.ReplaceAllString(clause, "$1")
	self, other, ally := kwSelfRe.MatchString(clause), kwOtherRe.MatchString(clause), kwAllyRe.MatchString(clause)
	switch {
	case ally && !other:
		return sideAlly
	case self && !other:
		return skilldesc.TargetSelf
	case other && !self:
		return skilldesc.TargetVictim
	}
	return ""
}

// otherSide 对面的那一边（自身 ↔ 对方）。
func otherSide(side string) string {
	if side == skilldesc.TargetSelf {
		return skilldesc.TargetVictim
	}
	return skilldesc.TargetSelf
}

// nameOnly 状态自己只写了名字、没写效果（「一弹指顷」「拆斧标记」；文案表里没有它的描述也算）：招式描述里的对象词
// 与它的负面 / 增益相反时没法判。写到一个效果词（stateEffectRe）或控制的名字（stateHarmNameRe）的算写了效果。
func (g *gen) nameOnly(id string) bool {
	text := g.stateDesc(id)
	return !hasHan(text) || !stateEffectRe.MatchString(text) && !stateHarmNameRe.MatchString(text)
}

// stateDesc 状态自己的描述去掉它的名字（各层措辞一样，取一条）。
func (g *gen) stateDesc(id string) string {
	return strings.ReplaceAll(oneLine(skilldesc.Normalize(firstDesc(g.descs[id]))), stateName(g.names[id]), "")
}

// allyState 没点名的状态是不是给己方的（队伍 / 同阵营多人——2026-12-18 用户的口径，不算自身）：增益状态自己的
// 描述写了队友 / 友方的（天鼓雷音如来印-光环「使周围20米范围内小队队友每秒获得5点怒气」）；状态的效果就写在带
// 队友的那一小句里的（杯邀五老峰「为…所有队友5秒内持续回复怒气及内力」）；招式描述写了队友 / 友方、又没有一个
// 写给自身的小句的——增益只能是对队友那一份（「并提高己方伤害10%持续7秒」）。负面状态不算——它的「队友」是
// 持有者那边的（悬针「队友攻击亦将消耗次数并获得回复」）；烟雾的「友方」是别的效果（「可借助烟雾提升自身闪避」），
// 「恢复自身及友方淤血」也不是给队友挂（移速提升：另有「施展招式时，自身移动速度提升」）。
func (g *gen) allyState(plain, buffID string, harmful bool) bool {
	if harmful {
		return false
	}
	desc := g.stateDesc(buffID)
	if kwAllyRe.MatchString(desc) {
		return true
	}
	selfClause := false
	allyHit := false
	for _, clause := range clauseSplitRe.Split(plain, -1) {
		if side := kwSide(clause); side == skilldesc.TargetSelf {
			selfClause = true
		}
		if kwAllyRe.MatchString(clause) && sharedGrams(desc, clause) >= 2 {
			allyHit = true
		}
	}
	return allyHit || !selfClause && kwAllyRe.MatchString(plain)
}

// hasHan 有没有一个汉字（指到别处的键名「desc_buf_x_0」不算描述）。
func hasHan(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0
}

// ifBoundary 「若」前头是句首或标点（「静若处子」「心若止水」这种比方里的不是）。
func ifBoundary(before string) bool {
	if before == "" {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(before)
	return strings.ContainsRune("，。；：、（）()！？—\n\t ", r)
}

// sideName 对象的中文名（关行原因里用）。
// ifMagnitude 「若 / 如果 …」后头那一句说的是效果强多少 / 多久（不是挂不挂）：那种条件句不管这一行。
func ifMagnitude(rest string) bool { return ifMagRe.MatchString(rest) }

func sideName(side string) string {
	if side == skilldesc.TargetSelf {
		return "自身"
	}
	return "对方"
}

// sameNameGate 依据里的几率与条件 → 行上的 Cond / Chance；表达不了的返回关行原因。extra 是调用方先认出来的
// 条件（takeNamedConds），行开着时并进 Cond。tie 判依据里的条件管不管得到这一行（零值不判）。
func sameNameGate(scan string, tie condTie, extra ...string) (cond string, chance int, why string) {
	chance = 100
	// 几率词说的是挂上去的那个状态自己的效果的（括注里的；「被反噬 / 跌倒」的）不算这一行的触发几率（chance.go）。
	rest := chanceEffectRe.ReplaceAllString(parenChanceRe.ReplaceAllString(scan, ""), "")
	// 「(有20%失败几率)」是这一招自己的失败几率：触发几率＝100−N（failComplement）。得先于括注那一条认——不然被当成状态自己的
	// 效果抹掉、这一行空开着；另外还写着触发几率的一处写不下两个数，关着。
	if n, w, has := failComplement(scan); has {
		if w == "" && (chanceProc(rest) || chanceNum2Re.MatchString(rest)) {
			w = whySameChance2
		}
		if w != "" {
			return "", 0, w
		}
		chance = n
	} else if chanceProc(rest) || chanceNum2Re.MatchString(rest) {
		var nums []string
		for _, m := range chanceNumRe.FindAllStringSubmatch(scan, -1) {
			nums = append(nums, m[1])
		}
		for _, m := range chanceNum2Re.FindAllStringSubmatch(scan, -1) {
			nums = append(nums, m[1])
		}
		switch {
		case len(nums) == 0 && !chanceProc(scan): // 几率说的是属性（被暴击几率提高）：不是触发的几率
		case len(nums) == 0: // 只写了几率词：按档取配置表的百分比（有概率 / 大概率 / 极大概率，chance.go）
			grade := skilldesc.ChanceGradeOf(scan)
			if grade == 100 {
				grade = skilldesc.ChanceWordLow
			}
			if n, ok := chanceOfGrade(grade); ok {
				chance = n
			} else { // 「极低概率」这种没定数值的档：关着等人配
				return "", 0, whySameChance + "（" + chanceGradeName(grade) + "——" + whyChanceNoGrade + "）"
			}
		case len(nums) > 1 && nums[0] != nums[1]:
			return "", 0, whySameChance2
		default:
			chance, _ = strconv.Atoi(nums[0])
		}
	}
	// 「（激活此效果需与巫莎琪…获取“筋经蜕武”效果方可生效）」说的是招式升级版：连同它那一段一起抹掉（不是这一行的条件）。
	scan = activateNoteRe.ReplaceAllString(scan, "")
	scan = typeLabelRe.ReplaceAllString(scan, "") // 开头的招式类型标签不是条件
	// 「妄图招架 / 招架之敌」：实招的照旧是被招架住的那一击（下面的 parried）；虚招不会被招架住——想招架的人
	// 就是被破架的那一个，当「破防成功」认（takeConds 摘成 broke）。
	trying := parryTryRe.MatchString(scan)
	if tie.feint {
		scan = parryTryRe.ReplaceAllString(scan, "破防成功")
		trying = false
	}
	scan, conds := takeConds(scan, tie)
	// 「命中目标后2秒内可再次施展，最多再施展两次」是招式的连招机制，不是这一行的条件（点名成条件的「再次施展时：…」
	// 上一步已摘成 recast）。
	scan = recastMechanicRe.ReplaceAllString(scan, "")
	scan = parryIgnoreRe.ReplaceAllString(scan, "")
	scan = dropDebuffTiming(scan) // v1.8：状态自己「受击时受到 / 承受 …」的发作时机不是挂的条件（extconds.go）
	var drop [][2]int             // 跳过的「若 X，则…更佳」整句（后面一并抹掉：那一句里的「自身存在」不再让下面的闸关行）
	for _, m := range ifRe.FindAllStringSubmatchIndex(scan, -1) {
		word, cond := scan[m[2]:m[3]], scan[m[4]:m[5]]
		// 「若」前头不是标点 / 句首的、「若见诸相」这种后头跟着诗的动词的，是比方不是条件；
		// 「若目标未招架」只关招架，下面按招架词落 Cond。
		if word == "若" && (!ifBoundary(scan[:m[0]]) || ifPoemRe.MatchString(cond)) || ifParryOnlyRe.MatchString(cond) ||
			ifKnown(cond) { // v1.8：条件都摘走了、只剩主语与虚词的（「若目标存在“挑拨”，则…」）
			continue
		}
		if ifChargeRe.MatchString(cond) { // 「若蓄力成功：」是蓄力招式自己的机制（蓄力在客户端做，服务端没有蓄力这一拍，
			// 到服务端的出招都按蓄力成功算），连同「若」整句抹掉
			drop = append(drop, [2]int{m[0], m[5]})
			continue
		}
		if ifMagnitude(scan[m[5]:]) { // 「若自身存在“纳履”，则招式对敌减速效果更佳」：条件管的是强多少，不是挂不挂
			drop = append(drop, [2]int{m[0], m[5]})
			continue
		}
		return "", 0, whySameCond + "若/如果（" + word + cond + "）"
	}
	for i := len(drop) - 1; i >= 0; i-- {
		scan = scan[:drop[i][0]] + scan[drop[i][1]:]
	}
	for _, c := range sameConds {
		if hit := c.re.FindString(scan); hit != "" {
			return "", 0, whySameCond + c.word + "（" + hit + "）"
		}
	}
	unparried, parried := unparriedRe.MatchString(scan), parriedRe.MatchString(scan) || trying
	switch {
	case unparried && parried:
		return "", 0, whySameParry
	case unparried:
		cond = tables.CondUnparried
	case parried && tie.feint:
		return "", 0, whySameFeintParried // 虚招不会被招架住：这一行的条件落空，要人读一句
	case parried:
		cond = tables.CondParried
	case parryAnyRe.MatchString(scan):
		return "", 0, whySameParry0
	case critRe.MatchString(scan):
		cond = tables.CondCrit
	}
	all := append(append([]string{}, conds...), extra...)
	if cond != "" {
		all = append(all, cond)
	}
	return strings.Join(all, ","), chance, ""
}

// condTake 一类引擎判得了的条件：依据里命中的一段摘掉、记成 Cond（摘了以后同句还留着别的条件的，照旧让
// 下面的闸关）。repl 是摘掉后留什么——保留捕获组里「命中 / 未招架 / 目标」这类别的依据；unless 命中就不摘
// （同一句写着出招的人自己的姿态，那一半引擎判不了）。
type condTake struct {
	cond   string
	re     *regexp.Regexp
	repl   string
	unless *regexp.Regexp
	// v1.8：mk 按摘到的那一段现拼条件（血量阈值带数）；namedOnly 的只摘点了名的行（condTakesExt）；
	// nameNear 的没点名的行要同一句里写到这一行的状态名才摘。
	mk        func(sub []string) string
	namedOnly bool
	nameNear  bool
	feintOnly bool // 只在这一招是虚招时摘（condTie.feint；第二圈摘的时候看）
}

// casterPostureRe 出招的人自己的姿态（「招式在地面施展时可击飞空中目标」的「在地面施展」）：判不了，带着它的行不摘。
var casterPostureRe = regexp.MustCompile(`凌空|在空中|空中(?:施展|释放|使用)|在地面|(?:在)?地面(?:施展|释放|使用)`)

var condTakes = []condTake{
	// 破防（引擎 broke；用户 2026-12-20 裁决：虚招命中举架的人＝破架，技能描述里的「破防成功」都指它）。
	{cond: tables.CondGuardBreak, re: regexp.MustCompile(`(?:击破|打破|挑碎|破除|破掉)[^，。；、：]{0,8}?招架(?:成功)?|破(?:敌|其)招架|破防(?:成功)?|破招|破守`), repl: "", unless: nil},
	// 虚招的光写「击破」：用虚招命中举架的人就是破防，「击破」后头不是招架的也是它——
	// 「击破心存侥幸想防住…的对手」「对方妄图招架只会被击破」。实招这么写的不认（实招的击破说的是什么要人读
	// 一句）。产物里带 broke 的 91 个载体全是虚招。
	{cond: tables.CondGuardBreak, re: regexp.MustCompile(`击破[^，。；、：]{0,16}?(?:对手|敌人|敌方|目标)`), repl: "", unless: nil, feintOnly: true},
	{cond: tables.CondGuardBreak, re: regexp.MustCompile(`[^，。；、：]{0,8}?被击破`), repl: "", unless: nil, feintOnly: true},
	// 对方在空中 / 倒地：只认「命中 / 对 + 空中（倒地）目标」这种写成条件的（「可击落空中目标」「压制倒地敌人」是效果，不摘）。
	{cond: tables.CondTargetAir, re: regexp.MustCompile(`(命中|对)(空中|浮空)(未招架)?(的)?(目标|敌人)`), repl: "$1$3$5", unless: casterPostureRe},
	{cond: tables.CondTargetAir, re: regexp.MustCompile(`(空中|浮空)(未招架)(的)?(目标|敌人)`), repl: "$2$4", unless: casterPostureRe},
	{cond: tables.CondTargetDown, re: regexp.MustCompile(`(命中|击中)(已)?倒地(状态)?(的)?(目标|敌人)`), repl: "$1$5", unless: nil},
	{cond: tables.CondTargetDown, re: regexp.MustCompile(`对(已)?倒地(状态)?(的)?(目标|敌人)`), repl: "对$4", unless: nil},
	{cond: tables.CondTargetDown, re: regexp.MustCompile(`被击倒的(目标|敌人)`), repl: "$1", unless: nil},
	// 仅对玩家有效（管不管得到这一行见 condTie.playerOK）。
	{cond: tables.CondPlayer, re: regexp.MustCompile(`[(（][^，。；、（）()]{0,10}仅对玩家有效[)）]|仅对玩家有效`), repl: "", unless: nil},
}

// takeConds 把依据里引擎判得了的条件摘成 Cond；摘成的前提是它管得到这一行要挂的状态（condTie），管不到的原样留着
// （下面的闸照旧关）。同一类条件有一处管得到就整类都摘（行上已经带着它了，别的效果的同一种条件留着也没用：
// 「可击落空中未招架目标，命中空中目标时为自身添加“雨柔”」的雨柔带着 tair，前半句的空中不留）。
func takeConds(scan string, tie condTie) (string, []string) {
	var conds []string
	taken := map[int]bool{}
	all := append(append([]condTake(nil), condTakes...), condTakesExt...)
	for i, c := range all {
		if c.unless != nil && c.unless.MatchString(scan) {
			continue
		}
		if c.namedOnly && !tie.named {
			continue
		}
		tied, made := false, ""
		for _, m := range c.re.FindAllStringIndex(scan, -1) {
			if c.nameNear && !tie.named && (tie.core == "" || !strings.Contains(clauseAround(scan, m[0], m[1], 2), tie.core)) {
				continue
			}
			if c.cond == tables.CondPlayer && !tie.playerOK(scan, m[0]+strings.Index(scan[m[0]:m[1]], playerWord)) {
				continue // 括号整个是一段：看的是括号里「仅对玩家有效」前头的字
			}
			if tie.ok(scan, m[0], m[1]) {
				tied = true
				if c.mk != nil {
					made = c.mk(c.re.FindStringSubmatch(scan[m[0]:m[1]]))
				}
				break
			}
		}
		if tied {
			cond := c.cond
			if c.mk != nil {
				cond = made
			}
			if !slices.Contains(conds, cond) {
				conds = append(conds, cond)
			}
			taken[i] = true
		}
	}
	for i, c := range all { // 认下来的条件，同一类的几处写法一起摘（v1.7 的口径：同一种条件有一处管得到就整类都摘）。
		// 只认虚招的那几条看 tie.feint：实招的光写「击破」不因为行上有了 broke 就被一并摘掉——留着让下面的闸关。
		if (slices.Contains(conds, c.cond) || c.mk != nil && taken[i]) && (c.unless == nil || !c.unless.MatchString(scan)) &&
			(!c.feintOnly || tie.feint) {
			scan = c.re.ReplaceAllString(scan, c.repl)
		}
	}
	return scan, conds
}

var playerWord = "仅对玩家有效"

// playerOK s[a:] 以「仅对玩家有效」起头，它管的是不是这一行：同一个括号 / 小句里没点别的效果名的才算（「（此效果仅对
// 玩家有效）」「(仅对玩家有效)」），点了名的得是这一行自己的状态（「（“观火”状态仅对玩家有效）」之于观火）；
// 「（鼻青脸肿效果仅对玩家有效）」管的是鼻青脸肿。
func (t condTie) playerOK(s string, a int) bool {
	from := strings.LastIndexFunc(s[:a], clauseEdge) + 1 // 边那个字的后头（找不到是 0）
	for from < a && !utf8.RuneStart(s[from]) {
		from++
	}
	head := s[from:a]
	return playerGenericHead.MatchString(head) || t.core != "" && strings.Contains(head, t.core)
}

// clauseEdge 小句 / 括号的边（标点多是三字节的，边的后头要走到下一个字的开头）。
func clauseEdge(r rune) bool {
	return strings.ContainsRune("，。；：、（）()\n", r)
}

// playerGenericHead 「仅对玩家有效」前头没点别的效果名的写法。
var playerGenericHead = regexp.MustCompile(`^(?:此|该|本|上述)?(?:效果|状态|招式|技能)?$`)

// playerOnName 点名的那一句里写着管得到它的「仅对玩家有效」（写在名字后头的也算：「添加“轻重”状态：…（此效果仅对
// 玩家有效）」——名字后的字不进依据）。
func (t condTie) playerOnName(plain string) bool {
	if t.core == "" {
		return false
	}
	for _, s := range sentenceRe.Split(plain, -1) {
		if !strings.Contains(s, t.core) {
			continue
		}
		for i := 0; ; {
			j := strings.Index(s[i:], playerWord)
			if j < 0 {
				break
			}
			if t.playerOK(s, i+j) {
				return true
			}
			i += j + len(playerWord)
		}
	}
	return false
}

// condTie 点名的依据里的一段条件管不管得到这一行要挂的状态：依据每一句到状态的名字为止，条件管的是同一句（「；」分开的）
// 里的；从条件到名字之间隔着别的条件话头（「…时 / 后」收尾的小句、「如果 / 当…」起头的小句）的不管。
// 「命中倒地敌人时额外造成伤害，招式命中2名及以上敌人时…为自身添加“定军千军”」的倒地管的是额外伤害，不管定军千军。
// 没点名的（named 假）不判：状态的名字不在描述里，没有落点，同名的就是这一招自己的那一份。
type condTie struct {
	named bool
	core  string // 这一行的状态名（去掉间隔号 / 括号注记）
	feint bool   // 这一招是虚招：描述里光写「击破」的也认破防（feintBreakRe；实招这么写的照旧关着要人读一句）
}

var (
	// 夹在中间不算别的条件的话头：「命中后 / 被击中时」说的还是这一击。
	timingRe = regexp.MustCompile(`^(?:命中|击中|打中|攻击)(?:目标|敌人|敌方|对方|其)?(?:时|后)$|^被(?:击中|打中|攻击)(?:时|后)$`)
	// 起头就是别的条件的小句。
	headStartRe = regexp.MustCompile(`^(?:如果|假如|一旦|若|当|否则|不然)`)
	// 小句中间夹着的别的话头（「招式命中2名及以上敌人时额外减少调息时间1秒同时为自身添加“定太平”」）：「时」前头
	// 不是「同时 / 此时 / 暂时…」、后头不是「时间」。
	headMidRe = regexp.MustCompile(`(?:^|[^同之即暂适及按届彼那此顿临实定])时[^间]`)
)

// ok 依据 s 的 [a, b) 这一段条件管得到这一行要挂的状态。
func (t condTie) ok(s string, a, b int) bool {
	if !t.named {
		return true
	}
	end := len(s)
	if i := strings.Index(s[b:], "；"); i >= 0 {
		end = b + i
	}
	parts := clauseSplitRe.Split(s[b:end], -1) // parts[0] 是条件所在小句剩下的字
	for _, part := range parts[1:] {
		if !timingRe.MatchString(part) && (condHeadRe.MatchString(part) || headStartRe.MatchString(part) || headMidRe.MatchString(part)) {
			return false
		}
	}
	return true
}

var (
	// 「自身存在“X”状态」「“X”状态下」——主语是出招的人；「目标 / 敌人身上存在“X”」——对方。
	selfStateRe  = regexp.MustCompile(`(?:自身|自己)(?:身上|同时|已|已经|仍|亦)?(?:存在|处于|带有|身带|拥有|有)[^，。；、：“”‘’"『』]{0,3}[“‘"『]([^”’"』]{1,16})[”’"』](?:状态|效果)?`)
	otherStateRe = regexp.MustCompile(`(?:目标|敌人|敌方|对方)(?:身上|身上同时|同时|已|已经|仍|亦)?(?:存在|处于|带有|身带|存有|有)[^，。；、：“”‘’"『』]{0,3}[“‘"『]([^”’"』]{1,16})[”’"』](?:状态|效果)?`)
	stateDownRe  = regexp.MustCompile(`[“‘"『]([^”’"』]{1,16})[”’"』](?:状态|效果)下`)
)

// takeNamedConds 依据里「自身 / 对方存在“X”」的小段：名字对得上唯一状态号、不是这一行自己要挂的状态、小段里没有
// 「更佳 / 额外」这类量词（那一句说的是效果强多少，不是挂不挂）、又管得到这一行要挂的状态（tie）的摘掉、记成
// buff: / tbuff:；其余原样留着（下面的闸照旧关）。
func (g *gen) takeNamedConds(skill, scan, self string, conds []string, tie condTie) (string, []string) {
	mixed := false
	scan, conds, mixed = g.takeStateConds(skill, scan, self, conds, tie) // v1.8：（不）存在 / N 层及以上（extconds.go）
	if mixed {
		return scan, conds // 两句里各说了一个的：说不准哪一句管这一行，下面几步也不摘
	}
	for _, step := range []struct {
		re     *regexp.Regexp
		prefix string
	}{{selfStateRe, tables.CondBuff}, {otherStateRe, tables.CondTargetBuff}, {stateDownRe, tables.CondBuff}} {
		last := 0
		var b strings.Builder
		for _, m := range step.re.FindAllStringSubmatchIndex(scan, -1) {
			id, ok := g.stateByName(skill, scan[m[2]:m[3]])
			if !ok {
				g.noteUnresolved(scan[m[2]:m[3]])
			}
			if !ok || id == self || stateMagRe.MatchString(clauseAround(scan, m[0], m[1], 1)) || !tie.ok(scan, m[0], m[1]) {
				continue
			}
			b.WriteString(scan[last:m[0]])
			conds = append(conds, step.prefix+id)
			last = m[1]
		}
		if last > 0 {
			b.WriteString(scan[last:])
			scan = b.String()
		}
	}
	return scan, conds
}

// clauseAround 包住 [a, b) 的那一小句，连同后面 follow 小句（条件写在一句、效果强多少写在下一句：「若自身存在
// “纳履”，则招式对敌减速效果更佳」；到两头最近的标点）。
func clauseAround(s string, a, b, follow int) string {
	start := strings.LastIndexAny(s[:a], "，。；：、") + 1
	end := b
	for i := 0; i <= follow; i++ {
		j := strings.IndexAny(s[end:], "，。；：、")
		if j < 0 {
			return s[start:]
		}
		end += j + 1
	}
	return s[start:end]
}

// stateMagRe 说的是效果强多少 / 多久的词（「减速效果更佳」「定身效果为5秒」「受到的伤害越高」）：那一句不是挂不挂的条件。
var stateMagRe = regexp.MustCompile(`更(?:佳|强|高|大|快|慢)|额外|越高|越大|提高|增加|加成|倍|效果为`)

// stateByName 引号里的状态名 → 状态号：同一套路（号的前三段）里同名的只有一个就用它，否则全表同名的只有一个
// 才用；对不上、或对上不止一个的返回 false。
func (g *gen) stateByName(skill, name string) (string, bool) {
	if g.byCore == nil {
		g.byCore = map[string][]string{}
		for id, n := range g.names {
			if key := stateCore(n); key != "" {
				g.byCore[key] = append(g.byCore[key], id)
			}
		}
	}
	all := g.byCore[stateCore(name)]
	var inFamily []string
	for _, id := range all {
		if familyKey(strings.TrimPrefix(id, "buf_")) == familyKey(skill) {
			inFamily = append(inFamily, id)
		}
	}
	if len(inFamily) == 1 {
		return inFamily[0], true
	}
	if len(all) == 1 {
		return all[0], true
	}
	return "", false
}

// familyKey 技能 / 状态号的套路键：前三段（CS_jh_fmp02 → cs_jh_fmp；wuji_CS_jh_fmzf08 → wuji_cs_jh_fmzf）。
var familyKeyRe = regexp.MustCompile(`^(?:wuji_)?[a-z]+_[a-z]+_[a-z]+`)

func familyKey(id string) string {
	if key := familyKeyRe.FindString(strings.ToLower(id)); key != "" {
		return key
	}
	return strings.ToLower(id)
}

func stateCore(name string) string { return stateCoreRe.ReplaceAllString(name, "") }

// clipRunes 只留前 n 个字（后头还有的加省略号），压成一行。
func clipRunes(s string, n int) string {
	runes := []rune(oneLine(s))
	if len(runes) <= n {
		return string(runes)
	}
	return string(runes[:n]) + "…"
}

// parseSkillText 招式描述：键 desc_<招式>_<层>（键不分大小写：表里 CS_ / cs_ 混写），值是另一个键名
// 的跟过去（最多三跳），值等于键的是占位。→ 招式（小写）→ 各层描述。
func parseSkillText(raw []byte) map[string]map[int]string {
	values := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(toUTF8(raw)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		key, text, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		values[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(text)
	}
	out := map[string]map[int]string{}
	for key, text := range values {
		rest, ok := strings.CutPrefix(key, "desc_")
		if !ok {
			continue
		}
		text = derefKey(values, key, text)
		if text == "" || text == key || strings.HasPrefix(text, "desc_") {
			continue
		}
		i := strings.LastIndexByte(rest, '_')
		if i < 0 {
			continue
		}
		level, err := strconv.Atoi(rest[i+1:])
		if err != nil || level < 1 {
			continue
		}
		skill := rest[:i]
		if out[skill] == nil {
			out[skill] = map[int]string{}
		}
		out[skill][level] = text
	}
	return out
}

// parseSkillNames 招式的名字：同一张文案表里 CS_xxx=名 的行（键小写；只认玩家武学的族，CS_ / wx_ / wuji_）。
// desc_ 开头的是描述、值还是键名的（指到别处的）不是名字。
func parseSkillNames(raw []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(toUTF8(raw)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		key, text, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		key, text = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(text)
		if text == "" || strings.HasPrefix(text, "desc_") ||
			!strings.HasPrefix(key, "cs_") && !strings.HasPrefix(key, "wx_") && !strings.HasPrefix(key, "wuji_") {
			continue
		}
		out[key] = text
	}
	return out
}

// derefKey 值是另一个键名的（指到那条描述）跟过去，最多三跳；跟不到的留原值。
func derefKey(values map[string]string, key, text string) string {
	for hop := 0; hop < 3 && strings.HasPrefix(text, "desc_") && text != key; hop++ {
		next, ok := values[strings.ToLower(text)]
		if !ok || next == text {
			break
		}
		key, text = strings.ToLower(text), next
	}
	return text
}

// skillText 招式某一层的描述（富文本原文）。先本层，再 1 层，再最低的一层；变体（_sky / _hide /
// _npc）自己没有的用本招的。没有 = ""。
func (g *gen) skillText(skill string, level int) string {
	for _, id := range skillTextIDs(skill) {
		per := g.skillDescs[id]
		levels := []int{level, 1}
		for l := range per {
			levels = append(levels, l)
		}
		sort.Ints(levels[2:])
		for _, l := range levels {
			if text := per[l]; text != "" {
				return text
			}
		}
	}
	return ""
}

// skillTextIDs 招式在文案表里的键（小写）：自己，再去掉变体尾缀的本招。
func skillTextIDs(skill string) []string {
	id := strings.ToLower(skill)
	out := []string{id}
	for _, suffix := range []string{"_sky", "_hide", "_npc"} {
		if base, ok := strings.CutSuffix(id, suffix); ok {
			out = append(out, base)
		}
	}
	return out
}

// collapse 各等级的行都一样 → 一行 Level=0；不一样的逐级落行，每个等级先落一行 Event="*"
// 的标记（装载器见标记就只认本等级的行，低等级的行不再往上回落）。
func collapse(id string, perLevel map[int][]tables.Trigger, top int) []tables.Trigger {
	levels := make([]int, 0, len(perLevel))
	for level := range perLevel {
		levels = append(levels, level)
	}
	sort.Ints(levels)
	if sameRows(perLevel, levels) {
		var out []tables.Trigger
		for _, row := range perLevel[levels[0]] {
			row.Level = 0
			out = append(out, row)
		}
		return out
	}
	var out []tables.Trigger
	for level := 1; level <= top; level++ {
		out = append(out, tables.Trigger{ID: id, Level: level, Event: "*", Enabled: false, Source: "desc"})
		for _, row := range perLevel[level] {
			row.Level = level
			out = append(out, row)
		}
	}
	return out
}

// sameRows 各等级的行（不看等级）是否都一样。招式行（config / config-name）连依据原文 Word / Clause
// 也不看：各层描述里的数变了（「提升9点」/「提升14点」）、行上其余都一样，合成一行全等级。
func sameRows(perLevel map[int][]tables.Trigger, levels []int) bool {
	first := perLevel[levels[0]]
	for _, level := range levels[1:] {
		rows := perLevel[level]
		if len(rows) != len(first) {
			return false
		}
		for i := range rows {
			a, b := rows[i], first[i]
			a.Level, b.Level = 0, 0
			if a.Source != "desc" {
				a.Word, b.Word = "", ""
				a.Clause, b.Clause = "", ""
			}
			if a != b {
				return false
			}
		}
	}
	return true
}

// auditTSV 全量解析结果（含不入表的行）→ TSV，载体字典序、等级升序。
func (g *gen) auditTSV() []byte {
	var sb strings.Builder
	sb.WriteString("carrier\tlevel\tevent\tchance\tcond\tcond_raw\tcd_ms\tstate\tadd\tcd\ttarget\theal\tmp\twhy\tclause\tcalc\trow_why\n")
	for _, a := range g.audit {
		t, row := a.t, a.row
		fmt.Fprintf(&sb, "%s\t%d\t%s\t%d\t%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n", a.carrier, a.level, t.Event, t.Chance,
			t.Cond, oneLine(t.CondRaw), t.CDMS, t.State, row.Add, row.CD, row.Target, row.Heal, row.MP, oneLine(t.Why), oneLine(t.Clause),
			row.Calc, oneLine(row.Why))
	}
	return []byte(sb.String())
}

func render(rows []tables.Trigger) []byte {
	var sb strings.Builder
	sb.WriteString(xmlHeader())
	sb.WriteString("<!--内功 / 招式事件触发（tools/datagen bufftrigger 的产物：按状态描述与招式配置生成，勿手改；订正写 Buff_Trigger_Override.xml）。\n")
	sb.WriteString("    ID Level    载体与等级：状态（内功 / 套路状态）或招式；0 = 全部等级\n")
	sb.WriteString("    Event      hit 我打中 / behit 我被打中 / parry 我招架住 / dodge 我闪避开 / cast 我出招；\n")
	sb.WriteString("               v1.8：expire 我身上这个状态自然到期 / stack 它又叠了一层（层数真涨了才算）/ miss 我这一招被闪开 /\n")
	sb.WriteString("               break 我出招被打断 / knock 我被击退、击飞、击倒 / qinggong 我离地（起跳、轻功）/ finish 我收招；\n")
	sb.WriteString("               Event=\"*\" Enabled=\"0\" = 等级标记（这一等级只认自己的行）\n")
	sb.WriteString("    Enabled    1 生效 / 0 关着（Why 写原因）；Chance 几率（百分比，缺省 100；描述只写了几率词的按档取 Buff_Trigger_Chance.xml：\n")
	sb.WriteString("               有概率 10 / 大概率 50 / 极大概率 70，2026-12-20 用户定的起步值；「极低概率」配置表里没写这一档的关着）\n")
	sb.WriteString("    Cond       机器条件，逗号分隔：hp<30 / mp<40 / mp>40 / unparried / parried / player / crit（我打人的那一击暴击）/\n")
	sb.WriteString("               dmg:N（这一招的伤害系：0 外功 1 刚 2 柔 3 阴 4 阳）/ buff:状态号（自身带着它）/ tbuff:状态号（对方带着它）/\n")
	sb.WriteString("               broke（破防＝虚招破招架，用户 2026-12-20 裁决：虚招命中举架的人——那一击不按招架算、伤害照实际算，之后不能格挡；\n")
	sb.WriteString("               技能描述里的「破防成功」都指它；打怪不算）/\n")
	sb.WriteString("               tdown（对方倒地）/ tair（对方在空中，只认玩家）\n")
	sb.WriteString("               ——broke 只在攻方的 hit 事件上带着（被打的一方同一击的 behit / parry 不带）；tbuff: / tdown / tair / player\n")
	sb.WriteString("                  看的是事件里的对手方（hit＝被打的，behit / parry / dodge＝攻击者，cast＝出招选中的目标），没有对手方就不成立\n")
	sb.WriteString("               v1.8：nbuff: / ntbuff:状态号（没有它）/ buffn: / tbuffn:状态号:N（至少 N 层）/ thp<N / thp>N（对方的血量百分比）\n")
	sb.WriteString("               back（我在对方背后）/ npc（对手是 NPC）/ tctrl:种类（对方受控在身：stun / root / knockdown / launch …）/ tnoparry（对方无法招架）\n")
	sb.WriteString("               clone（禁地里）/ firsthit / lasthit（这一招的第一击、最后一击，只在 hit 上成立）/ recast（上一招也是这一招）\n")
	sb.WriteString("               tmale（对方是男性：只认玩家的建号性别，NPC 不算）\n")
	sb.WriteString("               v1.14：c:条件号 / tc:条件号（按号引用规则表 ini/rule/condition*.xml 与 share/rule/condition*.ini：InParry 格挡中、\n")
	sb.WriteString("               BufferContainer 在身状态、HPRatio 血量、Origin_Completed 身份、EquipBox 已穿装备…；c 看自己、tc 看对方）\n")
	sb.WriteString("    Target     self 自己（缺省）/ victim 受击者（hit 的对手方）/ attacker 攻击者；\n")
	sb.WriteString("               v1.8：caster 载体是谁挂的 / enemies:R 自己 R 米内的敌对目标各一份 / allies:R R 米内的队友各一份（含自己）；\n")
	sb.WriteString("               v1.13：mates:R R 米内的队友各一份（不含自己）/ aimed 出招选中的那一个人（不过攻击门；只在 cast 上有，没选目标不算触发）\n")
	sb.WriteString("    Add        挂的状态（AddLevel 0 = 跟载体等级；DurMS 0 = 状态逐级行的时长；Overlay 0 = 逐级行的叠加上限，订正表用）；一行只挂一个\n")
	sb.WriteString("    Heal MP    直接回复：N 点 / N%max / N%cur\n")
	sb.WriteString("    CD CDMS    冷却：CD 冷却状态（在身期间不再触发，时长取它逐级行的 LifeTime）；CDMS 引擎内冷却毫秒\n")
	sb.WriteString("    Count      满 N 次才执行（条件成立的事件每来一次计一次，执行后归零）；不写 = 每次都判\n")
	sb.WriteString("    Lua        兜底脚本（非空时不走上面的动作，调脚本的 on_trigger；Arg 是给它的自由串）\n")
	sb.WriteString("    v1.8 动作列 Remove 摘状态（按 Target，逗号分隔；carrier＝载体自己）/ Cost 消耗 hp:N mp:N 状态号:N|all（不够这一行不触发）/\n")
	sb.WriteString("               DelayMS 动作延后的毫秒 / Ctrl 种类:毫秒（按种类给 Target 落一处受控）/ Stacks Add 的起始层数（数字，或 like:状态号）；\n")
	sb.WriteString("               行内次序：条件 → 消耗够不够 → 冷却 → 计次 → 几率 → 扣消耗 → 动作（可延时）→ 起冷却\n")
	sb.WriteString("    Calc       伤害计算行（Skill_DamageCalculate 的行号）：引擎按招式命中的同一条结算，把伤害传给 on_trigger；\n")
	sb.WriteString("               对得上的是按伤害计算行的设计注释找的（tools/datagen bufftrigger 的 damageCalc）\n")
	sb.WriteString("    Source     desc 状态描述 / config 伤害计算行 / config-name 招式的同名状态（增益给自身或周围队友 allies:R / mates:R、\n")
	sb.WriteString("               选中的那一个人 aimed，负面给目标；\n")
	sb.WriteString("               关着的写明条件，见 Why）/ cast-armor 出招霸体（出招挂，收招 / 被打断那一拍摘；tools/datagen/bufftrigger/armor.go）\n")
	sb.WriteString("    Word Clause 依据原文\n-->\n")
	sb.WriteString("<Object>\n")
	for _, r := range rows {
		if r.Event == "*" {
			fmt.Fprintf(&sb, "\t<Property ID=%q Level=\"%d\" Event=\"*\" Enabled=\"0\" Source=\"desc\"/>\n", r.ID, r.Level)
			continue
		}
		enabled := "1"
		if !r.Enabled {
			enabled = "0"
		}
		fmt.Fprintf(&sb, "\t<Property ID=%q", r.ID)
		if r.Level != 0 {
			fmt.Fprintf(&sb, " Level=\"%d\"", r.Level)
		}
		fmt.Fprintf(&sb, " Event=%q Enabled=\"%s\"", r.Event, enabled)
		if r.Chance != 100 {
			fmt.Fprintf(&sb, " Chance=\"%d\"", r.Chance)
		}
		if r.Cond != "" {
			sb.WriteString(` Cond="` + escape(r.Cond) + `"`)
		}
		if r.Why != "" {
			sb.WriteString(` Why="` + escape(r.Why) + `"`)
		}
		if r.Target != skilldesc.TargetSelf {
			fmt.Fprintf(&sb, " Target=%q", r.Target)
		}
		if r.Add != "" {
			sb.WriteString(` Add="` + escape(r.Add) + `"`)
		}
		if r.AddLevel != 0 {
			fmt.Fprintf(&sb, " AddLevel=\"%d\"", r.AddLevel)
		}
		if r.DurMS != 0 {
			fmt.Fprintf(&sb, " DurMS=\"%d\"", r.DurMS)
		}
		if r.Heal != "" {
			sb.WriteString(` Heal="` + escape(r.Heal) + `"`)
		}
		if r.MP != "" {
			sb.WriteString(` MP="` + escape(r.MP) + `"`)
		}
		if r.CD != "" {
			sb.WriteString(` CD="` + escape(r.CD) + `"`)
		}
		if r.CDMS != 0 {
			fmt.Fprintf(&sb, " CDMS=\"%d\"", r.CDMS)
		}
		if r.Count != 0 {
			fmt.Fprintf(&sb, " Count=\"%d\"", r.Count)
		}
		if r.Lua != "" {
			sb.WriteString(` Lua="` + escape(r.Lua) + `"`)
		}
		if r.Calc != 0 {
			fmt.Fprintf(&sb, " Calc=\"%d\"", r.Calc)
		}
		for _, col := range []struct{ name, value string }{
			{"Remove", r.Remove}, {"Cost", r.Cost}, {"Ctrl", r.Ctrl}, {"Stacks", r.Stacks}, {"Arg", r.Arg},
		} {
			if col.value != "" {
				sb.WriteString(` ` + col.name + `="` + escape(col.value) + `"`)
			}
		}
		if r.DelayMS != 0 {
			fmt.Fprintf(&sb, " DelayMS=\"%d\"", r.DelayMS)
		}
		fmt.Fprintf(&sb, " Source=%q Word=%q Clause=%q/>\n", r.Source, escape(r.Word), escape(r.Clause))
	}
	sb.WriteString("</Object>\n")
	return []byte(sb.String())
}

func xmlHeader() string { return "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n" }

// escape 属性值转义（换行与制表符压成空格：产物一行一条）。
func escape(s string) string {
	var buf bytes.Buffer
	xml.EscapeText(&buf, []byte(oneLine(s)))
	return buf.String()
}

func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, s)
}

// toUTF8 编码自适应：去 BOM，合法 UTF-8 直通，否则 GBK 转码。
func toUTF8(raw []byte) []byte {
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(raw) {
		return raw
	}
	decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(raw)
	if err != nil {
		return raw
	}
	return decoded
}

// brRe 描述里的换行（每行一个效果）。
var brRe = regexp.MustCompile(`(?i)<br\s*/?>|\n`)
