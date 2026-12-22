package bufftrigger

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	tables "github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// samename_test.go 同名状态行（sameNameRow）：裁决「增益给自身、负面给目标」的对象判法、依据哪一句、
// 条件闸与事件。

// sameFixture 一个招式世界（伤害技各带同名状态族）：
//
//	CS_t_a  破甲        负面（IsDamage）；描述引号点名「给其添加」，带「未招架」
//	CS_t_b  凝神        增益；描述点名「施展后自身获得」；后续 _01 破绽 是负面、点名「给目标添加」；
//	                    _cd / _mark 是专用状态，不算
//	CS_t_c  束手        IsDamage 没标、自己的描述写着「无法使用招式」的负面；描述没点名，全文「使其」
//	CS_t_d  流水        增益；描述只写了给对方（说的是别的状态）→ 两可，关着
//	CS_t_e  破甲（重）  描述是指到 CS_t_a 那条的引用
//	CS_t_f  流水        描述是占位（值等于键）→ 没有描述，按性质开
//	CS_t_g  （没有根）  _2 破甲 点名开着；_10 流水 没点名的增益后续状态关着
//	CS_t_h  风煞        负面；描述没加引号、名字后头跟「状态」，另有一句是别的效果的「若」
//	CS_t_i  悬腕        增益；名字后头「：」接着状态自己的说明，里头的 70% 不是挂它的几率
//	CS_t_j  击倒        负面；「若目标未招架」只关招架 → Cond
//	CS_t_k  神猴腾空    负面；点名的两句里另一句有「为自己最大气血值」（不是给自己挂）
//	CS_t_l  击退        负面；没点名的后续状态 _1，自己的描述是「被攻击时」的 → 不开
//	CS_t_m  伞           非玩家武学（zf_）→ 不开
func sameFixture(t *testing.T) (*gen, map[string]fakeBuff) {
	t.Helper()
	g, defs := fixture(t)
	world := map[string]fakeBuff{
		"buf_CS_t_a":      {life: 5000, visible: true, harm: true},
		"buf_CS_t_b":      {life: 5000, visible: true},
		"buf_CS_t_b_01":   {life: 3000, visible: true, harm: true},
		"buf_CS_t_b_cd":   {visible: true},
		"buf_CS_t_b_mark": {life: 3000, visible: true, harm: true},
		"buf_CS_t_c":      {life: 5000, visible: true},
		"buf_CS_t_d":      {life: 5000, visible: true},
		"buf_CS_t_e":      {life: 5000, visible: true, harm: true},
		"buf_CS_t_f":      {life: 5000, visible: true},
		"buf_CS_t_g_2":    {life: 5000, visible: true, harm: true},
		"buf_CS_t_g_10":   {life: 5000, visible: true},
		"buf_CS_t_h":      {life: 5000, visible: true, harm: true},
		"buf_CS_t_i":      {life: 60000, visible: true},
		"buf_CS_t_j":      {life: 2000, visible: true, harm: true},
		"buf_CS_t_k":      {life: 4000, visible: true},
		"buf_CS_t_l":      {life: 1000, visible: true, harm: true},
		"buf_CS_t_l_1":    {life: 3000, visible: true, harm: true},
		"buf_zf_t_m":      {life: 3000, visible: true},
	}
	names := map[string]string{"buf_CS_t_a": "破甲", "buf_CS_t_b": "凝神", "buf_CS_t_b_01": "破绽", "buf_CS_t_b_cd": "凝神调息",
		"buf_CS_t_b_mark": "凝神·记号", "buf_CS_t_c": "束手", "buf_CS_t_d": "流水", "buf_CS_t_e": "破甲（重）", "buf_CS_t_f": "流水",
		"buf_CS_t_g_2": "破甲", "buf_CS_t_g_10": "流水", "buf_CS_t_h": "风煞", "buf_CS_t_i": "悬腕", "buf_CS_t_j": "击倒",
		"buf_CS_t_k": "神猴腾空", "buf_CS_t_l": "击退", "buf_CS_t_l_1": "形消", "buf_zf_t_m": "鸡飞狗跳"}
	for id, def := range world {
		defs[id], g.known[id], g.names[id] = def, true, names[id]
		g.ids = append(g.ids, id)
	}
	sort.Strings(g.ids)
	g.descs["buf_CS_t_c"] = map[int]string{1: "束手无法使用招式"}
	g.descs["buf_CS_t_b_mark"] = map[int]string{1: "被攻击时使攻击者减速"}
	g.descs["buf_CS_t_l_1"] = map[int]string{1: "形消已被【神灭形消】震晕"}
	g.descs["buf_zf_t_m"] = map[int]string{1: "鸡飞狗跳降低250点防御和3%命中"}
	g.skillDescs = parseSkillText([]byte(strings.Join([]string{
		"desc_CS_t_a_1=对目标造成{@0:伤害包}；<br>命中未招架的目标时，给其添加“破甲”状态。",
		"desc_cs_t_b_1=每次施展招式后，自身获得“凝神”状态；命中时给目标添加“破绽”状态",
		"desc_CS_t_c_1=对目标造成伤害，并使其封招2秒",
		"desc_CS_t_d_1=对目标造成伤害，使目标进入“冰封”状态5秒",
		"desc_CS_t_e_1=desc_CS_t_a_1",
		"desc_CS_t_f_1=desc_CS_t_f_1",
		"desc_CS_t_g_1=对目标造成伤害，并给敌人添加“破甲”状态",
		"desc_CS_t_h_1=横扫前方目标造成伤害包。命中未招架目标，为其添加5秒的风煞状态：持续时间内自身闪避率降低10%。若目标处于眩晕或倒地的状态，则额外缴械3秒",
		"desc_CS_t_i_1=对周围敌方造成伤害包同时进入“悬腕”状态：60秒内使用【伐墨谱】招式有70%概率为自身叠加一层“伐墨”",
		"desc_CS_t_j_1=对目标造成伤害包，若目标未招架，则将其击倒",
		"desc_CS_t_k_1=上钩爆拳，对目标造成伤害包并添加“神猴腾空”状态；招式4秒内可对存在“神猴腾空”状态的玩家目标再次施展，飞身冲蹬（上限为自己最大气血值的10%）并击飞",
		"desc_CS_t_l_1=对周围敌人造成伤害包；招式施展过程中，可震晕妄图攻击自身的敌人",
		"desc_zf_t_m_1=单体降低敌人250点防御和3%命中，持续15s",
		"desc_CS_t_b_sky_1=",
	}, "\n")))
	return g, defs
}

func sameBuff(g *gen, id string) skilldata.BuffDefinition {
	def, ok := g.defOf(id, 1)
	if !ok {
		panic("fixture 缺 " + id)
	}
	return def
}

// 族 = 根（有才列）+ 数字尾缀成员（尾缀的数升序）；_cd / _mark 这类专用状态不算。
func TestSameNameIDs(t *testing.T) {
	g, _ := sameFixture(t)
	if got := strings.Join(g.sameNameIDs("CS_t_b"), ","); got != "buf_CS_t_b,buf_CS_t_b_01" {
		t.Fatalf("CS_t_b 的族: %s", got)
	}
	if got := strings.Join(g.sameNameIDs("CS_t_g"), ","); got != "buf_CS_t_g_2,buf_CS_t_g_10" {
		t.Fatalf("没有根的、按尾缀的数排: %s", got)
	}
	if got := g.sameNameIDs("CS_t_zzz"); len(got) != 0 {
		t.Fatalf("没有同名状态的招式: %v", got)
	}
}

func TestSameNameRow(t *testing.T) {
	g, _ := sameFixture(t)
	hit := skilldata.Definition{IsDamage: 1}
	a := g.sameNameRow("CS_t_a", 1, hit, "buf_CS_t_a", sameBuff(g, "buf_CS_t_a"), false)
	if a.why != "" || a.target != "victim" || a.event != "hit" || a.cond != "unparried" || a.chance != 100 || a.source != "config-name" ||
		a.word != "破甲" || a.clause != "命中未招架的目标时，给其添加“破甲”" {
		t.Fatalf("负面 → 目标；点名句写「给其添加」也是对方；句里的「未招架」落 Cond: %+v", a)
	}
	b := g.sameNameRow("CS_t_b", 1, hit, "buf_CS_t_b", sameBuff(g, "buf_CS_t_b"), false)
	if b.why != "" || b.target != "self" || b.event != "cast" || b.cond != "" || b.word != "凝神" ||
		b.clause != "每次施展招式后，自身获得“凝神”" {
		t.Fatalf("增益 → 自身；点名的那一句只提施展、没提命中 → 出招挂: %+v", b)
	}
	twin := g.sameNameRow("CS_t_b", 1, hit, "buf_CS_t_b_01", sameBuff(g, "buf_CS_t_b_01"), false)
	if twin.why != "" || twin.target != "victim" || twin.event != "hit" || twin.cond != "" || twin.word != "破绽" ||
		twin.clause != "命中时给目标添加“破绽”" {
		t.Fatalf("增益招式的负面后续状态 → 目标，命中挂: %+v", twin)
	}
	c := g.sameNameRow("CS_t_c", 1, hit, "buf_CS_t_c", sameBuff(g, "buf_CS_t_c"), false)
	if c.why != "" || c.target != "victim" || c.event != "hit" || c.cond != "" {
		t.Fatalf("IsDamage 没标、自己的描述写着无法使用招式的也是负面 → 目标；全文写「使其」与它一致: %+v", c)
	}
	d := g.sameNameRow("CS_t_d", 1, hit, "buf_CS_t_d", sameBuff(g, "buf_CS_t_d"), false)
	if d.why != "招式的同名状态：全文只写了给对方，状态又是自身、自己又没写效果——给谁两可" || d.target != "self" {
		t.Fatalf("全文只写了给对方、状态是增益、自己又没写效果：两可，关着: %+v", d)
	}
	e := g.sameNameRow("CS_t_e", 1, hit, "buf_CS_t_e", sameBuff(g, "buf_CS_t_e"), false)
	if e.why != "" || e.target != "victim" || e.cond != "unparried" || e.clause != "命中未招架的目标时，给其添加“破甲”" {
		t.Fatalf("描述是引用的跟过去；名字带括号注记的按核对外: %+v", e)
	}
	f := g.sameNameRow("CS_t_f", 1, hit, "buf_CS_t_f", sameBuff(g, "buf_CS_t_f"), false)
	if f.why != whySameNoText || f.target != "self" || f.event != "hit" {
		t.Fatalf("没有描述的没法核条件 → 关着写明原因（对象照性质判）: %+v", f)
	}
	g2 := g.sameNameRow("CS_t_g", 1, hit, "buf_CS_t_g_2", sameBuff(g, "buf_CS_t_g_2"), false)
	g10 := g.sameNameRow("CS_t_g", 1, hit, "buf_CS_t_g_10", sameBuff(g, "buf_CS_t_g_10"), false)
	if g2.target != "victim" || g2.why != "" || g10.why != whySameTwin {
		t.Fatalf("没有根的族：点名的负面成员开着，没点名的增益成员关着: %+v / %+v", g2, g10)
	}
	h := g.sameNameRow("CS_t_h", 1, hit, "buf_CS_t_h", sameBuff(g, "buf_CS_t_h"), false)
	if h.why != "" || h.target != "victim" || h.event != "hit" || h.cond != "unparried" || h.chance != 100 ||
		h.clause != "命中未招架目标，为其添加5秒的风煞状态" {
		t.Fatalf("没加引号、名字后头跟「状态」的也算点名；只看点名的那一句（别的效果的「若」不关它）；「：」后头的说明截掉: %+v", h)
	}
	i := g.sameNameRow("CS_t_i", 1, hit, "buf_CS_t_i", sameBuff(g, "buf_CS_t_i"), false)
	if i.why != "" || i.target != "self" || i.chance != 100 || i.event != "cast" || i.clause != "对周围敌方造成伤害包同时进入“悬腕”" {
		t.Fatalf("名字后头「：」接着状态自己的说明：里头的 70%% 不是挂它的几率；只提进入、没提命中 → 出招挂: %+v", i)
	}
	j := g.sameNameRow("CS_t_j", 1, hit, "buf_CS_t_j", sameBuff(g, "buf_CS_t_j"), false)
	if j.why != "" || j.target != "victim" || j.cond != "unparried" {
		t.Fatalf("「若目标未招架」只关招架 → Cond=unparried: %+v", j)
	}
	k := g.sameNameRow("CS_t_k", 1, hit, "buf_CS_t_k", sameBuff(g, "buf_CS_t_k"), false)
	if k.why != "" || k.target != "victim" {
		t.Fatalf("点名的两句里另一句的「为自己最大气血值」不是给自己挂（没跟挂的动词）→ 点名句写的是给对方: %+v", k)
	}
	l := g.sameNameRow("CS_t_l", 1, hit, "buf_CS_t_l_1", sameBuff(g, "buf_CS_t_l_1"), false)
	if l.why != whySameTwin {
		t.Fatalf("没点名的负面后续状态、自己的描述是「已被…震晕」的 → 不开: %+v", l)
	}

	// 非玩家武学：不开，写明原因（对象照判）。
	m := g.sameNameRow("zf_t_m", 1, hit, "buf_zf_t_m", sameBuff(g, "buf_zf_t_m"), false)
	if m.why != whySameFamily || m.target != "victim" {
		t.Fatalf("阵法技: %+v", m)
	}
	// 非伤害技：没有命中事件；点名的自身增益出招即挂（闸见 TestSameNameNoHit）。
	if row := g.sameNameRow("CS_t_b", 1, skilldata.Definition{}, "buf_CS_t_b", sameBuff(g, "buf_CS_t_b"), false); row.why != "" || row.target != "self" || row.event != "cast" {
		t.Fatalf("非伤害技的自身增益: %+v", row)
	}
	// 文案表没读到：条件没法核，全关着。
	saved := g.skillDescs
	g.skillDescs = nil
	if row := g.sameNameRow("CS_t_a", 1, hit, "buf_CS_t_a", sameBuff(g, "buf_CS_t_a"), false); row.why != whySameNoText || row.target != "victim" {
		t.Fatalf("文案表缺席: %+v", row)
	}
	g.skillDescs = saved

	// 点名句里两边都写了的以性质为准。
	g.names["buf_CS_t_n"], g.known["buf_CS_t_n"] = "冰心", true
	g.skillDescs["cs_t_n"] = map[int]string{1: "命中时使命中目标获得“冰心”，同时自身攻击提高10%"}
	n := g.sameNameRow("CS_t_n", 1, hit, "buf_CS_t_n", skilldata.BuffDefinition{Visible: true, LifeTimeMS: 5000, IsDamage: true}, false)
	if n.why != "" || n.target != "victim" || n.event != "hit" {
		t.Fatalf("点名句两边都写 → 性质（负面 → 目标）: %+v", n)
	}
	// 与根 / 别的成员同名的后续状态：同一个状态的分档 / 分段，不开（哪怕描述里点了名）。
	if row := g.sameNameRow("CS_t_b", 1, hit, "buf_CS_t_b_01", sameBuff(g, "buf_CS_t_b_01"), true); row.why != whySameStage {
		t.Fatalf("分档 / 分段的后续状态: %+v", row)
	}
}

