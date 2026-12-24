package fssoloworld

// team.go 组队（docs\official\组队系统官服抓包定版.md：单人包的建队 / 设置 / 解散簇＋双开包的
// 邀请 / 应答 / 成队 / 入队 / 踢人 / 转让 / 团队 / 成员设置）：team_rec 91 每队员一行＋玩家
// 属性块 352-360＋m29 弹窗＋m395 名单 / m396 状态＋m681 渠道登记（官服带加密串，本服
// 空参）。真人成员按入队序占行 0..n-1，队长是其中一员；江湖伙伴在队里时占最后一行
// （companionteam.go）。没做：申请入队 316 / 确认 478（官服零样本）、离线队员留存（下线
// 即离队）、4501 队长门槛。
//
// 全在事件循环上跑（C2S 分发 / 下线清理 / reentry 簇 / 每秒状态拍）。

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// C2S 组队命令号（client_custom_define.lua；310 / 312 / 314 / 315 / 444 / 309 来自单人包，
// 445 / 101 / 311 / 313 / 308 / 326 来自双开包）。
const (
	clientCustomRequestAnswer     int32 = 101 // REQUEST_ANSWER（通用请求应答；16＝组队邀请）
	clientCustomTeamMemberSet     int32 = 308 // TEAM_MEMBER_SET [308, set_type, set_param, 宽串 名字]
	clientCustomTeamTypeSet       int32 = 309 // TEAM_TYPE_SET [309, type]
	clientCustomTeamCreate        int32 = 310 // TEAM_CREATE []
	clientCustomTeamKickout       int32 = 311 // TEAM_KICKOUT [311, 宽串 名字]
	clientCustomTeamLeave         int32 = 312 // TEAM_LEAVE []
	clientCustomTeamChangeCaptain int32 = 313 // TEAM_CHANGE_CAPTAIN [313, 宽串 名字]
	clientCustomTeamSetPickQual   int32 = 314 // TEAM_SET_PICK_QUALITY [314, quality]
	clientCustomTeamSetPickMode   int32 = 315 // TEAM_SET_PICK_MODE [315, mode]
	clientCustomTeamSetSign       int32 = 326 // TEAM_SET_SIGN [326, 串]
	clientCustomTeamDestroy       int32 = 444 // TEAM_DESTROY []
	clientCustomTeamInvite        int32 = 445 // TEAM_INVITE [445, 宽串 名字]
)

// teamRequestTeam m29 / m101 的请求类型：组队邀请。
const teamRequestTeam int32 = 16

// 建队缺省（官服：队伍分配 2＋品质下限铁 2——单人包 t=16.49 建队簇）。
const (
	teamPickModeDefault    = 2
	teamPickQualityDefault = 2
)

// teamMaxMembers 一队上限（官服 teammodule 的容量门，见 internal/fsgame/teammods.go）。
// shortcut: 普通队与团队同一个上限，官服普通队的上限没有样本，要分档再拆。
const teamMaxMembers = 25

// teamInviteCooldownCategory 邀请冷却行的类别（官服三次邀请逐格同形：c0=60016、c1=现在、
// c2=现在+1 秒、c3=0xFFFF）。
const teamInviteCooldownCategory uint32 = 60016

// teamInviteTTL 一条邀请的有效期（官服弹窗多久过期未拍）；teamStep 队员状态的比对拍。
const (
	teamInviteTTL = time.Minute
	teamStep      = time.Second
)

// teamInvite 一条挂着的邀请（m445 发出、等对方 m101）。
type teamInvite struct{ from, to *Player }

// gameTeam 一支队伍。
type gameTeam struct {
	id          int32                 // TeamID（服务器计数器；官服样本 9153）
	unique      string                // TeamUniqueID（32 位十六进制）
	captain     *Player               // 队长（队员之一）
	members     []*Player             // 行序：members[i] 占 team_rec 行 i
	pickMode    byte                  // TeamPickMode
	pickQuality byte                  // TeamPickQuality
	teamType    byte                  // TeamType（m309 转团队＝1）
	sign        string                // 队标（m326）：只写在队长那一行的 c6
	companion   bool                  // 江湖伙伴在队里（companionteam.go）：占最后一行
	sent        []entergen.TeamStatus // 每行上次发出的状态；零值＝还没推过（新行）
	escort      *escortRun            // 在跑的运镖（escort.go；nil＝没有。只在事件循环上读写）
}

// rows 行数（伙伴那一行也算）。
func (t *gameTeam) rows() int {
	if t.companion {
		return len(t.members) + 1
	}
	return len(t.members)
}

// row 行 i 的真人队员（伙伴那一行＝nil）。
func (t *gameTeam) row(i int) *Player {
	if i < len(t.members) {
		return t.members[i]
	}
	return nil
}

// rowOf pl 的行号（不在队里＝-1）；member 按名字找队里的真人队员（没有＝nil）；humanBesides 队里
// 除 skip 以外的第一名真人（没有＝nil）——队长与「队里还有没有人」都按真人算，机器人当队长没人能
// 邀人 / 踢人 / 解散。
func (t *gameTeam) rowOf(pl *Player) int { return slices.Index(t.members, pl) }

