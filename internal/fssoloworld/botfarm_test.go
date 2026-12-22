// botfarm_test.go 常驻机器人投放器（botfarm.go / botshadow.go）与机器人互不相见：
// 数量口径（总数为准、按图随机分摊）、对账增减、观众 LOD、gm robot 行协议、合成离线化身的
// 不落盘 / 不计上限 / 站位散布、绑票每日上限（docs/combat/在线机器人与离线机器人设计书.md §十二）。
package fssoloworld

import (
	"fmt"
	"math"
	"math/rand"
	"net"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/scenedata"
)

// farmScenes 把可投放的图换成 scenes，投放器立刻开始对账（用例结束还原）。生成的时间预算
// 放宽：用例里登录链同样走探盘（没设 NINEYIN_DATA_ROOT，一只要几十毫秒），不放宽的话一拍
// 只上得了 1 只，数不出只数上限（预算本身见 TestBotFarmSpawnBudget）。
func farmScenes(t *testing.T, s *Server, scenes ...scenedata.Scene) {
	t.Helper()
	prevList, prevKeys := botFarmSceneList, botFarmKeys
	botFarmSceneList, botFarmKeys = scenes, botFarmSceneKeys(scenes)
	prevBudget := botFarmSpawnBudget
	botFarmSpawnBudget = time.Hour
	t.Cleanup(func() {
		botFarmSceneList, botFarmKeys = prevList, prevKeys
		botFarmSpawnBudget = prevBudget
	})
	s.farm = botFarm{} // started 零值＝不等启动延迟
}

// farmBots 在场的常驻机器人（按投放序号升序）。
func farmBots(s *Server) []*Player {
	var out []*Player
	for _, pl := range s.players.Snapshot() {
		if pl.botLive() && pl.bot.resident {
			out = append(out, pl)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].bot.seqNo < out[j].bot.seqNo })
	return out
}

func TestBotFarmEffective(t *testing.T) {
	keys := []string{"city01", "city02", "school01"}
	eq := func(got, want map[string]int) bool {
		if len(got) != len(want) {
			return false
		}
		for k, v := range want {
			if got[k] != v {
				return false
			}
		}
		return true
	}
	// 各图之和 12 超过总数 10：按比例缩（5 / 2 / 2），余数给小数部分大的（平手按 keys 序）；
	// 不在 keys 里的图（born01）不认。
	got := botFarmEffective(botFarmGroup{Total: 10, Maps: map[string]int{"city01": 6, "city02": 3, "school01": 3, "born01": 9}}, keys)
	if want := map[string]int{"city01": 5, "city02": 3, "school01": 2}; !eq(got, want) {
		t.Fatalf("超总数：got %v，want %v", got, want)
	}
	// 之和不足总数：不补。
	if got := botFarmEffective(botFarmGroup{Total: 100, Maps: map[string]int{"city01": 4}}, keys); !eq(got, map[string]int{"city01": 4}) {
		t.Fatalf("不足总数：got %v", got)
	}
	// 总数 0 ＝ 一只都不投；没有目标也是。
	if got := botFarmEffective(botFarmGroup{Maps: map[string]int{"city01": 4}}, keys); len(got) != 0 {
		t.Fatalf("总数 0：got %v", got)
	}
	if got := botFarmEffective(botFarmGroup{Total: 5}, keys); len(got) != 0 {
		t.Fatalf("没有目标：got %v", got)
	}
	// 刚好对半：余数给 keys 序在前的。
	if got := botFarmEffective(botFarmGroup{Total: 7, Maps: map[string]int{"school01": 7, "city01": 7}}, keys); !eq(got, map[string]int{"city01": 4, "school01": 3}) {
		t.Fatalf("平手：got %v", got)
	}
}

// farmMapsEq 两个「图 → 只数」相等（缺键当 0）。
func farmMapsEq(got, want map[string]int) bool {
	if len(got) != len(want) {
		return false
	}
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}

// farmPlanSum 一份计划之和（只认 keys）。
func farmPlanSum(m map[string]int, keys []string) int { return botFarmSum(m, keys) }

// farmPickStill 把随机分摊的权重固定成「都取下沿」（＝按底权重均摊，余数给 keys 序在前的），
// 用例结束还原。
func farmPickStill(t *testing.T) {
	t.Helper()
	pick := botFarmPick
	botFarmPick = func(int) int { return 0 }
	t.Cleanup(func() { botFarmPick = pick })
}