// 非伤害技的同名状态（没有命中事件）：无条件的自身增益出招即挂，另过两道闸——要选目标的不开；招式描述没点到它、
// 状态自己又没说明的，要描述里的时长与状态表对得上。时长对不上本身不关（描述里的数常是旧的）。负面状态与带条件
// 的照旧关。
func TestSameNameNoHit(t *testing.T) {
	g, defs := sameFixture(t)
	g.names["buf_CS_t_n"], g.known["buf_CS_t_n"] = "凝神", true
	cast := skilldata.Definition{}
	aim := skilldata.Definition{TargetShape: skilldata.Shape{Kind: 1, Para2: 10}}
	cases := []struct {
		text, why, desc string
		def             skilldata.Definition
		lifeMS          int
		harm            bool
	}{
		{"施展后为自身添加“凝神”状态", "", "", cast, 5000, false},                  // 状态没说明：点了名就算
		{"施展后为自身添加“凝神”状态，持续5秒", "", "", cast, 10000, false},            // 时长对不上本身不关
		{"施展后为自身添加“凝神”状态，持续5秒", "", "减免伤害", cast, 10000, false},        // 状态有说明
		{"提升自身的攻击力", "", "攻击力提高", cast, 5000, false},                   // 没点名、状态有说明
		{"提升自身的攻击力，冷却时间30秒", whySameNoHitBare, "", cast, 30000, false}, // 冷却不是状态的时长（数正好相同也不算凭据）
		{"提升自己的攻击力（调息30秒）", whySameNoHitBare, "", cast, 30000, false},  // 调息、回气也不是
		{"提升自身的攻击力", whySameNoHitBare, "", cast, 5000, false},          // 没点名、没说明、没写多久
		{"8秒内提升自己的攻击力", "", "", cast, 8000, false},                     // 没点名没说明：时长对得上才开
		{"持续7秒提升自己的攻击力", "", "", cast, 6800, false},                    // 差半秒内算对
		{"使自身坚如磐石，持续1.5秒", "", "", cast, 1500, false},
		{"持续2分钟提升自己的攻击力", "", "", cast, 120000, false},
		{"8秒内提升自己的攻击力", whySameNoHitBare, "", cast, 10000, false},
		{"施展后进入“凝神”状态", whySameNoHitAim, "", aim, 5000, false},
		{"施展后使目标进入“凝神”状态", whySameNoHit, "", cast, 5000, true},       // 负面：要给出招时选中的目标
		{"命中未招架的目标时自身获得“凝神”状态", whySameNoHit, "", cast, 5000, false}, // 带条件的增益没逐行读
	}
	for _, c := range cases {
		g.skillDescs["cs_t_n"] = map[int]string{1: c.text}
		defs["buf_CS_t_n"] = fakeBuff{life: c.lifeMS, visible: true, harm: c.harm}
		if c.desc != "" {
			g.descs["buf_CS_t_n"] = map[int]string{1: "凝神：" + c.desc}
		} else {
			delete(g.descs, "buf_CS_t_n")
		}
		row := g.sameNameRow("CS_t_n", 1, c.def, "buf_CS_t_n", sameBuff(g, "buf_CS_t_n"), false)
		if row.why != c.why || (c.why == "" && (row.event != "cast" || row.target != "self" || row.cond != "")) {
			t.Errorf("%q（时长 %d）→ %+v，应为 why=%q", c.text, c.lifeMS, row, c.why)
		}
	}
	// 凭据只看 1 级：1 级写 8 秒、状态 8 秒；3 级的描述改成 10 秒、状态表 3 级是 6 秒（两头都对不上）——照 1 级的开。
	defs["buf_CS_t_n"] = fakeBuff{visible: true, lives: map[int]int{1: 8000, 3: 6000}}
	g.skillDescs["cs_t_n"] = map[int]string{1: "8秒内提升自己的攻击力", 3: "10秒内提升自己的攻击力"}
	buff3, _ := g.defOf("buf_CS_t_n", 3)
	if row := g.sameNameRow("CS_t_n", 3, cast, "buf_CS_t_n", buff3, false); row.why != "" || row.event != "cast" {
		t.Fatalf("凭据只看 1 级，不能升一级就丢了: %+v", row)
	}

	// 落在自己身上那一拍引擎已经挂了同名 buff 的（selfland.go）：不出出招行——带着完整产物出三环套月实测过，
	// 出了就是受理那一刻挂一次、判定帧又挂一次。
	selfLand := skilldata.Definition{Script: skilldata.ScriptNormal, TargetType: 2}
	g.skillDescs["cs_t_n"] = map[int]string{1: "施展后为自身添加“凝神”状态"}
	defs["buf_CS_t_n"] = fakeBuff{life: 5000, visible: true}
	if row := g.sameNameRow("CS_t_n", 1, selfLand, "buf_CS_t_n", sameBuff(g, "buf_CS_t_n"), false); row.why != whySameSelfLand {
		t.Errorf("落在自己身上那一拍引擎已挂：应关着写「不用开」: %+v", row)
	}
	// 要选目标的不算（带着目标出招不落在自己身上）：照旧走闸。
	aimSelfLand := selfLand
	aimSelfLand.TargetShape = skilldata.Shape{Kind: 1, Para2: 10}
	if row := g.sameNameRow("CS_t_n", 1, aimSelfLand, "buf_CS_t_n", sameBuff(g, "buf_CS_t_n"), false); row.why != whySameNoHitAim {
		t.Errorf("要选目标的自身落点技不写「不用开」: %+v", row)
	}
	// 同名 buff 没时限的引擎不挂：这一行照旧归下面的闸管。
	defs["buf_CS_t_n"] = fakeBuff{visible: true}
	g.skillDescs["cs_t_n"] = map[int]string{1: "提升自己的攻击力"}
	if row := g.sameNameRow("CS_t_n", 1, selfLand, "buf_CS_t_n", sameBuff(g, "buf_CS_t_n"), false); row.why != whySameNoHitBare {
		t.Errorf("同名 buff 没时限的引擎不挂，不该写「不用开」: %+v", row)
	}
	// 时限按这一层的行看：1 级有时限、3 级没有——3 级引擎不挂，不能写「不用开」；反过来 1 级没有、3 级有的，
	// 3 级要写。
	defs["buf_CS_t_n"] = fakeBuff{visible: true, lives: map[int]int{1: 5000}}
	if row := g.sameNameRow("CS_t_n", 3, selfLand, "buf_CS_t_n", sameBuffAt(g, "buf_CS_t_n", 3), false); row.why == whySameSelfLand {
		t.Errorf("这一层同名 buff 没时限的引擎不挂，不该写「不用开」: %+v", row)
	}
	// 同名 buff 在跳过表里的（skilldata.SelfLandBuffSkipped）：引擎不往出招人身上挂，这一行关着写「不对号」——
	// 既不能写「不用开」把它藏出待处理清单，也不能按函数末尾的「无条件自身增益」开出招行（开了就是从触发表这边
	// 把它挂回去：2026-12-19 逐招核后的重出里，敬思、落疏雨这两招的描述正是「为自身添加“X”状态：…」）。
	defs["buf_CS_tm_ywt08"] = fakeBuff{life: 30000, visible: true, harm: true}
	g.known["buf_CS_tm_ywt08"], g.names["buf_CS_tm_ywt08"] = true, "冤魂缠足"
	defs["buf_CS_jh_jsz06"] = fakeBuff{life: 10000, visible: true}
	g.known["buf_CS_jh_jsz06"], g.names["buf_CS_jh_jsz06"] = true, "敬思"
	g.ids = append(g.ids, "buf_CS_tm_ywt08", "buf_CS_jh_jsz06")
	sort.Strings(g.ids)
	const jingSi = "居敬以为事，剑上何必有锋。为自身添加“敬思”状态：受到的伤害降低15%，持续5秒。"
	for _, c := range []struct{ skill, buff, text string }{
		{"CS_tm_ywt08", "buf_CS_tm_ywt08", "迅速引爆炸药陷阱"},
		{"CS_jh_jsz06", "buf_CS_jh_jsz06", jingSi},
	} {
		g.skillDescs[strings.ToLower(c.skill)] = map[int]string{1: c.text}
		row := g.sameNameRow(c.skill, 1, selfLand, c.buff, sameBuff(g, c.buff), false)
		if row.why != whySameSelfLandSkip || row.event != "hit" {
			t.Errorf("%s：同名 buff 在跳过表里，应关着写「不对号」、不出出招行: %+v", c.skill, row)
		}
	}
}

