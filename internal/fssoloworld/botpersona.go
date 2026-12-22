package fssoloworld

// botpersona.go 人物数据（docs/combat/在线机器人与离线机器人设计书.md §4.2）：常驻机器人
// （在线 / 离线）的人设取自 <数据根>\ini\dummy_players.json——参考服「模拟在线玩家」的档案
// （三万余条：两千个人 × 34 张主城 / 门派图，各带站位）。直接读文件、不转表：这是换一份就全换
// 的种子数据，没人逐行改；换文件重启 world 生效。
//
// 用得到的列：name / sex / school / powerLevel / neiGongBuff（运行内功的书）/ card（风物志卡号）/
// scene / position / appearance（武器模型、衣裤鞋帽模型——几乎全是风物志卡的模型）。外观走本服
// 现成的通路：卡收进收集集并穿戴（江湖装档在用的身体卡顶在装备上，card.go）；武器卡要手持
// 同种类的真武器才显示，所以再从装备目录配一件该种类的真武器，套路也按兵器种类挑。成名内功名
// （neiGong）、性格标签、巡逻 / 走路方式 / 御风、出生动作不用。
//
// 懒装载、进程级缓存；文件缺席或解析不了＝回退随机人设（botRandomPersona 的姓池名池那套）。
// 已上场的机器人不换人设。

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/carddata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// botPersonaFile 人物数据文件：<数据根>\ini\dummy_players.json（与 robot_farm.json 同目录）；没有
// 数据根回空＝不用人物数据。测试换。
var botPersonaFile = func() string {
	farm := botFarmPath()
	if farm == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(farm), "dummy_players.json")
}

// ---- 目录 ----

// personaPos 站位（世界坐标）。
type personaPos struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Z      float64 `json:"z"`
	Orient float64 `json:"orient"`
}

// personaLook appearance：武器模型名（裸名；空＝徒手）与衣裤鞋帽模型路径——都是风物志卡的模型
// 串（卡目录 carddata 的 ModelData）。
type personaLook struct {
	Hat   string `json:"hat"`
	Cloth string `json:"cloth"`
	Pants string `json:"pants"`
	Shoes string `json:"shoes"`
	// Weapon 武器模型名；空＝徒手。
	Weapon string `json:"weapon"`
}

// personaEntry 一条人物数据（dummy_players.json 的 dummies[]；只收用得到的列，别的键解码时跳过）。
type personaEntry struct {
	Name       string      `json:"name"`
	Sex        int         `json:"sex"`         // 0 男 1 女
	School     string      `json:"school"`      // 门派 / 新门派 / 势力代码
	PowerLevel int         `json:"powerLevel"`  // 实力（0～160）→ 内功层数
	NeiGong    string      `json:"neiGongBuff"` // 运行内功：书的 ConfigID
	Card       int32       `json:"card"`        // 风物志卡号；0＝没有
	Scene      string      `json:"scene"`       // resource 短名；空＝哪张图都行
	Pos        personaPos  `json:"position"`
	Look       personaLook `json:"appearance"`
}

// personaCatalog 人物目录：全部条目＋各图的轮转序（装载时洗过一次的条目下标）。
type personaCatalog struct {
	entries []personaEntry
	byScene map[string][]int // resource → 条目下标（洗过的序）
	all     []int
	next    int64 // 轮转游标（只在事件循环上动）
}

