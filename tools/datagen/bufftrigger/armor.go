package bufftrigger

// armor.go 出招霸体（2026-12-22 用户裁决：「出招过程 / 施展时 / 释放时为 X 霸体状态」这类都按出招就开始算，直到结束；
// 「需要某个状态时，某一招出招为霸体」带着条件挂）。
//
//	引擎里的霸体是受击方身上的 CantHitEffect 位（fssoloworld/control.go），只来自状态自己的属性包
//	（buff_new → proppack）。本招的族里自带带位的状态（剑指苍龙的 buf_CS_jh_jsjf05_02「弱霸体（黄）」这类；按属性包
//	认，share 缺席时按状态名里的「霸体」认）就挂它（时长是官服给这一招定的）；没有的挂通用的 buf_fixed（黄）/
//	buf_fixed_red（红），兜底时长 armorMaxMS。哪一种都配 finish / break 两行：收招或被打断那一拍摘掉——收招定时器
//	就是出招锁结束那一拍，出招多长霸体就多长。
//	说的不是本招出招过程的不算（armorOtherRe）：对霸体无效、按秒给的 / 给队友的、下一招 / 第二次 / 结束后的、
//	点名别的招的（【】里是招名的，归 armorGivers）。
//	条件只看霸体前头的字（「若自身存在“X”状态，则出招过程为黄霸体」）：「自身存在“X”」落 buff:，带「N 层及以上 /
//	叠满 N 层」的落 buffn:，「“X”状态下」也落 buff:，「消耗 N 层“X”」落 Cost，「目标存在“X”」落 tbuff:；摘了这些
//	还剩条件词的（连击数、招架耐力、斗志等级、血量、蓄力、每隔 N 秒…）引擎判不了，关着写明原因。
//	跨招的（armorGivers）：「获得“X”状态，使【甲】【乙】出招时为黄霸体状态」写在给状态的那一招里——给甲、乙
//	各出一行，带 buff:X（写了「每次施展消耗 N 层」的带 Cost）；【】里的招名对不上号、或那句里没写是哪个状态的
//	不出，名字记进 unresolved。

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/buffdata"
	tables "github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

const (
	armorYellow = "buf_fixed"     // 弱霸体（黄）：通用的黄霸体状态
	armorRed    = "buf_fixed_red" // 强霸体（红）：通用的红霸体状态
	// armorMaxMS 通用霸体状态的兜底时长：收招 / 被打断那一拍会摘（finish / break 两行），到点是那两拍都没发时的上限。
	// 得盖过出招锁（收招那一拍最早的时刻）：开着的出招霸体招里最长的锁是 6.2 秒（天工合卷 CS_jhgp_wjj09_hide），比它短
	// 的话长招的后段没霸体。
	// shortcut: 常数，不按每一招的出招锁定，出了出招锁比 8 秒还长的出招霸体招再改成按锁的时长。
	armorMaxMS = 8000

	whyArmorCond   = "出招霸体带条件：引擎判不了"
	whyArmorNoName = "出招霸体带条件：状态名对不上号"
)

// armorTail 状态名引号后头跟着的：「“凝神”状态」「“倾城”之意时」——跟着条件一起摘。
const armorTail = `(?:状态|之意)?(?:之时|时)?`