func sameBuffAt(g *gen, id string, level int) skilldata.BuffDefinition {
	def, ok := g.defOf(id, level)
	if !ok {
		panic("fixture 缺 " + id)
	}
	return def
}

func TestSameNameGate(t *testing.T) {
	cases := []struct {
		scan, cond, why string
		chance          int
	}{
		{"攻击时有几率使目标减速", "", "", 10}, // 只写几率词的按档取配置表（chance.go：有概率 10）
		{"出招时大概率使目标减速", "", "", 50},
		{"极大概率使目标昏迷", "", "", 70},
		{"自身被暴击几率提高5%，给目标添加“破甲”", "", "", 100}, // 几率是属性、不是触发的几率
		{"有很大几率摔倒，目标处于“冰冻”状态时额外减速", "", whySameCond + "目标带着别的状态（目标处于）", 0}, // 别的闸关着的几率记 0
		{"攻击时有30%的几率使目标减速", "", "", 30},
		{"攻击时有30%几率使目标减速，20%几率附加内伤", "", whySameChance2, 0},
		{"击破敌人招架时，自身获得“狂乱”效果", "broke", "", 100},
		{"命中未招架的目标，为其添加“破甲”状态", "unparried", "", 100},
		{"命中未招架的目标时击破其招架，添加“破甲”状态", "broke,unparried", "", 100},
		// 2026-12-18 加的条件（引擎判得了的从依据里摘走；同句还写着判不了的照旧关）。
		{"命中已倒地敌人时，使其刚防御降低20%", "tdown", "", 100},
		{"被击倒的敌人，使其刚防御降低20%", "tdown", "", 100},
		{"可击落空中未招架目标，命中空中目标时为自身添加一层“雨柔”", "tair,unparried", "", 100},
		{"压制倒地敌人，对其造成额外伤害", "", whySameCond + "目标姿态（倒地敌人）", 0},      // 「压制」是效果，不是条件
		{"凌空冲击空中目标时，可将其击落并造成内伤", "", whySameCond + "目标姿态（空中目标）", 0}, // 出招的人也在空中：那一半判不了
		{"自身在地面可击飞空中敌人，并加大其招式内力消耗", "", whySameCond + "目标姿态（空中敌人）", 0},
		{"只能对血量低于30%的敌方使用，使其减速30%", "", whySameCond + "气血阈值（低于）", 0},
		{"目标血量低于20%时造成额外80点伤害", "", whySameCond + "气血阈值（低于）", 0},
		{"自身有“通透”时，消耗该状态，目标血量低于20%时造成额外80点伤害", "", whySameCond + "消耗/需要（消耗该状态）", 0},
		{"30%几率使目标武器失效(仅对玩家有效)", "player", "", 30},
		{"若敌人没有招架，则给其添加“破甲”状态", "unparried", "", 100},
		{"若敌来不及招架，则给其添加“破甲”状态", "unparried", "", 100},
		{"妄图招架之敌，会被气劲“震伤”", "parried", "", 100},
		{"对招架中的目标添加“破甲”状态", "", whySameParry0, 0},
		{"暴击时，给目标添加“破甲”状态", "crit", "", 100},
		{"若目标处于“冰冻”状态，则给其添加“破甲”状态", "", whySameCond + "若/如果（若目标处于“冰冻”状态）", 0},
		{"对目标造成伤害包，若目标未招架，则将其击倒", "unparried", "", 100},
		{"若目标未招架且未处于知音难觅状态下，则将其击倒", "", whySameCond + "若/如果（若目标未招架且未处于知音难觅状态下）", 0},
		{"若见诸相非空相 目标为敌人，造成伤害包并使其昏迷3秒", "", "", 100},
		{"当自身气血低于50%时，给目标添加“破甲”状态", "", whySameCond + "当…时（当自身气血低于50%时）", 0},
		{"从背后攻击时给目标添加“破甲”状态", "", whySameCond + "背后（背后）", 0},
		{"每3次命中给目标添加一层“破甲”", "", whySameCond + "计次/叠层（每3次）", 0},
		{"自身获得4层“血饮”状态", "", "", 100},
		{"受到攻击时使攻击者获得“破甲”状态", "", whySameCond + "对手动作才触发（受到攻击时）", 0},
		{"只能在禁地中使用，给目标添加“破甲”状态", "clone", "", 100}, // v1.13：整招只能在禁地中使用＝这一招哪一份效果都只在禁地里，没点名的也摘
		{"对存在“烟雨”状态的敌人，使其尝试施展轻功会被眩晕", "", whySameCond + "目标带着别的状态（存在“烟雨”状态的敌人）", 0},
		{"（施展此招式需要10点怒气，每攻击一次消耗10点怒气）给目标添加“破甲”状态", "", "", 100},
		{"此效果需要与巫莎琪对话方可生效，给目标添加“破甲”状态", "", whySameCond + "消耗/需要（需要与巫莎琪对话方可）", 0},
		{"（无视招架添加定身状态）", "", "", 100},
		{"提升15%外功招架忽视，给目标添加“破甲”状态", "", "", 100},
		{"此招式只能在地面使用且出招时无法移动，给目标添加“破甲”状态", "", "", 100},
		{"目标每次使用招式都有18%的眩晕2秒", "", "", 18},
		{"攻击时有5%几率使目标减速", "", "", 5},
		{"静若处子，动若脱兔，给目标添加“破甲”状态", "", "", 100},
		{"若4秒内舞剑状态未被打破，则使周围敌人眩晕1秒，同时根据自身舞剑层数获得潜能爆发", "", whySameCond + "若/如果（若4秒内舞剑状态未被打破）", 0},
		{"“坠魔”状态下使用招式时使自身进入“疯魔乱舞”", "", whySameCond + "目标带着别的状态（”状态下）", 0},
	}
	for _, c := range cases {
		cond, chance, why := sameNameGate(c.scan, condTie{})
		if cond != c.cond || chance != c.chance || why != c.why {
			t.Errorf("%q → (%q, %d, %q)，应为 (%q, %d, %q)", c.scan, cond, chance, why, c.cond, c.chance, c.why)
		}
	}
}

// 状态自己的名字 / 描述里的有害写法：是负面（IsDamage 没标的封招、定身这类）；反制攻击者、下一招附带、
// 无法被控制、降的是自己受到的伤害 / 怒气消耗的不算。
func TestHarmfulState(t *testing.T) {
	g, _ := sameFixture(t)
	cases := map[string]struct {
		name string
		desc string
		want bool
	}{
		"buf_h1":  {"阳关三叠（减速）", "", true},
		"buf_h2":  {"焚花烬草", "焚花烬草每秒掉血，且每3秒眩晕1秒", true},
		"buf_h3":  {"霸王临世", "霸王临世不能被击飞，击退，击倒", false},
		"buf_h4":  {"心猿意马", "心猿意马被攻击时，使攻击者减速1秒", false},
		"buf_h5":  {"追星赶月", "下一招攻击附带4秒减速效果", false},
		"buf_h6":  {"开锋", "开锋怒气消耗降低5点", false},
		"buf_h7":  {"赤目焚情", "不可使用招式，按键混乱", true},
		"buf_h8":  {"金钟罩", "金钟罩受到的所有伤害降低30%", false},
		"buf_h9":  {"束缚", "被蛛丝缠住，无法行动", true},
		"buf_h10": {"乱尘", "流失内力", true},
		"buf_h11": {"鸡飞狗跳", "鸡飞狗跳降低250点防御和3%命中", true},
		"buf_h12": {"走火入魔", "每3秒减少25点内力", true},
		"buf_h13": {"癫狂", "攻击自身的敌人会被缴械3秒", false},
		"buf_h14": {"铁布衫", "减少自身受到的伤害20%", false},
		"buf_h15": {"秉烛西窗", "秉烛西窗破除所有防御并且受到的伤害提高15%", true},
	}
	for id, c := range cases {
		g.names[id] = c.name
		if c.desc != "" {
			g.descs[id] = map[int]string{1: c.desc}
		}
		if got := g.harmfulState(id); got != c.want {
			t.Errorf("%s（%s｜%s）harmful=%v，应为 %v", id, c.name, c.desc, got, c.want)
		}
	}
}

// 点名：引号里的名字去掉间隔号 / 括号注记后对；只取点名的句子；对象词只认单边的；没点名的对象看全文。
func TestStateScanAndSide(t *testing.T) {
	if stateName("血·饮") != "血饮" || stateName("阳关三叠（减速）") != "阳关三叠" || stateName("凝神·记号（友）") != "凝神记号" {
		t.Fatalf("核对不上: %q %q", stateName("血·饮"), stateName("阳关三叠（减速）"))
	}
	text := "<font color=\"#FF3030\">饮其血</font>，血斩前方敌人造成{@0:伤害包}；<br>击破敌人招架时，自身获得4层<font color=\"#FFAE00\">“血饮”</font>状态：本套路招式攻击时附带吸血效果。伤害目标则清除1层状态"
	scan, side, named := stateScan(text, "血·饮")
	if !named || side != "self" || scan != "击破敌人招架时，自身获得4层“血饮”" {
		t.Fatalf("点名句: named=%v side=%q %q", named, side, scan)
	}
	if scan, side, named := stateScan("对目标造成伤害，使其减速", "破甲"); named || side != "victim" || scan != "对目标造成伤害，使其减速" {
		t.Fatalf("没点名的用全文: named=%v side=%q %q", named, side, scan)
	}
	if scan, side, named := stateScan("令敌人进入“寂灭”之境，持续6秒。处于“寂灭”之境的敌人每次被攻击，提升攻击者1%伤害", "寂灭"); !named ||
		side != "victim" || scan != "令敌人进入“寂灭”；处于“寂灭”" {
		t.Fatalf("点名两句都取: named=%v side=%q %q", named, side, scan)
	}
	if scan, side, named := stateScan("收刀进入鸣刀状态同时对周围敌人造成伤害包，如果周围敌人未招架，则刀气共鸣，使其无法招架2秒", "鸣刀"); !named ||
		scan != "收刀进入鸣刀状态" {
		t.Fatalf("没加引号的点名: named=%v side=%q %q", named, side, scan)
	} else if side != "self" {
		t.Fatalf("「进入鸣刀状态」主语是出招的人；后面小句的「使其无法招架」是在说别的状态 → self，得 %q", side)
	}
	if _, side, named := stateScan("剑气激荡，简落一击对身前目标造成伤害包；同时给目标添加“云心”：令目标减速。", "云心"); !named || side != "victim" {
		t.Fatalf("引号点名: named=%v side=%q", named, side)
	}
	for scan, want := range map[string]string{
		"击破敌人招架时，给其添加“秉烛西窗”状态":  "victim",
		"为未及招架敌人添加“回浪连拍”状态":     "victim",
		"对身前敌人造成伤害包并添加“潇潇雨歇”状态": "victim",
		"击破敌人招架时：为自身添加3层“缓劲”状态": "self",
		"同时给自己添加“风波胜雪”状态":       "self",
		"并使命中目标减速，同时自身获得“风行”状态": "", // 两边都写了：不取
		"上限为自己最大气血值的10%":        "", // 「为自己」后头没跟挂的动词
		"对目标造成伤害":               "",
	} {
		if got := sideWords(scan); got != want {
			t.Errorf("sideWords(%q) = %q，应为 %q", scan, got, want)
		}
	}
}

