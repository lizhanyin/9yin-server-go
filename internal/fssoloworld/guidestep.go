package fssoloworld

// guidestep.go 引导链（born_single_01，1340 → 1346）上既不是杀怪、也不是场景物件的几步，
// 按官服「完整引导-女」（tmp/spawn59635/off_girl_all.txt）定版：
//
//	565（1344）   学轻功那一步记满 → 紧跟 m198 "clone003\476zhaozijiqinggongzhidao"：赵子亟
//	             轻功指导的剧本（赵子亟跳上房顶，玩家跟着上去取半本秘籍）。客户端自己演，
//	             不回报结束，服务端只发这一帧（#7660：记录格 ×3 之后、NPC 标记之前），随后
//	             把原位的赵子亟摘掉、选中置空（官服是客户端剧本自己摘的、对话收尾后自己清的
//	             选中，#7701–7702；npcgone.go）。
//	568（1346）   「赶到村长家」：走到事件点 EventNpcBorn003003（摆点 (-55.18, -120.30)，
//	             WakeupRange 5 米；官服 #11421 玩家站在 (-52.01, -120.32)）就记满 → 紧接着
//	             放影像 478（#11451；被逼到生死关头、力量爆发）。影像期间不出怪、不占位。
//	影像 478 结束  爆发（#11655..#11722）：buf_musejuben_bianshen、buff_museborn_mphp 两个 buff
//	             ＋ 剧本技能 skill_musejuben_2/4/5/6/7/8/9，血蓝回满；之后 521 的杀手 ×8
//	             ＋崔仁兴才进场（taskspawn.go）。
//	323（1348）   特殊步「激活任意一条经脉」：到步不自动过，玩家在经脉界面点了「激活」
//	             （C2S 161，jingmai.go）才记满（#9208「经脉 X 已激活」→ #9209 记录格）。
//	第一门内功    学会时开通十四脉（#8157..#8350：丹田、手三阴三阳、足三阴三阳、带脉；行集＝
//	             rolestate.GuideMeridians 前十四行——跷维两脉这一簇里没有）。