// loadPersonaFile 读文件建目录。没有名字的条目不用。
func loadPersonaFile(path string) (*personaCatalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Dummies []personaEntry `json:"dummies"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	cat := &personaCatalog{entries: doc.Dummies, byScene: map[string][]int{}}
	for i := range cat.entries {
		e := &cat.entries[i]
		e.Name = strings.TrimSpace(e.Name)
		e.School = strings.ToLower(strings.TrimSpace(e.School))
		e.Scene = strings.ToLower(strings.TrimSpace(e.Scene))
		e.Look.Weapon = strings.ToLower(strings.TrimSpace(e.Look.Weapon))
		e.Look.Cloth = strings.ToLower(strings.TrimSpace(e.Look.Cloth))
		e.Look.Pants = strings.ToLower(strings.TrimSpace(e.Look.Pants))
		e.Look.Shoes = strings.ToLower(strings.TrimSpace(e.Look.Shoes))
		e.Look.Hat = strings.ToLower(strings.TrimSpace(e.Look.Hat))
		if e.Name == "" {
			continue
		}
		cat.all = append(cat.all, i)
		if e.Scene != "" {
			cat.byScene[e.Scene] = append(cat.byScene[e.Scene], i)
		}
	}
	rand.Shuffle(len(cat.all), func(i, j int) { cat.all[i], cat.all[j] = cat.all[j], cat.all[i] })
	for _, ids := range cat.byScene {
		rand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	}
	return cat, nil
}

// pick 给图 scene 挑下一个人物：先这张图自己的，没有从全部里挑；轮转着来，一轮之内不重样。
func (c *personaCatalog) pick(scene string) (int, bool) {
	pool := c.byScene[scene]
	if len(pool) == 0 {
		pool = c.all
	}
	if len(pool) == 0 {
		return 0, false
	}
	idx := pool[int(c.next%int64(len(pool)))]
	c.next++
	return idx, true
}

var personaCache = struct {
	sync.Mutex
	path   string
	cat    *personaCatalog
	err    error
	logged bool
}{}

// personaCatalogFor 懒装载（按路径缓存，读到过一次就不再读盘）；文件读不到 / 解析不了回 nil、
// 原因记在 err。
func personaCatalogFor(path string) *personaCatalog {
	if path == "" {
		return nil
	}
	personaCache.Lock()
	defer personaCache.Unlock()
	if personaCache.path == path {
		return personaCache.cat
	}
	cat, err := loadPersonaFile(path)
	personaCache.path, personaCache.cat, personaCache.err, personaCache.logged = path, cat, err, false
	return cat
}

// botPersonaWarm 启动时在事件循环外先把人物数据读进来（二十多 MB 的 JSON 解析要几百毫秒，等
// 投放器第一次取用时已经在缓存里）。
func botPersonaWarm() {
	if path := botPersonaFile(); path != "" {
		go personaCatalogFor(path)
	}
}

// botPersonaCatalog 人物目录；没有（没数据根 / 文件缺席或解析不了）回 nil——调用方回退随机
// 人设。装载结果 trace 一次。调用方在事件循环上。
func (s *Server) botPersonaCatalog() *personaCatalog {
	path := botPersonaFile()
	if path == "" {
		return nil
	}
	cat := personaCatalogFor(path)
	personaCache.Lock()
	fresh, err := !personaCache.logged, personaCache.err
	personaCache.logged = true
	personaCache.Unlock()
	if fresh {
		if cat != nil {
			s.trace("robot: 人物数据 %d 条（%s）", len(cat.entries), path)
		} else {
			s.trace("robot: 人物数据读不了，机器人回退随机人设: %v", err)
		}
	}
	return cat
}

// ---- 外观反查 ----

// personaWeaponChoices 每种兵器留几件真武器备选（武器卡顶在真武器上显示，真武器只提供种类与
// 动作集）。
const personaWeaponChoices = 8

// personaLookIndex 人物外观的反查（按卡目录 / 装备目录各建一次）。
type personaLookIndex struct {
	body    map[string]int32   // 卡性别|部位|模型 → 卡号（同模型取卡号最小的）
	weapon  map[string]int32   // 武器卡模型 → 卡号
	wtype   map[string]int32   // 武器模型的前缀（sword / blade…）→ 兵器种类（ItemType）
	real    map[string]string  // 真武器模型 → ConfigID（数据里少数不是卡的武器：sthorn_ywf_001 这类，按模型配到同一把）
	weapons map[int32][]string // 兵器种类 → 真武器 ConfigID（等级、品质低的在前，至多 personaWeaponChoices 件）
}

// personaWeaponPrefix 武器模型名的兵器前缀（sword_card_072 → sword；axe_card_003 → axe）。
func personaWeaponPrefix(model string) string {
	prefix, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(model)), "_")
	return prefix
}

// buildPersonaLooks 卡目录 / 装备目录 → 反查表。目录缺席（nil）那一半是空表。
func buildPersonaLooks(cards *carddata.Catalog, equips *equipdata.Catalog) *personaLookIndex {
	idx := &personaLookIndex{body: map[string]int32{}, weapon: map[string]int32{}, wtype: map[string]int32{},
		real: map[string]string{}, weapons: map[int32][]string{}}
	for _, id := range cards.IDs() {
		card, _ := cards.Get(id)
		for _, sex := range []int{carddata.SexMale, carddata.SexFemale} {
			for part, model := range cards.Slots(id, sex) {
				model = strings.ToLower(strings.TrimSpace(model))
				if model == "" {
					continue
				}
				if part == "Weapon" {
					if card.ItemType < 100 || card.ItemType >= 200 {
						continue // 不是兵器卡
					}
					if _, ok := idx.weapon[model]; !ok {
						idx.weapon[model] = id
					}
					if _, ok := idx.wtype[personaWeaponPrefix(model)]; !ok {
						idx.wtype[personaWeaponPrefix(model)] = card.ItemType
					}
					continue
				}
				switch part {
				case "Cloth", "Hat", "Pants", "Shoes":
				default:
					continue
				}
				key := fmt.Sprintf("%d|%s|%s", sex, part, model)
				if _, ok := idx.body[key]; !ok {
					idx.body[key] = id
				}
			}
		}
	}
	var weapons []personaWeapon
	equips.Each(func(item equipdata.Item) bool {
		if item.EquipType != "Weapon" || item.ItemType < 100 || item.ItemType >= 200 {
			return true
		}
		look, ok := equips.LookOf(item.ConfigID, 1)
		if !ok {
			return true // 没有外观的件不发武器模型
		}
		weapons = append(weapons, personaWeapon{ConfigID: item.ConfigID, ItemType: item.ItemType, Level: item.Level,
			Color: item.ColorLevel, Model: strings.ToLower(look.Model(1)), ActionSet: look.ActionSet})
		return true
	})
	idx.weapons, idx.real = personaWeaponsPick(weapons)
	return idx
}

// personaWeapon 建反查表时的一件真武器候选（装备目录里的武器件）。
type personaWeapon struct {
	ConfigID  string
	ItemType  int
	Level     int
	Color     int
	Model     string // 模型（小写）
	ActionSet string
}

// personaWeaponsPick 候选里每种兵器留等级、品质低的在前至多 personaWeaponChoices 件。剔除两
// 类件：NPC 道具武器（npcitem202 这类——武器卡没顶上时会露出来）、同一兵器种类里动作集不
// 标准的件（配给机器人会让它拿刀走别的姿势；表外的兵器种类不限）。顺带出「真武器模型 →
// ConfigID」（数据里少数不是卡的武器按模型配到同一把；动作集不标准的件也算，NPC 道具不算）。
func personaWeaponsPick(items []personaWeapon) (weapons map[int32][]string, real map[string]string) {
	weapons, real = map[int32][]string{}, map[string]string{}
	ranks := map[int32][]personaWeapon{}
	for _, w := range items {
		if w.ItemType < 100 || w.ItemType >= 200 || strings.HasPrefix(strings.ToLower(w.ConfigID), "npc") {
			continue
		}
		if w.Model != "" {
			if _, ok := real[w.Model]; !ok {
				real[w.Model] = w.ConfigID
			}
		}
		if standard := entergen.WeaponActionSetOf(w.ItemType); standard != "" && w.ActionSet != "" && w.ActionSet != standard {
			continue
		}
		ranks[int32(w.ItemType)] = append(ranks[int32(w.ItemType)], w)
	}
	for typ, list := range ranks {
		sort.Slice(list, func(i, j int) bool {
			if list[i].Level != list[j].Level {
				return list[i].Level < list[j].Level
			}
			if list[i].Color != list[j].Color {
				return list[i].Color < list[j].Color
			}
			return list[i].ConfigID < list[j].ConfigID
		})
		for _, w := range list[:min(len(list), personaWeaponChoices)] {
			weapons[typ] = append(weapons[typ], w.ConfigID)
		}
	}
	return weapons, real
}

var (
	personaLookMu     sync.Mutex
	personaLookCached *personaLookIndex
	personaLookCards  *carddata.Catalog
	personaLookEquips *equipdata.Catalog
)

// personaLooks 反查表（卡目录 / 装备目录换了才重建；建表要遍历两张目录，只在第一次用到时做）。
func (s *Server) personaLooks() *personaLookIndex {
	cards, equips := s.cardCatalogOf(), s.equipCatalogOf()
	personaLookMu.Lock()
	defer personaLookMu.Unlock()
	if personaLookCached == nil || personaLookCards != cards || personaLookEquips != equips {
		personaLookCached = buildPersonaLooks(cards, equips)
		personaLookCards, personaLookEquips = cards, equips
	}
	return personaLookCached
}

// ---- 人设 ----

// personaSex 人物数据的性别（0 男 1 女）→ 存档口径（1 男 2 女）；别的值随机。
func personaSex(sex int) int {
	if sex == 0 || sex == 1 {
		return 1 + sex
	}
	return 1 + rand.Intn(2)
}

// personaNgLevel 实力（0～160）→ 内功层数：实力低的贴下限、高的贴近满层。
func personaNgLevel(power, low, high int) int {
	if high <= low {
		return high
	}
	return low + (high-low)*min(max(power, 0), 160)/160
}

// personaSchool 人物数据的门派代码落存档（与 joinSchool 同口径）：newschool_* → NewSchool＋标记
// 1，force_* → Force，其余 → School。空代码不动。
func personaSchool(st *rolestate.SchoolState, code string) {
	switch {
	case code == "":
	case strings.HasPrefix(code, "newschool_"):
		st.NewSchool, st.SchoolMark = code, 1 // 客户端 have_school()：标记 1 且 NewSchool 非空才算有门派
	case strings.HasPrefix(code, "force_"):
		st.Force = code
	default:
		st.School = code
	}
}

// personaBodyCards 身体卡：数据带卡号且在目录里就穿它；它没声明的部位再按模型各反查一张（同模型
// 取卡号最小的）。加入的卡把它声明的部位都记进了 declared，后面的部位先被挡掉——不会重复加同一
// 张。武器的卡另算（botPersonaFrom）。sex＝存档口径。
func (s *Server) personaBodyCards(e *personaEntry, sex int, looks *personaLookIndex) []int32 {
	cards := s.cardCatalogOf()
	cardSex := carddata.Sex(sex)
	var ids []int32
	declared := map[string]string{}
	add := func(id int32) {
		ids = append(ids, id)
		for part, model := range cards.Slots(id, cardSex) {
			if declared[part] == "" {
				declared[part] = model
			}
		}
	}
	if e.Card > 0 {
		if _, ok := cards.Get(e.Card); ok {
			add(e.Card)
		}
	}
	for _, part := range []struct{ key, model string }{{"Cloth", e.Look.Cloth}, {"Hat", e.Look.Hat}, {"Pants", e.Look.Pants}, {"Shoes", e.Look.Shoes}} {
		if part.model == "" || declared[part.key] != "" {
			continue
		}
		id, ok := looks.body[fmt.Sprintf("%d|%s|%s", cardSex, part.key, part.model)]
		if !ok {
			continue
		}
		add(id)
	}
	return ids
}

// botArmedTaolu 主武器是这一类兵器的套路预设里随机一套；一套都没有回 nil（调用方退回徒手）。
func (s *Server) botArmedTaolu(itemType int32) *botTaolu {
	c := s.botTaoluCatalog()
	if c == nil {
		return nil
	}
	name, _ := botWeaponType(itemType)
	var pool []*botTaolu
	for i := range c.taolus {
		if t := &c.taolus[i]; len(t.weapons) > 0 && t.weapons[0].name == name {
			pool = append(pool, t)
		}
	}
	if len(pool) == 0 {
		return nil
	}
	return pool[rand.Intn(len(pool))]
}

// botPersonaProfile 人物数据的套路与内功：持械按兵器种类挑一套，没有（或徒手）退回徒手预设；
// 内功取数据里的运行内功（目录里没有就随机一本），层数按实力。目录缺席的项照随机人设回落。
func (s *Server) botPersonaProfile(e *personaEntry, weaponType int32) *botProfile {
	taolu := s.botUnarmedTaolu()
	if weaponType != 0 {
		if armed := s.botArmedTaolu(weaponType); armed != nil {
			taolu = armed
		}
	}
	if taolu == nil {
		return nil
	}
	var cfg botConfig
	cfg.taolu = taolu.key
	if books := s.botNeiGongBooks(); len(books) > 0 {
		book := books[rand.Intn(len(books))]
		if want := strings.TrimSpace(e.NeiGong); want != "" {
			if i := slices.IndexFunc(books, func(b neigongdata.BookEntry) bool { return strings.EqualFold(b.ConfigID, want) }); i >= 0 {
				book = books[i]
			}
		}
		cfg.neigong = book.ConfigID
		cfg.ngLevel = personaNgLevel(e.PowerLevel, botFarmNgMin, int(book.MaxLevel))
	}
	profile, err := s.botProfileOf(cfg)
	if err != nil {
		return nil
	}
	return profile
}

// botPersonaFrom 一条人物数据 → 这一只机器人的人设。名字 / 性别 / 门派 / 站位照数据；外观按
// 反查表穿卡、配真武器（looks 的表是空的就是没穿到）；套路与内功见 botPersonaProfile。
func (s *Server) botPersonaFrom(e *personaEntry, looks *personaLookIndex) botPersona {
	p := botPersona{name: e.Name, sex: personaSex(e.Sex), fromData: true}
	if e.Pos.X != 0 || e.Pos.Y != 0 || e.Pos.Z != 0 {
		pos := [4]float64{e.Pos.X, e.Pos.Y, e.Pos.Z, e.Pos.Orient}
		p.pos = &pos
	}
	var weaponType int32
	if e.Look.Weapon != "" {
		if id, ok := looks.weapon[e.Look.Weapon]; ok {
			card, _ := s.cardCatalogOf().Get(id)
			p.cards, weaponType = []int32{id}, card.ItemType
		} else if id, ok := looks.real[e.Look.Weapon]; ok {
			p.weapon = id // 数据里的武器本来就是把真武器（不是卡）：按模型配到同一把
			if item, ok := s.equipCatalogOf().Item(id); ok {
				weaponType = int32(item.ItemType)
			}
		} else {
			weaponType = looks.wtype[personaWeaponPrefix(e.Look.Weapon)] // 模型对不上的卡（blade_card_027 这类）：按兵器前缀给真武器
		}
	}
	if weaponType != 0 && p.weapon == "" {
		if items := looks.weapons[weaponType]; len(items) > 0 {
			p.weapon = items[rand.Intn(len(items))]
		}
	}
	p.cards = append(p.cards, s.personaBodyCards(e, p.sex, looks)...)
	p.school = e.School
	p.profile = s.botPersonaProfile(e, weaponType)
	return p
}

// botPersonaFor 往图 scene 投一只机器人的人设：有人物数据从这张图的人里轮转着挑，没有回退随机
// 人设。
func (s *Server) botPersonaFor(scene string) (botPersona, error) {
	if cat := s.botPersonaCatalog(); cat != nil {
		if i, ok := cat.pick(scene); ok {
			return s.botPersonaFrom(&cat.entries[i], s.personaLooks()), nil
		}
	}
	return s.botRandomPersona()
}

// botPersonaApply 人设里带外观的部分落到档上（建档之后、登录之前）：风物志卡收进收集集并穿戴
// （江湖装档在用的身体卡顶在装备上、武器卡顶在同种类的真武器上——card.go），武器槽放那件
// 真武器。
func (s *Server) botPersonaApply(p *botPersona, st *rolestate.RoleState) {
	for _, id := range p.cards {
		if cardAddCollected(st, id) && len(st.Cards.Equipped) < cardMaxEquipped {
			st.Cards.Equipped = append(st.Cards.Equipped, id)
		}
	}
	if p.weapon == "" {
		return
	}
	item, ok := s.equipCatalogOf().Item(p.weapon)
	if !ok {
		return
	}
	worn := rolestate.EquipItem{Slot: entergen.EquipSlotWeapon, ConfigID: item.ConfigID, ItemType: item.ItemType,
		EquipType: item.EquipType, ItemTraits: s.itemTraitsOf(item.ConfigID)}
	worn.Seq, worn.UID = st.NextItemSeq(), st.NewItemUID(time.Now().Unix())
	st.Equips = append(st.Equips, worn)
}
