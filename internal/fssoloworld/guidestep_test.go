package fssoloworld

// guidestep_test.go 引导链后半段（guidestep.go）：学轻功后的剧本、学会第一门内功开脉、
// 「激活经脉」特殊步、打木桩、最后的战斗（到点 → 影像 478 → 爆发 → 杀手与崔仁兴）。

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// guideArriveSpot 1346 事件步 568 记满时玩家站的地方（官服 #11453；离事件点 3.2 米）。
var guideArriveSpot = [4]float64{-52.01, 29.72, -120.32, 0}

// guideDummyID 1349 杀怪步 534 的木桩。
const guideDummyID = "funnpcborn003043"

// guideStepDone 把任务当前步记一次进度（对话步在用例里直记，不走点击）。
func guideStepDone(s *Server, pl *Player, taskID int) bool {
	done := false
	s.npcTaskLocked(pl, func() { done = s.npcTaskStepDone(pl, uint32(taskID), npcTaskStepTail{}) })
	return done
}

// guideStepLines 任务记录 / 属性帧的摘要（同 taskSyncLines）＋全部自定义消息——m371 / m141 /
// m198 这些 taskSyncLines 不收的也按 taskMessageLine 的形列出来。
func guideStepLines(t *testing.T, frames [][]byte) []string {
	t.Helper()
	var out []string
	for _, f := range frames {
		if f[0] == 0x1E {
			out = append(out, taskMessageLine(t, f))
			continue
		}
		out = append(out, taskSyncLines(t, [][]byte{f})...)
	}
	return out
}

// guideStepLinesWith 含子串的行。
func guideStepLinesWith(lines []string, part string) []string {
	var out []string
	for _, line := range lines {
		if strings.Contains(line, part) {
			out = append(out, line)
		}
	}
	return out
}

// guideIndexWith 第一条含子串的行（没有＝-1）。
func guideIndexWith(lines []string, part string) int {
	for i, line := range lines {
		if strings.Contains(line, part) {
			return i
		}
	}
	return -1
}

// 1344 学轻功那一步（565）记满：记录格 ×3 → m198 赵子亟轻功指导 → 标记 → task_ok
// （官服 #7656..#7676）；领轻功书那一步（564）之后没有剧本。
func TestGuideScenarioAfterQinggongLearn(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 71)
	completePreTasks(s, pl, 1344)
	if !s.acceptNPCTask(pl, 1344, "test") {
		t.Fatal("接取 1344 失败")
	}
	*frames = nil
	if !guideStepDone(s, pl, 1344) {
		t.Fatal("1344 步骤 564 未推进")
	}
	if got := guideStepLinesWith(guideStepLines(t, *frames), "m198 "); len(got) != 0 {
		t.Fatalf("564（领轻功书）之后不该有场景剧本: %v", got)
	}
	*frames = nil
	if !guideStepDone(s, pl, 1344) {
		t.Fatal("1344 步骤 565 未推进")
	}
	lines := guideStepLines(t, *frames)
	scenario := indexOf(lines, `m198 "clone003\\476zhaozijiqinggongzhidao"`)
	if scenario < 0 {
		t.Fatalf("565 记满后应紧跟赵子亟轻功指导的剧本: %v", lines)
	}
	// 位置：三条记录格之后、NPC 标记与 task_ok 之前（这个夹具里没有可见 NPC 时不发标记帧）。
	last := indexOf(lines, "13 Record row=1 c9=48")
	mark := indexOf(lines, "m209 15 ")
	ok := indexOf(lines, `m24 obj(350000f3/102a) 40 "task_ok"`)
	if last < 0 || ok < 0 || scenario < last || mark >= 0 && scenario > mark || scenario > ok {
		t.Fatalf("剧本帧应在记录格之后、标记与 task_ok 之前: 记录=%d 剧本=%d 标记=%d task_ok=%d\n%v",
			last, scenario, mark, ok, lines)
	}
	if track := pl.roleState.TaskTrackOf(1344); track.Step != 3 {
		t.Fatalf("565 之后应在 576: %+v", track)
	}
}

