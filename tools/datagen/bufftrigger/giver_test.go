package bufftrigger

// giver_test.go v1.13（2026-12-20）：给己方的挂法（allies:R / mates:R / aimed，其余在 samename_test.go 的
// TestSideKeywords）、要选目标的裁决（aimRuling）、「消耗 N 层」→ Cost。

import (
	"fmt"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

func TestTakeCost(t *testing.T) {
	g, defs := sameFixture(t)
	add := func(id, name string) {
		defs[id], g.known[id], g.names[id] = fakeBuff{life: 5000, visible: true}, true, name
		g.ids = append(g.ids, id)
	}
	add("buf_CS_t_xs", "邪气")
	add("buf_CS_t_hx", "胡旋")
	add("buf_CS_t_tb", "挑拨")
	add("buf_CS_t_sj", "山截海断")
	cases := []struct {
		scan, name string
		named      bool
		cost, left string
	}{
		// 系在这一行上：这一句里状态名在消耗的后头。
		{"对前方敌人造成伤害包；同时消耗自身1层“邪气”状态：使敌人定身2秒、祛除自身移动限制", "定身", true,
			"buf_CS_t_xs:1", "对前方敌人造成伤害包；同时：使敌人定身2秒、祛除自身移动限制"},
		{"同时消耗自身3 层“邪气”状态：使敌人定身2秒", "定身", false, "buf_CS_t_xs:3", "同时：使敌人定身2秒"}, // 数字与「层」之间带空格
		// 整招的消耗：每次出招将消耗。
		{"击破目标招架时定身2秒。每次出招将消耗一层“山截海断”状态", "定身", true, "buf_CS_t_sj:1", "击破目标招架时定身2秒。每次出招将"},
		{"每次出招将消耗全部“山截海断”状态", "定身", true, "buf_CS_t_sj:all", "每次出招将"},
		// 别的效果的消耗：不当这一行的条件，从依据里抹掉。
		{"对周围敌人造成伤害包并持续使未招架目标翩跹起舞；可消耗3层“胡旋”状态，使释放时为黄霸体状态", "翩跹起舞", true, "",
			"对周围敌人造成伤害包并持续使未招架目标翩跹起舞；，使释放时为黄霸体状态"},
		{"自身处于榴花妖状态时使用，可消耗一层榴花妖，使技能触发“情绕”的同时使目标封招1秒", "情绕", true, "",
			"自身处于榴花妖状态时使用，，使技能触发“情绕”的同时使目标封招1秒"},
		{"对目标造成伤害包，并消耗目标身上1层“挑拨”，限制其使用虚招；命中未招架目标使其定身2秒", "定身", true, "",
			"对目标造成伤害包，并，限制其使用虚招；命中未招架目标使其定身2秒"},
		{"并消耗目标身上1层“邪气”状态：使敌人定身2秒", "定身", true, "", "并：使敌人定身2秒"}, // 扣的是目标的层数：引擎做不了，不落 Cost
		// 状态名不在消耗的后头的（没点名）：不动，让下面的闸关；对不上状态号的也留着。
		{"最后一击时可以消耗1层“云海”，使未招架目标击退", "键位错乱", false, "", "最后一击时可以消耗1层“云海”，使未招架目标击退"},
		{"同时消耗自身1层“邪气”状态：使敌人定身2秒", "定身", false, "buf_CS_t_xs:1", "同时：使敌人定身2秒"},
		{"消耗自身1层“无此状态”，使敌人定身2秒", "定身", true, "", "消耗自身1层“无此状态”，使敌人定身2秒"},
	}
	for _, c := range cases {
		left, cost := g.takeCost("CS_t_g", c.scan, c.name, c.named)
		if cost != c.cost || left != c.left {
			t.Errorf("%q → Cost %q、依据 %q，应为 %q、%q", c.scan, cost, left, c.cost, c.left)
		}
	}
	for in, want := range map[string]int{"一": 1, "两": 2, "十": 10, "十二": 12, "3": 3, "3 ": 3} {
		if got := cnNum(in); got != want {
			t.Errorf("cnNum(%q) = %d，应为 %d", in, got, want)
		}
	}
}

// 整行走一遍：消耗系在这一行上的开着带 Cost；要选目标的裁决（aimRuling）落 aimed / self；没裁决的照旧关。
func TestGiverSameNameRow(t *testing.T) {
	g, defs := sameFixture(t)
	defs["buf_CS_t_dz"], g.known["buf_CS_t_dz"], g.names["buf_CS_t_dz"] = fakeBuff{life: 2000, visible: true, harm: true}, true, "定身" // 技能 CS_t_dz 的根
	defs["buf_CS_t_xs"], g.known["buf_CS_t_xs"], g.names["buf_CS_t_xs"] = fakeBuff{life: 10000, visible: true, overlay: 10}, true, "邪气"
	hit := skilldata.Definition{IsDamage: 1}
	g.skillDescs["cs_t_dz"] = map[int]string{1: "对前方敌人造成伤害包；同时消耗自身1层“邪气”状态：使敌人定身2秒、祛除自身移动限制"}
	row := g.sameNameRow("CS_t_dz", 1, hit, "buf_CS_t_dz", sameBuff(g, "buf_CS_t_dz"), false)
	if row.why != "" || row.target != "victim" || row.event != "hit" || row.cost != "buf_CS_t_xs:1" {
		t.Fatalf("消耗系在这一行上的 → 开着带 Cost: %+v", row)
	}
	g.skillDescs["cs_t_dz"] = map[int]string{1: "对前方敌人造成伤害包，并消耗目标身上1层“挑拨”，限制其使用虚招；命中未招架目标使其定身2秒"}
	row = g.sameNameRow("CS_t_dz", 1, hit, "buf_CS_t_dz", sameBuff(g, "buf_CS_t_dz"), false)
	if row.why != "" || row.cost != "" || row.cond != "unparried" {
		t.Fatalf("消耗目标身上的层数是别的效果的 → 不当条件、不带 Cost: %+v", row)
	}

	// 要选目标的非伤害技：裁决表里的开（aimed / self），不在表里的照旧关。
	aim := skilldata.Definition{TargetShape: skilldata.Shape{Kind: 1, Para2: 20}}
	for _, c := range [][]string{
		{"CS_sj_syxz06", "buf_CS_sj_syxz06", "通经活络", "蓄力招式，若蓄力成功：为目标（队友或自身）添加“通经活络”状态：每秒恢复一定气血，持续5秒", "aimed"},
		{"wx_gb_lhz04", "buf_wx_gb_lhz04", "易容", "增加状态，化装成目标对象的样子，消耗易容道具", "self"},
	} {
		id, buff, name, text, target := c[0], c[1], c[2], c[3], c[4]
		defs[buff], g.known[buff], g.names[buff] = fakeBuff{life: 5000, visible: true}, true, name
		g.skillDescs[strings.ToLower(id)] = map[int]string{1: text}
		row := g.sameNameRow(id, 1, aim, buff, sameBuff(g, buff), false)
		if row.why != "" || row.target != target || row.event != "cast" {
			t.Errorf("%s → 应开着、出招挂 %s: %+v", id, target, row)
		}
	}
	defs["buf_CS_t_n2"], g.known["buf_CS_t_n2"], g.names["buf_CS_t_n2"] = fakeBuff{life: 5000, visible: true}, true, "凝神"
	g.skillDescs["cs_t_n2"] = map[int]string{1: "施展后进入“凝神”状态"}
	if row := g.sameNameRow("CS_t_n2", 1, aim, "buf_CS_t_n2", sameBuff(g, "buf_CS_t_n2"), false); row.why != whySameNoHitAim {
		t.Fatalf("没裁决的要选目标的照旧关: %+v", row)
	}
}

// 「与队友一起」的那一行出两份：挂给选中的那一个人、自己也一份；没写一起的只有一份。
func TestWithTwin(t *testing.T) {
	plain := configRow{add: "buf_a", target: "aimed"}
	if got := withTwin(plain); len(got) != 1 || got[0].target != "aimed" {
		t.Fatalf("没有另一半的只出一份: %+v", got)
	}
	both := configRow{add: "buf_a", target: "aimed", also: "self", cond: "x"}
	got := withTwin(both)
	if len(got) != 2 || got[0].target != "aimed" || got[0].also != "self" || got[1].target != "self" || got[1].also != "" || got[1].cond != "x" || got[1].add != "buf_a" {
		t.Fatalf("写了「一起」的应出两份（选中的人、自己），条件 / 状态照带: %+v", got)
	}
}

// 状态名是别的招式的名字（buf_CS_t_m02 叫「魅影幢幢」＝CS_t_m07，同一套 cs_t_m；敛影逃形的名字和描述都没提它）：敛影逃形的这一行关着
// 写明；魅影幢幢的族里没有它的补进来，按魅影幢幢的描述开着给自身。本招的名字或描述提了它的、通名的、名字互换的照旧。
func TestStateNamedAfterOtherSkill(t *testing.T) {
	g, defs := sameFixture(t)
	defs["buf_CS_t_m02"], g.known["buf_CS_t_m02"], g.names["buf_CS_t_m02"] = fakeBuff{life: 7000, visible: true}, true, "魅影幢幢"
	g.ids = append(g.ids, "buf_CS_t_m02")
	g.byName = map[string][]string{"魅影幢幢": {"buf_CS_t_m02"}}
	g.descs["buf_CS_t_m02"] = map[int]string{1: "魅影幢幢<br/>免疫一次击飞、击倒或击退"}
	g.skillNames = map[string]string{"cs_t_m02": "敛影逃形", "cs_t_m07": "魅影幢幢"}
	g.skillDescs["cs_t_m02"] = map[int]string{1: "对目标造成伤害包"}
	g.skillDescs["cs_t_m07"] = map[int]string{1: "对前方敌人造成伤害包，并为自身添加“魅影幢幢”状态：免疫一次击飞、击倒或击退效果，持续7秒"}
	hit := skilldata.Definition{IsDamage: 1}
	buff := sameBuff(g, "buf_CS_t_m02")
	other := fmt.Sprintf(whySameOtherSkill, "魅影幢幢", "cs_t_m07")
	if row := g.sameNameRow("CS_t_m02", 1, hit, "buf_CS_t_m02", buff, false); row.why != other {
		t.Fatalf("状态名是别的招式的名字、本招没提 → 关着写明: %+v", row)
	}
	// 本招描述提了它的 → 是本招的，照旧开（不按别的招式关）。
	g.skillDescs["cs_t_m02"] = map[int]string{1: "对目标造成伤害包，并为自身添加“魅影幢幢”状态"}
	if row := g.sameNameRow("CS_t_m02", 1, hit, "buf_CS_t_m02", buff, false); row.why != "" || row.target != "self" {
		t.Fatalf("本招描述提了的照旧开着给自身: %+v", row)
	}
	g.skillDescs["cs_t_m02"] = map[int]string{1: "对目标造成伤害包"}
	// 本招的名字里有它的（魅影幢幢之于 buf_CS_t_m02）→ 不是挂错号。
	if owner, all := g.otherOwners("CS_t_m07", "buf_CS_t_m02", "对目标造成伤害包"); owner != "" || all != nil {
		t.Fatalf("本招的名字里有状态名的不是别的招式的: %q %v", owner, all)
	}
	// 那一招：族里没有它的补进来；按那一招的描述点名开着给自身。
	if got := g.displacedStates("CS_t_m07", nil); len(got) != 1 || got[0] != "buf_CS_t_m02" {
		t.Fatalf("魅影幢幢的族里应补进 buf_CS_t_m02: %v", got)
	}
	row := g.sameNameRow("CS_t_m07", 1, hit, "buf_CS_t_m02", buff, false)
	if row.why != "" || row.target != "self" || row.event != "hit" || row.add != "buf_CS_t_m02" {
		t.Fatalf("魅影幢幢 → 自身挂 buf_CS_t_m02 应开着: %+v", row)
	}
	if got := g.displacedStates("CS_t_m07", []string{"buf_CS_t_m02"}); len(got) != 0 {
		t.Fatalf("族里已有的不重复补: %v", got)
	}
	// 补进来的不当根：描述没点名、也没写它的效果的照旧关（原因说明是挂在别的招式号下）。
	g.skillDescs["cs_t_m07"] = map[int]string{1: "对前方敌人造成伤害包"}
	if row := g.sameNameRow("CS_t_m07", 1, hit, "buf_CS_t_m02", buff, false); row.why != whySameDisplaced {
		t.Fatalf("补进来的没点名没效果 → 关: %+v", row)
	}
	// 写了它的效果的（参横易晓：描述只写了「【封天掌】招式伤害提高30%」）开着；没点名、状态又只有个名字的关。
	g.skillDescs["cs_t_m07"] = map[int]string{1: "对前方敌人造成伤害包，同时使自身免疫一次击飞、击倒"}
	if row := g.sameNameRow("CS_t_m07", 1, hit, "buf_CS_t_m02", buff, false); row.why != "" || row.target != "self" {
		t.Fatalf("补进来的写了效果的应开着: %+v", row)
	}
	// 说明各异（随机给一个的几档）不补；说明相同的几档都补；说明是空的（只有个名字）不补。
	defs["buf_CS_t_m03"], g.known["buf_CS_t_m03"], g.names["buf_CS_t_m03"] = fakeBuff{life: 5000, visible: true}, true, "魅影幢幢"
	g.ids = append(g.ids, "buf_CS_t_m03")
	g.byName["魅影幢幢"] = append(g.byName["魅影幢幢"], "buf_CS_t_m03")
	g.skillNames["cs_t_m03"] = "敛影逃形·二"
	g.skillDescs["cs_t_m03"] = map[int]string{1: "对目标造成伤害包"}
	g.descs["buf_CS_t_m03"] = map[int]string{1: "魅影幢幢<br/>受到的伤害降低20%"}
	if got := g.displacedStates("CS_t_m07", nil); got != nil {
		t.Fatalf("说明各异的不补: %v", got)
	}
	g.descs["buf_CS_t_m03"] = map[int]string{1: "魅影幢幢<br/>免疫一次击飞、击倒或击退"}
	if got := g.displacedStates("CS_t_m07", nil); len(got) != 2 {
		t.Fatalf("说明相同的几档都补: %v", got)
	}
	g.descs["buf_CS_t_m03"] = map[int]string{1: "魅影幢幢"}
	if got := g.displacedStates("CS_t_m07", nil); got != nil {
		t.Fatalf("说明是空的不补: %v", got)
	}
	// 说明只剩个名字、名字带间隔号的（野球拳·壹）也算空。
	defs["buf_CS_t_y01"], g.known["buf_CS_t_y01"], g.names["buf_CS_t_y01"] = fakeBuff{life: 1000, visible: true, harm: true}, true, "野球拳·壹"
	g.ids = append(g.ids, "buf_CS_t_y01")
	g.byName["野球拳·壹"] = []string{"buf_CS_t_y01"}
	g.descs["buf_CS_t_y01"] = map[int]string{1: "野球拳·壹"}
	g.skillNames["cs_t_y01"] = "别的名字"
	g.bySkillName = nil
	g.skillNames["cs_t_m77"] = "野球拳·壹"
	g.bySkillName = nil
	if got := g.displacedStates("CS_t_m77", nil); got != nil {
		t.Fatalf("说明只剩个名字（带间隔号）的也算空，不补: %v", got)
	}
	// 补的第一个说明就是空的（只有个名字）也不补。
	g.descs["buf_CS_t_m02"] = map[int]string{1: "魅影幢幢"}
	if got := g.displacedStates("CS_t_m07", nil); got != nil {
		t.Fatalf("补的第一个说明就是空的也不补: %v", got)
	}
	g.descs["buf_CS_t_m02"] = map[int]string{1: "魅影幢幢<br/>免疫一次击飞、击倒或击退"}
	// 同名的那一招在别的套里、又与号的招式同一套的（那一套自己有一招叫这个名）：那边的状态是那一招的，不是本招的。
	defs["buf_CS_t_c02"], g.known["buf_CS_t_c02"], g.names["buf_CS_t_c02"] = fakeBuff{life: 7000, visible: true}, true, "魅影幢幢"
	g.ids = append(g.ids, "buf_CS_t_c02")
	g.byName["魅影幢幢"] = []string{"buf_CS_t_m02", "buf_CS_t_c02"}
	g.skillNames["cs_t_c02"], g.skillNames["cs_t_c07"] = "丙敛影", "魅影幢幢"
	g.skillDescs["cs_t_c02"] = map[int]string{1: "对目标造成伤害包"}
	g.descs["buf_CS_t_c02"] = map[int]string{1: "魅影幢幢<br/>免疫一次击飞、击倒或击退"}
	g.bySkillName = nil
	if got := g.displacedStates("CS_t_m07", nil); len(got) != 1 || got[0] != "buf_CS_t_m02" {
		t.Fatalf("别的套里自己有一招叫这个名的，那边的状态不是本招的: %v", got)
	}
	g.byName["魅影幢幢"] = []string{"buf_CS_t_m02"}
	// 通名（减速）：同名的招式是占位的通用技能，不算别的招式的名字。
	defs["buf_CS_t_js"], g.known["buf_CS_t_js"], g.names["buf_CS_t_js"] = fakeBuff{life: 3000, visible: true, harm: true}, true, "减速"
	g.skillNames["wx_q_t_js"] = "减速"
	g.bySkillName = nil
	if owner, all := g.otherOwners("CS_t_js", "buf_CS_t_js", "对目标造成伤害包"); owner != "" || all != nil {
		t.Fatalf("通名不是别的招式的名字: %q %v", owner, all)
	}
	// 同名的招式有几套：归属先认与本招同一套里唯一的那一招，再认别套里唯一的那一招；都认不出的没有归属、但仍是别的招式的名字。
	defs["buf_CS_t_mz02"], g.known["buf_CS_t_mz02"], g.names["buf_CS_t_mz02"] = fakeBuff{life: 3000, visible: true, harm: true}, true, "大鹏展翼"
	g.byName["大鹏展翼"] = []string{"buf_CS_t_mz02"}
	g.skillNames["cs_t_mz02"], g.skillNames["cs_t_mz08"], g.skillNames["cs_t_mz04"] = "鹰扬万里", "大鹏展翼", "大鹏展翼"
	g.skillDescs["cs_t_mz02"] = map[int]string{1: "对目标造成伤害包"}
	g.bySkillName = nil
	if owner, _ := g.otherOwners("CS_t_mz02", "buf_CS_t_mz02", "对目标造成伤害包"); owner != "" {
		t.Fatalf("同一套里同名的有两招，认不出是哪一招的: %q", owner)
	}
	delete(g.skillNames, "cs_t_mz08")
	g.bySkillName = nil
	if owner, all := g.otherOwners("CS_t_mz02", "buf_CS_t_mz02", "对目标造成伤害包"); owner != "cs_t_mz04" || len(all) != 1 {
		t.Fatalf("同一套里同名的只有一招 → 是它的: %q %v", owner, all)
	}
	g.skillNames["cs_t_mz04"] = "别的名字"
	g.skillNames["cs_k_q_01"] = "大鹏展翼"
	g.bySkillName = nil
	if owner, _ := g.otherOwners("CS_t_mz02", "buf_CS_t_mz02", "对目标造成伤害包"); owner != "cs_k_q_01" {
		t.Fatalf("同一套里没有同名的、别套里只有一招 → 是它的: %q", owner)
	}
	g.skillNames["cs_k_q_02"] = "大鹏展翼"
	g.bySkillName = nil
	if owner, all := g.otherOwners("CS_t_mz02", "buf_CS_t_mz02", "对目标造成伤害包"); owner != "" || len(all) != 2 {
		t.Fatalf("别套里同名的也有两招：认不出归属，仍是别的招式的名字: %q %v", owner, all)
	}
	// 名字互换的（飘忽若神的状态叫「小径轻荫」、小径轻荫的状态叫「飘忽若神」）：号是对的，不动。
	defs["buf_CS_t_ph"], g.known["buf_CS_t_ph"], g.names["buf_CS_t_ph"] = fakeBuff{life: 8000, visible: true}, true, "小径轻荫"
	defs["buf_CS_t_xj"], g.known["buf_CS_t_xj"], g.names["buf_CS_t_xj"] = fakeBuff{life: 8000, visible: true}, true, "飘忽若神"
	g.ids = append(g.ids, "buf_CS_t_ph", "buf_CS_t_xj")
	g.byName["飘忽若神"] = []string{"buf_CS_t_xj"}
	g.skillNames["cs_t_ph"], g.skillNames["cs_t_xj"] = "飘忽若神", "小径轻荫"
	g.skillDescs["cs_t_ph"] = map[int]string{1: "对目标造成伤害包，给自己提升移动速度20%"}
	g.descs["buf_CS_t_ph"] = map[int]string{1: "小径轻荫<br/>移动速度提高20%"}
	g.bySkillName = nil
	if owner, all := g.otherOwners("CS_t_ph", "buf_CS_t_ph", "对目标造成伤害包，给自己提升移动速度20%"); owner != "" || all != nil {
		t.Fatalf("名字互换的不算别的招式的名字: %q %v", owner, all)
	}
	if row := g.sameNameRow("CS_t_ph", 1, hit, "buf_CS_t_ph", sameBuff(g, "buf_CS_t_ph"), false); row.why != "" || row.target != "self" {
		t.Fatalf("名字互换的照旧开着: %+v", row)
	}
	// 借来的状态（摄魂荡魄的 buf_wx_jy_tmzh02 叫「猛虎跳槽」）：招式描述写了它的效果的照旧开着——带单位的数对得上，
	// 或二字组对得上；数对不上、也没写它的效果的（敛影逃形之于魅影幢幢）照旧关。
	defs["buf_CS_t_sh"], g.known["buf_CS_t_sh"], g.names["buf_CS_t_sh"] = fakeBuff{life: 8000, visible: true, harm: true}, true, "猛虎跳槽"
	g.ids = append(g.ids, "buf_CS_t_sh")
	g.skillNames["cs_t_sh"], g.skillNames["cs_t_mh"] = "摄魂荡魄", "猛虎跳槽"
	g.skillDescs["cs_t_sh"] = map[int]string{1: "攻击距离40米,对目标造成118点伤害,8秒后受到60点伤害"}
	g.descs["buf_CS_t_sh"] = map[int]string{1: "猛虎跳槽<br/>状态结束受到60点伤害"}
	g.bySkillName = nil
	if owner, all := g.otherOwners("CS_t_sh", "buf_CS_t_sh", "攻击距离40米,对目标造成118点伤害,8秒后受到60点伤害"); owner != "cs_t_mh" || len(all) != 1 {
		t.Fatalf("借来的状态在名字上仍是别的招式的: %q %v", owner, all)
	}
	if row := g.sameNameRow("CS_t_sh", 1, hit, "buf_CS_t_sh", sameBuff(g, "buf_CS_t_sh"), false); row.why != "" || row.target != "victim" {
		t.Fatalf("描述写了它的效果的照旧开着: %+v", row)
	}
	g.descs["buf_CS_t_sh"] = map[int]string{1: "猛虎跳槽<br/>降低移动速度40%"}
	g.skillDescs["cs_t_sh"] = map[int]string{1: "攻击距离40米,对目标造成130点伤害,减速40%,持续3秒"}
	if row := g.sameNameRow("CS_t_sh", 1, hit, "buf_CS_t_sh", sameBuff(g, "buf_CS_t_sh"), false); row.why != "" {
		t.Fatalf("「减速40%%」之于「降低移动速度40%%」：数对得上，照旧开着: %+v", row)
	}
	g.descs["buf_CS_t_sh"] = map[int]string{1: "猛虎跳槽<br/>降低移动速度40%", 2: "猛虎跳槽<br/>降低移动速度45%"}
	g.skillDescs["cs_t_sh"] = map[int]string{1: "攻击距离40米,对目标造成130点伤害,减速40%,持续3秒", 2: "攻击距离40米,对目标造成207点伤害,减速45%,持续3秒"}
	if row := g.sameNameRow("CS_t_sh", 2, hit, "buf_CS_t_sh", sameBuff(g, "buf_CS_t_sh"), false); row.why != "" {
		t.Fatalf("带单位的数逐层变的（40%% / 45%%）：各层的说明并在一起比，照旧开着: %+v", row)
	}
	g.descs["buf_CS_t_sh"] = map[int]string{1: "猛虎跳槽<br/>减速20%,持续受伤"}
	if row := g.sameNameRow("CS_t_sh", 1, hit, "buf_CS_t_sh", sameBuff(g, "buf_CS_t_sh"), false); row.why != fmt.Sprintf(whySameOtherSkill, "猛虎跳槽", "cs_t_mh") {
		t.Fatalf("没写它的效果、数也对不上的 → 关: %+v", row)
	}
	// 族里的成员与招式同名的（楚离剑法06 的 _1）照旧是「族里的后续状态」；补进来的才是「挂在别的招式号下」。
	defs["buf_CS_t_m07_1"], g.known["buf_CS_t_m07_1"], g.names["buf_CS_t_m07_1"] = fakeBuff{life: 3000, visible: true, harm: true}, true, "魅影幢幢"
	g.ids = append(g.ids, "buf_CS_t_m07_1")
	g.numeric = nil
	g.skillDescs["cs_t_m07"] = map[int]string{1: "对前方敌人造成伤害包"}
	if row := g.sameNameRow("CS_t_m07", 1, hit, "buf_CS_t_m07_1", sameBuff(g, "buf_CS_t_m07_1"), false); row.why != whySameTwin {
		t.Fatalf("族里的成员照旧: %+v", row)
	}
	// 「别的招式的名字」只关根那一行：敛影逃形的后续状态 _1（也叫魅影幢幢）照旧按族里的后续状态关。
	defs["buf_CS_t_m02_1"], g.known["buf_CS_t_m02_1"], g.names["buf_CS_t_m02_1"] = fakeBuff{life: 3000, visible: true, harm: true}, true, "魅影幢幢"
	g.ids = append(g.ids, "buf_CS_t_m02_1")
	g.numeric = nil
	if row := g.sameNameRow("CS_t_m02", 1, hit, "buf_CS_t_m02_1", sameBuff(g, "buf_CS_t_m02_1"), false); row.why != whySameTwin {
		t.Fatalf("敛影逃形的后续状态：照旧按族里的后续状态关: %+v", row)
	}
	// 变体的名字用本招的（CS_t_m07_hide 也是魅影幢幢）。
	if got := g.skillLabel("CS_t_m07_hide"); got != "魅影幢幢" {
		t.Fatalf("变体的名字: %q", got)
	}
}

// 招式的名字：同一张文案表里 CS_ / wx_ / wuji_ 族、不是 desc_ 的行；值是键名的（指到别处的）不是名字。
func TestParseSkillNames(t *testing.T) {
	raw := []byte("CS_t_a_01=甲\r\ndesc_CS_t_a_01_1=x\r\ncs_t_b=desc_cs_t_c\r\nwx_t_d_02= 丁 \r\nwuji_t_e=戊\r\nfoo_t_f=己\r\nCS_t_g=\r\n")
	got := parseSkillNames(raw)
	want := map[string]string{"cs_t_a_01": "甲", "wx_t_d_02": "丁", "wuji_t_e": "戊"}
	if len(got) != len(want) {
		t.Fatalf("招式的名字 %v，应为 %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("招式的名字[%s] = %q，应为 %q", k, got[k], v)
		}
	}
}
