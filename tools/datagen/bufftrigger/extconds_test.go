package bufftrigger

// extconds_test.go v1.8 引擎认得了的条件在同名状态行的闸上怎么落（extconds.go）：点了名的行摘成
// Cond 并开着；没点名的姿态 / 血量 / 节拍句子照旧关；「若 …，」只剩主语与虚词的不算别的条件。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tables "github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

func TestExtCondsGate(t *testing.T) {
	g, defs := sameFixture(t)
	add := func(id, name string) {
		defs[id], g.known[id], g.names[id] = fakeBuff{life: 5000, visible: true}, true, name
		g.ids = append(g.ids, id)
	}
	add("buf_CS_t_mz", "梦寐")
	add("buf_CS_t_jz", "九思")
	add("buf_CS_t_ly", "临渊")
	// 同 sameNameRow 的次序：先摘「（不）存在“X”」，再过闸。
	gate := func(scan string, named bool) (string, int, string) {
		tie := condTie{named: named, core: "破甲"}
		gated, taken := g.takeNamedConds("CS_t_mz03", scan, "", nil, tie)
		cond, chance, why := sameNameGate(gated, tie, taken...)
		return cond, chance, why
	}
	cases := []struct {
		scan  string
		named bool
		cond  string
		why   string
	}{
		// 点了名的行：条件系在「破甲」这一句上的，摘成 Cond、行开着。
		{"最后一击命中目标时，若目标存在“梦寐”状态，则为其添加“破甲”", true, "lasthit,tbuff:buf_CS_t_mz", ""},
		{"第一击命中目标时，给目标添加“破甲”", true, "firsthit", ""},
		{"若敌人处于无法招架状态，则给目标添加“破甲”", true, "tnoparry", ""},
		{"当自身血量低于50%时，给目标添加“破甲”", true, "hp<50", ""},
		{"目标血量低于20%时，给目标添加“破甲”", true, "thp<20", ""},
		{"目标血量高于70%时，给目标添加“破甲”", true, "thp>70", ""},
		{"对被击飞的敌人，给目标添加“破甲”", true, "tctrl:launch", ""},
		{"对处于定身状态的敌人，给目标添加“破甲”", true, "tctrl:root", ""},
		{"对被击倒的敌人，给目标添加“破甲”", true, "tdown", ""},
		{"若目标未招架且不存在“梦寐”状态，则给其添加“破甲”", true, "ntbuff:buf_CS_t_mz,unparried", ""},
		{"若当前目标存在5层及以上“九思”状态，则给目标添加“破甲”", true, "tbuffn:buf_CS_t_jz:5", ""},
		// 自身那一边的状态条件（重跑 v1.8 的变异时这两处没有用例管：换成对方的主语照样绿）。
		{"若自身存在“梦寐”状态，给目标添加“破甲”", true, "buff:buf_CS_t_mz", ""},
		{"若自身不存在“梦寐”状态，给目标添加“破甲”", true, "nbuff:buf_CS_t_mz", ""},
		{"若自身存在5层及以上“九思”状态，则给目标添加“破甲”", true, "buffn:buf_CS_t_jz:5", ""},
		{"如果暴击，给目标添加“破甲”", true, "crit", ""},
		{"若敌人未及时招架，则给其添加“破甲”", true, "unparried", ""},
		{"若目标仍未招架，给其添加“破甲”", true, "unparried", ""}, // 「若」句里只剩主语、副词和招架的词
		{"再次施展时，给目标添加“破甲”", true, "recast", ""},
		// 性别条件：「最后一击」「目标为男性时」都摘成 Cond（引擎 tmale，只认玩家的建号性别）；没点名的行照旧关。
		{"目标为男性时，最后一击使其进入“破甲”", true, "tmale,lasthit", ""},
		{"目标为男性时，最后一击可击飞目标，给目标添加“破甲”", false, "", whySameCond + "限定对象/场合（为男性）"},
		// 禁地、背后没点名的也摘；禁地那一句没写到这一行的状态名的不摘（说的是别的效果）。
		{"处于禁地中时，出招后使自身获得“破甲”", false, "clone", ""},
		{"在目标背后施展时，给目标添加“破甲”", false, "back", ""},
		// 没点名的行：那些句子说的多半是别的效果，不摘、照旧关。
		{"最后一击可击飞目标，给目标添加“破甲”", false, "", whySameCond + "时序（最后一击）"},
		{"只能对血量低于30%的敌方使用，给目标添加“破甲”", false, "", whySameCond + "气血阈值（低于）"},
		{"从背后攻击时给目标添加“破甲”", false, "", whySameCond + "背后（背后）"},
		// v1.13：「可再次施展」是招式的连招机制（充能次数那种），不是这一行的条件：抹掉，行开着。
		{"招式4秒内可再次施展，下次施展将会击飞敌人，给目标添加“破甲”", true, "", ""},
		// 状态自己什么时候发作（受击时受到 / 承受 …）不是挂的条件；「被攻击时自身获得」那种才是。
		{"对目标造成207点伤害,并造成内伤,8秒内目标受击时受到3点阴伤害，给目标添加“破甲”", true, "", ""},
		{"出招过程中，每次攻击或每次被攻击时，自身获得1层“破甲”", true, "", whySameCond + "对手动作才触发（被攻击时）"},
		{"招式被打断或者被闪避时瞬间调息，移除回气时间，给自身添加“破甲”", true, "", whySameCond + "对手动作才触发（被打断或者被闪避时）"},
		// v1.13：「若击中目标」就是命中事件本身，不是别的条件。
		{"若击中目标，给目标添加“破甲”", true, "", ""},
		{"蓄力招式，若蓄力成功：给目标添加“破甲”", true, "", ""}, // 蓄力成功是招式自己的机制
		{"蓄力招式，给目标添加“破甲”", true, "", ""},       // 开头的「蓄力招式，」是类型标签，不是时序
		// 「若 / 如果」后面还有认不下的：照旧关。
		{"若目标正在施展剑类招式，给目标添加“破甲”", true, "", whySameCond + "若/如果（若目标正在施展剑类招式）"},
		// v1.13：括注「激活此效果需…筋经蜕武」说的是招式升级版怎么开；「若招式被招架」= parried；
		// 「若 X，则…效果更佳」管的是强多少不是挂不挂。
		{"（激活此效果需与巫莎琪对话获取“筋经蜕武”效果方可生效）给目标添加“破甲”", true, "", ""},
		{"为周围队友添加“破甲”（激活此效果需与巫墟宗派深处山鬼地窟的巫莎琪（77,-124）咨询获取“筋经蜕武”效果方可生效）", true, "", ""}, // 括注里套括号
		{"使范围内敌人遭受飘雪攻击，被短暂定身并减少身法。招式变更为远程单体，招式可拉近未招架目标，释放范围增加5米" +
			"（激活此效果需与巫莎琪对话获取“筋经蜕武”效果方可生效）／出招时为黄霸体效果", true, "", ""}, // 升级版那一段不算条件
		{"若招式被招架，则给目标添加“破甲”", true, "parried", ""},
		{"若自身存在“梦寐”状态，则效果更佳；给目标添加“破甲”", true, "", ""},
		// v1.13：没加引号的状态名（句尾）、「已经“X”」、层数在前名字没引号、整招只能在禁地中使用。
		{"若自身存在临渊状态，给目标添加“破甲”", true, "buff:buf_CS_t_ly", ""},
		{"若敌人已经“梦寐”，给目标添加“破甲”", true, "tbuff:buf_CS_t_mz", ""},
		{"若目标未招架且存在3层九思，给目标添加“破甲”", true, "tbuffn:buf_CS_t_jz:3,unparried", ""},
		{"此招式只能在禁地中使用，给目标添加“破甲”", false, "clone", ""},
		{"若目标存在“梦寐”状态影响，给目标添加“破甲”", true, "tbuff:buf_CS_t_mz", ""},
		// v1.13：「若目标存在“X”状态，改为昏迷」——X 在时挂的是换出来的那一个效果，这一行（被换掉的）要在 X 不在时才挂。
		{"击破目标招架时给目标添加“破甲”；若目标存在“梦寐”状态，改为昏迷2秒", true, "broke,ntbuff:buf_CS_t_mz", ""},
	}
	for _, c := range cases {
		cond, _, why := gate(c.scan, c.named)
		if cond != c.cond || why != c.why {
			t.Errorf("%q（点名 %t）→ (%q, %q)，应为 (%q, %q)", c.scan, c.named, cond, why, c.cond, c.why)
		}
	}
	// 换出来的那一个就是这一行自己的（「改为“破甲”」）：条件照旧是 X 在。
	tieA := condTie{named: true, core: "临渊"} // 名字要唯一（夹具里的破甲有「破甲」「破甲（重）」两个同核的）
	ga, ta := g.takeNamedConds("CS_t_mz03", "若目标存在“梦寐”状态，改为“临渊”", "buf_CS_t_ly", nil, tieA)
	if cond, _, why := sameNameGate(ga, tieA, ta...); cond != "tbuff:buf_CS_t_mz" || why != "" {
		t.Errorf("改为的这一行就是自己 → 条件是 X 在: (%q, %q)", cond, why)
	}
	// 对不上状态号的名字记进 g.unresolved（报告里看是哪些对不上）。
	gate("若目标存在“泽”，给目标添加“破甲”", true)
	if g.unresolved["泽"] == 0 { // 两步（v1.7 的 otherStateRe、v1.8 的没加引号那一步）各记一笔
		t.Errorf("对不上的状态名应记一笔: %v", g.unresolved)
	}
	// 同一句文字、这一行却没有状态名可对（condTie.core 空）：禁地那一句说不说是这一份的，判不了，不摘。
	tie := condTie{}
	gated, taken := g.takeNamedConds("CS_t_mz03", "处于禁地中时，出招后使自身获得“破甲”", "", nil, tie)
	if cond, _, why := sameNameGate(gated, tie, taken...); cond != "" || why != whySameCond+"限定对象/场合（禁地）" {
		t.Errorf("没点到状态名的禁地句 → (%q, %q)，应照旧关", cond, why)
	}
	// 没点名的行、两句里各有一个「存在“X”」的：一个都不摘。
	gated, taken = g.takeNamedConds("CS_t_mz03", "若目标不存在“梦寐”，则添加1层“昏沉”；若目标存在“梦寐”，则昏迷2秒", "", nil, condTie{})
	if gated != "若目标不存在“梦寐”，则添加1层“昏沉”；若目标存在“梦寐”，则昏迷2秒" || len(taken) != 0 {
		t.Errorf("两句各有一个状态条件的应一个都不摘: %q %v", gated, taken)
	}
}