// 学会第一门内功开通十四脉（官服 #8157..#8350：每脉 m141 [id,"JingMai"] → m1 [2,"8303",id]）；
// 升层（没新学的书）不开、已开过不重开；跷维两脉不在这一簇里。
func TestGuideFirstNeiGongOpensMeridians(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 72)
	if got := len(pl.roleState.JingMai); got != 0 {
		t.Fatalf("夹具的建号种子不该带经脉: %d", got)
	}
	*frames = nil
	s.npcTaskLocked(pl, func() { s.neiGongChangedEvents(pl, nil) })
	if len(pl.roleState.JingMai) != 0 || len(*frames) != 0 {
		t.Fatalf("没有新学的书不该开脉: %d 脉 %d 帧", len(pl.roleState.JingMai), len(*frames))
	}
	*frames = nil
	s.npcTaskLocked(pl, func() { s.neiGongChangedEvents(pl, []string{"ng_jh_001"}) })
	if got := len(pl.roleState.JingMai); got != 14 {
		t.Fatalf("学会第一门内功应开通十四脉: %d", got)
	}
	lines := guideStepLines(t, *frames)
	for _, m := range guideMeridiansOnNeiGong() {
		if indexOf(lines, `m141 "`+m.ConfigID+`" "JingMai"`) < 0 || indexOf(lines, `m1 2 "8303" "`+m.ConfigID+`"`) < 0 {
			t.Fatalf("经脉 %s 的开通簇不全: %v", m.ConfigID, guideStepLinesWith(lines, m.ConfigID))
		}
	}
	for _, id := range []string{"jm_yinqiao_wei", "jm_yangqiao_wei"} {
		if len(guideStepLinesWith(lines, id)) != 0 {
			t.Fatalf("跷维脉 %s 不该在学会第一门内功时开通: %v", id, guideStepLinesWith(lines, id))
		}
	}
	// 再报一次学会不重开（报的是坐忘功：报江湖内功会让触发器 qiao_on_jianghu 开跷脉，那是另一条规则）。
	*frames = nil
	s.npcTaskLocked(pl, func() { s.neiGongChangedEvents(pl, []string{"ng_jh_001"}) })
	if got := len(pl.roleState.JingMai); got != 14 || len(guideStepLinesWith(guideStepLines(t, *frames), `"JingMai"`)) != 0 {
		t.Fatalf("已开过脉不该重开: %d 脉", got)
	}
}

// 1348 的特殊步「激活任意一条经脉」：到步不自动过、占位不推进；玩家点了激活（C2S 161）
// 才记满——「经脉已激活」在记录格之前（官服 #9208 → #9209），末步自动提交链推 1349。
// 内功是这次改动之前学的老号（一条经脉都没开）：这一步成为当前步时补开。
func TestGuideJingMaiActivateStep(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 73)
	if s.jingMaiSystemOf() == nil {
		t.Skip("经脉目录缺席")
	}
	completePreTasks(s, pl, 1348)
	if !s.acceptNPCTask(pl, 1348, "test") {
		t.Fatal("接取 1348 失败")
	}
	*frames = nil
	if !guideStepDone(s, pl, 1348) {
		t.Fatal("1348 步骤 270 未推进")
	}
	if got := len(pl.roleState.JingMai); got != 14 {
		t.Fatalf("激活经脉那一步成为当前步时应已开通十四脉: %d", got)
	}
	s.npcTaskStubTick(pl, 1348)
	if track := pl.roleState.TaskTrackOf(1348); track.Step != 2 || len(track.Cur) != 1 {
		t.Fatalf("特殊步要等玩家激活经脉，占位不该推进: %+v", track)
	}
	*frames = nil
	s.jingMaiActivate(pl, "jm_dantian", true)
	lines := guideStepLines(t, *frames)
	activated := indexOf(lines, `m1 1 "8207" "jm_dantian"`)
	record := indexOf(lines, "13 Record row=1 c4=1")
	if activated < 0 || record < 0 || activated > record {
		t.Fatalf("激活经脉后应「已激活」在前、这一步的记录格在后: 已激活=%d 记录=%d\n%v", activated, record, lines)
	}
	if !pl.taskCompletedContains(1348) || !pl.taskAcceptedContains(1349) {
		t.Fatalf("激活经脉后 1348 应自动提交并链推 1349: completed=%v accepted=%+v",
			pl.roleState.TaskCompleted, pl.roleState.TaskAccepted)
	}
	// 不在做这一步时再激活：不记任何任务进度。
	*frames = nil
	s.jingMaiActivate(pl, "jm_shoutaiyin", true)
	if got := guideStepLinesWith(guideStepLines(t, *frames), "13 Record"); len(got) != 0 {
		t.Fatalf("没有任务在等激活经脉，不该记进度: %v", got)
	}
}

