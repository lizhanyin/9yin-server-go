package fssoloworld

// botroam.go 常驻机器人的游荡（docs/combat/在线机器人与离线机器人设计书.md §4.3–§4.7）。
// 树每拍从根重判、叶子是幂等的「确保型」（bot.go 文头）：
//
//	在队且队长离开本场景超过 Bot.LeaderGone → 离队
//	｜ 被打过（关系表里有活的玩家对手）或切磋中 →
//	     有目标 → 出招中站定 ｜ 该架架 ｜ 超射程接近 ｜ 能出就出 ｜ 该歇打坐 ｜ 站定
//	   ｜ 没目标 → 选靶（打过我的人里最近的）；选不到站定
//	｜ 该歇 → 打坐
//	｜ 停留期没到 → 到点聊一句（附近有真人才说）｜ 停留动作（演武 / 生活动作）｜ 站定
//	｜ 否则 → 选下一个锚点走过去（到站算停留期）
//
// 还手只是把现有战斗叶的目标取位认到玩家头上（botTargetAim）；攻击门不改——被打后
// 120 秒内还手走 pvp.go 的正当防卫放行，切磋走 botduel.go 的一对放行。

import (
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/behavior"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/scenedata"
)

var (
	botWanderMin      = rule.Float("Bot", "WanderMin", "Value", 8.0, "游荡：下一个锚点离当前位置至少几米")
	botWanderMax      = rule.Float("Bot", "WanderMax", "Value", 40.0, "游荡：下一个锚点离当前位置至多几米")
	botDwellMin       = rule.Duration("Bot", "DwellMin", "MS", 2*time.Second, "游荡：到站停留多久起")
	botDwellMax       = rule.Duration("Bot", "DwellMax", "MS", 10*time.Second, "游荡：到站停留多久止")
	botActionChance   = rule.Float("Bot", "ActionChance", "Value", 0.25, "游荡：一段停留里做一次演武 / 生活动作的概率")
	botChatMin        = rule.Duration("Bot", "ChatMin", "MS", time.Minute, "游荡：两次聊天的间隔下限")
	botChatMax        = rule.Duration("Bot", "ChatMax", "MS", 5*time.Minute, "游荡：两次聊天的间隔上限")
	botLeaderGone     = rule.Duration("Bot", "LeaderGone", "MS", time.Minute, "常驻机器人：队长离开本场景多久后离队回游荡")
	botRetaliateLeash = rule.Float("Bot", "RetaliateLeash", "Value", 30.0, "还手：对手离得比它远就不追（米）")
)

// botRoamTree 游荡树（见文件头）。fight＝有目标时打的那一支（botFightTree，与陪打共用）。
func botRoamTree(fight behavior.Node[*botBrain]) behavior.Node[*botBrain] {
	return behavior.Sel(
		behavior.Seq(behavior.If(brTeamOrphan), behavior.Do(brActLeaveTeam)),
		behavior.Seq(behavior.If(brProvoked), behavior.Sel(
			behavior.Seq(behavior.If(brHasTarget), fight),
			behavior.Every(botAcquireStep, behavior.Do(brActRetaliate)),
			behavior.Do(brActStop),
		)),
		behavior.Seq(behavior.If(brRestWanted), behavior.Do(brActSit)),
		behavior.Seq(behavior.If(brDwellNotDue), behavior.Sel(
			behavior.Seq(behavior.If(brChatDue), behavior.Do(brActChat)),
			behavior.Seq(behavior.If(brActionDue), behavior.Do(brActAction)),
			behavior.Do(brActStand),
		)),
		behavior.Do(brActWander),
	)
}

// ---- 入队（设计书 §4.5） ----

// brTeamOrphan 在队里、队长离开本场景已满 botLeaderGone（第一次看到只记时刻）。
func brTeamOrphan(br *botBrain) bool {
	b := br.b
	if br.bot.team == nil || br.botLeader() != nil {
		b.leaderGoneAt = time.Time{}
		return false
	}
	now := combatNow()
	if b.leaderGoneAt.IsZero() {
		b.leaderGoneAt = now
		return false
	}
	return now.Sub(b.leaderGoneAt) >= botLeaderGone
}

func brActLeaveTeam(br *botBrain) behavior.Status {
	if t := br.bot.team; t != nil {
		br.s.teamQuit(t, br.bot, "")
	}
	br.b.leaderGoneAt = time.Time{}
	return behavior.Success
}

// ---- 还手（设计书 §4.4） ----

// brProvoked 被打过：正在切磋，或关系表里有还活着、追得上的玩家对手。
func brProvoked(br *botBrain) bool {
	return br.b.duel != nil || len(br.botFoes()) > 0
}

