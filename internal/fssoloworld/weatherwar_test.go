package fssoloworld

// weatherwar_test.go 大雾翻牌（weatherwar.go；官服 新号记录6 §三）：只在丐帮、只开一场 → 隐卫倒了开窗 →
// 翻别的牌 / 次数用完 / 没翻中领取 → 翻中领取与附属奖 → 关窗收场 → 换场景收掉。

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// withWeatherWar 丐帮（场景号 6）里的一个在线玩家，大雾时段恒开；隐卫的模板换成数据根里现成的一只怪。
func withWeatherWar(t *testing.T) *companionFixture {
	t.Helper()
	f := withCompanion(t)
	f.pl.sceneID = weatherWarSceneID
	f.pl.npcVisible = map[uint32]bool{} // 已进场（spawnSceneObject 的闸）
	for _, id := range []string{weatherWarBox, weatherWarExtra} {
		if _, ok := f.s.itemCatalogOf().Lookup(id); !ok {
			t.Skipf("数据根的物品目录里没有 %s", id)
		}
	}
	templates, combat, err := npcfeed.LoadStore(npcfeed.ResolveRoot())
	if err != nil {
		t.Fatalf("装载 NPC 模板: %v", err)
	}
	prevSpawn, prevOpen := escortSpawnFromTemplate, weatherWarOpen
	escortSpawnFromTemplate = func(configID string, overrides map[string]string, maxHP int32, x, y, z float64) (npcfeed.Spawn, error) {
		return npcfeed.SpawnFromTemplate(templates, combat, taskSpawnThugID, overrides, nil, maxHP, float32(x), float32(y), float32(z), 0)
	}
	weatherWarOpen = func(time.Time) bool { return true }
	clear(weatherWarRound) // 「这一轮谁开过场」记在服务器级：每个用例都叫同一个名字，从头数
	t.Cleanup(func() { escortSpawnFromTemplate, weatherWarOpen = prevSpawn, prevOpen; clear(weatherWarRound) })
	return f
}

// weatherWarKilled 开场并打死那一只隐卫，返回开着的翻牌窗。
func weatherWarKilled(t *testing.T, f *companionFixture) *plateAward {
	t.Helper()
	f.s.weatherWarTick(time.Now())
	f.take()
	run := f.pl.weatherWar
	if run == nil || len(run.bosses) != 1 {
		t.Fatalf("该开一场并刷一只隐卫：%+v", run)
	}
	boss := f.s.existingFighter(playerScene(f.pl), run.bosses[0])
	if boss == nil {
		t.Fatal("隐卫该有战斗体")
	}
	f.s.weatherWarOnNpcDeath(boss, f.pl)
	actOrder(t, f.take(), "m486(1,WeatherWar_1,60,0,1,8)")
	return run.plate
}

func plateSend(t *testing.T, f *companionFixture, sub, card int32) {
	t.Helper()
	teamSend(t, f.s, f.pl, clientCustomPlateAward, entergen.CustomInt(sub), entergen.CustomInt(card))
}

func TestWeatherWarStartsOnlyInGaibang(t *testing.T) {
	f := withWeatherWar(t)
	weatherWarOpen = func(time.Time) bool { return false }
	f.s.weatherWarTick(time.Now())
	weatherWarOpen = func(time.Time) bool { return true }
	f.pl.sceneID = 14
	f.s.weatherWarTick(time.Now())
	if got := f.take(); f.pl.weatherWar != nil || len(got) != 0 {
		t.Fatalf("不在时段、不在丐帮都不该开：%s", strings.Join(sigsOf(got), " | "))
	}
	f.pl.sceneID = weatherWarSceneID
	f.s.weatherWarTick(time.Now())
	run := f.pl.weatherWar
	if run == nil || len(run.bosses) != 1 {
		t.Fatalf("该开一场并刷一只隐卫：%+v", run)
	}
	actOrder(t, f.take(), "m1(3,30391)", propSig("InteractStatus", 45), "m368(5,45,1)")
	f.s.weatherWarTick(time.Now())
	if got := f.take(); f.pl.weatherWar != run || actCount(got, "m1(3,30391)") != 0 {
		t.Fatalf("在跑时不该重开：%s", strings.Join(sigsOf(got), " | "))
	}
}

