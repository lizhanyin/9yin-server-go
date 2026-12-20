package bufftrigger

// extconds.go 同名状态行里 v1.8 引擎认得了的条件（2026-12-19，设计书 §十四）：状态的有无与层数、
// 「当 / 若」起头的条件句、禁地、背后、对方的姿态与受控、血量阈值、招式的节拍。
//
// 两处入口都在 bufftrigger.go 的闸里：takeNamedConds 先摘「（不）存在“X”」（这里），takeConds 再摘
// condTakesExt 的几类。摘下来的记成行上的 Cond；摘不掉的照旧让 sameConds 关。
//
// 尺子（沿用 v1.7 的「条件系在这一行的状态上」）：
//   - 点了名的行（招式描述里引号写着要挂的状态名）：条件要写在同一句里、中间不隔别的条件话头（condTie）；
//   - 禁地、背后两类没点名的行也摘（说的是这一招整个的场合）；姿态、受控、血量、节拍几类没点名的行不摘——
//     那些句子说的多是别的效果（「最后一击可击飞目标」「可以将处在倒地状态的敌人击飞」是不是这一行的
//     条件，没点名说不准），留着让闸关。

import (
	"regexp"
	"sort"
	"strings"

	tables "github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
)

// 状态存在句的各段。主语写了自身 / 对方的直接认；没写主语的要带「当 / 若 / 如果 / 一旦」起头（主语是出招的人）。
const (
	stHead  = `(?:当|若|如果|一旦)`
	stSelf  = `(?:自身|自己|本人)`
	stOther = `(?:当前目标|目标|敌人|敌方|对方|其)`
	// 主语和动词之间可以夹着「未招架且」这种认得了的别的条件（招架的词摘的时候另记成条件）。
	stUnparriedWord = "未招架"
	stMid           = `(?:自身|身上|当前|已|已经|仍|亦|同时|且|并|未招架且|未招架并|未及时招架且|未格挡且)?`
	stNeg           = `(?:不|未|没(?:有)?)`
	stVerb          = `(?:存在|处于|带有|身带|拥有|存有|身中|身受|染上|有)`
	// 名字后头：状态 / 效果、影响、所扰。
	stSuffix = `(?:状态|效果)?(?:的)?(?:影响|所扰)?`
	stName   = `[“‘"『]([^”’"』]{1,16})[”’"』]`
	stNum    = `([0-9一二两三四五六七八九十]{1,3})`

	// 自身：写了主语的直接认，没写主语的要带「当 / 若 / 如果 / 一旦」起头（主语是出招的人）；
	// 对方：主语一定要写（目标 / 敌人 / 对方 / 其），起头的「当 / 若」可有可无。
	stSubjSelf  = `(?:(?:` + stHead + `)(?:` + stSelf + `)?|` + stSelf + `)`
	stSubjOther = `(?:` + stHead + `)?` + stOther
)

