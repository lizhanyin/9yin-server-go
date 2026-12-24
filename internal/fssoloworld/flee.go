package fssoloworld

// flee.go 遁入永夜（一期：进得去、出得来、死了能起、到点送回）。设计：docs/combat/活动玩法设计书.md §四；
// 官服依据：docs/official/新号记录4拉镖禁地遁入永夜跨服抓包定版.md §四。
//
//	C2S m414 [0] 报名（在队拒绝）→ m25 读条 3 秒 → m26 → 切进 groupscene044 → 0x0B（带 FIN_AreaNums）
//	→ 场景域计时行 → 4 秒后迷雾预告 → 就绪簇尾 m368 / 阵营 buff / m659 倒计时 → 15 秒 m659 [1]
//	→ 25 秒迷雾（换保护 buff、0x1F 挪位、m187、m250 ×2、提示）→ 每 60 秒分钟数减一 → 归零或 C2S m414 [1] 退出
//
// 场景是空的：官服的怪 / NPC / 阵营玩法由服务端脚本刷，本地没有任何配置（设计书 §4.4）。场景里的
// 复活类型 50 读 relive.ini [FleeInNightRelive]（relive.go）。各拍都是 afterReal 投回事件循环，
// 回调按「人还在这一趟」校验（fleeArm），不留定时器句柄。

import (
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	fleeSceneResource = "groupscene044"
	fleeSceneName     = "永夜城战场"
	fleeInteract      = 175 // m368 的互动号
	fleeBuffSide      = "eternanightwar_jh_side_mo"
	fleeBuffSwitch    = "eternanightwar_jh_switch_protect"
	fleeBuffLeave     = "eternanightwar_jh_leavewar"

	fleeTimerRow   = 45 * time.Second // 场景域计时行的截止：进场后约 45 秒（官服样本约 55 秒，含客户端加载）
	fleeSwitchLife = 30 * time.Second // 迷雾保护 buff：官服到期毫秒在迷雾拍后约 28 秒
	fleeLeaveLife  = 30 * time.Minute // 离场 buff：官服到期毫秒＝退出后 30 分钟
)

// 各拍的间隔（官服节拍；包级变量，测试调短）。
var (
	fleeNoticeDelay = 4 * time.Second  // 进场到「迷雾 30 秒后降临」
	fleePingDelay   = 15 * time.Second // 就绪到 m659 [1]（含义没解，照官服的节拍发）
	fleeFogDelay    = 25 * time.Second // 就绪到迷雾
	fleeMinute      = time.Minute
)

var (
	fleeRemainMinutes = rule.Int("FleeInNight", "Remain", "Minutes", 20, "倒计时初值（m659 第二个值；官服样本 20）")
	fleeOpenMask      = rule.Int("FleeInNight", "Open", "WeekdayMask", 1<<3|1<<0, "开放的星期（位 n＝周 n：周日 0、周三 3；官服 tvt_date_1020「周三、周日18:00-23:00」）")
	fleeOpenHour      = rule.Int("FleeInNight", "Open", "Hour", 18, "每天开放的起始整点")
	fleeCloseHour     = rule.Int("FleeInNight", "Open", "CloseHour", 23, "每天开放的结束整点（不含）")
	fleeBorn          = rule.Floats("FleeInNight", "Born", "Pos", []float64{1429.47, 135.06, 1418.79, 0}, "进场落点 x y z 朝向（官服样本 0x1F）")
	fleeFogPos        = rule.Floats("FleeInNight", "Fog", "Pos", []float64{1421.75, 142.51, 1301.66, 0}, "迷雾降临那一拍的 0x1F 落点（官服样本）")
)

// fleeState 一次报名 / 在场（挂 Player.flee；只在事件循环上读写）。
type fleeState struct {
	from    sceneDestination // 报名时所在的场景与位置（退出 / 归零送回）
	flowing bool             // 读条已起、还没进到场里（0x0B 发出才算进到）
	remain  int
	row     bool // 场景域计时行挂着
}

// handleFleeInNight m414：0 报名、1 退出。
func (s *Server) handleFleeInNight(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		return
	}
	op, ok := message.Values[1].ExactInt32()
	if !ok {
		return
	}
	if op == 0 {
		s.fleeSignup(pl)
	} else if op == 1 {
		s.fleeExit(pl, "flee in night quit")
	}
}

