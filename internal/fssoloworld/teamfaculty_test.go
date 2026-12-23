package fssoloworld

// teamfaculty_test.go 团练全流程：开练帧族 → 准备 → 节拍到出 QTE → 答错计失败 →
// 轮次推进 → 答对得分与修为转化 → 退出收尾。

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// teamView49 收帧里视图 49 的属性（0x17 一帧一属性；建视图 0x15 的属性也并入）合成的
// {属性名: 值}，后发的盖先发的。
func teamView49(t *testing.T, frames [][]byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range frames {
		if len(f) < 5 || binary.LittleEndian.Uint16(f[1:]) != teamFacultyViewport {
			continue
		}
		switch f[0] {
		case 0x17:
			for k, v := range decodePropsAt(t, f, 3, 5) {
				out[k] = v
			}
		case 0x15:
			for k, v := range decodePropsAt(t, f, 5, 7) {
				out[k] = v
			}
		}
	}
	return out
}

// teamPlayerProps 收帧里玩家属性帧（0x10）合成的 {属性名: 值}。
func teamPlayerProps(t *testing.T, frames [][]byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range frames {
		if len(f) >= 12 && f[0] == 0x10 {
			for k, v := range decodePropsAt(t, f, 10, 12) {
				out[k] = v
			}
		}
	}
	return out
}

// teamCustom 收帧里指定 m 号的自定义消息参数（按帧序）。
func teamCustom(t *testing.T, frames [][]byte, id int32) [][]customVal {
	t.Helper()
	var out [][]customVal
	for _, f := range frames {
		vals, ok := decodeCustomFrame(f)
		if ok && vals[0].i32 == id {
			out = append(out, vals)
		}
	}
	return out
}