// TestBotFarmApportion 最大余数法：放大 / 缩小都分满 target，平手按 keys 序；只认 keys 里的图。
func TestBotFarmApportion(t *testing.T) {
	keys := []string{"a", "b", "c"}
	if got := botFarmApportion(map[string]int{"a": 5, "b": 3, "c": 2}, 4, keys); !farmMapsEq(got, map[string]int{"a": 2, "b": 1, "c": 1}) {
		t.Fatalf("缩小 10 → 4：got %v", got)
	}
	if got := botFarmApportion(map[string]int{"a": 1, "b": 1, "c": 2}, 9, keys); !farmMapsEq(got, map[string]int{"a": 2, "b": 2, "c": 5}) {
		t.Fatalf("放大 4 → 9：got %v", got)
	}
	if got := botFarmApportion(map[string]int{"a": 3, "c": 4}, 7, keys); !farmMapsEq(got, map[string]int{"a": 3, "c": 4}) {
		t.Fatalf("刚好分完应是原值：got %v", got)
	}
	if got := botFarmApportion(map[string]int{"a": 1, "zz": 9}, 5, keys); !farmMapsEq(got, map[string]int{"a": 5}) {
		t.Fatalf("不在 keys 里的图不认：got %v", got)
	}
	if got := botFarmApportion(map[string]int{"a": 3}, 0, keys); len(got) != 0 {
		t.Fatalf("target 0 回空：got %v", got)
	}
	if got := botFarmApportion(map[string]int{"a": 0}, 5, keys); len(got) != 0 {
		t.Fatalf("权重全 0 回空：got %v", got)
	}
}

// TestBotFarmSplit 按总数随机分摊：之和＝总数、只分给底权重 > 0 的图；权重不摇时就是按底权重
// 均摊；摇了各图份额落在幅度带里（权重在均摊的 50%～150% 之间）。
func TestBotFarmSplit(t *testing.T) {
	keys := []string{"a", "b", "c", "none"}
	base := map[string]int{"a": 1, "b": 1, "c": 3, "none": 0}
	still, top := func(int) int { return 0 }, func(n int) int { return n - 1 }
	if got := botFarmSplit(100, base, keys, still); !farmMapsEq(got, map[string]int{"a": 20, "b": 20, "c": 60}) {
		t.Fatalf("权重不摇：按底权重 1:1:3 分 100，got %v", got)
	}
	if got := botFarmSplit(100, base, keys, top); !farmMapsEq(got, map[string]int{"a": 20, "b": 20, "c": 60}) {
		t.Fatalf("都摇到上沿＝等比放大，应与不摇同：got %v", got)
	}
	// 只有 c 摇到上沿（pick 按 keys 序调，底权重 0 的图不调）：权重 a 50 / b 50 / c 450 →
	// 9.09 / 9.09 / 81.82，余数给小数部分大的 c。
	calls := -1
	onlyC := func(n int) int {
		calls++
		if calls == 2 {
			return n - 1
		}
		return 0
	}
	if got := botFarmSplit(100, base, keys, onlyC); !farmMapsEq(got, map[string]int{"a": 9, "b": 9, "c": 82}) {
		t.Fatalf("只有 c 摇到上沿：got %v", got)
	}
	if calls != 2 {
		t.Fatalf("pick 应按 keys 序调 3 次（底权重 0 的图不调），got %d 次", calls+1)
	}
	// 真随机（固定种子）：之和＝总数、没有 none。
	r := rand.New(rand.NewSource(7))
	for _, total := range []int{1, 7, 1000, 10000} {
		got := botFarmSplit(total, base, keys, r.Intn)
		if farmPlanSum(got, keys) != total {
			t.Fatalf("总数 %d：各图之和 got %d（%v）", total, farmPlanSum(got, keys), got)
		}
		if _, ok := got["none"]; ok {
			t.Fatalf("底权重 0 的图不该分到：%v", got)
		}
	}
	if got := botFarmSplit(5, map[string]int{"a": 0}, keys, still); len(got) != 0 {
		t.Fatalf("没有可分摊的图回空：got %v", got)
	}
	if got := botFarmSplit(0, base, keys, still); len(got) != 0 {
		t.Fatalf("总数 0 回空：got %v", got)
	}
	// 幅度带：三张等底的图分 10000，每张都在均摊（3333）的 1/7 以上、3/5 以下
	// （权重 50 对其余两张各 150 ＝ 1/7；150 对其余各 50 ＝ 3/5），取整再放宽。
	r = rand.New(rand.NewSource(11))
	got := botFarmSplit(10000, map[string]int{"a": 1, "b": 1, "c": 1}, keys[:3], r.Intn)
	if farmPlanSum(got, keys) != 10000 {
		t.Fatalf("之和：got %d（%v）", farmPlanSum(got, keys), got)
	}
	for k, v := range got {
		if v < 1420 || v > 6010 {
			t.Fatalf("%s=%d 落在幅度带外：%v", k, v, got)
		}
	}
}

