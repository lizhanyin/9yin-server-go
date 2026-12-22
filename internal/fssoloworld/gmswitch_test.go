package fssoloworld

// gmswitch_test.go gm switch（gmswitch.go）：开关名字表的扫描与缓存、全量读数的行协议、
// 多号开关与全关、九阴志阶段的无目标设定（函数门 22 / 33 跟着走、在线玩家重收 419）。

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/lizhanyin/9yin-server-go/internal/jyzdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// 开关名字表：只认 desc_switch_ 前缀的行；先到的表胜出、同表首见胜出；键不分大小写；
// | 换全角、控制字符不进协议；GBK 档照样读；一张表都读不到回 nil。
func TestScanSwitchNames(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("desc.idres", "\xEF\xBB\xBFdesc_item_1=物品说明\r\n  desc_switch_1037=篝火大会\r\n"+
		"desc_switch_182=夏日|大战\x07山贼\r\n//desc_switch_9=注释不算\r\ndesc_switch_buzhidao=星渺阁师门大会开关\r\n"+
		"desc_switch_1037=同表后到的重复行\r\ndesc_switch_empty=\r\ndesc_switch_=只有前缀\r\n")
	write("desc2.idres", "desc_switch_1037=后到的表\r\ndesc_switch_1016=福袋活动开关\r\ndesc_switch_Big=大写键\r\n")
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("desc_switch_26=泰山封武胜负彩开关\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	write("interface.idres", string(gbk)) // GBK 档：合法 UTF-8 检查不过 → 按 GBK 解码

	names := scanSwitchNames(dir)
	want := map[string]string{
		"1037": "篝火大会", "182": "夏日｜大战山贼", "buzhidao": "星渺阁师门大会开关",
		"1016": "福袋活动开关", "big": "大写键", "26": "泰山封武胜负彩开关", "empty": "",
	}
	if len(names) != len(want) {
		t.Fatalf("开关名表 = %v, want %v", names, want)
	}
	for id, name := range want {
		if names[id] != name {
			t.Errorf("开关 %s = %q, want %q", id, names[id], name)
		}
	}
	if scanSwitchNames(t.TempDir()) != nil {
		t.Fatal("一张表都读不到应回 nil（不缓存）")
	}
}

// switchNameRootsOnly 用例内开关名字表只认 roots 这些数据根（不落仓内 testdata 的小样字表）。
func switchNameRootsOnly(t *testing.T, roots ...string) {
	t.Helper()
	saved := switchNameRoots
	switchNameRoots = func() []string { return roots }
	t.Cleanup(func() { switchNameRoots = saved })
}

// 字表缓存按（数据根, 各表 mtime + size）：改了字表就重扫；字表缺席回空表且不缓存（数据根
// 稍后有了就能装上）。
func TestSwitchNameTableCache(t *testing.T) {
	switchNamesReset()
	t.Cleanup(switchNamesReset)
	root := t.TempDir()
	switchNameRootsOnly(t, root)
	dir := filepath.Join(root, "text", "chineses")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := switchNameTable(); len(got) != 0 {
		t.Fatalf("字表缺席应回空表: %v", got)
	}
	switchNamesMu.Lock()
	cached := switchNames != nil
	switchNamesMu.Unlock()
	if cached {
		t.Fatal("字表缺席不该缓存")
	}
	path := filepath.Join(dir, "desc.idres")
	for _, step := range []struct{ body, id, name string }{
		{"desc_switch_1=甲\r\n", "1", "甲"},
		{"desc_switch_1=乙\r\ndesc_switch_2=丙\r\n", "1", "乙"}, // 改字表（size 变）→ 重扫
	} {
		if err := os.WriteFile(path, []byte(step.body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := switchNameTable(); got[step.id] != step.name {
			t.Fatalf("开关名表 = %v, want %s=%s", got, step.id, step.name)
		}
	}
	if got := switchNameTable(); got["2"] != "丙" || gmSwitchNamesSource() != filepath.ToSlash(dir) {
		t.Fatalf("开关名表 / 来源 = %v / %q", got, gmSwitchNamesSource())
	}
}

// 真数据根（NINEYIN_SWITCH_TEST_ROOT＝带 text/chineses/*.idres 的 Res）：四张字表并起来
// 2026-12 清点 712 个号（desc.idres 178 + desc2 437 + desc3 36 + interface 61，键互不重叠），
// 首扫（四十余 MB）与缓存命中的耗时各记一笔——gm 命令跑在事件循环上，这个量级决定要不要
// 启动预热。只记不断言：机器有负载时计时不稳。
func TestSwitchNamesRealRoot(t *testing.T) {
	root := os.Getenv("NINEYIN_SWITCH_TEST_ROOT")
	if root == "" {
		t.Skip("set NINEYIN_SWITCH_TEST_ROOT to run against the real data root")
	}
	switchNamesReset()
	t.Cleanup(switchNamesReset)
	switchNameRootsOnly(t, root)
	start := time.Now()
	names := switchNameTable()
	scan := time.Since(start)
	start = time.Now()
	if cached := switchNameTable(); len(cached) != len(names) {
		t.Fatalf("缓存命中应回同一份：%d / %d 个", len(cached), len(names))
	}
	for _, want := range []string{"1037", "1368", "26", "buzhidao"} {
		if names[want] == "" {
			t.Errorf("真字表里 %s 应有名字", want)
		}
	}
	if len(names) < 700 {
		t.Errorf("真字表开关名 = %d 个，want ≥ 700", len(names))
	}
	t.Logf("开关名表 %d 个：首扫 %s，缓存命中 %s", len(names), scan, time.Since(start))
}

// switchFixture 活动开关 + 九阴志函数门的规则树与任务目录：9403 接取条件＝开关 2040；
// 9404 接取＝第三章进行中、提交＝第三章已完成；9405 提交＝开关 7。字表（只在返回的数据根
// root 下）给 2040 / 30 两个名字。
func switchFixture(t *testing.T) (*Server, *Player, func(fields ...string) []string, string) {
	t.Helper()
	saved := openActivitySwitches()
	t.Cleanup(func() { setActivitySwitches(saved) })
	t.Setenv("NINEYIN_ACTIVITY_SWITCHES", "")
	setActivitySwitches(nil)
	jyzdata.Override(jyzdata.Builtin())
	t.Cleanup(jyzdata.ResetCache)
	jyzReset(t)
	switchNamesReset()
	t.Cleanup(switchNamesReset)
	root := t.TempDir()
	switchNameRootsOnly(t, root)
	dir := filepath.Join(root, "text", "chineses")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "desc.idres"), []byte("desc_switch_2040=活动甲\r\ndesc_switch_30=活动乙\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	installGateRules(t, t.TempDir(), lifeFixtureConditions+
		"[104]\nType=19\nName=Func\nPara1=27\nPara2=2040\n"+
		"[105]\nType=19\nName=Func\nPara1=22\nPara2=3\n"+
		"[106]\nType=19\nName=Func\nPara1=33\nPara2=3\n"+
		"[107]\nType=19\nName=Func\nPara1=27\nPara2=7\n", "")
	tasks := map[int]taskdata.Task{
		9403: lifeTask(9403, func(task *taskdata.Task) { task.AcceptLimits = []string{"104"} }),
		9404: lifeTask(9404, func(task *taskdata.Task) { task.AcceptLimits, task.SubmitLimits = []string{"105"}, []string{"106"} }),
		9405: lifeTask(9405, func(task *taskdata.Task) { task.SubmitLimits = []string{"107"} }),
	}
	installGateCatalog(t, tasks, lifeBindings(tasks))
	pl := newTaskTestPlayer(t, 66)
	blankTasks(pl)
	gm := func(fields ...string) []string {
		t.Helper()
		return botLines(gmTaskReply(t, func(nc net.Conn) { s.gmSwitchCommand(nc, fields) }))
	}
	return s, pl, gm, root
}

// switchHas 应答里每个 want 都有一行含它。
func switchHas(t *testing.T, lines []string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, w) }) {
			t.Errorf("应答里没有 %q：\n%s", w, strings.Join(lines, "\n"))
		}
	}
}

