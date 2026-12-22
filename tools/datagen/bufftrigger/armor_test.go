package bufftrigger

// armor_test.go 出招霸体行（armor.go）：出招挂、收招 / 被打断摘；条件与关着的原因；别的招点名的。

import (
	"strconv"
	"strings"
	"testing"
)

func armorFixture(t *testing.T) *gen {
	t.Helper()
	g, defs := sameFixture(t)
	for id, name := range map[string]string{"buf_fixed": "弱霸体（黄）", "buf_fixed_red": "强霸体（红）", "buf_CS_t_b_02": "弱霸体（黄）",
		"buf_CS_t_p01": "愤怒的小强"} {
		defs[id], g.known[id], g.names[id] = fakeBuff{life: 1000, visible: true}, true, name
		g.ids = append(g.ids, id)
	}
	for key, text := range parseSkillText([]byte(strings.Join([]string{
		"desc_CS_t_y01_1=对目标造成伤害包。 出招过程为黄霸体状态，出招过程中可施展轻功",
		"desc_CS_t_r01_1=招式释放时为红霸体状态并击飞周围5米内未招架目标",
		"desc_CS_t_c01_1=若自身存在“凝神”状态，则出招过程为黄霸体状态",
		"desc_CS_t_l01_1=当自身存在4层“凝神”之意时，此招式施展过程为黄霸体",
		"desc_CS_t_k01_1=若自身存在“凝神”状态，则施展招式时消耗一层“凝神”使自身获得黄霸体效果",
		"desc_CS_t_t01_1=目标存在“破绽”则使自身出招时获得黄霸体效果",
		"desc_CS_t_x01_1=自身连击数达到3时，招式释放过程为黄霸体状态",
		"desc_CS_t_x02_1=只能对自身使用，释放时为红霸体状态",
		"desc_CS_t_n01_1=防反招式，对霸体无效，可被虚招克制。下次出招获得1秒黄霸体状态。为周围队友添加3秒黄霸体",
		"desc_CS_t_give_1=招架成功时，自身获得“凝神”状态：使招式【破甲击】出招时为黄霸体状态（每次施展消耗1层“凝神”状态）",
		"desc_CS_t_d01_1=自身存在愤怒的小强时：出招附带击倒效果，且出招过程为黄霸体状态",
		"desc_CS_t_d02_1=“凝神”状态下为黄霸体状态",
		"desc_CS_t_d03_1=目标存在破绽则使自身出招时获得黄霸体效果",
		"desc_CS_t_d04_1=落棍杵地，击倒点选地面所有未招架敌人并造成伤害包，3层以上“凝神”状态则释放时为黄霸体状态",
		"desc_CS_t_d05_1=普攻，自身存在【凝神】时，出招过程为黄霸体状态",
		"desc_CS_t_d06_1=若自身“凝神”状态多于或等于6层，招式施展时自身为黄霸体状态",
		"desc_CS_t_d07_1=对前方敌人造成伤害（敌人血量越低伤害越高,出招过程为黄霸体状态）",
		"desc_CS_t_d08_1=自身存在“无名之刃”状态时，出招过程为黄霸体状态",
		"desc_CS_t_d09_1=向前飞棍，若自身存在凝神状态，施展过程为黄霸体状态",
		"desc_CS_t_d10_1=（在“凝神”状态施展本招式时，出招过程为黄霸体状态）",
		"desc_CS_t_d11_1=消耗3层无名之刃可在施展招式时获得黄霸体",
		"desc_CS_t_give3_1=施展招式获得凝神状态，使招式【被点名击】出招为霸体状态",
	}, "\n"))) {
		g.skillDescs[key] = text
	}
	g.skillNames = parseSkillNames([]byte("CS_t_a=破甲击\nCS_t_give=凝神诀\nCS_t_give3=无引号诀\nCS_t_y01=黄霸体击\nCS_t_z01=被点名击\n"))
	return g
}

func armorSummary(rows []configRow) string {
	parts := make([]string, len(rows))
	for i, r := range rows {
		state := "开"
		if r.why != "" {
			state = "关"
		}
		parts[i] = strings.Join([]string{r.event, r.target, r.add, r.remove, r.cond, r.cost, strconv.Itoa(r.durMS), state}, ":")
	}
	return strings.Join(parts, " ")
}

