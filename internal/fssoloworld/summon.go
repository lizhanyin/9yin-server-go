package fssoloworld

// summon.go 技能召唤物：魅影剑法的「魅影分身」。官服定版见
// docs/official/魅影剑法魅影分身官服定版.md——分身是服务端生成的 NPC（NpcType=305、模板
// NPC_myjf*），客户端按普通 NPC 渲染（模型 worldnpc1183 ＋ 武器特效 s_r_225）。
//
// 两件事：生成（什么时候出、落在哪、建档帧、谁看得见、离场）与出招（分身按 AI 表延时出 _npc 招、
// 逐拍落地：对外的帧里攻方是分身，伤害 / 受控 / 击杀归属算主人的）。
//
//	时机   01 暗香疏影 / 04 杯弓蛇影 / 08 鬼步斩影：主招起手同刻（受理帧落地之后；官服
//	      T0 − m20 起手 −0.04~+0.06 秒）。02 敛影逃形：主招末击那一拍（官服是三击的第三击
//	      ＝「施招完毕收身跳闪」；本仓招式表产物里 CS_jl_shuangci02 只有 833ms 一拍，按
//	      末击认）。两处都挂在索敌之前——主招打空分身照样出（定版 §二.2）。
//	落点   目标当时的服务端位置与朝向（官服逐厘米一致，§四）。目标服务端不认得不出了
//	      （官服主招落空 / 目标走开时 5~13 米偏移的规则未定，§八）。
//	建档   与 GM 木桩同一条动态对象路（对象号现取、npcfeed 0x28 帧），帧里多主人两行
//	      （Master / MasterObj / SummonPlayer）与出生比值；Level＝主招层数（§六）。
//	可见   建档帧发给同场景已进场、半径内的玩家（官服样本是旁观者视角，§三），并记进他们的视口
//	      簿记（npcVisible）——分身对象上的帧按簿记找人（npcBroadcast），视口对账对所有人都保持
//	      它可见（pinDynamics）。半径模式下（真机 env.server 开着 NINEYIN_NPC_RADIUS=150）玩家一
//	      移动就对一遍账，簿记里不在摆放表、又没人钉住的对象会被当成「已出圈」——发一条 own 按
//	      固定段公式算的 0x0E（官服形态的 own 是独立序列号，客户端不认）、簿记又被清掉，分身留成
//	      鬼影（真机 2026-12-19：建档的下一帧就是这条 0x0E）。离场的 0x0E 发给簿记里还有它的
//	      玩家（不看此刻离多远；中途换了场景的不发）。
//	战斗体 只当帧主体，不进世界的战斗体表（fighterFor）：对外的帧里攻方写分身、公共帧（m205）按
//	      「谁看得见分身」广播，都认这个主体；进了表，脚本的范围枚举（combatWorld.Around——怪的
//	      范围技找目标）就会把分身当目标打。它登记在 dynamic 登记表里（主人名下、summon 标记）：
//	      到期 / 主人离场 / GM 清木桩都走 releaseDynamic；主人的范围技索敌会查到它，模板是
//	      CommonNpc（非战斗类）、CantBeAttack=1，索敌按不可攻击滤掉。
//	出招   生成后按 AI 表延时出 _npc 招（定版 §2.4：01 1000ms / 02 1500ms / 04 先 05_npc、末击后
//	      500ms 接 04_npc / 08 800ms），出招帧发在分身对象上（CurSkillID → m20），各拍按招式表的
//	      判定帧落地，末击清 CurSkillID。每一击走玩家命中链（landSkillHits），分身当「替身」
//	      （frameSink.actor）：对外的帧里攻方是分身（官服同：m205 / m18 / m24 的来源位）；结算与
//	      只发给本人的帧还是主人的——伤害按 _npc 招的计算包取行（层数＝主招层数，同 AI 表）、
//	      怒 / 战意 / 连击 / 关系行 / 击杀归属记主人（分身不可被攻击，受击者的还击关系记主人才
//	      讲得通）。不走 NPC 命中链（npcResolveHit）：那是「怪打人」的语义（致命伤钳到 1 点）。
//	离场   在场上限到了发 0x0E（官服出招收尾 0x21 停止记录 → 0x0E，§3.3）。
//
// shortcut: 晚进半径的玩家拿不到在场分身的补档（分身只活几秒；官服像是有的，§3.3）——补档要
// npcReconcile 把登记表里在场的召唤物并进「新进视口」。分身给受击者挂的状态（疏影）来源位写的是
// 主人（触发引擎按载体归属挂）。08 的连锁段（m24 71）没发、01 的出生 buff（363B）没挂。

