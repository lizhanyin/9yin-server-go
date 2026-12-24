package fssoloworld

// flee_test.go 遁入永夜（flee.go；官服 新号记录4 §四）：开放时段的边界；在队 / 不在时段不受理；
// 报名 → 读条 → 进场 0x0B（FIN_AreaNums）与计时行 → 就绪簇尾 → 各拍（预告 / m659 [1] / 迷雾 / 分钟）
// → 退出送回；复活类型 50。读条与各拍的间隔在夹具里调成一小时，由用例手动驱动。

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/relivedata"
)

// withFlee 成都里的一个在线玩家；全周全天开放，读条与各拍的间隔都由用例手动驱动。
func withFlee(t *testing.T) *companionFixture {
	t.Helper()
	f := withCompanion(t)
	f.pl.npcVisible = map[uint32]bool{}
	prevGap, prevFlow := sceneSwitchGap, cloneFlowDuration
	sceneSwitchGap, cloneFlowDuration = 5*time.Millisecond, time.Hour
	prevMask, prevOpen, prevClose := fleeOpenMask, fleeOpenHour, fleeCloseHour
	fleeOpenMask, fleeOpenHour, fleeCloseHour = 0x7F, 0, 24 // 周日到周六全天
	prevNotice, prevPing, prevFog, prevMinute := fleeNoticeDelay, fleePingDelay, fleeFogDelay, fleeMinute
	fleeNoticeDelay, fleePingDelay, fleeFogDelay, fleeMinute = time.Hour, time.Hour, time.Hour, time.Hour
	t.Cleanup(func() {
		sceneSwitchGap, cloneFlowDuration = prevGap, prevFlow
		fleeOpenMask, fleeOpenHour, fleeCloseHour = prevMask, prevOpen, prevClose
		fleeNoticeDelay, fleePingDelay, fleeFogDelay, fleeMinute = prevNotice, prevPing, prevFog, prevMinute
		f.s.fleeDrop(f.pl) // 在途的拍到点空转
		drainSceneSwitch(f.pl)
	})
	return f
}

// TestFleeOpenWindow 开放时段：周三 / 周日 18 点起、23 点止（不含）。
func TestFleeOpenWindow(t *testing.T) {
	at := func(weekday time.Weekday, hour, minute int) time.Time {
		return time.Date(2026, 12, 20+int(weekday), hour, minute, 0, 0, time.Local)
	}
	for _, c := range []struct {
		when time.Time
		want bool
	}{
		{at(time.Wednesday, 17, 59), false}, {at(time.Wednesday, 18, 0), true}, {at(time.Wednesday, 22, 59), true},
		{at(time.Wednesday, 23, 0), false}, {at(time.Sunday, 21, 0), true}, {at(time.Sunday, 23, 30), false},
		{at(time.Tuesday, 19, 0), false}, {at(time.Saturday, 19, 0), false},
	} {
		if got := fleeOpen(c.when); got != c.want {
			t.Errorf("%s 开放＝%t，要 %t", c.when.Format("周一 15:04"), got, c.want)
		}
	}
}

// TestFleeSignupRejected 在队报名回 sys_fin_019（官服 12126）、没有读条；不在开放时段不受理。
func TestFleeSignupRejected(t *testing.T) {
	f := withFlee(t)
	f.s.teamNew(f.pl)
	teamSend(t, f.s, f.pl, clientCustomFleeInNight, entergen.CustomInt(0))
	actOrder(t, f.take(), "m1(1,sys_fin_019)")
	if f.pl.flee != nil {
		t.Fatal("在队不该起读条")
	}
	f.s.teamDestroy(f.pl.team, "")
	fleeOpenMask = 0
	teamSend(t, f.s, f.pl, clientCustomFleeInNight, entergen.CustomInt(0))
	if got := f.take(); len(got) != 0 || f.pl.flee != nil {
		t.Fatalf("不在开放时段不该受理：%s", strings.Join(sigsOf(got), " | "))
	}
	// 在副本实例里（送回的会是实例的场景配置，回去落进没有实例的副本地图）：不受理。
	fleeOpenMask = 0x7F
	f.pl.cloneInst = &cloneInstance{}
	teamSend(t, f.s, f.pl, clientCustomFleeInNight, entergen.CustomInt(0))
	if got := f.take(); len(got) != 0 || f.pl.flee != nil {
		t.Fatalf("副本实例里不该受理：%s", strings.Join(sigsOf(got), " | "))
	}
	f.pl.cloneInst = nil
}