var (
	armorClauseRe = regexp.MustCompile(`[，,：:]`)
	// armorCastRe 这一句说的霸体是本招出招过程的：出招 / 施展 / 施放 / 释放 / 出手 / 蓄力 / 反击 的过程或时刻，「招式为黄霸体
	// 状态」「，黄霸体，」这种不带时点的，「消耗 3 层“X”获得黄霸体效果」这种拿层数换的。
	armorCastRe = regexp.MustCompile(`(?:出招|施展|施放|释放|出手|蓄力|反击)(?:的)?(?:过程|时|期间|中|阶段)|射箭时|跃起时|为[“"]?(?:黄|红)?霸体|处于(?:黄|红)?霸体|(?:^|[，,（(])[“"]?(?:黄|红)?霸体[”"]?(?:[，,]|$)|^引导[，,]|消耗[^，。；]{0,14}获得(?:黄|红)?霸体`)
	// armorOtherRe 说的不是本招出招过程的霸体：对霸体无效、按秒给的、给队友的、下一招 / 第二次 / 结束后的、
	// 「处于霸体状态下」这种当条件的、点名别的招的（【】里是招名）。
	armorOtherRe = regexp.MustCompile(`对霸体无效|破霸体|无视霸体|霸体目标|处于霸体状态|霸体状态(?:之)?下|不再[^，。；]{0,8}霸体|移除[^，。；]{0,10}霸体|失去[^，。；]{0,8}霸体|下次|下一个|下一招|第二次|结束后|之后的|收招之后|[一二两三四五六七八九十\d.]+\s*(?:秒|[sS]\b)|队友|友方|赋予|【|】`)
	// armorIgnoreRe 霸体前头不是条件的话：只能在哪儿用、出招的动作 / 姿态、反击的那一招本来就是反击、蓄力多久、
	// 回复的连击点。
	armorIgnoreRe = regexp.MustCompile(`只能在[^，。；]{0,12}中(?:使用|施展)|禁地|可(?:以)?自由移动|不可移动|无法移动|可施展轻功|反击时|反击过程|跃起时|连击点|蓄力时间[^，。；]{0,6}|血量越(?:低|高)伤害越(?:高|低)`)
	// 状态名在引号里的（先认）：「自身存在“X”」「存在 4 层“X”」「3 层以上“X”」「“X”状态多于或等于 6 层」「“X”状态下」
	// 「处于“X”状态时」「目标存在“X”」。
	armorSelfRe        = regexp.MustCompile(`自身(?:当前)?(?:存在|拥有|带着|有)[^，。；“”‘’]{0,8}[“‘]([^”’]{1,16})[”’]` + armorTail)
	armorLayerRe       = regexp.MustCompile(`(?:存在|叠满|叠到|拥有|有)\s*([一二两三四五六七八九十\d]+)\s*层(?:及以上|以上|或以上|或更多)?[^，。；“”‘’]{0,8}[“‘]([^”’]{1,16})[”’]` + armorTail)
	armorLayersQuoteRe = regexp.MustCompile(`(?:^|[，,（(：:])\s*([一二两三四五六七八九十\d]+)\s*层(?:及以上|以上|或以上)?[^，。；“”‘’]{0,4}[“‘]([^”’]{1,16})[”’]` + armorTail)
	armorQuoteLayersRe = regexp.MustCompile(`[“‘]([^”’]{1,16})[”’](?:的)?状态(?:多于|大于|等于|或|及|\s)*([一二两三四五六七八九十\d]+)\s*层(?:及以上|以上)?`)
	armorDownRe        = regexp.MustCompile(`[“‘]([^”’]{1,16})[”’](?:的)?状态(?:之)?下`)
	armorInStateRe     = regexp.MustCompile(`(?:处于|在)[“‘]([^”’]{1,16})[”’](?:的)?状态(?:之时|时|下)?(?:(?:施展|施放|释放|出招|使用)(?:本|该)?招式)?(?:之时|时)?`) // 「处于“捉影”状态时」「在“撩蝉纱”状态施展本招式时」
	armorTargetRe      = regexp.MustCompile(`目标(?:身上)?(?:存在|带着|已有|已)[^，。；“”‘’]{0,4}[“‘]([^”’]{1,16})[”’]` + armorTail)
	armorBracketRe     = regexp.MustCompile(`【([^】]{1,16})】(?:状态)?(?:之时|时)`) // 「自身存在【愤怒的小强】时」
	// 不带引号的状态名（后认，对不上状态号的照旧关）：「自身存在龙翔」「自身存在愤怒的小强时」「自身存在 3 层及以上
	// 云海」「目标存在月溯」。
	armorBareName   = `[“‘]?([^\s，。；“”‘’时则可将并使：]{1,12}?)[”’]?`
	armorBareTail   = `(?:状态|之意)?(?:之时|时|则|：|:|,)`
	armorBareSelfRe = regexp.MustCompile(`(?:自身)?(?:当前)?(?:存在|拥有|带着)\s*((?:[一二两三四五六七八九十\d]+)\s*层(?:及以上|以上|或以上)?)?\s*` + armorBareName + armorBareTail)
	// armorBareTargetRe「目标存在月溯则…」：先于 armorBareSelfRe 认（那个的「自身」可省，会把目标的当成自己的）。
	armorBareTargetRe = regexp.MustCompile(`目标(?:身上)?(?:存在|带着|已有)\s*` + armorBareName + armorBareTail)
	// 消耗：「消耗 3 层“X”」「消耗一层 X」；枚 / 个的不是状态，扣不了。
	armorCostRe = regexp.MustCompile(`(?:可)?(?:消耗|花去|用掉)(?:掉)?(?:自身|自己)?(?:当前)?((?:全部|所有)|[一二两三四五六七八九十\d]+\s*层)(?:的)?(?:[“‘"]([^”’"]{1,16})[”’"]|([^\s，。；、：”’"『』“‘可使并将获的状态]{1,12})(?:状态)?)`)
	// armorFillerRe 条件摘掉以后剩的连接词与说明词；armorLeftRe 剩的这些是引擎判不了的条件；armorIfRe 一个条件都
	// 没认出来时，前头有这些字就是有条件。
	armorFillerRe = regexp.MustCompile(`则|并且|并|且|同时|将|可以?|使|状态|效果|的|之意|当前|若|如果|当|(?:本招式|此招式|该招式|招式|本招|释放|施展|出招|蓄力)(?:过程)?|为[“"]?(?:黄|红)?$`)
	armorLeftRe   = regexp.MustCompile(`连击|耐力|斗志|血量|蓄力|每隔|达到|低于|高于|大于|小于|不少于|不低于|完毕|成功|之后|再次|若|如果|处于[^，。；“”‘’]{0,10}(?:时|下)|(?:时|后)$`)
	armorIfRe     = regexp.MustCompile(`若|如果|则|当|消耗|时$|后$|之后|存在[^，。；]{1,12}(?:时|则|状态)|状态(?:之)?下`)
	armorRedRe    = regexp.MustCompile(`红霸体`)
	// 跨招的：「获得“X”状态」「“X”状态下」点名的状态；【】里的招名；「每次施展消耗 N 层」。
	armorGiveStateRe = regexp.MustCompile(`获得[“‘]([^”’]{1,16})[”’]|自身存在[^，。；“”‘’]{0,8}[“‘]([^”’]{1,16})[”’]|[“‘]([^”’]{1,16})[”’](?:的)?状态(?:之)?下|获得([^，。；“”‘’【】（）()\s霸体]{1,12})状态`) // 不带引号的最后认
	armorSkillNameRe = regexp.MustCompile(`【([^】]{1,16})】`)
	armorGiveRe      = regexp.MustCompile(`【[^】]+】[^。；]{0,40}(?:出招|施展|释放|使用)[^。；]{0,12}霸体`)
	armorGiveCostRe  = regexp.MustCompile(`每次(?:施展|出招|使用)(?:时)?(?:可)?消耗(?:掉)?((?:全部|所有)|[一二两三四五六七八九十\d]+\s*层)`)
)