// botFoes 打过它、此刻还能打的玩家对手：切磋对手排第一，其余按距离近的在前；倒地 /
// 离开本场景 / 超出 botRetaliateLeash 的不算。关系表里的 NPC 对手（怪打它）不在内。
func (br *botBrain) botFoes() []*Player {
	st := &br.bot.combat
	st.mu.Lock()
	keys := make([]uint64, 0, len(st.live.relations)+1)
	for _, rel := range st.live.relations {
		keys = append(keys, rel.target)
	}
	st.mu.Unlock()
	if foe := br.b.duel; foe != nil {
		keys = append([]uint64{wireKeyOf(foe)}, keys...)
	}
	pos := br.bot.roleState.Position
	var out []*Player
	seen := map[uint64]bool{}
	for _, key := range keys {
		if key == 0 || seen[key] {
			continue
		}
		seen[key] = true
		other := br.s.playerTargetByKey(br.bot, key)
		if other == nil || playerDownState(other) != 0 {
			continue
		}
		p := other.roleState.Position
		if dist2D(p[0], p[2], pos[0], pos[2]) <= botRetaliateLeash {
			out = append(out, other)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].roleState.Position, out[j].roleState.Position
		return dist2D(a[0], a[2], pos[0], pos[2]) < dist2D(b[0], b[2], pos[0], pos[2])
	})
	return out
}

// brActRetaliate 选靶：打过我的人里最近的一个；一个都不剩就清目标。
func brActRetaliate(br *botBrain) behavior.Status {
	foes := br.botFoes()
	if len(foes) == 0 {
		br.b.target = 0
		return behavior.Failure
	}
	br.botSetTarget(wireKeyOf(foes[0]))
	return behavior.Success
}

// ---- 聊天（设计书 §4.6） ----

// 台词：主城（叫卖闲聊）与门派（修行语）两套。
var (
	botChatCity = []string{
		"这位少侠请了。", "听说城东新来了个卖艺的，热闹得很。", "今日集市人多，挤得很呐。",
		"有哪位大侠愿意指点一二？", "这天色怕是要变了。", "酒楼里的女儿红，今日半价。",
		"江湖险恶，出门小心。", "在下初来乍到，还请多多关照。", "方才那场比试当真精彩。",
		"路过此地，歇歇脚。", "哪位知道最近的驿站在哪？", "切磋一场如何？点到为止。",
		"这城里的新鲜事可真不少。", "少侠留步，可曾见过一位使剑的姑娘？",
	}
	botChatSchool = []string{
		"今日的功课还没做完。", "这一招的劲力，还得再练。", "师兄说的心法，我总觉得差了点什么。",
		"山门今日清净得很。", "练武之人，最忌心浮气躁。", "师尊昨日讲的内功口诀，你悟了多少？",
		"挑水劈柴，也是修行。", "晚课时分快到了。", "山上的枫叶红了。", "再去演武场走一趟。",
	}
)

func brChatDue(br *botBrain) bool { return !combatNow().Before(br.b.nextChat) }

// botChatNext 定下一次聊天的时刻。
func botChatNext() time.Time {
	return combatNow().Add(botChatMin + time.Duration(rand.Int63n(int64(botChatMax-botChatMin)+1)))
}

// brActChat 附近频道说一句（走真人同一条 speak：禁言 / 每秒一条 / 字数上限三道闸照旧）。
// 附近没有听得到的真人就不说。
func brActChat(br *botBrain) behavior.Status {
	br.b.nextChat = botChatNext()
	scene := playerScene(br.bot)
	heard := false
	for _, other := range br.s.players.Snapshot() {
		if other.bot != nil || other.State != PlOnline || playerScene(other) != scene {
			continue
		}
		if chatInRange(br.bot, other, chatVisualRange) {
			heard = true
			break
		}
	}
	if !heard {
		return behavior.Failure
	}
	lines := botChatSchool
	if br.b.city {
		lines = botChatCity
	}
	br.s.speak(br.bot, chatChannelNear, lines[rand.Intn(len(lines))], "")
	return behavior.Success
}

// ---- 演武 / 生活动作（设计书 §4.6） ----

// brActionDue 这一段停留做不做动作：一段只判一次。
func brActionDue(br *botBrain) bool {
	if br.b.actionDone {
		return false
	}
	br.b.actionDone = true
	return rand.Float64() < botActionChance
}

// brActAction 演武＝出一招没在身的运功（botPickSkill 的第 0 轮只认运功，冷却 / 消耗的闸门
// 同出招）；没有可出的就播一个生活动作（State 帧给观看者，动作名取离线站位表）。
func brActAction(br *botBrain) behavior.Status {
	br.botLearnSkills()
	if skill, ok := botPickSkill(br, 0); ok && br.b.yunGong[skill] != "" {
		return br.botCast(skill)
	}
	actions := br.s.botIdleActions()
	if len(actions) == 0 {
		return behavior.Failure
	}
	id := br.bot.wireIdent()
	frame, err := entergen.NpcStateFrame(id.objectID, id.ownerID, actions[rand.Intn(len(actions))])
	if err != nil {
		return behavior.Failure
	}
	br.s.presenceSend(br.bot, frame)
	br.b.actionOn = true
	return behavior.Success
}