func TestTeamFacultyFlow(t *testing.T) {
	s := newNpcTestServer(t)
	pl := &Player{Conn1: 21, State: PlOnline, Name: "Zixi"}
	pl.haveRoleState = true
	pl.roleState.Faculty = 100000
	pl.roleState.FacultyName = "ng_ssg_002"
	pl.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_ssg_002", Level: 1, MaxLevel: 30, Fill: 100, Total: 100000}}
	frames := captureFrames(t)

	// 套路不对：官服拒绝文案，不开练。
	s.dispatchCustom(pl, customMsg(991, customInt(1), customStr("xl_thd_001")))
	if tips := teamCustom(t, *frames, 1); len(*frames) != 1 || len(tips) != 1 || tips[0][2].text != "11242" || pl.teamFac != nil {
		t.Fatalf("拒绝帧 = %d 条 %+v", len(*frames), tips)
	}

	// 开练：建视图 49 → 属性 → m1 [2,"8037"]。
	*frames = nil
	s.dispatchCustom(pl, customMsg(991, customInt(1), customStr("xl_team_001")))
	view := teamView49(t, *frames)
	if view["TaoLuID"] != "xl_team_001" || view["TotalTurn"] != "10" || view["TotalFailCounts"] != "2" ||
		view["LeaderName"] != "Zixi" || view["CurState"] != "1" {
		t.Fatalf("开练视图 = %v", view)
	}
	last := (*frames)[len(*frames)-1]
	if tips := teamCustom(t, [][]byte{last}, 1); len(tips) != 1 || tips[0][1].i32 != 2 || tips[0][2].text != "8037" {
		t.Fatalf("开练末帧应为 m1 [2,8037]: % x", last)
	}
	props := teamPlayerProps(t, *frames)
	if props["TeamFacultyState"] != "1" || props["CantMove"] != "1" || props["CantParry"] != "1" ||
		props["State"] != "interact134" || !strings.HasPrefix(props["BufferInfo6"], "180F,") {
		t.Fatalf("开练属性 = %v", props)
	}
	if pl.teamFac == nil || pl.teamFac.phase != "open" {
		t.Fatalf("运行态 = %+v", pl.teamFac)
	}

	// 准备：CurState=2；节拍 3 秒后进演练（CurState=3），再 1 秒出 QTE（第 1 轮 1 键）。
	*frames = nil
	s.dispatchCustom(pl, customMsg(991, customInt(3)))
	if view := teamView49(t, *frames); view["CurState"] != "2" || view["ReadyName"] != "Zixi" || len(teamCustom(t, *frames, 207)) != 1 {
		t.Fatalf("准备视图 = %v", view)
	}
	base := time.Now()
	*frames = nil
	s.teamFacultyStep(pl, base.Add(2*time.Second))
	if len(*frames) != 0 {
		t.Fatal("未到点不该发帧")
	}
	s.teamFacultyStep(pl, base.Add(3*time.Second))
	if view := teamView49(t, *frames); view["CurState"] != "3" || view["PlayName"] != "Zixi" || len(teamCustom(t, *frames, 192)) != 3 {
		t.Fatalf("进演练视图 = %v", view)
	}
	*frames = nil
	s.teamFacultyStep(pl, base.Add(4*time.Second))
	qte := teamCustom(t, *frames, 472)
	if len(qte) != 1 || len(qte[0]) < 6 || qte[0][1].i32 != 1 || qte[0][2].i32 != 3 || qte[0][3].i32 != 4000 ||
		len(qte[0][4].text) != 1 || !strings.ContainsAny(qte[0][4].text, teamQTEKeys) {
		t.Fatalf("QTE = %+v", qte)
	}
	want := qte[0][4].text
	wrong := "W"
	if wrong == want {
		wrong = "A"
	}
	s.dispatchCustom(pl, customMsg(168, customInt(3), customInt(3), customStr(base64.StdEncoding.EncodeToString([]byte(wrong)))))
	if pl.teamFac.fail != 1 || pl.teamFac.qte != "" {
		t.Fatalf("答错后运行态 = %+v", pl.teamFac)
	}
	// 再答忽略。
	s.dispatchCustom(pl, customMsg(168, customInt(3), customInt(3), customStr(base64.StdEncoding.EncodeToString([]byte(want)))))
	if pl.teamFac.score != 0 || pl.roleState.Faculty != 100000 {
		t.Fatal("QTE 已结束后再答不该得分")
	}

	// 演练秒拍：+5…+11 秒 PoseTime 2…8（到 8 归 0）；+13 秒收尾（CurState=4）；+15 秒开第 2 轮（CurTurn=1、CurState=2）。
	*frames = nil
	for sec := 5; sec <= 11; sec++ {
		s.teamFacultyStep(pl, base.Add(time.Duration(sec)*time.Second))
	}
	if view := teamView49(t, *frames); view["PoseTime"] != "0" || view["PoseResult"] != "0" {
		t.Fatalf("演练秒拍视图 = %v", view)
	}
	*frames = nil
	s.teamFacultyStep(pl, base.Add(13*time.Second))
	if view := teamView49(t, *frames); view["CurState"] != "4" || view["PlayName"] != "" {
		t.Fatalf("轮间收尾视图 = %v", view)
	}
	*frames = nil
	s.teamFacultyStep(pl, base.Add(15*time.Second))
	if view := teamView49(t, *frames); view["CurTurn"] != "1" || view["CurState"] != "2" {
		t.Fatalf("轮次推进视图 = %v", view)
	}
	if pl.teamFac == nil || pl.teamFac.round != 2 {
		t.Fatalf("第 2 轮运行态 = %+v", pl.teamFac)
	}

	// 第 2 轮：+18 秒进演练，+19 秒出 QTE（官服第 2 轮 1 键 5000ms），答对 → 得分、修为转化 2277。
	*frames = nil
	s.teamFacultyStep(pl, base.Add(18*time.Second))
	s.teamFacultyStep(pl, base.Add(19*time.Second))
	qte = teamCustom(t, *frames, 472)
	if len(qte) != 1 || len(qte[0][4].text) != 1 || qte[0][3].i32 != 5000 {
		t.Fatalf("第 2 轮 QTE = %+v", qte)
	}
	s.dispatchCustom(pl, customMsg(168, customInt(3), customInt(3), customStr(base64.StdEncoding.EncodeToString([]byte(qte[0][4].text)))))
	if pl.teamFac.score != 100 || pl.roleState.Faculty != 100000-2277 || pl.roleState.NeiGong[0].Fill != 100+2277 {
		t.Fatalf("答对后: score=%d faculty=%d fill=%d", pl.teamFac.score, pl.roleState.Faculty, pl.roleState.NeiGong[0].Fill)
	}

	// 第 2 轮演练秒拍到 8（+26 秒）、收尾（+28 秒）、开第 3 轮（+30 秒）。
	for sec := 20; sec <= 26; sec++ {
		s.teamFacultyStep(pl, base.Add(time.Duration(sec)*time.Second))
	}
	s.teamFacultyStep(pl, base.Add(28*time.Second))
	s.teamFacultyStep(pl, base.Add(30*time.Second))
	if pl.teamFac == nil || pl.teamFac.round != 3 {
		t.Fatalf("第 3 轮运行态 = %+v", pl.teamFac)
	}

	// 第 3 轮（+33 秒进演练、+34 秒出 QTE：2 键 5000ms）不答：到 PoseTime 8（+41 秒）算超时
	// 失败，同答错一样收掉 QTE（QteType=0 · m472 [2,3]）；失败满 2，+45 秒收尾。
	*frames = nil
	s.teamFacultyStep(pl, base.Add(33*time.Second))
	s.teamFacultyStep(pl, base.Add(34*time.Second))
	if qte = teamCustom(t, *frames, 472); len(qte) != 1 || len(qte[0][4].text) != 2 || qte[0][3].i32 != 5000 {
		t.Fatalf("第 3 轮 QTE = %+v", qte)
	}
	*frames = nil
	for sec := 35; sec <= 41; sec++ {
		s.teamFacultyStep(pl, base.Add(time.Duration(sec)*time.Second))
	}
	if props := teamPlayerProps(t, *frames); props["QteType"] != "0" {
		t.Fatalf("超时应收掉 QteType: %v", props)
	}
	if done := teamCustom(t, *frames, 472); len(done) != 1 || done[0][1].i32 != 2 || done[0][2].i32 != 3 {
		t.Fatalf("超时应发 m472 [2,3]: %+v", done)
	}
	s.teamFacultyStep(pl, base.Add(43*time.Second))
	*frames = nil
	s.teamFacultyStep(pl, base.Add(45*time.Second))
	if view := teamView49(t, *frames); view["CurTurn"] != "3" {
		t.Fatalf("失败满 2 收尾视图 = %v", view)
	}
	checkTeamEnd(t, *frames)
	if pl.teamFac != nil {
		t.Fatal("收尾后运行态应清空")
	}

	// 退出：重开后 m991 [4]，多一帧 HasFirstQuit=1，后面是同一套收尾。
	s.dispatchCustom(pl, customMsg(991, customInt(1), customStr("xl_team_001")))
	s.dispatchCustom(pl, customMsg(991, customInt(3)))
	*frames = nil
	s.dispatchCustom(pl, customMsg(991, customInt(4)))
	if view := teamView49(t, *frames); view["HasFirstQuit"] != "1" {
		t.Fatalf("退出视图 = %v", view)
	}
	checkTeamEnd(t, (*frames)[1:])
	if pl.teamFac != nil {
		t.Fatal("退出后运行态应清空")
	}

	// 切图离场作废这一局：同一套收尾，不带 HasFirstQuit。
	s.dispatchCustom(pl, customMsg(991, customInt(1), customStr("xl_team_001")))
	s.dispatchCustom(pl, customMsg(991, customInt(3)))
	*frames = nil
	s.teamFacultyAbort(pl)
	checkTeamEnd(t, *frames)
	if pl.teamFac != nil || teamView49(t, *frames)["HasFirstQuit"] == "1" {
		t.Fatalf("切图作废: fac=%+v view=%v", pl.teamFac, teamView49(t, *frames))
	}
}

