package bufftrigger

// giver.go 同名状态行怎么挂的三处（v1.13，2026-12-20）：
//
//   - 给己方（原「引擎没有按队伍挂的通路」）：引擎有 allies:R / mates:R（v1.8、v1.13）与 aimed（v1.13：
//     出招选中的那一个人，不过攻击门）。周围的队友＝出招给 R 米内的队友各一份；R 取描述里的「N 米」，
//     没写取招式的形状半径，都没有的关着。选中的那一个队友（单体技、对队友使用）＝出招挂给他。
//     写着「自身不回」的是 mates:R。「选定目标范围内的队友」、点地技（命中区在选定的那一点）没写「周围」
//     或没写多少米的，是以选定点为圆心的一片，引擎只有以自己为圆心的，关着。伤害技不按 aimed 挂、形状
//     不当队友的半径（形状是给敌人画的）；没点名的行过闸只看写给己方的那几句；写着「与队友一起」「目标与
//     自身互相共鸣」的，挂给选中的那一个人的同时自己也一份。己方那几句点名了别的状态的（「为队友附加
//     “袍飞千年鹤”状态」）不走这条路。
//   - 非伤害技要选目标（aimRuling）：逐行读过——状态给选中的那个人（aimed）还是给自己（self）。
//   - 消耗 N 层（takeCost）：系在这一行要挂的状态上的落 Cost（不够这一行不触发、触发即扣）；说的是
//     别的效果的消耗（「可消耗3层“胡旋”，使释放时为黄霸体」「消耗目标身上1层“挑拨”，限制其使用虚招」）
//     不是这一行的条件，从依据里抹掉。

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	tables "github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

// aimRuling 非伤害技要选目标的同名状态（2026-12-20 逐行读过 5 招）：状态是给选中的那个人（aimed）还是给自己（self）。
// 没在这里的照旧关着（给谁没逐行读）。
var aimRuling = map[string]string{
	"CS_sj_syxz06":    tables.TargetAimed,   // 通经活络：为目标（队友或自身）添加“通经活络”状态
	"CS_jh_mlyqj05_m": tables.TargetAimed,   // 生死相许：为配偶添加护花郎状态（分担伤害的效果在状态里，这里只管挂）
	"wx_gb_lhz04":     skilldesc.TargetSelf, // 易容：增加状态，化装成目标对象的样子（目标是照着变的，状态在自己身上）
	"wx_jh_arxh06":    skilldesc.TargetSelf, // 饮恨吞声：6 秒内受到的伤害在结束时返回给指定目标（反弹状态在自己身上）
	"CS_jh_sfgp07":    skilldesc.TargetSelf, // 兼济天下 11–12 档：为自身添加（周围队友那一份是己方的规则，名字的小句只写了自身）
}

const (
	whySameAllyRadius = "招式的同名状态：给的是周围的队友——范围写不出多少米（描述没写、招式形状也不是圆）"
	whySameAllyArea   = "招式的同名状态：给的是选定点范围内的队友——引擎只有以自己为圆心的挂法"
)