// 1349 打木桩：三段对话之后杀怪步 534 把木桩刷在摆点上（官服 #9787），占位不推进；
// 木桩打死才记满，1349 自动提交链推 1597。没放开真刷怪时照旧占位。
func TestGuideDummyStep(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 74)
	completePreTasks(s, pl, 1349)
	if !s.acceptNPCTask(pl, 1349, "test") {
		t.Fatal("接取 1349 失败")
	}
	for i := 1; i <= 3; i++ {
		if !guideStepDone(s, pl, 1349) {
			t.Fatalf("1349 第 %d 段对话未推进", i)
		}
	}
	monsters := taskSpawnMonsters(s, pl)
	if len(monsters) != 1 || monsters[0].ConfigID != guideDummyID {
		t.Fatalf("534 应刷出木桩一只: %+v", monsters)
	}
	s.npcTaskStubTick(pl, 1349)
	if track := pl.roleState.TaskTrackOf(1349); track.Step != 4 || len(track.Cur) != 3 {
		t.Fatalf("木桩是真怪，占位推进不该记: %+v", track)
	}
	killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, monsters[0]))
	if !pl.taskCompletedContains(1349) || !pl.taskAcceptedContains(1597) {
		t.Fatalf("木桩打死 1349 应自动提交并链推 1597: completed=%v accepted=%+v",
			pl.roleState.TaskCompleted, pl.roleState.TaskAccepted)
	}
	if len(taskSpawnMonsters(s, pl)) != 1 {
		t.Fatalf("木桩的尸体留给清尸流程: %+v", taskSpawnMonsters(s, pl))
	}

	// 没放开 1349：杀怪步定时占位。
	s, pl, _ = newTaskSpawnFixture(t, 75)
	t.Setenv("NINEYIN_TASK_SPAWN_TASKS", "1341,1343,1346")
	completePreTasks(s, pl, 1349)
	if !s.acceptNPCTask(pl, 1349, "test") {
		t.Fatal("接取 1349 失败")
	}
	for i := 1; i <= 3; i++ {
		if !guideStepDone(s, pl, 1349) {
			t.Fatalf("1349 第 %d 段对话未推进", i)
		}
	}
	if len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("没放开 1349 不该刷木桩: %+v", taskSpawnMonsters(s, pl))
	}
	s.npcTaskStubTick(pl, 1349)
	if !pl.taskCompletedContains(1349) {
		t.Fatalf("没放开时 534 应占位记满: %+v", pl.roleState.TaskTrackOf(1349))
	}
}

// guideToFinalBattle 接上 1346、走到村长家：事件步 568 记满 → 影像 478 → 客户端报结束 →
// 爆发，停在杀怪步 521、崔仁兴＋八个杀手在场。
func guideToFinalBattle(t *testing.T, s *Server, pl *Player) {
	t.Helper()
	completePreTasks(s, pl, 1346)
	if !s.acceptNPCTask(pl, 1346, "test") {
		t.Fatal("接取 1346 失败")
	}
	pl.roleState.Position = guideArriveSpot
	s.npcTaskLocked(pl, func() { s.taskArrivePoll(pl) })
	if pl.taskMovie == nil {
		t.Fatalf("走到村长家应起影像 478: %+v", pl.roleState.TaskTrackOf(1346))
	}
	s.handleMovieMsg(pl, customMsg(806, customInt(guidePowerBurstMovie)), 806)
	if pl.taskMovie != nil {
		t.Fatalf("影像 478 结束上报后不该还有在途影像: %+v", pl.taskMovie)
	}
}

