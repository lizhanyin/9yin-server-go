package fssoloworld

// botfarm.go 常驻机器人投放器（docs/combat/在线机器人与离线机器人设计书.md）：
// 按配置把机器人投到城市 / 门派地图——在线机器人是无主的 AI 玩家（botRoam，
// botlogin.go botEnter / botroam.go），离线机器人是合成的离线化身（botshadow.go）。
//
//	gm robot                                 全量读数（行协议，面板用；见 gmRobotDump）
//	gm robot online|offline total <N>        一类的总数上限
//	gm robot online|offline set <图> <N>     某图目标（resource 短名；0＝撤）
//	gm robot start | stop | clear            按配置上线 / 全下场（保留配置）/ 配置清零
//
// 配置落 <数据根>\ini\robot_farm.json，world 启动装载、改动即落盘。数量口径「每图为准、
// 总数封顶」（botFarmEffective）。投放器每秒一拍（timerCheck）：真人分布一遍快照 →
// 给每只常驻机器人定观众档（frozen / slow）→ 两类各自对账。全部簿记只在事件循环上碰。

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

// botFarmGroup 一类机器人的配置：总数封顶＋每图目标（resource 短名 → 只数）。
type botFarmGroup struct {
	Total int            `json:"total"`
	Maps  map[string]int `json:"maps"`
}

// botFarmConfig robot_farm.json。
type botFarmConfig struct {
	Enabled bool         `json:"enabled"`
	Online  botFarmGroup `json:"online"`
	Offline botFarmGroup `json:"offline"`
}

// botFarm 投放器簿记（Server.farm；零值可用，只在事件循环上碰）。
type botFarm struct {
	cfg     botFarmConfig
	on      bool                     // 上一拍开着：关下去那一刻要清场
	started time.Time                // 开始对账的时刻（启动延迟）
	seq     int64                    // 投放序号（裁减时先撤最近生成的）
	online  int                      // 在场在线机器人数（这一拍的；自宣在线数用）
	failed  map[string]bool          // 这张图生成失败过：不再每秒重试（gm robot start 清）
	abduct  map[string]*botAbductDay // 绑票人当日卖掉合成化身的次数（botshadow.go）
	// 游荡缓存（botroam.go）：各图的锚点池、生活动作名池。
	anchors       map[string][][3]float64
	actions       []string
	actionsLoaded bool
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

// botFarmEffective 每图生效数（设计书 §三「每图为准，总数封顶」）：只认 keys 里的图；
// 各图之和超过总数按比例缩，余数按小数部分大的图依次 +1（平手按 keys 序）；之和不足
// 总数不补。总数 0＝空。
func botFarmEffective(g botFarmGroup, keys []string) map[string]int {
	out := map[string]int{}
	sum := 0
	for _, k := range keys {
		if n := g.Maps[k]; n > 0 {
			sum += n
		}
	}
	if sum == 0 || g.Total <= 0 {
		return out
	}
	capTotal := min(g.Total, sum)
	type frac struct {
		key string
		f   float64
	}
	var rest []frac
	got := 0
	for _, k := range keys {
		n := g.Maps[k]
		if n <= 0 {
			continue
		}
		v := float64(n) * float64(capTotal) / float64(sum)
		out[k] = int(v)
		got += int(v)
		rest = append(rest, frac{k, v - math.Floor(v)})
	}
	sort.SliceStable(rest, func(i, j int) bool { return rest[i].f > rest[j].f })
	for i := 0; got < capTotal; i++ {
		out[rest[i].key]++
		got++
	}
	return out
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
// 回空＝只在内存里生效。go test 编出的二进制一律回空：测试不往数据根写文件。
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

// botFarmStart 启动装载（New）：读得到就用文件里的，读不到 / 解析不了＝零值（一类都不投）。
func (s *Server) botFarmStart() {
	s.farm.started = time.Now().Add(botFarmDelay)
	if path := botFarmPath(); path != "" {
		if data, err := os.ReadFile(path); err == nil {
			var cfg botFarmConfig
			if json.Unmarshal(data, &cfg) == nil {
				s.farm.cfg = cfg
			}
		}
	}
	s.farm.cfg.sanitize(botFarmKeys)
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
			}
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
			budget--
		}
		live[sc.Resource] = have
	}
	s.farm.online = 0 // 对账后重数（这一拍新生成的也算）
	for _, bots := range live {
		s.farm.online += len(bots)
	}
	s.botShadowTick(botFarmEffective(s.farm.cfg.Offline, botFarmKeys), budget)
}

