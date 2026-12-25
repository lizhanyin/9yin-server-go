package fssoloworld

// chahillflow_test.go 龙门客栈的层内流程（chahill.go；官服 新号记录7 §7.1）：大将计数 → 全灭过层（成绩、
// 星数奖邮件）→ 等到点换层 → m553 [2] 退出 → 超时退出 → 成绩只留最好 → 被别的切图带离。

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// chahillFrames 帧序里记号为 sig 的全部帧。
func chahillFrames(t *testing.T, sent [][]byte, sig string) [][]byte {
	t.Helper()
	var out [][]byte
	for _, frame := range sent {
		if actSig(frame) == sig {
			out = append(out, frame)
		}
	}
	if len(out) == 0 {
		t.Fatalf("帧序里没有 %s：%s", sig, strings.Join(sigsOf(sent), " | "))
	}
	return out
}

// chahillKill 打死本层的一只怪（直接走死亡咽喉点，不经战斗）。
func chahillKill(t *testing.T, f *companionFixture, objectID uint32) {
	t.Helper()
	fighter := f.s.existingFighter(playerScene(f.pl), objectID)
	if fighter == nil {
		t.Fatalf("怪 %X 该有战斗体", objectID)
	}
	f.s.chahillOnNpcDeath(fighter, f.pl)
}

func TestChahillClearNextFloorAndExit(t *testing.T) {
	f := withChahill(t)
	run := chahillEntered(t, f, 1)
	f.take()
	wusenGrid := chahillSig(0x13, "Count_Limit_Form_Rec", 2)
	for id := range run.alive { // 先杀两只乌森
		if run.generals[id] == 2 {
			chahillKill(t, f, id)
		}
	}
	grids := chahillFrames(t, f.take(), wusenGrid)
	if len(grids) != 2 || chahillGrid(t, grids[0]) != "2:1" || chahillGrid(t, grids[1]) != "2:2" {
		t.Fatalf("乌森行的当前值该 1 → 2：%q", grids)
	}
	for id := range run.alive { // 再杀阎魔：全灭 → 过层
		chahillKill(t, f, id)
	}
	hist, prize := chahillSig(0x11, "ChaHillHistory1Rec", 0), chahillSig(0x13, "ChaHillStarPrize1Rec", 0)
	letter := fmt.Sprintf("r11/%d/@", clientdata.MustRecordIndexByName("RecvLetterRec"))
	sent := f.take()
	// 信寄到了才置已发（邮箱满时这一格不动，下一层再试——chahillprize_test.go）。
	actOrder(t, sent, chahillSig(0x13, "Count_Limit_Form_Rec", 1), hist, letter, "m1(1,11413)", prize, chahillSig(0x12, "Time_Limit_Form_Rec", 0))
	if got := recordRowCells(t, chahillFrame(t, sent, hist)); got[0] != "1" || got[1] != "3" {
		t.Fatalf("成绩行 = %q（官服 [层, 星, 用时秒]；3 分钟内 3 星）", got)
	}
	if got := chahillGrid(t, chahillFrame(t, sent, prize)); got != "1:1" {
		t.Fatalf("第一档该置已发：%s", got)
	}
	letters := f.pl.roleState.Letters
	if last := len(letters) - 1; last < 0 || letters[last].Title != "title_post_chahill_game101" ||
		!strings.Contains(letters[last].Appendix, chahillTestStarXP) {
		t.Fatalf("累计 3 星过了第一档，该发一封带 %s 的信：%+v", chahillTestStarXP, letters)
	}
	if stars := f.pl.roleState.ChaHillStars[1]; !stars[0].Claimed || stars[1].Claimed {
		t.Fatalf("只有第一档该置已发：%+v", stars)
	}
	if run.pending.IsZero() || !run.next || len(run.alive) != 0 {
		t.Fatalf("过层后该排一次换层：%+v", run)
	}

	// 没到点不换；到点换层：撤行 → 同场景重进 → 就绪簇尾开第 2 层。
	f.s.chahillTick(time.Now())
	if got := f.take(); actCount(got, "0C") != 0 {
		t.Fatalf("没到点不该换层：%s", strings.Join(sigsOf(got), " | "))
	}
	f.s.chahillTick(time.Now().Add(31 * time.Second))
	actOrder(t, f.take(), chahillSig(0x12, "Time_Limit_Form_Rec", 0), chahillSig(0x12, "Count_Limit_Form_Rec", 2),
		chahillSig(0x12, "Count_Limit_Form_Rec", 1), chahillSig(0x12, "Count_Limit_Form_Rec", 0), "0C")
	drainSceneSwitch(f.pl)
	f.s.reentryReady(f.pl, &sceneSwitchState{source: "chahill test"})
	if run.floor != 2 || len(run.alive) != 1 || len(run.generals) != 0 || len(f.pl.cloneInst.countRows) != 1 {
		t.Fatalf("第 2 层：一只不是大将的怪、只剩层数行：floor=%d alive=%d generals=%d rows=%d",
			run.floor, len(run.alive), len(run.generals), len(f.pl.cloneInst.countRows))
	}
	level := chahillSig(0x11, "Count_Limit_Form_Rec", 0)
	sent = f.take()
	if got := recordRowCells(t, chahillFrame(t, sent, level)); got[2] != "2" {
		t.Fatalf("层数行该是第 2 层：%q", got)
	}
	actOrder(t, sent, "m430(4,1)", propSig("InteractStatus", 206), "m368(5,206,1)", level, "m252()", "m250()", "m252()")

	// m553 [2] 退出（官服 254.6）。
	teamSend(t, f.s, f.pl, clientCustomChallengeHill, entergen.CustomInt(2))
	sent = f.take()
	actOrder(t, sent, propSig("ChaHillModeLast", 1), "0E", chahillSig(0x12, "Count_Limit_Form_Rec", 0), chahillSig(0x12, "Time_Limit_Form_Rec", 0),
		propSig("InteractStatus", -1), "m368(5,206,0)", "m430(5,0)", propSig("LastGenSceneID", 2063),
		"m252()", "m250()", "m252()", "m252()", "0C")
	if f.pl.chahill != nil || f.pl.cloneInst != nil || f.pl.roleState.Resource != "city05" {
		t.Fatalf("退出后该收场并回锚点：run=%v instance=%v resource=%s", f.pl.chahill, f.pl.cloneInst, f.pl.roleState.Resource)
	}
}