// 整行走一遍（sameNameRow）：点了名的行条件系在这一句上的开着带条件；条件写在别的句子里的不带、
// 没点名的行照旧关。
func TestExtCondsSameNameRow(t *testing.T) {
	g, defs := sameFixture(t)
	defs["buf_CS_t_p"], g.known["buf_CS_t_p"], g.names["buf_CS_t_p"] = fakeBuff{life: 5000, visible: true, harm: true}, true, "破甲"
	defs["buf_CS_t_mz"], g.known["buf_CS_t_mz"], g.names["buf_CS_t_mz"] = fakeBuff{life: 5000, visible: true}, true, "梦寐"
	defs["buf_CS_t_q"], g.known["buf_CS_t_q"], g.names["buf_CS_t_q"] = fakeBuff{life: 5000, visible: true}, true, "凝神" // 自己的增益状态
	hit := skilldata.Definition{IsDamage: 1}
	for _, c := range []struct {
		text, cond, event, id string
	}{
		{"最后一击命中目标时，若目标存在“梦寐”状态，则为其添加“破甲”状态", "lasthit,tbuff:buf_CS_t_mz", "hit", "buf_CS_t_p"},
		{"最后一击可击飞目标；给目标添加“破甲”状态", "", "hit", "buf_CS_t_p"},
		{"对敌人造成伤害包；处于禁地中时，给目标添加“破甲”状态", "clone", "hit", "buf_CS_t_p"},
		{"对敌人造成伤害包；处于禁地中时，出招后使自身获得“凝神”状态", "clone", "cast", "buf_CS_t_q"}, // 只关出招的人的条件不挡「出招后」
		{"出招后短暂蓄势，命中未招架目标时使自身获得“凝神”状态", "unparried", "hit", "buf_CS_t_q"}, // 看打中那一击的条件照旧挂命中
	} {
		g.skillDescs["cs_t_p"] = map[int]string{1: c.text}
		if row := g.sameNameRow("CS_t_p", 1, hit, c.id, sameBuff(g, c.id), false); row.why != "" || row.cond != c.cond || row.event != c.event {
			t.Errorf("%q → 开 %t、%s、Cond %q（%s），应为 %s、Cond %q", c.text, row.why == "", row.event, row.cond, row.why, c.event, c.cond)
		}
	}
	// 点了名的行：条件后头隔着别的条件话头的（「若目标存在“X”，命中倒地目标时…」）不管这一行的状态，不摘。
	tie := condTie{named: true, core: "破甲"}
	scan := "若目标存在“梦寐”，命中倒地目标时给其添加“破甲”状态"
	if left, conds, _ := g.takeStateConds("CS_t_p", scan, "", nil, tie); len(conds) != 0 || left != scan {
		t.Errorf("隔着别的条件话头的状态条件不该摘: %q %v", left, conds)
	}
}