import (
	"math"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// ---- 步骤记满后的场景剧本（m198）----

// taskStepScenario 一步记满后紧跟的场景剧本。
type taskStepScenario struct {
	name  string   // ini/scenario 下的剧本名（m198 的参数）
	hides []string // 剧情一开始要从玩家眼前摘掉的同位 NPC（配置号；npcgone.go）
}

// taskStepScenarios 步骤记满后紧跟的场景剧本：键＝步骤域行号。
var taskStepScenarios = map[int]taskStepScenario{
	565: {
		name: `clone003\476zhaozijiqinggongzhidao`, // 赵子亟轻功指导（1344 学轻功）
		// 原位 (26.419, 22.001, -108.941) 上的五份拷贝：官服触发跳房后原位没有（用户 2026-12-22
		// 真机），同拍把它们头顶的标记清零 / 改可提交（#7661–7679）。
		hides: []string{"funnpcborn003033", "funnpcborn003037", "funnpcborn003040", "funnpcborn003044", "funnpcborn003045"},
	},
}

// taskStepScenarioFrames 这一步记满后要紧跟的场景剧本帧，其后是同位 NPC 的摘除帧、再后是清选中两帧
// （摘掉的正是选中的那只时；没有剧本返回 nil）。调用方持 taskMu。
func (s *Server) taskStepScenarioFrames(pl *Player, step taskdata.Step) [][]byte {
	scenario, ok := taskStepScenarios[step.Index]
	if !ok {
		return nil
	}
	frame, err := entergen.CustomMessageFrame(198, entergen.CustomString(scenario.name))
	if err != nil {
		s.trace("npc task: 步骤 %d 的场景剧本 %s 帧编码失败: %v", step.Index, scenario.name, err)
		return nil
	}
	taken, ids := s.npcGoneTake(pl, scenario.hides)
	return append(append([][]byte{frame}, taken...), s.npcGoneClearSelectFrames(pl, ids)...)
}

// ---- 到点记满 ----

// taskArriveStep 走到点上就记满的交互步：目标是事件点（EventNpc，不进静态目录，摆点写在
// 这里），没有对话。
type taskArriveStep struct {
	task   int
	npc    string
	x, z   float64
	radius float64
	movie  int // 记满后紧接着放的影像号（0＝不放）
}

var taskArriveSteps = map[int]taskArriveStep{
	568: {task: 1346, npc: "EventNpcBorn003003", x: -55.181, z: -120.304, radius: 5, movie: 478},
}

// taskArriveStepOf 这一步是不是「到点记满」的步（与刷怪开关、放开范围同进退：关着或这个
// 任务没放开时照旧占位）。
func taskArriveStepOf(task taskdata.Task, step taskdata.Step) bool {
	if !taskSpawnEnabled() || !taskSpawnWants(task) || step.Subtype != taskdata.StepInteract {
		return false
	}
	script, ok := taskArriveSteps[step.Index]
	return ok && script.task == task.ID
}

// taskArrivePoll 到点记满（位移上报与每秒一眼都调；调用方持 taskMu、在事件循环上）。
// 记满后紧接着放影像的步：影像期间不占位推进，影像收尾（taskmovie.go）接着排。
func (s *Server) taskArrivePoll(pl *Player) {
	if !taskSpawnEnabled() || pl.State != PlOnline || pl.bot != nil {
		return
	}
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return
	}
	for _, script := range taskArriveSteps {
		id := uint32(script.task)
		task, track, step, current := npcTaskCurrent(catalog, pl, id)
		if !current || !taskArriveStepOf(task, step) || npcTaskStepDone(track, step) {
			continue
		}
		if math.Hypot(pl.roleState.Position[0]-script.x, pl.roleState.Position[2]-script.z) > script.radius {
			continue
		}
		if !s.npcTaskStepDone(pl, id, npcTaskStepTail{}) {
			continue
		}
		s.taskArriveMovie(pl, script)
		// 步骤翻到 521 之后对账一次：影像关停（当场爆发）时刷怪会话在这里建起来、怪当场刷出；
		// 影像在播时只建会话，出怪等影像收尾的对账。
		s.taskSpawnSync(pl)
	}
}

// taskArriveBattlesOpen 到点记满之后的那一步（杀怪步）还在做的任务：这一场开过打——影像在播、
// 怪还没刷出来也算，下线照 taskreset.go 作废（不然重登后没有爆发就得硬打）。只在真流程开着
// 时算（没放开的任务那两步都是占位）。调用方持 taskMu。
func (s *Server) taskArriveBattlesOpen(pl *Player) []uint32 {
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return nil
	}
	var out []uint32
	for index := range taskArriveSteps {
		id := uint32(taskArriveSteps[index].task)
		task, track, step, current := npcTaskCurrent(catalog, pl, id)
		if !current || !pl.taskAcceptedContains(id) || !taskSpawnWants(task) {
			continue
		}
		if k, _, hasStep := taskPropStepOf(task, index); hasStep && track.Step == k+2 && !npcTaskStepDone(track, step) {
			out = append(out, id)
		}
	}
	return out
}

// taskArriveMovie 到点记满后放影像（官服 #11450：m8 → m104 [.., 478, 4]）。记满那一下
// 下一步要是刷不出怪，占位定时器已经排上了——影像期间作废它，改成影像结束后再排。
// 影像关停＝没有演出可等，当场爆发。调用方持 taskMu。
func (s *Server) taskArriveMovie(pl *Player, script taskArriveStep) {
	if script.movie <= 0 {
		return
	}
	if !npcTaskMovieEnabled() {
		s.guidePowerBurst(pl)
		return
	}
	s.npcTaskStartMovie(pl, taskdata.Task{ID: script.task, AcceptMovie: script.movie})
	if st := pl.taskMovie; st != nil && st.movie == script.movie {
		delete(pl.taskStubSeq, uint32(script.task))
		st.resumeTask = uint32(script.task)
	}
}

