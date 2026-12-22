package fssoloworld

// botfarm.go 常驻机器人投放器（docs/combat/在线机器人与离线机器人设计书.md）：
// 按配置把机器人投到城市 / 门派地图——在线机器人是无主的 AI 玩家（botRoam，
// botlogin.go botEnter / botroam.go），离线机器人是合成的离线化身（botshadow.go）。
//
//	gm robot                                 全量读数（行协议，面板用；见 gmRobotDump）
//	gm robot online|offline total <N>        一类的总数（设了就按它随机分摊到各图）
//	gm robot online|offline random           按当前总数重新随机分摊
//	gm robot online|offline set <图> <N>     手工改某图（总数不动，其余图按比例让出 / 补上）
//	gm robot start | stop | clear            按配置上线 / 全下场（保留配置）/ 配置清零
//
// 配置落 <数据根>\ini\robot_farm.json，world 启动装载、改动即落盘。数量口径「总数为准、
// 按图随机分摊」（botFarmSplit；没有文件＝开关开、在线 500 / 离线 1000，启动后陆续上线）。
// 投放器每秒一拍（timerCheck）：真人分布一遍快照 → 给每只常驻机器人定观众档（frozen /
// slow）→ 两类各自对账。全部簿记只在事件循环上碰。

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/scenedata"
)

var (
	botFarmSchoolPct = rule.Int("Bot", "FarmSchoolPct", "Value", 70, "常驻机器人有门派的比例（%）")
	botFarmNgMin     = rule.Int("Bot", "FarmNgLevelMin", "Value", 10, "常驻机器人内功层数的下限（上限取数据满层）")
	// 生成＝一整条登录链，跑在事件循环上：没设 NINEYIN_DATA_ROOT 的部署一只要 50ms 上下
	// （每次目录查找都重新探数据根），一拍花超了这个预算就留给下一拍，不堵住全场。
	botFarmSpawnBudget = rule.Duration("Bot", "FarmSpawnBudget", "MS", 50*time.Millisecond, "投放器一拍最多花这么久生成在线机器人")
)

// botFarmConfigVersion 配置文件的数量口径版本。没有这一行的是旧版（1＝「每图为准、总数
// 封顶」：每图目标全靠手工填、总数只是上限），装载时保留开关与总数、每图计划按总数重新
// 分摊（botFarmLoad）。
const botFarmConfigVersion = 2

// botFarmGroup 一类机器人的配置：总数（投放数量）＋每图计划（resource 短名 → 只数；按总数
// 随机分摊出来的，可以手工改，见 botFarmSetMap）。
type botFarmGroup struct {
	Total int            `json:"total"`
	Maps  map[string]int `json:"maps"`
}

// botFarmConfig robot_farm.json。
type botFarmConfig struct {
	Enabled bool         `json:"enabled"`
	Online  botFarmGroup `json:"online"`
	Offline botFarmGroup `json:"offline"`
	Version int          `json:"version"`
}

// botFarmPick 随机分摊摇权重用的（[0, n) 整数）；测试换成确定性的。
var botFarmPick = rand.Intn

// botFarm 投放器簿记（Server.farm；零值可用，只在事件循环上碰）。
type botFarm struct {
	cfg      botFarmConfig
	on       bool                     // 上一拍开着：关下去那一刻要清场
	started  time.Time                // 开始对账的时刻（启动延迟）
	seq      int64                    // 投放序号（裁减时先撤最近生成的）
	online   int                      // 在场在线机器人数（这一拍的；自宣在线数用）
	failed   map[string]bool          // 这张图生成失败过：不再每秒重试（gm robot start 清）
	abduct   map[string]*botAbductDay // 绑票人当日卖掉合成化身的次数（botshadow.go）
	cosmetic bool                     // 装饰层取面登记过（人物数据的机器人带卡，外观帧要它；botFarmTick）
	born     botFarmBorn              // 这一拍上场 / 下场的只数（机器人不逐只记流水，一拍汇总一行）
	// 游荡缓存（botroam.go）：各图的锚点池、生活动作名池。
	anchors       map[string][][3]float64
	actions       []string
	actionsLoaded bool
}