func TestCastArmorRows(t *testing.T) {
	var openBuff = "cast:self:buf_fixed::buff:buf_CS_t_b::" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed:::0:开 break:self::buf_fixed:::0:开"
	cases := []struct {
		skill string
		want  string
		why   string
	}{
		{"CS_t_y01", "cast:self:buf_fixed::::" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed:::0:开 break:self::buf_fixed:::0:开",
			"无条件的黄霸体：出招挂通用的，收招 / 被打断摘"},
		{"CS_t_r01", "cast:self:buf_fixed_red::::" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed_red:::0:开 break:self::buf_fixed_red:::0:开",
			"红霸体挂通用的红"},
		{"CS_t_c01", "cast:self:buf_fixed::buff:buf_CS_t_b::" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed:::0:开 break:self::buf_fixed:::0:开",
			"自身存在某状态才霸体：buff 条件"},
		{"CS_t_l01", "cast:self:buf_fixed::buffn:buf_CS_t_b:4::" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed:::0:开 break:self::buf_fixed:::0:开",
			"带层数的：buffn"},
		{"CS_t_k01", "cast:self:buf_fixed::buff:buf_CS_t_b:buf_CS_t_b:1:" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed:::0:开 break:self::buf_fixed:::0:开",
			"消耗一层：Cost"},
		{"CS_t_t01", "cast:self:buf_fixed::tbuff:buf_CS_t_b_01::" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed:::0:开 break:self::buf_fixed:::0:开",
			"目标带着的状态：tbuff"},
		{"CS_t_x01", "cast:self:buf_fixed::::" + strconv.Itoa(armorMaxMS) + ":关", "连击数引擎判不了：关着写原因"},
		{"CS_t_x02", "cast:self:buf_fixed_red::::" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed_red:::0:开 break:self::buf_fixed_red:::0:开",
			"「只能对自身使用」是使用限制，不是条件"},
		{"CS_t_n01", "", "对霸体无效 / 下一招 / 给队友的都不算"},
		{"CS_t_a", "cast:self:buf_fixed::buff:buf_CS_t_b:buf_CS_t_b:1:" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed:::0:开 break:self::buf_fixed:::0:开",
			"别的招的描述点名的：带那个状态的条件与消耗"},
		{"CS_t_give", "", "给状态的那一招自己不霸体"},
		{"CS_t_d01", strings.Replace(openBuff, "buf_CS_t_b:", "buf_CS_t_p01:", 1), "不带引号、名字里带「的」的状态名"},
		{"CS_t_d02", openBuff, "「“凝神”状态下」也是条件"},
		{"CS_t_d09", openBuff, "不带引号的状态名，小句结尾算名字的结尾"},
		{"CS_t_d03", "cast:self:buf_fixed::tbuff:buf_CS_t_b_01::" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed:::0:开 break:self::buf_fixed:::0:开",
			"不带引号的目标状态：tbuff，不当成自己的"},
		{"CS_t_d04", "cast:self:buf_fixed::buffn:buf_CS_t_b:3::" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed:::0:开 break:self::buf_fixed:::0:开",
			"层数条件写在霸体小句的句首"},
		{"CS_t_d05", openBuff, "【X】时"},
		{"CS_t_d06", "cast:self:buf_fixed::buffn:buf_CS_t_b:6::" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed:::0:开 break:self::buf_fixed:::0:开",
			"「“X”状态多于或等于 6 层」：摘了条件剩的「若」是连接词"},
		{"CS_t_d07", "cast:self:buf_fixed::::" + strconv.Itoa(armorMaxMS) + ":开 finish:self::buf_fixed:::0:开 break:self::buf_fixed:::0:开",
			"「敌人血量越低伤害越高」说的是伤害，不是条件"},
		{"CS_t_d08", "cast:self:buf_fixed::::" + strconv.Itoa(armorMaxMS) + ":关", "状态名对不上号：关着"},
		{"CS_t_d10", openBuff, "「在“凝神”状态施展本招式时」"},
		{"CS_t_d11", "cast:self:buf_fixed::::" + strconv.Itoa(armorMaxMS) + ":关", "消耗的状态名不带引号、对不上号：关着"},
		{"CS_t_z01", openBuff, "别的招点名的：那个状态名不带引号"},
		{"CS_t_z01_sky", openBuff, "被点名的招的变体也接"},
	}
	g := armorFixture(t)
	for _, c := range cases {
		if got := armorSummary(g.castArmorRows(c.skill, 1)); got != c.want {
			t.Errorf("%s（%s）:\n  got  %s\n  want %s", c.skill, c.why, got, c.want)
		}
	}
	if got := g.castArmorRows("CS_t_x01", 1)[0].why; got != whyArmorCond+"（自身连击数达到3时）" {
		t.Errorf("关着的原因要带上剩下的条件原文: %s", got)
	}
	for _, skill := range []string{"CS_t_d08", "CS_t_d11"} {
		if got := g.castArmorRows(skill, 1)[0].why; got != whyArmorNoName+"（无名之刃）" {
			t.Errorf("%s 对不上号的原因要带上状态名: %s", skill, got)
		}
	}
	for level := 2; level <= 3; level++ { // 每一层都过一遍：同一招的同一个名字只记一次
		g.castArmorRows("CS_t_d08", level)
	}
	if got := g.unresolved["无名之刃"]; got != 2 { // d08、d11 各一招
		t.Errorf("对不上号的名字按招记，不按层记: %d", got)
	}
}