var (
	// 「自身存在“X”」「当敌人不存在“X”时」：有没有（否定是 nbuff: / ntbuff:）。第 1 组否定、第 2 组名字。
	selfPlainRe  = regexp.MustCompile(stSubjSelf + stMid + `(` + stNeg + `)?` + stVerb + stName + stSuffix + `(?:时|后)?`)
	otherPlainRe = regexp.MustCompile(stSubjOther + stMid + `(` + stNeg + `)?` + stVerb + stName + stSuffix + `(?:时|后)?`)
	// 「存在5层及以上“九思”状态」：层数在前。第 1 组层数、第 2 组名字。
	selfLayersRe  = regexp.MustCompile(stSubjSelf + stMid + stVerb + `\s*` + stNum + `\s*层(?:及|或)?(?:以上)?\s*` + stName + stSuffix + ``)
	otherLayersRe = regexp.MustCompile(stSubjOther + stMid + stVerb + `\s*` + stNum + `\s*层(?:及|或)?(?:以上)?\s*` + stName + stSuffix + ``)
	// 「“咒”已叠加至5层及以上」：层数在后。第 1 组名字、第 2 组层数。
	// 层数在后：写了主语的不用动词（「若其自身“咒”已叠加至5层」）；没写主语的要有「当 / 若」起头和动词。
	selfAfterRe  = regexp.MustCompile(`(?:(?:` + stHead + `)?` + stSelf + stMid + stVerb + `?|` + stHead + stMid + stVerb + `)` + stName + stSuffix + `(?:已|已经)?(?:叠加|叠至|叠加至|累积)?(?:至|到|达|达到|为)?\s*` + stNum + `\s*层(?:及|或)?(?:以上)?`)
	otherAfterRe = regexp.MustCompile(`(?:` + stHead + `)?` + stOther + stMid + stVerb + `?` + stName + stSuffix + `(?:已|已经)?(?:叠加|叠至|叠加至|累积)?(?:至|到|达|达到|为)?\s*` + stNum + `\s*层(?:及|或)?(?:以上)?`)
	// v1.13：「若敌人已经“气血混乱”」没有动词的（第 1 组名字）；「若目标未招架且存在3层浮天」层数在前、名字没加引号
	// （第 1 组层数、第 2 组名字、第 3 组名字后头那个连词 / 标点，摘的时候留回去）。
	selfAlreadyRe     = regexp.MustCompile(`(?:` + stHead + `)?` + stSelf + stMid + `(?:已经|已)` + stName + stSuffix)
	otherAlreadyRe    = regexp.MustCompile(`(?:` + stHead + `)?` + stOther + stMid + `(?:已经|已)` + stName + stSuffix)
	selfLayersBareRe  = regexp.MustCompile(stSubjSelf + stMid + stVerb + `\s*` + stNum + `\s*层(?:及|或)?(?:以上)?\s*([^，。；“”‘’"『』（）()：\s]{1,8}?)(?:状态|效果)?(时|并|会|可|则|，|：|$)`)
	otherLayersBareRe = regexp.MustCompile(stSubjOther + stMid + stVerb + `\s*` + stNum + `\s*层(?:及|或)?(?:以上)?\s*([^，。；“”‘’"『』（）()：\s]{1,8}?)(?:状态|效果)?(时|并|会|可|则|，|：|$)`)
	// 没加引号的：「当敌人存在灼伤时」「若自身存在青莲剑意，」——名字后头要紧跟状态 / 效果或一个连词、标点、句尾
	// （第 2 组，摘的时候留回去）。第 1 组名字。
	selfBareRe  = regexp.MustCompile(`(?:` + stHead + `)(?:` + stSelf + `)?` + stMid + stVerb + `([^，。；、“”‘’"『』（）()：\s]{1,8}?)(?:状态|效果)?(?:影响|所扰)?(时|并|会|可|则|，|：|$)`)
	otherBareRe = regexp.MustCompile(`(?:` + stHead + `)?` + stOther + stMid + stVerb + `([^，。；、“”‘’"『』（）()：\s]{1,8}?)(?:状态|效果)?(?:影响|所扰)?(时|并|会|可|则|，|：|$)`)
)

// altAfter 「…存在“X”状态」后头跟着「，改为昏迷」的：条件成立时换出来的是别的效果（第 1 / 2 组是换出来那一个的名字）；
// 不是这么写的返回空串。
var altAfterRe = regexp.MustCompile(`^[，,：:\s]*(?:则|即)?[，,：:\s]*(?:改为|改成|换成|变更为|变为)(?:“([^”]{1,16})”|([^，。；、“”]{1,8}))`)

func altAfter(rest string) string {
	m := altAfterRe.FindStringSubmatch(rest)
	if m == nil {
		return ""
	}
	if m[1] != "" {
		return m[1]
	}
	return m[2]
}