// TestBotFarmSetMap 手工改一张图：总数不动，其余按原值比例让出 / 补上（之和仍是总数）；0＝撤出
// 计划；不小于总数＝全给它；总数 0 时设某图 N 就把总数定成 N；只有这一张图时撤了它计划就空了。
func TestBotFarmSetMap(t *testing.T) {
	keys := []string{"a", "b", "c"}
	g := botFarmGroup{Total: 10, Maps: map[string]int{"a": 5, "b": 3, "c": 2}}
	botFarmSetMap(&g, "b", 6, keys) // 剩下 4 按 a:c＝5:2 分 → 2.86 / 1.14
	if !farmMapsEq(g.Maps, map[string]int{"a": 3, "b": 6, "c": 1}) || g.Total != 10 {
		t.Fatalf("改 b=6：got total=%d %v", g.Total, g.Maps)
	}
	botFarmSetMap(&g, "c", 0, keys) // 撤出 c，a:b＝3:6 分满 10 → 3.33 / 6.67
	if !farmMapsEq(g.Maps, map[string]int{"a": 3, "b": 7}) || g.Total != 10 {
		t.Fatalf("撤 c：got total=%d %v", g.Total, g.Maps)
	}
	botFarmSetMap(&g, "a", 99, keys) // 不小于总数：全给 a
	if !farmMapsEq(g.Maps, map[string]int{"a": 10}) || g.Total != 10 {
		t.Fatalf("a=99：got total=%d %v", g.Total, g.Maps)
	}
	botFarmSetMap(&g, "a", 0, keys) // 只有这一张图：撤了计划就空
	if len(g.Maps) != 0 || g.Total != 10 {
		t.Fatalf("撤唯一的一张：got total=%d %v", g.Total, g.Maps)
	}
	g = botFarmGroup{}
	botFarmSetMap(&g, "b", 4, keys) // 总数 0：总数定成 4
	if g.Total != 4 || !farmMapsEq(g.Maps, map[string]int{"b": 4}) {
		t.Fatalf("总数 0 时设图：got total=%d %v", g.Total, g.Maps)
	}
	g = botFarmGroup{Total: 10, Maps: map[string]int{"b": 4}}
	botFarmSetMap(&g, "b", 7, keys) // 没有别的图可让：差额不补（生效之和 7 < 10）
	if !farmMapsEq(g.Maps, map[string]int{"b": 7}) || farmPlanSum(botFarmEffective(g, keys), keys) != 7 {
		t.Fatalf("只有这一张图改大：got %v", g.Maps)
	}
}

