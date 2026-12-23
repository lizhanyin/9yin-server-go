package fssoloworld

// teamfaculty.go 团练（C2S 991 TEAM_FACULTY）：新号三包记录2 七段 69 轮全帧序定版
//（docs/official/新号三包…定版 §2.1）。单人可开（抓包就是队长兼队员）。
//
//	[1,"xl_team_001"] 开练 → BufferInfo6 · 0x15 建视图 49 · TeamFacultyState=1 ·
//	    LogicState=0 · CantMove=1 · CantParry=1 · State=interact134 · m192 10 ·
//	    m192 30,x,y,z · 视图 LeaderName · CurState=1 · m192 1 · m1 [2,"8037"]
//	[3] 准备 → BufferInfo6="" · State=xl_ng_state_14 · 视图 ReadyName · m192 11 ·
//	    CurState=2 · m24 41 xl_team_zb01 · m24 40 xl_team_zb02 · m192 2 · m207 [1,"clone015_fight"]
//	+3s  CurState=3 · State=xl_test_04 · PlayName · ReadyName="" · m192 12 · ReadyName · m192 11 · m192 3,10
//	+1s  PoseTime=1 · QteType=3 · m472 [1,3,时长,键序,-1]            ← QTE，键数 / 时长见 teamQTE 表
//	C2S m168 [3,3,base64(键序)] 答对 → QteType=0 · m472 [2,3] · QueuePoint ·
//	    MaxQueue · PoseResult=1 · m24 40 xl_team_succeed · m192 40 · 修为转化
//	    （Faculty −增量、主修炼位修炼度 +增量，与单修同口径）· m192 50 · m1 [1,"8031",书,增量,…] ·
//	    PoseScore=100 · TotalScore
//	每秒 PoseTime=2…8，到 8 归 0、PoseResult=0
//	+2s  PlayName="" · m192 13 · CurState=4 · State="" · m192 5 · m24 40 xl_team_zb01
//	+2s  CurTurn=n · CurState=2 · m24 41 · m24 40 zb02 · m192 2             ← 下一轮
//	十轮后 / 失败满 2 / [4] 退出 →（退出多一帧 HasFirstQuit=1）m1 [2,"8039"] · m192 31 ·
//	    m207 [0,""] · TeamFacultyState=0 · CantMove=0 · CantParry=0 · m24 41 xl_team_zb01 · 0x16 删视图 49
//
// shortcut: 每轮增量用高档表（段1–3 的十轮），没做每日加成到顶后的降档（段5–7
// 的低档）与活跃度结算；QTE 答错 / 到 PoseTime 8 仍未答计失败（官服 69 轮全对，
// 失败帧序没样本，失败只收 QteType、不计分）。要官服同款数值时再按 team.tsv 补。

import (
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

const (
	clientCustomTeamFaculty int32  = 991 // [991, sub, …]
	clientCustomQTEAnswer   int32  = 168 // [168, 3, 3, base64(键序)]
	teamFacultyViewport     uint16 = 49
	teamTaolu                      = "xl_team_001" // 套路团练
	teamTotalTurn           int32  = 10
	teamTotalFail           int32  = 2
	teamPoseSeconds         int32  = 8
	teamBookGainRatio       int32  = 75 // m192 50 第 3 参（官服恒 75）
	teamTurnValue           int32  = 5500000
	teamQTEKeys                    = "WASDJK"
)

// teamRoundGain 每轮修为转化增量（官服段1–3：每级两轮、级差 1406）。
var teamRoundGain = [teamTotalTurn]int32{2277, 2277, 3683, 3683, 5089, 5089, 6495, 6495, 7902, 9308}

// teamQTE 每轮 QTE 的键数与毫秒数（官服七段 69 轮全同：键数 1,1,2,2,3,3,4,4,5,6；
// 第 1 轮 4000ms、2–6 轮 5000ms、7–10 轮 6000ms）。下标＝轮次−1。
var teamQTE = [teamTotalTurn][2]int32{
	{1, 4000}, {1, 5000}, {2, 5000}, {2, 5000}, {3, 5000},
	{3, 5000}, {4, 6000}, {4, 6000}, {5, 6000}, {6, 6000},
}

// teamPractice 团练运行态（Player.teamFac，teamFacMu 保护；不落档，掉线即结束）。
type teamPractice struct {
	phase    string    // open 等待准备 / armed 已准备 / qte 待出题 / pose 演练中 / rest 轮间收尾 / turn 待开下一轮
	round    int32     // 当前第几轮（1 起）
	turn     int32     // CurTurn：已完成轮数
	fail     int32     // QTE 失败轮数
	score    int32     // TotalScore
	poseTime int32     // 视图 PoseTime
	qte      string    // 本轮 QTE 键序（空＝本轮 QTE 已答 / 已过）
	next     time.Time // 下一拍
}

// handleTeamFaculty C2S 991：[1,套路] 开练 / [3] 准备 / [4] 退出。
func (s *Server) handleTeamFaculty(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomTeamFaculty) || len(message.Values) < 2 {
		return
	}
	sub, ok := exactCustomInt(message.Values[1])
	if !ok {
		s.trace("team faculty: 991 需要整型子令 client=%d", pl.Conn1)
		return
	}
	switch sub {
	case 1:
		taolu, _ := customStringAt(message, 2)
		s.teamFacultyStart(pl, taolu)
	case 3:
		s.teamFacultyReady(pl)
	case 4:
		s.teamFacultyQuit(pl)
	default:
		s.trace("team faculty: 未接子令 %d client=%d", sub, pl.Conn1)
	}
}

