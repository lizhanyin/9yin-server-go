package fssoloworld

// condview.go 规则表条件的统一取值面：internal/condrule 的四个接口（View 属性 /
// Records 容器·记录行·位图 / FuncView 函数门 / Clock 时间窗）在玩家存档上的那一份
// 实现。穿戴条件、任务接取闸、触发器 rule 条件、物品脚本分支、面板行级条件都从
// 这里取数——此前各写一套（playerCondView / taskGateView / triggerProp / condProp），
// 认识的属性各不相同。
//
// 口径（读法的分类与行形态见 condrule/forms.go）：
//
//	属性 Type 1        存档字段直出：实力点数、运行内功与五行、修炼位、性别、剧本、
//	                  等级、名俊两件、门派七件（rolestate.SchoolState）、内功点数
//	                  四件、经脉四件、称号、三种货币、GM 白名单的九个属性；其余数值
//	                  属性问战斗面板（已建好的那份，不现建）。认不到＝取不到。
//	                  状态类（2026-12-21，只有在线玩家有）：InParry 格挡中、HP / HPRatio /
//	                  MP / MPRatio 当前值；WeaponType 手持武器的物品种类（存档就有）。
//	容器 Type 2 / 3   ToolBox＝背包件数；BufferContainer＝在效 buff（在线玩家看战斗
//	                  在身列表；只有存档的看存档行 + 已穿装备给的）；Skill / NeiGong＝
//	                  已学武学与层数；EquipBox＝已穿件数；
//	                  XueWei / JingMai＝经脉系统；QingGong＝轻功层数与上限。
//	记录行 Type 4 / 5 Task_Accepted 状态格（各步完成＝2）；Repute_Record 数值 / 等级
//	                  （等级按 repute_level.ini）；job_rec 各列；clone_success_level_rec。
//	位图 Type 8       Task_Completed 已交；Origin_Completed 已获得身份（OriginGotten）；
//	                  CardRec 已收集卡片；OpenMapRec 已开图；Plot_Completed 剧情关键任务全交。
//	函数门 Type 19    27 活动开关（环境变量 / GM）；22 / 33 九阴志进行到第 N 章 / 第 N 章
//	                  已完成；106 当前修炼武学类型。别的函数不认。
//	时间窗 21/22/23  combatNow()。
//
// 没有数据的东西（业报、帮会、师徒、好友、剧情记录、阵法…）不在读法表里，照旧按
// 不满足。三个数据目录（内功 / 装备 / 经脉）首次用到才装载、一个取值面只装载一次；
// 数据根也是每个取值面只解析一次（跟任务目录走，见 condView.root）——装载入口每次
// 都要探一遍数据根，任务标记刷新是逐任务建取值面，不能每个叶子都去探。