func (t *gameTeam) humanBesides(skip *Player) *Player {
	for _, m := range t.members {
		if m != skip && m.bot == nil {
			return m
		}
	}
	return nil
}

func (t *gameTeam) member(name string) *Player {
	for _, m := range t.members {
		if m.Name == name {
			return m
		}
	}
	return nil
}

// props 此刻的属性块（TeamType 只在团队态带）。
func (t *gameTeam) props() entergen.TeamProps {
	p := entergen.TeamProps{TeamID: t.id, Captain: t.captain.Name, PickMode: t.pickMode,
		PickQuality: t.pickQuality, MemberCount: int32(t.rows()), UniqueID: t.unique, TeamType: -1}
	if t.teamType != 0 {
		p.TeamType = int32(t.teamType)
	}
	return p
}

// send 一批帧发给全体真人队员。
func (t *gameTeam) send(s *Server, frames [][]byte) {
	for _, m := range t.members {
		s.sendFrames(m, frames)
	}
}

// ---- 推送底座 ----

// teamBatch / teamOne 把「帧, err」收成一批帧（编码失败只留痕、不发——组队帧的入参都是
// 服务端自己拼的，失败只可能是编码缺陷）；发的时候配 sendFrames。
func (s *Server) teamBatch(frames [][]byte, err error) [][]byte {
	if err != nil {
		s.trace("team: 帧编码失败: %v", err)
		return nil
	}
	return frames
}

func (s *Server) teamOne(frame []byte, err error) [][]byte {
	if err != nil {
		return s.teamBatch(nil, err)
	}
	return [][]byte{frame}
}

// teamEach 给每名真人队员各发一批帧（帧头带各自的玩家对象号，逐人编）。
func (s *Server) teamEach(t *gameTeam, build func(id wireIdent) [][]byte) {
	for _, m := range t.members {
		s.sendFrames(m, build(m.wireIdent()))
	}
}

// teamTip m1 提示（kind＝首参：1 常规 / 2 强调——官服建队三连 2/1/1；名字参数是宽串）。
func (s *Server) teamTip(pl *Player, kind int32, key string, args ...entergen.CustomValue) {
	if key == "" {
		return
	}
	values := append([]entergen.CustomValue{entergen.CustomInt(kind), entergen.CustomString(key)}, args...)
	s.sendFrames(pl, s.teamOne(entergen.CustomMessageFrame(1, values...)))
}

// teamTipAll m1 提示发给全体队员（skip 那个人除外）。
func (s *Server) teamTipAll(t *gameTeam, skip *Player, kind int32, key string, args ...entergen.CustomValue) {
	for _, m := range t.members {
		if m != skip {
			s.teamTip(m, kind, key, args...)
		}
	}
}

// teamBuffsString m396 的 buff 串（通用 buff 占用槽的 ConfigID 按槽号升序
// 空格连接；官服形「buff_group_flag_101_1 buff_baosd_02_0 …」）。
func teamBuffsString(pl *Player) string {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	slots := make([]int, 0, len(pl.combat.buffSlots))
	for slot := range pl.combat.buffSlots {
		slots = append(slots, slot)
	}
	sort.Ints(slots)
	ids := make([]string, 0, len(slots))
	for _, slot := range slots {
		if id := pl.combat.buffSlots[slot]; id != "" {
			ids = append(ids, id)
		}
	}
	return strings.Join(ids, " ")
}

// ---- 行 / 名单 / 状态 ----

// teamRowName 行 i 的队员名。
func (s *Server) teamRowName(t *gameTeam, i int) string {
	if m := t.row(i); m != nil {
		return m.Name
	}
	return s.companion.profile.Name
}

// teamRowCells 行 i 的十三列：名 / 位序 / 职位带上现值，队标只落在队长那一行；场景、实力、
// 称号、门派带现值（伙伴行只有场景＝队长所在的图）。
func (s *Server) teamRowCells(t *gameTeam, i int) []entergen.RecordCell {
	m := t.row(i)
	scene, pos, work := t.captain.roleState.Scene, byte(1), byte(0)
	if m != nil {
		scene, pos, work = m.roleState.Scene, m.teamPos, m.teamWork
	}
	cells := entergen.TeamRecRowCells(s.teamRowName(t, i))
	cells[entergen.TeamColScene] = entergen.RecordString(scene)
	cells[entergen.TeamColPosition] = entergen.RecordByte(uint32(pos))
	cells[entergen.TeamColTeamwork] = entergen.RecordByte(uint32(work))
	if m == nil {
		return cells
	}
	power := s.powerLevelOf(m)
	cells[entergen.TeamColPower] = entergen.RecordByte(uint32(power.Level))
	cells[entergen.TeamColLevelTtl] = entergen.RecordString(power.Title)
	if school := m.roleState.School.School; school != "" {
		cells[entergen.TeamColSchool] = entergen.RecordString(school)
	}
	if m == t.captain && t.sign != "" {
		cells[entergen.TeamColSign] = entergen.RecordString(t.sign)
	}
	return cells
}