// handleQTEAnswer C2S 168 [3,3,base64(键序)]：对上本轮 QTE 即得分并修为转化。
func (s *Server) handleQTEAnswer(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 4 {
		return
	}
	answer, err := base64.StdEncoding.DecodeString(strings.TrimSpace(message.Values[3].Text))
	if err != nil {
		return
	}
	s.teamFacultyAnswer(pl, strings.ToUpper(string(answer)))
}

// ---- 帧 ----

func teamPropIdx(name string) uint16 { return clientdata.MustPlayerProperty(name).Index }

// sendTeamView 视图 49 属性帧（官服一帧一属性）。
func (s *Server) sendTeamView(pl *Player, name string, value entergen.PropertyValue) {
	if frame, err := entergen.ViewPropertyFrame(teamFacultyViewport, []entergen.ViewProperty{{Index: teamPropIdx(name), Value: value}}); err == nil {
		s.sendToClient(pl, frame)
	}
}

func (s *Server) sendTeamProp(pl *Player, name string, value entergen.PropertyValue) {
	if frame, err := playerPropertyFrame(pl, entergen.NamedProperty(name, value)); err == nil {
		s.sendToClient(pl, frame)
	}
}

func (s *Server) sendTeam192(pl *Player, args ...entergen.CustomValue) {
	s.sendTeamCustom(pl, 192, args...)
}

func (s *Server) sendTeamCustom(pl *Player, id int32, args ...entergen.CustomValue) {
	if frame, err := entergen.CustomMessageFrame(id, args...); err == nil {
		s.sendToClient(pl, frame)
	}
}

// sendTeamAction m24 [玩家对象, 动作码, 动作名]。
func (s *Server) sendTeamAction(pl *Player, code int32, anim string) {
	s.sendTeamCustom(pl, 24, playerValue(pl), entergen.CustomInt(code), entergen.CustomString(anim))
}

// sendTeamTip m1 [2,文案键]。
func (s *Server) sendTeamTip(pl *Player, key string) {
	s.sendTeamCustom(pl, 1, entergen.CustomInt(2), entergen.CustomString(key))
}

// ---- 受理 ----