import (
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/jyzdata"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/reputedata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

var (
	_ condrule.View     = (*condView)(nil)
	_ condrule.Records  = (*condView)(nil)
	_ condrule.FuncView = (*condView)(nil)
	_ condrule.Clock    = (*condView)(nil)
)

// condView 一个玩家（或一份存档）此刻的取值面。
type condView struct {
	s  *Server
	pl *Player // 可空：面板行级条件只带存档，没有玩家会话
	st *rolestate.RoleState
	// catalog 任务目录：已接任务状态、剧情关键任务要用。调用方手里有就给，没有
	// 现取（npcTaskCatalogOf 要探数据根，所以也只在第一次用到时取）。
	catalog *taskdata.Catalog
	// 下面几样首次用到才取；tried 记取过的（含取过没有的），位 1 内功目录 /
	// 2 装备目录 / 4 经脉系统 / 8 任务目录 / 16 数据根。
	neigong  *neigongdata.Catalog
	equip    *equipdata.Catalog
	jingmai  *jingmai.System
	dataRoot string
	tried    uint8
}

// condViewOf 玩家的取值面。catalog 可空（见 condView.catalog）。
func (s *Server) condViewOf(pl *Player, catalog *taskdata.Catalog) *condView {
	return &condView{s: s, pl: pl, st: &pl.roleState, catalog: catalog}
}

// stateCondView 只带存档的取值面（entergen 面板行级条件：登记面只给得到存档）。
func (s *Server) stateCondView(st *rolestate.RoleState) *condView {
	return &condView{s: s, st: st}
}

// root 数据根：跟任务目录走（npcTaskRootOf），一个取值面只解析一次。内功 / 装备
// 目录与函数门（九阴志）都从它取——它们的入口每次都要探一遍数据根。
func (v *condView) root() string {
	if v.tried&16 == 0 {
		v.tried |= 16
		v.dataRoot = npcTaskRootOf(v.taskCatalog())
	}
	return v.dataRoot
}

func (v *condView) neigongCatalog() *neigongdata.Catalog {
	if v.tried&1 == 0 {
		v.tried |= 1
		v.neigong = v.s.neiGongCatalogOfRoot(v.root())
	}
	return v.neigong
}

func (v *condView) equipCatalog() *equipdata.Catalog {
	if v.tried&2 == 0 {
		v.tried |= 2
		v.equip = v.s.equipCatalogOfRoot(v.root())
	}
	return v.equip
}

func (v *condView) jingMaiSystem() *jingmai.System {
	if v.tried&4 == 0 {
		v.tried |= 4
		v.jingmai = v.s.jingMaiSystemOf()
	}
	return v.jingmai
}

func (v *condView) taskCatalog() *taskdata.Catalog {
	if v.catalog == nil && v.tried&8 == 0 {
		v.tried |= 8
		v.catalog = v.s.npcTaskCatalogOf()
	}
	return v.catalog
}

// ---- 属性（Type 1）----

// Prop 玩家属性原文；认不到 ok=false。
func (v *condView) Prop(name string) (string, bool) {
	st := v.st
	switch name {
	case "PowerLevel":
		return strconv.Itoa(int(st.JingMaiState.PowerLevel)), true
	case "CurNeiGongWuXing":
		return strconv.Itoa(int(v.neigongCatalog().WuXingOf(st.CurNeiGong))), true
	case "CurNeiGong":
		return st.CurNeiGong, true
	case "FacultyName":
		return st.FacultyName, true
	case "Sex":
		return strconv.Itoa(st.Sex), true
	case "Level":
		return "1", true // 建号等级（0x0D 的 Level 字节）；角色等级系统未建
	case "GameStep":
		return strconv.Itoa(st.GameStep), true
	case "Book":
		book := st.Book
		if book == "" {
			book = rolestate.DefaultBook // 旧档回落缺省剧本（BuildRoleState 同口径）
		}
		return book, true
	case "TitleID":
		return strconv.Itoa(int(st.TitleID)), true
	case "VipStatus":
		return strconv.Itoa(btoi(v.s.vipActiveOf(st, rolestate.VipTypeNormal))), true
	case "SuperVipStatus":
		return strconv.Itoa(btoi(st.VipActive(rolestate.VipTypeJingXiu, combatNow().Unix()))), true
	case "CapitalType0":
		return strconv.FormatInt(st.Gold, 10), true
	case "CapitalType1":
		return strconv.FormatInt(st.Money, 10), true
	case "CapitalType2":
		return strconv.FormatInt(st.OfficialSilver, 10), true
	case "PhaseNeiGongLevel", "points":
		return strconv.Itoa(int(v.s.ngPointsOf(st).phase)), true
	case "YinLevel", "yin":
		return strconv.Itoa(int(v.s.ngPointsOf(st).yin)), true
	case "YangLevel", "yang":
		return strconv.Itoa(int(v.s.ngPointsOf(st).yang)), true
	case "TaijiLevel", "taiji":
		return strconv.Itoa(int(v.s.ngPointsOf(st).taiji)), true
	case "jmActCount":
		return strconv.Itoa(int(jingmai.ActLimitOf(st))), true
	case "JingMaiTotalLevel":
		return strconv.Itoa(int(jingmai.TotalLevel(st))), true
	case "CurJingMai":
		return st.JingMaiState.Cur, true
	case "LastJingMai":
		return st.JingMaiState.Last, true
	case "School":
		return st.School.School, true
	case "Force":
		return st.School.Force, true
	case "NewSchool":
		return st.School.NewSchool, true
	case "LastSchool":
		return st.School.LastSchool, true
	case "LeaveSchoolType":
		return strconv.Itoa(int(st.School.LeaveSchoolType)), true
	case "SchoolMark":
		return strconv.Itoa(int(st.School.SchoolMark)), true
	case "SchoolRuleValue":
		return strconv.Itoa(int(st.School.SchoolRuleValue)), true
	case "WeaponType":
		return strconv.Itoa(int(heldWeaponType(st))), true
	case "InParry", "HP", "HPRatio", "MP", "MPRatio":
		return v.liveProp(name)
	}
	if n, ok := gmPropOf(st, name); ok {
		return strconv.FormatInt(n, 10), true
	}
	// 其余数值属性问战斗面板——只问已经建好的那份（现建要解码 0x0D，且会探数据根）。
	if v.pl != nil && v.pl.panel != nil {
		if n, ok := v.pl.panel[name]; ok {
			return strconv.FormatFloat(n, 'f', -1, 64), true
		}
	}
	return "", false
}

// liveProp 状态类的属性（实时值，用户 2026-12-21 加）：InParry 格挡权威位（手动按住与自动举架
// 都算）、HP / MP 当前值与百分比（同下发的 HPRatio / MPRatio 帧，截整）。只有存档的取值面取不到。
// 锁同 combatantOf：各战斗锁之外调。
func (v *condView) liveProp(name string) (string, bool) {
	if v.pl == nil {
		return "", false
	}
	pl := v.pl
	if name == "InParry" {
		pl.parryMu.Lock()
		parrying := pl.parrying
		pl.parryMu.Unlock()
		return strconv.Itoa(btoi(parrying)), true
	}
	st := &pl.combat
	st.mu.Lock()
	v.s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	hp, maxHP, mp, maxMP := st.live.hp, st.live.maxHP, st.mp, playerMaxMP(pl)
	st.mu.Unlock()
	switch name {
	case "HP":
		return strconv.Itoa(hp), true
	case "MP":
		return strconv.Itoa(mp), true
	case "HPRatio":
		return strconv.Itoa(int(hpRatio(hp, maxHP))), true
	}
	return strconv.Itoa(int(mpRatio(mp, maxMP))), true
}

// ---- 容器（Type 2 / 3）----

// Container 容器里元素 id 的个数（prop 空）或那一列；没有这个元素 ok=false
// （个数给 0）。
func (v *condView) Container(name, id, prop string) (int64, bool) {
	st := v.st
	switch name {
	case "ToolBox":
		return int64(stateBagCount(st, id)), true
	case "EquipBox":
		n := int64(0)
		for i := range st.Equips {
			if strings.EqualFold(st.Equips[i].ConfigID, id) {
				n++
			}
		}
		return n, true
	case "BufferContainer":
		return v.buffValue(id, prop)
	case "SkillContainer":
		for i := range st.Skills {
			if strings.EqualFold(st.Skills[i].ConfigID, id) {
				return layerColumn(prop, st.Skills[i].Level, st.Skills[i].MaxLevel)
			}
		}
		return 0, prop == ""
	case "NeiGongContainer":
		for i := range st.NeiGong {
			if strings.EqualFold(st.NeiGong[i].ConfigID, id) {
				return layerColumn(prop, st.NeiGong[i].Level, st.NeiGong[i].MaxLevel)
			}
		}
		return 0, prop == ""
	case "QingGongContainer":
		for _, learned := range st.QingGongSkills {
			if strings.EqualFold(learned, id) {
				return layerColumn(prop, int(st.QingGongLevel[id]), int(qingGongMaxOf(st, id)))
			}
		}
		return 0, prop == ""
	case "XueWeiContainer":
		if sys := v.jingMaiSystem(); sys != nil && prop != "" {
			n, ok := sys.View(st).XueWei(id, prop)
			return int64(n), ok
		}
	case "JingMaiContainer":
		if sys := v.jingMaiSystem(); sys != nil && prop != "" {
			n, ok := sys.View(st).JingMai(id)
			return int64(n), ok
		}
	}
	return 0, false
}

// layerColumn 已学武学 / 轻功行的列：空＝有没有（1），Level / MaxLevel＝层数。
func layerColumn(prop string, level, maxLevel int) (int64, bool) {
	switch prop {
	case "":
		return 1, true
	case "Level":
		return int64(level), true
	case "MaxLevel":
		return int64(maxLevel), true
	}
	return 0, false
}

// liveBuff 战斗在身列表里 id 那一格（layerColumn 的口径：空 prop＝有没有，Level＝档）；不在 ok=false。
func liveBuff(list []combatBuff, id, prop string) (int64, bool) {
	for i := range list {
		if b := list[i]; strings.EqualFold(b.id, id) {
			return layerColumn(prop, b.level, 0)
		}
	}
	return 0, false
}

// buffValue 身上有没有这个 buff。在线玩家看战斗在身列表（用户 2026-12-21：以它为准）；只有存档的
// 取值面（面板行级条件）看存档行与已穿装备给的 buff（套装 / 特效）。空 prop＝有没有，Level＝档。
func (v *condView) buffValue(id, prop string) (int64, bool) {
	if v.pl != nil {
		st := &v.pl.combat
		st.mu.Lock()
		v.s.ensureLiveLocked(st, v.pl)
		found, known := liveBuff(st.live.buffs, id, prop)
		st.mu.Unlock()
		return found, known || prop == ""
	}
	now := combatNow().UnixMilli()
	for i := range v.st.Buffs {
		b := &v.st.Buffs[i]
		if (b.ExpireAt != 0 && b.ExpireAt < now) || !strings.EqualFold(b.ConfigID, id) {
			continue
		}
		return layerColumn(prop, b.Level, 0)
	}
	if cat := v.equipCatalog(); cat != nil {
		worn := make([]equipdata.Worn, 0, len(v.st.Equips))
		for i := range v.st.Equips {
			worn = append(worn, equipdata.Worn{ConfigID: v.st.Equips[i].ConfigID})
		}
		for _, ref := range cat.EquipmentBuffs(worn) {
			if strings.EqualFold(ref.ConfigID, id) {
				return layerColumn(prop, max(ref.Level, 1), 0)
			}
		}
	}
	return 0, prop == ""
}

// stateBagCount 身上某件的件数：背包＋保管箱（存档口径；与任务步骤行的拼写大小写不敏感）。
func stateBagCount(st *rolestate.RoleState, configID string) int {
	total := int(itemPointCount(st, configID))
	for i := range st.BagItems {
		if strings.EqualFold(st.BagItems[i].ConfigID, configID) {
			total += st.BagItems[i].Amount
		}
	}
	return total
}

// ---- 记录行（Type 4 / 5）----

// Cell 记录表里键为 key 的那一行第 col 列；没有这一行 ok=false。
func (v *condView) Cell(table, key string, col int) (int64, bool) {
	st := v.st
	switch table {
	case "Task_Accepted":
		id, err := strconv.Atoi(strings.TrimSpace(key))
		if err != nil || id <= 0 || !taskIDIn(st.TaskAccepted, uint32(id)) {
			return 0, false
		}
		if col != 6 { // 只认状态格（accept_rec_status）
			return 0, false
		}
		if catalog := v.taskCatalog(); catalog != nil && entergen.TaskSubmittable(st.TaskTrackOf(uint32(id)), catalog.StepsForTask(id)) {
			return 2, true // 各步已完成＝可提交
		}
		return 0, true
	case "Repute_Record":
		for i := range st.Reputes {
			if r := &st.Reputes[i]; r.Name == key {
				switch col {
				case 1:
					return int64(r.Count), true
				case 2:
					return int64(v.s.reputeLevel(key, r.Count)), true
				}
			}
		}
		return 0, false
	case "job_rec":
		for i := range st.Life.Jobs {
			if job := &st.Life.Jobs[i]; job.ID == key {
				return lifeJobCell(job, col)
			}
		}
	case "clone_success_level_rec":
		for i := range st.ClonePassLevels {
			if c := &st.ClonePassLevels[i]; c.Config == key && col >= 1 && col <= len(c.Levels) {
				return int64(c.Levels[col-1]), true // 第 c 列＝难度 c 的成功次数
			}
		}
	}
	return 0, false
}

// lifeJobCell job_rec 的一格（列序见 entergen/lifejobrec.go：0 职业 ID、1 等级、
// 2 本级熟练度、3 本级需求、4 / 5 保留、6 / 7 每日上限）。ID 与保留列不是数值格。
func lifeJobCell(job *rolestate.LifeJob, col int) (int64, bool) {
	switch col {
	case 1:
		return int64(job.Level), true
	case 2:
		return int64(job.Exp), true
	case 3:
		return int64(job.NextExp), true
	case 6, 7:
		return int64(job.Daily), true
	}
	return 0, false
}

// ---- 位图（Type 8）----

// Flag 位图表 table 的第 id 位。
func (v *condView) Flag(table string, id int64) bool {
	st := v.st
	switch table {
	case "Task_Completed":
		return id > 0 && id <= 0xFFFFFFFF && taskIDIn(st.TaskCompleted, uint32(id))
	case "Origin_Completed":
		return id > 0 && id <= 0x7FFFFFFF && int32In(st.OriginGotten, int32(id))
	case "CardRec":
		return id > 0 && id <= 0x7FFFFFFF && int32In(st.Cards.Collected, int32(id))
	case "OpenMapRec":
		return entergen.OpenMapOpened(st, id)
	case "Plot_Completed":
		keys := v.taskCatalog().PlotKeyTasks(int(id))
		for _, taskID := range keys {
			if !taskIDIn(st.TaskCompleted, uint32(taskID)) {
				return false
			}
		}
		return len(keys) > 0
	}
	return false
}

func int32In(list []int32, id int32) bool {
	for _, v := range list {
		if v == id {
			return true
		}
	}
	return false
}

// ---- 函数门（Type 19）----

// Func 本服认得的函数门：27 活动开关、22 / 33 九阴志、106 当前修炼武学类型。
// 别的函数 known=false。
func (v *condView) Func(id, arg string) (satisfied, known bool) {
	switch id {
	case "27":
		return activitySwitchOpen(arg), true
	case "22", "33":
		c := jyzdata.Cached(v.root())
		n, err := strconv.Atoi(strings.TrimSpace(arg))
		if err != nil || n < 1 {
			return false, true
		}
		stage, active := jyzStageOf(c.Len())
		if id == "22" { // 九阴志进行到第 N 章
			return int32(n) == stage && active != 0, true
		}
		return int32(n) < stage, true // 第 N 章已完成
	case "106":
		want, err := strconv.Atoi(strings.TrimSpace(arg))
		if err != nil {
			return false, true
		}
		return v.s.facultyTargetKind(v.st) == want, true
	}
	return false, false
}

// ---- 时间窗（Type 21 / 22 / 23）----

// Now 此刻（与战斗计时同一个缝：测试可拨）。
func (v *condView) Now() time.Time { return combatNow() }

// reputeValue 声望数值（Repute_Record 列 1）；没有该行按 0。
func (v *condView) reputeValue(name string) int64 {
	n, _ := v.Cell("Repute_Record", name, 1)
	return n
}

// ---- 声望等级 ----

var (
	reputeTableMu     sync.Mutex
	reputeTableRoot   string
	reputeTableCached *reputedata.Table
)

// reputeTable 声望等级表（进程级缓存，按规则表所在的数据根）。
func (s *Server) reputeTable() *reputedata.Table {
	root := taskGateRules()
	reputeTableMu.Lock()
	defer reputeTableMu.Unlock()
	if root == reputeTableRoot {
		return reputeTableCached
	}
	reputeTableRoot, reputeTableCached = root, nil
	if table, err := reputedata.Load(root); err == nil {
		reputeTableCached = table
	} else {
		s.trace("repute level: 声望等级表缺席（Repute_Record 等级格按 1）：%v", err)
	}
	return reputeTableCached
}

// reputeLevel 声望数值对应的等级；表缺席按 1。
func (s *Server) reputeLevel(name string, count int32) int32 {
	if table := s.reputeTable(); table != nil {
		return table.Level(name, int64(count))
	}
	return 1
}

// reputeLevelLogin 登录装载：存档声望行的第三格对齐等级表（旧档存的是 1 / 2 的
// 标志口径；Lua 宿主的记录镜像与存档回写都从这格读）。不改数值。
func (s *Server) reputeLevelLogin(pl *Player) {
	st := &pl.roleState
	for i := range st.Reputes {
		if level := s.reputeLevel(st.Reputes[i].Name, st.Reputes[i].Count); level != st.Reputes[i].Flag {
			st.Reputes[i].Flag = level
		}
	}
}

// ---- 活动开关（函数门 Func 27）----

// 活动 / 玩法开关：条件表里 Func 27 是 718 行「某活动开着」（1368 巫墟门派开关这类），
// Para2 是开关号。缺省全关——接取条件里带它的任务（闭包里 1251 条任务被函数门拦着，
// 绝大多数是它）不出；开了哪个，哪些任务才放出来。两个入口：环境变量
// NINEYIN_ACTIVITY_SWITCHES（逗号分隔的开关号，启动时读）与 GM 的 switch 子命令
// （运行期改，改完刷任务标记）。
var (
	activityMu   sync.RWMutex
	activityOpen map[string]bool
)

// setActivitySwitches 换一套开着的开关（nil / 空＝全关）。
func setActivitySwitches(ids []string) {
	next := map[string]bool{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			next[id] = true
		}
	}
	activityMu.Lock()
	activityOpen = next
	activityMu.Unlock()
}

// activitySwitchOpen 某个开关开没开；第一次问时按环境变量起一套。
func activitySwitchOpen(id string) bool {
	activityMu.RLock()
	loaded := activityOpen != nil
	open := activityOpen[strings.TrimSpace(id)]
	activityMu.RUnlock()
	if loaded {
		return open
	}
	setActivitySwitches(strings.Split(os.Getenv("NINEYIN_ACTIVITY_SWITCHES"), ","))
	return activitySwitchOpen(id)
}

// openActivitySwitches 开着的开关号（升序去重）。
func openActivitySwitches() []string {
	activitySwitchOpen("") // 触发装载
	activityMu.RLock()
	defer activityMu.RUnlock()
	ids := make([]string, 0, len(activityOpen))
	for id := range activityOpen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