func TestWeatherWarPlateMiss(t *testing.T) {
	f := withWeatherWar(t)
	p := weatherWarKilled(t, f)
	other := int32(1)
	if other == p.prize {
		other = 2
	}
	plateSend(t, f, 6, other)
	actOrder(t, f.take(), fmt.Sprintf("m486(3,WeatherWar_1,%d,0,0)", other))
	plateSend(t, f, 6, p.prize) // 次数用完
	actOrder(t, f.take(), "m1(2,300141)")
	plateSend(t, f, 1, 0) // 没翻中：领取没有东西
	if got := f.take(); actCount(got, "m1(2,8910,@)") != 0 || bagCount(&f.pl.roleState, weatherWarBox) != 0 {
		t.Fatalf("没翻中不该给奖：%s", strings.Join(sigsOf(got), " | "))
	}
	plateSend(t, f, 5, 0) // 关窗：翻开其余、指奖品牌、关、收场
	sent := f.take()
	actOrder(t, sent, fmt.Sprintf("m486(3,WeatherWar_1,%d,0,0)", p.prize), fmt.Sprintf("m486(4,WeatherWar_1,%d)", p.prize),
		"m486(2,WeatherWar_1)", "m1(3,30406)", propSig("InteractStatus", -1), "m368(5,45,0)")
	if f.pl.weatherWar != nil {
		t.Fatal("隐卫全灭、窗关了，这一场该收")
	}
	// 同一轮大雾里收了场不再开（否则下一拍就重开、无限刷隐卫）。
	f.s.weatherWarTick(time.Now())
	if got := f.take(); f.pl.weatherWar != nil || len(got) != 0 {
		t.Fatalf("同一轮大雾不该重开：%s", strings.Join(sigsOf(got), " | "))
	}
}

func TestWeatherWarPlateWin(t *testing.T) {
	f := withWeatherWar(t)
	p := weatherWarKilled(t, f)
	plateSend(t, f, 6, p.prize)
	actOrder(t, f.take(), fmt.Sprintf("m486(3,WeatherWar_1,%d,1,0)", p.prize))
	plateSend(t, f, 1, 0)
	if bagCount(&f.pl.roleState, weatherWarBox) != 1 {
		t.Fatal("翻中的该领到宝匣")
	}
	actOrder(t, f.take(), "m1(2,8910,box_lzy_tqwf_mpcs002,1)")
	plateSend(t, f, 7, p.prize)
	plateSend(t, f, 7, p.prize) // 附属奖每张牌一次
	if bagCount(&f.pl.roleState, weatherWarExtra) != weatherWarExtraCount {
		t.Fatalf("咒石该给 %d 个", weatherWarExtraCount)
	}
	if got := f.take(); actCount(got, "m1(2,8910,ronghe_50004,2)") != 1 {
		t.Fatalf("附属奖只该发一次：%s", strings.Join(sigsOf(got), " | "))
	}
	plateSend(t, f, 5, 0)
	actOrder(t, f.take(), "m486(2,WeatherWar_1)", "m1(3,30406)")
}

func TestWeatherWarLeave(t *testing.T) {
	f := withWeatherWar(t)
	p := weatherWarKilled(t, f)
	f.s.weatherWarLeave(f.pl)
	if f.pl.weatherWar != nil || p == nil {
		t.Fatal("换场景这一场该收")
	}
	actOrder(t, f.take(), "m486(2,WeatherWar_1)", propSig("InteractStatus", -1), "m368(5,45,0)")
}

// TestWeatherWarExtraOnlyForFlipped 附属奖只给翻开过的牌、每张一次：没翻开的牌位、表外的牌位（0 / 99 /
// 负数）都不发——否则改过的客户端换个牌位就能一直领。
func TestWeatherWarExtraOnlyForFlipped(t *testing.T) {
	f := withWeatherWar(t)
	p := weatherWarKilled(t, f)
	for _, card := range []int32{0, 2, 99, -5, int32(weatherWarPlateCards) + 1} {
		plateSend(t, f, 7, int32(card))
	}
	plateSend(t, f, 6, 2)
	plateSend(t, f, 7, 2)
	plateSend(t, f, 7, 2)
	if got := bagCount(&f.pl.roleState, weatherWarExtra); got != weatherWarExtraCount {
		t.Fatalf("附属奖该只给翻开的那张一次（%d 个），得 %d", weatherWarExtraCount, got)
	}
	if p.extra[0] || p.extra[99] || !p.extra[2] {
		t.Fatalf("附属奖的记录该只有牌 2：%v", p.extra)
	}
}

