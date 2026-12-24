package fssoloworld

// relive.go 倒地之后的三件事：重伤内力流失、救治、复活（2026-12-18）。
//
// 官服帧（资料\队伍.pcapng，B 线看倒地的 A；解码 tmp/pvp/b_injury_window.txt / b_cure_window.txt）：
//
//	内力流失  3115.148 A 被打成重伤（pvp.go hitPlayer）之后，对端每秒收一帧 0x2D
//	          MPRatio：3116.173 99 → 3117.235 98 → … → 3131.330 85（约 1 秒 1%）。
//	          本人线路上的帧见下面 复活.pcapng。
//	救治      3121.354 / 3125.904 / 3128.503 C2S m431 选中 A，各跟一条 C2S m290
//	          [7, 1, obj(A)]（CLIENT_CUSTOMMSG_RELIVE；7＝救治、1＝救治重伤的人、末位是目标）。
//	          三次官服线路上都没有可见应答，A 的 buff 槽 3115.313 → 3132.010 没变：B 刚把 A
//	          打倒，过不了救治的条件，服务端静默丢弃（这里同样只留痕不应答）。
//	休克      3131.832 B 再打一招 → A 休克，3132.010 0x2D MPRatio=0 Dead=1（pvp.go）。
//
// 官服帧（资料\复活.pcapng，2026-12-19；倒地的本人线路 羿楚楚 03026b34/00cd7fa3，解码
// tmp/relivecap：pcapdump → batchdump → dump3.py）：
//
//	流失（本人） 259.493 重伤后约每秒一拍、每拍上限的 1%（331 → 3 点）：〔MPRatio 只在比值变时 →
//	          MP → m24 [本人, 19, 这一步流失的数额]〕。
//	重伤中挨打 不掉血、不直接休克：这一击的伤害转成内力流失（m24 19 的数额就是攻方那一击的
//	          伤害——弱号普攻 4–8 / 重击 5–8 / 强号普攻 103–133，与它们站着时 m24 17 的掉血同量级；
//	          数额不按剩余内力截断），受击照常 SP+1；内力流到 0 才休克（271.828：剩 1 点 → 一击 7
//	          → MP=0）。队伍包里「一击即休克」是那一击的伤害大过剩余内力。
//	休克（本人） SP=0 → Dead=1 → 关系表清空 → 清 buff（m169 1 …）→〔挨打那一种：m24 [本人, 29,
//	          击杀者]〕→ HitHPRatio=0 → HitHP=0 → LogicState=120（最后）。
//	复活      m290 [类型, 0.0, '']（第 2 值是浮点 0、末位空串）：
//	          就近  37.837 m290 [2] → 37.934 m25 5000（读条＝relive.ini NearRelive NeedTime 5 秒）
//	                → 42.911 m187 [本人]（custom_goto 传送过场）→ 0x1F 落到本场景最近的复活点 →
//	                起身簇；
//	          原地  280.325 m290 [1] → 280.903 CapitalType1 → consum_capital_limit →
//	                TodayCapitalLeave1 → 起身簇（休克价 8000 文，与客户端算价一致）；
//	          回城  346.445 m290 [0] → 347.018 ReliveCount=0 → m187 → 0x1F 落到绑定的复活点 → 起身簇；
//	          起身簇  Dead=0 → LogicState=0 → HitHPRatio → HitHP → HPRatio → HP → MPRatio → MP →
//	                m1 [1, "8603"]（「疗伤成功」）→ m154 [本人, 类型] → 附带 buff 的挂载簇 →
//	                〔ReliveCount → DailyReliveCount：只在原地 / 痊愈的末尾〕。
//	登录      倒着的人重登还是倒着（0x0D：Dead=1，ReliveCount / DailyReliveCount 是存档值），随后
//	          的 0x10 批发 ReliveCount=0 → DailyReliveCount=0。
//	没接的    重伤掉碎银（m1 [2, "8601", 452 / 491]，数额的算法没样本）、装备耐久下降
//	          （m1 [1, "10015"]）、碎银消费限额（consum_capital_limit / TodayCapitalLeave1）、休克时的
//	          m273 / m436（水下闭气条 / 缉拿查询）、倒地状态跨重登、原地 / 回城从 m290 到起身帧
//	          约 0.58 秒的延迟（起因没样本，这里应答即起身）。
//
// 客户端（tmp/lua_dec：form_stage_main\form_die.lua / form_die_util.lua / form_hurt_danger.lua /
// menu_game.lua / custom_handler.lua）：
//
//	重伤      LogicState=121 → form_hurt_danger：内力条绑 MP / MaxMP / MaxMPAdd、60 秒倒数、
//	          20 秒后才开「就近疗伤」（ok_btn → m289 预检 → 确认框 → m290 [2, 0]）、「呼叫
//	          救助」每 5 秒一条 m290 [7, 2]、「原地疗伤 / 原地痊愈疗伤」随时可点（m290 [1|4, 0]）。
//	休克      Dead=1 → form_die：回城修养 m290 [0] / 原地疗伤 m290 [1] / 痊愈疗伤 m290 [4] /
//	          就近疗伤 m289 → S2C 155 → 确认框 → m290 [2, 0]；180 秒不选自动发 m290 [2, 0]。
//	救治      右键重伤的人 →「救治」（menu_cure_relive_click → curetarget(1)）→ 确认框 →
//	          m290 [7, 1, 目标]。条件（form_die_util.lua cancure）：目标是玩家且 LogicState=121、
//	          自己没骑乘、自己内力比值 > 40、实力差 > −40 且 血比值 × 2 > 160 − 实力差、自己
//	          没带 buf_assist_1、目标没带 buf_assist_2 也没带 buf_hurt_assist（救治中）、
//	          距离 < 15 米。
//	复活预检  S2C custom 155 custom_relive_check(ret)：1＝特殊复活确认框，其余＝就近复活确认框
//	          （客户端 handler 表 a1[325]；现代数字路由＝(槽号 − 15) / 2，154 / 155 与 214 / 250 /
//	          435 几个已知号同一换算）。
//	复活完成  S2C custom 154 custom_relive_end(玩家, 类型)（同表 a1[323]）。
//
// 数据（数据根 share/relive，internal/relivedata）：各方式的血 / 蓝回复比例、读条、有效期与
// 附带 buff（relive.ini）；CureRelive＝HP 50% / MP 30%、读条 5 秒、重伤后 60 秒内有效。
// buff（ini/Skill/Buff_New/Buffer.xml）：buf_assist_1 救治者 60 秒、buf_assist_2 被救者 300 秒
//（期间不能再被救、也不能再呼救）、buf_hurt_assist 救治中（没写生命期＝持久，摘除型）。
//
// 没有官服样本、按保守缺省做的（待裁决）：
//	  救治受理与完成的帧（只挂 / 摘三个标记 buff，没有读条帧；「呼叫救助」m290 [7, 2] 在呼叫的人
//	  自己线路上没有任何应答，广播的帧形仍没样本，只留痕）；救治读条期间打不进结算、内力不流失；
//	  救治者读条期间走开 / 倒地 / 下线则作废；疗伤花费按客户端 form_die_util.lua
//	  get_confirm_menoy 的算法收（relive.ini 各节 NeedMoney 为空；官服样本：休克原地两次各 8000
//	  文）、「连续疗伤」两次间隔超过 30 秒从头算、每日次数按自然日；读条（NeedTime）期间再挨打
//	  / 休克照旧到点起身；回城复活没绑复活点去出生地，再没有去 relive_info.ini 的初始复活点；
//	  就近复活在没排复活点的场景去初始复活点；跨场景的就近 / 回城（官服两次都是同场景 0x1F）；
//	  每秒流失流尽的休克没有 m24 29（样本里三次都是挨打流尽）、重伤 3 秒内就休克的受击状态留到
//	  起身簇里清；PvE 仍不把玩家打倒（combatdamage.go）。
//
// 本内复活（禁地 clone062，官服 新号记录4 §3.3；活动玩法设计书 §6.1）：副本实例里 m290 [2]
// 改按 8（CloneDieRelive：读条 5 秒、回 50% 血 10% 蓝）原地起，m154 [本人,8] 之后一条 m187
// custom_goto、不换场景；m290 [11] 同形、应答 11，起身扣一颗九转通冥丸（relive.ini
// NeedItem=relive_clone_001,1）并多一条 m1 [1,'ui_clonedie_recovery_1']，背包没药不受理。
import (
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/relivedata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// 复活的应答（上行 289 / 290 在 custom.go 的消息号表）。
const (
	serverCustomReliveEnd   int32 = 154                      // custom_relive_end(玩家, 类型)
	serverCustomReliveCheck int32 = 155                      // custom_relive_check(ret)
	serverCustomGoto        int32 = 187                      // custom_goto(玩家)：传送过场画面（docs/verified/s2c-custommsg-handler-table）
	reliveTipDone                 = "8603"                   // 「疗伤成功」（systeminfo.idres）
	reliveTipClonePill            = "ui_clonedie_recovery_1" // 服药提示（「您服用了一颗"九转通冥丸"后…」，systeminfo.idres）
)

// relive_type（form_die_util.lua RELIVE_TYPE_*；本服接 0/1/2/4/7 与禁地本内
// 复活的 8/11——那两个不在客户端 RELIVE_TYPE 表里，号取官服本内复活的应答）。
const (
	reliveReturnCity = 0  // 回城修养
	reliveLocal      = 1  // 原地疗伤（碎银）
	reliveNear       = 2  // 就近疗伤点
	reliveStrong     = 4  // 原地痊愈疗伤（官银）
	reliveCure       = 7  // 救治（第二值：1 救治别人、2 呼叫救助）
	reliveCloneHeal  = 8  // 禁地疗伤（副本实例里就地起；官服本内复活请求 2 的应答号）
	reliveClonePill  = 11 // 九转通冥丸（副本里原地起，起身时扣药）
	reliveFleeNight  = 50 // 遁入永夜（永夜城战场里原地起；官服 m154 [本人,50]，flee.go）
	cureInjured      = 1
	cureHelp         = 2
)

// 救治的三个标记 buff（ini/Skill/Buff_New/Buffer.xml）。
const (
	buffCureAssist  = "buf_assist_1"    // 救治者：在身期间不能再救
	buffCureDone    = "buf_assist_2"    // 被救者：在身期间不能再被救、不能呼救
	buffCureRunning = "buf_hurt_assist" // 被救者：救治中
)

// reliveRules relive_type → relive.ini 的节名（form_die_util.lua RELIVE_NAME）与起身事由。
// 8 / 11 是禁地本内复活的应答号（新号记录4 §3.3：请求 2、应答 8），两式共用
// CloneDieRelive 一节（读条 5 秒、回 50% 血 10% 蓝），不走复活点也不计费。
var reliveRules = map[int]struct{ section, reason string }{
	reliveReturnCity: {"ReturnCityRelive", "回城修养"},
	reliveLocal:      {"LocalRelive", "原地疗伤"},
	reliveNear:       {"NearRelive", "就近疗伤"},
	reliveStrong:     {"StrongRelive", "原地痊愈疗伤"},
	reliveCure:       {"CureRelive", "救治"},
	reliveCloneHeal:  {"CloneDieRelive", "禁地疗伤"},
	reliveClonePill:  {"CloneDieRelive", "九转通冥丸"},
	reliveFleeNight:  {"FleeInNightRelive", "遁入永夜复活"},
}

var (
	// reliveDrainPercent 重伤期每秒流失的内力（上限的百分数）。官服队伍.pcapng：3115.148
	// 重伤 → 3116.173 MPRatio=99，此后每秒 −1。
	reliveDrainPercent = rule.Int("Relive", "InjuryMPDrainPercent", "Value", 1, "重伤期每秒流失的内力（上限的百分数；官服队伍.pcapng 3116.173 起对端 MPRatio 每秒 −1）")
	// reliveDailyLimit 每天原地疗伤（含痊愈疗伤）的次数上限（客户端 MAX_RELIVE_COUNT_DAILY）。
	reliveDailyLimit = rule.Int("Relive", "DailyLocalLimit", "Value", 10, "每天原地疗伤（含痊愈疗伤）的次数上限（客户端 MAX_RELIVE_COUNT_DAILY）")
	// reliveStreakGap 两次疗伤间隔超过它，「连续疗伤」从头算（官方 ReliveModule 的 ReliveCdTime=30）。
	reliveStreakGap = rule.Duration("Relive", "StreakReset", "MS", 30*time.Second, "两次疗伤间隔超过它，连续疗伤次数从头算（官方 ReliveModule 的 ReliveCdTime=30）")
	// cureRange 救治的最大距离（米；客户端 cancure 的 MAXDISTANCE）。
	cureRange = rule.Float("Relive", "CureRange", "Value", 15, "救治的最大距离（米；客户端 form_die_util.lua cancure）")
	// cureMinMPRatio 救治者的内力比值须高于它（客户端 cancure）。
	cureMinMPRatio = rule.Int("Relive", "CureMinMPRatio", "Value", 40, "救治者的内力比值须高于它（客户端 form_die_util.lua cancure）")
)

// reviveOpts 起身后的血 / 蓝与这次起身的来路。
type reviveOpts struct {
	reason string
	hp     int // 起身后的血（≤0＝回满）
	mp     int // 起身后的蓝（≤0＝回满）
	// relive 客户端的复活请求（≥0）：帧尾补 S2C 154 relive_end；原地 / 痊愈计一次疗伤。
	// <0＝不是客户端的复活请求（gm relive / 机器人起身 / 救愈），不发 154、不计数。
	relive int
	// tip 起身簇里「疗伤成功」之后、154 之前补发的提示键（九转通冥丸的
	// ui_clonedie_recovery_1，官服在 m154 之前；空＝没有）。
	tip string
}

// reliveData 复活数据目录（进程级缓存；数据根同技能目录的解析，缺席只剩内建规则）。
func (s *Server) reliveData() *relivedata.Catalog {
	if !reliveDataCache.loaded {
		reliveDataCache.loaded = true
		reliveDataCache.data = relivedata.Shared(npcfeed.ResolveRoot())
	}
	return reliveDataCache.data
}

var reliveDataCache struct {
	loaded bool
	data   *relivedata.Catalog
}

// reliveRule 某种方式的规则（relive.ini；缺节回落内建）。
func (s *Server) reliveRule(reliveType int) relivedata.Rule {
	r, _ := s.reliveData().Rule(reliveRules[reliveType].section)
	return r
}

// ---- 内力流失 ----

// injuryDrainStep 重伤这一拍要流失的内力（上限的百分数，至少 1 点）。
func injuryDrainStep(maxMP int) int {
	return max(1, maxMP*reliveDrainPercent/100)
}

// drainInjuryMP 重伤的人内力流失 amount 点（调用方持 combatState.mu）：每秒一拍（skill.go
// combatTick）或挨的一击（pvp.go damageVictim）。蓝扣到 0 为止，m24 19 带的数额不截断（官服
// 复活.pcapng 340.624：剩 35 点、m24 19 133）。返回本人的〔MPRatio 只在比值变时 → MP →
// m24 [本人, 19, 数额]〕；蓝已是 0（没得可流）不发。
func drainInjuryMP(victim *Player, st *combatState, amount int) [][]byte {
	if amount <= 0 || st.mp <= 0 {
		return nil
	}
	maxMP, before := playerMaxMP(victim), st.mp
	st.mp = max(before-amount, 0)
	b := &frameBuilder{ident: victim.wireIdent()}
	if r := mpRatio(st.mp, maxMP); r != mpRatio(before, maxMP) {
		b.prop("MPRatio", entergen.Int32Value(r))
	}
	b.prop("MP", entergen.Int32Value(int32(st.mp)))
	b.custom(24, playerValue(victim), entergen.CustomInt(19), entergen.CustomInt(int32(amount)))
	return b.frames
}

// ---- 休克 ----

// shockVitalsLocked 休克的生存值归零（调用方持 victim 的 combatState.mu）：怒归零、Dead=1；内力
// 归零的帧在流失帧里已经发过（drainInjuryMP），这里只把值落定。官服 复活.pcapng 271.828 本人
// 线路：m24 19 → SP=0 → Dead=1。进行中的救治一并记作收走（buf_hurt_assist 随清 buff 摘）。
func (s *Server) shockVitalsLocked(vst *combatState, vpriv propEmitter) {
	vst.mp, vst.live.hitHP = 0, 0
	// 受击状态的标记（hurtShown）不清：重伤 3 秒内就休克的，起身簇里补 State=""（revivePlayer）。
	vst.live.hitShown, vst.live.cureBy = hpRatio(0, vst.live.maxHP), nil
	if vst.live.sp != 0 {
		vst.live.sp = 0
		vpriv("SP", entergen.Int32Value(0))
	}
	vpriv("Dead", entergen.ByteValue(1))
	vpriv("CantAttack", entergen.ByteValue(0)) // 重伤簇里手工置的 1（pvp.go），不随 buff 摘
}

// shockPlayer 内力流尽的休克（流失帧由调用方排在本簇之前）：只有本人这一面；挨打流尽的那一种
// 在 pvp.go hitPlayer（另有 m24 29 等）。帧序照官服本人线路（复活.pcapng 271.828）：SP=0 →
// Dead=1 → 关系行删 → 作废在途施放 / 松架 → 清 buff → 淤血线归零 → LogicState=120；机器人照旧
// 排自动起身。
func (s *Server) shockPlayer(victim *Player) {
	sink := s.sinkFor(victim)
	vpriv := func(name string, value entergen.PropertyValue) { sink.playerPriv(victim, name, value) }
	vst := &victim.combat
	vst.mu.Lock()
	if victim.State != PlOnline || vst.live.down != logicInjury {
		vst.mu.Unlock()
		return
	}
	vst.live.down, vst.live.downSeq, vst.live.logic = logicDied, vst.live.downSeq+1, logicDied
	vst.live.fightAt, vst.calmAt = time.Time{}, time.Time{}
	s.shockVitalsLocked(vst, vpriv)
	// 倒地期间留着的 fight_relation_rec 行此刻删（官服休克时清表，复活.pcapng 271.828 的 0x14
	// rec114，之后再加行从 row=0 起）；还击关系表留着（起身后 120s 内还手仍是正当防卫）。
	rows := &frameBuilder{ident: victim.wireIdent()}
	dropRelationsLocked(victim, vst, rows, func(fightRelation) bool { return true })
	vst.mu.Unlock()
	for _, frame := range rows.frames {
		sink.playerPrivate(victim, frame, nil)
	}
	sink.flush()
	s.cancelCastOnFall(victim, sink)
	sink.flush()
	s.releaseParryIfHeld(victim)
	s.detachPlayerBuffsWhere(victim, func(combatBuff) bool { return true })
	s.shockTail(victim, nil)
	s.armBotRelive(victim)
	s.vitalsMirror(victim, nil)
	s.trace("pvp: %s 内力流尽休克", victim.Name)
}

// shockTail 挨打流尽的休克簇收尾（帧汇冲掉、清 buff 之后；官服本人线路 复活.pcapng 271.828：清
// buff → … → m24 29 → 淤血线归零 → LogicState=120；攻方线 队伍.pcapng 3131.832：m24 29 →
// LogicState=120 → m18）。m24 29 / LogicState 公共，淤血线只给本人，m18 只给对端（本人线路 0 条）。
// 内力自己流尽的那种没有打他的人（killer 为空）：官服本人线路只有淤血线归零 → LogicState=120。
func (s *Server) shockTail(victim, killer *Player) {
	sink := s.sinkFor(victim)
	if killer != nil {
		sink.playerCustom(victim, 24, playerValue(victim), entergen.CustomInt(29), playerValue(killer),
			entergen.CustomWideString(victim.Name), entergen.CustomWideString(killer.Name))
	}
	sink.playerPriv(victim, "HitHPRatio", entergen.Int32Value(0))
	sink.playerPriv(victim, "HitHP", entergen.Int32Value(0))
	sink.playerProp(victim, "LogicState", entergen.ByteValue(logicDied))
	if killer != nil {
		sink.peerCustom(victim, 18, playerValue(victim), entergen.CustomString("hurt_half"), entergen.CustomInt(0), playerValue(killer))
	}
	sink.flush()
}

// armBotRelive 机器人倒地后 botReliveDelay 自动起身（倒地序号变了就作废）。
func (s *Server) armBotRelive(victim *Player) {
	if victim.bot == nil {
		return
	}
	seq := playerDownSeq(victim)
	s.after(botReliveDelay, func() {
		if playerDownState(victim) != 0 && playerDownSeq(victim) == seq && victim.botLive() {
			s.relivePlayer(victim, "机器人自动起身")
		}
	})
}

// ---- 起身 ----

// relivePlayer 满血满蓝起身（gm relive；机器人到点自动）：不是复活请求，不发 154、不计数。
func (s *Server) relivePlayer(pl *Player, reason string) {
	s.revivePlayer(pl, reviveOpts{reason: reason, relive: -1})
}

// revivePlayer 倒地起身的本人簇（官服 复活.pcapng 四次起身）：〔Dead=0〕→ LogicState=0 → HitHPRatio
// → HitHP → HPRatio → HP → MPRatio → MP →〔从重伤直接起身（救治 / gm）：CantAttack=0、State=""；
// 休克那条路上这两位已随清 buff 归零〕→〔m1「疗伤成功」→ S2C 154 relive_end(本人, 类型)：复活
// 请求才有〕。战斗会话收束；还击关系表留着（起身后 120s 内还手仍是正当防卫）；进行中的救治先
// 作废。原地 / 痊愈疗伤计一次疗伤，计数帧返回给调用方——官服排在附带 buff 的挂载簇之后
// （280.903）。调用方不持 combatState.mu。
func (s *Server) revivePlayer(pl *Player, o reviveOpts) [][]byte {
	if rescuer := playerCureBy(pl); rescuer != nil {
		s.cancelCure(pl, rescuer)
	}
	st := &pl.combat
	st.mu.Lock()
	if !st.live.ready || st.live.down == 0 {
		st.mu.Unlock()
		return nil
	}
	down := st.live.down
	maxMP := playerMaxMP(pl)
	if !st.mpReady {
		st.ensureVitals(pl)
	}
	hp, mp := o.hp, o.mp
	if hp <= 0 {
		hp = st.live.maxHP
	}
	if mp <= 0 {
		mp = maxMP
	}
	st.live.down, st.live.downSeq = 0, st.live.downSeq+1
	st.live.hp, st.live.hitHP = min(hp, st.live.maxHP), st.live.maxHP
	st.mp = clampInt(mp, 0, maxMP)
	st.live.logic = logicNormal
	st.live.fightAt, st.calmAt = time.Time{}, time.Time{}
	// 战意 / 怒随常态归零；原来不为 0 的补帧，不然内存值与客户端显示对不上。
	fpFrame, spFrame := st.live.fp > 0, st.live.sp > 0
	st.live.fp, st.live.sp = 0, 0
	hurt := st.live.hurtShown // 受击状态还没清就休克了：起身簇里补 State=""
	st.live.hurtShown = false
	var countFrames [][]byte
	if o.relive == reliveLocal || o.relive == reliveStrong {
		countFrames = s.reliveCountLocked(pl, st)
	}
	b := newFrameBuilder(pl)
	if down == logicInjury {
		// 从重伤直接起身（救治 / gm / 重伤里疗伤）：倒地期间留着的 fight_relation_rec 行此刻
		// 删（官服没样本；休克那条路在休克时已清）。还击关系表留着（起身后 120s 内还手仍是
		// 正当防卫）。
		dropRelationsLocked(pl, st, b, func(fightRelation) bool { return true })
	} else {
		b.prop("Dead", entergen.ByteValue(0))
	}
	b.prop("LogicState", entergen.ByteValue(logicNormal))
	st.live.hitShown = hpRatio(st.live.hitHP, st.live.maxHP)
	b.prop("HitHPRatio", entergen.Int32Value(st.live.hitShown))
	b.prop("HitHP", entergen.Int32Value(int32(st.live.hitHP)))
	st.live.hpShown = hpRatio(st.live.hp, st.live.maxHP)
	b.prop("HPRatio", entergen.Int32Value(st.live.hpShown))
	b.prop("HP", entergen.Int32Value(int32(st.live.hp)))
	b.prop("MPRatio", entergen.Int32Value(mpRatio(st.mp, maxMP)))
	b.prop("MP", entergen.Int32Value(int32(st.mp)))
	if down == logicInjury || hurt {
		if down == logicInjury {
			b.prop("CantAttack", entergen.ByteValue(0)) // 重伤簇里手工置的 1（pvp.go）
		}
		b.prop("State", entergen.StringValue(""))
	}
	if fpFrame {
		b.prop("FP", entergen.Int32Value(0))
	}
	if spFrame {
		b.prop("SP", entergen.Int32Value(0))
	}
	if o.relive >= 0 {
		b.custom(1, entergen.CustomInt(1), entergen.CustomString(reliveTipDone))
		if o.tip != "" {
			b.custom(1, entergen.CustomInt(1), entergen.CustomString(o.tip))
		}
		b.custom(serverCustomReliveEnd, playerValue(pl), entergen.CustomInt(int32(o.relive)))
	}
	st.mu.Unlock()
	s.sendFrames(pl, b.frames)
	s.vitalsMirror(pl, nil)
	s.trace("pvp: %s 起身（%s）", pl.Name, o.reason)
	return countFrames
}

// reliveCountLocked 记一次疗伤：当日次数 +1（换了一天从头算）、连续次数 +1（与上一次间隔
// 超过 reliveStreakGap 也从头算），返回两项的变化帧。调用方持 combatState.mu。
func (s *Server) reliveCountLocked(pl *Player, st *combatState) [][]byte {
	rs := &pl.roleState
	now := combatNow()
	rs.ReliveDay, rs.DailyReliveCount = time.Now().Format("2006-01-02"), rolestate.ReliveDayCount(rs)+1
	if s.streakBrokenLocked(st, now) {
		rs.ReliveCount = 0
	}
	st.live.reliveAt = now
	rs.ReliveCount++
	b := &frameBuilder{ident: pl.wireIdent()}
	// 官方表这两位是 word（216 / 215）：按 int32 发会让整批属性帧错位。
	b.prop("ReliveCount", entergen.WordValue(uint16(rs.ReliveCount)))
	b.prop("DailyReliveCount", entergen.WordValue(uint16(rs.DailyReliveCount)))
	return b.frames
}

// streakBrokenLocked 上一次疗伤到现在已超过 reliveStreakGap（本次会话没疗过时 reliveAt 是零值，
// 相减是一个极大的正数，同样算断）。间隔走战斗会话时钟（与冷却同一口径）。调用方持
// combatState.mu。
func (s *Server) streakBrokenLocked(st *combatState, now time.Time) bool {
	return now.Sub(st.live.reliveAt) > reliveStreakGap
}

// reliveStreak 连续疗伤次数（与上一次间隔超过 reliveStreakGap 按 0 算）。
func (s *Server) reliveStreak(pl *Player) int {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if s.streakBrokenLocked(st, combatNow()) {
		return 0
	}
	return int(pl.roleState.ReliveCount)
}

// reliveCost 原地 / 痊愈疗伤的花费（客户端 form_die_util.lua get_confirm_menoy：relive.ini
// 各节 NeedMoney 为空时的算法）。基价按倒地态——重伤 5 / 10、休克 8 / 16（原地 / 痊愈，
// 单位两）；连续疗伤第 3 次以内按基价，之后 基价 × (5 + (n − 3)² / 2) / 5；返回文。
// 币种：原地碎银（1；客户端允许官银代付）、痊愈官银（2）。
func reliveCost(reliveType, down, streak int) (capitalType int32, cost int64) {
	base := 0
	switch {
	case reliveType == reliveLocal && down == logicInjury:
		base, capitalType = 5, 1
	case reliveType == reliveLocal:
		base, capitalType = 8, 1
	case reliveType == reliveStrong && down == logicInjury:
		base, capitalType = 10, 2
	default:
		base, capitalType = 16, 2
	}
	if k := streak - 2; k > 0 {
		// 第 4 次起：基价 × (5 + k² / 2) / 5 ＝ 基价 × (10 + k²) / 10（k＝次数 − 3），整数算。
		return capitalType, int64(base*(10+k*k)) * 100
	}
	return capitalType, int64(base) * 1000
}

// chargeRelive 原地 / 痊愈疗伤的资费闸：当日次数到顶不受理；按连续次数算价，原地碎银
// （官银可代付）、痊愈官银，不够不受理。扣了款推余额帧（只留痕，没有拒绝帧的样本）。
func (s *Server) chargeRelive(pl *Player, reliveType, down int) bool {
	rs := &pl.roleState
	daily := rolestate.ReliveDayCount(rs)
	if daily >= int32(reliveDailyLimit) {
		s.trace("relive: %s 今日疗伤已 %d 次，到顶 client=%d", pl.Name, daily, pl.Conn1)
		return false
	}
	streak := s.reliveStreak(pl)
	capital, cost := reliveCost(reliveType, down, streak)
	payWith := capital
	switch {
	case shopCanPay(rs, capital, cost):
	case reliveType == reliveLocal && shopCanPay(rs, 2, cost):
		payWith = 2
	default:
		s.trace("relive: %s 疗伤费 %d 文不够 client=%d", pl.Name, cost, pl.Conn1)
		return false
	}
	shopPay(rs, payWith, cost)
	s.pushCapitalFrame(pl, payWith)
	return true
}

// reviveDest 就近 / 回城复活要去的地方（原地复活不传）。
func (s *Server) reviveDest(pl *Player, reliveType int) (sceneDestination, bool) {
	data := s.reliveData()
	if reliveType == reliveNear {
		scene := reliveSceneIndex(s, pl.roleState.Resource)
		if p, ok := data.Nearest(scene, pl.roleState.Position[0], pl.roleState.Position[2]); ok {
			return relivePointDest(s, p)
		}
		// 这个场景没排复活点（客户端文案「附近没有复活点」）：去初始复活点，免得起不来。
		p, _ := data.Init()
		return relivePointDest(s, p)
	}
	if p, ok := relivedata.ParsePoint(pl.roleState.RelivePositon); ok && p.Scene > 0 {
		return relivePointDest(s, p)
	}
	// 没绑复活点：回出生点（客户端文案 ui_fuhuo_nobind）；再没有去初始复活点。
	if place := s.guideBirthplace(pl); place.Scene != "" {
		return sceneDestination{Config: place.Scene, Resource: place.Resource, Position: place.Position}, true
	}
	p, _ := data.Init()
	return relivePointDest(s, p)
}

// 复活点 → 切换目的地、场景资源名 → 场景号：包级变量，测试换成夹具场景（默认走现成的换算面）。
var relivePointDest = func(s *Server, p relivedata.Point) (sceneDestination, bool) {
	return (&combatWorld{s: s}).sceneDest(p.Scene, [4]float64{p.X, p.Y, p.Z, p.Orient})
}

var reliveSceneIndex = func(s *Server, resource string) int { return s.sceneGlobalIndexOf(resource) }

// reviveByType 按复活类型起身：规则取 relive.ini（血 / 蓝比例、附带 buff）；原地 / 痊愈先过资费
// 闸（扣费帧排最前，官服 280.903）。就近 / 回城：〔回城先把连续疗伤归零——官服 347.018 起身帧最前
// 是 ReliveCount=0〕→ m187 传送过场 → 同场景先 0x1F 落到复活点（官服 42.911：m187 → 0x1F →
// 起身簇）；跨场景官服没样本，这里起身后切场景。随后起身簇 → 附带 buff → 计数帧（280.903：
// ReliveCount → DailyReliveCount 在虚弱之后）。禁地本内复活（8 / 11）不传送、不计费：起身簇
// （九转多扣药帧与服药提示）之后补一条 m187 过场（官服 新号记录4 §3.3）。没倒地（窗口早关了 /
// gm 已起身 / 读条期间另起了身 / 下线）、重伤里点回城、资费闸没过、九转的药不够都不起身，返回
// false（没有拒绝帧的样本：只留痕）。传送失败也只是留在原地，人已经起来了。
func (s *Server) reviveByType(pl *Player, reliveType int) bool {
	st := &pl.combat
	st.mu.Lock()
	down, maxHP := st.live.down, st.live.maxHP
	st.mu.Unlock()
	// 人还在不在场上比名册（断线 / 退到选角只摘名册，不改 State——companion.go 同款）。
	if down == 0 || s.players.FindByConnect(pl.Conn1, pl.Conn2) != pl {
		// 读条期间另起了身 / 下线 / 退到选角（排下去的读条到点）：空转。
		s.trace("relive: %s 没倒地或已离线，复活（类型 %d）丢弃 client=%d", pl.Name, reliveType, pl.Conn1)
		return false
	}
	spec := reliveRules[reliveType]
	if reliveType == reliveReturnCity && down != logicDied {
		return false // 回城修养只有休克窗（form_die）才有
	}
	dest, travel := sceneDestination{}, false
	if reliveType == reliveNear || reliveType == reliveReturnCity {
		if d, ok := s.reviveDest(pl, reliveType); ok {
			dest, travel = d, true
		} else {
			s.trace("relive: %s 复活点解析不出目的地，留在原地 client=%d", pl.Name, pl.Conn1)
		}
	}
	if travel && pl.bot != nil && dest.Resource != pl.roleState.Resource {
		// AI 玩家的跨场景重入要客户端回 op09 才收尾（transferPlayer 同款）：留在原地。
		s.trace("relive: %s AI 玩家不支持跨场景，留在原地 client=%d", pl.Name, pl.Conn1)
		travel = false
	}
	if reliveType == reliveReturnCity {
		s.resetReliveStreak(pl)
	}
	if travel {
		if frame, err := entergen.CustomMessageFrame(serverCustomGoto, playerValue(pl)); err == nil {
			s.sendToClient(pl, frame)
		}
		if sameSceneDestination(pl, dest) {
			if err := s.transferPlayer(pl, dest, "relive "+spec.reason); err != nil {
				s.trace("relive: %s 去复活点失败 client=%d: %v", pl.Name, pl.Conn1, err)
			}
			travel = false
		}
	}
	if reliveType == reliveLocal || reliveType == reliveStrong {
		if !s.chargeRelive(pl, reliveType, down) {
			return false
		}
	}
	ruleOf := s.reliveRule(reliveType)
	if reliveType == reliveClonePill && !s.consumeReliveItems(pl, ruleOf) {
		// 九转通冥丸起身时扣药（官服：服用一颗）；读条期间药没了就不起身（只留痕）。
		return false
	}
	maxMP := playerMaxMP(pl)
	if reliveType == reliveFleeNight {
		// 遁入永夜：过场画面在起身簇之前（官服 新号记录4 §4：m187 [本人,'FleeInNightLoading']
		// → m1 8603 → m154 [本人,50]）；不传送、不计费。
		s.activityOne(pl)(entergen.CustomMessageFrame(serverCustomGoto, playerValue(pl), entergen.CustomString("FleeInNightLoading")))
	}
	count := s.revivePlayer(pl, reviveOpts{reason: spec.reason, hp: maxHP * ruleOf.HPRate / 100,
		mp: maxMP * ruleOf.MPRate / 100, relive: reliveType, tip: cloneReliveTip(reliveType)})
	// 复活附带的 buff（relive.ini DebuffID；目录里没有的跳过）。系统挂的 buff 释放者写自己（同装备
	// buff）；虚弱的生命期在逐级行里（60 秒），照常到期。
	for _, id := range ruleOf.DebuffIDs {
		s.grantPlayerBuff(pl, id, pl)
	}
	s.sendFrames(pl, count)
	if reliveType == reliveCloneHeal || reliveType == reliveClonePill {
		// 禁地本内就地起身的过场（官服 新号记录4 §3.3：m154 [本人,类型] 之后一条
		// m187 custom_goto；不传送——人在本里原地起、不换场景）。
		if frame, err := entergen.CustomMessageFrame(serverCustomGoto, playerValue(pl)); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	if travel {
		if err := s.transferPlayer(pl, dest, "relive "+spec.reason); err != nil {
			s.trace("relive: %s 去复活点失败 client=%d: %v（已在原地起身）", pl.Name, pl.Conn1, err)
		}
	}
	s.sendRoleSave(pl)
	return true
}

// resetReliveStreak 回城修养：连续疗伤从头算、当日次数不动（官服 347.018：起身帧最前是
// ReliveCount=0，没有 DailyReliveCount）。
func (s *Server) resetReliveStreak(pl *Player) {
	st := &pl.combat
	st.mu.Lock()
	st.live.reliveAt = time.Time{}
	st.mu.Unlock()
	pl.roleState.ReliveCount = 0
	b := newFrameBuilder(pl)
	b.prop("ReliveCount", entergen.WordValue(0))
	s.sendFrames(pl, b.frames)
}

// ---- 禁地本内复活 ----

// bagCountOfConfigID 背包里某件道具的件数合计（道具页 / 分类页都算，大小写
// 不敏感——consumeItemByConfigID 同口径）。
func (s *Server) bagCountOfConfigID(pl *Player, configID string) int {
	total := 0
	for i := range pl.roleState.BagItems {
		if strings.EqualFold(pl.roleState.BagItems[i].ConfigID, configID) {
			total += pl.roleState.BagItems[i].Amount
		}
	}
	return total
}

// reliveNeedItemsSatisfied 九转通冥丸复活的道具闸（relive.ini NeedItem）：背
// 包不够就不受理（只留痕）。NeedItem 现在只有 CloneDieRelive 一节有，而且受
// 理闸只设在 11 上——0/1/2/4/7 与禁地疗伤（8）照旧不认道具。
func (s *Server) reliveNeedItemsSatisfied(pl *Player, ruleOf relivedata.Rule) bool {
	for _, need := range ruleOf.NeedItem {
		if need.ConfigID == "" || need.Count <= 0 {
			continue
		}
		if s.bagCountOfConfigID(pl, need.ConfigID) < need.Count {
			s.trace("relive: %s 背包缺 %s×%d，九转通冥丸复活不受理 client=%d", pl.Name, need.ConfigID, need.Count, pl.Conn1)
			return false
		}
	}
	return true
}

// consumeReliveItems 九转通冥丸起身时扣药（relive.ini NeedItem；官服：服用一
// 颗九转通冥丸）。不够时一个都不扣、返回 false（consumeItemByConfigID 同口
// 径）。
func (s *Server) consumeReliveItems(pl *Player, ruleOf relivedata.Rule) bool {
	for _, need := range ruleOf.NeedItem {
		if need.ConfigID == "" || need.Count <= 0 {
			continue
		}
		if !s.consumeItemByConfigID(pl, need.ConfigID, need.Count) {
			s.trace("relive: %s 读条期间 %s 不够了，九转通冥丸复活作废 client=%d", pl.Name, need.ConfigID, pl.Conn1)
			return false
		}
	}
	return true
}

// cloneReliveTip 起身簇里补发的提示键：九转通冥丸有服药提示（官服 新号记录4
// §3.3，在 m154 之前），禁地疗伤没有。
func cloneReliveTip(reliveType int) string {
	if reliveType == reliveClonePill {
		return reliveTipClonePill
	}
	return ""
}

// ---- 复活上行 ----

// handleReliveCheck m289 就近疗伤预检：倒着就回 S2C 155 ret=0（客户端弹就近复活的确认框，
// 确认后才发 m290 [2]）。特殊复活（ret=1）本服没有，一律 0。
func (s *Server) handleReliveCheck(pl *Player) {
	if pl.State != PlOnline || playerDownState(pl) == 0 {
		return
	}
	frame, err := entergen.CustomMessageFrame(serverCustomReliveCheck, entergen.CustomInt(0))
	if err != nil {
		s.trace("relive: %s relive_check 编码失败: %v", pl.Name, err)
		return
	}
	s.sendToClient(pl, frame)
}

// handleRelive m290 [290, 类型, check, value]：类型 7 是救治 / 呼救，其余是复活请求。值表里的
// 整数可能是 double（客户端 nx_int 之外的 Lua 数值走 f64：官服队伍.pcapng 3122.329 的
// m290 [7, 1, obj] 里 7 就是 double），一律按 ExactInt32 取。
func (s *Server) handleRelive(pl *Player, message entergen.CustomInbound) {
	values := message.Values
	if len(values) < 2 {
		return
	}
	reliveType, ok := values[1].ExactInt32()
	if !ok {
		return
	}
	if reliveType == reliveCure {
		s.handleCure(pl, values)
		return
	}
	// 副本实例里点就近疗伤：本内没有就近复活点（走老的就近会把人传出本、就地销毁
	// 实例），禁地里改按「禁地疗伤」原地起——官服 新号记录4 §3.3：请求 2、应答 8。
	if reliveType == reliveNear && pl.cloneInst != nil {
		s.trace("relive: %s 副本实例里的就近疗伤按禁地疗伤（8）处理 client=%d", pl.Name, pl.Conn1)
		reliveType = reliveCloneHeal
	}
	// 永夜城战场里点就近疗伤：战场没有复活点，改按遁入永夜复活（50）原地起——不然会把人
	// 传出战场、这一趟跟着作废。
	if reliveType == reliveNear && pl.flee != nil {
		s.trace("relive: %s 永夜城战场里的就近疗伤按遁入永夜复活（50）处理 client=%d", pl.Name, pl.Conn1)
		reliveType = reliveFleeNight
	}
	if _, known := reliveRules[int(reliveType)]; !known {
		s.trace("relive: %s 复活类型 %d 没接 client=%d", pl.Name, reliveType, pl.Conn1)
		return
	}
	// 禁地本内复活只给副本实例里用：在野外发 8 / 11 等于免费的原地疗伤，不受理。
	if (reliveType == reliveCloneHeal || reliveType == reliveClonePill) && pl.cloneInst == nil {
		s.trace("relive: %s 不在副本实例里，复活类型 %d 不受理 client=%d", pl.Name, reliveType, pl.Conn1)
		return
	}
	if reliveType == reliveFleeNight && pl.flee == nil {
		s.trace("relive: %s 不在遁入永夜里，复活类型 50 不受理 client=%d", pl.Name, pl.Conn1)
		return
	}
	ruleOf := s.reliveRule(int(reliveType))
	if reliveType == reliveClonePill && !s.reliveNeedItemsSatisfied(pl, ruleOf) {
		return // 九转通冥丸：背包不够不受理（只留痕；官服没样本）
	}
	if wait := ruleOf.NeedTime; wait > 0 && playerDownState(pl) != 0 {
		// 要时间的复活（relive.ini NeedTime；就近 5 秒）：先给读条，到点再起身（官服 复活.pcapng
		// 37.837 m290 [2] → 37.934 m25 5000 → 42.911 起身）。读条期间另起了身，到点空转。
		if frame, err := entergen.CustomMessageFrame(25, entergen.CustomInt(int32(wait/time.Millisecond))); err == nil {
			s.sendToClient(pl, frame)
		}
		s.after(wait, func() { s.reviveByType(pl, int(reliveType)) })
		return
	}
	s.reviveByType(pl, int(reliveType))
}

// ---- 救治 ----

// liveSnap 生存态的只读快照（救治的条件判定用：两个人的状态各取各的锁，不嵌套）。
type liveSnap struct {
	hp, maxHP int
	mp, maxMP int
	down, seq int
	downAt    time.Time
	cureBy    *Player
	buffs     map[string]bool
}

func (s *Server) liveSnapOf(pl *Player) liveSnap {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	s.ensureLiveLocked(st, pl)
	snap := liveSnap{hp: st.live.hp, maxHP: st.live.maxHP, maxMP: playerMaxMP(pl),
		down: st.live.down, seq: st.live.downSeq, downAt: st.live.downAt, cureBy: st.live.cureBy}
	snap.mp = snap.maxMP
	if st.mpReady {
		snap.mp = st.mp
	}
	if len(st.live.buffs) > 0 {
		snap.buffs = make(map[string]bool, len(st.live.buffs))
		for _, b := range st.live.buffs {
			snap.buffs[b.id] = true
		}
	}
	return snap
}

// playerCureBy 正在救治 pl 的人（nil＝没有 / 不在救治中）。
func playerCureBy(pl *Player) *Player {
	if pl == nil {
		return nil
	}
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.cureBy
}

// playerDistance 两个人的直线距离（米）。
func playerDistance(a, b *Player) float64 {
	pa, pb := a.roleState.Position, b.roleState.Position
	return math.Sqrt((pa[0]-pb[0])*(pa[0]-pb[0]) + (pa[1]-pb[1])*(pa[1]-pb[1]) + (pa[2]-pb[2])*(pa[2]-pb[2]))
}

// handleCure m290 [7, 子类, …]：1＝救治别人（值表第 4 位是目标对象）、2＝呼叫救助。
func (s *Server) handleCure(pl *Player, values []entergen.CustomInboundValue) {
	if len(values) < 3 {
		return
	}
	kind, ok := values[2].ExactInt32()
	if !ok {
		return
	}
	switch kind {
	case cureHelp:
		// 呼叫救助：官服的广播帧形没有样本，只留痕（客户端自己 5 秒节流）。
		s.trace("relive: %s 呼叫救助 client=%d", pl.Name, pl.Conn1)
	case cureInjured:
		if len(values) < 4 || values[3].Type != 8 {
			return
		}
		key := uint64(binary.LittleEndian.Uint32(values[3].Raw[:])) | uint64(binary.LittleEndian.Uint32(values[3].Raw[4:]))<<32
		s.cureStart(pl, s.playerTargetByKey(pl, key))
	}
}

// cureStart 救治重伤的 target（C2S m290 [7, 1, 目标]）。条件照客户端 cancure 那一套在服务端
// 再判一遍（客户端只是把菜单藏起来）；不受理只留痕（官服三次救治都是静默）。受理：救治者挂
// buf_assist_1、被救者挂 buf_hurt_assist（对端都收得到——救治者客户端靠目标身上的这两个
// 标记判能不能再救），NeedTime 之后 cureFinish。
func (s *Server) cureStart(rescuer, target *Player) {
	if target == nil || target == rescuer {
		return
	}
	// target 取自 playerTargetByKey：在线、与救治者同场景（那头筛的就是这两条）。
	now := combatNow()
	ts, rs := s.liveSnapOf(target), s.liveSnapOf(rescuer)
	cureRule := s.reliveRule(reliveCure)
	reject := func(why string) { s.trace("relive: %s 救治 %s 不受理（%s）", rescuer.Name, target.Name, why) }
	switch {
	case ts.down != logicInjury:
		reject("对方不是重伤")
		return
	case ts.cureBy != nil:
		reject("对方已在救治中")
		return
	case ts.buffs[buffCureDone]:
		reject("对方刚被救起")
		return
	case rs.down != 0:
		reject("自己倒着")
		return
	case rs.buffs[buffCureAssist]:
		reject("自己带着 buf_assist_1")
		return
	case cureRule.ValidTime > 0 && now.Sub(ts.downAt) >= cureRule.ValidTime:
		reject("过了可救时间")
		return
	case rs.maxMP <= 0 || mpRatio(rs.mp, rs.maxMP) <= int32(cureMinMPRatio):
		reject("内力不足")
		return
	}
	// 血量的门（客户端同款）：血比值 × 2 要大于 160 − 实力差——自己比对方弱得越多，要的血越多。
	// 客户端另写的「实力差 > −40」包在这里：实力差到 −40 时门槛已是 200，满血也过不了。
	delta := int(s.powerLevelOf(rescuer).Level) - int(s.powerLevelOf(target).Level)
	if hpRatio(rs.hp, rs.maxHP)*2 <= int32(160-delta) {
		reject("血量不够")
		return
	}
	if dist := playerDistance(rescuer, target); dist >= cureRange {
		reject(fmt.Sprintf("太远（%.1f 米）", dist))
		return
	}
	// 登记（都在事件循环上，快照之后没有人改得了它），NeedTime 之后 cureFinish。
	tst := &target.combat
	tst.mu.Lock()
	tst.live.cureBy = rescuer
	seq := tst.live.downSeq
	tst.mu.Unlock()
	s.grantPlayerBuff(rescuer, buffCureAssist, rescuer)
	s.grantPlayerBuff(target, buffCureRunning, rescuer)
	s.after(cureRule.NeedTime, func() { s.cureFinish(rescuer, target, seq) })
	s.trace("relive: %s 开始救治 %s（%s 后起身）", rescuer.Name, target.Name, cureRule.NeedTime)
}

// cureFinish 救治读条到点：被救者还是这一次倒地的重伤、被救者在线、救治者还在旁边（在线、
// 没倒、同场景、距离内）才算成——按 CureRelive 的比例起身，挂 buf_assist_2；否则作废，两边
// 的标记都摘。官服是否作废没有样本。
func (s *Server) cureFinish(rescuer, target *Player, seq int) {
	ts := s.liveSnapOf(target)
	if ts.down != logicInjury || ts.seq != seq {
		// 已经被别的路收走（休克 / 起身都换了倒地序号）。换救治者要先经起身，救治中的内力
		// 又不流失，所以还在这一次重伤里就一定是这个救治者在救。
		return
	}
	rs := s.liveSnapOf(rescuer)
	// 救治者的标记（buf_assist_1）不作为条件：目录里没有这个 buff 时它根本挂不上，条件只看
	// 人还在不在旁边。
	scene := playerScene(rescuer)
	ok := rescuer.State == PlOnline && target.State == PlOnline && rs.down == 0 &&
		scene != "" && scene == playerScene(target) && playerDistance(rescuer, target) < cureRange
	s.takePlayerBuff(target, buffCureRunning)
	tst := &target.combat
	tst.mu.Lock()
	if tst.live.cureBy == rescuer {
		tst.live.cureBy = nil
	}
	tst.mu.Unlock()
	if !ok {
		s.takePlayerBuff(rescuer, buffCureAssist)
		s.trace("relive: %s 对 %s 的救治作废（救治者不在旁边了）", rescuer.Name, target.Name)
		return
	}
	cureRule := s.reliveRule(reliveCure)
	s.grantPlayerBuff(target, buffCureDone, rescuer)
	s.revivePlayer(target, reviveOpts{reason: rescuer.Name + " 救治", relive: -1,
		hp: ts.maxHP * cureRule.HPRate / 100, mp: ts.maxMP * cureRule.MPRate / 100})
	s.trace("relive: %s 把 %s 救起", rescuer.Name, target.Name)
}

// cancelCure 作废一次进行中的救治（被救者要从别的路起身）：摘两边的标记。
func (s *Server) cancelCure(target, rescuer *Player) {
	s.takePlayerBuff(target, buffCureRunning)
	if rescuer != nil {
		s.takePlayerBuff(rescuer, buffCureAssist)
	}
	st := &target.combat
	st.mu.Lock()
	if st.live.cureBy == rescuer {
		st.live.cureBy = nil
	}
	st.mu.Unlock()
}

// grantPlayerBuff 给玩家挂救治的标记 / 复活附带的 buff：本人的属性位与槽串只给它自己，m169 挂帧
// 本人与对端都收（救治者客户端靠目标身上的 buf_hurt_assist / buf_assist_2 判能不能再救）。生命期
// 取定义（对象行与逐级行，虚弱是逐级行的 60 秒）；两处都没写的（buf_hurt_assist）按持久挂——
// grantBuff 那条路把「没写」当成挂上即到期——到期由救治流程自己摘。目录里没有这个 buff 就不挂。
func (s *Server) grantPlayerBuff(pl *Player, id string, caster *Player) {
	lua := s.combatLua()
	if lua.skills == nil {
		return
	}
	def, err := lua.skills.Buff(id, 1)
	if err != nil {
		return
	}
	var casterHandle script.Handle
	if caster != nil {
		casterHandle = playerHandle(caster)
	}
	buff := combatBuff{id: def.ID, level: 1, category: def.Category, lua: def.LuaScript, caster: casterHandle}
	buffStaticOf(&buff, def)
	_, buff.casterName, _ = s.identOf(casterHandle)
	life := time.Duration(def.LifeTimeMS) * time.Millisecond
	if life <= 0 {
		life = buffLifePersistent
	}
	sink := s.sinkFor(pl)
	_, m169, own := s.addBuff(playerHandle(pl), buff, life, def.EffectType, def.EffectTimerMS, nil, lua.vm)
	for _, frame := range own {
		sink.playerPrivate(pl, frame, nil)
	}
	sink.player(pl, m169, nil)
	sink.flush()
}

// takePlayerBuff 从玩家身上摘一个 buff（同 takeBuff，只是 m169 摘帧本人与对端都收）。
func (s *Server) takePlayerBuff(pl *Player, id string) {
	sink := s.sinkFor(pl)
	s.takeBuffShared(sink, playerHandle(pl), id, true)
	sink.flush()
}

// ---- GM ----

// gmReliveCommand gm relive <who> [city|local|strong|near]：倒地（重伤 / 休克）的玩家直接
// 起身；带类型走客户端复活那条路（资费、传送都照走，真机对拍用）。fields 是 gm 之后的词
// （fields[0]＝relive、fields[1]＝who、fields[2]＝类型）。
func (s *Server) gmReliveCommand(nc net.Conn, pl *Player, who string, fields []string) {
	st := &pl.combat
	st.mu.Lock()
	down, hp, maxHP := st.live.down, st.live.hp, st.live.maxHP
	st.mu.Unlock()
	if down == 0 {
		fmt.Fprintf(nc, ">gm relive %s: 没有倒地（血 %d/%d）\r", who, hp, maxHP)
		return
	}
	if len(fields) >= 3 {
		kind := strings.ToLower(strings.TrimSpace(fields[2]))
		reliveType, ok := map[string]int{"city": reliveReturnCity, "local": reliveLocal, "strong": reliveStrong, "near": reliveNear}[kind]
		if !ok {
			fmt.Fprintf(nc, ">gm relive %s: 类型不认识（city / local / strong / near）\r", who)
			return
		}
		if !s.reviveByType(pl, reliveType) {
			fmt.Fprintf(nc, ">gm relive %s: 按 %s 没起身（回城要休克；疗费不够或当日次数到顶）\r", who, kind)
			return
		}
		fmt.Fprintf(nc, ">gm relive %s: 已按 %s 起身\r", who, kind)
		return
	}
	s.relivePlayer(pl, "gm")
	fmt.Fprintf(nc, ">gm relive %s: 已起身\r", who)
}

// ---- 伤害统计回传 ----

// recordDamageStatistics 伤害统计记录在官方记录表里的下标（53，2 × int32）。
var recordDamageStatistics = clientdata.MustRecordIndexByName("damage_statistics_rec")

// handleDamageReport C2S m156 [a, b]：BOSS 倒后客户端把自己算好的伤害统计
// 两个值送上来的回传（官服 新号记录4 §3.2：m156 [155442,279653] → 0x11
// damage_statistics_rec 行0 [155442,279653] 推回本人）。服务端不自己累计伤
// 害，两个值原样落一行推给本人（活动玩法设计书 §6.4）；畸形值只留痕。
func (s *Server) handleDamageReport(pl *Player, message entergen.CustomInbound) {
	values := message.Values
	if len(values) < 3 {
		s.trace("damage report: %s 缺值（要 m156 [a, b]）client=%d", pl.Name, pl.Conn1)
		return
	}
	a, okA := values[1].ExactInt32()
	b, okB := values[2].ExactInt32()
	if !okA || !okB {
		s.trace("damage report: %s 的两个值不是整数 client=%d", pl.Name, pl.Conn1)
		return
	}
	id := pl.wireIdent()
	frame, err := entergen.RecordAddRowTargetFrame(0, id.objectID, id.ownerID,
		recordDamageStatistics, 0,
		[]entergen.RecordCell{entergen.RecordInt(uint32(a)), entergen.RecordInt(uint32(b))})
	if err != nil {
		s.trace("damage report: %s 帧编码失败: %v", pl.Name, err)
		return
	}
	s.sendToClient(pl, frame)
}
