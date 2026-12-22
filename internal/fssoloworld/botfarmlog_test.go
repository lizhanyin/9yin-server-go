// botfarmlog_test.go 投放器的机器人不逐只记流水（Player.farmRobot / tracePlayer / sendAbout /
// botFarmLog）：机器人在进场链上、上下场、发给真人观看者的帧都不打，一拍汇总一行；真人、GM
// 手投的 AI 玩家照旧逐条打；帧照发，只是不记。
package fssoloworld

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/scenedata"
)

// farmLogSink 收 world 日志行的夹具：take 取走目前攒下的行。
type farmLogSink struct {
	mu    sync.Mutex
	lines []string
}

func (k *farmLogSink) logf(format string, args ...any) {
	k.mu.Lock()
	k.lines = append(k.lines, fmt.Sprintf(format, args...))
	k.mu.Unlock()
}

func (k *farmLogSink) take() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := k.lines
	k.lines = nil
	return out
}

// has 有没有哪一行含 sub；first 是第一行这样的（报错时点名）。
func (k *farmLogSink) first(lines []string, sub string) string {
	for _, l := range lines {
		if strings.Contains(l, sub) {
			return l
		}
	}
	return ""
}

func (k *farmLogSink) has(lines []string, sub string) bool { return k.first(lines, sub) != "" }

func farmLogJoin(lines []string) string { return "「" + strings.Join(lines, "」「") + "」" }

// PER_ROBOT 逐只的流水：投放器的机器人打了就是刷屏（「bot: 」带前缀匹配——汇总行
// 「robot: 本拍」里也有这四个字符）。
var farmPerRobotLogs = []string{"(world)bot: ", "enter native", "ready native", "presence enter", "presence in view",
	"presence leave", "npc materialize (", "m704", "send to client", "离线机器人登场"}

// TestBotFarmQuietLogs 常驻机器人：经投放器上场 / 缩员 / 清场都只有汇总行；GM 手投的 AI 玩家、
// 真人照旧逐条打；机器人的帧发给真人时帧照发、不记流水。
func TestBotFarmQuietLogs(t *testing.T) {
	sink := &farmLogSink{}
	f := botOwnerPrep(t, newCombatFixture(t, 8, nil))
	s := f.s
	s.opt.Logf = sink.logf
	farmScenes(t, s, farmScene(f))
	s.farm.cfg = botFarmConfig{Enabled: true, Online: botFarmGroup{Total: 2, Maps: map[string]int{f.scene: 2}}}
	sink.take()
	s.botFarmTick(time.Now())
	got := sink.take()
	bots := farmBots(s)
	if len(bots) != 2 {
		t.Fatalf("一拍应上 2 只，got %d", len(bots))
	}
	for _, sub := range farmPerRobotLogs {
		if line := sink.first(got, sub); line != "" {
			t.Fatalf("投放器的机器人上场不该逐只打 %q：%s", sub, line)
		}
	}
	if want := "robot: 本拍 在线 +2 −0、离线 +0 −0；在场 在线 2、离线 0"; !sink.has(got, want) {
		t.Fatalf("上场该有一行汇总（%s）：%s", want, farmLogJoin(got))
	}
	// 真人在场：它自己的进场流水不受影响（夹具里它已经进场，这里直接验 tracePlayer 的口径）。
	s.tracePlayer(f.pl, "probe human client=%d", f.pl.Conn1)
	s.tracePlayer(bots[0], "probe robot")
	s.tracePlayer(nil, "probe nil")
	if got = sink.take(); sink.has(got, "probe robot") || !sink.has(got, "probe human") || !sink.has(got, "probe nil") {
		t.Fatalf("tracePlayer：真人 / nil 照打、投放器的机器人不打：%s", farmLogJoin(got))
	}
	// 没有增减的一拍：什么都不打。
	s.botFarmTick(time.Now())
	if got = sink.take(); len(got) != 0 {
		t.Fatalf("没有增减的一拍不该打行：%s", farmLogJoin(got))
	}
	// 机器人的帧发给真人观看者：帧照发（观察缝收得到）、不记 send to client；主体的判定按
	// farmRobot——真人自己的帧照记。
	var seen [][]byte
	prev := clientSendObserver
	clientSendObserver = func(_ *Player, frame []byte) { seen = append(seen, frame) }
	t.Cleanup(func() { clientSendObserver = prev })
	frame := entergen.SceneRemoveObjectFrame(1, 1)
	s.sendAbout(bots[0], f.pl, frame)
	if got = sink.take(); len(seen) != 1 || sink.has(got, "send to client") {
		t.Fatalf("机器人的帧：帧要发（收到 %d）、不记流水：%s", len(seen), farmLogJoin(got))
	}
	s.sendAbout(f.pl, f.pl, frame)
	if got = sink.take(); len(seen) != 2 || !sink.has(got, "send to client") {
		t.Fatalf("真人为主体的帧照记流水（收到 %d）：%s", len(seen), farmLogJoin(got))
	}
	// 缩到 1 只：撤的那只不打逐只的下场，汇总一行。
	s.farm.cfg.Online.Maps[f.scene] = 1
	s.botFarmTick(time.Now())
	if got = sink.take(); sink.has(got, "(world)bot: ") ||
		!sink.has(got, "robot: 本拍 在线 +0 −1、离线 +0 −0；在场 在线 1、离线 0") {
		t.Fatalf("缩员应只有一行汇总：%s", farmLogJoin(got))
	}
	// 关开关：清场一行，在场数归零。
	s.farm.cfg.Enabled = false
	s.botFarmTick(time.Now())
	if got = sink.take(); sink.has(got, "(world)bot: ") ||
		!sink.has(got, "robot: 清场 在线 +0 −1、离线 +0 −0；在场 在线 0、离线 0") {
		t.Fatalf("清场应只有一行汇总：%s", farmLogJoin(got))
	}

	// GM 手投的 AI 玩家（跟随、非常驻）：登场 / 下场照打，不算投放器的机器人。
	ai, err := s.botSpawn(f.pl, botFollow, "手投甲", botSpawnAhead, 0)
	if err != nil {
		t.Fatalf("手投 AI 玩家: %v", err)
	}
	if got = sink.take(); !sink.has(got, "bot: 手投甲 登场") {
		t.Fatalf("GM 手投的 AI 玩家登场该打：%s", farmLogJoin(got))
	}
	s.botRetire(ai)
	if got = sink.take(); !sink.has(got, "bot: 手投甲 下场") {
		t.Fatalf("GM 手投的 AI 玩家下场该打：%s", farmLogJoin(got))
	}
	// 判定口径：常驻机器人（下过场的也算——标记保留）、0x7D 段的合成化身是；真人、手投的
	// AI 玩家、真人的化身（0x7E 段）、nil 不是。
	shadow := &Player{State: PlShadow, Conn1: botShadowSynthBase + 5}
	if !bots[0].farmRobot() || !shadow.farmRobot() || f.pl.farmRobot() || ai.farmRobot() ||
		(&Player{State: PlShadow, Conn1: 0x7E00_0001}).farmRobot() || (&Player{Conn1: botShadowSynthBase}).farmRobot() ||
		(*Player)(nil).farmRobot() {
		t.Fatalf("farmRobot 判定不对：常驻 %v 合成化身 %v 真人 %v 手投 %v", bots[0].farmRobot(), shadow.farmRobot(), f.pl.farmRobot(), ai.farmRobot())
	}
}