// castArmorRows 本招的出招霸体行：自己描述里写的（armorSentence）＋别的招的描述点名的（armorGivers）。
func (g *gen) castArmorRows(skill string, level int) []configRow {
	if !playerFamily(skill) {
		return nil
	}
	if g.armorUnresolved == nil {
		g.armorUnresolved = map[string]bool{}
	}
	var out []configRow
	if text := g.skillText(skill, level); text != "" && strings.Contains(text, "霸体") {
		plain := activateNoteRe.ReplaceAllString(skilldesc.Normalize(text), "")
		for _, s := range sentenceRe.Split(plain, -1) {
			out = append(out, g.armorSentence(skill, strings.TrimSpace(s))...)
		}
	}
	for _, gv := range g.armorGivers()[skillBase(skill)] {
		out = append(out, g.armorRows(skill, gv.clause, gv.red, gv.cond, gv.cost, "")...)
	}
	seen := map[string]bool{}
	unique := out[:0]
	for _, r := range out { // 别的招点名的与自己描述里写的常常是同一句（兑泽的「天」）：同一行只留一个
		key := r.event + "|" + r.target + "|" + r.add + "|" + r.remove + "|" + r.cond + "|" + r.cost
		if !seen[key] {
			seen[key] = true
			unique = append(unique, r)
		}
	}
	return unique
}

