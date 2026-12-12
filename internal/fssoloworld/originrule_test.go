package fssoloworld

// originrule_test.go 身份的条件面（originrule.go）：夹具身份主表 + 夹具规则树验证
// 登录重算、700 / 705 / 702 / 706 的受理口径、条件变更后的刷新与下游点亮；真档看
// 新号可激活 / 可领取的身份数。

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/origindata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// installOriginFixture 夹具数据根（身份主表 + 规则树），换进进程级缓存。
//
//	[1] 激活＝实力 ≥ 5（100）；领取＝江湖声望 ≥ 700（101）
//	[2] 激活＝公式 200＝「身份 1 已获得」且实力 ≥ 5；没写领取条件
//	[3] 激活＝本服判不了的函数门（102）
//	[4] 激活＝女号（103）；领取＝江湖声望 ≥ 700
func installOriginFixture(t *testing.T, extraOrigin, loginDelete string) *Server {
	t.Helper()
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	t.Setenv("NINEYIN_ORIGIN_MODE", "conditions")
	root := t.TempDir()
	origin := "[1]\nActiveConditions=100\nGetConditions=101\nLevel=1\nType1=1\nType2=wulin\n" +
		"[2]\nActiveConditions=200\nLevel=2\nType1=1\nType2=wulin\n" +
		"[3]\nActiveConditions=102\nGetConditions=101\nType1=1\nType2=wulin\n" +
		"[4]\nActiveConditions=103\nGetConditions=101\nType1=1\nType2=wulin\n" + extraOrigin
	for path, body := range map[string]string{
		"share/task/origin/origin.ini":              origin,
		"share/task/origin/origin_check_delete.ini": loginDelete,
		"share/rule/condition.ini":                  "[100]\nType=1\nName=PowerLevel\nPara1=<>\nmin=5\n[101]\nType=5\nName=Repute_Record\nPara1=1\nPara2=repute_jianghu\nmin=700\n[102]\nType=19\nName=Func\nPara1=229\n[103]\nType=1\nName=Sex\nPara1===\nmin=0\n[104]\nType=8\nName=Origin_Completed\nPara1=1\nmin=1\n",
		"share/rule/condition_formula.ini":          "[200]\nFormula=104&100\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	installGateRules(t, root, "", "")
	resetOriginCatalog()
	t.Cleanup(resetOriginCatalog)
	return s
}

// originRoutes 字符串路由帧摘要："名字 [整参…]"。
func originRoutes(t *testing.T, frames [][]byte) []string {
	t.Helper()
	var out []string
	for _, f := range frames {
		if f[0] != 0x1E || len(f) < 4 || f[3] != 6 {
			continue
		}
		msg, err := entergen.ParseCustomMessage(f)
		if err != nil || len(msg.Values) == 0 || msg.Values[0].Type != 6 {
			continue
		}
		var args []string
		for _, v := range msg.Values[1:] {
			if v.Type == 2 {
				args = append(args, fmt.Sprint(v.Int32))
			}
		}
		out = append(out, msg.Values[0].Text+" ["+strings.Join(args, " ")+"]")
	}
	return out
}

func originPower(pl *Player, level int32) { pl.roleState.JingMaiState.PowerLevel = level }
func originRepute(pl *Player, count int32) {
	pl.roleState.Reputes = []rolestate.Repute{{Name: "repute_jianghu", Count: count}}
}
func originGotten(pl *Player, ids ...int32) { pl.roleState.OriginGotten = append([]int32(nil), ids...) }
func originNotify(pl *Player, id int32) bool {
	return pl.roleState.OriginNotified != nil && intSetHas(pl.roleState.OriginNotified, id)
}

// TestOriginLoginRebuild 登录重算：激活集＝已领取 ∪ 激活条件此刻满足的；旧口径
// 「全量激活」的档一次收回。
func TestOriginLoginRebuild(t *testing.T) {
	s := installOriginFixture(t, "", "")
	pl := newTaskTestPlayer(t, 71)

	// 新号（实力 0、男号）：什么都激活不了。
	if s.originLoginRebuild(pl) || len(pl.roleState.OriginActivated) != 0 {
		t.Fatalf("新号不该有激活的身份: %v", pl.roleState.OriginActivated)
	}
	// 实力 5：身份 1 可激活；3 的条件判不了、4 要女号——都不算。
	originPower(pl, 5)
	if !s.originLoginRebuild(pl) || len(pl.roleState.OriginActivated) != 1 || pl.roleState.OriginActivated[0] != 1 {
		t.Fatalf("实力 5 应只激活身份 1: %v", pl.roleState.OriginActivated)
	}
	// 身份 1 领到了：它照旧算激活，下游身份 2（公式 200＝1 已获得 且 实力 ≥ 5）点亮。
	originGotten(pl, 1)
	s.originLoginRebuild(pl)
	if len(pl.roleState.OriginActivated) != 2 || !intSetHas(pl.roleState.OriginActivated, 2) {
		t.Fatalf("1 已领取后应激活 1、2: %v", pl.roleState.OriginActivated)
	}
	// 旧口径的全量激活档：收回成按条件的那两个。
	pl.roleState.OriginActivated = []int32{1, 2, 3, 4}
	if !s.originLoginRebuild(pl) || len(pl.roleState.OriginActivated) != 2 {
		t.Fatalf("全量激活的档登录应收回到 2 个: %v", pl.roleState.OriginActivated)
	}
}

// TestOriginLoginDelete origin_check_delete.ini：登录时条件不满足的身份删掉
// （真表 [login_delete] 116709=2954,2955）。
func TestOriginLoginDelete(t *testing.T) {
	s := installOriginFixture(t, "", "//条件ID=身份ID，身份ID\n\n[login_delete]\n103=2,4\n")
	pl := newTaskTestPlayer(t, 74)
	originPower(pl, 5)
	pl.roleState.OriginPrized = []int32{2}
	originGotten(pl, 1, 2)
	if !s.originLoginRebuild(pl) {
		t.Fatal("删了身份 2，应报改了档")
	}
	if !intSetHas(pl.roleState.OriginGotten, 1) || intSetHas(pl.roleState.OriginGotten, 2) ||
		!intSetHas(pl.roleState.OriginActivated, 1) || intSetHas(pl.roleState.OriginActivated, 2) ||
		intSetHas(pl.roleState.OriginPrized, 2) {
		t.Fatalf("登录清理应删掉身份 2（已领取 / 已激活 / 已领奖）、留住 1: gotten=%v activated=%v prized=%v",
			pl.roleState.OriginGotten, pl.roleState.OriginActivated, pl.roleState.OriginPrized)
	}
	// 条件满足（女号）就不删。
	pl.roleState.Sex = 0
	originGotten(pl, 1, 2)
	pl.roleState.OriginActivated = []int32{1}
	s.originLoginRebuild(pl)
	if !intSetHas(pl.roleState.OriginGotten, 2) || !intSetHas(pl.roleState.OriginActivated, 2) {
		t.Fatalf("条件满足时登录清理不该删: gotten=%v activated=%v", pl.roleState.OriginGotten, pl.roleState.OriginActivated)
	}
}

// TestOriginLoginDeleteUnknown 登录清理的条件判不了就不删：条件是本服判不了的函数门、
// 或规则表缺席（求值器没建起来）。删除收不回来——已领奖位一起清，等于奖励能重领。
func TestOriginLoginDeleteUnknown(t *testing.T) {
	s := installOriginFixture(t, "", "[login_delete]\n102=1,2\n") // 102：判不了的函数门
	pl := newTaskTestPlayer(t, 76)
	originGotten(pl, 1, 2)
	pl.roleState.OriginActivated = []int32{1, 2}
	pl.roleState.OriginPrized = []int32{1}
	if s.originLoginRebuild(pl) || !intSetHas(pl.roleState.OriginGotten, 1) || !intSetHas(pl.roleState.OriginGotten, 2) ||
		!intSetHas(pl.roleState.OriginPrized, 1) {
		t.Fatalf("条件判不了不该删：gotten=%v activated=%v prized=%v",
			pl.roleState.OriginGotten, pl.roleState.OriginActivated, pl.roleState.OriginPrized)
	}
	// 规则表缺席：更不能删。
	installGateRules(t, t.TempDir(), "", "")
	dropOriginRules()
	if s.originLoginRebuild(pl) || !intSetHas(pl.roleState.OriginGotten, 1) || !intSetHas(pl.roleState.OriginGotten, 2) ||
		!intSetHas(pl.roleState.OriginPrized, 1) {
		t.Fatalf("规则表缺席不该删：gotten=%v activated=%v prized=%v",
			pl.roleState.OriginGotten, pl.roleState.OriginActivated, pl.roleState.OriginPrized)
	}
}

// TestOriginActiveAndGetGates 700 / 705 / 702 的受理口径：激活条件不满足拒；领取要
// 已激活且领取条件满足；没获得的身份不发奖；领到后下游身份线点亮。
func TestOriginActiveAndGetGates(t *testing.T) {
	s := installOriginFixture(t, "", "")
	pl := newTaskTestPlayer(t, 72)
	frames := captureFrames(t)

	// 700：实力 0 拒，零帧。
	s.handleOriginActiveCustom(pl, customMsg(clientCustomActiveOrigin, customInt(1)))
	if len(*frames) != 0 || len(pl.roleState.OriginActivated) != 0 {
		t.Fatalf("激活条件不满足应拒且零帧: frames=%d activated=%v", len(*frames), pl.roleState.OriginActivated)
	}
	originPower(pl, 5)
	*frames = nil
	s.handleOriginActiveCustom(pl, customMsg(clientCustomActiveOrigin, customInt(1)))
	if !intSetHas(pl.roleState.OriginActivated, 1) {
		t.Fatal("实力 5 应能激活身份 1")
	}
	if got := originRoutes(t, *frames); len(got) != 1 || got[0] != "get_a_new_origin [1]" {
		t.Fatalf("激活应走路由 get_a_new_origin: %q", got)
	}
	if rowFrames := originRowFramesOf(*frames); rowFrames[entergen.RecordOriginActive] != 1 || rowFrames[entergen.RecordOriginNotify] != 0 {
		t.Fatalf("激活只重写 Active 行: %v", rowFrames)
	}
	// 702 / 705：没获得不发奖；领取条件（声望 700）不满足拒。
	s.handleOriginGetPrizeCustom(pl, customMsg(clientCustomGetOriginPrize, customInt(1)))
	if intSetHas(pl.roleState.OriginPrized, 1) || len(pl.roleState.BagItems) != 0 {
		t.Fatal("没获得的身份不该发奖")
	}
	*frames = nil
	s.handleOriginGetCustom(pl, customMsg(clientCustomGetOrigin, customInt(1)))
	if intSetHas(pl.roleState.OriginGotten, 1) || len(*frames) != 0 {
		t.Fatalf("领取条件不满足应拒且零帧: gotten=%v frames=%d", pl.roleState.OriginGotten, len(*frames))
	}
	// 声望 700：领到——通知位清掉、三行重写；下游身份 2 随「1 已获得」点亮。
	pl.roleState.OriginNotified = []int32{1}
	originRepute(pl, 700)
	*frames = nil
	s.handleOriginGetCustom(pl, customMsg(clientCustomGetOrigin, customInt(1)))
	if !intSetHas(pl.roleState.OriginGotten, 1) || originNotify(pl, 1) {
		t.Fatalf("应领到身份 1 并清通知位: gotten=%v notified=%v", pl.roleState.OriginGotten, pl.roleState.OriginNotified)
	}
	if got := originRoutes(t, *frames); len(got) != 1 || got[0] != "get_origin_succeed [1]" {
		t.Fatalf("领取应走路由 get_origin_succeed: %q", got)
	}
	if !intSetHas(pl.roleState.OriginActivated, 2) {
		// 条件变更刷新是去抖的：这里直调到点函数。
		s.condRefresh(pl)
	}
	if !intSetHas(pl.roleState.OriginActivated, 2) {
		t.Fatalf("领到身份 1 后下游身份 2 应点亮: %v", pl.roleState.OriginActivated)
	}
	// 领过之后 702 才发奖。
	*frames = nil
	s.handleOriginGetPrizeCustom(pl, customMsg(clientCustomGetOriginPrize, customInt(1)))
	if !intSetHas(pl.roleState.OriginPrized, 1) {
		t.Fatal("已获得的身份 702 应发奖并置位")
	}
	// 判不了的条件（身份 3）与女号条件（身份 4）无论怎么补都激活不了。
	s.handleOriginActiveCustom(pl, customMsg(clientCustomActiveOrigin, customInt(3)))
	s.handleOriginActiveCustom(pl, customMsg(clientCustomActiveOrigin, customInt(4)))
	if intSetHas(pl.roleState.OriginActivated, 3) || intSetHas(pl.roleState.OriginActivated, 4) {
		t.Fatal("判不了 / 不满足的激活条件不该放行")
	}
}

// TestOriginRefreshNotify 条件变更后的刷新：激活条件落在受影响条件号上的身份重判；
// 可领取而没通知过的报 refresh_origin_condition [0, 身份号]，客户端回 706 记通知位，
// 之后不再重复报。
func TestOriginRefreshNotify(t *testing.T) {
	s := installOriginFixture(t, "", "")
	pl := newTaskTestPlayer(t, 73)
	frames := captureFrames(t)
	originPower(pl, 5)

	// 实力来源：身份 1 激活（Active 行）；没写领取条件的身份 2 要等「1 已获得」。
	*frames = nil
	s.condChanged(pl, condSrcProp("PowerLevel"))
	s.condRefresh(pl)
	if !intSetHas(pl.roleState.OriginActivated, 1) || intSetHas(pl.roleState.OriginActivated, 2) {
		t.Fatalf("实力来源的刷新应只激活身份 1: %v", pl.roleState.OriginActivated)
	}
	if got := originRoutes(t, *frames); len(got) != 0 {
		t.Fatalf("领取条件还没齐，不该报可领取: %q", got)
	}
	// 声望来源：身份 1 可领取了——报给客户端。
	originRepute(pl, 700)
	*frames = nil
	s.condChanged(pl, condSrcRepute)
	s.condRefresh(pl)
	if got := originRoutes(t, *frames); len(got) != 1 || got[0] != "refresh_origin_condition [0 1]" {
		t.Fatalf("应报 refresh_origin_condition [0 1]: %q", got)
	}
	// 客户端回 706 [1]：记通知位、Notify 行重写、m1 11800（身份名键）。
	*frames = nil
	s.handleOriginRequireNotifyCustom(pl, customMsg(clientCustomRequireNotifyOrigin, customInt(1)))
	if !originNotify(pl, 1) || originRowFramesOf(*frames)[entergen.RecordOriginNotify] != 1 {
		t.Fatalf("706 应记通知位并重写 Notify 行: notified=%v", pl.roleState.OriginNotified)
	}
	toasted := false
	for _, f := range *frames {
		if strings.Contains(string(f), "11800") && strings.Contains(string(f), "origin_1") {
			toasted = true
		}
	}
	if !toasted {
		t.Fatal("706 应回 m1 11800（您可挑战下列身份，参数 origin_1）")
	}
	// 再刷：已通知过，不重复报。
	*frames = nil
	s.condChanged(pl, condSrcRepute)
	s.condRefresh(pl)
	if got := originRoutes(t, *frames); len(got) != 0 {
		t.Fatalf("通知过的不该重复报: %q", got)
	}
	// 无关来源（背包）：没有身份的条件看背包，一帧不发。
	*frames = nil
	s.condChanged(pl, condSrcRec("ToolBox"))
	s.condRefresh(pl)
	if len(*frames) != 0 {
		t.Fatalf("无关来源不该发帧: %d", len(*frames))
	}
}

// TestOriginRuleRealData 真档量化（数字进文档）：1197 个身份里激活 / 领取表达式本服
// 判得了的有多少、卡在哪几类条件上，新号能激活 / 能领的有多少。
func TestOriginRuleRealData(t *testing.T) {
	s := newNpcTestServer(t)
	catalog := s.originCatalogOf()
	if catalog.Len() == 0 {
		t.Skip("身份目录缺席")
	}
	rules := s.originRulesOf()
	if rules.evaluator == nil {
		t.Skip("规则表缺席")
	}
	pl := newTaskTestPlayer(t, 75)
	view := s.condViewOf(pl, nil)
	// 表达式的条件号里有没有本服判不了的叶子（判不了的按不满足）；按「类型/名称」计数。
	unknown := make(map[string]int)
	seenUnknown := make(map[string]bool)
	unknownIn := func(atoms []string, tag string) bool {
		bad := false
		for _, atom := range atoms {
			for _, leaf := range rules.evaluator.Leaves(atom) {
				if rules.evaluator.KnownLeaf(view, leaf) {
					continue
				}
				bad = true
				key := rules.evaluator.Key(leaf)
				if !seenUnknown[tag+key] {
					seenUnknown[tag+key] = true
					unknown[key]++
				}
			}
		}
		return bad
	}
	var total, activeKnown, getKnown, activeNow, claimableNow, noGet int
	catalog.Each(func(o origindata.Origin) bool {
		total++
		x := rules.exprs[o.ID]
		if x == nil {
			return true
		}
		if !unknownIn(x.activeAtoms, "a") {
			activeKnown++
		}
		switch {
		case x.getText == "":
			noGet++
		case !unknownIn(x.getAtoms, "g"):
			getKnown++
		}
		if rules.activeOK(view, o.ID) {
			activeNow++
			if x.getText == "" || rules.getOK(view, o.ID) {
				claimableNow++
			}
		}
		return true
	})
	top := make([]string, 0, len(unknown))
	for key := range unknown {
		top = append(top, fmt.Sprintf("%s=%d", key, unknown[key]))
	}
	sort.Strings(top)
	t.Logf("身份 %d：激活表达式判得了 %d、领取表达式判得了 %d（没写领取条件 %d）；判不了的叶子：%s；新号可激活 %d、其中可领取 %d",
		total, activeKnown, getKnown, noGet, strings.Join(top, " "), activeNow, claimableNow)
	if activeKnown == 0 || activeNow == 0 || activeNow > total/10 {
		t.Fatalf("量化数字不对劲：activeKnown=%d activeNow=%d total=%d", activeKnown, activeNow, total)
	}
}

// TestGmOriginWhy gm origin why：两条表达式的逐条件读数与状态。
func TestGmOriginWhy(t *testing.T) {
	s := installOriginFixture(t, "", "")
	pl := newTaskTestPlayer(t, 76)
	why := func(id string) []string {
		t.Helper()
		return botLines(gmTaskReply(t, func(nc net.Conn) {
			s.gmOriginCommand(nc, pl, "测试", []string{"origin", "测试", "why", id})
		}))
	}
	has := func(lines []string, want ...string) {
		t.Helper()
		for _, w := range want {
			found := false
			for _, line := range lines {
				found = found || strings.Contains(line, w)
			}
			if !found {
				t.Errorf("应答里没有 %q：\n%s", w, strings.Join(lines, "\n"))
			}
		}
	}
	has(why("2"), "［未激活］", "激活条件：200 ［不满足］", "200 [formula] 不满足；没满足：100 104",
		"104 [type 8/Origin_Completed] 不满足", "100 [type 1/PowerLevel] 不满足", "领取条件：没写条件（算满足）")
	originPower(pl, 5)
	originGotten(pl, 1)
	has(why("2"), "［未激活］", "激活条件：200 ［满足］")
	has(why("1"), "［已领取］", "激活条件：100 ［满足］", "101 [type 5/Repute_Record] 不满足；没满足：101")
}
