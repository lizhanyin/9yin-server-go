// botfarm_test.go 常驻机器人投放器（botfarm.go / botshadow.go）与机器人互不相见：
// 数量口径、对账增减、观众 LOD、gm robot 行协议、合成离线化身的不落盘 / 不计上限 /
// 站位散布、绑票每日上限（docs/combat/在线机器人与离线机器人设计书.md §十二）。
package fssoloworld

import (
	"math"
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
		scenedata.Scene{Resource: "school01", Config: `ini\scene\school01_X`, Category: scenedata.CategorySchool, Name: "锦衣卫"})
	gm := func(fields ...string) []string {
		t.Helper()
		return botLines(gmTaskReply(t, func(nc net.Conn) { s.gmRobotCommand(nc, fields) }))
	}
	sceneLine := func(resource string) string {
		for _, line := range gm("robot") {
			if strings.HasPrefix(line, "scene|"+resource+"|") {
				return line
			}
		}
		t.Fatalf("读数里没有 %s", resource)
		return ""
	}
	s.farm.cfg.Enabled = true
	want := []string{
		"robot: 在线 目标 0（封顶 0）在场 0；离线 目标 0（封顶 0）在场 0；开关 开",
		"scene|city01|燕京|主城|" + itoa(s.botFarmJobs("city01")) + "|0|0|0|0|0|0",
		"scene|school01|锦衣卫|门派|" + itoa(s.botFarmJobs("school01")) + "|0|0|0|0|0|0",
		"end",
	}
	if got := gm("robot"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("裸命令读数：\ngot  %v\nwant %v", got, want)
	}
	if lines := gm("robot", "online", "total", "5"); lines[0] != "robot: 在线 目标 0（封顶 5）在场 0；离线 目标 0（封顶 0）在场 0；开关 开" {
		t.Fatalf("设总数：got %v", lines)
	}
	// 每图目标 8 被总数 5 封顶：生效 5。
	gm("robot", "online", "set", "city01", "8")
	if got := sceneLine("city01"); got != "scene|city01|燕京|主城|"+itoa(s.botFarmJobs("city01"))+"|8|5|0|0|0|0" {
		t.Fatalf("设每图目标（封顶）：got %q", got)
	}
	gm("robot", "offline", "set", "school01", "3")
	// 离线总数还是 0：不投。
	if got := sceneLine("school01"); got != "scene|school01|锦衣卫|门派|"+itoa(s.botFarmJobs("school01"))+"|0|0|0|3|0|0" {
		t.Fatalf("离线总数 0：got %q", got)
	}
	gm("robot", "offline", "total", "2")
	if got := sceneLine("school01"); got != "scene|school01|锦衣卫|门派|"+itoa(s.botFarmJobs("school01"))+"|0|0|0|3|2|0" {
		t.Fatalf("离线按总数封顶：got %q", got)
	}
	// 0＝撤；不认的图 / 不是数都拒。
	gm("robot", "offline", "set", "school01", "0")
	if got := sceneLine("school01"); got != "scene|school01|锦衣卫|门派|"+itoa(s.botFarmJobs("school01"))+"|0|0|0|0|0|0" {
		t.Fatalf("撤目标：got %q", got)
	}
	if lines := gm("robot", "online", "set", "born01", "3"); !strings.HasPrefix(lines[0], "gm robot: set born01 3") {
		t.Fatalf("不认的图应拒：got %v", lines)
	}
	if lines := gm("robot", "online", "total", "x"); !strings.Contains(lines[0], "不在 0..") {
		t.Fatalf("不是数应拒：got %v", lines)
	}
	if lines := gm("robot", "what"); !strings.HasPrefix(lines[0], "usage: gm robot") {
		t.Fatalf("用法：got %v", lines)
	}
	// stop：开关关、读数照出；start 开回去；clear 配置清零。
	if lines := gm("robot", "stop"); !strings.HasSuffix(lines[0], "开关 停") {
		t.Fatalf("stop：got %v", lines)
	}
	gm("robot", "start")
	if lines := gm("robot", "clear"); lines[0] != want[0] {
		t.Fatalf("clear：got %v", lines)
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