// botFarmBorn 投放器一拍里上场 / 下场的机器人只数（botFarmLog 冲掉）。
type botFarmBorn struct {
	online, offline     int // 上场
	goneOnline, goneOff int // 下场
}

// farmRobot 这一只是不是投放器投的机器人（常驻机器人、离线机器人＝0x7D 段的合成化身——
// 它的 synthetic 标记选活之后才挂上，按连接键段认）。GM 手投的 AI 玩家 / 克隆人、真人的
// 离线化身不算：它们一次就几只，逐只的流水照打。
func (pl *Player) farmRobot() bool {
	if pl == nil {
		return false
	}
	if pl.bot != nil {
		return pl.bot.resident
	}
	return pl.State == PlShadow && pl.Conn1>>24 == botShadowSynthBase>>24
}

var (
	// botFarmSceneList 可投放的图：scenedata 里主城 / 门派两类（表序＝对账序）。测试换。
	botFarmSceneList = botFarmScenes()
	// botFarmKeys 可投放图的 resource 短名（botFarmSceneList 的投影）。
	botFarmKeys = botFarmSceneKeys(botFarmSceneList)
)

func botFarmScenes() []scenedata.Scene {
	var out []scenedata.Scene
	for _, sc := range scenedata.Scenes() {
		if sc.Category == scenedata.CategoryCity || sc.Category == scenedata.CategorySchool {
			out = append(out, sc)
		}
	}
	return out
}

func botFarmSceneKeys(scenes []scenedata.Scene) []string {
	out := make([]string, len(scenes))
	for i, sc := range scenes {
		out[i] = sc.Resource
	}
	return out
}

// botFarmSum 各图计划之和（只认 keys 里的图）。
func botFarmSum(m map[string]int, keys []string) int {
	sum := 0
	for _, k := range keys {
		if n := m[k]; n > 0 {
			sum += n
		}
	}
	return sum
}

// botFarmApportion 把 weights 按比例分摊 target 这么多个名额（最大余数法：先取整，余数给
// 小数部分大的图依次 +1，平手按 keys 序）。只认 keys 里的图；权重全 0 或 target 不大于 0
// 回空。放大缩小都用它（target 大于 / 小于权重之和都行），结果之和＝target。
func botFarmApportion(weights map[string]int, target int, keys []string) map[string]int {
	out := map[string]int{}
	sum := botFarmSum(weights, keys)
	if sum == 0 || target <= 0 {
		return out
	}
	type frac struct {
		key string
		f   float64
	}
	var rest []frac
	got := 0
	for _, k := range keys {
		n := weights[k]
		if n <= 0 {
			continue
		}
		v := float64(n) * float64(target) / float64(sum)
		out[k] = int(v)
		got += int(v)
		rest = append(rest, frac{k, v - math.Floor(v)})
	}
	sort.SliceStable(rest, func(i, j int) bool { return rest[i].f > rest[j].f })
	for i := 0; got < target; i++ {
		out[rest[i].key]++
		got++
	}
	return out
}

// botFarmEffective 每图生效数。各图计划之和本该等于总数（botFarmSplit / botFarmSetMap 维持
// 的），只认 keys 里的图；之和超过总数（配置文件被手改过）按比例缩回去。总数 0＝空。
func botFarmEffective(g botFarmGroup, keys []string) map[string]int {
	return botFarmApportion(g.Maps, min(g.Total, botFarmSum(g.Maps, keys)), keys)
}

// botFarmSplit 按总数随机分摊（设计书 §三「总数为准、按图随机分摊」）：底权重 > 0 的图各摇
// 一个随机权重＝底权重 × 均摊份额的 (100−spread)%～(100＋spread)%，再按权重分摊总数
// （botFarmApportion）。各图之和＝total；没有可分摊的图回空。pick 按 keys 序调、每张
// 可分摊的图一次（botFarmPick；测试换确定性的）。
func botFarmSplit(total int, base map[string]int, keys []string, pick func(int) int) map[string]int {
	spread := min(max(botFarmSpread, 0), 100)
	w := map[string]int{}
	for _, k := range keys {
		if b := base[k]; b > 0 {
			w[k] = b * (100 - spread + pick(2*spread+1))
		}
	}
	return botFarmApportion(w, total, keys)
}