// gm switch（裸命令）的行协议：计数头、jyz 行（生效值在前、设值在后）、章节行（章名＋函数门
// 22 / 33 的任务数，两门同章一条任务只记一次）、开关行（字表全部 ∪ 条件里带而字表没登的；
// 数字号升序）；末行 end。list 是同一份数据的人读形。
func TestGmSwitchDumpProtocol(t *testing.T) {
	_, _, gm, root := switchFixture(t)
	setActivitySwitches([]string{"30", "2040"})
	jyzMu.Lock()
	jyzStage, jyzActive = 5, 0 // 第五章没开启：前四章已完成
	jyzMu.Unlock()

	lines := gm("switch")
	want := []string{
		"gm switch: 开关 3 个（开 2，带任务条件的 2）；九阴志 8 章，阶段 5",
		"jyz|8|5|0|5|0||4",
		"chapter|1|二内|3|4|0",
		"chapter|2|三内|6|4|0",
		"chapter|3|镇派|7|3|1",
		"chapter|4|四内|6|5|0",
		"chapter|5|六品装备|4|2|0",
		"chapter|6|五内|7|7|0",
		"chapter|7|新门派|5|13|0",
		"chapter|8|六内|4|3|0",
		"switch|7|0|1|",
		"switch|30|1|0|活动乙",
		"switch|2040|1|1|活动甲",
		"end",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("裸命令应答 =\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}

	list := gm("switch", "list")
	switchHas(t, list, "gm switch：开着 [2040 30]（启动环境变量 NINEYIN_ACTIVITY_SWITCHES=\"\"；缺省全关）",
		"  共 3 个开关（开 2，带任务条件的 2）；名字取 "+filepath.ToSlash(filepath.Join(root, "text", "chineses"))+" 的 desc_switch_<号>",
		"  开关 7 [关] 带它的条件的任务 1 条",
		"  开关 30 [开] 带它的条件的任务 0 条  活动乙",
		"  开关 2040 [开] 带它的条件的任务 1 条  活动甲",
		"end")
	if has := slices.ContainsFunc(list, func(line string) bool { return strings.Contains(line, "usage") }); has {
		t.Fatalf("list 不该回用法行：\n%s", strings.Join(list, "\n"))
	}
}

// open / close 一次多个号、没开的号关了不报错、close * 全关；缺号 / 认不得的动作回用法。
func TestGmSwitchToggle(t *testing.T) {
	s, pl, gm, _ := switchFixture(t)
	evaluator := s.taskGateEvaluator(s.npcTaskCatalogOf())
	sat := func(id string) bool { return evaluator.Satisfied(s.condViewOf(pl, s.npcTaskCatalogOf()), id) }

	switchHas(t, gm("switch", "open", "26", "1037"), "gm switch open 26 1037：现在开着 [1037 26]", "end")
	switchHas(t, gm("switch", "close", "26"), "gm switch close 26：现在开着 [1037]")
	switchHas(t, gm("switch", "open", "2040", "1037"), "gm switch open 2040 1037：现在开着 [1037 2040]") // 开过的再开不重复
	if !sat("104") {
		t.Fatal("开关 2040 开了：函数门 27 应成立")
	}
	switchHas(t, gm("switch", "close", "2040", "182"), "gm switch close 2040 182：现在开着 [1037]") // 182 没开：不报错
	if sat("104") {
		t.Fatal("开关 2040 关了：函数门 27 应不成立")
	}
	switchHas(t, gm("switch", "close", "*"), "gm switch close *：现在开着 []")
	switchHas(t, gm("switch", "open", "*"), "gm switch open *：现在开着 []") // * 不是开关号
	for _, fields := range [][]string{{"switch", "bogus"}, {"switch", "open"}, {"switch", "close"}} {
		if lines := gm(fields...); !strings.Contains(lines[0], "usage: gm switch") {
			t.Errorf("gm %s 应回用法：%q", strings.Join(fields, " "), lines[0])
		}
	}
}

// gm switch jyz（无目标）：设阶段 / 进行中章后函数门 22 / 33 跟着走（各阶段的任务随之放出来）、
// 名册里的在线玩家重判条件并重收 419（阶段没变不重发）；回缺省；参数错回用法 / 不是整数。
func TestGmSwitchJyz(t *testing.T) {
	s, pl, gm, _ := switchFixture(t)
	out := captureFrames(t)
	evaluator := s.taskGateEvaluator(s.npcTaskCatalogOf())
	sat := func(id string) bool { return evaluator.Satisfied(s.condViewOf(pl, s.npcTaskCatalogOf()), id) }
	// 名册里一个在场玩家（目标 pl 不在名册里——gm switch jyz 无目标，只靠名册）与一个没进场的
	online := s.players.AddPlayer(52, 1, "acct52")
	online.State = PlOnline
	if st, err := rolestate.BuildRoleState(rolestate.DefaultBook, 1, "", 0); err != nil {
		t.Fatal(err)
	} else {
		online.roleState, online.haveRoleState = st, true
	}
	online.setWireIdent(wireIdent{0x350000F3, 0x0000102A})
	s.players.AddPlayer(53, 1, "acct53") // 没进场：重判函数门是空操作、不收 419
	t.Cleanup(func() { s.players.RemovePlayer(52, 1); s.players.RemovePlayer(53, 1) })

	switchHas(t, gm("switch", "jyz"), "gm switch jyz: 目录 8 章；阶段 4（设 0，env 未设，419 发 4）进行中章 4（设 -1）；下发 4 章", "end")
	if got := jyzLines(t, out); len(got) != 0 {
		t.Fatalf("只读不该发帧: %q", got)
	}
	if sat("105") || !sat("106") {
		t.Fatal("缺省阶段 4：第三章应已完成、不在进行中")
	}

	// 开到第三章进行中：第三章「已完成」的条件不再成立、「进行中」的成立；在场玩家收 419。
	switchHas(t, gm("switch", "jyz", "stage", "3", "active", "3"),
		"gm switch jyz: 目录 8 章；阶段 3（设 3，env 未设，419 发 3）进行中章 3（设 3）；下发 3 章")
	if !sat("105") || sat("106") {
		t.Fatal("阶段 3 进行中：函数门 22 应成立、33 不成立")
	}
	if got := jyzLines(t, out); len(got) != 1 || got[0] != "m419 3" {
		t.Fatalf("在场玩家应重收 419: %q", got)
	}
	online.npcMu.Lock()
	_, src22 := online.condSrcs["func:22"]
	_, src33 := online.condSrcs["func:33"]
	online.npcMu.Unlock()
	if !src22 || !src33 {
		t.Fatal("在场玩家应登记九阴志函数门的条件重判")
	}
	if got := jyzAsk(t, s, pl, out, 1); len(got) != 1 || got[0] != jyzDomainLine+"2 3" {
		t.Fatalf("全服阶段 3：章节数 = %q, want 3", got)
	}

	// 只改进行中章（阶段没变）：条件照重判，419 不重发。
	switchHas(t, gm("switch", "jyz", "active", "0"), "阶段 3（设 3，env 未设，419 发 3）进行中章 0（设 0）；下发 2 章")
	if sat("105") {
		t.Fatal("第三章没开启：函数门 22 应不成立")
	}
	if got := jyzLines(t, out); len(got) != 0 {
		t.Fatalf("阶段没变不该重发 419: %q", got)
	}
	switchHas(t, gm("switch", "jyz", "stage", "9"), "阶段 9（设 9，env 未设，419 发 6）进行中章 0（设 0）；下发 8 章")
	if !sat("106") {
		t.Fatal("阶段 9：第三章应已完成")
	}
	if got := jyzLines(t, out); len(got) != 1 || got[0] != "m419 6" {
		t.Fatalf("阶段变了应重收 419（夹到宝箱表末档 6）: %q", got)
	}

	// 回缺省。
	switchHas(t, gm("switch", "jyz", "stage", "0", "active", "-1"), "阶段 4（设 0，env 未设，419 发 4）进行中章 4（设 -1）；下发 4 章")
	if got := jyzLines(t, out); len(got) != 1 || got[0] != "m419 4" {
		t.Fatalf("回缺省应重收 419: %q", got)
	}

	// 带目标的 gm jyz <who> stage 改阶段：名册里的在场玩家同样重收 419，不只目标。
	switchHas(t, botLines(gmTaskReply(t, func(nc net.Conn) { s.gmJyzCommand(nc, pl, "me", []string{"jyz", "me", "stage", "5"}) })),
		"gm jyz: me 目录 8 章；阶段 5（设 5，env 未设，419 发 5）进行中章 5（设 -1）；下发 5 章")
	if got := jyzLines(t, out); len(got) != 2 || got[0] != "m419 5" || got[1] != "m419 5" {
		t.Fatalf("目标与名册里的在场玩家各重收一份 419: %q", got)
	}
	if online.jyzToldStep != 5 {
		t.Fatalf("带目标改阶段：名册里的在场玩家也应跟上（jyzToldStep=%d）", online.jyzToldStep)
	}
	if has := slices.Contains(gm("switch", "jyz", "stage", "x"), "gm switch jyz: \"x\" 不是整数"); !has {
		t.Fatal("非整数应回「不是整数」")
	}
	for _, fields := range [][]string{{"switch", "jyz", "bogus", "1"}, {"switch", "jyz", "stage"}} {
		if lines := gm(fields...); !strings.Contains(lines[0], "usage: gm switch") {
			t.Errorf("gm %s 应回用法：%q", strings.Join(fields, " "), lines[0])
		}
	}
}