// 1346 最后的战斗：事件步 568 不占位，走到事件点才记满并起影像 478（官服 #11421 → #11451）；
// 影像期间不出怪、不占位；客户端报影像结束（m806）→ 爆发（buff 两个、血回满、剧本技能七个）
// → 杀手 ×8＋崔仁兴进场。影像关停＝当场爆发、当场出怪。
func TestGuideFinalBattleArriveMovieAndBurst(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 76)
	completePreTasks(s, pl, 1346)
	if !s.acceptNPCTask(pl, 1346, "test") {
		t.Fatal("接取 1346 失败")
	}
	if len(pl.taskSpawns) != 0 {
		t.Fatalf("事件步不该有刷怪会话: %+v", pl.taskSpawns)
	}
	// 没走到点上：位移上报与每秒一眼都不记，占位也不推进。
	pl.roleState.Position = taskSpawnAway
	s.taskSpawnOnMove(pl, taskSpawnAway)
	s.taskSpawnTick()
	s.npcTaskStubTick(pl, 1346)
	if track := pl.roleState.TaskTrackOf(1346); track.Step != 1 || len(track.Cur) != 0 {
		t.Fatalf("没走到村长家不该记满 568: %+v", track)
	}
	// 走到村长家（每秒一眼那条通路；位移上报那条在下面影像关停那一段走）。先把血打掉，
	// 核爆发那一拍回满。
	*frames = nil
	guideHurt(s, pl)
	pl.roleState.Position = guideArriveSpot
	s.taskSpawnTick()
	track := pl.roleState.TaskTrackOf(1346)
	if track.Step != 2 || len(track.Cur) != 1 || track.Cur[0] != 1 || pl.taskMovie == nil || pl.taskMovie.movie != guidePowerBurstMovie {
		t.Fatalf("走到村长家 568 应记满并起影像 478: %+v movie=%+v", track, pl.taskMovie)
	}
	lines := guideStepLines(t, *frames)
	last, play := indexOf(lines, "13 Record row=1 c9=1"), guideIndexWith(lines, "m104 ")
	if last < 0 || play < 0 || !strings.Contains(lines[play], " 478 ") {
		t.Fatalf("568 记满后应下发影像 478 的 m104: 记录=%d m104=%d\n%v", last, play, lines)
	}
	if closeTalk := indexOf(lines, "m8"); closeTalk < last || closeTalk > play {
		t.Fatalf("影像 478 之前应收尾 m8: 记录=%d m8=%d m104=%d\n%v", last, closeTalk, play, lines)
	}
	if got := guideStepLinesWith(lines, "476zhaozijiqinggongzhidao"); len(got) != 0 {
		t.Fatalf("568 之后不该重放赵子亟轻功指导的剧本: %v", got)
	}
	// 影像期间：不出怪、不占位。
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 0 {
		t.Fatalf("影像 478 在播不该出怪: %+v", monsters)
	}
	s.npcTaskStubTick(pl, 1346)
	if track = pl.roleState.TaskTrackOf(1346); len(track.Cur) != 1 {
		t.Fatalf("影像期间占位不该推进 521: %+v", track)
	}
	// 客户端报影像结束 → 爆发 → 出怪。
	*frames = nil
	s.handleMovieMsg(pl, customMsg(806, customInt(guidePowerBurstMovie)), 806)
	if pl.taskMovie != nil {
		t.Fatalf("影像 478 结束上报后不该还有在途影像: %+v", pl.taskMovie)
	}
	assertGuidePowerBurst(t, s, pl, *frames)
	assertFinalBattleOnField(t, s, pl)
	// 结束上报再发一次：没有在途影像，不重放爆发、不重刷。
	*frames = nil
	s.handleMovieMsg(pl, customMsg(806, customInt(guidePowerBurstMovie)), 806)
	if got := guideStepLinesWith(guideStepLines(t, *frames), "m141 "); len(got) != 0 {
		t.Fatalf("重复的结束上报不该再授予技能: %v", got)
	}
	assertFinalBattleOnField(t, s, pl)

	// 影像关停：到点当场爆发、当场出怪。
	s, pl, frames = newTaskSpawnFixture(t, 77)
	t.Setenv("NINEYIN_TASK_MOVIE", "off")
	completePreTasks(s, pl, 1346)
	if !s.acceptNPCTask(pl, 1346, "test") {
		t.Fatal("接取 1346 失败")
	}
	*frames = nil
	guideHurt(s, pl)
	pl.roleState.Position = guideArriveSpot
	s.taskSpawnOnMove(pl, guideArriveSpot)
	if pl.taskMovie != nil {
		t.Fatalf("影像关停不该起影像: %+v", pl.taskMovie)
	}
	assertGuidePowerBurst(t, s, pl, *frames)
	assertFinalBattleOnField(t, s, pl)
}

