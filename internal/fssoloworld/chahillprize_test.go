package fssoloworld

// chahillprize_test.go 星数奖与两个重试分支（chahillrecord.go / chahill.go）：三种模式的星数各算各的、
// 信没寄出去不标已发、读条里点退出、切图在途时退场 / 换层排到一秒后。

import (
	"testing"
	"time"
)

// TestChahillPrizesPerMode 固定 / 周期模式按各层最好成绩的星数发，无限模式的累计星不掺进来；无限模式
// 按累计星发；邮箱满不标已发，腾出位子后下一次过层补发。
func TestChahillPrizesPerMode(t *testing.T) {
	f := withChahill(t)
	st := &f.pl.roleState
	st.ChaHillRunStars = 100
	f.s.chahillRecord(f.pl, 1, 1, 3, 60)
	f.s.chahillPrizes(f.pl, 1)
	if stars := st.ChaHillStars[1]; len(st.Letters) != 1 || !stars[0].Claimed || stars[1].Claimed {
		t.Fatalf("周期模式 3 星只该发第一档：letters=%d stars=%+v", len(st.Letters), stars)
	}
	f.s.chahillPrizes(f.pl, 2)
	if stars := st.ChaHillStars[2]; len(st.Letters) != 2 || len(stars) != 1 || !stars[0].Claimed {
		t.Fatalf("无限模式按累计星发 2277：letters=%d stars=%+v", len(st.Letters), stars)
	}
	fillMailbox(st, mailBoxCap-len(st.Letters))
	f.s.chahillRecord(f.pl, 1, 2, 3, 60)
	f.s.chahillPrizes(f.pl, 1)
	if st.ChaHillStars[1][1].Claimed || len(st.Letters) != mailBoxCap {
		t.Fatalf("邮箱满不该标已发：stars=%+v letters=%d", st.ChaHillStars[1], len(st.Letters))
	}
	st.Letters = st.Letters[:mailBoxCap-1]
	f.s.chahillPrizes(f.pl, 1)
	if !st.ChaHillStars[1][1].Claimed || len(st.Letters) != mailBoxCap {
		t.Fatalf("腾出一封位后该补发第二档：stars=%+v letters=%d", st.ChaHillStars[1], len(st.Letters))
	}
}

// TestChahillQuitDuringCast 读条 3 秒里点退出：这一趟摘掉，读条到点不再进本。
func TestChahillQuitDuringCast(t *testing.T) {
	f := withChahill(t)
	f.s.chahillEnter(f.pl, 1, 1)
	if f.pl.chahill == nil {
		t.Fatal("该在读条")
	}
	f.s.chahillExit(f.pl, "chahill quit")
	if f.pl.chahill != nil {
		t.Fatal("读条里点退出该摘掉这一趟")
	}
	time.Sleep(10 * cloneFlowDuration)
	if f.pl.chahill != nil || f.pl.cloneInst != nil {
		t.Fatalf("退出后读条到点不该进本：run=%v inst=%v", f.pl.chahill, f.pl.cloneInst)
	}
}

// TestChahillExitRetriesWhenSwitchInFlight 上一趟切图还没收完时点退出：这一趟不丢，排到一秒后再退。
func TestChahillExitRetriesWhenSwitchInFlight(t *testing.T) {
	f := withChahill(t)
	run := chahillEntered(t, f, 1)
	f.take()
	f.pl.sceneSwitchMu.Lock()
	f.pl.sceneSwitch = &sceneSwitchState{source: "chahill test"} // 假装还有一趟切图在途
	f.pl.sceneSwitchMu.Unlock()
	f.s.chahillExit(f.pl, "chahill quit")
	if f.pl.chahill != run || run.pending.IsZero() || run.next {
		t.Fatalf("切图在途时退出该排到一秒后：run=%+v", run)
	}
	f.s.chahillTick(time.Now()) // 还没到点：不动
	if f.pl.chahill != run {
		t.Fatal("没到点不该退")
	}
	f.pl.sceneSwitchMu.Lock()
	f.pl.sceneSwitch = nil
	f.pl.sceneSwitchMu.Unlock()
	f.s.chahillTick(time.Now().Add(2 * time.Second))
	if f.pl.chahill != nil {
		t.Fatal("排到点该退出去")
	}
	drainSceneSwitch(f.pl)
	f.s.reentryReady(f.pl, &sceneSwitchState{source: "chahill test"})
}

// TestChahillNextFloorRetries 换层时上一趟切图没收完：还站在原来那层，一秒后再换。
func TestChahillNextFloorRetries(t *testing.T) {
	f := withChahill(t)
	run := chahillEntered(t, f, 1)
	f.take()
	f.pl.sceneSwitchMu.Lock()
	f.pl.sceneSwitch = &sceneSwitchState{source: "chahill test"}
	f.pl.sceneSwitchMu.Unlock()
	run.pending, run.next = time.Now().Add(-time.Second), true
	f.s.chahillTick(time.Now())
	if run.floor != 1 || run.start || !run.next || run.pending.IsZero() {
		t.Fatalf("换层没走成该退回原层、一秒后再试：run=%+v", run)
	}
	f.pl.sceneSwitchMu.Lock()
	f.pl.sceneSwitch = nil
	f.pl.sceneSwitchMu.Unlock()
	f.s.chahillTick(time.Now().Add(2 * time.Second))
	if run.floor != 2 || !run.start {
		t.Fatalf("排到点该换到第 2 层：run=%+v", run)
	}
	drainSceneSwitch(f.pl)
	f.s.reentryReady(f.pl, &sceneSwitchState{source: "chahill test"})
	if run.start || len(run.alive) == 0 {
		t.Fatalf("第 2 层该开起来：run=%+v", run)
	}
}