import (
	"os"
	"strconv"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// summonEnv off＝技能不召分身（真机 A/B）。
const summonEnv = "NINEYIN_SUMMON"

func summonEnabled() bool { return os.Getenv(summonEnv) != "off" }

// summonSpec 一个主招怎么召分身。
type summonSpec struct {
	configID string        // 分身配置号（CommonNpc.xml，NpcType=305）
	lastHit  bool          // true＝主招末击那一拍；false＝起手同刻
	life     time.Duration // 在场上限
	steps    []summonStep  // 出招的各段
}

// summonStep 分身出招的一段。
type summonStep struct {
	skill string        // _npc 招
	delay time.Duration // 距上一段末击的延时（首段＝距生成；AI 表 OpDifTime，定版 §2.4）
	beat  time.Duration // >0＝动作在招式表里没有判定帧时用的单拍（08 的 qzj_07_1：实测 +0.09~0.21 秒）
}

// mirrorImageOf 魅影召唤表：只有 01 / 02 / 04 / 08 召 NPC（03 是自身幻化、05 / 06 / 07 是
// 状态，定版 §2.2）；配置号跟模板走——04 的分身是两段连招，配置号叫 NPC_myjf01。女号 _f
// 变体线上没观测到、触发条件未定，不取。
//
// shortcut: 在场上限取官服「建档 → 离场」折算到生成时刻的中位数（01≈6.0s / 02≈2.0s / 04≈3.1s /
// 08≈3.0s，定版 §四 §五），各段末击都落在它之前（最晚是 01 的 5.5s）；官服由出招收尾定，这里是
// 定时的——要跟官服对齐就改成末击后按型固定延时。
var mirrorImageOf = map[string]summonSpec{
	"CS_jh_myjf01": {configID: "NPC_myjf", life: 6 * time.Second,
		steps: []summonStep{{skill: "CS_jh_myjf01_npc", delay: time.Second}}},
	"CS_jh_myjf02": {configID: "NPC_myjf02", lastHit: true, life: 2 * time.Second,
		steps: []summonStep{{skill: "CS_jh_myjf02_npc", delay: 1500 * time.Millisecond}}},
	"CS_jh_myjf04": {configID: "NPC_myjf01", life: 3100 * time.Millisecond,
		steps: []summonStep{{skill: "CS_jh_myjf05_npc", delay: time.Second}, {skill: "CS_jh_myjf04_npc", delay: 500 * time.Millisecond}}},
	"CS_jh_myjf08": {configID: "NPC_myjf04", life: 3 * time.Second,
		steps: []summonStep{{skill: "CS_jh_myjf08_npc", delay: 800 * time.Millisecond, beat: 150 * time.Millisecond}}},
}

// mirrorImageRatio 分身出生比值（HPRatio / ParryRatio / HitHPRatio）：官服建档帧里只由主招
// 层数决定，见过的就这 6 档（定版 §六）；其余层数没样本，按满值发。
var mirrorImageRatio = map[int][3]int32{
	3: {82, 85, 82}, 6: {60, 66, 60}, 8: {52, 59, 52},
	9: {47, 54, 47}, 10: {45, 53, 45}, 12: {37, 45, 37},
}

// summonTemplateOverrides 分身模板列覆写：头顶名（模板行没带 Name，名字表 stringname_npc
// 里 Npc_myjf*＝魅影分身）与官服建档帧的 Photo。
var summonTemplateOverrides = map[string]string{
	"Name":  "魅影分身",
	"Photo": `icon\monster\monster095.png`,
}

// summonStore 分身模板 / 战斗表的装载口（线上＝数据根；测试换手搓的行——仓内 testdata 没有
// 这族模板）。
var summonStore = npcfeed.LoadStore

// summonAtCast 主招受理之后（起手同刻）：召在起手的那几招。
func (s *Server) summonAtCast(pl *Player, def skilldata.Definition, cast skillCast) {
	if spec, ok := mirrorImageOf[def.ID]; ok && !spec.lastHit {
		s.summon(pl, def, cast, spec)
	}
}

// summonAtHit 主招每一击的节拍上（last＝这一击是不是末击）：只在末击那一拍召的那几招。
// 调用方在索敌之前调——打空照样出。
func (s *Server) summonAtHit(pl *Player, def skilldata.Definition, cast skillCast, last bool) {
	if spec, ok := mirrorImageOf[def.ID]; ok && spec.lastHit && last {
		s.summon(pl, def, cast, spec)
	}
}

// summon 按主招的层数与目标此刻的位姿合成一只分身并放进场景。调用方不持 combatState.mu。
func (s *Server) summon(pl *Player, def skilldata.Definition, cast skillCast, spec summonSpec) {
	if !summonEnabled() {
		return
	}
	target := s.resolveSkillTarget(pl, &cast)
	if !target.known {
		return
	}
	templates, combat, err := summonStore(npcfeed.ResolveRoot())
	if err != nil {
		s.trace("summon: %s 模板装载不可用: %v", def.ID, err)
		return
	}
	// Level＝主招层数（定版 §六）：覆写战斗行的 Level，帧里取的就是它。
	layer := castSkillLevel(pl, def.ID)
	spawn, err := npcfeed.SpawnFromTemplate(templates, combat, spec.configID, summonTemplateOverrides,
		map[string]string{"Level": strconv.Itoa(layer)}, 0,
		float32(target.pos[0]), float32(target.pos[1]), float32(target.pos[2]), target.orient)
	if err != nil {
		s.trace("summon: %s 生成 %s 失败 client=%d: %v", def.ID, spec.configID, pl.Conn1, err)
		return
	}
	master, ratio := pl.wireIdent().orFixed(), mirrorImageRatio[layer]
	spawn.Summon = &npcfeed.SummonInfo{Master: pl.Name, MasterObjectID: master.objectID, MasterOwnerID: master.ownerID,
		HPRatio: ratio[0], ParryRatio: ratio[1], HitHPRatio: ratio[2]}
	s.summonSpawn(pl, spawn, spec, cast, layer)
}

// summonViewers 建档帧的收件人：同场景、已进场的在线玩家，半径模式下只留半径内的（同 npcRespawn）。
func (s *Server) summonViewers(scene string, spawn npcfeed.Spawn) []*Player {
	radius := npcRadius()
	var out []*Player
	for _, pl := range s.players.Snapshot() {
		pl.npcMu.Lock()
		ok := pl.State == PlOnline && pl.npcScene == scene && pl.npcVisible != nil &&
			(radius <= 0 || dist2(pl.npcPos, spawn) <= radius*radius)
		pl.npcMu.Unlock()
		if ok {
			out = append(out, pl)
		}
	}
	return out
}

// summonSpawn 把分身放进场景：对象号现取，建档帧发给同场景已进场、半径内的玩家（同 npcRespawn），
// 排好它的招（summonAct），在场上限到了离场。
func (s *Server) summonSpawn(pl *Player, spawn npcfeed.Spawn, spec summonSpec, cast skillCast, layer int) {
	scene := playerScene(pl)
	if scene == "" || !s.npcEntered(pl) {
		return
	}
	var err error
	if spawn.ObjectID, spawn.OwnerID, err = s.allocDynamicIdent(scene); err != nil {
		s.trace("summon: %s 取对象号失败 client=%d: %v", spawn.ConfigID, pl.Conn1, err)
		return
	}
	frames, err := npcfeed.Frames([]npcfeed.Spawn{spawn}, npcForm())
	if err != nil {
		s.trace("summon: %s 建档帧编码失败: %v", spawn.ConfigID, err)
		return
	}
	viewers := s.summonViewers(scene, spawn)
	// 登记在主人名下（到期 / 主人离场 / GM 清木桩都走 releaseDynamic）并标成召唤物（视口对账对所有人
	// 保持可见）；收到建档帧的人记进视口簿记——分身对象上的帧按簿记找人（npcBroadcast）。
	s.dynamic.add(&dynamicObject{spawn: spawn, owner: persistKey(pl.Conn1, pl.Conn2), scene: scene, summon: true})
	for _, other := range viewers {
		other.npcMu.Lock()
		other.npcVisible[spawn.ObjectID] = true
		other.npcMu.Unlock()
		for _, frame := range frames {
			s.sendToClient(other, frame)
		}
	}
	s.trace("summon: %s 生成 client=%d obj=%X at (%.2f, %.2f, %.2f)",
		spawn.ConfigID, pl.Conn1, spawn.ObjectID, spawn.X, spawn.Y, spawn.Z)
	s.summonAct(summonActor{master: pl, npc: &npcFighter{spawn: spawn, scene: scene}, cast: cast}, layer, spec)
	s.after(spec.life, func() { s.releaseDynamic(spawn.ObjectID, true) })
}

// summonActor 一只出招中的分身：主人、它的战斗体（帧主体，见文件头「战斗体」）与主招的目标（各拍
// 共用）。主人下了线或换了场景、分身已被注销（主人离场时随他名下的对象一并注销——就算几秒后回到
// 同一场景，也不该接着打），在途的各拍就不落。
type summonActor struct {
	master *Player
	npc    *npcFighter
	cast   skillCast
}

func (s *Server) summonLive(a summonActor) bool {
	if a.master.State != PlOnline || playerScene(a.master) != a.npc.scene {
		return false
	}
	_, here := s.dynamic.spawnOf(a.npc.scene, a.npc.spawn.ObjectID)
	return here
}

// summonAct 给分身排招（定版 §2.4 AI 表 / §五）：每一段延时到了起手，后一段排在前一段末击之后。
// _npc 招不在技能目录里（数据根缺这一族）就不出，分身照常离场。
func (s *Server) summonAct(a summonActor, layer int, spec summonSpec) {
	lua := s.combatLua()
	if lua.skills == nil {
		return
	}
	at := time.Duration(0)
	for _, step := range spec.steps {
		at += step.delay
		def, err := lua.skills.Definition(step.skill, layer)
		if err != nil {
			s.trace("summon: %s 取 %s（%d 层）定义失败: %v", a.npc.spawn.ConfigID, step.skill, layer, err)
			return
		}
		action := def.ID
		if len(def.Flow.HitActions) > 0 {
			action = def.Flow.HitActions[0] // m20 动作名可与技能名不同（04 分身第一击是 CS_jh_myjf05，定版 §3.2）
		}
		plan := s.skillHitPlan(action, def)
		if step.beat > 0 {
			plan = hitPlan{times: []time.Duration{step.beat}, stagger: []bool{true}, action: action, hurt: 1}
		}
		if !plan.valid() {
			s.trace("summon: %s 的 %s（%s）没有判定帧，不出", a.npc.spawn.ConfigID, step.skill, action)
			return
		}
		s.after(at, func() { s.summonCast(a, def, action, plan) })
		at += plan.last()
	}
}

// summonCast 分身起手：出招帧发在分身对象上（CurSkillID → m20；官服 §3.2——单体技的 m20 带主招
// 目标，范围技的目标位是空），再登记各拍（summonStrike）。_npc 招不挂技能脚本：技能辅助对象
// 只在招挂了脚本时才建（伤害脚本要拿它）。
func (s *Server) summonCast(a summonActor, def skilldata.Definition, action string, plan hitPlan) {
	if !s.summonLive(a) {
		return
	}
	aim := entergen.CustomObject(0, 0)
	if def.HitShape.Kind == 0 && a.cast.hasTarget {
		aim = targetValue(a.cast.targetKey())
	}
	m20, err := entergen.CustomMessageFrame(20, entergen.CustomObject(a.npc.spawn.ObjectID, a.npc.spawn.OwnerID),
		entergen.CustomString(action), aim, entergen.CustomInt(0), entergen.CustomFloat32(0))
	if err != nil {
		s.trace("summon: %s 出招帧编码失败: %v", def.ID, err)
		return
	}
	s.npcBroadcast(a.npc, npcProperty(a.npc, "CurSkillID", entergen.StringValue(def.ID)), m20)
	var skillObj uint64
	if def.LuaScript != "" {
		skillObj = s.registerAux(&auxObject{kind: script.HelperSkill, config: def.ID, script: def.LuaScript,
			def: def, props: map[string]script.Value{}, records: map[string][][]script.Value{}}).ID
	}
	for i := range plan.times {
		index := i + 1
		s.after(plan.times[i], func() { s.summonStrike(a, def, plan, index, skillObj) })
	}
}

// summonStrike 分身的一击落地：走玩家命中链（landSkillHits），分身当替身（对外的帧里攻方是它）、
// 索敌圆心＝分身站位；末击之后收招（清 CurSkillID、注销技能辅助对象）。
func (s *Server) summonStrike(a summonActor, def skilldata.Definition, plan hitPlan, index int, skillObj uint64) {
	last := index == len(plan.times)
	if last && skillObj != 0 {
		s.combatMu.Lock()
		delete(s.aux, skillObj)
		s.combatMu.Unlock()
	}
	if !s.summonLive(a) {
		return
	}
	st := &a.master.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, a.master)
	st.beat, st.beats = index, len(plan.times) // 触发表 firsthit / lasthit（同 resolveSkillHit）
	st.mu.Unlock()
	defer func() {
		st.mu.Lock()
		st.beat, st.beats = 0, 0
		st.mu.Unlock()
	}()
	spawn := a.npc.spawn
	pos := [4]float64{float64(spawn.X), float64(spawn.Y), float64(spawn.Z), float64(spawn.Orient)}
	s.landSkillHits(a.master, def, a.cast, plan, index, skillObj, pos, a.npc)
	if last {
		s.npcBroadcast(a.npc, npcProperty(a.npc, "CurSkillID", entergen.StringValue("")))
	}
}