// 各等级的依据原文不同（描述里的数变了）、行上其余都一样 → 仍合成一行全等级（依据取最低等级的）。
func TestCollapseIgnoresClause(t *testing.T) {
	g, _ := sameFixture(t)
	g.skillDescs["cs_t_p"] = map[int]string{1: "对目标造成100点伤害，并给目标添加“破甲”状态", 2: "对目标造成200点伤害，并给目标添加“破甲”状态"}
	g.names["buf_CS_t_p"], g.known["buf_CS_t_p"] = "破甲", true
	g.config = func(yield func(string, int, []configRow)) {
		yield("CS_t_p", 1, []configRow{{add: "buf_CS_t_p", source: "config-name", target: "victim", event: "hit", chance: 100, clause: "100"}})
		yield("CS_t_p", 2, []configRow{{add: "buf_CS_t_p", source: "config-name", target: "victim", event: "hit", chance: 100, clause: "200"}})
	}
	rows, _ := g.build()
	if p := rowsOf(rows, "CS_t_p"); len(p) != 1 || p[0].Level != 0 || p[0].Clause != "100" {
		t.Fatalf("依据原文不同不该拆成逐级: %+v", p)
	}
}

// 点名的细则：写「不再获得」它的句子不算点名；依据只到名字为止（后头「受击时承受额外伤害」是状态的
// 说明，不关它）；名字前头紧挨着挂的动词也算点名；条件闸只看没激活时的基础描述（红字是激活后才有的）。
func TestSameNameRowNamedDetails(t *testing.T) {
	g, defs := sameFixture(t)
	hit := skilldata.Definition{IsDamage: 1}
	add := func(id, name string, harm bool) {
		defs[id], g.known[id], g.names[id] = fakeBuff{life: 5000, visible: true, harm: harm}, true, name
		g.ids = append(g.ids, id)
	}
	text := func(skill, desc string) { g.skillDescs[skill] = map[int]string{1: desc} }

	add("buf_CS_t_o", "潇潇雨歇", true)
	text("cs_t_o", "对身前敌人造成伤害包并添加“潇潇雨歇”状态；招式变更为远程单体招式可击落空中未招架目标，不再获得“潇潇雨歇”状态，命中空中目标时为自身添加一层“雨柔”状态")
	if row := g.sameNameRow("CS_t_o", 1, hit, "buf_CS_t_o", sameBuff(g, "buf_CS_t_o"), false); row.why != "" || row.target != "victim" || row.cond != "" ||
		row.clause != "对身前敌人造成伤害包并添加“潇潇雨歇”" {
		t.Fatalf("「不再获得」的那句不算点名，空中目标那点不关它: %+v", row)
	}

	add("buf_wx_t_r", "万雷破空", true)
	text("wx_t_r", "对周围5米范围内的所有目标造成485点伤害,并造成\"万雷破空\"状态,每次受击时承受额外3点阳伤害,持续12秒")
	if row := g.sameNameRow("wx_t_r", 1, hit, "buf_wx_t_r", sameBuff(g, "buf_wx_t_r"), false); row.why != "" || row.target != "victim" {
		t.Fatalf("状态自己的说明里的「受击时」不关它: %+v", row)
	}

	add("buf_CS_t_s", "孽", true)
	text("cs_t_s", "招式命中未招架敌人，给其添加孽：持续10秒，叠加至3层后爆发，进入昏迷2秒")
	if row := g.sameNameRow("CS_t_s", 1, hit, "buf_CS_t_s", sameBuff(g, "buf_CS_t_s"), false); row.why != "" || row.target != "victim" || row.cond != "unparried" {
		t.Fatalf("名字前头紧挨着挂的动词也算点名；后头的「叠加至」不关它: %+v", row)
	}

	// 后续状态的显示名就是招式名、描述里点不到名：招式描述写到它的效果才开（twinEvidence）；效果对不上的关着。
	add("buf_CS_t_v", "裂帛", false)
	add("buf_CS_t_v_01", "裂帛", true)
	g.descs["buf_CS_t_v_01"] = map[int]string{1: "裂帛自动冲锋速度和距离降低"}
	add("buf_CS_t_v_02", "裂帛", true)
	g.descs["buf_CS_t_v_02"] = map[int]string{1: "裂帛被攻击时减少40%伤害"}
	text("cs_t_v", "裂帛：对目标造成伤害包； 蚀锋：招式命中目标后，降低目标冲锋速度和距离。")
	if row := g.sameNameRow("CS_t_v", 1, hit, "buf_CS_t_v_01", sameBuff(g, "buf_CS_t_v_01"), false); row.why != "" || row.target != "victim" || row.event != "hit" {
		t.Fatalf("招式描述写了它的效果 → 同根开着（负面 → 目标）: %+v", row)
	}
	if row := g.sameNameRow("CS_t_v", 1, hit, "buf_CS_t_v_02", sameBuff(g, "buf_CS_t_v_02"), false); row.why != whySameTwin {
		t.Fatalf("效果对不上 → 关着: %+v", row)
	}
	if g.twinEvidence("裂帛：对目标造成伤害包", "buf_CS_t_v_01") {
		t.Fatalf("只有招式名对得上（状态名就是招式名）、通用词（伤害）对得上不算证据")
	}
	// 与根不同名的后续状态：通用词（自身、伤害、无法）对得上也不算证据（风月无边那种）。
	add("buf_CS_t_w", "叱咤", false)
	add("buf_CS_t_w_2", "风月无边", false)
	g.descs["buf_CS_t_w_2"] = map[int]string{1: "风月无边被攻击时，减少40%伤害，减少的伤害恢复为自身气血"}
	text("cs_t_w", "风羞月晕，对目标造成伤害包； 同时自身获得“叱咤”状态：存在5秒，施展招式【叱咤风云】时，射程增加一倍，触发后清除。")
	if row := g.sameNameRow("CS_t_w", 1, hit, "buf_CS_t_w_2", sameBuff(g, "buf_CS_t_w_2"), false); row.why != whySameTwin {
		t.Fatalf("效果对不上 → 没点名，关着: %+v", row)
	}

	// 没点名的自身状态带招架条件：描述把条件系在自身上的才取，说的是对目标效果的关着。
	add("buf_CS_t_x", "加速", false)
	g.descs["buf_CS_t_x"] = map[int]string{1: "加速增加10%移动速度，持续5秒"}
	text("cs_t_x", "海水直下万里深，谁人不言此离苦。持剑挥扫前面敌人，对身前5米范围内敌人造成伤害包，命中未招架敌人自身可获得人遥海深状态，提升自身移动速度10%，持续5秒。")
	if row := g.sameNameRow("CS_t_x", 1, hit, "buf_CS_t_x", sameBuff(g, "buf_CS_t_x"), false); row.why != "" || row.target != "self" || row.cond != "unparried" {
		t.Fatalf("「命中未招架敌人自身可获得」条件系在自身上 → 带着条件开: %+v", row)
	}
	for _, s := range []string{
		"蛇伏于泥，终莫受施，斩击周围敌人造成伤害包； 招式可击飞未招架目标。",
		"提枪纵马，驾龙翻云。跃马舞枪，对周围5米范围内敌人造成伤害包，招式第1击撞退并击晕未招架的敌人，随后舞枪不断击飞未招架的敌人，施展该招式时自身黄霸体。",
		"马鸣风萧萧，云下乡土遥。四方舞扇，对周围6米范围内敌人造成伤害包； 招式可击倒未招架目标，且命中未招架目标后，变招为【风淡云闲】。",
	} {
		add("buf_CS_t_y", "人遥海深", false)
		text("cs_t_y", s)
		if row := g.sameNameRow("CS_t_y", 1, hit, "buf_CS_t_y", sameBuff(g, "buf_CS_t_y"), false); row.why != whySameCondSelf {
			t.Fatalf("招架条件说的是对目标的效果，自身这一份带不带没写 → 关着（%s）: %+v", s[:12], row)
		}
	}
	// 话头（「命中未招架目标时：」）管到句尾：跟着「自身添加」或直接「获得」的，条件系在自身上。
	add("buf_CS_t_y5", "缓劲", false)
	text("cs_t_y5", "挥刀劈砍，命中未招架目标时：自身添加3层“缓劲”")
	if row := g.sameNameRow("CS_t_y5", 1, hit, "buf_CS_t_y5", sameBuff(g, "buf_CS_t_y5"), false); row.why != "" || row.cond != "unparried" {
		t.Fatalf("话头「命中未招架目标时：」＋自身添加 → 带条件: %+v", row)
	}
	add("buf_CS_t_y6", "开锋", false)
	text("cs_t_y6", "横扫前方15米内敌方造成伤害包，命中未招架敌方时，获得一层开锋")
	if row := g.sameNameRow("CS_t_y6", 1, hit, "buf_CS_t_y6", sameBuff(g, "buf_CS_t_y6"), false); row.why != "" || row.target != "self" || row.cond != "unparried" {
		t.Fatalf("「命中未招架敌方时，获得一层开锋」：敌方是被打的、获得的是自己 → 给自身、带着条件: %+v", row)
	}
	// 点了名的：招架是同一句里别的效果的就不带这个条件。
	add("buf_CS_t_yy", "因果定", false)
	text("cs_t_yy", "对周身5米范围内敌人造成伤害包，击倒未招架的敌人，并且给自身添加“因果定”")
	if row := g.sameNameRow("CS_t_yy", 1, hit, "buf_CS_t_yy", sameBuff(g, "buf_CS_t_yy"), false); row.why != "" || row.target != "self" || row.cond != "" {
		t.Fatalf("「击倒未招架的敌人，并且给自身添加」→ 招架不是它的条件: %+v", row)
	}

	// 「击破 / 破防」＝破防（引擎 broke；2026-12-20 裁决两条：这一击把招架值打到 0，或用虚招命中正在招架的敌人）：
	// 记成条件、行开着（血·饮、暗劲这种）。
	add("buf_CS_t_yy2", "血饮", true)
	text("cs_t_yy2", "击破敌人招架时，自身获得4层“血饮”")
	if row := g.sameNameRow("CS_t_yy2", 1, hit, "buf_CS_t_yy2", sameBuff(g, "buf_CS_t_yy2"), false); row.why != "" || row.cond != "broke" || row.target != "self" {
		t.Fatalf("破防 → Cond=broke、给自身: %+v", row)
	}
	// 虚招的光写「击破」（「击破」后头不是招架的）也是破防——同一条裁决的第②条；实招这么写的不认，照旧关着
	// 要人读一句。后者留下「招架」，「妄图招架」照旧落 parried。
	feint := skilldata.Definition{IsDamage: 1, EffectType: skilldata.SkillEffectTypeFeint}
	add("buf_CS_t_yy3", "摄魂", true)
	text("cs_t_yy3", "击破心存侥幸想防住九阴白骨爪对手,趁对手防守之际,直抓对方头顶注入阴毒内劲后将对方抛出,造成{@0:伤害包}，对方内息会被这股阴气扰乱")
	if row := g.sameNameRow("CS_t_yy3", 1, feint, "buf_CS_t_yy3", sameBuff(g, "buf_CS_t_yy3"), false); row.why != "" || row.cond != "broke" || row.target != "victim" {
		t.Fatalf("虚招的光写「击破…对手」→ Cond=broke、给目标: %+v", row)
	}
	if row := g.sameNameRow("CS_t_yy3", 1, hit, "buf_CS_t_yy3", sameBuff(g, "buf_CS_t_yy3"), false); row.why != whySameCond+"破防（击破）" || row.cond != "" {
		t.Fatalf("实招的光写「击破」不认 → 关着写原因: %+v", row)
	}
	add("buf_CS_t_yy4", "失魂刀法刀伤", true)
	text("cs_t_yy4", "刀法简落，轻扬上削对前方敌人造成{@0:伤害包}；对方妄图招架只会被击破，并受到失魂刀法刀伤，在一段时间内持续受到伤害。")
	if row := g.sameNameRow("CS_t_yy4", 1, feint, "buf_CS_t_yy4", sameBuff(g, "buf_CS_t_yy4"), false); row.why != "" || row.cond != "broke" || row.target != "victim" {
		t.Fatalf("虚招的「妄图招架只会被击破」→ Cond=broke（不带 parried）、给目标: %+v", row)
	}
	// 虚招不会被招架住（引擎 skillclass.go：举架的人挨虚招是破架）：「妄图招架之敌」在虚招的行上是破防（broke），
	// 实招的照旧是被招架住的那一击（parried）；虚招里还写着「招架住」的落空，关着要人读一句。
	add("buf_CS_t_yy6", "震伤", true)
	text("cs_t_yy6", "绝情一击，势如破竹，对前方敌人造成{@0:伤害包}；妄图招架之敌，会被气劲“震伤”并暂时无力出招。")
	if row := g.sameNameRow("CS_t_yy6", 1, feint, "buf_CS_t_yy6", sameBuff(g, "buf_CS_t_yy6"), false); row.why != "" || row.cond != "broke" || row.target != "victim" {
		t.Fatalf("虚招的「妄图招架之敌」→ Cond=broke、给目标: %+v", row)
	}
	if row := g.sameNameRow("CS_t_yy6", 1, hit, "buf_CS_t_yy6", sameBuff(g, "buf_CS_t_yy6"), false); row.why != "" || row.cond != "parried" || row.target != "victim" {
		t.Fatalf("实招的「妄图招架之敌」→ Cond=parried、给目标: %+v", row)
	}
	add("buf_CS_t_yy7", "破甲", true)
	text("cs_t_yy7", "对目标造成{@0:伤害包}，招架住这一击的敌人会被震伤")
	if row := g.sameNameRow("CS_t_yy7", 1, feint, "buf_CS_t_yy7", sameBuff(g, "buf_CS_t_yy7"), false); row.why != whySameFeintParried || row.cond != "" {
		t.Fatalf("虚招里的「招架住」落空 → 关着写原因: %+v", row)
	}
	// 实招里两种写法都有（没点名的负面行，依据是全文）：认得出的一半摘成 broke，摘不出的一半（光写「击破」）留着
	// 关行——不因为行上已经有了 broke 就把没判过的那半句一并摘掉。
	add("buf_CS_t_yy5", "摄魂重", true)
	text("cs_t_yy5", "击破敌人招架后造成{@0:伤害包}；击破妄图防守的对手时额外使其减速")
	if row := g.sameNameRow("CS_t_yy5", 1, hit, "buf_CS_t_yy5", sameBuff(g, "buf_CS_t_yy5"), false); row.why != whySameCond+"破防（击破）" || row.cond != "" {
		t.Fatalf("实招里摘不出的「击破」不能被同类的摘法带走 → 关着写原因: %+v", row)
	}

	// 「自身 / 目标存在“X”」：名字在同一套路里对得上唯一状态号的记成 buff: / tbuff:；对不上、或对上不止一个、
	// 就是这一行自己要挂的状态、那一句说的是效果强多少的，原样留着。
	add("buf_CS_t_mz", "梦寐", false)
	for _, c := range []struct {
		scan, self, left string
		conds            []string
	}{
		{"自身存在“梦寐”状态时，每击会给目标添加1层“睡意”", "", "，每击会给目标添加1层“睡意”", []string{"buff:buf_CS_t_mz"}},
		{"若目标身上存在“梦寐”，则将其击飞", "", "，则将其击飞", []string{"tbuff:buf_CS_t_mz"}},
		// v1.8（extconds.go）：否定、层数、没写主语的「当 / 若」起头、没加引号的。
		{"若目标不存在“梦寐”，则将其击飞", "", "，则将其击飞", []string{"ntbuff:buf_CS_t_mz"}},
		{"当存在“梦寐”时，阵法开启", "", "，阵法开启", []string{"buff:buf_CS_t_mz"}},
		{"若当前目标存在5层及以上“梦寐”状态，则使其昏迷", "", "，则使其昏迷", []string{"tbuffn:buf_CS_t_mz:5"}},
		{"若其自身“梦寐”已叠加至5层及以上，则使其昏迷", "", "，则使其昏迷", []string{"tbuffn:buf_CS_t_mz:5"}},
		{"若敌人存在梦寐时，阵法开启", "", "时，阵法开启", []string{"tbuff:buf_CS_t_mz"}},
		{"自身有30%几率为目标添加“梦寐”", "", "自身有30%几率为目标添加“梦寐”", nil}, // 「有」后头不是名字
		{"“梦寐”状态下使用招式时使自身进入“疯魔乱舞”", "", "使用招式时使自身进入“疯魔乱舞”", []string{"buff:buf_CS_t_mz"}},
		{"若目标存在“没有的状态”，则将其击飞", "", "若目标存在“没有的状态”，则将其击飞", nil},
		{"若自身存在“梦寐”时，阵法开启", "buf_CS_t_mz", "若自身存在“梦寐”时，阵法开启", nil},
		{"若自身存在“梦寐”，则招式对敌减速效果更佳", "", "若自身存在“梦寐”，则招式对敌减速效果更佳", nil},
		{"自身存在“梦寐”状态时定身效果为5秒", "", "自身存在“梦寐”状态时定身效果为5秒", nil}, // 说的是效果多久，不是挂不挂
	} {
		left, conds := g.takeNamedConds("CS_t_mz03", c.scan, c.self, nil, condTie{})
		if left != c.left || strings.Join(conds, ",") != strings.Join(c.conds, ",") {
			t.Errorf("%q → (%q, %v)，应为 (%q, %v)", c.scan, left, conds, c.left, c.conds)
		}
	}

	// 点名句没写给谁的（「添加"啄目争珠"」）按性质：IsDamage 的给目标。
	add("buf_wx_t_z", "啄目争珠", true)
	text("wx_t_z", "造成118点伤害,添加\"啄目争珠\"")
	if row := g.sameNameRow("wx_t_z", 1, hit, "buf_wx_t_z", sameBuff(g, "buf_wx_t_z"), false); row.why != "" || row.target != "victim" {
		t.Fatalf("点名句没写对象 → 不压过性质: %+v", row)
	}

	// 「命中敌人时可获得」：敌人是被打的，获得的是自己（云愁）。
	add("buf_CS_t_yc", "云愁", false)
	text("cs_t_yc", "翻身掠击，对前方敌人造成伤害包； 招式命中敌人时可获得一层“云愁”")
	if row := g.sameNameRow("CS_t_yc", 1, hit, "buf_CS_t_yc", sameBuff(g, "buf_CS_t_yc"), false); row.why != "" || row.target != "self" || row.cond != "" {
		t.Fatalf("「命中敌人时可获得一层“云愁”」→ 给自身、不带条件: %+v", row)
	}
	// 「根据自身星图状态层数添加」：自身是数量的依据，负面照给目标（截江）。
	add("buf_CS_t_jj", "截江", true)
	text("cs_t_jj", "对周围敌人造成伤害包，并根据自身星图状态层数添加对应层数的截江状态")
	if row := g.sameNameRow("CS_t_jj", 1, hit, "buf_CS_t_jj", sameBuff(g, "buf_CS_t_jj"), false); row.why != "" || row.target != "victim" {
		t.Fatalf("「根据自身…添加」不是给自己 → 按性质给目标: %+v", row)
	}
	// 没点名的自身状态，「每次使用招式后」挂出招：同文另一句的「命中目标后」说的是别的那一份（锋霜影雪的根）。
	add("buf_CS_t_ff", "裂帛", false)
	g.descs["buf_CS_t_ff"] = map[int]string{1: "裂帛提升冲锋速度和距离"}
	text("cs_t_ff", "冲锋招式，连环削刺对目标造成伤害包； 唯快不攻：每次使用招式后，提升自身冲锋速度和距离； 不攻自溃：招式命中目标后，降低目标冲锋速度和距离。")
	if row := g.sameNameRow("CS_t_ff", 1, hit, "buf_CS_t_ff", sameBuff(g, "buf_CS_t_ff"), false); row.why != "" || row.target != "self" || row.event != "cast" {
		t.Fatalf("「每次使用招式后」→ 出招挂: %+v", row)
	}
}