// 出招霸体行经 build 落成产物行：开着的带兜底时长、配收招 / 被打断的摘行；关着的（引擎判不了、条件的状态没人挂）
// 只剩它自己那一行。
func TestCastArmorThroughBuild(t *testing.T) {
	g := armorFixture(t)
	g.mounted = map[string]bool{} // 这个世界里没有行挂「凝神」
	g.config = func(yield func(string, int, []configRow)) {
		for _, skill := range []string{"CS_t_y01", "CS_t_x01", "CS_t_c01", "CS_t_l01"} {
			yield(skill, 1, g.castArmorRows(skill, 1))
		}
	}
	rows, _ := g.build()
	if got := rowsOf(rows, "CS_t_y01"); len(got) != 3 || !got[0].Enabled || got[0].Event != "cast" || got[0].Add != "buf_fixed" ||
		got[0].DurMS != armorMaxMS || got[0].Target != "self" ||
		got[1].Event != "finish" || got[1].Remove != "buf_fixed" || got[1].Target != "self" ||
		got[2].Event != "break" || got[2].Remove != "buf_fixed" {
		t.Fatalf("开着的出招霸体：出招挂（带兜底时长）、收招 / 被打断摘: %+v", got)
	}
	for skill, want := range map[string]string{"CS_t_x01": whyArmorCond, "CS_t_c01": whySameCondState, "CS_t_l01": whySameCondState} {
		got := rowsOf(rows, skill)
		if len(got) != 1 || got[0].Enabled || got[0].Event != "cast" || !strings.Contains(got[0].Why, want) {
			t.Errorf("%s 关着的只留出招那一行、写明原因（%s）: %+v", skill, want, got)
		}
	}
}

func TestCastArmorFamily(t *testing.T) {
	g := armorFixture(t)
	g.skillDescs["cs_t_b"] = map[int]string{1: "出招过程为黄霸体状态"}
	// 族里自带带霸体位的状态（buf_CS_t_b_02「弱霸体（黄）」）：挂它、时长用它自己的；变体（_sky）用本招的族。
	want := "cast:self:buf_CS_t_b_02::::0:开 finish:self::buf_CS_t_b_02:::0:开 break:self::buf_CS_t_b_02:::0:开"
	for _, skill := range []string{"CS_t_b", "CS_t_b_sky"} {
		if got := armorSummary(g.castArmorRows(skill, 1)); got != want {
			t.Errorf("%s:\n  got  %s\n  want %s", skill, got, want)
		}
	}
	// 描述是红的、族里的霸体状态是黄的：不拿黄的去当红的。
	g.skillDescs["cs_t_b"] = map[int]string{1: "出招过程为红霸体状态"}
	if got := armorSummary(g.castArmorRows("CS_t_b", 1)); !strings.Contains(got, "cast:self:buf_fixed_red::") {
		t.Errorf("红的挂通用的红，不用族里黄的: %s", got)
	}
}