// botFarmSetMap 手工改一张图的数：总数不动，其余图按原值比例让出 / 补上差额——各图之和
// 仍是总数。n＝0 这张图撤出计划、其余补上它的份额；n 不小于总数＝全给这一张图；总数是
// 0 时设某图 N 就把总数定成 N（没有总数可分）；计划里只有这一张图时撤了它就没有计划
// 了（按配置上线 / 重启时按总数重新分摊，botFarmEnsurePlan）。
func botFarmSetMap(g *botFarmGroup, key string, n int, keys []string) {
	rest := map[string]int{}
	for k, v := range g.Maps {
		if k != key {
			rest[k] = v
		}
	}
	switch {
	case n <= 0:
		g.Maps = rest
		if g.Total > 0 && len(rest) > 0 {
			g.Maps = botFarmApportion(rest, g.Total, keys)
		}
	case g.Total <= 0:
		g.Total, g.Maps = n, map[string]int{key: n}
	default:
		out := map[string]int{key: min(n, g.Total)}
		for k, v := range botFarmApportion(rest, g.Total-n, keys) {
			out[k] = v
		}
		g.Maps = out
	}
}

// botFarmPlanBase 一类机器人分摊时的底权重（键＝可投放的图）：在线＝每张图都是 1；离线＝
// 这张图可开的打工数（0＝投不了，不参与分摊；打工多的图化身也多）。
func (s *Server) botFarmPlanBase(offline bool) map[string]int {
	base := map[string]int{}
	for _, k := range botFarmKeys {
		if offline {
			base[k] = s.botFarmJobs(k)
		} else {
			base[k] = 1
		}
	}
	return base
}

// botFarmResplit 一类按当前总数重新随机分摊（总数 0＝计划清空）。
func (s *Server) botFarmResplit(g *botFarmGroup, offline bool) {
	if g.Total <= 0 {
		g.Maps = nil
		return
	}
	g.Maps = botFarmSplit(g.Total, s.botFarmPlanBase(offline), botFarmKeys, botFarmPick)
}

// botFarmEnsurePlan 一类的计划整个缺席而总数大于 0（装载 / 按配置上线时补）：按总数分摊。
// 回有没有改动（调用方据此落盘）。
func (s *Server) botFarmEnsurePlan(g *botFarmGroup, offline bool) bool {
	if g.Total <= 0 || len(g.Maps) > 0 {
		return false
	}
	s.botFarmResplit(g, offline)
	return true
}

// sanitize 配置收拾到合法范围：总数 / 每图夹到 [0, botFarmCapMax]，不是可投放图的键丢掉。
func (c *botFarmConfig) sanitize(keys []string) {
	for _, g := range []*botFarmGroup{&c.Online, &c.Offline} {
		g.Total = min(max(g.Total, 0), botFarmCapMax)
		for k, n := range g.Maps {
			if n <= 0 || !containsString(keys, k) {
				delete(g.Maps, k)
				continue
			}
			g.Maps[k] = min(n, botFarmCapMax)
		}
	}
}

// ---- 配置文件 ----

// botFarmPath 配置文件 <数据根>\ini\robot_farm.json（根口径同 cloneFillSave）。没有数据根
// 回空＝零值、一类都不投。go test 编出的二进制一律回空：测试不往数据根写文件。
func botFarmPath() string {
	if exe := os.Args[0]; strings.HasSuffix(exe, ".test") || strings.HasSuffix(exe, ".test.exe") {
		return ""
	}
	root := npcfeed.ResolveRoot()
	if root == "" {
		return ""
	}
	return filepath.Join(root, "ini", "robot_farm.json")
}