// teamRowPush 行 i 的 0x11 整行：to＝nil 发给全体队员，否则只发给 to。
func (s *Server) teamRowPush(t *gameTeam, i int, to *Player) {
	cells := s.teamRowCells(t, i)
	build := func(id wireIdent) [][]byte {
		return s.teamOne(entergen.RecordAddRowTargetFrame(0, id.objectID, id.ownerID, entergen.TeamRecordIndex(), uint16(i), cells))
	}
	if to == nil {
		s.teamEach(t, build)
		return
	}
	s.sendFrames(to, build(to.wireIdent()))
}

// teamGridPush 0x13 逐格写某一行，发给全体队员。
func (s *Server) teamGridPush(t *gameTeam, row, column int, value entergen.RecordCell) {
	s.teamEach(t, func(id wireIdent) [][]byte {
		return s.teamOne(entergen.TeamRecGridFrame(id.objectID, id.ownerID, uint16(row), column, value))
	})
}

// teamLivePush 行补写场景 / 实力 / 称号 / 门派（官服建队后 +40ms、入队后 +85ms 的 0x13，
// 本服连发）；row＝-1＝每一行。
func (s *Server) teamLivePush(t *gameTeam, row int) {
	for i := 0; i < t.rows(); i++ {
		if row != -1 && i != row {
			continue
		}
		cells := s.teamRowCells(t, i)
		for _, col := range []int{entergen.TeamColScene, entergen.TeamColPower, entergen.TeamColLevelTtl, entergen.TeamColSchool} {
			if text := cells[col].Text; text != nil && *text == "" {
				continue
			}
			s.teamGridPush(t, i, col, cells[col])
		}
	}
}

// teamPropPushTo / teamPropPush 单条队伍属性（TeamMemberCount / TeamCaptain / TeamType /
// TeamPickMode）发给一个人 / 全体队员。
func (s *Server) teamPropPushTo(pl *Player, name string, value entergen.PropertyValue) {
	id := pl.wireIdent()
	s.sendFrames(pl, s.teamOne(entergen.TeamPropFrame(id.objectID, id.ownerID, name, value)))
}

func (s *Server) teamPropPush(t *gameTeam, name string, value entergen.PropertyValue) {
	for _, m := range t.members {
		s.teamPropPushTo(m, name, value)
	}
}

// teamStatus 行 i 的队员状态：坐标 / 血蓝怒百分比 / buff 串按当前会话态现算。
func (s *Server) teamStatus(t *gameTeam, i int) entergen.TeamStatus {
	m := t.row(i)
	if m == nil {
		x, z, hp, mp, sp, buffs := companionStatusValues(s.companion)
		return entergen.TeamStatus{Name: s.companion.profile.Name, X: x, Z: z, HP: hp, MP: mp, SP: sp, Buffs: buffs}
	}
	hp, maxHP, sp, maxSP := 0, 0, 0, 0
	m.combat.mu.Lock()
	hp, maxHP, sp, maxSP = m.combat.live.hp, m.combat.live.maxHP, m.combat.live.sp, m.combat.live.maxSP
	mp := m.combat.mp
	m.combat.mu.Unlock()
	st := entergen.TeamStatus{Name: m.Name, X: float32(m.roleState.Position[0]), Z: float32(m.roleState.Position[2]),
		HP: 100, MP: 100, Buffs: teamBuffsString(m)}
	if maxHP > 0 {
		st.HP = hp * 100 / maxHP
	}
	if mpMax := playerMaxMP(m); mpMax > 0 {
		st.MP = mp * 100 / mpMax
	}
	if maxSP > 0 {
		st.SP = float32(sp*100) / float32(maxSP)
	}
	return st
}

// teamList m395 名单：每行一组状态，还没推过状态的行给零值（官服建队、入队的新人）。
func (s *Server) teamList(t *gameTeam) []entergen.TeamStatus {
	list := make([]entergen.TeamStatus, t.rows())
	for i := range list {
		list[i] = s.teamStatus(t, i)
		if t.sent[i].Name == "" {
			list[i] = entergen.TeamStatus{Name: list[i].Name}
		}
	}
	return list
}

// teamPushState 整份队伍态发给 pl：每行 → m395 全员名单 → 属性块 → m681×2。成队的每名队员、
// 入队的新人、切图重入都走这一路。fresh＝pl 是这一拍才进队的人（答应邀请的那位）：官服他的
// TeamID 先于行发出，其余属性跟在名单后面（双开包 t=1973.80 / 2366.83）。
func (s *Server) teamPushState(pl *Player, t *gameTeam, fresh bool) {
	id := pl.wireIdent()
	props := s.teamBatch(entergen.TeamPropsFrames(id.objectID, id.ownerID, t.props()))
	if fresh && len(props) > 0 {
		s.sendFrames(pl, props[:1]) // 首条是 TeamID
		props = props[1:]
	}
	for i := 0; i < t.rows(); i++ {
		s.teamRowPush(t, i, pl)
	}
	s.sendFrames(pl, s.teamOne(entergen.TeamListFrame(s.teamList(t)...)))
	s.sendFrames(pl, props)
	s.sendFrames(pl, s.teamBatch(entergen.TeamRegisterFrames(true)))
}

