package fssoloworld

// guideexit_test.go 新手引导办结 → 收尾影像 → 固定发放 → 出图，与通用件（movie
// play / scene goto / player:OnMovieEnd）的单测。官服样本：完整引导-女（出生地
// 成都：830.822 1346 完成簇 → 831.365 m8 → m104 [玩家,472,0] → 893.655 C2S m806
// [472] → 893.703 CantBeAttack=0 / CantMove=0 / m107 → 34096 / 1648 接取簇 →
// RelivePositon → 893.750 0x0C）、跳过引导-男（出生地鸡鸣驿：28111 / 1647）。
//
// 流程在触发器配置里（仓内 testdata/ini/event/trigger_default.xml 的 guide_end /
// guide_end_done）。用例的号是 book2 烟雨庄：回家 22096（生死一线，交互步点
// event_yyzzyb_001）、车夫 1645（初入江湖，交予 Transbron03A），属地复活点
// 3,511.7,…,ui_pos_ReliveCJ100301（首段是场景号）。

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// 触发器配置里的号（testdata/ini/event/trigger_default.xml）。
const (
	guideEndTriggerID     = "guide_end"
	guideEndDoneTriggerID = "guide_end_done"
	guideEndMovieID       = 472
)

// guideWaitLine 等到下行摘要里出现指定行（定时器 / 另起协程发的帧）；超时报当前帧。
func guideWaitLine(t *testing.T, sink *guideSink, line string) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		lines := sink.lines(t)
		if slices.Contains(lines, line) {
			return lines
		}
		if time.Now().After(deadline) {
			t.Fatalf("没等到下行 %q:\n%s", line, strings.Join(lines, "\n"))
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// guideLinesThrough 摘要截到首次出现的 stop 行（含）——它后面是另一段（切图间隙
// 之后的进场簇）。
func guideLinesThrough(lines []string, stop string) []string {
	if i := slices.Index(lines, stop); i >= 0 {
		return lines[:i+1]
	}
	return lines
}

// guideWaitFired 等到触发器记进单发台账——行为链全部跑完才记，即「这个触发器办完了」
// （只等它中途的某一帧，后面的行为与台账可能还没落地）。
func guideWaitFired(t *testing.T, pl *Player, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		pl.taskMu.Lock()
		fired := triggerFiredHas(&pl.roleState, id)
		pl.taskMu.Unlock()
		if fired {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("没等到触发器 %s 记台账", id)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// guideEndSoon 引导办结事件的排程调短（须在 newGuideTestPlayer 之后、链尾交掉之前）。
func guideEndSoon(t *testing.T) {
	t.Helper()
	prev := npcTaskMovieDelay
	npcTaskMovieDelay = 20 * time.Millisecond
	t.Cleanup(func() { npcTaskMovieDelay = prev })
}

// newGuideEndPlayer 初出茅庐线走到链尾的新号：身在新手副本、已定初出茅庐、1346 在
// 进度中（前置按已交记）。之后调 guideFinishTail 交掉链尾。
func newGuideEndPlayer(t *testing.T, conn uint32) (*Server, *Player, *guideSink) {
	t.Helper()
	s, pl, sink := newGuideTestPlayer(t, conn)
	guideSwitchGapSoon(t)
	guideEndSoon(t)
	pl.taskMu.Lock()
	pl.roleState.GameStep, pl.guidePending = guideStepSingle, false
	pl.taskMu.Unlock()
	completePreTasks(s, pl, 1346)
	if !s.acceptNPCTask(pl, 1346, "链式接取") {
		t.Fatal("引导链尾 1346 接取失败")
	}
	s.installTriggers()
	for _, id := range []string{guideEndTriggerID, guideEndDoneTriggerID} {
		if s.triggerByID(id) == nil {
			t.Fatalf("触发器 %s 未登记——trigger_default.xml 是旧版？引导收尾两条要并入资源层", id)
		}
	}
	return s, pl, sink
}

// guideFinishTail 交掉引导链尾 1346（不过提交闸，同 gm task done）。
func guideFinishTail(s *Server, pl *Player) {
	s.npcTaskLocked(pl, func() { s.npcTaskCompleteBody(pl, 1346, npcTaskCompleteTail{}) })
}

// guideEndPlayLine 收尾影像帧的摘要：m104 [玩家, 472, 0]。
var guideEndPlayLine = "m104 " + taskTestPlayer + " 472 0"

// guideEndDoneWant 收尾影像结束那一簇（官服 893.703 → 893.750）：标志复位两帧 +
// m107 → 回家任务接取簇 → 车夫任务接取簇 → 出生地属地复活点 → 0x0C。
func guideEndDoneWant() []string {
	player := taskTestPlayer
	return []string{
		"10 CantBeAttack=0",
		"10 CantMove=0",
		"m107",
		recordRow(0, 22096, 3, 3124, 1, 0, 1, "event_yyzzyb_001", `"DialogID_3124"`, "interactinfo_3124", 0, "22096_3_event_yyzzyb_001"),
		`11 Accepted row=0 id=22096 status=0 track=1 step=0 accept="" submit=""`,
		"13 Accepted row=0 c8=1",
		"m209 9 22096",
		"m24 " + player + ` 40 "task_accept"`,
		`m1 1 "9628" "title_22096"`,
		"m390 5 0", // 我方方言：接取簇尾补 m390 刷追踪栏
		"13 Accepted row=0 c7=0",
		"13 Accepted row=0 c7=1",
		recordRow(1, 1645, 6, 242, 1, 0, 1, "Transbron03A", `""`, "storyinfo_242", 0, "1645_6_Transbron03A"),
		`11 Accepted row=1 id=1645 status=0 track=1 step=0 accept="" submit="Transbron03A"`,
		"13 Accepted row=1 c8=1",
		"m209 9 1645",
		"m24 " + player + ` 40 "task_accept"`,
		`m1 1 "9628" "title_1645"`,
		"m390 5 0",
		"13 Accepted row=1 c7=0",
		"13 Accepted row=1 c7=1",
		`10 RelivePositon="3,511.7,2.4,996.6,1.56,ui_pos_ReliveCJ100301"`,
		"m254", "m251", // 切场景收尾簇：出副本回世界也关计数 / 倒计时两窗（官服新号记录4 §一）
		"0C",
	}
}

// guideLeftWant 出图后（先等切图走到待就绪——传送那一段做完了）的落点：人在出生地、
// 两张任务在进度中、复活点落档。
func guideLeftWant(t *testing.T, s *Server, pl *Player) {
	t.Helper()
	guideWaitSwitch(t, s, pl)
	pl.taskMu.Lock()
	defer pl.taskMu.Unlock()
	st := pl.roleState
	if st.Resource != "born03" || st.Scene != `ini\scene\born03_YanYuZhuang` {
		t.Errorf("出图后应在出生地烟雨庄: %s / %s", st.Scene, st.Resource)
	}
	if st.Position != [4]float64{371.67, 23.57, 1058.48, 2.23} {
		t.Errorf("落点 = %v, want ChushengCJ000002 的出生点", st.Position)
	}
	if !st.GuideFinished {
		t.Error("引导应已办结（GuideFinished 落档）")
	}
	for _, id := range []uint32{22096, 1645} {
		if st.TaskTrackOf(id) == nil {
			t.Errorf("固定发放的任务 %d 不在进度中: accepted=%v", id, st.TaskAccepted)
		}
	}
	if st.TaskTrackOf(1346) != nil {
		t.Errorf("链尾 1346 交掉后不该还在进度中")
	}
	if st.RelivePositon != "3,511.7,2.4,996.6,1.56,ui_pos_ReliveCJ100301" {
		t.Errorf("复活点 = %q", st.RelivePositon)
	}
}

// TestGuideFixedSelectors 固定发放两张的判据（按任务目录认，不写死）：各出生地场景
// → 回家任务 / 车夫任务；两张都是链根；引导链尾只有 1346。
func TestGuideFixedSelectors(t *testing.T) {
	s := newNpcTestServer(t)
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		t.Fatal("任务目录缺席")
	}
	cases := []struct {
		scene                    int
		home, coachman           int
		homeTitle, coachmanTitle string
	}{
		{1, 24105, 1646, "近乡情怯", "初入江湖"},  // 千灯镇
		{3, 22096, 1645, "生死一线", "初入江湖"},  // 烟雨庄
		{4, 28111, 1647, "近乡情怯", "初入江湖"},  // 鸡鸣驿
		{17, 34096, 1648, "近乡情怯", "初入江湖"}, // 成都
	}
	for _, c := range cases {
		got := guideFixedOf(catalog, c.scene)
		if got.home != c.home || got.coachman != c.coachman {
			t.Errorf("场景 %d 的固定发放 = %d/%d, want %d/%d", c.scene, got.home, got.coachman, c.home, c.coachman)
			continue
		}
		home, _ := catalog.TaskByID(got.home)
		coachman, _ := catalog.TaskByID(got.coachman)
		if home.Title != c.homeTitle || coachman.Title != c.coachmanTitle {
			t.Errorf("场景 %d 的任务不对：回家 %q 车夫 %q", c.scene, home.Title, coachman.Title)
		}
		// 回家任务的后继落在该出生地；车夫任务交给该场景的车夫。
		if next, _ := catalog.TaskByID(home.AutoAcceptID); next.SubmitScene != c.scene {
			t.Errorf("回家任务 %d 的后继 %d 交付场景 = %d, want %d", home.ID, next.ID, next.SubmitScene, c.scene)
		}
		if coachman.SubmitScene != c.scene || !strings.HasPrefix(strings.ToLower(coachman.SubmitNpc), "trans") {
			t.Errorf("车夫任务 %d 交付 = %d @%q", coachman.ID, coachman.SubmitScene, coachman.SubmitNpc)
		}
	}
	// 恶人谷只有车夫任务（51015）；洛阳数据里两张都没有；没有这个场景号更没有。
	if got := guideFixedOf(catalog, 2); got.home != 0 || got.coachman != 51015 {
		t.Errorf("场景 2 = %d/%d, want 0/51015", got.home, got.coachman)
	}
	for _, scene := range []int{16, 0, -1} {
		if got := guideFixedOf(catalog, scene); got != (guideFixedTasks{}) {
			t.Errorf("场景 %d 不该有固定发放: %+v", scene, got)
		}
	}
	if got := guideFixedOf(nil, 3); got != (guideFixedTasks{}) {
		t.Errorf("nil 目录应安全: %+v", got)
	}
	// 引导链尾：是别的引导任务的后继、自己没有后继——全目录只有 1346。
	var tails []int
	catalog.EachTask(func(task taskdata.Task) bool {
		if guideChainTail(task) {
			tails = append(tails, task.ID)
		}
		return true
	})
	if len(tails) != 1 || tails[0] != 1346 {
		t.Errorf("引导链尾 = %v, want [1346]", tails)
	}
	if tail, _ := catalog.TaskByID(1346); !tail.IsGuide {
		t.Error("1346 应是引导链任务")
	}
}

// TestGuideEndMovieThenFixedGrantsAndLeave 初出茅庐线走完（官服完整引导-女
// #12537..#12854）：1346 交掉 → 约半秒后收尾影像 m8 → m104 [玩家,472,0] → 影像
// 结束前不出图不发任务 → C2S m806 [472] → CantBeAttack=0 → CantMove=0 → m107 →
// 回家任务 → 车夫任务 → 出生地复活点 → 0x0C 进出生地。
func TestGuideEndMovieThenFixedGrantsAndLeave(t *testing.T) {
	s, pl, sink := newGuideEndPlayer(t, 281)
	guideFinishTail(s, pl)
	sink.reset() // 1346 完成簇是另一段
	lines := guideWaitLine(t, sink, guideEndPlayLine)
	assertLines(t, lines, []string{"m8", guideEndPlayLine}, "收尾影像开始")
	// 帧体与官服 #12560 逐字节一致（玩家身份同为 350000f3/102a）。
	var play []byte
	for _, frame := range sink.framesCopy() {
		if len(frame) > 4 && frame[0] == 0x1E && frame[4] == 104 {
			play = frame
		}
	}
	if want := taskHex(t, "1e0400026800000008f30000352a10000002d80100000200000000"); !bytes.Equal(play, want) {
		t.Fatalf("收尾影像帧与官服不一致:\n got %x\nwant %x", play, want)
	}
	if !s.npcTaskMoviePlaying(pl) || pl.roleState.GuideFinished != true {
		t.Fatalf("收尾影像应在播、引导应已办结: playing=%v finished=%v", s.npcTaskMoviePlaying(pl), pl.roleState.GuideFinished)
	}
	// 影像没放完：人还在副本里，任务没发。
	time.Sleep(60 * time.Millisecond)
	for _, line := range sink.lines(t)[2:] {
		if strings.HasPrefix(line, "0C") || strings.Contains(line, "22096") || strings.Contains(line, "1645") {
			t.Fatalf("收尾影像结束前不该出图 / 发任务: %s", line)
		}
	}
	// C2S m806 [472]（官服 893.655）。
	s.handleMovieMsg(pl, customMsg(806, customInt(guideEndMovieID)), 806)
	guideWaitLine(t, sink, "0C")
	assertLines(t, guideLinesThrough(sink.lines(t), "0C")[2:], guideEndDoneWant(), "收尾影像结束簇")
	guideLeftWant(t, s, pl)

	// 出生地就绪（切图重入）：两张任务随重入簇的任务表整推回来；人在副本外，
	// 就绪收尾不再补发办结事件（零重复）。
	s.clientReady(pl)
	ready := sink.lines(t)
	for _, need := range []string{`11 Accepted row=0 id=22096`, `11 Accepted row=1 id=1645`} {
		if !slices.ContainsFunc(ready, func(line string) bool { return strings.HasPrefix(line, need) }) {
			t.Errorf("出生地重入簇缺 %q", need)
		}
	}
	if n := guideCountCustom(t, sink.framesCopy(), 104, []byte{0xd8, 0x01, 0x00, 0x00}); n != 1 {
		t.Errorf("收尾影像帧数 = %d, want 1（出图后不该再放）", n)
	}
}

// TestGuideEndMovieOffLeavesDirectly 影像关停（NINEYIN_TASK_MOVIE=off）：没有演出
// 可等，办结事件当场接上 OnMovieEnd——固定发放 → 复活点 → 出图照走，零影像帧。
func TestGuideEndMovieOffLeavesDirectly(t *testing.T) {
	t.Setenv("NINEYIN_TASK_MOVIE", "off")
	s, pl, sink := newGuideEndPlayer(t, 282)
	guideFinishTail(s, pl)
	sink.reset()
	guideWaitLine(t, sink, "0C")
	got := guideLinesThrough(sink.lines(t), "0C")
	if n := len(guideEndDoneWant()) - 3; len(got) != n { // 去掉标志复位两帧 + m107
		t.Fatalf("影像关停的出图簇帧数 = %d, want %d:\n%s", len(got), n, strings.Join(got, "\n"))
	}
	assertLines(t, got, guideEndDoneWant()[3:], "影像关停出图簇")
	guideLeftWant(t, s, pl)
}

// TestGuideEndMovieTimeoutLeaves 客户端一直不报 m806：超时兜底收尾，后续照走。
func TestGuideEndMovieTimeoutLeaves(t *testing.T) {
	s, pl, sink := newGuideEndPlayer(t, 283)
	prev := npcTaskMovieTimeout
	npcTaskMovieTimeout = 40 * time.Millisecond
	t.Cleanup(func() { npcTaskMovieTimeout = prev })
	guideFinishTail(s, pl)
	sink.reset()
	guideWaitLine(t, sink, "0C")
	assertLines(t, guideLinesThrough(sink.lines(t), "0C")[2:], guideEndDoneWant(), "收尾影像超时收尾簇")
	guideLeftWant(t, s, pl)
}

// TestGuideEndMovieCutByMovementLeaves 收尾影像期间玩家走动（行走态位移＝已不在
// 剧情副本里）：影像立即收尾，后续照走。
func TestGuideEndMovieCutByMovementLeaves(t *testing.T) {
	s, pl, sink := newGuideEndPlayer(t, 284)
	guideFinishTail(s, pl)
	sink.reset()
	guideWaitLine(t, sink, guideEndPlayLine)
	s.handleMovementUpload(pl, customMsg(15, customInt(1), customInt(7),
		customFloat32(201), customFloat32(5), customFloat32(-100), customFloat32(0), customFloat32(0), customFloat32(0), customFloat32(1.5)))
	guideWaitLine(t, sink, "0C")
	assertLines(t, guideLinesThrough(sink.lines(t), "0C")[2:], guideEndDoneWant(), "位移收尾簇")
	guideLeftWant(t, s, pl)
}

// TestGuideEndWaitsForPlayingMovie 链尾恰好在上一场影像的收尾簇里交掉：办结事件
// 等这场影像收尾再发（movie play 一次只放一场），不会叠播、也不会丢。
func TestGuideEndWaitsForPlayingMovie(t *testing.T) {
	s, pl, sink := newGuideEndPlayer(t, 285)
	s.npcTaskLocked(pl, func() { s.npcTaskStartMovie(pl, movieTask1340()) }) // 473 在播
	guideFinishTail(s, pl)
	sink.reset()
	time.Sleep(100 * time.Millisecond) // 排程到点几次了：473 没收尾，472 不起
	if lines := sink.lines(t); slices.Contains(lines, guideEndPlayLine) {
		t.Fatalf("上一场影像没收尾不该起收尾影像: %v", lines)
	}
	// 473 收尾（它照发自己的 OnMovieEnd{473}，没有触发器接）→ 排程到点 → 472 起。
	s.handleMovieMsg(pl, customMsg(806, customInt(473)), 806)
	guideWaitLine(t, sink, guideEndPlayLine)
	s.handleMovieMsg(pl, customMsg(806, customInt(guideEndMovieID)), 806)
	guideWaitLine(t, sink, "0C")
	assertLines(t, guideLinesThrough(sink.lines(t), "0C"), append([]string{
		"10 CantBeAttack=0", "10 CantMove=0", "m107", "m704", // 473 收尾：标志复位 + m107 + 操作模式引导
		"m8", guideEndPlayLine, // 472 起
	}, guideEndDoneWant()...), "等上一场影像收尾再放 472")
	guideLeftWant(t, s, pl)
}

// TestGuideEndRefiresAfterRelogin 收尾影像没放完就断了线：重登进副本，就绪收尾
// 补发办结事件，收尾链重走（两条触发器都 once=false，行为幂等）。
func TestGuideEndRefiresAfterRelogin(t *testing.T) {
	s, pl, sink := newGuideEndPlayer(t, 286)
	guideFinishTail(s, pl)
	guideWaitLine(t, sink, guideEndPlayLine)
	// 断线重登：影像在途态随会话消失，人还在副本里、档内已办结。
	s.npcTaskLocked(pl, func() { pl.taskMovie = nil })
	sink.reset()
	s.readyTail(pl)
	guideWaitLine(t, sink, guideEndPlayLine)
	s.handleMovieMsg(pl, customMsg(806, customInt(guideEndMovieID)), 806)
	guideWaitLine(t, sink, "0C")
	assertLines(t, guideLinesThrough(sink.lines(t), "0C"), append([]string{
		"m390 5 0",             // 就绪收尾（追踪栏刷新）
		"m8", guideEndPlayLine, // 补发办结事件 → 472 重放
	}, guideEndDoneWant()...), "重登补办")
	guideLeftWant(t, s, pl)

	// 没办结的号（引导做到一半重登）：就绪收尾不发办结事件。
	s2, pl2, sink2 := newGuideTestPlayer(t, 287)
	pl2.taskMu.Lock()
	pl2.roleState.GameStep, pl2.guidePending = guideStepSingle, false
	pl2.taskMu.Unlock()
	sink2.reset()
	s2.readyTail(pl2)
	time.Sleep(80 * time.Millisecond)
	assertLines(t, sink2.lines(t), []string{"m390 5 0"}, "未办结就绪收尾")
}

// TestGuideEndNeedsTriggerConfig guide_end 没登记（配置缺这条）：办结位照记，收尾
// 链一步不走——没有内嵌回落，留痕；人留在副本里，gm guide end / 补上配置后重登
// 是出口。
func TestGuideEndNeedsTriggerConfig(t *testing.T) {
	s, pl, sink := newGuideTestPlayer(t, 298)
	guideEndSoon(t)
	path := filepath.Join(t.TempDir(), "trigger.xml")
	if err := os.WriteFile(path, []byte(`<trigger><trigger id="other" source="player:OnReady">
		<behavior kind="mail" op="send" prop="t" text="b"/></trigger></trigger>`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_TRIGGER", path)
	resetTriggerRules()
	t.Cleanup(resetTriggerRules)
	s.triggerReset()
	pl.taskMu.Lock()
	pl.roleState.GameStep, pl.guidePending = guideStepSingle, false
	pl.taskMu.Unlock()
	completePreTasks(s, pl, 1346)
	if !s.acceptNPCTask(pl, 1346, "链式接取") {
		t.Fatal("引导链尾 1346 接取失败")
	}
	guideFinishTail(s, pl)
	sink.reset()
	time.Sleep(80 * time.Millisecond) // 排程到过点了
	assertLines(t, sink.lines(t), nil, "没有 guide_end 配置")
	if !pl.roleState.GuideFinished || !guideSceneOf(pl) || pl.roleState.TaskTrackOf(22096) != nil {
		t.Fatalf("应只记办结位、不出图不发任务: finished=%v resource=%s accepted=%v",
			pl.roleState.GuideFinished, pl.roleState.Resource, pl.roleState.TaskAccepted)
	}
}

// TestGuideEndGMCommand gm guide end：引导没做完也能办结——当场发办结事件（不等
// 那半秒）；收尾影像卡住时再敲一次把它收掉，后续照走、不重放影像。
func TestGuideEndGMCommand(t *testing.T) {
	s, pl, sink := newGuideTestPlayer(t, 288)
	guideSwitchGapSoon(t)
	guideEndSoon(t)
	if !s.gmGuideEnd(pl) {
		t.Fatal("身在新手副本应受理")
	}
	guideWaitLine(t, sink, guideEndPlayLine)
	// 客户端不报 m806：再敲一次收掉影像 → OnMovieEnd → 固定发放 → 出图。
	sink.reset()
	if !s.gmGuideEnd(pl) {
		t.Fatal("收尾影像卡住时应受理")
	}
	guideWaitLine(t, sink, "0C")
	assertLines(t, guideLinesThrough(sink.lines(t), "0C"), guideEndDoneWant(), "gm guide end 收掉影像")
	guideLeftWant(t, s, pl)
	// 出图之后：人不在新手副本，不受理。
	if s.gmGuideEnd(pl) {
		t.Fatal("出图后不该再受理")
	}
}

// TestTriggerMoviePlayThenTasks 通用件与引导无关：某事件 → movie play → 放完
// player:OnMovieEnd{movie} → 另一条触发器给任务并传送（场景键同 gm scene）。影像
// 号对不上的 OnMovieEnd 不触发。
func TestTriggerMoviePlayThenTasks(t *testing.T) {
	s, pl, sink := newGuideTestPlayer(t, 289)
	guideSwitchGapSoon(t)
	pl.taskMu.Lock()
	pl.roleState.GameStep, pl.guidePending = guideStepSingle, false
	pl.taskMu.Unlock()
	s.triggerRegister(&eventbus.StageTrigger{ID: "cut_play", Source: "player:OnLearnWuXue", Once: false,
		Behaviors: []eventbus.StageBehavior{{Kind: "movie", Op: "play", Text: "999"}}})
	s.triggerRegister(&eventbus.StageTrigger{ID: "cut_done", Source: "player:OnMovieEnd", Once: false,
		Conditions: []eventbus.StageCondition{{Kind: "arg", Prop: "movie", Op: "=", Value: 999}},
		Behaviors: []eventbus.StageBehavior{
			{Kind: "task", Op: "accept", Text: "22096"},
			{Kind: "scene", Op: "goto", Text: "born03"},
		}})
	sink.reset()
	s.firePlayerEvent(pl, eventOnLearnWuXue, eventbus.VarList{"Skill", "xx"})
	assertLines(t, sink.lines(t), []string{"m8", "m104 " + taskTestPlayer + " 999 0"}, "movie play")
	// 别的影像号的结束事件：条件不过。
	s.firePlayerEvent(pl, eventOnMovieEnd, eventbus.VarList{int32(473)})
	if pl.roleState.TaskTrackOf(22096) != nil {
		t.Fatal("影像号对不上不该给任务")
	}
	// 999 放完：给任务 → 传送（传送排在行为链之后）。
	s.handleMovieMsg(pl, customMsg(806, customInt(999)), 806)
	lines := guideLinesThrough(guideWaitLine(t, sink, "0C"), "0C")
	assertLines(t, lines[2:5], []string{"10 CantBeAttack=0", "10 CantMove=0", "m107"}, "影像 999 收尾")
	accept := slices.Index(lines, `m1 1 "9628" "title_22096"`)
	if accept < 5 || lines[len(lines)-1] != "0C" {
		t.Fatalf("应先给任务再传送:\n%s", strings.Join(lines, "\n"))
	}
	guideWaitSwitch(t, s, pl)
	pl.taskMu.Lock()
	defer pl.taskMu.Unlock()
	if !pl.taskAcceptedContains(22096) || pl.roleState.Resource != "born03" {
		t.Fatalf("应给任务并传送: accepted=%v resource=%s", pl.roleState.TaskAccepted, pl.roleState.Resource)
	}
}

// TestTriggerMovieScenePrecheck movie / scene 的预检：影像号不是正整数、目的地不认识
// → 整条不触发；还有影像在播 → movie play 这次不触发（不叠播）；影像关停时
// 不看在播。
func TestTriggerMovieScenePrecheck(t *testing.T) {
	s, pl, _ := newGuideTestPlayer(t, 290)
	play := func(text string) error {
		return s.stageCheckExt(pl, &eventbus.StageBehavior{Kind: "movie", Op: "play", Text: text}, newTriggerPlan(pl))
	}
	goto_ := func(text string) error {
		return s.stageCheckExt(pl, &eventbus.StageBehavior{Kind: "scene", Op: "goto", Text: text}, newTriggerPlan(pl))
	}
	for _, text := range []string{"", "abc", "0", "-5"} {
		if err := play(text); err == nil {
			t.Errorf("movie play text=%q 应预检不过", text)
		}
	}
	if err := play("472"); err != nil {
		t.Errorf("movie play 472 应过预检: %v", err)
	}
	if err := s.stageCheckExt(pl, &eventbus.StageBehavior{Kind: "movie", Op: "stop"}, newTriggerPlan(pl)); err == nil {
		t.Error("movie stop 应不认识")
	}
	if _, ok := s.triggerSceneDest(pl, "birthplace"); !ok {
		t.Fatal("birthplace 应可解析")
	}
	for _, text := range []string{"", "no_such_scene_xyz"} {
		if err := goto_(text); err == nil {
			t.Errorf("scene goto text=%q 应预检不过", text)
		}
	}
	if err := s.stageCheckExt(pl, &eventbus.StageBehavior{Kind: "scene", Op: "fly"}, newTriggerPlan(pl)); err == nil {
		t.Error("scene fly 应不认识")
	}
	// 影像在播：预检不过；关停后不看在播。
	s.npcTaskLocked(pl, func() { s.npcTaskStartMovie(pl, movieTask1340()) })
	if err := play("472"); err == nil {
		t.Error("影像在播时 movie play 应预检不过")
	}
	t.Setenv("NINEYIN_TASK_MOVIE", "off")
	if err := play("472"); err != nil {
		t.Errorf("影像关停时 movie play 不该看在播: %v", err)
	}
}

// TestGuideSkipGrantsBirthplacePair 再战江湖按剧本发各出生地的那一套：配置写的是
// 抓包样本（鸡鸣驿）的 1647,28111，服务端换发本出生地的车夫任务 / 回家任务，
// 复活点串首段是该出生地的场景号。洛阳数据里两张都没有——只落复活点、切洛阳。
func TestGuideSkipGrantsBirthplacePair(t *testing.T) {
	cases := []struct {
		book, resource string
		coachman, home int
		relive         string
	}{
		{"book1", "born04", 1646, 24105, "1,815.55,-34.56,698.53,4.7,ui_pos_ReliveCJ100401"},
		{"book3", "born04", 1646, 24105, "1,815.55,-34.56,698.53,4.7,ui_pos_ReliveCJ100401"}, // 节缺席回落千灯镇
		{"book4", "city05", 1648, 34096, "17,1351.6,82.5,599.3,6.2,ui_pos_ReliveCJ101702"},
		{"book5", "born01", 1647, 28111, "4,584.97,24.57,298.65,0.6,ui_pos_ReliveCJ100101"},
		{"book6", "city04", 0, 0, "16,243.387,43.277,403.821,5.024,ui_pos_ReliveCJ101601"},
		{"book8", "born03", 1645, 22096, "3,511.7,2.4,996.6,1.56,ui_pos_ReliveCJ100301"}, // 节缺席回落烟雨庄
	}
	for i, c := range cases {
		t.Run(c.book, func(t *testing.T) {
			s, pl, sink := newGuideTestPlayer(t, uint32(291+i))
			place := rolestate.BirthplaceOf(c.book)
			pl.taskMu.Lock()
			pl.roleState.Book = c.book
			pl.roleState.BirthSection, pl.roleState.BirthScene = place.Section, place.Scene
			pl.roleState.BirthResource, pl.roleState.BirthPosition = place.Resource, place.Position
			pl.taskMu.Unlock()
			s.readyTail(pl)
			sink.reset()
			s.clientActivity(pl, guideC2SSkip)
			guideWaitLine(t, sink, "0C")
			lines := guideLinesThrough(sink.lines(t), "0C")
			// 接取提示按配置序（车夫 → 回家）；洛阳一张都没有。
			var titles []string
			for _, line := range lines {
				if strings.HasPrefix(line, `m1 1 "9628"`) {
					titles = append(titles, line)
				}
			}
			want := []string{}
			if c.coachman != 0 {
				want = []string{`m1 1 "9628" "title_` + strconv.Itoa(c.coachman) + `"`, `m1 1 "9628" "title_` + strconv.Itoa(c.home) + `"`}
			}
			assertLines(t, titles, want, c.book+" 固定发放")
			relive := `10 RelivePositon="` + c.relive + `"`
			if !slices.Contains(lines, relive) || lines[len(lines)-1] != "0C" {
				t.Errorf("%s 复活点 / 出图不对：含复活点行=%v 末行=%q\n%s", c.book, slices.Contains(lines, relive),
					lines[len(lines)-1], strings.Join(lines, "\n"))
			}
			guideWaitSwitch(t, s, pl)
			pl.taskMu.Lock()
			defer pl.taskMu.Unlock()
			if pl.roleState.Resource != c.resource {
				t.Errorf("落位 = %s, want %s", pl.roleState.Resource, c.resource)
			}
			for _, id := range []int{1645, 1646, 1647, 1648, 51015, 22096, 24105, 28111, 34096} {
				has := pl.taskAcceptedContains(uint32(id))
				if has != (id == c.coachman || id == c.home) {
					t.Errorf("%s：任务 %d 在进度中=%v，不对: accepted=%v", c.book, id, has, pl.roleState.TaskAccepted)
				}
			}
		})
	}
}

// TestGuideEndGiftOnceAtFinish 过完引导礼包（配置里的 guide_end_gift，缺省停用，这里登记
// 一份开启的）按「整包替换」口径走真实流程：NINEYIN_GUIDE_TASK_PRIZE=off 关掉逐张的官方
// 完成奖励，链尾 1346 交掉本身什么都不给；引导办结那一拍礼包落档（物品 / 碎银 / 历练 /
// 声望），收尾链照走完、人照出图；每角色一次——收尾链再发 player:OnGuideFinish（断线
// 重登补发 / gm guide end）不重发。
func TestGuideEndGiftOnceAtFinish(t *testing.T) {
	t.Setenv("NINEYIN_GUIDE_TASK_PRIZE", "off")
	s, pl, sink := newGuideEndPlayer(t, 299)
	s.triggerRegister(&eventbus.StageTrigger{ID: guideEndGiftID, Source: "player:" + eventOnGuideFinish, Once: true,
		Behaviors: []eventbus.StageBehavior{
			{Kind: "item", Op: "give", Text: "9645", Items: []eventbus.StageItem{{ID: "item_skipsp_001", Num: 1}}},
			{Kind: "common", Op: "add", Prop: "money", Value: 47000},
			{Kind: "livepoint", Op: "groove", Prop: "5", Value: 32000},
			{Kind: "repute", Op: "add", Prop: "repute_jianghu", Value: 700, Text: "2"},
		}})
	st := &pl.roleState
	money, groove5, rows := st.Money, st.LiveGrooves[5], len(st.BagItems)
	// 链尾交掉：官方完成奖励（1346：碎银 20000 + 两件物品）不发。
	guideFinishTail(s, pl)
	sink.reset()
	guideWaitLine(t, sink, `m1 1 "9645" "item_skipsp_001" 1`)
	guideWaitFired(t, pl, guideEndGiftID)
	check := func(what string) {
		t.Helper()
		pl.taskMu.Lock()
		defer pl.taskMu.Unlock()
		if st.Money != money+47000 || st.LiveGrooves[5] != groove5+32000 || len(st.BagItems) != rows+1 {
			t.Fatalf("%s：money=%d（原 %d） groove5=%d（原 %d） 背包行=%d（原 %d），要 +47000 / +32000 / +1",
				what, st.Money, money, st.LiveGrooves[5], groove5, len(st.BagItems), rows)
		}
		if countBagItems(pl, "item_skipsp_001") != 1 {
			t.Fatalf("%s：礼包物品未入包：%+v", what, st.BagItems)
		}
		if len(st.Reputes) != 1 || st.Reputes[0].Name != "repute_jianghu" || st.Reputes[0].Count != 700 {
			t.Fatalf("%s：礼包声望落点不对：%+v", what, st.Reputes)
		}
	}
	check("礼包落点")
	// 收尾链不受影响：影像结束 → 固定发放 → 出图。
	s.handleMovieMsg(pl, customMsg(806, customInt(guideEndMovieID)), 806)
	guideWaitLine(t, sink, "0C")
	guideLeftWant(t, s, pl)
	// 收尾链重发办结事件：单发闸拦住，不重发。
	s.npcTaskLocked(pl, func() { s.firePlayerEvent(pl, eventOnGuideFinish, nil) })
	check("礼包重发了")
}