func TestBotFarmReconcile(t *testing.T) {
	f := botOwnerPrep(t, newCombatFixture(t, 8, nil))
	s := f.s
	farmScenes(t, s, scenedata.Scene{Resource: f.scene, Config: f.scene, Category: scenedata.CategoryCity,
		Landing: scenedata.Waypoint{X: 100, Y: 5, Z: 200}})
	s.farm.cfg = botFarmConfig{Enabled: true, Online: botFarmGroup{Total: 3, Maps: map[string]int{f.scene: 3}}}
	s.botFarmTick(time.Now())
	bots := farmBots(s)
	if len(bots) != min(3, botFarmSpawnMax) {
		t.Fatalf("一拍应上 %d 只，got %d", min(3, botFarmSpawnMax), len(bots))
	}
	bot := bots[0]
	bot.npcMu.Lock()
	scene := bot.npcScene
	bot.npcMu.Unlock()
	if bot.State != PlOnline || !bot.botLive() || !bot.bot.resident || bot.bot.owner != 0 ||
		bot.bot.home != f.scene || bot.bot.mode != botRoam || scene != f.scene {
		t.Fatalf("常驻机器人形态不对：state=%v live=%v resident=%v owner=%#x home=%q mode=%v scene=%q",
			bot.State, bot.botLive(), bot.bot.resident, bot.bot.owner, bot.bot.home, bot.bot.mode, scene)
	}
	// 真人在场且在近处：不冻结、不慢拍。
	if bot.bot.frozen || bot.bot.slow {
		t.Fatalf("真人在近处时不该冻结 / 慢拍：frozen=%v slow=%v", bot.bot.frozen, bot.bot.slow)
	}
	// 名额口径：总表人数含、在线数不含；生成者那边的上限不计常驻。
	if s.players.Count() != 4 || s.players.CountOnline() != 1 || s.botCount() != 0 || s.botFarmOnline() != 3 {
		t.Fatalf("名额口径：Count=%d CountOnline=%d botCount=%d farmOnline=%d",
			s.players.Count(), s.players.CountOnline(), s.botCount(), s.botFarmOnline())
	}
	// 真人与机器人照常互见。
	presenceMu.Lock()
	linked := f.pl.presence.peers[presenceKey(bot)] == bot && bot.presence.peers[presenceKey(f.pl)] == f.pl
	presenceMu.Unlock()
	if !linked {
		t.Fatal("真人与常驻机器人应互见")
	}

	// 缩到 1 只：先撤最近生成的两只，留投放序号最小的。
	s.farm.cfg.Online.Maps[f.scene] = 1
	s.botFarmTick(time.Now())
	if bots = farmBots(s); len(bots) != 1 || bots[0] != bot {
		t.Fatalf("缩员后应只剩最早的那一只，got %d", len(bots))
	}
	// 人离开这张图：冻结。
	f.pl.npcMu.Lock()
	f.pl.npcScene = "别的图"
	f.pl.npcMu.Unlock()
	s.botFarmTick(time.Now())
	if !bot.bot.frozen {
		t.Fatal("本图没有真人时应冻结")
	}
	// 人在图里但在远处：慢拍。
	f.pl.npcMu.Lock()
	f.pl.npcScene = f.scene
	f.pl.npcMu.Unlock()
	f.pl.roleState.Position = [4]float64{1000, 5, 200, 0}
	s.botFarmTick(time.Now())
	if bot.bot.frozen || !bot.bot.slow {
		t.Fatalf("真人在远处时应慢拍：frozen=%v slow=%v", bot.bot.frozen, bot.bot.slow)
	}
	// 关开关：清场。
	s.farm.cfg.Enabled = false
	s.botFarmTick(time.Now())
	if len(farmBots(s)) != 0 || s.botFarmOnline() != 0 {
		t.Fatalf("关开关应清场：剩 %d 只", len(farmBots(s)))
	}
}

// TestPresenceBotsDoNotSeeEachOther 机器人之间不互见（进场与走进视口都不建档）；机器人与
// 真人照常互见。
func TestPresenceBotsDoNotSeeEachOther(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	second, err := f.s.botSpawn(f.pl, botFollow, "", botSpawnAhead, math.Pi)
	if err != nil {
		t.Fatalf("第二只生成: %v", err)
	}
	f.s.presenceRange(second)
	presenceMu.Lock()
	defer presenceMu.Unlock()
	if f.bot.presence.peers[presenceKey(second)] != nil || second.presence.peers[presenceKey(f.bot)] != nil {
		t.Fatal("机器人之间不该互见")
	}
	if f.pl.presence.peers[presenceKey(second)] != second || second.presence.peers[presenceKey(f.pl)] != f.pl {
		t.Fatal("机器人与真人应照常互见")
	}
}