// TestWeatherWarBagFullKeepsPending 背包满时领不到只回 8909，翻中的那件留着待领；腾出一格再领就到手。
func TestWeatherWarBagFullKeepsPending(t *testing.T) {
	f := withWeatherWar(t)
	p := weatherWarKilled(t, f)
	entry, _ := f.s.itemCatalogOf().Lookup(weatherWarBox)
	fillBagView(&f.pl.roleState, entry.ViewID)
	plateSend(t, f, 6, p.prize)
	plateSend(t, f, 1, 0)
	actOrder(t, f.take(), "m1(2,8909)")
	if p.pending != 1 || bagCount(&f.pl.roleState, weatherWarBox) != 0 {
		t.Fatalf("背包满该留着待领：pending=%d", p.pending)
	}
	for i := len(f.pl.roleState.BagItems) - 1; i >= 0; i-- {
		if strings.HasPrefix(f.pl.roleState.BagItems[i].ConfigID, "filler_") {
			f.pl.roleState.BagItems = append(f.pl.roleState.BagItems[:i], f.pl.roleState.BagItems[i+1:]...)
			break
		}
	}
	plateSend(t, f, 1, 0)
	actOrder(t, f.take(), "18", "m1(2,8910,box_lzy_tqwf_mpcs002,1)")
	if p.pending != 0 || bagCount(&f.pl.roleState, weatherWarBox) != 1 {
		t.Fatalf("腾出格子后该领到：pending=%d", p.pending)
	}
}

// TestWeatherWarOncePerRoundAcrossRelog 一轮大雾只开一场，记在服务器级：收场后重登（新对象、同名）
// 不再开；时段过了记录作废，下一轮照开。
func TestWeatherWarOncePerRoundAcrossRelog(t *testing.T) {
	f := withWeatherWar(t)
	weatherWarKilled(t, f)
	f.s.weatherWarEnd(f.pl)
	f.take()
	relogged := f.s.players.AddPlayer(52, 0, "")
	relogged.State, relogged.haveRoleState, relogged.Name, relogged.sceneID = PlOnline, true, f.pl.Name, weatherWarSceneID
	relogged.roleState, relogged.npcScene, relogged.npcVisible = f.pl.roleState, f.pl.npcScene, map[uint32]bool{} // 已进场，开得了场
	f.s.weatherWarTick(time.Now())
	if relogged.weatherWar != nil || f.pl.weatherWar != nil {
		t.Fatal("同一轮大雾重登后不该再开一场")
	}
	weatherWarOpen = func(time.Time) bool { return false }
	f.s.weatherWarTick(time.Now())
	weatherWarOpen = func(time.Time) bool { return true }
	f.s.weatherWarTick(time.Now())
	if f.pl.weatherWar == nil && relogged.weatherWar == nil { // 同名的两个对象里先轮到的那个开
		t.Fatal("过了时段记录该作废，下一轮要开")
	}
}

// TestWeatherWarOwnerNotKiller 隐卫按主人算：刺探在跑的人不被拉进大雾；被别人（或没人的持续伤害）
// 打死的隐卫，窗照常开给主人、名单里划掉。
func TestWeatherWarOwnerNotKiller(t *testing.T) {
	f := withWeatherWar(t)
	f.pl.spy = &spyRun{}
	f.s.weatherWarTick(time.Now())
	if f.pl.weatherWar != nil {
		t.Fatal("刺探进行中不该开大雾（共用 InteractStatus）")
	}
	f.pl.spy = nil
	f.s.weatherWarTick(time.Now())
	run := f.pl.weatherWar
	if run == nil || len(run.bosses) != 1 {
		t.Fatalf("刺探结束后该照常开：%+v", run)
	}
	f.take()
	boss := f.s.existingFighter(playerScene(f.pl), run.bosses[0])
	f.s.weatherWarOnNpcDeath(boss, nil) // 没有击杀者
	if run.plate == nil || len(run.bosses) != 0 {
		t.Fatalf("窗该开给主人、名单该划掉：plate=%v bosses=%v", run.plate, run.bosses)
	}
}