func (s *Server) teamFacultyStart(pl *Player, taolu string) {
	pl.teamFacMu.Lock()
	defer pl.teamFacMu.Unlock()
	if pl.teamFac != nil {
		s.trace("team faculty: 已在团练中 client=%d", pl.Conn1)
		return
	}
	if taolu != teamTaolu {
		// 官服对 xl_thd_001 的拒绝文案（已学过九宫八卦阵的第一轩弟子才可开启）。
		s.sendFacultyNotice(pl, "11242")
		return
	}
	pl.teamFac = &teamPractice{phase: "open"}
	id := pl.wireIdent()
	pos := pl.roleState.Position
	s.sendTeamProp(pl, "BufferInfo6", entergen.StringValue(fmt.Sprintf("180F,%X,%X,0,0,0", id.objectID, id.ownerID)))
	if frame, err := entergen.CreateViewFrame(teamFacultyViewport, 1, []entergen.ViewProperty{
		{Index: teamPropIdx("TaoLuID"), Value: entergen.StringValue(teamTaolu)},
		{Index: teamPropIdx("TotalTurn"), Value: entergen.Int32Value(teamTotalTurn)},
		{Index: teamPropIdx("TotalFailCounts"), Value: entergen.Int32Value(teamTotalFail)},
	}); err == nil {
		s.sendToClient(pl, frame)
	}
	s.sendTeamProp(pl, "TeamFacultyState", entergen.Int32Value(1))
	s.sendTeamProp(pl, "LogicState", entergen.ByteValue(0))
	s.sendTeamProp(pl, "CantMove", entergen.ByteValue(1))
	s.sendTeamProp(pl, "CantParry", entergen.Int32Value(1))
	s.sendTeamProp(pl, "State", entergen.StringValue("interact134"))
	s.sendTeam192(pl, entergen.CustomInt(10))
	s.sendTeam192(pl, entergen.CustomInt(30), entergen.CustomFloat32(float32(pos[0])),
		entergen.CustomFloat32(float32(pos[1])), entergen.CustomFloat32(float32(pos[2])))
	s.sendTeamView(pl, "LeaderName", entergen.WideValue(pl.Name))
	s.sendTeamView(pl, "CurState", entergen.Int32Value(1))
	s.sendTeam192(pl, entergen.CustomInt(1))
	s.sendTeamTip(pl, "8037") // 团练开启，等待玩家加入
	s.trace("team faculty: %s 开练 client=%d", teamTaolu, pl.Conn1)
}

func (s *Server) teamFacultyReady(pl *Player) {
	pl.teamFacMu.Lock()
	defer pl.teamFacMu.Unlock()
	pr := pl.teamFac
	if pr == nil || pr.phase != "open" {
		return
	}
	pr.phase, pr.round, pr.next = "armed", 1, time.Now().Add(3*time.Second)
	s.sendTeamProp(pl, "BufferInfo6", entergen.StringValue(""))
	s.sendTeamProp(pl, "State", entergen.StringValue("xl_ng_state_14"))
	s.sendTeamView(pl, "ReadyName", entergen.WideValue(pl.Name))
	s.sendTeam192(pl, entergen.CustomInt(11))
	s.sendTeamView(pl, "CurState", entergen.Int32Value(2))
	s.sendTeamAction(pl, 41, "xl_team_zb01")
	s.sendTeamAction(pl, 40, "xl_team_zb02")
	s.sendTeam192(pl, entergen.CustomInt(2))
	s.sendTeamCustom(pl, 207, entergen.CustomInt(1), entergen.CustomString("clone015_fight"))
}

func (s *Server) teamFacultyQuit(pl *Player) {
	pl.teamFacMu.Lock()
	defer pl.teamFacMu.Unlock()
	if pr := pl.teamFac; pr != nil && pr.phase != "open" {
		s.sendTeamView(pl, "HasFirstQuit", entergen.Int32Value(1))
	}
	s.teamFacultyEnd(pl, 0)
}

// teamFacultyAbort 切图离场：这一局作废（视图 49 随 0x0C 被客户端拆掉、玩家属性
// 随重物化重发，留着运行态节拍会往不存在的视图发帧；收尾要在 0x0C 之前，
// sceneswitch.go transferPlayer）。
func (s *Server) teamFacultyAbort(pl *Player) {
	pl.teamFacMu.Lock()
	defer pl.teamFacMu.Unlock()
	s.teamFacultyEnd(pl, 0)
}

// teamFacultyEnd 收尾帧族并清运行态（调用方持 teamFacMu）。finalTurn>0 是打满轮数
// 自然结束，先补一帧 CurTurn（官服 +194.68：CurTurn=10 → 8039）。
func (s *Server) teamFacultyEnd(pl *Player, finalTurn int32) {
	if pl.teamFac == nil {
		return
	}
	pl.teamFac = nil
	if finalTurn > 0 {
		s.sendTeamView(pl, "CurTurn", entergen.Int32Value(finalTurn))
	}
	s.sendTeamTip(pl, "8039") // 团队修炼结束
	s.sendTeam192(pl, entergen.CustomInt(31))
	s.sendTeamCustom(pl, 207, entergen.CustomInt(0), entergen.CustomString(""))
	s.sendTeamProp(pl, "TeamFacultyState", entergen.Int32Value(0))
	s.sendTeamProp(pl, "CantMove", entergen.ByteValue(0))
	s.sendTeamProp(pl, "CantParry", entergen.Int32Value(0))
	s.sendTeamAction(pl, 41, "xl_team_zb01")
	s.sendToClient(pl, entergen.DeleteViewFrame(teamFacultyViewport))
}