// 给谁按描述里的对象词（2026-12-18 用户的尺子）：给自身 / 使自身 / 自身 / 给自己 / 以自己为目标 → 自身；给目标 /
// 为目标 / 目标 / 给其 / 给敌方 → 对方。点名的看名字那一小句；没点名的看全文，全文的对象词与负面 / 增益相反时，
// 状态自己写了效果的照负面 / 增益，只写了名字的关着。己方（队伍 / 同阵营多人）、范围内 / 阵法 / 琴的敌对目标、
// 只给第一个目标——引擎没有这三种挂法，关着写明。
func TestSideKeywords(t *testing.T) {
	for clause, want := range map[string]string{
		"并给敌人添加“坠落”":        "victim",
		"给目标添加“采薇”":         "victim",
		"使其封招3秒":            "victim",
		"命中目标后为其添加“惊蛇”":     "victim",
		"自身获得“狂乱”效果":        "self",
		"招式命中未招架目标时为自己添加一层": "self",
		"施展后自身加持":           "self",
		"以自己为目标":            "self",
		"对目标造成伤害后自身获得":      "self", // 时间句里的目标是被打的
		"使用招式后，自身内力不断流失":    "self",
		"自己前5秒内发生闪避，则造成击倒":  "", // 自己是条件的当事人，不是获得者
		"命中敌人时可获得一层":        "", // 时间句里的敌人是被打的：获得的是谁交给 sideOf 的主语判法
		"根据自身星图状态层数添加对应层数的": "", // 自身是数量的依据
		"对自身周围的敌人造成伤害并添加":   "", // 两边都写
		"并造成":       "", // 都没写
		"施展后周围队友获得": sideAlly,
		"在天盘剑阵中：自身及队友获得": sideAlly,
	} {
		if got := kwSide(clause); got != want {
			t.Errorf("kwSide(%q) = %q，应为 %q", clause, got, want)
		}
	}
	if _, side, named := stateScan("使目标进入“寂灭”之境，持续6秒", "寂灭"); !named || side != "victim" {
		t.Fatalf("「使目标进入」是给对方: named=%v side=%q", named, side)
	}

	g, defs := sameFixture(t)
	hit := skilldata.Definition{IsDamage: 1}
	add := func(id, name string, harm bool, desc string) skilldata.BuffDefinition {
		defs[id], g.known[id], g.names[id] = fakeBuff{life: 5000, visible: true, harm: harm}, true, name
		g.ids = append(g.ids, id)
		if desc != "" {
			g.descs[id] = map[int]string{1: desc}
		}
		return sameBuff(g, id)
	}
	text := func(skill, desc string) { g.skillDescs[skill] = map[int]string{1: desc} }
	row := func(skill, id string, def skilldata.BuffDefinition) configRow {
		return g.sameNameRow(skill, 1, hit, id, def, false)
	}

	// 点名的：名字那一小句只写了一边的，不带「获得 / 添加」也照判（此前说不上的按性质）。
	kw1 := add("buf_CS_t_kw1", "落梅", false, "落梅闪避提高10%")
	text("cs_t_kw1", "对目标附加“落梅”状态，持续5秒")
	if r := row("CS_t_kw1", "buf_CS_t_kw1", kw1); r.why != "" || r.target != "victim" || r.event != "hit" {
		t.Fatalf("「对目标附加“落梅”」→ 给对方: %+v", r)
	}
	kw2 := add("buf_CS_t_kw2", "剑域", true, "剑域受到的伤害降低20%")
	text("cs_t_kw2", "施展后自身加持“剑域”，受到的伤害降低20%")
	if r := row("CS_t_kw2", "buf_CS_t_kw2", kw2); r.why != "" || r.target != "self" || r.event != "cast" {
		t.Fatalf("「自身加持“剑域”」→ 给自身、出招挂: %+v", r)
	}

	// 没点名的：全文只写了对面、状态自己写了效果的 → 对面的对象词是别的效果的，照负面 / 增益开着。
	kw3 := add("buf_CS_t_kw3", "赤目焚情", true, "不可使用招式，按键混乱")
	text("cs_t_kw3", "狂嘶怒吼，对周围目标造成伤害包，并添加封招和键位错乱效果，持续3秒；自身获得“狂乱”效果：增加30%本套路招式伤害和50%移动速度，持续12秒")
	if r := row("CS_t_kw3", "buf_CS_t_kw3", kw3); r.why != "" || r.target != "victim" || r.event != "hit" || r.cond != "" {
		t.Fatalf("负面、全文写了「自身获得“狂乱”」→ 照负面给目标: %+v", r)
	}
	kw4 := add("buf_CS_t_kw4", "寒光浮动", false, "处于此区域时自身【寒光浮动】变换为近身群体招式")
	text("cs_t_kw4", "剑气激荡，简落一击对身前目标造成伤害包；同时给目标添加“云心”：令目标减速。")
	if r := row("CS_t_kw4", "buf_CS_t_kw4", kw4); r.why != "" || r.target != "self" || r.event != "hit" {
		t.Fatalf("增益、全文写了「给目标添加“云心”」→ 照增益给自身: %+v", r)
	}
	// 只写了名字的没法判：关着。
	kw5 := add("buf_CS_t_kw5", "破军", false, "破军")
	text("cs_t_kw5", "连斩目标造成伤害包；招式每次命中未招架目标都获得1层“武曲”状态：提升100点外功防御和10点内功防御，可叠加49层，持续14秒")
	if r := row("CS_t_kw5", "buf_CS_t_kw5", kw5); r.why != "招式的同名状态：全文只写了给对方，状态又是自身、自己又没写效果——给谁两可" {
		t.Fatalf("只写了名字、全文只写了给对方 → 两可: %+v", r)
	}
	for id, nameOnly := range map[string]bool{"buf_CS_t_kw3": false, "buf_CS_t_kw5": true} {
		if got := g.nameOnly(id); got != nameOnly {
			t.Errorf("nameOnly(%s) = %v，应为 %v", id, got, nameOnly)
		}
	}
	// 全文一个对方词都没有、只写了自身的：负面也在自己身上。
	kw6 := add("buf_CS_t_kw6", "走火入魔", true, "本招式攻击力减半")
	text("cs_t_kw6", "使用招式后，自身内力不断流失，持续15秒")
	if r := row("CS_t_kw6", "buf_CS_t_kw6", kw6); r.why != "" || r.target != "self" || r.event != "cast" {
		t.Fatalf("负面、全文只写了自身 → 给自身: %+v", r)
	}
	// 没点名的带着几率开着：几率写在对面那一份小句里的不是挂它的条件。
	kw7 := add("buf_CS_t_kw7", "花袭", true, "眼花缭乱，内外功命中率降低30%")
	text("cs_t_kw7", "对目标造成伤害包；攻击时，有30%几率为自身添加“花意”状态：内外功命中率提升30%，持续3秒")
	if r := row("CS_t_kw7", "buf_CS_t_kw7", kw7); r.why != "招式的同名状态：没点名，招架 / 几率写的是对自身那一份的——这一份带不带没写" {
		t.Fatalf("几率是「为自身添加“花意”」的 → 关着: %+v", r)
	}
	kw8 := add("buf_CS_t_kw8", "花袭", true, "眼花缭乱，内外功命中率降低30%")
	text("cs_t_kw8", "对目标造成伤害包；攻击时，有30%几率使目标内外功命中率降低30%，持续3秒")
	if r := row("CS_t_kw8", "buf_CS_t_kw8", kw8); r.why != "" || r.target != "victim" || r.chance != 30 {
		t.Fatalf("几率写在对目标那一份 → 带着几率给目标: %+v", r)
	}

	// 己方（队伍 / 同阵营多人，v1.13：引擎有 allies:R / mates:R / aimed）：出招给 R 米内的队友各一份——半径取描述的
	// 「N 米」、没写取招式形状、都写不出的关着；「自身不回」是 mates；以选定点为圆心的那一片关着。负面状态描述里的
	// 「队友」是持有者那边的（悬针），不算。
	// 效果的——不算自身，关着。负面状态描述里的「队友」是持有者那边的（悬针），不算。
	kw9 := add("buf_CS_t_kw9", "天鼓雷音如来印-光环", false, "使周围20米范围内小队队友每秒获得5点怒气")
	text("cs_t_kw9", "结天鼓雷音如来印：对选中范围内敌人造成伤害包，并使其定身5秒；同时使周围20米范围内小队队友每秒获得5点怒气，持续5秒。（自身不回）")
	if r := row("CS_t_kw9", "buf_CS_t_kw9", kw9); r.why != "" || r.target != "mates:20" || r.event != "cast" {
		t.Fatalf("状态描述写了「小队队友」、描述写了 20 米、自身不回 → 出招给 20 米内队友（不含自己）: %+v", r)
	}
	kw10 := add("buf_CS_t_kw10", "同御", false, "同御受到的伤害降低10%")
	text("cs_t_kw10", "对目标造成伤害包；施展后周围队友获得“同御”状态")
	if r := row("CS_t_kw10", "buf_CS_t_kw10", kw10); r.why != whySameAllyRadius {
		t.Fatalf("名字那一小句写了「周围队友获得」、范围写不出多少米 → 关着: %+v", r)
	}
	kw11 := add("buf_CS_t_kw11", "buf_CS_t_kw11", false, "")
	text("cs_t_kw11", "一击脱手，共造成约25点伤害,并提高己方伤害10%持续7秒")
	if r := row("CS_t_kw11", "buf_CS_t_kw11", kw11); r.why != whySameAllyRadius {
		t.Fatalf("没写效果、招式描述写了「提高己方伤害」→ 给己方，关着: %+v", r)
	}
	kw12 := add("buf_CS_t_kw12", "杯邀五老峰", false, "持续回复怒气及内力")
	text("cs_t_kw12", "不独而独，自立之势。对选定范围内敌人造成伤害包。此招式亦将为选定目标范围内的所有队友5秒内持续回复怒气及内力。")
	if r := row("CS_t_kw12", "buf_CS_t_kw12", kw12); r.why != whySameAllyArea {
		t.Fatalf("给的是选定目标范围内的队友 → 以选定点为圆心的一片，关着: %+v", r)
	}
	kw9b := add("buf_CS_t_kw9b", "知音难觅（友）", false, "知音难觅（友）：招式内力消耗降低50%")
	text("cs_t_kw9b", "对队友使用，恢复其一定量气血并将目标与自身互相共鸣，进入10秒的知音难觅（友）状态")
	friend := skilldata.Definition{TargetShape: skilldata.Shape{Kind: 3, Para1: 180, Para2: 10}} // 对友方的单体技（非伤害）
	if r := g.sameNameRow("CS_t_kw9b", 1, friend, "buf_CS_t_kw9b", kw9b, false); r.why != "" || r.target != "aimed" || r.event != "cast" {
		t.Fatalf("单体技对队友使用 → 出招挂给选中的那一个人（aimed）: %+v", r)
	}
	add("buf_CS_t_kw9c", "兼济天下", false, "下次被攻击时额外减免6%伤害")
	text("cs_t_kw9c", "释放招式时自己及周围队友持续获得1层兼济天下状态；处于禁地中时效果翻倍")
	area := skilldata.Definition{TargetShape: skilldata.Shape{Kind: 1, Para2: 6}, HitShape: skilldata.Shape{Kind: 1, Para2: 6}}
	if r := g.sameNameRow("CS_t_kw9c", 1, area, "buf_CS_t_kw9c", sameBuff(g, "buf_CS_t_kw9c"), false); r.why != "" || r.target != "allies:6" || r.event != "cast" {
		t.Fatalf("周围队友、描述没写多少米 → 取招式形状的半径: %+v", r)
	}
	// 选目标的范围（TargetShape）不是效果范围：效果 7 米、能点 50 米的按 7 米。
	far := skilldata.Definition{TargetShape: skilldata.Shape{Kind: 1, Para2: 50}, HitShape: skilldata.Shape{Kind: 1, Para2: 7}}
	if r := g.sameNameRow("CS_t_kw9c", 1, far, "buf_CS_t_kw9c", sameBuff(g, "buf_CS_t_kw9c"), false); r.why != "" || r.target != "allies:7" {
		t.Fatalf("没写多少米的按效果范围（HitShape）的半径，不按选目标的范围: %+v", r)
	}
	// 没点名的行、己方那几句点着引号点了名的（「为队友附加“袍飞千年鹤”状态”，名字对不对得上状态号都一样）：
	// 己方那一份是那个状态，不是这一行的——不走己方这条路。
	dr3 := add("buf_CS_t_dr3", "醉赋", false, "")
	text("cs_t_dr3", "对周围敌方造成伤害包。处于禁地中时，可将周围7米内所有敌方聚拢并击晕。并为自身20米范围内队友附加5秒的“袍飞千年鹤”状态：免疫击飞击倒击退：同时招式变幻。")
	around := skilldata.Definition{IsDamage: 1, TargetShape: skilldata.Shape{Kind: 1, Para2: 7}, HitShape: skilldata.Shape{Kind: 1, Para2: 7}}
	if r := g.sameNameRow("CS_t_dr3", 1, around, "buf_CS_t_dr3", dr3, false); r.target == "allies:20" {
		t.Fatalf("己方那一句点名的是别的状态（袍飞千年鹤）→ 这一行不按己方开: %+v", r)
	}
	// 整招的场合（只能在禁地中使用）不在己方句里的，也带到这一行上。
	dr4 := add("buf_CS_t_dr4", "同御", false, "持续回复怒气及内力")
	text("cs_t_dr4", "对选定范围内敌人造成伤害包。此招式亦将为周围队友5秒内持续回复怒气及内力。此招式只能在禁地中使用")
	if r := g.sameNameRow("CS_t_dr4", 1, area, "buf_CS_t_dr4", dr4, false); r.why != "" || r.target != "allies:6" || r.cond != "clone" {
		t.Fatalf("整招只能在禁地中使用 → 出招给 6 米内队友、带 clone: %+v", r)
	}
	// 「与队友一起」「目标与自身互相共鸣」：挂给选中的那一个人的同时，自己也一份（configRows 出两行）。
	kw9d := add("buf_CS_t_kw9d", "蛇蟠蚓结", false, "闪避提高，移动速度提高")
	text("cs_t_kw9d", "与一个友方单位一起提高5%闪避,并且移动30%提升(需要队友),持续8秒")
	if r := g.sameNameRow("CS_t_kw9d", 1, friend, "buf_CS_t_kw9d", kw9d, false); r.why != "" || r.target != "aimed" || r.also != "self" {
		t.Fatalf("与队友一起 → 挂给选中的那一个人、自己也一份: %+v", r)
	}
	kw9e := add("buf_CS_t_kw9e", "悬丝断脉", false, "持续恢复气血")
	text("cs_t_kw9e", "暗器技能，对友方使用可持续恢复气血，每秒30点持续10秒")
	if r := g.sameNameRow("CS_t_kw9e", 1, friend, "buf_CS_t_kw9e", kw9e, false); r.why != "" || r.target != "aimed" || r.also != "" {
		t.Fatalf("只写给队友的（对友方使用）不给自己: %+v", r)
	}
	if r := g.sameNameRow("CS_t_kw9b", 1, friend, "buf_CS_t_kw9b", kw9b, false); r.also != "self" {
		t.Fatalf("「目标与自身互相共鸣」→ 自己也一份: %+v", r)
	}
	// 伤害技的「选中」是打谁：不按 aimed 挂；伤害技的形状是给敌人画的，不当队友范围的半径。
	dr1 := add("buf_CS_t_dr1", "buf_CS_t_dr1", false, "")
	text("cs_t_dr1", "一击脱手，共造成约25点伤害,并提高己方伤害10%持续7秒")
	pick := skilldata.Definition{IsDamage: 1, TargetShape: skilldata.Shape{Kind: 1, Para2: 3}, HitShape: skilldata.Shape{Kind: 1, Para2: 3}} // 形状也是圆的、有半径
	if r := g.sameNameRow("CS_t_dr1", 1, pick, "buf_CS_t_dr1", dr1, false); r.why != whySameAllyRadius {
		t.Fatalf("伤害技写着「提高己方伤害」、没写多少米 → 不挂给选中的那个人，关着: %+v", r)
	}
	// 伤害技点人（单体、要选目标）也不按 aimed 挂。
	solo := skilldata.Definition{IsDamage: 1, TargetShape: skilldata.Shape{Kind: 1, Para2: 3}}
	if r := g.sameNameRow("CS_t_dr1", 1, solo, "buf_CS_t_dr1", dr1, false); r.target == "aimed" {
		t.Fatalf("伤害技点人（单体）也不按 aimed 挂: %+v", r)
	}
	// 没点名的行：条件只看写给己方的那几句——别的句子里的「未招架的敌人」不是这一行的条件。
	dr2 := add("buf_CS_t_dr2", "腾龙", false, "受到的伤害降低20%")
	text("cs_t_dr2", "跃马舞枪，对周围5米范围内敌人造成伤害包，招式第1击撞退并击晕未招架的敌人。\n出招时，自身激发出龙啸效果，可使自身及周围5米最多5名队友受到的伤害降低20%，持续5秒。")
	lance := skilldata.Definition{IsDamage: 1, TargetShape: skilldata.Shape{Kind: 1, Para2: 5}, HitShape: skilldata.Shape{Kind: 1, Para2: 5}}
	if r := g.sameNameRow("CS_t_dr2", 1, lance, "buf_CS_t_dr2", dr2, false); r.why != "" || r.target != "allies:5" || r.cond != "" {
		t.Fatalf("给己方的那一句没写条件 → 出招给 5 米内队友，不带别的句子里的「未招架」: %+v", r)
	}
	// 点地技（命中区在选定的那一点）：文本没说「周围」的、没写多少米的都关着（形状上的半径是能点多远）。
	pt1 := add("buf_CS_t_pt1", "梅骨", false, "免疫移动限制")
	text("cs_t_pt1", "冰清真气，荡漾洗涤，为自身及周围的友方提高身法，并祛除移动限制。")
	ground := skilldata.Definition{TargetShape: skilldata.Shape{Kind: 1, Para2: 20}, HitShape: skilldata.Shape{Kind: 11, Para2: 5}}
	if r := g.sameNameRow("CS_t_pt1", 1, ground, "buf_CS_t_pt1", pt1, false); r.why != whySameAllyArea {
		t.Fatalf("点地技、文本没写多少米 → 关着: %+v", r)
	}
	// 升级版括注里套着一层括号的（「巫莎琪（77,-124）咨询获取“筋经蜕武”效果方可生效」）：不认套括号的写法抹到里层的「）」
	// 就停，留下的半截「咨询获取“筋经蜕武”…」会跟后头写给队友的那一句连在一起，引号里的名字被当成点了别的状态。
	pt2 := add("buf_CS_t_pt2", "雪胎梅骨", false, "身法提高")
	text("cs_t_pt2", "对敌人造成伤害包（激活此效果需与巫墟宗派深处山鬼地窟的巫莎琪（77,-124）咨询获取“筋经蜕武”效果方可生效），同时使周围队友获得护盾、免疫击飞")
	circle := skilldata.Definition{TargetShape: skilldata.Shape{Kind: 1, Para2: 6}, HitShape: skilldata.Shape{Kind: 1, Para2: 6}}
	if r := g.sameNameRow("CS_t_pt2", 1, circle, "buf_CS_t_pt2", pt2, false); r.why != "" || r.target != "allies:6" {
		t.Fatalf("括注里套括号：整段抹掉，后头写给队友的那一句照按己方开: %+v", r)
	}
	seal := skilldata.Definition{IsDamage: 1, TargetShape: skilldata.Shape{Kind: 1, Para2: 20}, HitShape: skilldata.Shape{Kind: 11, Para2: 8}}
	if r := g.sameNameRow("CS_t_kw9", 1, seal, "buf_CS_t_kw9", kw9, false); r.why != "" || r.target != "mates:20" {
		t.Fatalf("点地技给队友的那一份写了「周围 N 米」的照开: %+v", r)
	}
	kw13 := add("buf_CS_t_kw13", "移速提升", false, "移速提升移动速度提升30%")
	text("cs_t_kw13", "挥刺连舞，特殊气劲可加速恢复自身及友方淤血；余力亦可震伤周边敌人造成伤害包。施展招式时，自身移动速度提升30%，持续5秒。")
	if r := row("CS_t_kw13", "buf_CS_t_kw13", kw13); r.why != "" || r.target != "self" || r.event != "cast" {
		t.Fatalf("「恢复自身及友方淤血」是别的效果，移速提升照给自身: %+v", r)
	}
	kw14 := add("buf_CS_t_kw14", "悬针", true, "此状态下攻击目标将汲取目标气血与内力。累积触发10次后消失（队友攻击亦将消耗次数并获得回复）")
	text("cs_t_kw14", "对目标造成伤害包，并添加“悬针”状态")
	if r := row("CS_t_kw14", "buf_CS_t_kw14", kw14); r.why != "" || r.target != "victim" {
		t.Fatalf("负面状态描述里的「队友」是持有者那边的，仍是给目标: %+v", r)
	}

	// 范围内的敌对目标（烟雾 / 风区 / 屏障 / 阵）：不是被这一击打到的。「对…范围内的敌人造成伤害包」是被打到的，不算。
	kw15 := add("buf_CS_t_kw15", "烟", true, "")
	text("cs_t_kw15", "投掷烟雾弹产生特殊烟雾，使烟雾范围内的敌人不断流失气血，且意乱心烦无法使用轻功；处于烟雾范围中的友方，可借助烟雾提升自身闪避和近身威力。")
	if r := row("CS_t_kw15", "buf_CS_t_kw15", kw15); r.why != whySameRange {
		t.Fatalf("「烟雾范围内的敌人」→ 范围内，关着: %+v", r)
	}
	kw16 := add("buf_CS_t_kw16", "呼吸不畅", true, "呼吸不畅每2秒叠加1层")
	text("cs_t_kw16", "对前方6米范围内单个目标造成伤害包，狂风迅速席卷目标脚下，每2秒给处于风区内的敌人添加1层“呼吸不畅”，最多叠加10层")
	if r := row("CS_t_kw16", "buf_CS_t_kw16", kw16); r.why != whySameRange {
		t.Fatalf("点名句写着「处于风区内的敌人」→ 范围内，关着: %+v", r)
	}
	kw17 := add("buf_CS_t_kw17", "倒映清波", true, "")
	text("cs_t_kw17", "以声为剑，以剑为声，制造一个箫声屏障：敌人在屏障范围内会不断流失气血，持续16秒。")
	if r := row("CS_t_kw17", "buf_CS_t_kw17", kw17); r.why != whySameRange {
		t.Fatalf("琴：箫声屏障范围内的敌人 → 范围内，关着: %+v", r)
	}
	kw18 := add("buf_CS_t_kw18", "天盘剑阵", false, "")
	text("cs_t_kw18", "发动天盘剑阵，对15米范围内敌人造成定身，对其造成伤害包。在天盘剑阵中：自身及队友获得天时，敌人获得天缺，剑阵可持续10秒。")
	if r := row("CS_t_kw18", "buf_CS_t_kw18", kw18); r.why != whySameRange {
		t.Fatalf("阵法：阵中的己方与敌人 → 范围内，关着: %+v", r)
	}
	kw19 := add("buf_CS_t_kw19", "断筋", true, "")
	text("cs_t_kw19", "对身前5米范围内敌人造成伤害包，并给未及招架的敌人添加“断筋”")
	if r := row("CS_t_kw19", "buf_CS_t_kw19", kw19); r.why != "" || r.target != "victim" || r.cond != "unparried" {
		t.Fatalf("范围技打到目标：被打到的逐个给（技能＝被攻击到 / 影响到的目标）: %+v", r)
	}

	// 敌方单个：只给第一个命中的——引擎按每个被打到的各挂一份。单体招式的「选中目标 / 单体」就是被打到的那个，不算。
	kw20 := add("buf_CS_t_kw20", "天魔波", true, "")
	text("cs_t_kw20", "向身前冲刺，对路径上的敌人造成伤害包并短暂僵直；在命中的第一个敌方目标旁留下一道『魔影』且若其未招架则额外为其添加“天魔波”状态")
	if r := row("CS_t_kw20", "buf_CS_t_kw20", kw20); r.why != whySameSingle {
		t.Fatalf("「第一个敌方目标」→ 只给一个目标，关着: %+v", r)
	}
	kw21 := add("buf_CS_t_kw21", "茫然", true, "")
	text("cs_t_kw21", "对15米范围内的选中目标造成伤害包，给目标添加“茫然”")
	if r := row("CS_t_kw21", "buf_CS_t_kw21", kw21); r.why != "" || r.target != "victim" {
		t.Fatalf("单体招式的「选中目标」就是被打到的那个 → 给对方: %+v", r)
	}
}