func TestGmRobotCommand(t *testing.T) {
	s := newNpcTestServer(t)
	farmScenes(t, s,
		scenedata.Scene{Resource: "city01", Config: `ini\scene\city01_X`, Category: scenedata.CategoryCity, Name: "燕京"},
		scenedata.Scene{Resource: "school01", Config: `ini\scene\school01_X`, Category: scenedata.CategorySchool, Name: "锦衣卫"},
		scenedata.Scene{Resource: "nowhere", Config: `ini\scene\nowhere_X`, Category: scenedata.CategorySchool, Name: "无业之地"}) // 离线目录里没有的图：打工数 0
	farmPickStill(t)
	gm := func(fields ...string) []string {
		t.Helper()
		return botLines(gmTaskReply(t, func(nc net.Conn) { s.gmRobotCommand(nc, fields) }))
	}
	scenes := []struct{ res, name, cat string }{{"city01", "燕京", "主城"}, {"school01", "锦衣卫", "门派"}, {"nowhere", "无业之地", "门派"}}
	// dump 一份期望读数：h＝计数头的六个数（在线 目标 / 封顶 / 在场、离线 目标 / 封顶 / 在场），
	// rows＝三张图各自的六个数（在线 目标 / 生效 / 在场、离线 目标 / 生效 / 在场）。人物数据
	// 测试里没有文件＝0。
	dump := func(on string, h [6]int, rows [3][6]int) []string {
		out := []string{fmt.Sprintf("robot: 在线 目标 %d（封顶 %d）在场 %d；离线 目标 %d（封顶 %d）在场 %d；开关 %s；人物 0", h[0], h[1], h[2], h[3], h[4], h[5], on)}
		for i, sc := range scenes {
			r := rows[i]
			out = append(out, fmt.Sprintf("scene|%s|%s|%s|%d|%d|%d|%d|%d|%d|%d", sc.res, sc.name, sc.cat, s.botFarmJobs(sc.res), r[0], r[1], r[2], r[3], r[4], r[5]))
		}
		return append(out, "end")
	}
	expect := func(want []string) {
		t.Helper()
		if got := gm("robot"); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("读数：\ngot  %v\nwant %v", got, want)
		}
	}
	s.farm.cfg.Enabled = true
	zero := [3][6]int{}
	expect(dump("开", [6]int{}, zero))

	// 设总数＝按总数随机分摊：5 只按 1:1:1 分到三张图（权重不摇），余数给 keys 序在前的。
	gm("robot", "online", "total", "5")
	expect(dump("开", [6]int{5, 5, 0, 0, 0, 0}, [3][6]int{{2, 2, 0}, {2, 2, 0}, {1, 1, 0}}))
	// random：同总数重排（权重不摇 → 同一份）。
	gm("robot", "online", "random")
	expect(dump("开", [6]int{5, 5, 0, 0, 0, 0}, [3][6]int{{2, 2, 0}, {2, 2, 0}, {1, 1, 0}}))
	// 手工改一张图：总数不动，其余按原值比例让出（剩下的 1 按 2:1 → school01）。
	gm("robot", "online", "set", "city01", "4")
	expect(dump("开", [6]int{5, 5, 0, 0, 0, 0}, [3][6]int{{4, 4, 0}, {1, 1, 0}, {}}))
	// 0＝撤出计划，其余补上它的份额。
	gm("robot", "online", "set", "city01", "0")
	expect(dump("开", [6]int{5, 5, 0, 0, 0, 0}, [3][6]int{{}, {5, 5, 0}, {}}))
	// 设的不小于总数：全给这一张图。
	gm("robot", "online", "set", "city01", "9")
	expect(dump("开", [6]int{5, 5, 0, 0, 0, 0}, [3][6]int{{5, 5, 0}, {}, {}}))
	// 总数 0：计划清空。
	gm("robot", "online", "total", "0")
	expect(dump("开", [6]int{}, zero))
	// 总数是 0 时设某图 N：总数定成 N。
	gm("robot", "online", "set", "school01", "3")
	expect(dump("开", [6]int{3, 3, 0, 0, 0, 0}, [3][6]int{{}, {3, 3, 0}, {}}))
	// 计划里只有这一张图、撤了它：计划空了（总数留着）。
	gm("robot", "online", "set", "school01", "0")
	expect(dump("开", [6]int{0, 3, 0, 0, 0, 0}, zero))
	// 按配置上线：缺计划的那类按总数补回。
	gm("robot", "start")
	expect(dump("开", [6]int{3, 3, 0, 0, 0, 0}, [3][6]int{{1, 1, 0}, {1, 1, 0}, {1, 1, 0}}))

	// 离线：只分给有打工站位的图（底权重＝打工数）；总数 2。
	gm("robot", "offline", "total", "2")
	fe := botFarmApportion(s.botFarmPlanBase(true), 2, botFarmKeys)
	expect(dump("开", [6]int{3, 3, 0, farmPlanSum(fe, botFarmKeys), 2, 0},
		[3][6]int{{1, 1, 0, fe["city01"], fe["city01"], 0}, {1, 1, 0, fe["school01"], fe["school01"], 0}, {1, 1, 0}}))
	for res, n := range s.farm.cfg.Offline.Maps {
		if s.botFarmJobs(res) == 0 && n != 0 {
			t.Fatalf("没有打工站位的图不该分到离线机器人：%s=%d（%v）", res, n, s.farm.cfg.Offline.Maps)
		}
	}
	if j1, j2 := s.botFarmJobs("city01"), s.botFarmJobs("school01"); j1 == 0 && j2 > 0 && s.farm.cfg.Offline.Maps["school01"] != 2 {
		t.Fatalf("只有 school01 有打工时应全落它：got %v", s.farm.cfg.Offline.Maps)
	}
	// 没有打工站位的图手工设离线目标：拒。
	if lines := gm("robot", "offline", "set", "nowhere", "3"); !strings.HasPrefix(lines[0], "gm robot: offline set nowhere 3") || !strings.Contains(lines[0], "没有打工站位") {
		t.Fatalf("没有打工站位的图应拒：got %v", lines)
	}
	expect(dump("开", [6]int{3, 3, 0, farmPlanSum(fe, botFarmKeys), 2, 0},
		[3][6]int{{1, 1, 0, fe["city01"], fe["city01"], 0}, {1, 1, 0, fe["school01"], fe["school01"], 0}, {1, 1, 0}}))

	// 不认的图 / 不是数 / 超上限都拒，配置不动。
	if lines := gm("robot", "online", "set", "born01", "3"); !strings.HasPrefix(lines[0], "gm robot: set born01 3") {
		t.Fatalf("不认的图应拒：got %v", lines)
	}
	if lines := gm("robot", "online", "total", "x"); !strings.Contains(lines[0], "不在 0..") {
		t.Fatalf("不是数应拒：got %v", lines)
	}
	if lines := gm("robot", "online", "total", itoa(botFarmCapMax+1)); !strings.Contains(lines[0], "不在 0..") {
		t.Fatalf("超上限应拒：got %v", lines)
	}
	if botFarmCapMax != 10000 {
		t.Fatalf("上限应是 10000，got %d", botFarmCapMax)
	}
	if lines := gm("robot", "what"); !strings.HasPrefix(lines[0], "usage: gm robot") {
		t.Fatalf("用法：got %v", lines)
	}
	// stop：开关关、读数照出（计划保留）；start 开回去；clear 配置清零。
	if lines := gm("robot", "stop"); !strings.Contains(lines[0], "开关 停；人物 0") {
		t.Fatalf("stop：got %v", lines)
	}
	gm("robot", "start")
	if lines := gm("robot", "clear"); lines[0] != dump("开", [6]int{}, zero)[0] {
		t.Fatalf("clear：got %v", lines)
	}
	expect(dump("开", [6]int{}, zero))
}