// 1346 下线作废：没走到村长家（事件步还在做）不算开打，任务照留；走到之后（影像在播、杀手
// 还没刷出来）就算，这一场收掉、重登到接取 NPC 重置。
func TestGuideFinalBattleLogoutVoids(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 78)
	completePreTasks(s, pl, 1346)
	if !s.acceptNPCTask(pl, 1346, "test") {
		t.Fatal("接取 1346 失败")
	}
	s.taskResetExitDrop(pl)
	if !pl.taskAcceptedContains(1346) {
		t.Fatalf("没走到村长家就下线不该作废 1346: %+v", pl.roleState.TaskAccepted)
	}
	pl.roleState.Position = guideArriveSpot
	s.npcTaskLocked(pl, func() { s.taskArrivePoll(pl) })
	s.taskResetExitDrop(pl)
	if pl.taskAcceptedContains(1346) || pl.roleState.TaskTrackOf(1346) != nil {
		t.Fatalf("走到村长家之后下线应收掉 1346 这一场: accepted=%+v track=%+v",
			pl.roleState.TaskAccepted, pl.roleState.TaskTrackOf(1346))
	}
	// 没放开 1346（两步都是占位）：不算开打。
	s, pl, _ = newTaskSpawnFixture(t, 79)
	t.Setenv("NINEYIN_TASK_SPAWN_TASKS", "1341")
	completePreTasks(s, pl, 1346)
	if !s.acceptNPCTask(pl, 1346, "test") {
		t.Fatal("接取 1346 失败")
	}
	s.npcTaskStubTick(pl, 1346)
	s.taskResetExitDrop(pl)
	if !pl.taskAcceptedContains(1346) {
		t.Fatalf("1346 没放开（占位推进）不该按开打作废: %+v", pl.roleState.TaskAccepted)
	}
}

// guideHurt 把玩家的当前血打到 10（生存态没建的就地建）——核爆发那一拍回满。
func guideHurt(s *Server, pl *Player) {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	s.ensureVitalsLocked(&pl.combat, pl)
	pl.combat.live.hp = 10
}