// TestBotShadowQuietLogs 离线机器人：上场 / 清场只有汇总行，逐只的 ident、登场都不打。
func TestBotShadowQuietLogs(t *testing.T) {
	sink := &farmLogSink{}
	s := newNpcTestServerLogf(t, sink.logf)
	if s.offlineCatalogOf() == nil {
		t.Skip("离线目录缺席")
	}
	farmScenes(t, s, scenedata.Scene{Resource: "born04", Config: `ini\scene\scene_born04`, Category: scenedata.CategoryBorn})
	s.farm.cfg = botFarmConfig{Enabled: true, Offline: botFarmGroup{Total: 2, Maps: map[string]int{"born04": 2}}}
	sink.take()
	s.botFarmTick(time.Now())
	got := sink.take()
	if live := s.botShadowLive(); live["born04"] != 2 {
		t.Fatalf("一拍应上 2 个离线机器人，got %v", live)
	}
	for _, sub := range append([]string{"player ident"}, farmPerRobotLogs...) {
		if line := sink.first(got, sub); line != "" {
			t.Fatalf("离线机器人上场不该逐只打 %q：%s", sub, line)
		}
	}
	if want := "robot: 本拍 在线 +0 −0、离线 +2 −0；在场 在线 0、离线 2"; !sink.has(got, want) {
		t.Fatalf("上场该有一行汇总（%s）：%s", want, farmLogJoin(got))
	}
	// 缩到 1 个：撤的那只不打逐只的行，汇总一行；这一拍在场的就数对了。
	s.farm.cfg.Offline.Maps["born04"] = 1
	s.botFarmTick(time.Now())
	if got = sink.take(); s.botShadowCount() != 1 || sink.has(got, "(world)offline: ") ||
		!sink.has(got, "robot: 本拍 在线 +0 −0、离线 +0 −1；在场 在线 0、离线 1") {
		t.Fatalf("缩员应只有一行汇总：%s", farmLogJoin(got))
	}
	s.farm.cfg.Enabled = false
	s.botFarmTick(time.Now())
	if got = sink.take(); s.botShadowCount() != 0 ||
		!sink.has(got, "robot: 清场 在线 +0 −0、离线 +0 −1；在场 在线 0、离线 0") {
		t.Fatalf("清场应只有一行汇总：%s", farmLogJoin(got))
	}
}