// TestBotFarmLoad 装载口径：没有文件＝缺省（开关开、在线 500 / 离线 1000，计划按总数分摊、
// 落盘）；旧版文件（没有 version）保留开关与总数、每图计划按总数重分；本版文件照用不动、
// 缺计划的补；坏文件回缺省。
func TestBotFarmLoad(t *testing.T) {
	s := newNpcTestServer(t)
	farmScenes(t, s,
		scenedata.Scene{Resource: "city01", Config: `ini\scene\city01_X`, Category: scenedata.CategoryCity, Name: "燕京"},
		scenedata.Scene{Resource: "school01", Config: `ini\scene\school01_X`, Category: scenedata.CategorySchool, Name: "锦衣卫"})
	farmPickStill(t)
	plan := func(g botFarmGroup) int { return farmPlanSum(g.Maps, botFarmKeys) }

	if !s.botFarmLoad(nil) {
		t.Fatal("缺省配置应落盘")
	}
	cfg := s.farm.cfg
	if !cfg.Enabled || cfg.Online.Total != botFarmDefaultOnline || cfg.Offline.Total != botFarmDefaultOffline ||
		cfg.Version != botFarmConfigVersion || botFarmDefaultOnline != 500 || botFarmDefaultOffline != 1000 {
		t.Fatalf("缺省：enabled=%v online=%d offline=%d version=%d", cfg.Enabled, cfg.Online.Total, cfg.Offline.Total, cfg.Version)
	}
	// 在线：两图均摊（权重不摇）。
	if !farmMapsEq(cfg.Online.Maps, map[string]int{"city01": 250, "school01": 250}) {
		t.Fatalf("在线计划：got %v", cfg.Online.Maps)
	}
	// 离线：只分给有打工站位的图（底权重＝打工数）；一张都没有计划就空着、总数留着。
	if want := botFarmApportion(s.botFarmPlanBase(true), botFarmDefaultOffline, botFarmKeys); !farmMapsEq(cfg.Offline.Maps, want) {
		t.Fatalf("离线计划：got %v，want %v", cfg.Offline.Maps, want)
	}
	if n := plan(cfg.Offline); n != 0 && n != botFarmDefaultOffline {
		t.Fatalf("离线计划之和：got %d", n)
	}

	// 旧版文件：开关与总数照文件，每图计划按总数重分（旧口径留着的 city01=3 不认）。
	if !s.botFarmLoad([]byte(`{"enabled":false,"online":{"total":12,"maps":{"city01":3}},"offline":{"total":0,"maps":null}}`)) {
		t.Fatal("旧版文件应重分并落盘")
	}
	cfg = s.farm.cfg
	if cfg.Enabled || cfg.Online.Total != 12 || !farmMapsEq(cfg.Online.Maps, map[string]int{"city01": 6, "school01": 6}) ||
		len(cfg.Offline.Maps) != 0 || cfg.Offline.Total != 0 || cfg.Version != botFarmConfigVersion {
		t.Fatalf("旧版迁移：enabled=%v online=%+v offline=%+v version=%d", cfg.Enabled, cfg.Online, cfg.Offline, cfg.Version)
	}

	// 本版文件：照用，不落盘。
	v2 := `{"enabled":true,"online":{"total":8,"maps":{"city01":8}},"offline":{"total":0,"maps":null},"version":2}`
	if s.botFarmLoad([]byte(v2)) {
		t.Fatal("本版文件不该改")
	}
	if cfg = s.farm.cfg; !cfg.Enabled || !farmMapsEq(cfg.Online.Maps, map[string]int{"city01": 8}) {
		t.Fatalf("本版文件：got %+v", cfg)
	}
	// 本版文件缺计划（手工撤空过的）：补上、落盘。
	if !s.botFarmLoad([]byte(`{"enabled":true,"online":{"total":8,"maps":{}},"offline":{"total":0,"maps":null},"version":2}`)) {
		t.Fatal("本版文件缺计划应补上并落盘")
	}
	if cfg = s.farm.cfg; plan(cfg.Online) != 8 {
		t.Fatalf("补计划：got %v", cfg.Online.Maps)
	}
	// 坏文件：回缺省。
	if !s.botFarmLoad([]byte("{oops")) {
		t.Fatal("坏文件应回缺省并落盘")
	}
	if cfg = s.farm.cfg; !cfg.Enabled || cfg.Online.Total != botFarmDefaultOnline || plan(cfg.Online) != botFarmDefaultOnline {
		t.Fatalf("坏文件：got enabled=%v online=%+v", cfg.Enabled, cfg.Online)
	}
}