// armorSentence 一句描述里的出招霸体（没有的返回 nil）：第一个说本招出招霸体的小句定黄 / 红，条件取它前头的字。
func (g *gen) armorSentence(skill, s string) []configRow {
	if !strings.Contains(s, "霸体") {
		return nil
	}
	clauses := armorClauseRe.Split(s, -1)
	first := 0
	if len(clauses) > 1 && utf8.RuneCountInString(clauses[0]) <= 6 &&
		(strings.HasPrefix(s, clauses[0]+"：") || strings.HasPrefix(s, clauses[0]+":")) {
		first = 1 // 句首的短标签（「蓄力待攻：」「捉影:」）不是条件
	}
	for i, c := range clauses {
		if !strings.Contains(c, "霸体") || armorOtherRe.MatchString(c) || !armorCastRe.MatchString(c) {
			continue
		}
		before := strings.Join(clauses[first:i], ",")
		if i > first {
			before += ","
		}
		before += c[:strings.Index(c, "霸体")]
		cond, cost, why := g.armorConds(skill, before)
		return g.armorRows(skill, s, armorRedRe.MatchString(c), cond, cost, why)
	}
	return nil
}

// armorConds 霸体前头的字里的条件：自身带着的状态（buff: / buffn:）、消耗的层数（Cost）、对方带着的状态（tbuff:）。
// 一个都没认出来而前头有条件词的（armorIfRe「若音律为徵羽商，则…」「自身同时激活所有的【沧海】武技，则…」）、认出来了
// 剩的字里还有判不了的条件词的（armorLeftRe 连击数、招架耐力…）、写了消耗却扣不了的（枚 / 个）、名字对不上状态号的，
// 都关着。
func (g *gen) armorConds(skill, before string) (cond, cost, why string) {
	left := armorIgnoreRe.ReplaceAllString(before, "")
	if strings.TrimSpace(left) == "" {
		return "", "", ""
	}
	var conds, missing []string
	state := func(name string) (string, bool) {
		id, ok := g.stateByName(skill, name)
		if !ok {
			if !slices.Contains(missing, name) { // 带引号的、不带引号的各认一遍，同一个名字只记一次
				missing = append(missing, name)
			}
			if key := skill + "|" + name; !g.armorUnresolved[key] { // 每一层都过一遍：同一招只记一次
				g.armorUnresolved[key] = true
				g.noteUnresolved(name)
			}
		}
		return id, ok
	}
	noName := func() (string, string, string) {
		return strings.Join(conds, ","), cost, whyArmorNoName + "（" + strings.Join(missing, "/") + "）"
	}
	cut := func(prefix string) func(grp []string) bool {
		return func(grp []string) bool {
			if id, ok := state(grp[0]); ok {
				conds = append(conds, prefix+id)
				return true
			}
			return false
		}
	}
	cutLayers := func(prefix string) func(grp []string) bool { // 第 1 组层数、第 2 组状态名
		return func(grp []string) bool {
			if id, ok := state(grp[1]); ok {
				conds = append(conds, prefix+id+":"+strconv.Itoa(armorLayers(grp[0])))
				return true
			}
			return false
		}
	}
	for _, step := range []struct {
		re  *regexp.Regexp
		use func(grp []string) bool
	}{
		{armorLayersQuoteRe, cutLayers(tables.CondBuffN)}, // 「3 层以上“佛光普照”」
		{armorLayerRe, cutLayers(tables.CondBuffN)},       // 「自身存在 4 层“倾城”」
		{armorQuoteLayersRe, func(grp []string) bool { return cutLayers(tables.CondBuffN)([]string{grp[1], grp[0]}) }},
		{armorTargetRe, cut(tables.CondTargetBuff)}, // 「目标存在“破绽”」
		{armorSelfRe, cut(tables.CondBuff)},
		{armorDownRe, cut(tables.CondBuff)},    // 「“争流”状态下」
		{armorInStateRe, cut(tables.CondBuff)}, // 「处于“捉影”状态时」
		{armorBracketRe, cut(tables.CondBuff)}, // 「自身存在【愤怒的小强】时」
		{armorBareTargetRe, cut(tables.CondTargetBuff)},
		{armorBareSelfRe, func(grp []string) bool { // 不带引号的：带层数的落 buffn
			if grp[0] != "" {
				return cutLayers(tables.CondBuffN)(grp)
			}
			return cut(tables.CondBuff)([]string{grp[1]})
		}},
	} {
		left = armorTake(left, step.re, step.use)
	}
	if len(missing) > 0 {
		return noName()
	}
	extracted := len(conds) > 0
	left = armorTake(left, armorCostRe, func(grp []string) bool {
		if cost != "" || grp[1] == "" && grp[2] == "" {
			return false // 一行只记一处消耗；扣的不是状态（「消耗 3 枚“三相之印”」）
		}
		name := grp[1]
		if name == "" {
			name = grp[2]
		}
		id, ok := state(name)
		if !ok {
			return false
		}
		cost = id + ":all"
		if grp[0] != "全部" && grp[0] != "所有" {
			cost = id + ":" + strconv.Itoa(armorLayers(grp[0]))
		}
		return true
	})
	if len(missing) > 0 {
		return noName()
	}
	rest := strings.Trim(armorFillerRe.ReplaceAllString(armorCastRe.ReplaceAllString(left, ""), ""), ",")
	if extracted || cost != "" {
		if armorLeftRe.MatchString(rest) {
			return strings.Join(conds, ","), cost, whyArmorCond + "（" + clipRunes(rest, 40) + "）"
		}
		return strings.Join(conds, ","), cost, ""
	}
	if armorIfRe.MatchString(strings.TrimSpace(strings.Trim(left, ","))) || armorLeftRe.MatchString(rest) {
		return "", "", whyArmorCond + "（" + clipRunes(rest, 40) + "）"
	}
	return "", "", ""
}