// teamStatusPush 行的状态发给全体队员并记下已发：m396 首参 sub（1 加入 / 2 更新）；row＝-1
// ＝每一行。
func (s *Server) teamStatusPush(t *gameTeam, row int, sub int32) {
	for i := 0; i < t.rows(); i++ {
		if row != -1 && i != row {
			continue
		}
		t.sent[i] = s.teamStatus(t, i)
		if sub == 1 {
			t.send(s, s.teamOne(entergen.TeamMemberJoinFrame(t.sent[i])))
		} else {
			t.send(s, s.teamOne(entergen.TeamStatusFrame(t.sent[i])))
		}
	}
}

// ---- 成队 / 入队 ----

// teamNew 建队登记：队长一人占行 0（位序 0、职位 1——官服 m310 建队的行形）。
func (s *Server) teamNew(captain *Player) *gameTeam {
	s.teamSeq++
	t := &gameTeam{id: s.teamSeq, unique: entergen.NewTeamUniqueID(), captain: captain,
		pickMode: teamPickModeDefault, pickQuality: teamPickQualityDefault}
	teamAdd(t, captain, 0, 1)
	if s.teams == nil {
		s.teams = map[int32]*gameTeam{}
	}
	s.teams[t.id] = t
	return t
}

// teamAdd 入队登记：行占在末尾（伙伴那一行之前），返回行号。
func teamAdd(t *gameTeam, pl *Player, pos, work byte) int {
	row := len(t.members)
	t.members = append(t.members, pl)
	t.sent = slices.Insert(t.sent, row, entergen.TeamStatus{}) // 伙伴占着末行时插在它之前，行号才对得上
	pl.team, pl.teamPos, pl.teamWork = t, pos, work
	return row
}

// teamFormPush 成队簇（官服 m310 建队与邀请成队同序）：每名队员收整份队伍态（答应的那位 TeamID
// 在前）→ m1（建队人 7307、其余 7308，都再收默认方式 / 默认品质）→ 各行补写 → m396（建队人
// 那一行首参 2、其余行 1——官服 t=1973.83）。
func (s *Server) teamFormPush(t *gameTeam, founder *Player) {
	for _, m := range t.members {
		s.teamPushState(m, t, m != founder)
		if m == founder {
			s.teamTip(m, 2, "7307") // 组建队伍成功
		} else {
			s.teamTip(m, 2, "7308") // 加入队伍成功
		}
		s.teamTip(m, 1, entergen.TeamPickModeTip(t.pickMode))
		s.teamTip(m, 1, entergen.TeamPickQualityTip(t.pickQuality))
	}
	s.teamLivePush(t, -1)
	for i := 0; i < t.rows(); i++ {
		if t.row(i) == founder {
			s.teamStatusPush(t, i, 2)
		} else {
			s.teamStatusPush(t, i, 1)
		}
	}
	s.teamKickTick()
}

// teamJoinPush 入队簇（官服重邀 t=2366.8）：老队员收新行 → 人数 → 7309「XX加入队伍」；新人是
// 真人时另收整份队伍态＋7308＋默认方式 / 品质（伙伴没有客户端）；全体收新行补写与
// m396 [1, 新人]。
func (s *Server) teamJoinPush(t *gameTeam, row int) {
	newcomer, name := t.row(row), s.teamRowName(t, row)
	for _, m := range t.members {
		if m == newcomer {
			s.teamPushState(m, t, true)
			s.teamTip(m, 2, "7308")
			s.teamTip(m, 1, entergen.TeamPickModeTip(t.pickMode))
			s.teamTip(m, 1, entergen.TeamPickQualityTip(t.pickQuality))
			continue
		}
		s.teamRowPush(t, row, m)
		s.teamPropPushTo(m, "TeamMemberCount", entergen.Int32Value(int32(t.rows())))
		s.teamTip(m, 2, "7309", entergen.CustomWideString(name))
	}
	s.teamLivePush(t, row)
	s.teamStatusPush(t, row, 1)
	s.teamKickTick()
}

// ---- 离队 / 解散 ----

// teamRowDrop 行离开还在的队（真人 / 伙伴共用；调用方先改 members / 伙伴标记）：其余队员收
// m396 [3, 名] → 行删（从表尾删到这一行）→ 人数，前移的行重推（官服踢人 t=2337.58 的先后）。
// last＝离开前的末行号。
func (s *Server) teamRowDrop(t *gameTeam, row, last int, name string) {
	t.send(s, s.teamOne(entergen.TeamMemberLeaveFrame(name)))
	s.teamEach(t, func(id wireIdent) [][]byte {
		var frames [][]byte
		for r := last; r >= row; r-- {
			frames = append(frames, entergen.TeamRecDelRowFrame(id.objectID, id.ownerID, uint16(r)))
		}
		return frames
	})
	s.teamPropPush(t, "TeamMemberCount", entergen.Int32Value(int32(t.rows())))
	for i := row; i < len(t.members); i++ {
		s.teamRowPush(t, i, nil)
	}
}