// takeStateConds 依据里「自身 / 对方（不）存在“X”」「N 层及以上」的小段：名字对得上唯一状态号、不是这一行自己
// 要挂的状态、又管得到这一行要挂的状态的摘掉、记成 buff: / tbuff: / nbuff: / ntbuff: / buffn: / tbuffn:。
// mixed：没点名的行、认下的小段分在两句里的——一个都没摘，调用方后面的几步（v1.7 的那几个正则）也不要走。
func (g *gen) takeStateConds(skill, scan, self string, conds []string, tie condTie) (left string, out []string, mixed bool) {
	// cond 给条件的前缀、tail 是状态号后头还要接的（层数）、keep 是摘的时候要留回去的字。
	type step struct {
		re   *regexp.Regexp
		cond func(scan string, m []int) (prefix, name, tail, keep string)
	}
	// 有没有：第 1 组是否定。
	plain := func(yes, no string) func(string, []int) (string, string, string, string) {
		return func(scan string, m []int) (string, string, string, string) {
			if m[2] >= 0 {
				return no, scan[m[4]:m[5]], "", ""
			}
			return yes, scan[m[4]:m[5]], "", ""
		}
	}
	// 层数：nameFirst 时第 1 组是名字、第 2 组是层数，反过来层数在前。
	layers := func(prefix string, nameFirst bool) func(string, []int) (string, string, string, string) {
		return func(scan string, m []int) (string, string, string, string) {
			n, name := scan[m[2]:m[3]], scan[m[4]:m[5]]
			if nameFirst {
				n, name = scan[m[4]:m[5]], scan[m[2]:m[3]]
			}
			return prefix, name, ":" + n, ""
		}
	}
	// 没加引号的：第 1 组名字、第 2 组是名字后头那个连词 / 标点（留回去）。
	bare := func(prefix string) func(string, []int) (string, string, string, string) {
		return func(scan string, m []int) (string, string, string, string) {
			return prefix, scan[m[2]:m[3]], "", scan[m[4]:m[5]]
		}
	}
	// 对方的先摘：「其自身 / 目标自身」的主语是对方，「自身」两个字不能单独起头。
	// 「已经“X”」：第 1 组名字（没有否定组）。
	already := func(prefix string) func(string, []int) (string, string, string, string) {
		return func(scan string, m []int) (string, string, string, string) {
			return prefix, scan[m[2]:m[3]], "", ""
		}
	}
	// 层数在前、名字没加引号：第 1 组层数、第 2 组名字、第 3 组留回去。
	layersBare := func(prefix string) func(string, []int) (string, string, string, string) {
		return func(scan string, m []int) (string, string, string, string) {
			return prefix, scan[m[4]:m[5]], ":" + scan[m[2]:m[3]], scan[m[6]:m[7]]
		}
	}
	steps := []step{
		{otherLayersRe, layers(tables.CondTargetBuffN, false)}, {selfLayersRe, layers(tables.CondBuffN, false)},
		{otherAfterRe, layers(tables.CondTargetBuffN, true)}, {selfAfterRe, layers(tables.CondBuffN, true)},
		{otherPlainRe, plain(tables.CondTargetBuff, tables.CondNoTargetBuff)}, {selfPlainRe, plain(tables.CondBuff, tables.CondNoBuff)},
		{otherBareRe, bare(tables.CondTargetBuff)}, {selfBareRe, bare(tables.CondBuff)},
		{otherAlreadyRe, already(tables.CondTargetBuff)}, {selfAlreadyRe, already(tables.CondBuff)},
		{otherLayersBareRe, layersBare(tables.CondTargetBuffN)}, {selfLayersBareRe, layersBare(tables.CondBuffN)},
	}
	// 先把各步认下的小段按原依据上的位置收起来，再一起摘。
	type hit struct {
		a, b       int
		cond, keep string
	}
	var hits []hit
	bad := map[string][][2]int{} // 这一段依据里对不上的名字 → 各在哪一处
	for _, s := range steps {
		for _, m := range s.re.FindAllStringSubmatchIndex(scan, -1) {
			prefix, name, tail, keep := s.cond(scan, m)
			id, ok := g.stateByName(skill, name)
			if !ok {
				if !notNameRe.MatchString(name) { // 「无法招架」这种否定开头的是条件的话、不是名字
					bad[name] = append(bad[name], [2]int{m[0], m[1]})
				}
			}
			// v1.13：「若目标存在“X”状态，改为昏迷」——X 在时挂的是换出来的那一个效果；这一行是被换掉的，要在 X 不在时才挂。
			if alt := altAfter(scan[m[1]:]); alt != "" {
				if other, ok := g.stateByName(skill, alt); !ok || other != self {
					switch prefix {
					case tables.CondTargetBuff:
						prefix = tables.CondNoTargetBuff
					case tables.CondBuff:
						prefix = tables.CondNoBuff
					default:
						continue // 「不到 N 层」没有写法：不摘，让下面的闸关
					}
				}
			}
			if !ok || id == self || stateMagRe.MatchString(clauseAround(scan, m[0], m[1], 1)) || !tie.ok(scan, m[0], m[1]) {
				continue
			}
			cond := prefix + id + tail
			// 小段里夹着的招架条件一并记上（「若目标未招架且存在“X”」：未招架那几个字跟着摘走了）。
			if strings.Contains(scan[m[0]:m[1]], stUnparriedWord) {
				cond += "," + tables.CondUnparried
			}
			hits = append(hits, hit{m[0], m[1], cond, keep})
		}
	}
	// 起点靠前的在前、同起点长的在前；跟已收下的重叠的不要（「其自身“X”」起头在「其」的那一段先收，
	// 「“X”已叠加至N层」的前半截那个「存在“X”」也收不了）。
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].a != hits[j].a {
			return hits[i].a < hits[j].a
		}
		return hits[i].b > hits[j].b
	})
	var kept []hit
	for _, h := range hits {
		if n := len(kept); n > 0 && h.a < kept[n-1].b {
			continue
		}
		kept = append(kept, h)
	}
	// 没点名的行依据是全文：小段要都在同一句里。两句里各有一个「存在“X”」说的是两个效果
	// （「…若不存在“流照”则添加；若存在3层“流照”则昏迷」），并到一行上就是互相打架的条件——一个都不摘。
	if !tie.named && len(kept) > 1 {
		sentence := func(a int) int {
			return strings.Count(scan[:a], "。") + strings.Count(scan[:a], "；") + strings.Count(scan[:a], ";") + strings.Count(scan[:a], "\n")
		}
		for _, h := range kept[1:] {
			if sentence(h.a) != sentence(kept[0].a) {
				return scan, conds, true
			}
		}
	}
	noted := map[string]bool{}
	for name, spans := range bad { // 这一处别的写法对上了的（「存在3层九思」被当成名字「3层九思」）不算对不上
		for _, span := range spans {
			covered := false
			for _, h := range kept {
				covered = covered || h.a <= span[0] && span[1] <= h.b
			}
			if !covered && !noted[name] {
				noted[name] = true
				g.noteUnresolved(name)
			}
		}
	}
	var b strings.Builder
	last := 0
	for _, h := range kept {
		b.WriteString(scan[last:h.a])
		b.WriteString(h.keep)
		conds = append(conds, h.cond)
		last = h.b
	}
	if len(kept) > 0 {
		b.WriteString(scan[last:])
		scan = b.String()
	}
	return scan, conds, false
}