// ---- 影像 478 结束的爆发 ----

// guidePowerBurstMovie 爆发挂在哪一场影像的收尾。
const guidePowerBurstMovie = 478

// guidePowerBurstLife 两个爆发 buff 的时长（官服 m24 [16, 0, 100000, 0]：100 秒）。
const guidePowerBurstLife = 100 * time.Second

// guidePowerBurstSkills 剧本技能，官服授予序（#11671、#11679、#11687、#11695、#11703、
// #11711、#11719）。
var guidePowerBurstSkills = []string{
	"skill_musejuben_2", "skill_musejuben_6", "skill_musejuben_5", "skill_musejuben_8",
	"skill_musejuben_9", "skill_musejuben_7", "skill_musejuben_4",
}

// guidePowerBurstBuffs 爆发 buff，官服挂载序（#11660 → #11666；槽 2 是变身）。属性行是
// 官服那一拍玩家属性位变化里的加成位（#11655–#11658、#11727–#11733）——官服的数值挂在
// 服务端专有的事件包里（两个 buff 的 EventProcess，客户端树没有），这里按抓包结果写成
// buff 的属性行：buff 到期数值跟着走。
var guidePowerBurstBuffs = map[string][]rolestate.BuffScriptRow{
	"buf_musejuben_bianshen": {
		{Prop: "StrAdd", Value: 302}, {Prop: "DexAdd", Value: 302}, {Prop: "IngAdd", Value: 302},
		{Prop: "SpiAdd", Value: 302}, {Prop: "StaAdd", Value: 303}, {Prop: "HPResumeMul", Value: 101},
		{Prop: "MPResumeMul", Value: 6},
	},
	"buff_museborn_mphp": {
		{Prop: "ParryUpSpeedAdd", Value: 300}, {Prop: "MaxMPAdd", Value: 1529},
		{Prop: "PhyDefAdd", Value: 1000}, {Prop: "MaxHPAdd", Value: 10121},
	},
}

// guidePowerBurst 影像 478 结束的爆发：buff 两个（挂载簇：属性位 → 槽串 → m169）→ 血蓝
// 回满（官服 HP / MP 都是满值）→ 剧本技能七个（每个：BufferSkillRec 行 → triggerSkillLearn 的
// 学会簇）。调用方持 taskMu。
func (s *Server) guidePowerBurst(pl *Player) {
	sink := s.sinkFor(pl)
	lua := s.combatLua()
	target := playerHandle(pl)
	for _, id := range []string{"buf_musejuben_bianshen", "buff_museborn_mphp"} {
		rows := guidePowerBurstBuffs[id]
		s.grantBuffWith(sink, target, id, guidePowerBurstLife, target, lua.vm,
			func(buff *combatBuff) { buff.scriptRows = append(buff.scriptRows, rows...) })
	}
	sink.flush()
	s.refillVitals(pl)
	for row, skill := range guidePowerBurstSkills {
		// 七个技能是绑在「变身」buff 上的技能栏：官服每个技能都是「先一行 BufferSkillRec
		// [技能 | buf_musejuben_bianshen | 0]、再学会簇」（S#8805 → 技能行 → … → S#8853）。
		// 只进技能列表不发这一行，客户端的技能栏不会切成剧本技能（用户 2026-12-21 真机
		// 「最后的战斗中任务技能没给」）。
		s.guideBuffSkillRow(pl, row, skill, "buf_musejuben_bianshen")
		s.triggerSkillLearn(pl, skill, false)
	}
	s.sendRoleSave(pl)
	s.trace("npc task guide: 爆发（影像 %d 结束）buff %d 个、技能 %d 个 client=%d",
		guidePowerBurstMovie, len(guidePowerBurstBuffs), len(guidePowerBurstSkills), pl.Conn1)
}