// teamRemove pl 离开还在的队（退队 / 被踢 / 下线；队里至少还有一名真人）：队长先移交给首位真人
// 队员；其余队员收行删与 tip（7310 离开 / 7311 踢出），selfTip 非空时 pl 收清队簇。
func (s *Server) teamRemove(t *gameTeam, pl *Player, tip, selfTip string) {
	if t.captain == pl && t.escort != nil {
		s.escortFinish(t.escort, false) // 运镖：队长走了这一趟作废（escort.go；移交之前收，收尾帧发给走的人）
	}
	typ := t.teamType
	if next := t.humanBesides(pl); t.captain == pl && next != nil {
		s.teamSetCaptain(t, next)
	}
	row, last := t.rowOf(pl), t.rows()-1
	t.members = slices.Delete(t.members, row, row+1)
	t.sent = slices.Delete(t.sent, row, row+1)
	pl.team, pl.teamPos, pl.teamWork = nil, 0, 0
	s.teamRowDrop(t, row, last, pl.Name)
	s.teamTipAll(t, pl, 2, tip, entergen.CustomWideString(pl.Name))
	if selfTip != "" {
		s.teamClearPush(typ, selfTip, pl)
	}
	s.trace("team: %s 离队 team=%d client=%d", pl.Name, t.id, pl.Conn1)
}

// teamQuit pl 离开队伍（退队 / 下线）：真人只剩 pl 一个（或只带着机器人和伙伴）队就没了；否则其余
// 队员收「XX离开队伍」。selfTip 非空时 pl 收清队簇（退队 29351；下线发不出帧）。
func (s *Server) teamQuit(t *gameTeam, pl *Player, selfTip string) {
	typ, alone := t.teamType, t.humanBesides(pl) == nil
	if alone {
		s.teamDestroy(t, "")
	} else {
		s.teamRemove(t, pl, "7310", selfTip)
	}
	if alone && selfTip != "" {
		s.teamClearPush(typ, selfTip, pl)
	}
}

// teamDestroy 整队没了：队员全部出队（tip 非空时收清队簇；下线那条路发不出帧）；伙伴在队里
// 的话回回程点。
func (s *Server) teamDestroy(t *gameTeam, tip string) {
	s.escortTeamGone(t) // 运镖这一趟作废（escort.go；要在队员出队之前收，收尾帧按队伍找队长）
	members, typ := t.members, t.teamType
	for _, m := range members {
		m.team, m.teamPos, m.teamWork = nil, 0, 0
	}
	t.members = nil
	if t.companion {
		t.companion = false
		s.companionReleaseTeam(t.captain)
	}
	delete(s.teams, t.id)
	if tip != "" {
		s.teamClearPush(typ, tip, members...)
	}
	s.trace("team: 解散 id=%d", t.id)
}

// teamClearPush 清队簇（官服解散 / 被踢 / 退队同形）：属性块清零（团队态多一条 TeamType=0）
// → 0x14 卸表 → m395 4 → m681 4×2 → m1。
func (s *Server) teamClearPush(teamType byte, tip string, to ...*Player) {
	p := entergen.TeamProps{TeamType: -1}
	if teamType != 0 {
		p.TeamType = 0
	}
	for _, pl := range to {
		id := pl.wireIdent()
		s.sendFrames(pl, s.teamBatch(entergen.TeamPropsFrames(id.objectID, id.ownerID, p)))
		s.sendToClient(pl, entergen.TeamRecUnmountFrame(id.objectID, id.ownerID))
		s.sendFrames(pl, s.teamOne(entergen.TeamClearNotifyFrame()))
		s.sendFrames(pl, s.teamBatch(entergen.TeamRegisterFrames(false)))
		s.teamTip(pl, 2, tip)
	}
}

// ---- 队长 / 状态拍 / 重入 ----

// teamSetCaptain 转让：队标非空时先写进新队长那一行的 c6，再发 TeamCaptain（官服 t=2322.6 /
// 2373.0 的先后）；新队长 7334「你成为队长」、其余 7333「XX成为队长」（团队态 7336 / 7335）。
// 伙伴的队链接跟到新队长。
func (s *Server) teamSetCaptain(t *gameTeam, next *Player) {
	t.captain = next
	if t.companion {
		s.companion.team = next
	}
	if t.sign != "" {
		s.teamGridPush(t, t.rowOf(next), entergen.TeamColSign, entergen.RecordString(t.sign))
	}
	s.teamPropPush(t, "TeamCaptain", entergen.WideValue(next.Name))
	you, become := "7334", "7333"
	if t.teamType != 0 {
		you, become = "7336", "7335"
	}
	for _, m := range t.members {
		if m == next {
			s.teamTip(m, 1, you)
		} else {
			s.teamTip(m, 1, become, entergen.CustomWideString(next.Name))
		}
	}
}