// takeStateConds 摘下来的小段不留在依据里；摘不掉的原样留着。
func TestExtTakeStateCondsLeavesRest(t *testing.T) {
	g, defs := sameFixture(t)
	defs["buf_CS_t_mz"], g.known["buf_CS_t_mz"], g.names["buf_CS_t_mz"] = fakeBuff{life: 5000, visible: true}, true, "梦寐"
	left, conds, _ := g.takeStateConds("CS_t_mz03", "若目标存在“梦寐”，则将其击飞；若敌人妄自脱离气场范围，则眩晕3秒", "", nil, condTie{})
	if strings.Join(conds, ",") != "tbuff:buf_CS_t_mz" || left != "，则将其击飞；若敌人妄自脱离气场范围，则眩晕3秒" {
		t.Fatalf("只摘对得上状态号的那一段: %q %v", left, conds)
	}
	// 名字后头的「且」留回去。
	left, conds, _ = g.takeStateConds("CS_t_mz03", "若目标存在“梦寐”且未招架，则将其击飞", "", nil, condTie{})
	if left != "且未招架，则将其击飞" || strings.Join(conds, ",") != "tbuff:buf_CS_t_mz" {
		t.Fatalf("名字后的连词要留着: %q %v", left, conds)
	}
}

// v1.8 的列渲染进产物、装载器回读逐字段一致。
func TestExtRenderRoundTrip(t *testing.T) {
	want := tables.Trigger{ID: "buf_t_v18", Event: tables.EventStack, Enabled: true,
		Cond: "buffn:buf_t_v18:3,thp<50,thp>20,back,tctrl:stun,tnoparry,clone,recast,ntbuff:buf_t_z", Target: "enemies:5",
		Add: "buf_t_x", Remove: "carrier,buf_t_y", Cost: "mp:20", DelayMS: 600, Ctrl: "stun:1500", Stacks: "like:buf_t_y",
		Arg: "k:v", Source: "manual"}
	data := render([]tables.Trigger{want})
	for _, has := range []string{`Remove="carrier,buf_t_y"`, `Cost="mp:20"`, `DelayMS="600"`, `Ctrl="stun:1500"`, `Stacks="like:buf_t_y"`,
		`Arg="k:v"`, `Cond="buffn:buf_t_v18:3,thp&lt;50,thp&gt;20,back,tctrl:stun,tnoparry,clone,recast,ntbuff:buf_t_z"`} {
		if !strings.Contains(string(data), has) {
			t.Errorf("产物缺 %s\n%s", has, data)
		}
	}
	root := t.TempDir()
	dir := filepath.Join(root, "ini", "Skill")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, tables.TriggerFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := tables.LoadProduct(root)
	if err != nil {
		t.Fatalf("回读: %v\n%s", err, data)
	}
	all := cat.All("buf_t_v18", 1)
	want.ResetOrd()
	if len(all) != 1 || !sameRow(all[0], want) {
		t.Fatalf("回读不一致: %+v\n要 %+v", all, want)
	}
}