func TestBotShadowFarm(t *testing.T) {
	s := newNpcTestServer(t)
	if s.offlineCatalogOf() == nil {
		t.Skip("离线目录缺席")
	}
	farmScenes(t, s, scenedata.Scene{Resource: "born04", Config: `ini\scene\scene_born04`, Category: scenedata.CategoryBorn})
	s.farm.cfg = botFarmConfig{Enabled: true, Offline: botFarmGroup{Total: 2, Maps: map[string]int{"born04": 2}}}
	var saves atomic.Int32
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { saves.Add(1) }
	t.Cleanup(func() { roleSaveObserver = prev })

	s.botFarmTick(time.Now())
	if live := s.botShadowLive(); live["born04"] != 2 {
		t.Fatalf("一拍应上 2 个离线机器人，got %v", live)
	}
	// 站位散布：两只不在同一站；都是合成化身。
	stations := map[int]int{}
	for _, shadow := range s.shadowSnapshot() {
		sh := shadow.offlineSh
		if sh == nil || !sh.synthetic || sh.home != "born04" || shadow.State != PlShadow {
			t.Fatalf("合成化身形态不对：%+v", sh)
		}
		stations[sh.idx]++
	}
	if len(stations) != 2 {
		t.Fatalf("两只应散在不同站位，got %v", stations)
	}
	// 永不存档：直接存 / 关服 flush 都不出 0x04。
	for _, shadow := range s.shadowSnapshot() {
		if s.offlineSaveShadow(shadow) {
			t.Fatal("合成化身不得存档")
		}
	}
	s.offlineFlushAll()
	if n := saves.Load(); n != 0 {
		t.Fatalf("合成化身 flush 不得落库，got %d 次 0x04", n)
	}
	s.botFarmTick(time.Now()) // flush 让化身都下了场：投放器按配置补回来
	if s.botShadowCount() != 2 {
		t.Fatalf("flush 后应补回 2 个，got %d", s.botShadowCount())
	}
	// 换活（一个班次 NeedTime 到点走 shadowReArm → shadowArmJob 重建 offlineSh）：标记得跟着
	// 走，不然存档闸 / 投放器计数 / 绑票日限全认不出它——投放器再补一只，世界里越积越多。
	for _, shadow := range s.shadowSnapshot() {
		if sh := shadow.offlineSh; sh != nil && sh.synthetic {
			s.shadowReArm(shadow)
		}
	}
	s.botFarmTick(time.Now())
	if n, total := s.botShadowCount(), len(s.offline.shadows); n != 2 || total != 2 {
		t.Fatalf("换活后应还是 2 个离线机器人、不多补，got count=%d len(shadows)=%d", n, total)
	}
	for _, shadow := range s.shadowSnapshot() {
		if sh := shadow.offlineSh; sh == nil || !sh.synthetic || sh.home != "born04" || s.offlineSaveShadow(shadow) {
			t.Fatalf("换活后合成化身的标记应保留、仍不得存档：%+v", sh)
		}
	}
	if n := saves.Load(); n != 0 {
		t.Fatalf("换活后不得落库，got %d 次 0x04", n)
	}
	// 上限淘汰只数真人化身：放一个真人化身进去，淘汰的是它。
	real := newShadow(t, s, "真人化身")
	if !s.shadowArmJob(real) {
		t.Fatal("born04 应可选活")
	}
	s.offline.shadows[real.Name] = real
	s.offlineEvict()
	if s.offline.shadows[real.Name] != nil || s.botShadowCount() != 2 {
		t.Fatalf("淘汰应只摘真人化身：real=%v synthetic=%d", s.offline.shadows[real.Name], s.botShadowCount())
	}
	// 缩到 1 个。
	s.farm.cfg.Offline.Maps["born04"] = 1
	s.botFarmTick(time.Now())
	if live := s.botShadowLive(); live["born04"] != 1 {
		t.Fatalf("缩员后应剩 1 个，got %v", live)
	}
	// 关开关：清场。
	s.farm.cfg.Enabled = false
	s.botFarmTick(time.Now())
	if n := s.botShadowCount(); n != 0 {
		t.Fatalf("关开关应清场，剩 %d", n)
	}
}