// condTakesExt v1.8 的 condTake（takeConds 一并走）。namedOnly 的只摘点了名的行。
var condTakesExt = []condTake{
	// 禁地：「处于禁地中时，出招后使自身…」。没点名的行要同一句里写到这一行的状态名才摘（「处于禁地中时，可将
	// 周围敌方聚拢并击晕。同时招式变幻」说的不是醉赋这一份）。
	{cond: tables.CondClone, nameNear: true, re: regexp.MustCompile(`(?:处于|在)(?:江湖)?(?:禁地|副本)(?:中|里|内)?(?:玩法)?(?:中|里|内)?时?`)},
	// v1.13：「此招式只能在禁地中使用」是整招的场合（没点名的行也摘）：这一招的哪一份效果都只在禁地里。
	{cond: tables.CondClone, re: regexp.MustCompile(`(?:只能|仅能|仅可|只可)(?:在)?(?:江湖)?(?:禁地|副本)(?:中|里|内)?(?:玩法)?(?:中|里|内)?(?:使用|施展|释放)(?:此?招式)?|(?:此|本)招式(?:只能|仅能)(?:在)?(?:江湖)?(?:禁地|副本)(?:中|里|内)?(?:使用|施展|释放)`)},
	// 背后：「在 / 从目标背后」施展、攻击。
	{cond: tables.CondBack, re: regexp.MustCompile(`(?:在|从|处于|位于|到)(?:了)?(?:目标|敌人|敌方|对方|其)(?:的)?(?:背后|身后|背面)`)},
	// 对方的姿态：「被击倒 / 被击落的敌人」「被击飞的敌人」。
	{cond: tables.CondTargetDown, re: regexp.MustCompile(`被(?:击倒|击落|震倒|摔倒)(?:状态)?(?:的)?(?:目标|敌人)`), namedOnly: true},
	{cond: tables.CondTargetCtrl + "launch", re: regexp.MustCompile(`被(?:击飞|挑飞|抛飞)(?:状态)?(?:的)?(?:目标|敌人)`), namedOnly: true},
	// 对方受控在身：「处于定身 / 眩晕…状态的敌人」。
	{cond: tables.CondTargetCtrl + "root", re: regexp.MustCompile(`(?:处于|被|已被)(?:定身|束缚)(?:状态)?(?:的)?(?:目标|敌人)`), namedOnly: true},
	{cond: tables.CondTargetCtrl + "stun", re: regexp.MustCompile(`(?:处于|被|已被)(?:眩晕|昏迷|冰冻|冻结|击晕|麻痹)(?:状态)?(?:的)?(?:目标|敌人)`), namedOnly: true},
	// 对方无法招架：「若敌人处于无法招架状态」。
	{cond: tables.CondTargetNoParry, re: regexp.MustCompile(`(?:目标|敌人|敌方|对方)(?:处于|是)?(?:无法|不能|不可)(?:招架|格挡)(?:状态|中)?`), namedOnly: true},
	// 对方是男性：「目标为男性时，最后一击使其进入“蛋疼”」（引擎 tmale：只认玩家的建号性别）。
	{cond: tables.CondTargetMale, re: regexp.MustCompile(`(?:目标|敌人|敌方|对方)(?:当前)?(?:为|是)男性(?:时|的)?`), namedOnly: true},
	// 血量阈值：自己的落 hp<N（v1.4 的条件），对方的落 thp< / thp>。
	{cond: tables.CondHPBelow, re: regexp.MustCompile(`(?:当)?(?:自身|自己)(?:当前)?(?:血量|气血|生命值)(?:百分比)?(?:低于|不足|少于)\s*([0-9]{1,3})\s*[%％]?(?:时)?`),
		mk: func(sub []string) string { return tables.CondHPBelow + sub[1] }, namedOnly: true},
	{cond: tables.CondTargetHPBelow, re: regexp.MustCompile(`(?:目标|敌人|敌方|对方)(?:当前|的)?(?:血量|气血|生命值)(?:百分比)?(?:低于|不足|少于|不高于)\s*([0-9]{1,3})\s*[%％]?`),
		mk: func(sub []string) string { return tables.CondTargetHPBelow + sub[1] }, namedOnly: true},
	{cond: tables.CondTargetHPAbove, re: regexp.MustCompile(`(?:目标|敌人|敌方|对方)(?:当前|的)?(?:血量|气血|生命值)(?:百分比)?(?:高于|超过|不低于)\s*([0-9]{1,3})\s*[%％]?`),
		mk: func(sub []string) string { return tables.CondTargetHPAbove + sub[1] }, namedOnly: true},
	// 招式的节拍：「最后一击命中…时」「第一击…时」「再次施展时」。
	{cond: tables.CondLastHit, re: regexp.MustCompile(`最后(?:的)?一击`), namedOnly: true},
	{cond: tables.CondFirstHit, re: regexp.MustCompile(`第一击`), namedOnly: true},
	{cond: tables.CondRecast, re: regexp.MustCompile(`(?:当|若|如果|一旦)?再次(?:施展|使用)(?:本?招式)?(?:时|后)`), namedOnly: true},
}