// botIdleActions 生活动作名池：离线站位表里出现过的动作名（化身在玩家模型上播的就是
// 这些），装载一次缓存在投放器里。
func (s *Server) botIdleActions() []string {
	if s.farm.actionsLoaded {
		return s.farm.actions
	}
	s.farm.actionsLoaded = true
	if c := s.offlineCatalogOf(); c != nil {
		seen := map[string]bool{}
		for _, job := range c.Jobs() {
			if stations, ok := c.Stations(job.ID); ok {
				for _, st := range stations {
					if st.Action != "" && !seen[st.Action] {
						seen[st.Action] = true
						s.farm.actions = append(s.farm.actions, st.Action)
					}
				}
			}
		}
	}
	return s.farm.actions
}

// ---- 游荡（设计书 §4.7） ----

// brDwellNotDue 停留期没到（到站后站一段；走着的时候不算）。
func brDwellNotDue(br *botBrain) bool {
	return !br.b.nav.hasDest && combatNow().Before(br.b.idleUntil)
}

// brActWander 选下一个锚点走过去，并定这一站的停留期（到站时刻 ＋ 随机停留）。同一个
// 目的地不重设。上一站播过生活动作的，起走前补一帧站起。
func brActWander(br *botBrain) behavior.Status {
	if br.b.actionOn {
		br.b.actionOn = false
		if id := br.bot.wireIdent(); id.objectID != 0 {
			if frame, err := entergen.NpcStateFrame(id.objectID, id.ownerID, "stand"); err == nil {
				br.s.presenceSend(br.bot, frame)
			}
		}
	}
	if br.b.nav.hasDest {
		return behavior.Success
	}
	pos := br.bot.roleState.Position
	var pool [][3]float64
	for _, a := range br.s.botAnchors(br.b.home) {
		if d := dist2D(pos[0], pos[2], a[0], a[2]); d >= botWanderMin && d <= botWanderMax {
			pool = append(pool, a)
		}
	}
	x, y, z := pos[0], pos[1], pos[2]
	if len(pool) > 0 {
		a := pool[rand.Intn(len(pool))]
		x, y, z = a[0]+(rand.Float64()-0.5)*3, a[1], a[2]+(rand.Float64()-0.5)*3
	} else { // 这一带没有锚点：随机方向走一截，高度不变
		d := botWanderMin + rand.Float64()*(min(botWanderMax, 15)-botWanderMin)
		ang := rand.Float64() * 2 * math.Pi
		x, z = pos[0]+math.Sin(ang)*d, pos[2]+math.Cos(ang)*d
	}
	botWalkToY(br.b, pos[0], pos[1], pos[2], x, y, z, botArriveDist)
	travel := time.Duration(dist2D(pos[0], pos[2], x, z) / botWalkSpeed * float64(time.Second))
	br.b.idleUntil = combatNow().Add(travel + botDwellMin + time.Duration(rand.Int63n(int64(botDwellMax-botDwellMin)+1)))
	br.b.actionDone = false
	return behavior.Success
}

// botAnchors 图内的游荡锚点：scenedata 落点 ＋ 摆放里不巡逻的 NPC 坐标，2m 网格去重；按图
// 缓存在投放器里。
func (s *Server) botAnchors(resource string) [][3]float64 {
	if s.farm.anchors == nil {
		s.farm.anchors = map[string][][3]float64{}
	}
	if cached, ok := s.farm.anchors[resource]; ok {
		return cached
	}
	var out [][3]float64
	seen := map[[2]int]bool{}
	keep := func(x, y, z float64) {
		if x == 0 && y == 0 && z == 0 {
			return
		}
		cell := [2]int{int(math.Floor(x / 2)), int(math.Floor(z / 2))}
		if !seen[cell] {
			seen[cell] = true
			out = append(out, [3]float64{x, y, z})
		}
	}
	if sc, ok := scenedata.Find(resource); ok {
		for _, wp := range sc.Waypoints {
			keep(wp.X, wp.Y, wp.Z)
		}
	}
	for _, spawn := range s.sceneNPCCatalog(resource).spawns {
		if spawn.Schedule == nil {
			keep(float64(spawn.X), float64(spawn.Y), float64(spawn.Z))
		}
	}
	s.farm.anchors[resource] = out
	return out
}

// botAnchorSpot 常驻机器人在图 sc 的落点：锚点里随机一个；图里一个锚点都没有就默认落点 ±3m。
func (s *Server) botAnchorSpot(sc scenedata.Scene) (x, y, z float64) {
	if anchors := s.botAnchors(sc.Resource); len(anchors) > 0 {
		a := anchors[rand.Intn(len(anchors))]
		return a[0] + (rand.Float64()-0.5)*3, a[1], a[2] + (rand.Float64()-0.5)*3
	}
	return sc.Landing.X + (rand.Float64()-0.5)*6, sc.Landing.Y, sc.Landing.Z + (rand.Float64()-0.5)*6
}