// teamCaptain 队长门：不在队里零应答；在队里但不是队长回 7318「你没有这个权利」。
func (s *Server) teamCaptain(pl *Player, id int32) bool {
	if pl.team == nil {
		s.trace("team %d reject: 不在队伍里 client=%d", id, pl.Conn1)
		return false
	}
	if pl.team.captain != pl {
		s.teamTip(pl, 2, "7318")
		return false
	}
	return true
}

// teamKickTick 有两人以上的队就起每秒一拍，没有就不排。
func (s *Server) teamKickTick() {
	if s.teamTickOn || !s.teamShared() {
		return
	}
	s.teamTickOn = true
	s.after(teamStep, s.teamTick)
}

// teamShared 有没有两人以上的队（单人队没人可同步，不起拍）。
func (s *Server) teamShared() bool {
	for _, t := range s.teams {
		if t.rows() >= 2 {
			return true
		}
	}
	return false
}

// teamTick 每秒一拍：两人以上的队里哪一行的（坐标 / 血蓝怒 / buff）变了，就给全体队员推
// m396 [2, …]——只带变了的组，每组一帧（官服形）。
func (s *Server) teamTick() {
	s.teamTickOn = false
	for _, t := range s.teams {
		if t.rows() < 2 {
			continue
		}
		for i := 0; i < t.rows(); i++ {
			prev := t.sent[i]
			if st := s.teamStatus(t, i); st != prev {
				t.sent[i] = st
				t.send(s, s.teamBatch(entergen.TeamStatusChangeFrames(st.Name, entergen.TeamStatusChanges(prev, st))))
			}
		}
	}
	s.teamKickTick()
}

// teamReentryPush 重入簇重推（sceneswitch.go reentryReady；0x0C 清了玩家对象上的记录行与
// 属性）：整份队伍态（行带现值——官服暮色包就绪簇 0x13 rec=91 c1 的对位）＋名单；其他队员收
// 这一行的场景格（c1＝SCENE，跨场景同步）。队长带着伙伴换图：先把伙伴搬过来再推。
func (s *Server) teamReentryPush(pl *Player) {
	t := pl.team
	if t == nil || !pl.haveRoleState {
		return
	}
	s.companionFollowCaptain(pl)
	s.teamPushState(pl, t, false)
	s.teamGridPush(t, t.rowOf(pl), entergen.TeamColScene, entergen.RecordString(pl.roleState.Scene))
	s.teamKickTick()
}

// teamDropOnDisconnect 下线＝离队（官服离线行为未拍：不留离线队员）：挂在他两头的邀请作废；
// 队长下线先移交，只剩一人队就没了。发不出帧。
func (s *Server) teamDropOnDisconnect(pl *Player) {
	for inv := range s.teamInvites {
		if inv.from == pl || inv.to == pl {
			delete(s.teamInvites, inv)
		}
	}
	if t := pl.team; t != nil {
		s.teamQuit(t, pl, "")
	}
}

// ---- 邀请 ----

// teamInviteCooldown 邀请人的冷却表（官服 t=1958.47 / 1970.77 / 2362.76 逐格同形）：追加一行
// 类别 60016、时长 1 秒的个人行，窗口行（类别 1）的起止改写成同一秒、没有就插入。上次的邀请
// 行早过期了先删——表才有界。nowMS 由调用方给（官服口径＝1601 纪元毫秒）。
func (s *Server) teamInviteCooldown(pl *Player, nowMS int64) [][]byte {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	id, record := pl.wireIdent(), uint16(clientdata.MustRecordIndexByName("cooldown_rec"))
	w := &cooldownRowWriter{objectID: id.objectID, ownerID: id.ownerID, record: record,
		rows: append([]cooldownRow(nil), pl.combat.cooldowns...)}
	for i := len(w.rows) - 1; i >= 0; i-- {
		if w.rows[i].category == teamInviteCooldownCategory && w.rows[i].end <= nowMS {
			w.frames = append(w.frames, entergen.RecordDelRowFrame(id.objectID, id.ownerID, record, uint16(i)))
			w.rows = slices.Delete(w.rows, i, i+1)
		}
	}
	span := cooldownRow{category: teamInviteCooldownCategory, start: nowMS, end: nowMS + cooldownWindowMS, team: cooldownTeamNone}
	if err := w.insert(span); err != nil {
		return nil
	}
	var err error
	if index := w.find(cooldownWindowCategory, nil); index >= 0 {
		err = w.rewriteSpan(index, nowMS, nowMS+cooldownWindowMS)
	} else {
		span.category = cooldownWindowCategory
		err = w.insert(span)
	}
	if err != nil {
		return nil
	}
	pl.combat.cooldowns = w.rows
	return w.frames
}