var (
	allyAimRe    = regexp.MustCompile(`对(?:一个)?(?:队友|友方|配偶|友方单位)[^，。；、]{0,8}(?:使用|施展|释放)|与(?:一个)?(?:队友|友方|友方单位)[^，。；、]{0,6}(?:一起|一同|配合)`)
	allyAreaRe   = regexp.MustCompile(`(?:选定|选中|目标|点选)(?:的)?(?:目标)?(?:范围|区域)(?:内|中)的?(?:所有)?(?:队友|友方)`)
	allyNoSelfRe = regexp.MustCompile(`自身不回|自身除外|不包括自己|自己除外|不含自己`)
	allyRangeRe  = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*米(?:范围)?(?:内|中)?(?:的)?(?:最多\d+名)?(?:小队)?(?:队友|友方|友军|队员|同伴)`)
	// 「周围 …队友」：以自己为圆心的那一份（点地技的文本里没这两个字的，范围在选定的那一点）。
	allyAroundRe = regexp.MustCompile(`周围|身边|邻近`)
	// 「与队友一起」「目标与自身互相共鸣」：挂给选中的那一个人的同时，自己也一份。
	bothAllyRe = regexp.MustCompile(`一起|一同|互相|双方|(?:及|与|和)自身|自身(?:也|亦)`)
	// 整招的场合（哪一份效果都带着的）：不在己方句里的也要算到这一行上。
	wholeSkillRe = regexp.MustCompile(`(?:只能|仅能|仅可|只可)(?:在)?(?:江湖)?(?:禁地|副本)|(?:此|本)招式(?:只能|仅能)|仅对玩家有效`)
)

// allyRow 给己方的同名状态行（sameNameRow 在「给的是己方」那一道闸上调）：定挂法与半径，条件 / 几率照旧过闸。
// relevant 是依据（点名的只看点名的那几句，没点名的看全文）。
func (g *gen) allyRow(skill string, def skilldata.Definition, row configRow, relevant string, named bool) configRow {
	row.clause = clipRunes(relevant, sameClauseMax)
	// 点地技（HitShape.Kind 11：命中区在选定的那一点）：文本说「周围 …」的才是以自己为圆心的那一份。
	pointed := def.HitShape.Kind == 11
	if allyAreaRe.MatchString(relevant) || pointed && !allyAroundRe.MatchString(relevant) {
		row.why = whySameAllyArea
		return row
	}
	// 没点名的行依据是全文：条件 / 几率只看写给己方的那几句（别的句子里的「未招架的敌人」「击破招架」说的是
	// 打敌人的那一份；出招那一拍也没有招架与否）。
	gate := relevant
	if ally := allyClauses(relevant); !named && ally != "" {
		gate = ally
	}
	cond, chance, why := sameNameGate(activateNoteRe.ReplaceAllString(gate, ""), condTie{named: named})
	if why != "" {
		row.cond, row.chance, row.why = cond, chance, why
		return row
	}
	row.event, row.cond, row.chance = tables.EventCast, cond, chance
	// 选中的那一个队友（单体技、对队友使用）。伤害技的「选中」是打谁，不这么挂。
	if def.IsDamage == 0 && (allyAimRe.MatchString(relevant) || def.HitShape.Kind == 0 && def.TargetShape.Kind != 0) {
		row.target = tables.TargetAimed
		if bothAllyRe.MatchString(relevant) { // 「与一个友方单位一起」「将目标与自身互相共鸣」：自己也一份
			row.also = skilldesc.TargetSelf
		}
		return row
	}
	radius := 0.0
	if m := allyRangeRe.FindStringSubmatch(relevant); m != nil {
		radius, _ = strconv.ParseFloat(m[1], 64)
	}
	if radius <= 0 && pointed { // 没写多少米的点地技：形状上的半径是「能点多远」，不是挂队友的范围
		row.why = whySameAllyArea
		return row
	}
	if radius <= 0 && def.IsDamage == 0 && def.HitShape.Kind == 1 { // 描述没写多少米：招式的效果范围是圆的取它的半径（伤害技的
		// 形状是给敌人画的；TargetShape 是选目标的范围——效果 7 米、能点 50 米的都有——不能当队友的半径）
		radius = def.HitShape.Para2
	}
	if radius <= 0 {
		row.why = whySameAllyRadius
		return row
	}
	target := tables.TargetAllies
	if allyNoSelfRe.MatchString(relevant) {
		target = tables.TargetMates
	}
	row.target = fmt.Sprintf("%s%d", target, int(radius))
	return row
}

// allyClauses 文本里写给己方的那几句和整招的场合（按句号 / 分号 / 换行分句，句末标点留着）；一句都没有的返回空串。
func allyClauses(text string) string {
	var b strings.Builder
	start := 0
	for i, r := range text {
		if r == '。' || r == '；' || r == ';' || r == '\n' {
			if s := text[start : i+utf8.RuneLen(r)]; kwAllyRe.MatchString(s) || wholeSkillRe.MatchString(s) {
				b.WriteString(s)
			}
			start = i + utf8.RuneLen(r)
		}
	}
	if s := text[start:]; kwAllyRe.MatchString(s) || wholeSkillRe.MatchString(s) {
		b.WriteString(s)
	}
	return b.String()
}

// allyNamesOther 没点名的行（自己的状态名本来就不在文本里）、写给己方的那几句里点着引号的名字：那是对别的状态的
// 点名（「为自身20米范围内队友附加5秒的“袍飞千年鹤”状态」）——写给己方的那一份是那个状态，不是这一行要挂的。敌对
// 那几句里点名的（「出招后移除自身1层“金刚加持”」）与升级版括注（「获取“筋经蜕武”效果方可生效」）不算。
func (g *gen) allyNamesOther(plain, buffID string) bool {
	clauses := allyClauses(activateNoteRe.ReplaceAllString(plain, ""))
	mine := stateCore(g.names[buffID])
	for _, m := range stateQuoteRe.FindAllStringSubmatchIndex(clauses, -1) {
		if q := stateCore(clauses[m[2]:m[3]]); q != mine {
			return true
		}
	}
	return false
}

var (
	// consumeRe 「消耗 N 层“X”」：第 1 组谁的（空＝自己）、第 2 组数量、第 3 组状态名。
	// （状态名引号里的进第 3 组、没加引号的进第 4 组）。
	consumeRe = regexp.MustCompile(`(?:可)?(?:消耗|花去|用掉)(?:掉)?(自身|自己|目标|其|敌人|敌方|对方)?(?:当前)?(?:身上(?:的)?)?((?:全部|所有)|[一二两三四五六七八九十\d]+\s*层)(?:的)?(?:[“‘"『]([^”’"』]{1,16})[”’"』](?:状态)?|([^\s，。；、：”’"『』“‘]{1,10}?)(?:状态)?([，,：；。]|$))`) // 第 5 组：没加引号的名字后头那个标点（摘的时候留回去）
	// costExtraRe 消耗后头到这一行的状态名之间夹着的：说的是别的效果（「使技能触发‘情绕’的同时使目标封招」
	// 「可施展追击招式」「使释放时为黄霸体」）——那一份效果的消耗，不是这一行的。
	costExtraRe = regexp.MustCompile(`的同时|额外|可施展|可使用|可再次施展|自动释放|自动触发|黄霸体|红霸体|解除|免疫`)
)

// takeCost 依据里的「消耗 N 层“X”」：
//   - 系在这一行上的（点了名、这一句里状态名在消耗的后头：「同时消耗自身1层“邪气”状态：使敌人定身2秒」；
//     或「每次出招将消耗 N 层 X」这种整招的消耗）→ Cost=状态号:N（全部 / 所有＝:all），这一段从依据里摘走；
//   - 别的效果的消耗（消耗目标身上的；消耗与状态名之间夹着别的话的）→ 点了名的从依据里摘走、不当条件；
//     没点名的不动（判不了，照旧让下面的闸关）；系在这一行上、名字却对不上状态号的也留着。
func (g *gen) takeCost(skill, scan, name string, named bool) (string, string) {
	matches := consumeRe.FindAllStringSubmatchIndex(scan, -1)
	if len(matches) == 0 {
		return scan, ""
	}
	cut := func(m []int) int { // 摘到哪：没加引号的名字后头那个标点不摘
		if m[8] >= 0 && m[10] > m[8] && m[10] < m[1] {
			return m[10]
		}
		return m[1]
	}
	var b strings.Builder
	last, cost := 0, ""
	for _, m := range matches {
		who := ""
		if m[2] >= 0 {
			who = scan[m[2]:m[3]]
		}
		n := scan[m[4]:m[5]]
		state := ""
		if m[6] >= 0 { // 引号里的（第 3 组）或没加引号的（第 4 组）
			state = scan[m[6]:m[7]]
		} else {
			state = scan[m[8]:m[9]]
		}
		end := len(scan)
		if i := strings.IndexAny(scan[m[1]:], "。；"); i >= 0 {
			end = m[1] + i
		}
		after := scan[m[1]:end]
		tied := who == "" || who == "自身" || who == "自己" // 扣目标的层数引擎做不了
		core := stateCore(name)
		if core == "" {
			tied = false // 这一行的状态没有名字，判不了
		} else if at := strings.Index(after, core); at < 0 || // 这一句里状态名在消耗的后头才是这一行的
			costExtraRe.MatchString(after[max(at-14, 0):min(at+len(core)+12, len(after))]) {
			tied = false // 消耗与状态名之间（名字前后一小段）夹着别的效果的话
		}
		if strings.Contains(scan[max(m[0]-15, 0):m[0]], "每次出招") { // 「每次出招将消耗 N 层 X」是整招的消耗
			tied = who == "" || who == "自身" || who == "自己"
		}
		if !tied {
			if named { // 点了名的：这一处消耗说的是别的效果，从依据里抹掉（不当这一行的条件）
				b.WriteString(scan[last:m[0]])
				last = cut(m)
			}
			continue // 没点名的判不了：不动，下面的闸照旧关
		}
		id, ok := g.stateByName(skill, state)
		if !ok {
			g.noteUnresolved(state)
			continue // 留着让下面的闸关
		}
		if cost != "" {
			continue // 一行只记一处消耗（Trigger.Cost 是一列）；多出来的留着让下面的闸关
		}
		{
			layers := ":all"
			if n != "全部" && n != "所有" { // 「N 层」
				layers = ":" + strconv.Itoa(cnNum(n[:len(n)-len("层")]))
			}
			cost = id + layers
			b.WriteString(scan[last:m[0]])
			last = cut(m)
		}
	}
	if last == 0 {
		return scan, cost
	}
	b.WriteString(scan[last:])
	return b.String(), cost
}

// cnNum 「10」「一」「两」「十二」→ 整数（招式没有上百层的）。
func cnNum(s string) int {
	s = strings.ReplaceAll(s, " ", "") // 「3 层」数字与「层」之间带空格的
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	digits := map[rune]int{'一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	n, cur := 0, 0
	for _, r := range s {
		if r == '十' {
			if cur == 0 {
				cur = 1
			}
			n += cur * 10
			cur = 0
			continue
		}
		cur = digits[r]
	}
	return n + cur
}

// ---- 状态名是别的招式的名字（2026-12-21）----
//
// 同名状态是按号找的（buf_<招式> 与数字尾缀的族）。号挂错的时候：本招的名字和描述都没提它，它的名字却是别的招式的
// 名字（buf_CS_jh_myjf02 叫「魅影幢幢」，是 CS_jh_myjf07；敛影逃形的描述里没有它）。按名字归位：
//
//   - 本招（敛影逃形）的这一行关着写明（otherOwners，sameNameRow）；
//   - 那一招（魅影幢幢）的族里没有它的补进来，照那一招的描述过闸（displacedStates，configRows）。补的几个说明
//     要相同（同一个状态的几档），各不相同的（随机给一个的）不补。

// skillLabel 招式的名字（文案表里 CS_xxx=名 的行，键小写）。变体（_sky / _hide / _npc）自己没有的用本招的。
func (g *gen) skillLabel(skill string) string {
	for _, id := range skillTextIDs(skill) {
		if name := g.skillNames[id]; name != "" {
			return name
		}
	}
	return ""
}

// skillBase 招式号小写、去掉变体后缀（CS_jh_myjf07_hide → cs_jh_myjf07）。
func skillBase(skill string) string {
	ids := skillTextIDs(skill)
	return ids[len(ids)-1]
}

// skillSet 同一套路：skillBase 从第一个数字起截掉（cs_jh_myjf07 → cs_jh_myjf）。同名的招式有几套的时候先认同一套的。
func skillSet(skill string) string {
	base := skillBase(skill)
	if i := strings.IndexAny(base, "0123456789"); i >= 0 {
		return base[:i]
	}
	return base
}

// bySkillNameIndex 招式名 → 招式号（变体并入本招，留原样的大小写；字典序；首次用时建）。
func (g *gen) bySkillNameIndex() map[string][]string {
	if g.bySkillName == nil {
		g.bySkillName = map[string][]string{}
		seen := map[string]bool{}
		for id, name := range g.skillNames {
			if base := skillBase(id); !seen[name+"|"+base] {
				seen[name+"|"+base] = true
				g.bySkillName[name] = append(g.bySkillName[name], id)
			}
		}
		for name, ids := range g.bySkillName {
			sort.Strings(ids)
			g.bySkillName[name] = ids
		}
	}
	return g.bySkillName
}

// genericStateNameRe 控制 / 负面的通名（减速、昏迷、持续伤害…）：同名的「招式」是占位的通用技能，状态叫这个不是哪一招给的。
var genericStateNameRe = regexp.MustCompile(`减速|定身|封招|眩晕|昏迷|中毒|流血|撕裂|束缚|缴械|灼烧|烧伤|冰冻|麻痹|沉默|虚弱|破甲|碎甲|迟钝|迟缓|` +
	`缠身|冰封|霜冻|致盲|失明|击退|击倒|击飞|伤害|无敌|霸体|护体|隐身|吸血|反弹`)

// otherOwners 状态的名字是别的招式的名字、本招的名字和描述都没提它 → 那些招式（all：同一套的在前）与认得出的那一招
// （owner：与本招同一套里唯一的，再是唯一的那一招；认不出 ""）。三种不动：名字是通名（genericStateNameRe）；本招的名字或
// 描述里有它；那一招的族里有叫本招名字的状态（飘忽若神 / 小径轻荫的两个状态名字互换了——号是对的，效果对得上）。
func (g *gen) otherOwners(skill, buffID, plain string) (owner string, all []string) {
	name := g.names[buffID]
	if name == "" || genericStateNameRe.MatchString(name) || strings.Contains(g.skillLabel(skill), name) || strings.Contains(plain, name) {
		return "", nil
	}
	mine, label := skillBase(skill), g.skillLabel(skill)
	swappedWith := map[string]bool{} // 叫本招名字的状态，号指的是哪一招
	for _, member := range g.byName[label] {
		if owner, ok := strings.CutPrefix(member, "buf_"); ok {
			swappedWith[skillBase(owner)] = true
		}
	}
	var same, other []string
	for _, id := range g.bySkillNameIndex()[name] {
		base := skillBase(id)
		if base == mine {
			continue
		}
		if swappedWith[base] {
			return "", nil // 名字互换：那一招的状态叫的是本招的名字
		}
		if skillSet(base) == skillSet(skill) {
			same = append(same, base)
		} else {
			other = append(other, base)
		}
	}
	switch {
	case len(same) == 1:
		owner = same[0]
	case len(same) == 0 && len(other) == 1:
		owner = other[0]
	}
	return owner, append(append([]string{}, same...), other...)
}

// inFamily 状态在这一招按号找的族里（buf_<招式> 与数字尾缀的后续状态）；补进来的不在。
func (g *gen) inFamily(skill, buffID string) bool {
	for _, id := range g.sameNameIDs(skill) {
		if id == buffID {
			return true
		}
	}
	return false
}

// sharedNumber 状态自己的说明里带单位的数（40% / 60点 / 2秒）招式描述里也有：描述写的就是它的效果——状态叫的是别的招式的
// 名字也是本招给的（wx_jy 一族借的是别的套路的状态：摄魂荡魄的 buf_wx_jy_tmzh02 叫「猛虎跳槽」，效果「状态结束受到60点
// 伤害」正是它描述里的「8秒后受到60点伤害」；追风断天的「减速40%」之于「降低移动速度40%」）。
func sharedNumber(effect, plain string) bool {
	plain = strings.ReplaceAll(plain, " ", "")
	for _, n := range numberTokens.FindAllString(effect, -1) {
		if strings.Contains(plain, strings.ReplaceAll(n, " ", "")) {
			return true
		}
	}
	return false
}

var numberTokens = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?\s*(?:[%％]|点|秒)`)