// guideBuffSkillRow BufferSkillRec 的一行（记录下标按名解析）：[技能, 所属 buff, 0]。
func (s *Server) guideBuffSkillRow(pl *Player, row int, skill, buff string) {
	id := pl.entergenIdentity()
	frame, err := entergen.RecordAddRowFrame(id.ObjectID, id.OwnerID, clientdata.MustRecordIndexByName("BufferSkillRec"), uint16(row),
		[]entergen.RecordCell{entergen.RecordString(skill), entergen.RecordString(buff), entergen.RecordByte(0)})
	if err != nil {
		s.trace("npc task guide: BufferSkillRec 行帧编码失败 %s: %v", skill, err)
		return
	}
	s.sendToClient(pl, frame)
}

// refillVitals 血蓝回满并下发当前血蓝帧。
func (s *Server) refillVitals(pl *Player) {
	pl.combat.mu.Lock()
	s.syncVitalsLocked(pl, &pl.combat)
	pl.combat.live.hp = pl.combat.live.maxHP
	pl.combat.mp = playerMaxMP(pl)
	pl.combat.mu.Unlock()
	s.sendFrames(pl, s.syncVitals(pl))
}

// ---- 学会第一门内功开通经脉 ----

// guideMeridiansOnNeiGong 学会第一门内功时开通的十四脉（rolestate.GuideMeridians 前十四行）。
func guideMeridiansOnNeiGong() []rolestate.Meridian {
	return rolestate.GuideMeridians[:14]
}

// guideEnsureMeridians 一条经脉都没开时开通十四脉（学会第一门内功那一刻，官服 #8157..；
// 也用在「激活经脉」那一步成为当前步时——内功是这次改动之前学的老号补开）。调用方持 taskMu。
func (s *Server) guideEnsureMeridians(pl *Player, why string) {
	if len(pl.roleState.JingMai) > 0 {
		return
	}
	out := s.taskFrameSink(pl)
	s.openGuideMeridians(pl, out, guideMeridiansOnNeiGong(), why)
	s.sendTaskFrames(pl, out)
}

// ---- 等玩家操作的特殊步 ----

// taskSpecialJingMaiActivate 特殊步 SpecialType「激活任意一条经脉」（1348）。
const taskSpecialJingMaiActivate = "2091"

// taskSpecialWaitKey 这一步是不是「等玩家做一个操作」的特殊步：返回操作的键。表里的到步
// 不自动过（npcTaskAutoStepKind），操作做成时记满（taskSpecialAction）；其余特殊步到步即过。
func taskSpecialWaitKey(step taskdata.Step) (string, bool) {
	if step.Subtype != taskdata.StepSpecial {
		return "", false
	}
	switch key := strings.TrimSpace(step.Key); key {
	case taskSpecialJingMaiActivate:
		return key, true
	}
	return "", false
}

// taskSpecialPrepare 等操作的特殊步成为当前步时把前置补齐（经脉激活：一条经脉都没开就先
// 开通）。调用方持 taskMu。
func (s *Server) taskSpecialPrepare(pl *Player, step taskdata.Step) {
	if key, ok := taskSpecialWaitKey(step); ok && key == taskSpecialJingMaiActivate {
		s.guideEnsureMeridians(pl, "激活经脉前")
	}
}

// taskSpecialAction 玩家做成了 key 这件事：在做任务的当前步正是等它的特殊步就记满。
func (s *Server) taskSpecialAction(pl *Player, key string) {
	s.npcTaskLocked(pl, func() {
		catalog := s.npcTaskCatalogOf()
		if catalog == nil {
			return
		}
		for _, id := range taskTrackIDs(pl) {
			_, track, step, current := npcTaskCurrent(catalog, pl, id)
			if !current {
				continue
			}
			if k, ok := taskSpecialWaitKey(step); !ok || k != key || npcTaskStepDone(track, step) {
				continue
			}
			s.npcTaskStepDone(pl, id, npcTaskStepTail{})
		}
	})
}