// teamInvite C2S 445 [宽串 名字]：被邀请人收 m29 [16, 邀请人, 队ID] 弹窗（邀请人没队＝0），邀请人
// 收冷却表（teamInviteCooldown）＋7314＋7911。队在被邀请人答应的那一拍才成（官服双开包
// t=1958.5 / 1970.8）。江湖伙伴的名字不进这里（分去 companionInvite）。被邀请人是 AI 玩家
// 时没有弹窗可应：过完校验当场入队（在队里跟着队长，bot.go botLeader）。
func (s *Server) teamInvite(pl *Player, values []entergen.CustomInboundValue) {
	name := teamName(values)
	target, tip := s.players.FindByName(name), ""
	switch {
	case target == nil || target.State != PlOnline || !target.haveRoleState:
		tip = "7910" // 玩家XX不存在或对方已下线或无法邀请其加入
	case target == pl:
		tip = "7356" // 不能邀请自已
	case pl.team != nil && pl.team.captain != pl:
		tip = "7304" // 只有队长，才能发出邀请他人加入队伍
	case target.team != nil && target.team != pl.team:
		tip = "7303" // XX已经在其他队伍中，不能发出组队邀请
	case target.team != nil:
		tip = "7302" // XX已经是队伍成员，无需发出组队邀请
	case pl.team != nil && pl.team.rows() >= teamMaxMembers:
		tip = "7301" // 队伍已满 无法再加入队友
	}
	if tip != "" {
		s.teamTip(pl, 2, tip, entergen.CustomWideString(name))
		return
	}
	if target.bot != nil {
		s.teamAccept(pl, target)
		return
	}
	if s.teamInvites == nil {
		s.teamInvites = map[teamInvite]time.Time{}
	}
	s.teamInvites[teamInvite{pl, target}] = combatNow().Add(teamInviteTTL)
	s.sendFrames(pl, s.teamInviteCooldown(pl, filetimeMS(time.Now())))
	s.teamTip(pl, 2, "7314", entergen.CustomWideString(name))
	s.teamTip(pl, 1, "7911", entergen.CustomWideString(name))
	var teamID int32
	if pl.team != nil {
		teamID = pl.team.id
	}
	s.sendFrames(target, s.teamOne(entergen.CustomMessageFrame(entergen.ServerCustomRequest, entergen.CustomInt(teamRequestTeam),
		entergen.CustomWideString(pl.Name), entergen.CustomInt(teamID))))
	s.trace("team: %s 邀请 %s client=%d", pl.Name, name, pl.Conn1)
}

// teamAnswer C2S 101 [16, 宽串 邀请人, 0/1, d 队ID]（组队邀请的应答）：拒绝 → 邀请人收 7913；
// 接受 → teamAccept。
func (s *Server) teamAnswer(pl *Player, v []entergen.CustomInboundValue) {
	if len(v) < 4 || v[1].Int32 != teamRequestTeam {
		kind := int32(-1)
		if len(v) > 1 {
			kind = v[1].Int32
		}
		s.trace("team request answer unhandled type=%d client=%d", kind, pl.Conn1)
		return
	}
	from := s.players.FindByName(v[2].Text)
	inv := teamInvite{from, pl}
	expiry, ok := s.teamInvites[inv]
	if from == nil || !ok || combatNow().After(expiry) || from.State != PlOnline || pl.team != nil {
		delete(s.teamInvites, inv)
		s.trace("team answer reject: 没有这条邀请或已过期 client=%d", pl.Conn1)
		return
	}
	delete(s.teamInvites, inv)
	if v[3].Int32 != 1 {
		s.teamTip(from, 2, "7913", entergen.CustomWideString(pl.Name), entergen.CustomString(""))
		return
	}
	s.teamAccept(from, pl)
}

// teamAccept 答应邀请的那一拍：邀请人没队就当场成队（两行都是 c3=1、c4=0），有队（得是
// 队长、没满）就入队。
func (s *Server) teamAccept(from, pl *Player) {
	if from.team != nil && (from.team.captain != from || from.team.rows() >= teamMaxMembers) {
		s.trace("team answer reject: 邀请人已不是队长或队已满 team=%d", from.team.id)
		return
	}
	if from.team == nil {
		t := s.teamNew(from)
		from.teamPos, from.teamWork = 1, 0
		teamAdd(t, pl, 1, 0)
		s.teamFormPush(t, from)
	} else {
		s.teamJoinPush(from.team, teamAdd(from.team, pl, 0, 0))
	}
	s.trace("team: %s 入队 邀请人=%s client=%d", pl.Name, from.Name, pl.Conn1)
}

// ---- C2S ----

// teamName 宽串名字参数（缺＝空串）。
func teamName(values []entergen.CustomInboundValue) string {
	if len(values) >= 2 {
		return values[1].Text
	}
	return ""
}