func TestBotAbductDailyCap(t *testing.T) {
	s := newNpcTestServer(t)
	pl := &Player{Account: "acc", Name: "绑匪"}
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.Local)
	for i := 1; i <= botAbductDailyMax; i++ {
		if s.botAbductCapped(pl, now) {
			t.Fatalf("第 %d 次成交不该拦", i)
		}
	}
	if !s.botAbductCapped(pl, now) {
		t.Fatal("超过每日上限应拦")
	}
	if s.botAbductCapped(pl, now.Add(24*time.Hour)) {
		t.Fatal("隔日应重新计")
	}
	if s.botAbductCapped(&Player{Account: "acc2"}, now) {
		t.Fatal("别的绑票人不受影响")
	}
}

// 日限拦在成交处（offlineabduct.go）：绑票人今天的额度用完，卖离线机器人不成交——钱不动、
// 携带不清、没有成交记录；额度没满照常成交。
func TestBotAbductCapBlocksSale(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 272, "born04")
	shadow := armFeeShadow(t, s, "猎物戊")
	shadow.offlineSh.synthetic, shadow.offlineSh.home = true, "born04"
	pl.offlineCarry = shadow.Name
	pl.roleState.Position = [4]float64{431.5, 157.0, 26.0, 0} // 夹具买家 AbductNpc01 近旁
	money, logs := pl.roleState.Money, len(shadow.roleState.Offline.InteractLog)
	for i := 0; i < botAbductDailyMax; i++ {
		s.botAbductCapped(pl, time.Now()) // 今天的额度用完
	}
	s.offlineAbductSaleCheck(pl)
	if pl.roleState.Money != money || pl.offlineCarry != shadow.Name || len(shadow.roleState.Offline.InteractLog) != logs {
		t.Fatalf("到了日限不该成交：money+%d carry=%q interact=%+v", pl.roleState.Money-money, pl.offlineCarry,
			shadow.roleState.Offline.InteractLog)
	}
	s.farm.abduct = nil // 额度没满：照常成交
	s.offlineAbductSaleCheck(pl)
	if pl.roleState.Money != money+10000 || pl.offlineCarry != "" { // PL=0 档 AbductSale=10000
		t.Fatalf("额度没满应成交：money+%d carry=%q", pl.roleState.Money-money, pl.offlineCarry)
	}
}

// 时间预算：一拍花超了就不生成（登录链在事件循环上，一拍不能全花在它上头），预算放宽后
// 下一拍照常补。
func TestBotFarmSpawnBudget(t *testing.T) {
	f := botOwnerPrep(t, newCombatFixture(t, 8, nil))
	s := f.s
	farmScenes(t, s, farmScene(f))
	s.farm.cfg = botFarmConfig{Enabled: true, Online: botFarmGroup{Total: 3, Maps: map[string]int{f.scene: 3}}}
	prev := botFarmSpawnBudget
	botFarmSpawnBudget = -time.Second
	t.Cleanup(func() { botFarmSpawnBudget = prev })
	s.botFarmTick(time.Now())
	if n := len(farmBots(s)); n != 0 {
		t.Fatalf("预算用尽的一拍不该生成，got %d", n)
	}
	botFarmSpawnBudget = prev
	s.botFarmTick(time.Now())
	if n := len(farmBots(s)); n != min(3, botFarmSpawnMax) {
		t.Fatalf("预算恢复后一拍应上 %d 只，got %d", min(3, botFarmSpawnMax), n)
	}
}
