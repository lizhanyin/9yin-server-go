package fssoloworld

// npcparry.go 任务 boss 对玩家的架招（此前只有 NPC 打 NPC 那条路有架，npcduel.go）。
//
// 官服 完整引导-女 三场（tmp/guide9/bosstrack.py / singles.py；容器 tmp/qgcheck/guide.pcfr.bin）：
//
//	韩枫 bossborn003002（1344，382.102–400.661 秒）：挨玩家第一击那一拍 InParry=1（#6715，排在
//	          命中事件 m24 17 之前），一直架到死——玩家两击间隔最长 2.6 秒；每一击 m205 之后
//	          0x2D：举架那一击 HPRatio → BufferInfo1="11CE,<对象>,<拥有者>,1,0,0"（BuffInParry）→
//	          HitHPRatio（#6723），之后每一击 LastParryTime（秒）→ ParryRatio → HPRatio → [HitHPRatio]
//	          （#6733 起，架值 98 / 96）；全程 21 击没有一条受击动作 m18、也没有出招。死亡：InParry=0
//	          （#7256）→ m24 29（#7257）→ 0x2D LastParryTime, ParryRatio=98, Dead=1, LastObject=0,
//	          BufferInfo1="", …（#7266）
//	变身 boss bossborn003003（1349，722.831 秒起）：没出招时挨击 → InParry=1，末击后 3.45 秒
//	          InParry=0，松架后 0～1 秒 CurSkillID=技能包技能（Npc_born_mscz03；#12128 → #12129、
//	          #12583 → #12594、#13352 → #13365），预备 3 秒才 m20；出招中挨击不架（#12368）；被带
//	          受控的技打断时 State="" → CurSkillID="" → m189（#13414–#13416）。其余 13 手都是
//	          default_normal_skill（起手间隔 1.7～9.3 秒，没解出规律）。架值挨 112 / 120 的击 → 83，
//	          之后每 0.9 秒 +3；松架后的第一帧架值带 BufferInfo1=""（#12153）
//	迟谷 bossborn003001（AI 编辑包 1327）：全程不架；普攻与技能包技能混着出（AI 编辑包的节拍没建模）
//
// 判据（模板列）：BossNpc（AITemplate 7）且没有 AIEditorPackID 的才架——三场样本都合，别的怪不动。
// 架值：举架那一击不扣，之后每被架住一击扣 max(2, round(伤害×0.14))，每 0.9 秒 +3 回到 100。
// 松架＝最后一记被架住的击之后 3.45 秒；架着不出招，松架后同一拍接着决策，下一手换成技能包技能
// （npcai.go nbCast：只有这一手摆预备动作、到点才 m20），之后照技能表轮。
//
// 没做的：ParryCD（003 模板有；官服后几段隔 20～40 秒才再架，没解出算法——这里没出招时挨击就架）；
// 韩枫样本架值回满是一帧到 100（这里按 +3 一格一格回）；AI 编辑包的节拍（迟谷）与普攻的起手间隔。

