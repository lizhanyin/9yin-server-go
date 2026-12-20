package fssoloworld

// autoparry.go 自动招架（2026-12-19）。客户端设置「调节战斗的自由度」里的单选「手动招架 /
// 自动招架」：保存时调原生 fight:SetParryType(类型)，fxgamelogic 构造 TVarList(2, 类型)、
// 由 game_visual 的 CustomSend 冠上消息号——C2S m218 [218, 2, 类型]（0 手动 / 2 自动；
// 挑战包 141.885 开自动是 2 2、队伍包 A 线 710.494 手动确认是 2 0）。官服应答单属性帧
// ParryType=类型（141.925），落库存档；进场时类型非 0 再推一次（customcfg.go）。
//
// 自动招架＝服务端举架，客户端不发 m54（队伍包 B 线四段窗口内零条按压）：
//
//	触发  敌人带目标的招起手指向我的同一拍——玩家锁定技受理（队伍包 2910.581 / 2936.985 /
//	      3021.023 / 3028.076，攻方 CurSkillTarget → m284 → 我的举架簇 → … → m19）、
//	      NPC 起手（挑战包 143.494：NPC.CurSkillTarget → 我的举架簇 → m20）。范围技不触发
//	      （队伍包 3011.322–3020.170：A 的 tjj07 七拍、tjj04 一拍打在空闲的 B 身上全是闪避，
//	      紧接着 tjj01 才举架）。范围技 / 非锁定的带目标技没有官服样本，带目标的一律按锁定技办。
//	举架簇 与手动按压同形、只是不带 InManualParry=1：MoveSpeed → RunSpeedAdd → InParry=1 →
//	      ParryUpSpeedAdd → BufferInfoN 槽串 → m169(0,"BuffInParry")。被挡下的照常走招架判定。
//	持架  与手动同一个权威位、同一套持架流失（parryvalue.go）；出招松架、破架技能松架同样生效。
//	收架 四段窗口全部是被破架收的架（buf_CantParry，三段是 A 的 tjj05、一段是流失到 0）。另外
//	      玩家一走动 / 腾空就收（autoParryOnMotion）——自动招架的客户端不发 m54，不收就得架着
//	      30% 移速等到破架；官服那四段里 B 只发原地转向与静止心跳、架没掉。
//
// 不举的情形：不在自动招架、已在架中、格挡值 ≤ 0 / 身上 CantParry（与手动按压同闸）、正在
// 释放可移动的招式、出招 / 暂存冲锋 / 通道 / 受控 / 倒地 / 打坐中、走动 / 腾空 / 骑乘中。AI 玩家
// 不发 m218，不在此列。
// shortcut: 「举架后走动」「骑乘」官服都没有样本，按「移动＝不架」办，真机对照后官服若不同再改。