// 2026-12-18 加的条件（破防 / 对方的姿态 / 带着的状态 / 仅对玩家）开原先关着的行：条件得系在这一行要挂的状态上、
// 「仅对玩家」得管的是这一份、名字就是控制的状态不能写给自己、条件引用的状态得有人挂。
func TestSameNameNewConds(t *testing.T) {
	g, defs := sameFixture(t)
	hit := skilldata.Definition{IsDamage: 1}
	add := func(id, name string, harm bool) {
		defs[id], g.known[id], g.names[id] = fakeBuff{life: 5000, visible: true, harm: harm}, true, name
		g.ids = append(g.ids, id)
	}
	text := func(skill, desc string) { g.skillDescs[skill] = map[int]string{1: desc} }
	row := func(skill, id string) configRow {
		return g.sameNameRow(skill, 1, hit, id, sameBuff(g, id), false)
	}

	// 点名的：条件到名字之间隔着别的话头的，管的是别的效果。
	add("buf_CS_t_dj", "定军", false)
	text("cs_t_dj", "对指定区域内敌人造成伤害包；命中倒地敌人时额外造成伤害，同时为自身添加15秒的“定军”状态：减免调息时间")
	if r := row("CS_t_dj", "buf_CS_t_dj"); r.why != "" || r.target != "self" || r.cond != "tdown" {
		t.Fatalf("「命中倒地敌人时额外造成伤害，同时为自身添加“定军”」→ 给自身、带 tdown: %+v", r)
	}
	text("cs_t_dj", "对指定区域内敌人造成伤害包；命中倒地敌人时额外造成伤害，招式命中2名及以上敌人时额外减少调息时间1秒同时为自身添加15秒的“定军”状态：减免调息时间")
	if r := row("CS_t_dj", "buf_CS_t_dj"); r.why != whySameCond+"目标姿态（命中倒地）" {
		t.Fatalf("倒地管的是额外伤害那一份，不管定军（中间隔着「命中2名及以上敌人时」）→ 不摘、照旧关: %+v", r)
	}
	text("cs_t_dj", "对指定区域内敌人造成伤害包； 击破敌人招架时造成额外伤害。 命中空中目标时为自身添加15秒的“定军”状态：减免调息时间")
	if r := row("CS_t_dj", "buf_CS_t_dj"); r.why != "" || r.cond != "tair" {
		t.Fatalf("破防在另一句里（「。」分开的），管不到这一句的定军 → 只带 tair: %+v", r)
	}
	text("cs_t_dj", "对指定区域内敌人造成伤害包； 击破敌人招架时造成额外伤害，目标处于空中时，为自身添加15秒的“定军”状态：减免调息时间")
	if r := row("CS_t_dj", "buf_CS_t_dj"); r.why == "" || r.cond != "" {
		t.Fatalf("破防管的是额外伤害那一份（后面隔着「目标处于空中时」这个话头）→ 不摘、照旧关: %+v", r)
	}
	text("cs_t_dj", "对指定区域内敌人造成伤害包； 击破敌人招架时，自身获得“定军”状态")
	if r := row("CS_t_dj", "buf_CS_t_dj"); r.why != "" || r.cond != "broke" {
		t.Fatalf("破防与自身添加在同一句 → 带着 broke 开: %+v", r)
	}

	// 仅对玩家：括号里点了别的效果的不算；点了这一行自己的状态的算；写在名字后头的也算。
	add("buf_CS_t_gf", "观火", true)
	text("cs_t_gf", "对前方敌人造成伤害包； 击破敌人招架时，给其添加“观火”状态：降低10%招式伤害，持续20秒。 （“观火”状态仅对玩家有效）")
	if r := row("CS_t_gf", "buf_CS_t_gf"); r.why != "" || r.target != "victim" || r.cond != "broke,player" {
		t.Fatalf("「（“观火”状态仅对玩家有效）」写在名字后头的 → broke,player: %+v", r)
	}
	add("buf_CS_t_qz", "轻重", true)
	text("cs_t_qz", "对前方敌人造成伤害包； 自身存在“破”时给敌人添加“轻重”状态：降低20%攻击力，持续6秒（此效果仅对玩家有效）。 使用后消耗一层“破”")
	tie := condTie{named: true, core: "轻重"}
	if !tie.playerOnName("对前方敌人造成伤害包； 自身存在“破”时给敌人添加“轻重”状态：降低20%攻击力，持续6秒（此效果仅对玩家有效）。 使用后消耗一层“破”") {
		t.Fatalf("「（此效果仅对玩家有效）」管的是前头刚说的轻重")
	}
	if (condTie{core: "头晕目眩"}).playerOnName("可造成鼻青脸肿，持续300秒；可造成头晕目眩，持续3秒。（鼻青脸肿效果仅对玩家有效）") {
		t.Fatalf("「鼻青脸肿效果仅对玩家有效」管的是鼻青脸肿，不管头晕目眩")
	}
	add("buf_CS_t_qx", "头晕目眩", true)
	text("cs_t_qx", "对敌人造成伤害包； 蜜蜂蜇袭面部，可造成鼻青脸肿：面目毁容，持续300秒； 蜜蜂萦绕盘旋，可造成头晕目眩：键位混乱，持续3秒。 （鼻青脸肿效果仅对玩家有效）")
	if r := row("CS_t_qx", "buf_CS_t_qx"); r.why != whySameCond+"限定对象/场合（仅对）" {
		t.Fatalf("没点名 + 仅对玩家管的是别的效果 → 不摘、照旧关: %+v", r)
	}
	add("buf_CS_t_wq", "缴械", true)
	text("cs_t_wq", "对目标造成伤害,30%几率使目标武器失效(仅对玩家有效),持续5秒")
	if r := row("CS_t_wq", "buf_CS_t_wq"); r.why != "" || r.target != "victim" || r.cond != "player" || r.chance != 30 {
		t.Fatalf("没点名的 + 「(仅对玩家有效)」→ player: %+v", r)
	}

	// 状态的名字就是控制（定身），点名的几句却把它写给自己（「自身存在“独霸”状态时定身效果为5秒」说的是效果多久）。
	add("buf_CS_t_xf", "定身", false)
	text("cs_t_xf", "对前方敌人造成伤害包； 疾速腿舞使前方卷起旋风：被旋风影响的敌人定身3秒，定身后昏迷1秒并遭受伤害。（无视招架添加定身状态，自身独霸状态下定身效果为5秒）")
	if r := row("CS_t_xf", "buf_CS_t_xf"); r.why != whySameHarmSelf {
		t.Fatalf("定身写给自己 → 给谁两可，关着: %+v", r)
	}

	// 没点名的自身那一份：破防说的是对目标的效果，自身这一份带不带没写 → 关着；条件后头写了自身获得的才算。
	add("buf_CS_t_zl", "棹青罗", false)
	text("cs_t_zl", "对前方敌人造成伤害包； 击破目标招架时：额外造成2倍伤害，同时恢复自身10点怒气。")
	if r := row("CS_t_zl", "buf_CS_t_zl"); r.why != whySameCondSelf {
		t.Fatalf("没点名的自身那一份 + 破防是对目标的效果 → 关着: %+v", r)
	}
	add("buf_CS_t_kl", "血·狂", false)
	text("cs_t_kl", "对前方敌人造成伤害包； 击破敌人招架时，自身获得4层“血饮”状态：附带吸血效果。 血·狂：招式伤害略微提高；破防成功后使自身获得十层【血·狂】")
	if r := row("CS_t_kl", "buf_CS_t_kl"); r.why != "" || r.target != "self" || r.cond != "broke" {
		t.Fatalf("没点名的自身那一份 + 「击破敌人招架时，自身获得」→ 带着 broke 开: %+v", r)
	}

	// 小件：去掉招架那几种条件、说的是这一击 / 对方的条件。
	for c, want := range map[string]string{"tair,unparried": "tair", "unparried": "", "buff:buf_x,parried,crit": "buff:buf_x", "": ""} {
		if got := dropParryCond(c); got != want {
			t.Errorf("dropParryCond(%q) = %q，应为 %q", c, got, want)
		}
	}
	for c, want := range map[string]bool{"broke": true, "tbuff:buf_x,unparried": true, "buff:buf_x,unparried": false, "": false} {
		if got := hitFactCond(c); got != want {
			t.Errorf("hitFactCond(%q) = %v，应为 %v", c, got, want)
		}
	}

	// 条件引用的状态得有一行开着的会挂它；连着的（挂它的那一行也这么关了）一轮一轮关到不变。
	for _, n := range []string{"buf_src", "buf_none", "buf_c", "buf_f"} {
		g.names[n] = n
	}
	g.mounted = map[string]bool{"buf_src": true}
	trig := func(source, cond, add string) tables.Trigger {
		return tables.Trigger{Enabled: true, Source: source, Cond: cond, Add: add}
	}
	rows := []tables.Trigger{
		trig("config-name", "buff:buf_src", "buf_c"),  // 来源在订正表里：开着
		trig("config-name", "tbuff:buf_c", "buf_d"),   // buf_c 由上一行挂：开着
		trig("config-name", "buff:buf_none", "buf_e"), // 没有行挂 buf_none
		trig("config-name", "buff:buf_f", "buf_f"),    // 自己挂自己要的状态（都没有）
		trig("config-name", "tbuff:buf_f", "buf_g"),   // buf_f 只由上一行挂，上一行关了它也关
		trig("desc", "buff:buf_none", "buf_h"),        // 内功那边的行不管
	}
	stats := buildStats{why: map[string]int{}}
	g.closeDeadConds(rows, &stats)
	for i, want := range []bool{true, true, false, false, false, true} {
		if rows[i].Enabled != want {
			t.Errorf("第 %d 行开着 = %v，应为 %v（%+v）", i, rows[i].Enabled, want, rows[i])
		}
	}
	if !strings.Contains(rows[2].Why, "buf_none") || stats.why["关："+whySameCondState] != 3 {
		t.Fatalf("关着的写明哪个状态没人挂: %+v / %v", rows[2], stats.why)
	}
	g.mounted = nil
	rows = []tables.Trigger{trig("config-name", "buff:buf_none", "")}
	g.closeDeadConds(rows, &stats)
	if !rows[0].Enabled {
		t.Fatalf("单测的世界没喂订正表（mounted 为空）不判")
	}
}

