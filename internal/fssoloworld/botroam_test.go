// botroam_test.go 常驻机器人的游荡（botroam.go）：锚点跳行与 Y 插值、还手（关系表选靶 →
// 接近 → 出招）、附近聊天、队长离开后的离队（设计书 §十二）。
package fssoloworld

import (
	"math"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/scenedata"
)

// farmScene 把夹具的合成场景包成一张可投放的图（主城类）。
func farmScene(f *botFixture) scenedata.Scene {
	return scenedata.Scene{Resource: f.scene, Config: f.scene, Category: scenedata.CategoryCity,
		Landing: scenedata.Waypoint{X: 100, Y: 5, Z: 200}}
}

// residentFixture 战斗夹具 + 一只投在夹具合成场景里的常驻机器人。
func residentFixture(t *testing.T, dx float64) *botFixture {
	t.Helper()
	f := botOwnerPrep(t, newCombatFixture(t, dx, nil))
	sc := farmScene(f)
	farmScenes(t, f.s, sc)
	bot, err := f.s.botSpawnResident(sc)
	if err != nil {
		t.Fatalf("常驻机器人生成: %v", err)
	}
	f.bot = bot
	return f
}

func hasOpcode(frames [][]byte, opcode byte) bool {
	for _, frame := range frames {
		if len(frame) > 0 && frame[0] == opcode {
			return true
		}
	}
	return false
}

// 游荡：锚点池＝scenedata 落点 ∪ 不巡逻的摆放（2m 格去重）；下一步只落在距离带内的锚点
// ±1.5m，Y 沿两端插值；到站进停留期。
func TestBotRoamWander(t *testing.T) {
	f := botOwnerPrep(t, newCombatFixture(t, 8, nil))
	s := f.s
	cat := s.sceneNPCCatalog(f.scene)
	cat.combatMu.Lock()
	cat.spawns = append(cat.spawns,
		npcfeed.Spawn{ObjectID: 0x0E000201, OwnerID: 0x1000, X: 130, Y: 9, Z: 200, ConfigID: "npc_a", Script: "Npc", Template: map[string]string{}},
		npcfeed.Spawn{ObjectID: 0x0E000202, OwnerID: 0x1000, X: 131, Y: 9, Z: 201, ConfigID: "npc_b", Script: "Npc", Template: map[string]string{}},
		npcfeed.Spawn{ObjectID: 0x0E000203, OwnerID: 0x1000, X: 150, Y: 3, Z: 200, ConfigID: "npc_c", Script: "Npc", Template: map[string]string{}},
	)
	cat.combatMu.Unlock()
	sc := farmScene(f)
	farmScenes(t, s, sc)
	if anchors := s.botAnchors(f.scene); len(anchors) != 3 {
		t.Fatalf("锚点池应是 3 个（怪 1 ＋ 摆放 2，同格的并掉），got %v", anchors)
	}
	bot, err := s.botSpawnResident(sc)
	if err != nil {
		t.Fatalf("常驻机器人生成: %v", err)
	}
	f.bot = bot
	start := bot.roleState.Position

	f.pumpTs(3 * time.Second) // 首拍 1.2s 后开始走
	nav := bot.bot.nav
	if !nav.hasDest {
		t.Fatalf("3 秒后应在走向下一个锚点：%+v", nav)
	}
	d := dist2D(start[0], start[2], nav.dest[0], nav.dest[1])
	if d < botWanderMin || d > botWanderMax {
		t.Fatalf("目的地离出发点 %.1fm，应在 [%.0f, %.0f]", d, botWanderMin, botWanderMax)
	}
	if nav.y0 != start[1] || nav.y1 == nav.y0 {
		t.Fatalf("应在两个不同高度的锚点之间插值：y0=%v y1=%v", nav.y0, nav.y1)
	}
	dest, y1 := nav.dest, nav.y1
	for i := 0; i < 40 && bot.bot.nav.hasDest; i++ { // 这一程至多 40m：8 秒内到站
		f.pumpTs(200 * time.Millisecond)
	}
	if bot.bot.nav.hasDest {
		t.Fatalf("8 秒内应到站：%+v", bot.bot.nav)
	}
	p := bot.roleState.Position
	if dist2D(p[0], p[2], dest[0], dest[1]) > botArriveDist+1 || math.Abs(p[1]-y1) > 1e-3 {
		t.Fatalf("到站位置 %v（目的地 %v，y1=%v）", p, dest, y1)
	}
	if !brDwellNotDue(&botBrain{s: s, bot: bot, b: bot.bot}) {
		t.Fatal("到站后应在停留期里")
	}
}

