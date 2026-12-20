package bufftrigger

import (
	"os"
	"path/filepath"
	"testing"

	tables "github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

// 几率词配置表：缺席用起步值；仓内的表就是用户定的起步值；写了别的取表里的；写坏了报错。
func TestLoadChanceWords(t *testing.T) {
	t.Setenv("NINEYIN_DATA_SOURCE", "")
	words, err := loadChanceWords(t.TempDir())
	if err != nil || len(words) != 0 {
		t.Fatalf("配置表缺席应是空表（起步值）: %v %v", words, err)
	}
	words, err = loadChanceWords(filepath.Join("..", "..", "..", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]int{skilldesc.ChanceWordLow: 10, skilldesc.ChanceWordMid: 50, skilldesc.ChanceWordHigh: 70}
	for grade, n := range want {
		if words[grade] != n {
			t.Fatalf("仓内配置表 %d 档应为 %d: %v", grade, n, words)
		}
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ini", "Skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(text string) string {
		if err := os.WriteFile(filepath.Join(dir, "ini", "Skill", ChanceFile), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	prev := chanceWords
	t.Cleanup(func() { chanceWords = prev })
	words, err = loadChanceWords(write("<Object><Property Grade=\"有概率\" Chance=\"15\"/><Property Grade=\"极大概率\" Chance=\"80\"/></Object>"))
	if err != nil || words[skilldesc.ChanceWordLow] != 15 || words[skilldesc.ChanceWordHigh] != 80 {
		t.Fatalf("写了别的取表里的: %v %v", words, err)
	}
	chanceWords = words
	for grade, want := range map[int]int{skilldesc.ChanceWordLow: 15, skilldesc.ChanceWordMid: 50, skilldesc.ChanceWordHigh: 80} {
		if n, ok := chanceOfGrade(grade); !ok || n != want { // 表里没写的档用起步值
			t.Fatalf("档 %d 应为 %d: %d %v", grade, want, n, ok)
		}
	}
	if _, ok := chanceOfGrade(skilldesc.ChanceWordVeryLow); ok {
		t.Fatal("极低概率没有起步值：配置表里没写就是没有")
	}
	for _, bad := range []string{
		"<Object><Property Grade=\"必定\" Chance=\"100\"/></Object>",
		"<Object><Property Grade=\"有概率\" Chance=\"0\"/></Object>",
		"<Object><Property Grade=\"有概率\" Chance=\"101\"/></Object>",
		"<Object><Property Grade=\"有概率\" Chance=\"x\"/></Object>",
		"<Object>",
	} {
		if _, err := loadChanceWords(write(bad)); err == nil {
			t.Fatalf("写坏了要报错: %s", bad)
		}
	}
}

// 描述只写几率词的行：按档取配置表的百分比开着，Why 里不留「几率没给数值」；别的关行原因照留（几率记 0）。
func TestChanceWordsOpenRows(t *testing.T) {
	g, defs := fixture(t)
	defs["buf_word"], defs["buf_word_1"] = fakeBuff{visible: true, event: 21}, fakeBuff{life: 8000, visible: true}
	g.ids = append(g.ids, "buf_word", "buf_word_1")
	g.known["buf_word"], g.known["buf_word_1"] = true, true
	g.names["buf_word_1"] = "中毒"
	g.names["buf_word"] = "几率"
	g.descs["buf_word"] = map[int]string{1: "<font color=\"#f9fc00\">几率</font><br/>" +
		"攻击时有几率使目标陷入“中毒”状态，持续8秒<br/>" +
		"<font color=\"#FF3030\">中毒</font>：被攻击时大概率使攻击者陷入“中毒”状态，持续8秒<br/>" +
		"<font color=\"#FF3030\">中毒</font>：闪避后极大概率使攻击者陷入“中毒”状态，持续8秒<br/>" +
		"<font color=\"#FF3030\">中毒</font>：被攻击时，若自身处于“寂灭”状态，有几率使攻击者陷入“中毒”状态，持续8秒<br/>" +
		"<font color=\"#FF3030\">中毒</font>：被攻击时被暴击几率提高5%，并陷入“中毒”状态<br/>" +
		"<font color=\"#FF3030\">中毒</font>：被攻击时极低概率使攻击者陷入“中毒”状态，持续8秒<br/>"}
	prev := chanceWords
	t.Cleanup(func() { chanceWords = prev })
	chanceWords = map[int]int{}
	rows, _ := g.build()
	got := rowsOf(rows, "buf_word")
	if len(got) != 6 {
		t.Fatalf("应 6 行: %+v", got)
	}
	// 几率说的是属性（被暴击几率提高）：不是触发的几率，不开。
	// 「有几率提高自身30%…」「有几率使目标闪避几率降低50%」「有几率使这一击暴击几率极大提高」是触发几率（几率词后面是动作、
	// 效果里另带着一个属性几率）；只有「被暴击几率提高5%」这种才是属性。
	for text, proc := range map[string]bool{
		"攻击时有几率提高自身30%所有招式伤害":      true,
		"攻击时有几率使目标5秒内闪避几率降低50%":    true,
		"出招有几率使这一击暴击几率极大提高并附带溅射伤害": true,
		"受到攻击时被暴击几率提高5%，并陷入“中毒”状态": false,
		"暴击几率增加":   false,
		"攻击时使目标减速": false,
	} {
		if chanceProc(text) != proc {
			t.Errorf("chanceProc(%q) 应为 %v", text, proc)
		}
	}
	if last := got[4]; last.Enabled || last.Why != whyChanceAttr || last.Chance != 0 {
		t.Fatalf("几率是属性的应关着: %+v", last)
	}
	for i, want := range []int{10, 50, 70} {
		if !got[i].Enabled || got[i].Why != "" || got[i].Chance != want || got[i].Add != "buf_word_1" {
			t.Fatalf("第 %d 行应开着、几率 %d: %+v", i, want, got[i])
		}
	}
	// 带条件的照旧关着：原因里只剩条件那一段，几率记 0。
	if last := got[3]; last.Enabled || last.Why != "带条件：自身存在“寂灭”" || last.Chance != 0 {
		t.Fatalf("带条件的照旧关着、不留几率那一段: %+v", last)
	}
	// 配置表改了数字：同一份描述出来的几率跟着变。
	chanceWords = map[int]int{skilldesc.ChanceWordLow: 5, skilldesc.ChanceWordMid: 55, skilldesc.ChanceWordHigh: 85}
	rows, _ = g.build()
	got = rowsOf(rows, "buf_word")
	for i, want := range []int{5, 55, 85} {
		if got[i].Chance != want || !got[i].Enabled {
			t.Fatalf("配置表改了第 %d 行应是 %d: %+v", i, want, got[i])
		}
	}
	if got[3].Chance != 0 {
		t.Fatalf("关着的行几率记 0: %+v", got[3])
	}
	// 「极低概率」：三档的起步值里没有它——配置表里没写这一档的关着（原因写明，等人定）；写了就按表里的开。
	if last := got[5]; last.Enabled || last.Chance != 0 || last.Why != whyChanceNoGrade+"（极低概率）" {
		t.Fatalf("极低概率没配数值的应关着: %+v", last)
	}
	chanceWords = map[int]int{skilldesc.ChanceWordLow: 5, skilldesc.ChanceWordVeryLow: 3}
	rows, _ = g.build()
	got = rowsOf(rows, "buf_word")
	if last := got[5]; !last.Enabled || last.Chance != 3 || last.Why != "" {
		t.Fatalf("配置表里写了极低概率一档的应按表里的开: %+v", last)
	}
	// 解析器没认出写法的（「注入一股“X”」没抽出状态）：几率那一段原因去掉以后不能就成了开着却什么都不做的行。
	g2, defs2 := fixture(t)
	defs2["buf_other_1"] = fakeBuff{life: 5000, visible: true} // 族里不止一个候选，定不了挂哪个
	g2.ids = append(g2.ids, "buf_other_1")
	g2.known["buf_other_1"] = true
	g2.names["buf_other_1"] = "别的"
	g2.descs["buf_other"] = map[int]string{1: "命中目标时有几率注入一股“无此状态”，持续8秒"}
	if got := rowsOf(mustBuild(g2), "buf_other"); len(got) != 1 || got[0].Enabled || got[0].Why != "挂哪个状态定不了" {
		t.Fatalf("没抽出状态的几率行应关着、写明原因: %+v", got)
	}
	_ = tables.Trigger{}
}

// 同名状态行：几率词说的是挂上去的那个状态自己的效果的（括注里的；几率词后面是「被反噬 / 跌倒」的），不是这一行的
// 触发几率；「有一定几率给目标添加」这种才是。
func TestChanceEffectNotProc(t *testing.T) {
	g, defs := sameFixture(t)
	add := func(id, name string) {
		defs[id], g.known[id], g.names[id] = fakeBuff{life: 5000, visible: true}, true, name
		g.ids = append(g.ids, id)
	}
	add("buf_CS_t_fx", "花袭")
	g.byCore = nil
	tie := condTie{named: true, core: "破甲"}
	for _, c := range []struct {
		text   string
		chance int
	}{
		{"破防成功时，给目标添加“花袭”状态（眼花缭乱，下次攻击有较大几率被闪避）和“破甲”", 100},
		{"对其造成伤害包，使其使用招式有几率被反噬；给目标添加“破甲”", 100},
		{"对目标造成伤害包，使目标身体摇摇欲坠：发动攻击或使用轻功都有很大几率跌倒；给目标添加“破甲”", 100},
		{"破防成功时，有一定几率给目标添加“破甲”", 10},
		{"破防成功时，极低概率给目标添加“破甲”", 0},
		// 「(有N%失败几率)」是这一招自己的失败几率：触发几率＝100−N（焚花烬草 2–4 档）；括注那一条不能把它抹掉。
		{"远距离丢出一个毒药瓶令目标持续中毒，每3秒20点(有20%失败几率)；给目标添加“破甲”", 80},
		{"远距离丢出一个毒药瓶令目标持续中毒(有5%失败几率)；给目标添加“破甲”", 95},
	} {
		gated, taken := g.takeNamedConds("CS_t_mz03", c.text, "", nil, tie)
		_, chance, why := sameNameGate(gated, tie, taken...)
		if chance != c.chance {
			t.Errorf("%q 的几率是 %d（%s），应为 %d", c.text, chance, why, c.chance)
		}
	}
}

// 失败几率写不成一个数的关着：几处写的数不一样、100% 失败、另外还写着触发几率（一处写不下两个数）。
func TestFailChanceComplement(t *testing.T) {
	if n, w, ok := failComplement("丢出毒药瓶(有20%失败几率)"); !ok || n != 80 || w != "" {
		t.Fatalf("失败 20%% 应是触发 80: %d %q %v", n, w, ok)
	}
	if _, _, ok := failComplement("破防成功时，有一定几率给目标添加“破甲”"); ok {
		t.Fatal("没有失败几率这种写法的不算")
	}
	for _, text := range []string{
		"丢出毒药瓶(有100%失败几率)",
		"丢出毒药瓶(有20%失败几率)，再丢一个(有10%失败几率)",
	} {
		if _, w, ok := failComplement(text); !ok || w == "" {
			t.Fatalf("写不成触发几率的应带着原因: %q %q %v", text, w, ok)
		}
	}
	if chance, why := func() (int, string) {
		_, c, w := sameNameGate("丢出毒药瓶(有20%失败几率)，有30%几率给目标添加“破甲”", condTie{})
		return c, w
	}(); chance != 0 || why != whySameChance2 {
		t.Fatalf("失败几率之外另写着触发几率的应关着: %d %q", chance, why)
	}
}

func mustBuild(g *gen) []tables.Trigger {
	rows, _ := g.build()
	return rows
}