// botFarmStart 启动装载（New）：botFarmLoad 定配置；有改动（缺省 / 旧版文件 / 补计划）就落盘。
// 没有数据根（含测试二进制）零值：一类都不投。
func (s *Server) botFarmStart() {
	s.farm.started = time.Now().Add(botFarmDelay)
	path := botFarmPath()
	if path == "" {
		return
	}
	botPersonaWarm() // 人物数据（botpersona.go）在事件循环外先读进来
	var data []byte
	if b, err := os.ReadFile(path); err == nil {
		data = b
	}
	if s.botFarmLoad(data) {
		if err := s.botFarmSave(); err != nil {
			s.trace("robot: 配置落盘失败: %v", err)
		}
	}
}

// botFarmLoad 配置口径（botFarmStart 调；data＝robot_farm.json 的字节，读不到传 nil）：
//   - 读不到 / 解析不了：缺省——开关开、在线 500 / 离线 1000（启动后陆续上线）；
//   - 旧版文件（没有 version）：开关与总数照文件，每图计划按总数重新分摊——旧口径每图目标
//     全靠手工填、总数只是上限，留着就是「总数 1000、只投 100」；
//   - 本版文件：计划整个缺席而总数大于 0 的那一类补上（手工撤空过）。
//
// 回有没有要落盘的改动。
func (s *Server) botFarmLoad(data []byte) bool {
	s.farm.cfg = botFarmConfig{Enabled: true,
		Online:  botFarmGroup{Total: botFarmDefaultOnline},
		Offline: botFarmGroup{Total: botFarmDefaultOffline}}
	if len(data) > 0 {
		var cfg botFarmConfig
		if json.Unmarshal(data, &cfg) == nil {
			s.farm.cfg = cfg
		}
	}
	legacy := s.farm.cfg.Version != botFarmConfigVersion
	s.farm.cfg.sanitize(botFarmKeys)
	changed := legacy
	for i, g := range []*botFarmGroup{&s.farm.cfg.Online, &s.farm.cfg.Offline} {
		if legacy {
			s.botFarmResplit(g, i == 1)
		} else if s.botFarmEnsurePlan(g, i == 1) {
			changed = true
		}
	}
	s.farm.cfg.Version = botFarmConfigVersion
	return changed
}