// 还手：关系表里有打过的真人 → 选中 → 接近 → 出招（攻击门走正当防卫）；对手关系清掉后
// 不再是被打过。
func TestBotRoamRetaliates(t *testing.T) {
	f := residentFixture(t, 8)
	s := f.s
	bot := f.bot
	bot.roleState.Skills = []rolestate.StarterSkill{{ConfigID: areaSkill, Level: 1}}
	st := &bot.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, bot)
	now := combatNow()
	st.live.relations = append(st.live.relations, fightRelation{target: wireKeyOf(f.pl), at: now})
	st.live.attackBack = append(st.live.attackBack, attackBack{pl: f.pl, at: now})
	st.mu.Unlock()
	brain := &botBrain{s: s, bot: bot, b: bot.bot}
	brain.b.tree.Tick(brain, now)
	if brain.b.target != wireKeyOf(f.pl) {
		t.Fatalf("还手应选中打它的真人：target=%#x want %#x", brain.b.target, wireKeyOf(f.pl))
	}
	f.take()
	obj, own := f.botKey()
	sawCast := false
	for i := 0; i < 60 && !sawCast; i++ { // 12 秒内：接近 → 出招
		f.pumpTs(200 * time.Millisecond)
		sawCast = customWithSubject(t, f.take(), 20, obj, own)
	}
	if !sawCast {
		t.Fatal("还手应出招（真人收到机器人的 m20 出招广播）")
	}
	st.mu.Lock()
	st.live.relations, st.live.attackBack = nil, nil
	st.mu.Unlock()
	brain.b.target = 0
	if brProvoked(brain) {
		t.Fatal("关系行清掉后不该再算被打过")
	}
}

// 聊天：停留期里到点说一句，附近有真人才说（真人收 0x1A 说话帧）。
func TestBotRoamChat(t *testing.T) {
	f := residentFixture(t, 8)
	s := f.s
	brain := &botBrain{s: s, bot: f.bot, b: f.bot.bot}
	brain.b.idleUntil, brain.b.nextChat = combatNow().Add(time.Hour), time.Time{}
	f.pl.roleState.Scene = f.scene // 聊天投递按（场景配置, resource）对场景键：与机器人同一对
	f.take()
	brain.b.tree.Tick(brain, combatNow())
	if !hasOpcode(f.take(), 0x1A) {
		t.Fatal("附近的真人应收到机器人的说话帧")
	}
	// 真人不在本场景：不说。
	f.pl.npcMu.Lock()
	f.pl.npcScene = "别的图"
	f.pl.npcMu.Unlock()
	brain.b.nextChat = time.Time{}
	f.take()
	brain.b.tree.Tick(brain, combatNow())
	if hasOpcode(f.take(), 0x1A) {
		t.Fatal("附近没有真人就不该说")
	}
}

// 入队：受邀入队后队长离开本场景，满 botLeaderGone 自动离队回游荡。
func TestBotRoamLeavesOrphanTeam(t *testing.T) {
	f := residentFixture(t, 8)
	s := f.s
	s.teamAccept(f.pl, f.bot)
	if f.bot.team == nil {
		t.Fatal("前提不成立：机器人应已入队")
	}
	brain := &botBrain{s: s, bot: f.bot, b: f.bot.bot}
	if !brHasLeader(brain) {
		t.Fatal("队长在同场景：树顶应走跟随")
	}
	f.pl.npcMu.Lock()
	f.pl.npcScene = "别的图"
	f.pl.npcMu.Unlock()
	if brTeamOrphan(brain) || f.bot.team == nil {
		t.Fatal("刚离开：只记时刻，不离队")
	}
	f.advance(botLeaderGone)
	if !brTeamOrphan(brain) {
		t.Fatal("满时限应判成孤儿")
	}
	brain.b.tree.Tick(brain, combatNow())
	if f.bot.team != nil || brHasLeader(brain) {
		t.Fatal("应已离队、回游荡")
	}
}