// botFarmClear 两类机器人全部下场（关开关 / 关服）。
func (s *Server) botFarmClear() {
	for _, pl := range s.players.Snapshot() {
		if pl.botLive() && pl.bot.resident {
			s.botRetire(pl)
		}
	}
	s.botShadowClear()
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

// botSpawnResident 往图 sc 投一只常驻机器人（设计书 §4.1 / §4.2）：建号档 → 套随机
// 套路内功 → 落到图内随机锚点 → 随机门派 → 无连接登录。调用方在事件循环上。
func (s *Server) botSpawnResident(sc scenedata.Scene) (*Player, error) {
	persona, err := s.botPersona()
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
	state.School.School = persona.school
	state.Scene, state.Resource = sc.Config, sc.Resource
	x, y, z := s.botAnchorSpot(sc)
	state.Position = [4]float64{x, y, z, rand.Float64() * 2 * math.Pi}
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

// botPersona 一个常驻机器人的人设。profile nil＝目录缺席，建号档原样。
type botPersona struct {
	name    string
	sex     int
	school  string
	profile *botProfile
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

func (s *Server) botPersona() (botPersona, error) {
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

const gmRobotUsage = ">usage: gm robot [online|offline total <N> | online|offline set <图> <N> | start | stop | clear]\r"

// gmRobotCommand 见文件头。
func (s *Server) gmRobotCommand(nc net.Conn, fields []string) {
	if len(fields) < 2 {
		s.gmRobotDump(nc)
		return
	}
	kind := strings.ToLower(fields[1])
	group := &s.farm.cfg.Online
	if kind == "offline" {
		group = &s.farm.cfg.Offline
	}
	switch {
	case kind == "start", kind == "stop":
		s.farm.cfg.Enabled = kind == "start"
		s.farm.failed = nil
		if !s.farm.cfg.Enabled {
			s.farm.on = false
			s.botFarmClear()
			s.farm.online = 0
		}
	case kind == "clear":
		s.farm.cfg.Online, s.farm.cfg.Offline = botFarmGroup{}, botFarmGroup{}
		s.farm.failed = nil
	case (kind == "online" || kind == "offline") && len(fields) >= 4 && strings.EqualFold(fields[2], "total"):
		n, ok := botFarmNumber(fields[3])
		if !ok {
			fmt.Fprintf(nc, ">gm robot: total=%q 不在 0..%d\r>end\r", fields[3], botFarmCapMax)
			return
		}
		group.Total = n
	case (kind == "online" || kind == "offline") && len(fields) >= 5 && strings.EqualFold(fields[2], "set"):
		n, ok := botFarmNumber(fields[4])
		key := strings.ToLower(fields[3])
		if !ok || !containsString(botFarmKeys, key) {
			fmt.Fprintf(nc, ">gm robot: set %s %s：图要是 city / school 类的 resource 短名，数量 0..%d\r>end\r", fields[3], fields[4], botFarmCapMax)
			return
		}
		if group.Maps == nil {
			group.Maps = map[string]int{}
		}
		if n == 0 {
			delete(group.Maps, key)
		} else {
			group.Maps[key] = n
		}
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

// gmRobotDump gm robot（裸命令）：面板「在线机器人和离线机器人」页的全量读数。行协议
// （面板 echocli 已剥前导 >；data.js parseRobotLines）：
//
//	robot: 在线 目标 T（封顶 C）在场 L；离线 目标 T2（封顶 C2）在场 L2；开关 开/停   计数头
//	scene|resource|名|类别|打工数|在线目标|在线生效|在线在场|离线目标|离线生效|离线在场  一行一图
//	end
//
// 打工数＝这张图可开的离线打工数（0＝投不了离线机器人）；生效＝botFarmEffective 缩放后。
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
	fmt.Fprintf(&b, ">robot: 在线 目标 %d（封顶 %d）在场 %d；离线 目标 %d（封顶 %d）在场 %d；开关 %s\r",
		sum(online), s.farm.cfg.Online.Total, sum(onlineLive), sum(offline), s.farm.cfg.Offline.Total, sum(offlineLive), switchOn)
	for _, sc := range botFarmSceneList {
		fmt.Fprintf(&b, ">scene|%s|%s|%s|%d|%d|%d|%d|%d|%d|%d\r", sc.Resource, switchSafeName(sc.Name),
			scenedata.CategoryName(sc.Category), s.botFarmJobs(sc.Resource),
			s.farm.cfg.Online.Maps[sc.Resource], online[sc.Resource], onlineLive[sc.Resource],
			s.farm.cfg.Offline.Maps[sc.Resource], offline[sc.Resource], offlineLive[sc.Resource])
	}
	b.WriteString(">end\r")
	fmt.Fprint(nc, b.String())
}