func TestChahillTimeoutExits(t *testing.T) {
	f := withChahill(t)
	run := chahillEntered(t, f, 0)
	f.take()
	run.floorAt = time.Now().Add(-11 * time.Minute)
	f.s.chahillTick(time.Now())
	if run.pending.IsZero() || run.next {
		t.Fatal("每层 10 分钟到了该排一次失败退出")
	}
	if got := f.take(); actCount(got, "0C") != 0 {
		t.Fatalf("失败退出有 10 秒延迟，不该立刻走：%s", strings.Join(sigsOf(got), " | "))
	}
	f.s.chahillTick(time.Now().Add(11 * time.Second))
	sent := f.take()
	actOrder(t, sent, propSig("ChaHillModeLast", 0), chahillSig(0x12, "Count_Limit_Form_Rec", 0), chahillSig(0x12, "Time_Limit_Form_Rec", 0),
		propSig("InteractStatus", -1), "m368(5,206,0)", chahillSig(0x12, "Count_Limit_Form_Rec", 1), chahillSig(0x12, "Count_Limit_Form_Rec", 0),
		"m430(5,0)", propSig("LastGenSceneID", 2063), "0C")
	if got := actCount(sent, "0E"); got != 3 {
		t.Fatalf("在场的三只怪该各撤一条 0x0E，得 %d", got)
	}
	if f.pl.chahill != nil || f.pl.cloneInst != nil {
		t.Fatal("到点该退出")
	}
	if len(f.pl.roleState.ChaHillHistory) > 0 && len(f.pl.roleState.ChaHillHistory[0]) != 0 {
		t.Fatal("超时的层不该记成绩")
	}
}

func TestChahillRecordKeepsBest(t *testing.T) {
	f := withChahill(t)
	row0, row1 := chahillSig(0x11, "ChaHillHistoryRec", 0), chahillSig(0x11, "ChaHillHistoryRec", 1)
	grid0 := chahillSig(0x13, "ChaHillHistoryRec", 0)
	f.s.chahillRecord(f.pl, 0, 1, 2, 200)
	f.s.chahillRecord(f.pl, 0, 2, 3, 100)
	f.s.chahillRecord(f.pl, 0, 1, 3, 300) // 星更高：改写行 0
	f.s.chahillRecord(f.pl, 0, 1, 3, 250) // 同星更快：再改写
	f.s.chahillRecord(f.pl, 0, 1, 1, 50)  // 星更低：不动
	sent := f.take()
	actOrder(t, sent, row0, row1, grid0, grid0)
	if got := chahillGrid(t, chahillFrames(t, sent, grid0)[1]); got != "1:3 2:250" {
		t.Fatalf("第二格改写该是 3 星 250 秒：%s", got)
	}
	hist := f.pl.roleState.ChaHillHistory[0]
	if len(hist) != 2 || hist[0].Stars != 3 || hist[0].Seconds != 250 || hist[1].Level != 2 {
		t.Fatalf("最好成绩 = %+v", hist)
	}
	// 没有的模式不受理；被别的切图带离时这一趟作废（换层自己的重进不算）。
	f.s.chahillEnter(f.pl, 3, 1)
	if f.pl.chahill != nil {
		t.Fatal("没有的模式不该进")
	}
	f.s.chahillLeave(f.pl, sceneDestination{Resource: "city05"})
	if f.pl.chahill != nil {
		t.Fatal("被别的切图带离该作废")
	}
	run := &chahillRun{}
	f.pl.chahill = run
	f.s.chahillLeave(f.pl, sceneDestination{Resource: chahillSceneResource})
	if f.pl.chahill != run {
		t.Fatal("去虚无之境自己的重进不该作废")
	}
}