// TestFleeEnterTimeline 一趟的时间线：报名读条 → m26、收尾簇、0x0C → 0x0B（永夜城战场、FIN_AreaNums=1）
// 与计时行 → 就绪簇尾 m368 / 阵营 buff / m659 → 预告、m659 [1]、迷雾拍、分钟拍 → 退出送回来源场景。
func TestFleeEnterTimeline(t *testing.T) {
	f := withFlee(t)
	s, pl := f.s, f.pl
	from := pl.roleState.Position
	dest, _ := resolveSceneDestination(fleeSceneResource)
	teamSend(t, s, pl, clientCustomFleeInNight, entergen.CustomInt(0))
	actOrder(t, f.take(), "m25(3000,flow_prepare,FleeInNightFlow)")
	st := pl.flee
	if st == nil || !st.flowing {
		t.Fatalf("报名后该有在途的读条：%+v", st)
	}
	if st.from.Resource != "city05" || st.from.Position != from {
		t.Fatalf("该记下来源场景与位置：%+v", st.from)
	}
	// 读条到点：m26 → 收尾簇 → 0x0C。
	s.fleeEnterNow(pl, st, dest)
	actOrder(t, f.take(), "m26()", "m254()", "m251()", "0C")
	if pl.flee != st {
		t.Fatal("这一趟自己的进场不该把状态清掉")
	}
	// 间隙之后：0x0B 紧跟计时行，再 0x0D。
	pending := waitSwitchReady(t, s, pl)
	sent := f.take()
	actOrder(t, sent, "0B", "r11/362/0", "0D")
	for _, frame := range sent {
		switch {
		case frame[0] == 0x0B:
			props := strings.Join(propsList(frame[15:]), " ")
			for _, want := range []string{"178=永夜城战场", "1447=ini\\scene\\groupscene044", "1448=groupscene044", "1525=1"} {
				if !strings.Contains(" "+props+" ", " "+want+" ") {
					t.Fatalf("0x0B 缺 %s：%s", want, props)
				}
			}
		case actSig(frame) == "r11/362/0":
			cells := recordRowCells(t, frame)
			deadline, _ := strconv.ParseInt(cells[3], 10, 64)
			if strings.Join(cells, "|") != fmt.Sprintf("limit_time_fin_001|sys_limit_time_fin_001|300|%d|1||1|-1", deadline) {
				t.Fatalf("计时行：%s", strings.Join(cells, "|"))
			}
			if left := time.Until(time.UnixMilli(deadline - 11644473600000)); left < 0 || left > fleeTimerRow+time.Minute {
				t.Fatalf("计时行截止该在进场后 %v 左右，实得 %v", fleeTimerRow, left)
			}
		}
	}
	if st.flowing || !st.row {
		t.Fatalf("进了场该落 flowing、挂计时行：%+v", st)
	}
	// 迷雾预告、就绪簇尾。
	s.fleeNotice(pl)
	s.reentryReady(pl, pending)
	sent = f.take()
	actOrder(t, sent, "m1(1,sys_fin_003)", "p369=175", "m368(5,175,1)", "m169(0,eternanightwar_jh_side_mo,@)", "m659(0,20,0,0,0,0,0,1,0)")
	if st.remain != 20 {
		t.Fatalf("倒计时初值该 20：%d", st.remain)
	}
	// +15 秒 m659 [1]；迷雾拍；分钟拍。
	id := pl.wireIdent()
	s.fleePing(pl)
	s.fleeFog(pl, st)
	s.fleeMinuteTick(pl, st)
	sent = f.take()
	actOrder(t, sent, "m659(1)",
		"m659(0,20,0,0,0,0,0,1,0)", "m169(0,eternanightwar_jh_switch_protect,@)", "m169(1,eternanightwar_jh_side_mo,@)",
		"m169(0,eternanightwar_jh_side_mo,@)", fmt.Sprintf("m187(%X/%X,FleeInNightLoading)", id.objectID, id.ownerID),
		"1F", "m250()", "m250()", "m1(1,sys_fin_004)",
		"m1(1,sys_fin_025)", "m659(0,19,0,0,0,0,0,1,0)")
	if want := [4]float64{fleeFogPos[0], fleeFogPos[1], fleeFogPos[2], fleeFogPos[3]}; pl.roleState.Position != want {
		t.Fatalf("迷雾拍该把人挪到 %v：%v", want, pl.roleState.Position)
	}
	// 退出：摘 / 挂 buff、m368 归零、撤计时行、送回来源场景。
	teamSend(t, s, pl, clientCustomFleeInNight, entergen.CustomInt(1))
	sent = f.take()
	actOrder(t, sent, "m169(1,eternanightwar_jh_side_mo,@)", "m169(0,eternanightwar_jh_leavewar,@)",
		"m368(5,175,0)", "r12/362/0", "m254()", "m251()", "0C")
	if pl.flee != nil || pl.roleState.Resource != "city05" || pl.roleState.Position != from {
		t.Fatalf("退出后该回来源场景：flee=%v scene=%s pos=%v", pl.flee, pl.roleState.Resource, pl.roleState.Position)
	}
	if pending = waitSwitchReady(t, s, pl); pending == nil {
		t.Fatal("送回后该有进场")
	}
	s.reentryReady(pl, pending)
	if sent = f.take(); actCount(sent, "m659(@") != 0 || actCount(sent, "m368(5,175,@)") != 0 {
		t.Fatalf("回到来源场景不该再发永夜的帧：%s", strings.Join(sigsOf(sent), " | "))
	}
}