import (
	"encoding/binary"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

const (
	// clientCustomParryType C2S 218 招架类型 [218, 2, 类型]。
	clientCustomParryType int32 = 218
	// parryTypeAuto 自动招架（0 手动；客户端另有隐去的 1，不出现在线上）。
	parryTypeAuto int32 = 2
	// lockSkillNoticeMessage 锁定技受理簇里的 m284（skill.go planSkillCast）。
	lockSkillNoticeMessage = 284
)

// handleParryType C2S 218 [218, 2, 类型]：回推 0x10 属性 475 ParryType 同步客户端（设置窗
// 的单选读它），变了落库。非法值静默拒。
func (s *Server) handleParryType(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomParryType) {
		return
	}
	kind, ok := int32(0), false
	if len(message.Values) >= 3 {
		subtype, subtypeOK := message.Values[1].ExactInt32()
		kind, ok = message.Values[2].ExactInt32()
		ok = ok && subtypeOK && subtype == 2
	}
	if !ok || (kind != 0 && kind != parryTypeAuto) {
		s.trace("ignore unknown parry type client=%d", pl.Conn1)
		return
	}
	frame, err := playerPropertyFrame(pl, entergen.NamedProperty("ParryType", entergen.Int32Value(kind)))
	if err != nil {
		s.trace("send parry type failed client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
	if pl.roleState.ParryType != kind {
		pl.roleState.ParryType = kind
		s.sendRoleSave(pl)
	}
	s.trace("parry type set %d (%s) client=%d", kind,
		map[bool]string{true: "自动招架", false: "手动招架"}[kind == parryTypeAuto], pl.Conn1)
}

// autoParryRaiseInto 受击者开了自动招架就举架，应答簇插进帧汇第 at 帧之前（NPC 起手：官服
// 挑战包 143.494 在 NPC.CurSkillTarget 之后、m20 之前）。调用方不持 f.mu——hitNPC 是「玩家的
// combatState.mu → f.mu」的锁序，举架要拿玩家的会话锁，行为树整拍持着 f.mu，只能解锁后补。
func (s *Server) autoParryRaiseInto(pl *Player, sink *frameSink, at int) {
	frames := s.autoParryRaiseFrames(pl)
	if len(frames) == 0 {
		return
	}
	spliced := make([]combatFrame, 0, len(sink.frames)+len(frames))
	spliced = append(spliced, sink.frames[:at]...)
	for _, frame := range frames {
		spliced = append(spliced, combatFrame{data: frame, private: true})
	}
	sink.frames = append(spliced, sink.frames[at:]...)
}

// sendCastFrames 发出招受理簇。招受理了且指向别的玩家：他开了自动招架就在这一拍举架，
// 举架簇排在攻方 CurSkillTarget（及其后的 m284）之后、其余受理帧之前——攻方线路上受击者的
// InParry=1 就落在官服的位置（队伍包 3021.000：A.CurSkillTarget → m284 → B.InParry=1 →
// 蓝耗 → 0x1F → m337 → m19），受击者线上是 CurSkillTarget → 举架簇 → m19。
func (s *Server) sendCastFrames(pl *Player, cast skillCast, frames [][]byte, accepted bool) {
	victim, at := (*Player)(nil), -1
	if accepted && cast.hasTarget {
		if victim = s.playerTargetByKey(pl, cast.targetKey()); victim != nil {
			at = castRaiseAt(pl, frames)
		}
	}
	if victim == nil || at < 0 {
		s.sendFrames(pl, frames)
		return
	}
	s.sendFrames(pl, frames[:at])
	s.sendFrames(victim, s.autoParryRaiseFrames(victim)) // 受击者的 InParry=1 经本人镜像到对端，与手动按压同一条路
	s.sendFrames(pl, frames[at:])
}

// castRaiseAt 受理簇里给受击者自动举架的位置。首选攻方 CurSkillTarget 帧之后（紧跟着 m284 的
// 连它一起算）——官服每次出招都重发它；本服对同一目标连出时不重发（值变才发），这时退到
// 第一个对端收得到的出招广播帧（mirrorSelfFrame：m337 / m19 / m20，主体是攻方）之前：受击者
// 线上两种情况都是「攻方的目标帧 → 我的举架簇 → 出招广播」。都没有＝-1（不拆簇）。
func castRaiseAt(pl *Player, frames [][]byte) int {
	target := uint16(clientdata.MustPlayerProperty("CurSkillTarget").Index)
	broadcast := -1
	for i, frame := range frames {
		switch {
		case mirrorSelfFrame(pl, frame) && frame[0] == 0x10 && binary.LittleEndian.Uint16(frame[12:]) == target:
			if next := frames[i+1:]; len(next) > 0 && frameMessageID(next[0]) == lockSkillNoticeMessage {
				return i + 2
			}
			return i + 1
		case broadcast < 0 && frame[0] == 0x1E && mirrorSelfFrame(pl, frame):
			broadcast = i
		}
	}
	return broadcast
}

// frameMessageID 0x1E 自定义帧的消息号（不是＝-1）。
func frameMessageID(frame []byte) int32 {
	if len(frame) < 8 || frame[0] != 0x1E || frame[3] != 2 {
		return -1
	}
	return int32(binary.LittleEndian.Uint32(frame[4:]))
}

// autoParryRaiseFrames 自动举架（不出线路）：该举就置权威位并产出举架簇，不该举零帧。
func (s *Server) autoParryRaiseFrames(pl *Player) [][]byte {
	if !s.autoParryReady(pl) {
		return nil
	}
	s.trace("auto parry raised client=%d", pl.Conn1)
	return s.raiseParryFrames(pl, true)
}

// autoParryReady 此刻能不能给 pl 自动举架（文件头「不举的情形」）。
func (s *Server) autoParryReady(pl *Player) bool {
	if pl == nil || pl.bot != nil || pl.State != PlOnline || pl.roleState.ParryType != parryTypeAuto {
		return false
	}
	pl.parryMu.Lock()
	parrying := pl.parrying
	pl.parryMu.Unlock()
	if parrying || s.castingMovableSkill(pl) || s.playerInMotion(pl) || s.playerRiding(pl) || !s.canEnterParry(pl) {
		return false
	}
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	s.ensureLiveLocked(st, pl)
	return st.curSkill == "" && st.staged == nil && st.channel == nil && !castControlledLocked(st) &&
		st.live.down == 0 && st.live.logic != logicSitcross
}

// autoParryOnMotion 位移入口调（position.go handleMovementUpload、custom.go 67B 位移包——与读条打断
// itemReadInterruptOnMotion 同两处）：自动举的架玩家一走动 / 腾空就收。手动按住的架不动；停步 /
// 原地转向（playerInMotion 为假）不收。
func (s *Server) autoParryOnMotion(pl *Player) {
	pl.parryMu.Lock()
	held := pl.parrying && pl.autoParry
	pl.parryMu.Unlock()
	if held && s.playerInMotion(pl) {
		s.setParrying(pl, false)
	}
}