// armorLayers 「4」「一层」「3 层及以上」→ 层数（0 = 不是数）。
func armorLayers(s string) int {
	return cnNum(strings.TrimSuffix(strings.TrimSpace(armorLayerSuffixRe.ReplaceAllString(strings.TrimSpace(s), "")), "层"))
}

var armorLayerSuffixRe = regexp.MustCompile(`(?:及以上|以上|或以上|或更多)$`)

// armorTake 把 re 在 s 里命中的各段摘掉；命中的捕获组交给 use，返回假的那一段留着。
func armorTake(s string, re *regexp.Regexp, use func(grp []string) bool) string {
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
		grp := make([]string, len(m)/2-1)
		for i := range grp {
			if m[2*i+2] >= 0 { // 没参与匹配的捕获组（二选一的名字）是空的
				grp[i] = s[m[2*i+2]:m[2*i+3]]
			}
		}
		if !use(grp) {
			continue
		}
		b.WriteString(s[last:m[0]])
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// armorRows 出招霸体的行：出招挂（带条件 / 消耗），收招、被打断两拍摘。关着的只出那一行写明原因。
func (g *gen) armorRows(skill, clause string, red bool, cond, cost, why string) []configRow {
	add, word := armorYellow, "黄霸体"
	if red {
		add, word = armorRed, "红霸体"
	}
	dur := armorMaxMS
	if fam := g.armorFamily(skill, red); fam != "" {
		add, dur = fam, 0
	}
	row := configRow{add: add, source: "cast-armor", event: tables.EventCast, target: skilldesc.TargetSelf, chance: 100,
		cond: cond, cost: cost, word: word, clause: clipRunes(clause, sameClauseMax), durMS: dur, why: why}
	if why != "" {
		return []configRow{row}
	}
	out := []configRow{row}
	for _, event := range []string{tables.EventFinish, tables.EventBreak} {
		out = append(out, configRow{source: "cast-armor", event: event, target: skilldesc.TargetSelf, remove: add, chance: 100,
			word: word, clause: row.clause})
	}
	return out
}

// armorFamily 本招族里自带带霸体位的状态（剑指苍龙的 buf_CS_jh_jsjf05_02「弱霸体（黄）」）：名字里写了黄 / 红的
// 跟描述对得上才用，没写颜色的（「不可打断」）看族的。没有的返回空（挂通用的）。变体（_hide / _sky / _npc）用本招的族。
func (g *gen) armorFamily(skill string, red bool) string {
	base := skill
	for _, suffix := range []string{"_hide", "_sky", "_npc"} {
		base = strings.TrimSuffix(base, suffix)
	}
	first := ""
	for _, id := range g.sameNameIDs(base) {
		name := g.names[id]
		if !g.isArmored(id) || red && strings.Contains(name, "黄") || !red && strings.Contains(name, "红") {
			continue // 写了另一种颜色的不拿来当这一种
		}
		if red && strings.Contains(name, "红") || !red && strings.Contains(name, "黄") {
			return id
		}
		if first == "" {
			first = id
		}
	}
	return first
}

// isArmored 状态带不带霸体位（CantHitEffect）：Run 里接属性包（armorFlags）；没接的（单测、share 缺席）只看状态名。
func (g *gen) isArmored(id string) bool {
	if g.armored != nil {
		return g.armored(id)
	}
	return strings.Contains(g.names[id], "霸体")
}

// armorFlags 状态 → 带不带霸体位：buff 的两层属性包（buffdata，share 直读）里有 CantHitEffect 的（modifypack 的
// Prop 包）。share 缺席的返回 nil（只按状态名里的「霸体」认）。
func armorFlags(client string) func(string) bool {
	bc, err := buffdata.Load(client)
	if err != nil {
		return nil
	}
	mp, err := modifypack.Load(client, modifypack.Prop)
	if err != nil {
		return nil
	}
	cache := map[string]bool{}
	return func(id string) bool {
		if got, ok := cache[id]; ok {
			return got
		}
		got := false
		def, lv, ok := bc.Packs(id, 1)
		if ok {
			for _, packs := range [][]string{def, lv} {
				for _, pk := range packs {
					p, ok := mp.Prop(pk)
					if !ok {
						continue
					}
					for _, r := range p.Rows {
						if r.Prop == "CantHitEffect" && r.Value > 0 {
							got = true
						}
					}
				}
			}
		}
		cache[id] = got
		return got
	}
}

// armorGiven 别的招的描述点名的出招霸体（被点名的招 → 行上的条件 / 消耗）。
type armorGiven struct {
	clause string
	red    bool
	cond   string
	cost   string
}

// armorGivers 全部招式描述里「获得“X”状态，使【甲】【乙】出招时为黄霸体状态」点名的：甲、乙 → 条件 buff:X（写了
// 「每次施展消耗 N 层」的带 Cost）。首次用时把 1 级的描述扫一遍。【】里的招名对不上号（或同名的好几套）、那句里
// 没写是哪个状态的，名字记进 unresolved。
func (g *gen) armorGivers() map[string][]armorGiven {
	if g.armorGiven != nil {
		return g.armorGiven
	}
	g.armorGiven = map[string][]armorGiven{}
	for giver := range g.skillNames { // 键是小写的（parseSkillNames），playerFamily 认的是原样大小写
		if !playerFamily(strings.ToUpper(giver)) {
			continue
		}
		text := g.skillText(giver, 1)
		if text == "" || !strings.Contains(text, "霸体") {
			continue
		}
		plain := activateNoteRe.ReplaceAllString(skilldesc.Normalize(text), "")
		for _, s := range sentenceRe.Split(plain, -1) {
			g.armorGive(giver, strings.TrimSpace(s))
		}
	}
	return g.armorGiven
}

// armorGive 给状态的那一招（giver）的一句描述：点名了别的招的出招霸体就记到那些招上。
func (g *gen) armorGive(giver, s string) {
	if !strings.Contains(s, "霸体") || !armorGiveRe.MatchString(s) {
		return
	}
	m := armorGiveStateRe.FindStringSubmatch(s)
	if m == nil {
		return // 那句里没写是哪个状态
	}
	name := strings.Join(m[1:], "") // 四种写法只认上一种
	id, ok := g.stateByName(giver, name)
	if !ok {
		g.noteUnresolved(name)
		return
	}
	cost := ""
	if c := armorGiveCostRe.FindStringSubmatch(s); c != nil {
		cost = id + ":all"
		if c[1] != "全部" && c[1] != "所有" {
			cost = id + ":" + strconv.Itoa(armorLayers(c[1]))
		}
	}
	for _, t := range armorSkillNameRe.FindAllStringSubmatch(s, -1) {
		targets := g.bySkillNameIndex()[t[1]]
		if len(targets) != 1 {
			g.noteUnresolved(t[1])
			continue
		}
		g.armorGiven[skillBase(targets[0])] = append(g.armorGiven[skillBase(targets[0])], armorGiven{clause: clipRunes(s, sameClauseMax),
			red: armorRedRe.MatchString(s), cond: tables.CondBuff + id, cost: cost})
	}
}