// stateDescAll 状态各层自己的说明（去掉名字）并在一起：带单位的数逐层变（追风断天的减速 40% / 45%）。
func (g *gen) stateDescAll(buffID string) string {
	per := g.descs[buffID]
	levels := make([]int, 0, len(per))
	for level := range per {
		levels = append(levels, level)
	}
	sort.Ints(levels)
	var sb strings.Builder
	for _, level := range levels {
		sb.WriteString(strings.ReplaceAll(oneLine(skilldesc.Normalize(per[level])), stateName(g.names[buffID]), ""))
		sb.WriteString("\n")
	}
	return sb.String()
}

// effectKey 状态自己的说明去掉名字（原样、去掉间隔号的都去）与数字：只剩个名字的（野球拳·壹——描述里就写了这三个字
// 加个间隔号）算空。descKey 去不掉带间隔号的名字，这里不用它。
func (g *gen) effectKey(buffID string) string {
	text := oneLine(skilldesc.Normalize(firstDesc(g.descs[buffID])))
	if name := g.names[buffID]; name != "" {
		text = strings.NewReplacer(name, "", stateName(name), "").Replace(text)
	}
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '%' || r == '.' || r == ' ' || r == '％' {
			return -1
		}
		return r
	}, text)
}

// displacedStates 本招的名字命名的状态挂在了别的招式的号下（have＝本招的族里已有的不算）：号指的那一招的名字和
// 描述都没提它的，是本招给的 → 补进本招的族。补的几个说明要相同（同一个状态的几档）；本招自己的根说明不同的只补
// 第一个。说明是空的（只有个名字）不补。
func (g *gen) displacedStates(skill string, have []string) []string {
	label := g.skillLabel(skill)
	if label == "" {
		return nil
	}
	mine, root := skillBase(skill), "buf_"+skill
	owned := map[string]bool{}
	for _, id := range have {
		owned[id] = true
	}
	var out []string
	for _, id := range g.byName[label] {
		owner, ok := strings.CutPrefix(id, "buf_")
		if !ok || owned[id] || skillBase(owner) == mine {
			continue
		}
		if g.skillLabel(owner) == "" { // 号上没有招式的名字（挂在族里后继号的 _01 下）：去掉数字尾缀再认
			if m := numTailRe.FindStringSubmatch(owner); m != nil {
				owner = m[1]
			}
		}
		if g.skillLabel(owner) == "" {
			continue
		}
		if owner, _ := g.otherOwners(owner, id, skilldesc.Normalize(g.skillText(owner, 1))); owner != "" && owner == mine {
			out = append(out, id)
		}
	}
	key := ""
	for i, id := range out {
		if k := g.effectKey(id); k == "" || i > 0 && k != key {
			return nil // 说明是空的 / 各不相同：不是同一个状态的几档，是随机给一个的
		} else {
			key = k
		}
	}
	if len(out) > 1 && owned[root] && g.effectKey(root) != key {
		out = out[:1] // 本招自己的根是另一种状态：补的这几个里只有第一个当根
	}
	return out
}