// hitMounted 读的是并了订正表的命中控制表：只挂在订正行上的状态也算有人挂（只读产物的话会被当成没有人挂）。
func TestHitMountedIncludesOverride(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ini", "Skill")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		hiteffect.KindFile:     `<Object><Property ID="stun" Name="击晕" Words="击晕" Enabled="1" DefaultMS="3000" Buff="buf_a"/></Object>`,
		hiteffect.OverrideFile: `<Object><Property ID="CS_x" Kind="stun" Enabled="1" Beat="1" DurMS="7000" Buff="buf_x" Source="manual"/></Object>`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := hitMounted(filepath.Dir(filepath.Dir(dir)))
	if !m["buf_x"] || len(m) != 1 {
		t.Fatalf("命中控制订正行挂的状态没记上: %v", m)
	}
}

// castSentence（2026-12-22）：「出手」也是出招；「招架忽视」这类属性名里的招架不是命中条件。
func TestCastSentence(t *testing.T) {
	cases := []struct {
		scan string
		want bool
		why  string
	}{
		{"每次使用招式后，提升自身冲锋速度和距离", true, "只提使用"},
		{"对目标造成伤害包。 招式出手时为红霸体状态", true, "天工合卷：「出手」也是出招"},
		{"出招时自身获得“剑律”状态：提升15%外功伤害减免忽视、15%内功伤害减免忽视、15%外功招架忽视、15%内功化解忽视，状态可持续5秒", true, "天工合卷 9 层起：属性名里的招架"},
		{"招式出手时获得1层赦令", true, "东皇敕令"},
		{"招式命中目标后2秒内可再次施展", false, "舞鸾逢迎：同一句提了命中"},
		{"咬定青山不放松，立根原在破岩中，对前方5米区域敌人造成伤害包并使未招架的敌人倒地2秒，同时自身进入“咬定青山”", false, "咬定青山：同一句有未招架"},
		{"对目标造成伤害包，并给自己添加五行状态", false, "没提出招"},
	}
	for _, c := range cases {
		if got := castSentence(c.scan); got != c.want {
			t.Errorf("castSentence(%q) = %v, want %v（%s）", c.scan, got, c.want, c.why)
		}
	}
}
