package fssoloworld

// companionteam.go 江湖伙伴的队伍面（参考服 cmd/protocol-probe/team_session.go 的口径；帧形
// 按官服双开包的「后来者入队」，走 team.go teamJoinPush）：
//
//	445 邀请   [445, 宽串 名字]：名字与伙伴档案完全相等（team.go 分来的）、且伙伴就在邀请人
//	           这个场景 → 没队先建队（team.go 的建队簇）→ 伙伴立即入队占末行，没有确认弹窗
//	           （官服真人邀请是 m29 弹窗＋m101 应答）。同图进队不自动跟随。
//	311 踢出   [311, 宽串 名字]：队长发、名字是伙伴 → 离队、队保留（m396 [3] → 行删 → 人数）。
//	           伙伴留在原地。gm companion home 同一条离队簇，再回回程点。
//	312 / 444  整队清（team.go）；伙伴回回程点。
//	带队换图   队长切图：伙伴搬过去落在身后并开始跟随（参考服：跟随只从这里或 GM 开始），
//	           队伍保留，新场景重入时整份队伍态重推（team.go teamReentryPush）。
//	下线 / 转让 队长下线队里没别人＝队自散，伙伴回回程点；队里还有别人则队链接跟到新队长。

import (
	"fmt"
	"net"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

func (c *companionEntity) hpPct() int { return pct(c.hp, c.profile.Combat.MaxHP) }
func (c *companionEntity) mpPct() int { return pct(c.mp, c.profile.Combat.MaxMP) }

func pct(cur int32, max int) int {
	if max <= 0 {
		return 100
	}
	return int(cur) * 100 / max
}

// companionKick 起心跳（已在跳就不重复挂）。
func (s *Server) companionKick(c *companionEntity) {
	if !c.pulseOn {
		c.pulseOn = true
		s.after(companionStep, s.companionPulse)
	}
}

// companionStatusValues 伙伴的队员状态七值（坐标 / 血蓝怒百分比 / buff 串）。
func companionStatusValues(c *companionEntity) (x, z float32, hp, mp int, sp float32, buffs string) {
	return float32(c.pos[0]), float32(c.pos[2]), c.hpPct(), c.mpPct(), 0, ""
}

// companionInvite C2S 445，名字已对上伙伴：伙伴就在这个场景、没被别的队占着 → 没队先建队
// （team.go 的建队簇）→ 伙伴挂进队里（独占）占末行。
func (s *Server) companionInvite(pl *Player) {
	c := s.companionOf()
	if c == nil || !c.inScene(playerScene(pl)) {
		s.trace("team invite reject: 伙伴不在 client=%d 的场景里", pl.Conn1)
		return
	}
	// 先判后建队：伙伴在别人队里时不能凭空给邀请人多出一支队。
	if c.team != nil && c.team != pl {
		s.trace("companion: 已在 %s 的队里，不进 %s 的队", c.team.Name, pl.Name)
		return
	}
	t := pl.team
	if t != nil && t.captain != pl {
		s.teamTip(pl, 2, "7304") // 只有队长，才能发出邀请他人加入队伍
		return
	}
	if t == nil {
		t = s.teamNew(pl)
		s.teamFormPush(t, pl)
	} else if t.companion {
		return // 已在这支队里：重复 445 不重推
	}
	t.companion, c.team = true, pl
	t.sent = append(t.sent, entergen.TeamStatus{})
	s.companionKick(c)
	s.teamJoinPush(t, len(t.members))
	s.trace("companion: %s 入队 team=%d client=%d", c.profile.Name, t.id, pl.Conn1)
}

// companionDetach 伙伴离队、队保留（311 与「回回程点」共用）：行删 → m396 [3, 名] → 人数，队标
// 摘掉。队没了的那条路（teamDestroy）不走这里——它只摘链接（companionReleaseTeam）。
// 是它带着走的就停跟随（参考服 RemoveCompanion 删巡游）；跟着队换过图的送回回程点，
// 不撂在别人的图里（之后别处的 445 请不到它）。
func (s *Server) companionDetach(pl *Player) {
	c, t := s.companion, pl.team
	if c == nil || t == nil || !t.companion {
		return
	}
	last := t.rows() - 1
	t.companion, c.team = false, nil
	t.sent = t.sent[:last]
	s.teamRowDrop(t, last, last, c.profile.Name)
	s.trace("companion: %s 离队 team=%d client=%d", c.profile.Name, t.id, pl.Conn1)
	if c.leader != pl {
		return
	}
	s.companionStopFollow(c)
	if !c.inScene(c.home) {
		s.companionTransfer(c, c.home, c.homePos)
	}
}

// companionFollowCaptain 带队换图：伙伴在 pl 的队里 → 搬到 pl 现在的场景、落在身后、开始
// 跟随。切图重入的 teamReentryPush 先调它，再推整份队伍态。
func (s *Server) companionFollowCaptain(pl *Player) {
	c := s.companionOf()
	if c == nil || c.team != pl {
		return
	}
	scene := playerScene(pl)
	if scene == "" || c.inScene(scene) && c.status == companionFollowing {
		return
	}
	s.companionTransfer(c, scene, companionBehind(pl, companionDropBehind))
	c.leader, c.status = pl, companionFollowing
	s.companionKick(c)
	s.trace("companion: 带队换图 → %s，开始跟随 client=%d", scene, pl.Conn1)
}

// companionReleaseTeam 队伍没了（解散 / 退队 / 下线）：在队里的伙伴回回程点。
func (s *Server) companionReleaseTeam(pl *Player) {
	c := s.companion
	if c == nil || c.team != pl {
		return
	}
	c.team = nil
	s.companionSendHome(c)
}

// ---- GM ----

// gmCompanionCommand gm companion <who> [status | follow | stop | home]：读数、带它走、
// 停跟随、送回回程点。
func (s *Server) gmCompanionCommand(nc net.Conn, pl *Player, who string, fields []string) {
	c := s.companionOf()
	if c == nil {
		fmt.Fprintf(nc, ">gm companion: 伙伴缺席（档案场景解析不出；NINEYIN_COMPANION 可指一份 bots.json）\r")
		return
	}
	usage := ">usage: gm companion " + who + " [status | follow | stop | home]\r"
	if len(fields) >= 3 {
		switch fields[2] {
		case "follow":
			if !s.companionFollow(pl) {
				fmt.Fprintf(nc, ">gm companion: 伙伴不在 %s 的场景里（先到 %s 带它）\r", who, c.home)
				return
			}
			fmt.Fprintf(nc, ">gm companion: %s 开始跟随 %s\r", c.profile.Name, who)
		case "stop":
			s.companionStopFollow(c)
			fmt.Fprintf(nc, ">gm companion: %s 停跟随\r", c.profile.Name)
		case "home":
			s.companionSendHome(c)
			fmt.Fprintf(nc, ">gm companion: %s 回回程点\r", c.profile.Name)
		case "status":
		default:
			fmt.Fprint(nc, usage)
			return
		}
	}
	leader, team := "-", "-"
	if c.leader != nil {
		leader = c.leader.Name
	}
	if c.team != nil && c.team.team != nil {
		team = fmt.Sprintf("%s(%d)", c.team.Name, c.team.team.id)
	}
	fmt.Fprintf(nc, ">gm companion: %s 状态 %s 场景 %s 坐标 (%.1f, %.1f, %.1f) 血 %d/%d 蓝 %d/%d 队长 %s 在队 %s 观看者 %d\r",
		c.profile.Name, c.status, c.scene, c.pos[0], c.pos[1], c.pos[2], c.hp, c.profile.Combat.MaxHP,
		c.mp, c.profile.Combat.MaxMP, leader, team, len(c.watchers))
}