// notNameRe 否定开头的不是状态名（「处于无法招架状态」被没加引号那一步当成名字「无法招架」）。
var notNameRe = regexp.MustCompile(`^(?:无法|不能|不可|不许|不得|未|没|不|非)`)

// 招架 / 暴击那几种条件留在依据里（行上的 Cond 由 sameNameGate 后头按词落），看「若」那一句还剩什么之前先抹掉。
var parryWordRe = regexp.MustCompile(`未招架|未格挡|没有招架|不招架|未及招架|未及时招架|未能及时招架|未能招架|来不及招架|未被招架|未被格挡|非招架|未处于招架|没招架|招架成功|格挡成功|招架住|被招架|妄图招架|招架之敌|暴击|会心`)

// debuffTimingRe 挂上去的状态自己什么时候发作（「8秒内目标受击时受到3点阴伤害」「受击时会承受额外12点伤害」）：
// 那是状态的行，不是挂不挂的条件——时 / 后后头写着受到 / 承受 / 额外的抹掉，闸不再按「对手动作才触发」关它。
var debuffTimingRe = regexp.MustCompile(`(?:被(?:击中|攻击)|受击|受到攻击|被攻击)[^，。；、]{0,14}(?:时|后|则)[^，。；]{0,16}?(?:受到|承受|额外|流失)`)

// ifLeftoverRe 「若 / 如果 …」这一句的条件摘完以后剩下的：主语、连接词、虚词。只剩这些＝这一句的条件都认下来了。
var ifLeftoverRe = regexp.MustCompile(`^(?:当|若|如果|一旦)?(?:击中目标|命中目标|成功命中)?(?:招式|技能|这一招)?(?:被)?(?:目标|敌人|敌方|对方|当前|其|自身|自己|本人|身上|且|并|和|或|仍|已|已经|同时|时|则|处于|状态|效果的?|\s|，)*$`)

// dropDebuffTiming sameNameGate 用：抹掉「受击时受到 / 承受 …」这种状态自己的发作时机。
func dropDebuffTiming(scan string) string {
	return debuffTimingRe.ReplaceAllString(scan, "")
}

// ifKnown 「若 / 如果 …，」这一句是不是只有认下来了的条件（摘完、抹掉招架 / 暴击的词以后只剩主语与虚词）。
func ifKnown(body string) bool {
	return ifLeftoverRe.MatchString(parryWordRe.ReplaceAllString(body, ""))
}