// botFarmSave 配置落盘（没有数据根回 nil：只在内存里生效）。
func (s *Server) botFarmSave() error {
	path := botFarmPath()
	if path == "" {
		return nil
	}
	data, err := json.MarshalIndent(&s.farm.cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// ---- 投放器 ----

// botFarmTick 投放器一拍（timerCheck 每秒；事件循环上）：真人分布一遍快照 → 每只常驻
// 机器人定观众档（frozen＝本图没有真人 / slow＝真人都不在 botFarmNear 内）→ 两类各自
// 对账（不足分批补：每拍至多 botFarmSpawnMax 只、且至多花 botFarmSpawnBudget；超出先撤
// 最近生成的）。开关从开到关的那一刻清场。
func (s *Server) botFarmTick(now time.Time) {
	if !s.farm.cfg.Enabled {
		if s.farm.on {
			s.farm.on = false
			s.botFarmClear()
		}
		s.farm.online = 0
		return
	}
	s.farm.on = true
	if now.Before(s.farm.started) {
		return
	}
	if !s.farm.cosmetic && s.botPersonaCatalog() != nil {
		s.registerCosmetic() // 人物数据的机器人带卡：外观帧要装饰层取面——正常是第一个真人进场时登记的，机器人可能比真人先上场
		s.farm.cosmetic = true
	}
	humans := map[string][][2]float64{} // 场景键 → 真人平面位置
	for _, pl := range s.players.Snapshot() {
		if pl.bot != nil || pl.State != PlOnline {
			continue
		}
		pl.npcMu.Lock()
		scene := pl.npcScene
		pl.npcMu.Unlock()
		if scene != "" {
			p := pl.roleState.Position
			humans[scene] = append(humans[scene], [2]float64{p[0], p[2]})
		}
	}
	live := map[string][]*Player{} // resource → 在场的常驻机器人
	s.farm.online = 0
	for _, pl := range s.players.Snapshot() {
		if !pl.botLive() || !pl.bot.resident {
			continue
		}
		s.farm.online++
		pl.npcMu.Lock()
		scene := pl.npcScene
		pl.npcMu.Unlock()
		p := pl.roleState.Position
		near := false
		for _, h := range humans[scene] {
			if math.Hypot(h[0]-p[0], h[1]-p[2]) <= botFarmNear {
				near = true
				break
			}
		}
		pl.bot.frozen, pl.bot.slow = len(humans[scene]) == 0, !near
		live[pl.bot.home] = append(live[pl.bot.home], pl)
	}
	want := botFarmEffective(s.farm.cfg.Online, botFarmKeys)
	budget, t0 := botFarmSpawnMax, time.Now()
	for _, sc := range botFarmSceneList {
		have := live[sc.Resource]
		if n := len(have) - want[sc.Resource]; n > 0 {
			sort.Slice(have, func(i, j int) bool { return have[i].bot.seqNo > have[j].bot.seqNo })
			for _, bot := range have[:n] {
				s.botRetire(bot)
				s.farm.born.goneOnline++
			}
			live[sc.Resource] = have[n:] // 撤掉的不算在场（下面重数在线数用）
			continue
		}
		for len(have) < want[sc.Resource] && budget > 0 && time.Since(t0) < botFarmSpawnBudget {
			bot, err := s.botSpawnResident(sc)
			if err != nil {
				if s.farm.failed == nil {
					s.farm.failed = map[string]bool{}
				}
				if !s.farm.failed[sc.Resource] {
					s.farm.failed[sc.Resource] = true // 一秒一拍，失败就不每秒重试刷日志
					s.trace("robot: %s 生成失败，不再重试（gm robot start 重试）: %v", sc.Resource, err)
				}
				break
			}
			have = append(have, bot)
			s.farm.born.online++
			budget--
		}
		live[sc.Resource] = have
	}
	s.farm.online = 0 // 对账后重数（这一拍新生成的也算）
	for _, bots := range live {
		s.farm.online += len(bots)
	}
	s.botShadowTick(botFarmEffective(s.farm.cfg.Offline, botFarmKeys), budget)
	s.botFarmLog("本拍")
}

// botFarmLog 这一拍有机器人上场 / 下场就汇总一行（what＝「本拍」/「清场」）。投放器的机器人不逐只
// 记流水（Player.farmRobot）：500 在线＋1000 离线爬坡时逐只打是每秒上百行。
func (s *Server) botFarmLog(what string) {
	b := s.farm.born
	s.farm.born = botFarmBorn{}
	if b.online+b.offline+b.goneOnline+b.goneOff == 0 {
		return
	}
	s.trace("robot: %s 在线 +%d −%d、离线 +%d −%d；在场 在线 %d、离线 %d",
		what, b.online, b.goneOnline, b.offline, b.goneOff, s.farm.online, s.botShadowCount())
}

// botFarmClear 两类机器人全部下场（开关从开到关 / gm robot clear / 关关服）。
func (s *Server) botFarmClear() {
	for _, pl := range s.players.Snapshot() {
		if pl.botLive() && pl.bot.resident {
			s.botRetire(pl)
			s.farm.born.goneOnline++
		}
	}
	s.botShadowClear()
	s.farm.online = 0
	s.botFarmLog("清场")
}

// botFarmOnline 在场在线机器人数（投放器每秒数的；自宣在线数用）。
func (s *Server) botFarmOnline() int { return s.farm.online }

// botFarmLive 在线机器人在各图的在场数。
func (s *Server) botFarmLive() map[string]int {
	out := map[string]int{}
	for _, pl := range s.players.Snapshot() {
		if pl.botLive() && pl.bot.resident {
			out[pl.bot.home]++
		}
	}
	return out
}

// botSpawnResident 往图 sc 投一只常驻机器人（设计书 §4.1 / §4.2）：人设（有人物数据取数据，
// 没有随机——botpersona.go）→ 建号档 → 套套路内功与外观（卡 / 武器）→ 落位（数据带的站位，
// 没有取图内随机锚点）→ 门派 → 无连接登录。调用方在事件循环上。
func (s *Server) botSpawnResident(sc scenedata.Scene) (*Player, error) {
	persona, err := s.botPersonaFor(sc.Resource)
	if err != nil {
		return nil, err
	}
	state, err := rolestate.BuildRoleState(rolestate.DefaultBook, persona.sex, "", rand.Int63n(1000))
	if err != nil {
		return nil, fmt.Errorf("建档失败: %w", err)
	}
	state.CurHP, state.CurMP = 0, 0 // 登场满血满蓝（botSpawnConfigured 同口径）
	// 引导已办结的江湖人：不然进场链把它当待选态的新号（guide.go）。
	state.GameStep, state.GuideFinished = 5, true
	if persona.profile != nil {
		s.botProfileApply(persona.profile, &state)
	}
	s.botPersonaApply(&persona, &state)
	personaSchool(&state.School, persona.school)
	state.Scene, state.Resource = sc.Config, sc.Resource
	if persona.pos != nil {
		state.Position = *persona.pos
	} else {
		x, y, z := s.botAnchorSpot(sc)
		state.Position = [4]float64{x, y, z, rand.Float64() * 2 * math.Pi}
	}
	s.farm.seq++
	style := botStyleNone // 一半主进攻：血量吃紧才架
	if rand.Intn(2) == 0 {
		style = botStyleAttack
	}
	bot, err := s.botEnter(state, botConfig{mode: botRoam, name: persona.name, style: style}, persona.profile, persona.name, 0)
	if err != nil {
		return nil, err
	}
	bot.bot.home, bot.bot.seqNo = sc.Resource, s.farm.seq
	bot.bot.city, bot.bot.nextChat = sc.Category == scenedata.CategoryCity, botChatNext()
	return bot, nil
}

// ---- 人设（设计书 §4.2） ----

// botPersona 一个常驻机器人的人设。profile nil＝目录缺席，建号档原样；cards / weapon 只有人物
// 数据的人设才带（botpersona.go），由 botPersonaApply 落到档上。
type botPersona struct {
	name     string
	sex      int
	school   string
	profile  *botProfile
	cards    []int32     // 穿戴的风物志卡
	weapon   string      // 手持的真武器 ConfigID；空＝徒手
	pos      *[4]float64 // 站位；nil＝图内随机锚点
	fromData bool        // 取自人物数据
}

// botSchools 可随机到的门派（八大门派；代码＝客户端与规则表里的名字，rolestate/school.go）。
var botSchools = []string{
	"school_shaolin", "school_wudang", "school_emei", "school_gaibang",
	"school_tangmen", "school_junzitang", "school_jilegu", "school_jinyiwei",
}

// botSurnames 姓池（单姓在前、复姓在后）；botGiven 名池（随机取 1～2 字）。
var (
	botSurnames = strings.Fields("李 王 张 刘 陈 杨 赵 黄 周 吴 徐 孙 胡 朱 高 林 何 郭 马 罗 梁 宋 郑 谢 韩 唐 冯 于 董 萧 程 曹 袁 邓 许 傅 沈 曾 彭 吕 苏 卢 蒋 蔡 贾 丁 魏 薛 叶 潘 杜 戴 夏 钟 汪 田 任 姜 范 方 石 姚 谭 廖 邹 熊 金 陆 孔 白 崔 康 毛 邱 秦 江 史 顾 侯 孟 龙 万 段 雷 钱 汤 尹 黎 易 常 武 乔 贺 龚 文 欧阳 上官 司马 东方 独孤 南宫 西门 夏侯 慕容")
	botGiven    = []rune("逍遥长风清远明朗浩然天宇辰逸凡尘江山月霜雪寒烟波涛勇毅文武志仁义礼智信剑虹霞光磊落舟帆海川峰岩松竹梅兰荷莲玉珠宝琴棋书画诗酒茶禅心意念怀安宁静鸿鹄燕鹏鹤晚晴听雨疏影惊鸿流云落霞青衫墨白玄素尘子墨")
)

// botRandomName 姓＋1～2 字名。
func botRandomName() string {
	n := 1 + rand.Intn(2)
	name := []rune(botSurnames[rand.Intn(len(botSurnames))])
	for i := 0; i < n; i++ {
		name = append(name, botGiven[rand.Intn(len(botGiven))])
	}
	return string(name)
}

// botRandomPersona 随机人设（没有人物数据时的回落）：姓池名池的名字、随机性别、七成有门派、
// 徒手套路＋随机内功。
func (s *Server) botRandomPersona() (botPersona, error) {
	p := botPersona{name: botRandomName(), sex: 1 + rand.Intn(2)}
	if rand.Intn(100) < botFarmSchoolPct {
		p.school = botSchools[rand.Intn(len(botSchools))]
	}
	// 套路只取徒手预设：不需要装备武器就能出招。
	if t := s.botUnarmedTaolu(); t != nil {
		var cfg botConfig
		cfg.taolu = t.key
		if books := s.botNeiGongBooks(); len(books) > 0 {
			book := books[rand.Intn(len(books))]
			cfg.neigong = book.ConfigID
			cfg.ngLevel = botFarmNgMin + rand.Intn(max(int(book.MaxLevel)-botFarmNgMin+1, 1))
		}
		if profile, err := s.botProfileOf(cfg); err == nil {
			p.profile = profile // 目录缺行：不配套路内功，建号档原样
		}
	}
	return p, nil
}

// botUnarmedTaolu 徒手套路预设里随机一套；没有技能目录回 nil，一套徒手的都没有就随便一套
// （招要兵器、出不了招，只是不还手）。
func (s *Server) botUnarmedTaolu() *botTaolu {
	c := s.botTaoluCatalog()
	if c == nil || len(c.taolus) == 0 {
		return nil
	}
	var pool []*botTaolu
	for i := range c.taolus {
		if t := &c.taolus[i]; len(t.weapons) == 1 && t.weapons[0].name == botWeaponUnarmed {
			pool = append(pool, t)
		}
	}
	if len(pool) == 0 {
		return &c.taolus[rand.Intn(len(c.taolus))]
	}
	return pool[rand.Intn(len(pool))]
}

// botNeiGongBooks 可随机到的内功书（有档区间的；经脉开门书不算）。
func (s *Server) botNeiGongBooks() []neigongdata.BookEntry {
	c := s.neiGongCatalogOf()
	if c == nil {
		return nil
	}
	var out []neigongdata.BookEntry
	for _, b := range c.Books() {
		if b.MaxLevel > 0 && !neigongdata.IsJingMaiOpenBook(b.ConfigID) {
			out = append(out, b)
		}
	}
	return out
}

// ---- GM 命令族 ----

const gmRobotUsage = ">usage: gm robot [online|offline total <N> | online|offline random | online|offline set <图> <N> | start | stop | clear]\r"

// gmRobotCommand 见文件头。
func (s *Server) gmRobotCommand(nc net.Conn, fields []string) {
	if len(fields) < 2 {
		s.gmRobotDump(nc)
		return
	}
	kind := strings.ToLower(fields[1])
	offline := kind == "offline"
	group := &s.farm.cfg.Online
	if offline {
		group = &s.farm.cfg.Offline
	}
	grouped := kind == "online" || offline // total / random / set 三个子命令都带类别
	switch {
	case kind == "start", kind == "stop":
		s.farm.cfg.Enabled = kind == "start"
		s.farm.failed = nil
		if !s.farm.cfg.Enabled {
			s.farm.on = false
			s.botFarmClear()
			s.farm.online = 0
		} else { // 计划被手工撤空的那类按总数补回
			s.botFarmEnsurePlan(&s.farm.cfg.Online, false)
			s.botFarmEnsurePlan(&s.farm.cfg.Offline, true)
		}
	case kind == "clear":
		s.farm.cfg.Online, s.farm.cfg.Offline = botFarmGroup{}, botFarmGroup{}
		s.farm.failed = nil
	case grouped && len(fields) >= 4 && strings.EqualFold(fields[2], "total"):
		n, ok := botFarmNumber(fields[3])
		if !ok {
			fmt.Fprintf(nc, ">gm robot: total=%q 不在 0..%d\r>end\r", fields[3], botFarmCapMax)
			return
		}
		group.Total = n
		s.botFarmResplit(group, offline) // 设了总数就按它随机分摊
	case grouped && len(fields) >= 3 && strings.EqualFold(fields[2], "random"):
		s.botFarmResplit(group, offline)
	case grouped && len(fields) >= 5 && strings.EqualFold(fields[2], "set"):
		n, ok := botFarmNumber(fields[4])
		key := strings.ToLower(fields[3])
		if !ok || !containsString(botFarmKeys, key) {
			fmt.Fprintf(nc, ">gm robot: set %s %s：图要是 city / school 类的 resource 短名，数量 0..%d\r>end\r", fields[3], fields[4], botFarmCapMax)
			return
		}
		if offline && s.botFarmJobs(key) == 0 {
			fmt.Fprintf(nc, ">gm robot: offline set %s %s：这张图没有打工站位，投不了离线机器人\r>end\r", fields[3], fields[4])
			return
		}
		botFarmSetMap(group, key, n, botFarmKeys)
	default:
		fmt.Fprint(nc, gmRobotUsage, ">end\r")
		return
	}
	s.farm.cfg.sanitize(botFarmKeys)
	if err := s.botFarmSave(); err != nil {
		fmt.Fprintf(nc, ">gm robot: 配置落盘失败: %v\r>end\r", err)
		return
	}
	s.gmRobotDump(nc)
}

func botFarmNumber(value string) (int, bool) {
	n, err := strconv.Atoi(value)
	return n, err == nil && n >= 0 && n <= botFarmCapMax
}

// gmRobotDump gm robot（裸命令）：面板「机器人」页的全量读数。行协议
// （面板 echocli 已剥前导 >；data.js parseRobotLines）：
//
//	robot: 在线 目标 T（封顶 C）在场 L；离线 目标 T2（封顶 C2）在场 L2；开关 开/停；人物 P   计数头
//	scene|resource|名|类别|打工数|在线目标|在线生效|在线在场|离线目标|离线生效|离线在场  一行一图
//	end
//
// 打工数＝这张图可开的离线打工数（0＝投不了离线机器人）；目标＝每图计划（设总数时随机分摊
// 出来的，可以手工改）；封顶＝配置的总数（字面沿用旧协议）；生效＝botFarmEffective（计划之
// 和超过总数才缩，平时与目标相同）；人物＝人物数据的条数（botpersona.go；0＝没有、机器人用
// 随机人设）。
func (s *Server) gmRobotDump(nc net.Conn) {
	online := botFarmEffective(s.farm.cfg.Online, botFarmKeys)
	offline := botFarmEffective(s.farm.cfg.Offline, botFarmKeys)
	onlineLive, offlineLive := s.botFarmLive(), s.botShadowLive()
	sum := func(m map[string]int) int {
		n := 0
		for _, v := range m {
			n += v
		}
		return n
	}
	switchOn := "停"
	if s.farm.cfg.Enabled {
		switchOn = "开"
	}
	var b strings.Builder
	personas := 0
	if cat := s.botPersonaCatalog(); cat != nil {
		personas = len(cat.entries)
	}
	fmt.Fprintf(&b, ">robot: 在线 目标 %d（封顶 %d）在场 %d；离线 目标 %d（封顶 %d）在场 %d；开关 %s；人物 %d\r",
		sum(online), s.farm.cfg.Online.Total, sum(onlineLive), sum(offline), s.farm.cfg.Offline.Total, sum(offlineLive), switchOn, personas)
	for _, sc := range botFarmSceneList {
		fmt.Fprintf(&b, ">scene|%s|%s|%s|%d|%d|%d|%d|%d|%d|%d\r", sc.Resource, switchSafeName(sc.Name),
			scenedata.CategoryName(sc.Category), s.botFarmJobs(sc.Resource),
			s.farm.cfg.Online.Maps[sc.Resource], online[sc.Resource], onlineLive[sc.Resource],
			s.farm.cfg.Offline.Maps[sc.Resource], offline[sc.Resource], offlineLive[sc.Resource])
	}
	b.WriteString(">end\r")
	fmt.Fprint(nc, b.String())
}