// checkTeamEnd 收尾帧族：m1 8039 → m192 31 → m207 [0] → 状态清零 ×3 → m24 41 → 0x16 删视图 49。
func checkTeamEnd(t *testing.T, frames [][]byte) {
	t.Helper()
	tail := frames[len(frames)-8:]
	if ops := opOf(tail); string(ops) != "\x1e\x1e\x1e\x10\x10\x10\x1e\x16" {
		t.Fatalf("收尾帧序 = % x", ops)
	}
	if tips := teamCustom(t, tail, 1); len(tips) != 1 || tips[0][2].text != "8039" {
		t.Fatalf("收尾首帧应为 m1 [2,8039]: %+v", tips)
	}
	if msgs := teamCustom(t, tail, 192); len(msgs) != 1 || msgs[0][1].i32 != 31 {
		t.Fatalf("收尾应为 m192 [31]: %+v", msgs)
	}
	if props := teamPlayerProps(t, tail); props["CantMove"] != "0" || props["CantParry"] != "0" || props["TeamFacultyState"] != "0" {
		t.Fatalf("收尾属性 = %v", props)
	}
}

// TestTeamFacultyQTE 表口径（官服七段 69 轮全同）。
func TestTeamFacultyQTE(t *testing.T) {
	want := [teamTotalTurn][2]int32{
		{1, 4000}, {1, 5000}, {2, 5000}, {2, 5000}, {3, 5000},
		{3, 5000}, {4, 6000}, {4, 6000}, {5, 6000}, {6, 6000},
	}
	if teamQTE != want {
		t.Fatalf("每轮 QTE = %v，want %v", teamQTE, want)
	}
	if teamRoundGain[teamTotalTurn-1] != 9308 || teamRoundGain[0] != 2277 {
		t.Fatal("每轮增量表")
	}
}