// teamFacultyAnswer QTE 应答：对上得分、修为转化；对不上计失败。本轮 QTE 已结束则忽略。
func (s *Server) teamFacultyAnswer(pl *Player, answer string) {
	pl.teamFacMu.Lock()
	defer pl.teamFacMu.Unlock()
	pr := pl.teamFac
	if pr == nil || pr.qte == "" {
		return
	}
	qte := pr.qte
	pr.qte = ""
	s.teamQTEClose(pl)
	if answer != qte {
		pr.fail++
		s.trace("team faculty: QTE 答 %q 应 %q（第 %d 轮）client=%d", answer, qte, pr.round, pl.Conn1)
		return
	}
	s.sendTeamView(pl, "QueuePoint", entergen.Int32Value(pr.round))
	s.sendTeamView(pl, "MaxQueue", entergen.Int32Value(pr.round))
	s.sendTeamView(pl, "PoseResult", entergen.Int32Value(1))
	s.sendTeamAction(pl, 40, "xl_team_succeed")
	s.sendTeam192(pl, entergen.CustomInt(40))
	gain := teamRoundGain[pr.round-1]
	book, fill := s.teamFacultyGain(pl, gain)
	s.sendTeam192(pl, entergen.CustomInt(50), entergen.CustomString(book), entergen.CustomInt(teamBookGainRatio),
		entergen.CustomInt(fill), entergen.CustomInt(gain), entergen.CustomInt(teamTurnValue))
	s.sendFacultyNotice(pl, "8031", entergen.CustomString(book), entergen.CustomInt(gain),
		entergen.CustomInt(0), entergen.CustomInt(0))
	s.sendTeamTip(pl, "81172") // 套路团练界面没有可修炼的招式！（官服每轮都发）
	s.sendTeamView(pl, "PoseScore", entergen.Int32Value(100))
	pr.score += 100
	s.sendTeamView(pl, "TotalScore", entergen.Int32Value(pr.score))
}

// teamFacultyGain 修为转化：修为 −gain、主修炼位修炼度 +gain（与单修整分钟结算同
// 口径），返回（武学名，转化后的修炼度）；到层顶走 facultyCapped 的升级簇。没有
// 可修炼的主修炼位 / 修为不够就不动账。
func (s *Server) teamFacultyGain(pl *Player, gain int32) (string, int32) {
	st := &pl.roleState
	target, ok := s.facultyTargetOf(st)
	if !ok || !target.cultivatable() || st.Faculty < gain {
		return st.FacultyName, 0
	}
	st.Faculty -= gain
	facultyTargetAddFill(st, &target, int(gain))
	if target.fill >= target.total {
		s.facultyCapped(pl, target)
	} else {
		s.sendFacultyState(pl)
		s.sendFacultyRowProgress(pl, target)
		s.sendRoleSave(pl)
	}
	return st.FacultyName, int32(target.fill)
}

// teamQTEClose 收掉本轮 QTE（答错 / 到时未答同形）：QteType=0 · m472 [2,3]。
func (s *Server) teamQTEClose(pl *Player) {
	s.sendTeamProp(pl, "QteType", entergen.Int32Value(0))
	s.sendTeamCustom(pl, 472, entergen.CustomInt(2), entergen.CustomInt(3))
}

// ---- 节拍 ----

// teamFacultyTick 团练节拍（timerCheck 每秒）。
func (s *Server) teamFacultyTick(now time.Time) {
	for _, pl := range s.players.Snapshot() {
		if pl.State == PlOnline && pl.haveRoleState {
			s.teamFacultyStep(pl, now)
		}
	}
}