// fleeSignup 报名：在队拒绝（sys_fin_019）；不在开放时段只留痕（官服没拍到文案）；否则读条。
// 上一趟读条完了却没进去（切图失败、状态还挂着 flowing）可以重新报。
func (s *Server) fleeSignup(pl *Player) {
	if s.sceneSwitchInFlight(pl) {
		return
	}
	if st := pl.flee; st != nil && !st.flowing {
		return
	}
	if pl.team != nil {
		s.teamTip(pl, 1, "sys_fin_019")
		return
	}
	if pl.cloneInst != nil {
		// 副本 / 家园实例里报名：送回的是实例的场景配置，回去会落进一个没有实例的副本地图——不受理。
		s.trace("flee in night: %s 在副本实例里不受理 client=%d", pl.Name, pl.Conn1)
		return
	}
	dest, ok := resolveSceneDestination(fleeSceneResource)
	if !pl.haveRoleState || !ok {
		s.trace("flee in night: 场景 %s 解析不出目的地", fleeSceneResource)
		return
	}
	if !fleeOpen(time.Now()) {
		s.trace("flee in night: 不在开放时段 client=%d", pl.Conn1)
		return
	}
	st := &fleeState{from: sceneDestination{Config: pl.roleState.Scene, Resource: pl.roleState.Resource,
		Position: pl.roleState.Position}, flowing: true}
	pl.flee = st
	s.activityOne(pl)(entergen.CustomMessageFrame(entergen.ServerCustomBeginCurse,
		entergen.CustomInt(3000), entergen.CustomString("flow_prepare"), entergen.CustomString("FleeInNightFlow")))
	s.afterReal(cloneFlowDuration, func() { s.onEventLoop(func() { s.fleeEnterNow(pl, st, dest) }) })
}

// fleeEnterNow 读条到点：m26 → 切图（同 cloneentry.go 进本那条路的形）。
func (s *Server) fleeEnterNow(pl *Player, st *fleeState, dest sceneDestination) {
	if pl.flee != st || !st.flowing {
		return // 已被别的切图 / 下线摘除
	}
	s.activityOne(pl)(entergen.CustomMessageFrame(entergen.ServerCustomEndCurse))
	if err := s.transferPlayer(pl, dest, "flee in night"); err != nil {
		pl.flee = nil
		s.trace("flee in night: 进场失败 client=%d: %v", pl.Conn1, err)
	}
}

// fleeStart 进了永夜城战场（transferPlayer 发完 0x0B 调）：场景域计时行与迷雾预告。
// 官服样本里计时行的截止是进场后约 55 秒、Timer 列是 300，含义没解，照样本的数发。
func (s *Server) fleeStart(pl *Player, dest sceneDestination) {
	st := pl.flee
	if st == nil || !strings.EqualFold(dest.Resource, fleeSceneResource) {
		return
	}
	st.flowing = false
	s.activityOne(pl)(entergen.TimeLimitRowTextFrame("limit_time_fin_001", "sys_limit_time_fin_001", 300, 1,
		time.Now().Add(fleeTimerRow)))
	st.row = true
	s.fleeArm(pl, st, fleeNoticeDelay, func() { s.fleeNotice(pl) })
}

// fleeNotice 迷雾预告「迷雾 30 秒后降临」（官服进场后 4.2 秒）。
func (s *Server) fleeNotice(pl *Player) {
	s.teamTip(pl, 1, "sys_fin_003")
}

// fleePing m659 [1]（官服就绪后 15 秒；含义没解）。
func (s *Server) fleePing(pl *Player) {
	s.activityOne(pl)(entergen.FleeInNightPingFrame())
}

// fleeEnterTail 就绪簇尾（官服 12174.528）：m368 → 阵营 buff → m659 倒计时 → 起各拍。
func (s *Server) fleeEnterTail(pl *Player) {
	st := pl.flee
	if st == nil || st.flowing || !strings.EqualFold(pl.roleState.Resource, fleeSceneResource) {
		return
	}
	st.remain = fleeRemainMinutes
	s.activityProp(pl, "InteractStatus", entergen.Int64Value(fleeInteract))
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(5), entergen.CustomInt(fleeInteract), entergen.CustomInt(1)))
	s.fleeSideBuff(pl, time.Duration(st.remain+1)*fleeMinute)
	s.activityOne(pl)(entergen.FleeInNightStateFrame(int32(st.remain)))
	s.fleeArm(pl, st, fleePingDelay, func() { s.fleePing(pl) })
	s.fleeArm(pl, st, fleeFogDelay, func() { s.fleeFog(pl, st) })
	s.fleeArm(pl, st, fleeMinute, func() { s.fleeMinuteTick(pl, st) })
}

// fleeArm 这一趟在场期间的延时拍：人已不在这一趟（退出 / 换场景 / 下线）就空转。
func (s *Server) fleeArm(pl *Player, st *fleeState, d time.Duration, run func()) {
	s.afterReal(d, func() {
		s.onEventLoop(func() {
			if pl.flee == st {
				run()
			}
		})
	})
}

