package fssoloworld

// combatant.go 战斗体读面（v1.8，2026-12-19；设计书 §十四）。触发表的条件词看一个战斗体（玩家 /
// NPC）就是这一个样子：位置与朝向、气血、空中、倒地、受控、能不能招架。黑金那边条件表与 check_*
// 函数各读各的，这里收成一处；原先零散的读法（targetPosture、buffOn）留着不动，新条件词从这里取。
// 只在事件循环上调，各战斗锁里只读。

import (
	"math"
	"slices"

	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// 受控种类号（ControlKind.xml）。NPC 没有位移镜像：击飞受控在身算它在空中、击倒在身算它倒地。
const (
	ctrlKindLaunch    = "launch"
	ctrlKindKnockdown = "knockdown"
)

type combatant struct {
	handle    script.Handle
	player    bool
	pos       [4]float64 // x y z 朝向（弧度，atan2(dx, dz)）
	hp, maxHP int
	air       bool     // 空中：玩家取位移镜像
	down      bool     // 倒地 / 重伤 / 休克（NPC：被击倒、已死）
	cantParry bool     // 无法招架：禁招架的受控在身
	male      bool     // 男性：建号性别 1 男 / 2 女（roles.go selectSeed、attire.SexFemale）；NPC 的性别没跟，不算
	kinds     []string // 在身的受控种类
}

// combatantOf 句柄对应的战斗体读面；不在的返回 nil。
func (s *Server) combatantOf(h script.Handle) *combatant {
	switch h.Kind {
	case script.KindPlayer:
		pl := s.playerByKey(h.ID)
		if pl == nil {
			return nil
		}
		st := &pl.combat
		st.mu.Lock()
		defer st.mu.Unlock()
		s.ensureLiveLocked(st, pl)
		st.ensureVitals(pl)
		c := &combatant{handle: h, player: true, pos: pl.roleState.Position, hp: st.live.hp, maxHP: st.live.maxHP,
			air: pl.move.known && pl.move.airborne, down: st.live.down != 0, male: pl.roleState.Sex != 2}
		for i := range st.live.buffs {
			c.note(&st.live.buffs[i])
		}
		return c
	case script.KindNPC:
		f := s.fighterByHandle(h.ID)
		if f == nil {
			return nil
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		c := &combatant{handle: h, pos: f.pos, hp: f.hp, maxHP: f.maxHPLocked(), down: f.dead}
		for i := range f.buffs {
			c.note(&f.buffs[i])
		}
		return c
	}
	return nil
}

func (c *combatant) note(b *combatBuff) {
	if b.ctrl == nil {
		return
	}
	c.kinds = append(c.kinds, b.ctrl.kind)
	c.cantParry = c.cantParry || b.ctrl.block&hiteffect.BlockParry != 0
	switch b.ctrl.kind {
	case ctrlKindKnockdown:
		c.down = true
	case ctrlKindLaunch:
		if !c.player {
			c.air = true
		}
	}
}

func (c *combatant) has(kind string) bool { return slices.Contains(c.kinds, kind) }

// behind other 是不是在我背后：我的朝向与「我 → other」的方向夹角大于 90°。贴着重叠（转不了身）
// 不算。
func (c *combatant) behind(other *combatant) bool {
	if c == nil || other == nil {
		return false
	}
	dx, dz := other.pos[0]-c.pos[0], other.pos[2]-c.pos[2]
	if math.Hypot(dx, dz) < 0.01 {
		return false
	}
	diff := math.Atan2(dx, dz) - c.pos[3]
	for diff > math.Pi {
		diff -= 2 * math.Pi
	}
	for diff < -math.Pi {
		diff += 2 * math.Pi
	}
	return math.Abs(diff) > math.Pi/2
}

// castingSkill 这个人此刻在施放的招（被控打断那一刻取；没有在施放是空串）。
func castingSkill(pl *Player) string {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.curSkill != "" {
		return st.curSkill
	}
	return st.castSkill
}

// stacksOf 目标身上某个状态的层数（不叠层的在身算 1 层；没有是 0）。
func (s *Server) stacksOf(target script.Handle, id string) int {
	n := 0
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if b := (*list)[i]; b.id == id {
				n = max(b.stacks, 1)
			}
		}
	})
	return n
}