// teamFacultyStep 到点的那一拍推进，帧在锁内发（与消息线程的退出 / 应答互斥，
// 否则收尾帧之后还会跟上过期的轮次帧）。
func (s *Server) teamFacultyStep(pl *Player, now time.Time) {
	pl.teamFacMu.Lock()
	pr := pl.teamFac
	if pr == nil || pr.phase == "open" || now.Before(pr.next) {
		pl.teamFacMu.Unlock()
		return
	}
	var send func()
	name := pl.Name
	switch pr.phase {
	case "armed": // 准备 / 开轮后 3 秒：进入演练
		pr.phase, pr.next = "qte", now.Add(time.Second)
		round := pr.round
		send = func() {
			s.sendTeamView(pl, "CurState", entergen.Int32Value(3))
			s.sendTeamProp(pl, "State", entergen.StringValue("xl_test_04"))
			s.sendTeamView(pl, "PlayName", entergen.WideValue(name))
			s.sendTeamView(pl, "ReadyName", entergen.WideValue(""))
			if round > 1 {
				s.sendTeamView(pl, "PoseScore", entergen.Int32Value(0))
			}
			s.sendTeam192(pl, entergen.CustomInt(12))
			s.sendTeamView(pl, "ReadyName", entergen.WideValue(name))
			s.sendTeam192(pl, entergen.CustomInt(11))
			s.sendTeam192(pl, entergen.CustomInt(3), entergen.CustomInt(10))
		}
	case "qte": // 演练开始 1 秒：出 QTE
		qteSpec := teamQTE[pr.round-1]
		pr.qte = ""
		for i := int32(0); i < qteSpec[0]; i++ {
			pr.qte += string(teamQTEKeys[rand.IntN(len(teamQTEKeys))])
		}
		pr.poseTime, pr.phase, pr.next = 1, "pose", now.Add(time.Second)
		qte := pr.qte
		send = func() {
			s.sendTeamView(pl, "PoseTime", entergen.Int32Value(1))
			s.sendTeamProp(pl, "QteType", entergen.Int32Value(3))
			s.sendTeamCustom(pl, 472, entergen.CustomInt(1), entergen.CustomInt(3), entergen.CustomInt(qteSpec[1]),
				entergen.CustomString(qte), entergen.CustomInt(-1))
		}
	case "pose": // 演练中：PoseTime 每秒 +1，到 8 归 0
		pr.poseTime++
		t := pr.poseTime
		if pr.poseTime >= teamPoseSeconds {
			timedOut := pr.qte != "" // 到 8 仍未答＝失败，同答错一样收掉 QTE
			pr.qte = ""
			if timedOut {
				pr.fail++
			}
			pr.poseTime, pr.phase, pr.next = 0, "rest", now.Add(2*time.Second)
			send = func() {
				if timedOut {
					s.teamQTEClose(pl)
				}
				s.sendTeamView(pl, "PoseTime", entergen.Int32Value(teamPoseSeconds))
				s.sendTeamView(pl, "PoseTime", entergen.Int32Value(0))
				s.sendTeamView(pl, "PoseResult", entergen.Int32Value(0))
			}
		} else {
			send = func() { s.sendTeamView(pl, "PoseTime", entergen.Int32Value(t)) }
		}
	case "rest": // 本轮结束 2 秒后：收尾动作，再 2 秒开下一轮
		pr.phase, pr.next = "turn", now.Add(2*time.Second)
		send = func() {
			s.sendTeamView(pl, "PlayName", entergen.WideValue(""))
			s.sendTeam192(pl, entergen.CustomInt(13))
			s.sendTeamView(pl, "CurState", entergen.Int32Value(4))
			s.sendTeamProp(pl, "State", entergen.StringValue(""))
			s.sendTeam192(pl, entergen.CustomInt(5))
			s.sendTeamAction(pl, 40, "xl_team_zb01")
		}
	case "turn":
		pr.turn++
		if pr.turn >= teamTotalTurn || pr.fail >= teamTotalFail {
			s.teamFacultyEnd(pl, pr.turn)
			pl.teamFacMu.Unlock()
			return
		}
		pr.round++
		pr.phase, pr.next = "armed", now.Add(3*time.Second)
		turn := pr.turn
		send = func() {
			s.sendTeamView(pl, "CurTurn", entergen.Int32Value(turn))
			s.sendTeamView(pl, "CurState", entergen.Int32Value(2))
			s.sendTeamAction(pl, 41, "xl_team_zb01")
			s.sendTeamAction(pl, 40, "xl_team_zb02")
			s.sendTeam192(pl, entergen.CustomInt(2))
		}
	}
	send()
	pl.teamFacMu.Unlock()
}