// fleeSideBuff 阵营 buff：挂不出官服那种到期 0 的持久档，时长给到离场，离场时摘。
func (s *Server) fleeSideBuff(pl *Player, life time.Duration) {
	s.sendFrames(pl, s.qgAddBuffFrames(pl, fleeBuffSide, int(life/time.Millisecond), 1))
}

// fleeFog 迷雾降临那一拍（官服 12199.739）。阵营玩法没拍到，只发这一拍的帧。
func (s *Server) fleeFog(pl *Player, st *fleeState) {
	s.activityOne(pl)(entergen.FleeInNightStateFrame(int32(st.remain)))
	s.sendFrames(pl, s.qgAddBuffFrames(pl, fleeBuffSwitch, int(fleeSwitchLife/time.Millisecond), 1))
	s.sendFrames(pl, s.qgRemoveBuffFrames(pl, fleeBuffSide))
	s.fleeSideBuff(pl, time.Duration(st.remain)*fleeMinute)
	s.activityOne(pl)(entergen.CustomMessageFrame(serverCustomGoto, playerValue(pl), entergen.CustomString("FleeInNightLoading")))
	if len(fleeFogPos) == 4 {
		pos := [4]float64{fleeFogPos[0], fleeFogPos[1], fleeFogPos[2], fleeFogPos[3]}
		pl.roleState.Position = pos
		id := pl.wireIdent()
		s.sendToClient(pl, entergen.LocationFrame(id.objectID, id.ownerID, float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3])))
	}
	s.activityOne(pl)(entergen.TimeLimitShowFrame())
	s.activityOne(pl)(entergen.TimeLimitShowFrame())
	s.teamTip(pl, 1, "sys_fin_004")
}

// fleeMinuteTick 每分钟（官服 12234.534）：提示、分钟数减一；减到 0 送回来源场景。
func (s *Server) fleeMinuteTick(pl *Player, st *fleeState) {
	s.teamTip(pl, 1, "sys_fin_025")
	st.remain--
	if st.remain <= 0 {
		s.fleeExit(pl, "flee in night over")
		return
	}
	s.activityOne(pl)(entergen.FleeInNightStateFrame(int32(st.remain)))
	s.fleeArm(pl, st, fleeMinute, func() { s.fleeMinuteTick(pl, st) })
}

// fleeExit 退出（m414 [1]）或倒计时归零（官服 12338.9）：摘阵营 buff、挂离场 buff、撤计时行，送回。
func (s *Server) fleeExit(pl *Player, source string) {
	st := pl.flee
	if st == nil || st.flowing || !strings.EqualFold(pl.roleState.Resource, fleeSceneResource) {
		return
	}
	pl.flee = nil
	s.sendFrames(pl, s.qgRemoveBuffFrames(pl, fleeBuffSide))
	s.sendFrames(pl, s.qgAddBuffFrames(pl, fleeBuffLeave, int(fleeLeaveLife/time.Millisecond), 1))
	s.activityOne(pl)(entergen.CustomMessageFrame(368, entergen.CustomInt(5), entergen.CustomInt(fleeInteract), entergen.CustomInt(0)))
	if st.row {
		s.sendToClient(pl, entergen.CloneTimeLimitRowDelFrame())
	}
	if err := s.transferPlayer(pl, st.from, source); err != nil {
		s.trace("flee in night: 送回失败 client=%d: %v", pl.Conn1, err)
	}
}

// fleeLeave 被别的切图带离（transferPlayer 调，此时 roleState 已指向目的地）：这一趟自己的
// 进场不算；读条在途、被别的目的地带走的作废；在场的（flowing 已在 fleeStart 里落成 false）
// 停拍、摘阵营 buff（其余帧不发，0x0C 清场）。
func (s *Server) fleeLeave(pl *Player, dest sceneDestination) {
	st := pl.flee
	if st == nil || (st.flowing && strings.EqualFold(dest.Resource, fleeSceneResource)) {
		return
	}
	pl.flee = nil
	if !st.flowing {
		s.sendFrames(pl, s.qgRemoveBuffFrames(pl, fleeBuffSide))
	}
}

// fleeDrop 下线：这一趟作废（到点回调见 pl.flee 不是它就空转）。
func (s *Server) fleeDrop(pl *Player) {
	pl.flee = nil
}

// fleeOpen 现在是不是开放时段（服务器本地时间）。
func fleeOpen(now time.Time) bool {
	return fleeOpenMask&(1<<int(now.Weekday())) != 0 && now.Hour() >= fleeOpenHour && now.Hour() < fleeCloseHour
}