import (
	"math"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// npcParryBuff BuffInParry 的静态号（同 NPC 对打的 npcDuelBuffInParry）。
const npcParryBuff = 0x11CE

const (
	npcParryHold      = 3450 * time.Millisecond // 松架：最后一记被架住的击之后
	npcParryRegenStep = 900 * time.Millisecond  // 架值回复节拍
	npcParryRegen     = 3                       // 每拍回的架值（百分比）
	npcParryCostMin   = 2                       // 被架住一击至少扣的架值
)

// npcParryCostPer 被架住一击扣的架值＝max(npcParryCostMin, round(伤害×它))。
const npcParryCostPer = 0.14

// npcParry 对玩家架招的在身状态（f.mu 护；懒建）。
type npcParry struct {
	on      bool      // 架着
	ratio   int32     // 架值（百分比）
	lastAt  time.Time // 最后一记被架住的击
	seq     int       // 定时器代次：再挨一击 / 死亡时递增，排着的旧定时器空转
	slot    bool      // BufferInfo1 上还挂着 BuffInParry（松架后的第一帧架值把它清掉）
	first   bool      // 掉血帧是举架那一击的（HPRatio → BufferInfo1 → HitHPRatio，不带架值列）
	take    int       // 这一击扣掉的架值（hitNPC 记、掉血帧取走；0＝掉血帧不带架值列）
	died    bool      // 架着死的（死亡帧带 LastParryTime / ParryRatio / BufferInfo1=""）
	ticking bool      // 架值回复有一拍排着（不重复排；再挨一击作废后排新的）
	counter bool      // 松架后的第一手换成技能包技能（nbCast 取走；脱战作废）
}

func (f *npcFighter) parryLocked() *npcParry {
	if f.parry == nil {
		f.parry = &npcParry{ratio: 100}
	}
	return f.parry
}

// npcParryCapable 对玩家架不架招：BossNpc、没配 AI 编辑包、不是不还手的。
func npcParryCapable(f *npcFighter) bool {
	return f.spawn.Script == "BossNpc" && strings.TrimSpace(f.spawn.Template["AIEditorPackID"]) == "" && !passive(f.spawn)
}

// npcParryOnLocked 此刻架着。调用方持 f.mu。
func npcParryOnLocked(f *npcFighter) bool {
	return f.parry != nil && f.parry.on
}

// npcParryCounterLocked 这一手是不是松架后的那一手（是就取走标记，换成技能包技能——官服变身 boss
// 三次都是松架后 0～1 秒出它，其余都是普攻）。调用方持 f.mu。
func (f *npcFighter) npcParryCounterLocked() bool {
	if p := f.parry; p != nil && p.counter {
		p.counter = false
		return true
	}
	return false
}

// npcParryTakeLocked 玩家非致死的一击打在 f 身上（dealt＝实际掉血）：架着的续架并扣架值，没架的
// 架上（出招中不架，官服 #12368；受控在身不架，#14224–#14290）。返回（这一拍要不要发 InParry=1，
// 架招状态的代次；0＝没架）。调用方持 f.mu；发帧与排定时器在锁外（npcParrySchedule）。
func (f *npcFighter) npcParryTakeLocked(dealt int, now time.Time) (bool, int) {
	if !npcParryCapable(f) || f.cast != nil || npcControlledLocked(f) {
		return false, 0
	}
	p := f.parryLocked()
	p.seq++
	p.ticking = false
	p.lastAt, p.take, p.first = now, 0, false
	if p.on {
		p.take = max(npcParryCostMin, int(math.Round(float64(dealt)*npcParryCostPer)))
		p.ratio = max(p.ratio-int32(p.take), 0)
		return false, p.seq
	}
	p.on, p.first, p.slot = true, true, true
	return true, p.seq
}

// npcParryDieLocked 架着被打死：记下死亡帧要带的列、作废排着的定时器。调用方持 f.mu。
func (f *npcFighter) npcParryDieLocked() bool {
	p := f.parry
	if p == nil || !p.on {
		return false
	}
	p.on, p.seq, p.died, p.first, p.take = false, p.seq+1, true, false, 0
	return true
}

// npcParrySchedule 排松架与架值回复（seq＝npcParryTakeLocked 给的代次）。
func (s *Server) npcParrySchedule(f *npcFighter, seq int) {
	s.after(npcParryHold, func() { s.npcParryEnd(f, seq) })
	s.npcParryRegenArm(f, seq)
}

// npcParryRegenArm 排下一拍架值回复（已有一拍排着的不重复排）。
func (s *Server) npcParryRegenArm(f *npcFighter, seq int) {
	f.mu.Lock()
	if f.dead || f.parry == nil || f.parry.seq != seq || f.parry.ticking {
		f.mu.Unlock()
		return
	}
	f.parry.ticking = true
	f.mu.Unlock()
	s.after(npcParryRegenStep, func() { s.npcParryRegenTick(f, seq) })
}

// npcParryEnd 松架到点：这一代没被后面的一击作废 → InParry=0，松架后的那一拍架值把 BufferInfo1
// 清掉，接着决策一次（官服 #12128 → #12129：松架同一拍起手，下一手是技能包技能）。
func (s *Server) npcParryEnd(f *npcFighter, seq int) {
	f.mu.Lock()
	p := f.parry
	if f.dead || p == nil || p.seq != seq || !p.on {
		f.mu.Unlock()
		return
	}
	p.on, p.counter = false, true
	f.mu.Unlock()
	s.npcBroadcast(f, npcProperty(f, "InParry", entergen.Int32Value(0)))
	s.npcParryRegenArm(f, seq)
	s.npcThink(f)
}

// npcParryRegenTick 架值回复一拍：没满 +3；松架后的第一拍顺手把 BufferInfo1 的 BuffInParry 清掉
// （官服 #12153：BufferInfo1="" → ParryRatio）。还有要发的就接着排。
func (s *Server) npcParryRegenTick(f *npcFighter, seq int) {
	f.mu.Lock()
	p := f.parry
	if f.dead || p == nil || p.seq != seq {
		f.mu.Unlock()
		return
	}
	p.ticking = false
	var props []entergen.IndexedProperty
	if p.slot && !p.on {
		p.slot = false
		props = append(props, entergen.NamedProperty("BufferInfo1", entergen.StringValue("")))
	}
	if p.ratio < 100 {
		p.ratio = min(p.ratio+npcParryRegen, 100)
		props = append(props, entergen.NamedProperty("ParryRatio", entergen.Int32Value(p.ratio)))
	}
	f.mu.Unlock()
	if len(props) == 0 {
		return
	}
	s.npcBroadcast(f, npcAllProps(f, props...))
	s.npcParryRegenArm(f, seq)
}

// npcParryHurtProps 架着的掉血帧的列（调用方持 f.mu；取走这一击记下的 first / take）：
// 举架那一击 HPRatio → BufferInfo1 → HitHPRatio；之后每一击 LastParryTime → ParryRatio → HPRatio
// → [HitHPRatio]。withHit＝这一帧要不要带 HitHPRatio。ok＝这一帧按架的形发。
func (f *npcFighter) npcParryHurtProps(ratio, hit int32, withHit bool) (props []entergen.IndexedProperty, ok bool) {
	p := f.parry
	if p == nil || !(p.first || p.take > 0) {
		return nil, false
	}
	first, at := p.first, p.lastAt
	p.first, p.take = false, 0
	if first {
		return []entergen.IndexedProperty{
			entergen.NamedProperty("HPRatio", entergen.Int32Value(ratio)),
			entergen.NamedProperty("BufferInfo1", entergen.StringValue(npcBuffSlot(npcParryBuff, f, nil, time.Time{}))),
			entergen.NamedProperty("HitHPRatio", entergen.Int32Value(hit)),
		}, true
	}
	props = []entergen.IndexedProperty{
		entergen.NamedProperty("LastParryTime", entergen.Int64Value(at.Unix())),
		entergen.NamedProperty("ParryRatio", entergen.Int32Value(p.ratio)),
		entergen.NamedProperty("HPRatio", entergen.Int32Value(ratio)),
	}
	if withHit {
		props = append(props, entergen.NamedProperty("HitHPRatio", entergen.Int32Value(hit)))
	}
	return props, true
}