// TestFleeReliveType50 永夜城战场里 m290 [50]：读条 3 秒（FleeInNightRelive NeedTime）后回满、
// 过场 m187 [本人,'FleeInNightLoading'] 在起身簇之前、应答 50；人在里头点就近疗伤改按 50；
// 不在永夜城里发 50 不受理。
func TestFleeReliveType50(t *testing.T) {
	f := newPvpFixture(t)
	useReliveData(t, relivedata.Parse([]byte("[FleeInNightRelive]\nHPRate=100\nMPRate=100\nNeedTime=3\n"), nil, nil), "", 17)
	f.b.flee = &fleeState{}
	f.b.roleState.Resource = fleeSceneResource
	f.shock()
	f.drain()
	before := f.b.roleState.Position
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveNear), reliveInt(0))) // 就近疗伤 → 50
	pvpCheck(t, "b", f.take(f.b), "m25(i:3000)")
	f.pump(2 * time.Second)
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("读条没到不该起身：%d", down)
	}
	f.take(f.b)
	f.pump(time.Second)
	got := f.take(f.b)
	rise, i := riseFrom(got)
	if i < 1 || got[i-1] != "m187(b,s:FleeInNightLoading)" {
		t.Fatalf("过场 m187 该在起身簇之前：%s", strings.Join(got, " | "))
	}
	pvpCheck(t, "b", rise, "b:Dead=0", "b:LogicState=0", "b:HitHPRatio=100", "b:HitHP=1000", "b:HPRatio=100", "b:HP=1000",
		fmt.Sprintf("b:MPRatio=%d", mpRatio(playerMaxMP(f.b), playerMaxMP(f.b))), fmt.Sprintf("b:MP=%d", playerMaxMP(f.b)),
		"m1(i:1,s:8603)", "m154(b,i:50)")
	if got := f.b.roleState.Position; got != before {
		t.Fatalf("该原地起：%v（要 %v）", got, before)
	}
	// 不在永夜城里：不受理。
	f.shock()
	f.drain()
	f.b.flee = nil
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveFleeNight), reliveInt(0)))
	if line := f.joined(f.b); line != "" || playerDownState(f.b) != logicDied {
		t.Fatalf("不在永夜城里不该受理 50：%s 倒地 %d", line, playerDownState(f.b))
	}
}
