package bufftrigger

// giver_test.go v1.13（2026-12-20）：给己方的挂法（allies:R / mates:R / aimed，其余在 samename_test.go 的
// TestSideKeywords）、要选目标的裁决（aimRuling）、「消耗 N 层」→ Cost。

import (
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
