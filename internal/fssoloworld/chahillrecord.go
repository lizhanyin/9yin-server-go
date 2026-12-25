package fssoloworld

// chahillrecord.go 龙门客栈的成绩、星数奖与 GM 入口（流程在 chahill.go）。
//
//	成绩表 每种模式一张（ChaHillHistoryRec / 1 / 2：[层, 星, 用时秒]），一行一层，星高者优先、同星取用时短
//	星数奖 每种模式一张（ChaHillStarPrizeRec / 1 / 2：[门槛星数, 已发]），档位取 chahill.ini 的 star_prize*，
//	       第一次进这种模式时建齐——官服样本第一次进周期模式时九档全在、全未发。累计星过档就发信
//	       （固定 / 周期模式按各层最好成绩的星数之和，无限模式按每层实得星的累计）

import (
	"fmt"
	"net"
	"strconv"

	"github.com/lizhanyin/9yin-server-go/internal/chahilldata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// chahillRecord 一层的最好成绩落档并推行：已有这一层的行就逐格改（行号不变），否则加行。
func (s *Server) chahillRecord(pl *Player, mode, floor int, stars int32, seconds int) {
	hist := chaHillHistory(&pl.roleState, mode)
	best := rolestate.ChaHillFloor{Level: int32(floor), Stars: stars, Seconds: int32(seconds)}
	for row := range *hist {
		if (*hist)[row].Level != best.Level {
			continue
		}
		if stars > (*hist)[row].Stars || (stars == (*hist)[row].Stars && seconds < int((*hist)[row].Seconds)) {
			(*hist)[row] = best
			id := pl.wireIdent()
			s.activityOne(pl)(entergen.RecordGridTargetFrame(0, id.objectID, id.ownerID, entergen.ChaHillHistoryRecord(mode),
				uint16(row), entergen.GridByte(1, byte(stars)), entergen.GridInt(2, uint32(seconds))))
		}
		return
	}
	*hist = append(*hist, best)
	s.activityOne(pl)(entergen.ChaHillHistoryRowFrame(pl.entergenIdentity(), mode, uint16(len(*hist)-1), best))
}

// chahillPrizes 星数奖：累计星过档就发——信寄出去了才置已发、推第 2 列。
func (s *Server) chahillPrizes(pl *Player, mode int) {
	data, st := s.chahillDataOf(), &pl.roleState
	stars := chaHillStars(st, mode, data)
	if data == nil {
		return
	}
	// 三种模式各算各的：无限模式按每层实得星的累计，固定 / 周期模式按各层最好成绩的星数之和。
	total := int32(0)
	if mode == 2 {
		total = st.ChaHillRunStars
	} else if mode < len(st.ChaHillHistory) {
		for _, f := range st.ChaHillHistory[mode] {
			total += f.Stars
		}
	}
	id := pl.wireIdent()
	for row := range stars {
		if stars[row].Claimed || total < stars[row].Stars || row >= len(data.Config.Prizes[mode]) {
			continue
		}
		// 没寄出去（邮箱满 / 模板不在表里）就不标已发：下一次过层再试，奖不会凭空没了。
		if !s.postReward(pl, data.Config.Prizes[mode][row].Mail, "chahill") {
			continue
		}
		stars[row].Claimed = true
		s.activityOne(pl)(entergen.RecordGridTargetFrame(0, id.objectID, id.ownerID, entergen.ChaHillStarPrizeRecord(mode),
			uint16(row), entergen.GridByte(1, 1)))
	}
}

// chaHillHistory 某种模式的各层成绩（没有就建空表）。返回的指针指向存档里的那一片，改它就是落档。
func chaHillHistory(st *rolestate.RoleState, mode int) *[]rolestate.ChaHillFloor {
	for len(st.ChaHillHistory) <= mode {
		st.ChaHillHistory = append(st.ChaHillHistory, nil)
	}
	return &st.ChaHillHistory[mode]
}

// chaHillStars 某种模式的星数奖档（没有就按 chahill.ini 的 star_prize* 建齐）。
func chaHillStars(st *rolestate.RoleState, mode int, data *chahilldata.Data) []rolestate.ChaHillStar {
	for len(st.ChaHillStars) <= mode {
		st.ChaHillStars = append(st.ChaHillStars, nil)
	}
	if len(st.ChaHillStars[mode]) == 0 && data != nil {
		for _, p := range data.Config.Prizes[mode] {
			st.ChaHillStars[mode] = append(st.ChaHillStars[mode], rolestate.ChaHillStar{Stars: p.Stars})
		}
	}
	return st.ChaHillStars[mode]
}

// gmChahillCommand gm chahill <who> <模式 0|1|2> [层]：不等客户端的选层界面，直接读条进虚无之境。
func (s *Server) gmChahillCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm chahill <who> <模式 0|1|2> [层]\r"
	if pl == nil || !pl.haveRoleState || len(fields) < 4 {
		fmt.Fprint(nc, usage)
		return
	}
	mode, err := strconv.Atoi(fields[2])
	if err != nil {
		fmt.Fprint(nc, usage)
		return
	}
	floor := 1
	if len(fields) >= 5 {
		if n, ferr := strconv.Atoi(fields[3]); ferr == nil {
			floor = n
		}
	}
	s.chahillEnter(pl, mode, floor)
	fmt.Fprintf(nc, ">gm chahill: %s 模式 %d 第 %d 层（读条 3 秒后进虚无之境；没反应见 world 日志）\r", who, mode, floor)
}
