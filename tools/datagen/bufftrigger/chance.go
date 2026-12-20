package bufftrigger

// chance.go 描述里只写了几率词、没给数值的行：按档取配置表 ini/Skill/Buff_Trigger_Chance.xml 的百分比
// （2026-12-20 用户定的起步值：有概率 10%、大概率 50%、极大概率 70%）。档是解析器分的
// （skilldesc.ChanceWord*），数值只在配置里；改了配置要重跑生成器——百分比写进产物的 Chance 列。
// 配置表缺席用起步值；写坏了报错不出产物。

import (
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

// ChanceFile 几率词配置表（相对数据根的 ini/Skill）。
const ChanceFile = "Buff_Trigger_Chance.xml"

// chanceDefault 起步值（配置表缺席、或表里没写这一档时用）。
var chanceDefault = map[int]int{
	skilldesc.ChanceWordLow:  10,
	skilldesc.ChanceWordMid:  50,
	skilldesc.ChanceWordHigh: 70,
}

// chanceWords 配置表读出来的档 → 百分比（Run 里装；单测没装就是空的，走起步值）。
var chanceWords = map[int]int{}

type chanceTable struct {
	Rows []struct {
		Grade  string `xml:"Grade,attr"`
		Chance int    `xml:"Chance,attr"`
	} `xml:"Property"`
}

// loadChanceWords 读几率词配置表：Grade 写档名（有概率 / 大概率 / 极大概率 / 极低概率），Chance 是百分比。
// 文件缺席返回空表（起步值）；档名不认、百分比不在 1–100 报错。「极低概率」没有起步值——表里不写就没数
// （chanceOfGrade 的 ok=false），这种行关着。
func loadChanceWords(data string) (map[int]int, error) {
	raw, err := os.ReadFile(filepath.Join(data, "ini", "Skill", ChanceFile))
	if err != nil {
		if os.IsNotExist(err) {
			return map[int]int{}, nil
		}
		return nil, err
	}
	var table chanceTable
	if err := xml.Unmarshal(raw, &table); err != nil {
		return nil, fmt.Errorf("%s: %w", ChanceFile, err)
	}
	out := map[int]int{}
	for _, r := range table.Rows {
		grade := skilldesc.ChanceWordGrade(r.Grade)
		if grade == 100 {
			return nil, fmt.Errorf("%s: 档名不认：%q（有概率 / 大概率 / 极大概率 / 极低概率）", ChanceFile, r.Grade)
		}
		if r.Chance < 1 || r.Chance > 100 {
			return nil, fmt.Errorf("%s: %s 的百分比要在 1–100：%d", ChanceFile, r.Grade, r.Chance)
		}
		out[grade] = r.Chance
	}
	return out, nil
}

// chanceOfGrade 几率词的档 → 百分比（配置表里的；没写的档用起步值）。ok=false 是配置表和起步值里都没有这一档
// （「极低概率」）：调用方把这种行关着，等人往配置表里加一档。
func chanceOfGrade(grade int) (int, bool) {
	if n, ok := chanceWords[grade]; ok {
		return n, true
	}
	n, ok := chanceDefault[grade]
	return n, ok
}

// chanceGradeName 档的名字（关行原因里用）。
func chanceGradeName(grade int) string {
	switch grade {
	case skilldesc.ChanceWordVeryLow:
		return "极低概率"
	case skilldesc.ChanceWordMid:
		return "大概率"
	case skilldesc.ChanceWordHigh:
		return "极大概率"
	}
	return "有概率"
}

// whyChanceNoGrade 描述里的几率档在配置表里没有的关行原因（后面带括号里的档名）。
const whyChanceNoGrade = "几率档配置表里没有这一档"

// dropWhyPart 关行原因里去掉一段（原因按「；」分段）。
func dropWhyPart(why, part string) string {
	var kept []string
	for _, seg := range strings.Split(why, "；") {
		if seg != part && seg != "" {
			kept = append(kept, seg)
		}
	}
	return strings.Join(kept, "；")
}

// chanceWhy 解析器给「提了几率没给数值」的行加的那一段原因（skilldesc.finalize）；数值从配置表
// 取到了就不用它。
const chanceWhy = "几率没给数值"

// attrChanceRe 说的是属性的几率短语：「被暴击几率提高5%」「暴击几率增加」（名词＋几率，后面可带提高 / 降低）；
// 「几率降低50%」（名词省了、后面直接是数）。只认这两样——「有几率提高自身30%所有招式伤害」「有几率使目标闪避
// 几率降低50%」的几率词后面是动作、是触发几率（后者效果里另带着一个属性几率，摘掉它还剩「有几率」）。
var attrChanceRe = regexp.MustCompile(`(?:暴击|被暴击|闪避|命中|招架|格挡|失败|反噬|掉落|免疫)(?:的)?(?:几率|概率)(?:提高|提升|增加|降低|减少|下降|增大)?` +
	`|(?:几率|概率)(?:提高|提升|增加|降低|减少|下降)\s*[0-9一二三四五六七八九十百]`)

// chanceProc 一段文字里有没有触发几率（把属性几率短语摘掉以后还剩几率词的才有）。
func chanceProc(text string) bool {
	return chanceWordRe.MatchString(attrChanceRe.ReplaceAllString(text, ""))
}

// chanceEffectRe / parenChanceRe 几率词说的是挂上去的那个状态自己的效果、不是这一行的触发几率（同名状态行）：
// 括注里的（「加“花袭”状态（眼花缭乱，下次攻击有较大几率被闪避）和“花香”」）；几率词后面跟着落在持有者自己
// 身上的被动结果的（「使其使用招式有几率被反噬」「有很大几率跌倒」）。触发几率的写法几率词后面是「使 / 给 /
// 获得 / 进入 …」。
var (
	parenChanceRe  = regexp.MustCompile(`[（(][^（）()]{0,80}(?:几率|概率|机会|有可能)[^（）()]*[）)]`)
	chanceEffectRe = regexp.MustCompile(`(?:几率|概率|机会)[^，。；、（）()]{0,6}(?:被闪避|被反噬|被打断|被招架|被格挡|跌倒|摔倒|坠落|失手)`)
)

// failChanceRe 「(有20%失败几率)」是这一招自己的失败几率：这一行的触发几率是 100−N（failComplement）。它写在括注里，
// 得先于上面「括注里的几率是状态自己的效果」那一条认——不然被抹掉，这一行空开着（v1.13 重出后读出来的：焚花烬草 2–4 档
// 并进了 1 档那一行、不带几率）。
var failChanceRe = regexp.MustCompile(`(\d{1,3})\s*[%％]\s*的?\s*失败(?:的)?(?:几率|概率|率)`)

// failComplement 依据里的失败几率 → 触发几率（100−N）。没有这种写法的 ok=false；有、但写不成一个数的 why 写明原因。
func failComplement(text string) (chance int, why string, ok bool) {
	nums := failChanceRe.FindAllStringSubmatch(text, -1)
	if len(nums) == 0 {
		return 0, "", false
	}
	if len(nums) > 1 && nums[0][1] != nums[1][1] {
		return 0, whySameChance2, true
	}
	n, _ := strconv.Atoi(nums[0][1])
	if n > 99 {
		return 0, whySameChance + "（失败几率 " + nums[0][1] + "% 写不成触发几率）", true
	}
	return 100 - n, "", true
}

// whyChanceAttr 同名状态行里几率是属性的那种的关行原因。
const whyChanceAttr = "几率说的是属性（被暴击 / 闪避几率这类），不是触发的几率"