// assertGuidePowerBurst 爆发那一拍的落账：血回满；战斗脚本在时 buff 两个带属性行，技能目录
// 在时剧本技能七个。
func assertGuidePowerBurst(t *testing.T, s *Server, pl *Player, frames [][]byte) {
	t.Helper()
	if maxHP := pl.combat.live.maxHP; maxHP <= 0 || pl.combat.live.hp != maxHP {
		t.Fatalf("爆发后血应回满: hp=%d max=%d", pl.combat.live.hp, maxHP)
	}
	if s.combatLua().skills != nil {
		have := map[string]combatBuff{}
		for _, b := range s.buffsOf(playerHandle(pl)) {
			have[b.id] = b
		}
		// 两个 buff 各带官服那一拍的加成位（数值写死，不从表里取），时长 100 秒。
		want := map[string][]rolestate.BuffScriptRow{
			"buf_musejuben_bianshen": {{Prop: "StrAdd", Value: 302}, {Prop: "StaAdd", Value: 303}, {Prop: "HPResumeMul", Value: 101}},
			"buff_museborn_mphp":     {{Prop: "MaxHPAdd", Value: 10121}, {Prop: "PhyDefAdd", Value: 1000}},
		}
		for id, rows := range want {
			b, ok := have[id]
			if !ok {
				t.Fatalf("爆发后身上应有 buff %s: %+v", id, have)
			}
			for _, row := range rows {
				if !slices.Contains(b.scriptRows, row) {
					t.Fatalf("buff %s 应带属性行 %+v: %+v", id, row, b.scriptRows)
				}
			}
			if life := time.Until(b.expireAt); life < 90*time.Second || life > 110*time.Second {
				t.Fatalf("buff %s 应挂 100 秒: %s", id, life)
			}
		}
	}
	if s.skillCatalog() != nil {
		for _, id := range []string{"skill_musejuben_2", "skill_musejuben_4", "skill_musejuben_5", "skill_musejuben_6",
			"skill_musejuben_7", "skill_musejuben_8", "skill_musejuben_9"} {
			known := false
			for _, skill := range pl.roleState.Skills {
				known = known || skill.ConfigID == id
			}
			if !known {
				t.Fatalf("爆发后应学会剧本技能 %s: %+v", id, pl.roleState.Skills)
			}
		}
		if got := guideStepLinesWith(guideStepLines(t, frames), `m141 "skill_musejuben_`); len(got) != 7 {
			t.Fatalf("每个剧本技能一条学会通知: %v", got)
		}
		// 每个技能先一行 BufferSkillRec [技能 | 变身 buff | 0]、再学会簇（官服 #11671 起每个技能
		// 都是 S#8805 那一行在前）：技能栏靠这一行切成剧本技能。
		want := make([]string, 0, 2*len(guidePowerBurstSkills))
		for k, skill := range guidePowerBurstSkills {
			want = append(want, fmt.Sprintf("row=%d %q %q 0", k, skill, "buf_musejuben_bianshen"), "m141:"+skill)
		}
		if got := guideBurstSkillOrder(t, frames); !slices.Equal(got, want) {
			t.Fatalf("BufferSkillRec 行与学会通知的帧序 =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// guideBurstSkillOrder 爆发帧里与剧本技能有关的帧，按帧序：BufferSkillRec 的行加帧记成
// 「row=<行> "<技能>" "<buff>" <末列>」，学会通知记成 m141:<技能>。
func guideBurstSkillOrder(t *testing.T, frames [][]byte) []string {
	t.Helper()
	rec := clientdata.MustRecordIndexByName("BufferSkillRec")
	var out []string
	for _, f := range frames {
		switch {
		case f[0] == 0x11 && len(f) >= 17 && binary.LittleEndian.Uint16(f[10:]) == rec:
			b := f[16:]
			skill, n := taskTestCell(b, 7)
			buff, n2 := taskTestCell(b[n:], 7)
			flag, _ := taskTestCell(b[n+n2:], 1)
			out = append(out, fmt.Sprintf("row=%d %s %s %s", binary.LittleEndian.Uint16(f[12:]), skill, buff, flag))
		case f[0] == 0x1E:
			line := taskMessageLine(t, f)
			if id := strings.TrimPrefix(line, `m141 "`); id != line && strings.HasPrefix(id, "skill_musejuben_") {
				out = append(out, "m141:"+id[:strings.Index(id, `"`)])
			}
		}
	}
	return out
}

// assertFinalBattleOnField 521 的崔仁兴一只＋杀手八只在场上。
func assertFinalBattleOnField(t *testing.T, s *Server, pl *Player) {
	t.Helper()
	var boss, killers int
	for _, spawn := range taskSpawnMonsters(s, pl) {
		if spawn.ConfigID == "bossborn003003" {
			boss++
		} else if spawn.ConfigID == "Npcborn003024" {
			killers++
		}
	}
	if boss != 1 || killers != 8 {
		t.Fatalf("521 应刷出崔仁兴一只＋杀手八只: 崔=%d 杀手=%d %+v", boss, killers, taskSpawnMonsters(s, pl))
	}
	if track := pl.roleState.TaskTrackOf(1346); track.Step != 2 || len(track.Cur) != 1 {
		t.Fatalf("应在杀怪步 521 等着打: %+v", track)
	}
}