// handleTeamCommand 组队命令分发（custom.go clientCustom 的队案件）。
func (s *Server) handleTeamCommand(pl *Player, id int32, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, id) {
		return
	}
	values, t := message.Values, pl.team
	switch id {
	case clientCustomRequestAnswer:
		s.teamAnswer(pl, values)
	case clientCustomTeamCreate:
		if t != nil {
			s.trace("team create reject: 已在队伍 %d 里 client=%d", t.id, pl.Conn1)
			return
		}
		s.teamFormPush(s.teamNew(pl), pl)
		s.trace("team: 建队 id=%d unique=%s 队长=%s client=%d", pl.team.id, pl.team.unique, pl.Name, pl.Conn1)
	case clientCustomTeamInvite:
		if c := s.companionOf(); c != nil && teamName(values) == c.profile.Name {
			s.companionInvite(pl)
			return
		}
		s.teamInvite(pl, values)
	case clientCustomTeamLeave:
		if t == nil {
			s.trace("team leave reject: 不在队伍里 client=%d", pl.Conn1)
			return
		}
		s.teamQuit(t, pl, "29351")
	case clientCustomTeamKickout:
		if !s.teamCaptain(pl, id) {
			return
		}
		name := teamName(values)
		if c := s.companion; t.companion && c != nil && name == c.profile.Name {
			s.companionDetach(pl)
			return
		}
		if target := t.member(name); target != nil && target != pl { // 踢自己不当踢人（那会走移交、单人队越界）
			s.teamRemove(t, target, "7311", "7313")
		} else {
			s.trace("team kickout reject: %q 不在队里 client=%d", name, pl.Conn1)
		}
	case clientCustomTeamChangeCaptain:
		if !s.teamCaptain(pl, id) {
			return
		}
		if next := t.member(teamName(values)); next != nil && next != pl && next.bot == nil {
			s.teamSetCaptain(t, next)
		}
	case clientCustomTeamTypeSet, clientCustomTeamSetPickQual, clientCustomTeamSetPickMode,
		clientCustomTeamMemberSet, clientCustomTeamSetSign, clientCustomTeamDestroy:
		if !s.teamCaptain(pl, id) {
			return
		}
		switch id {
		case clientCustomTeamTypeSet:
			if ty, ok := teamArg(values, 1); ok && ty >= 0 && ty <= 255 {
				t.teamType = byte(ty)
			}
			s.teamPropPush(t, "TeamType", entergen.ByteValue(t.teamType))
			s.teamTipAll(t, nil, 2, "30205")
		case clientCustomTeamSetPickQual:
			// 官服只回 m1 文案（无属性帧）。
			q := int(teamPickQualityDefault)
			if v, ok := teamArg(values, 1); ok && v >= 1 && v <= 5 {
				q = int(v)
			}
			t.pickQuality = byte(q)
			s.teamTipAll(t, nil, 1, entergen.TeamPickQualityTip(t.pickQuality))
		case clientCustomTeamSetPickMode:
			// 0x10 prop354 ＋（模式≠3）队长行的 c4 写 0→1 两帧 ＋ m1（模式 4 无专属文案）。
			mode := int(teamPickModeDefault)
			if v, ok := teamArg(values, 1); ok && v >= 0 && v <= 5 {
				mode = int(v)
			}
			t.pickMode = byte(mode)
			s.teamPropPush(t, "TeamPickMode", entergen.ByteValue(t.pickMode))
			if mode != 3 {
				s.teamGridPush(t, t.rowOf(t.captain), entergen.TeamColTeamwork, entergen.RecordByte(0))
				s.teamGridPush(t, t.rowOf(t.captain), entergen.TeamColTeamwork, entergen.RecordByte(1))
			}
			s.teamTipAll(t, nil, 1, entergen.TeamPickModeTip(t.pickMode))
		case clientCustomTeamMemberSet:
			// [308, set_type, set_param, 宽串 名字]：set_type 0 写该员行的 c3 位序（只回格）；1 设
			// 助理，先给全体 m1 7331「你成为助理」再写 c4（官服 t=2313.4）。设 0 没样本，不发提示。
			target, col := (*Player)(nil), entergen.TeamColTeamwork
			if len(values) >= 4 {
				target = t.member(values[3].Text)
			}
			if v, ok := teamArg(values, 2); ok && v >= 0 && v <= 255 && target != nil {
				if values[1].Int32 == 0 {
					target.teamPos, col = byte(v), entergen.TeamColPosition
				} else {
					target.teamWork = byte(v)
					if v != 0 {
						s.teamTipAll(t, nil, 2, "7331", entergen.CustomWideString(target.Name))
					}
				}
				s.teamGridPush(t, t.rowOf(target), col, entergen.RecordByte(uint32(v)))
			}
		case clientCustomTeamSetSign:
			t.sign = teamName(values)
			s.teamGridPush(t, t.rowOf(t.captain), entergen.TeamColSign, entergen.RecordString(t.sign))
		case clientCustomTeamDestroy:
			s.teamDestroy(t, "7312")
		}
	}
}

// teamArg 第 i 个整型参数。
func teamArg(values []entergen.CustomInboundValue, i int) (int32, bool) {
	if i >= len(values) {
		return 0, false
	}
	return values[i].ExactInt32()
}
