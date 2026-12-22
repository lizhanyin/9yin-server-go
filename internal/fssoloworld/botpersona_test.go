// botpersona_test.go 人物数据（botpersona.go）：目录装载与按图轮转、门派三格、实力→层数、外观
// 反查表、人设落到档上（名字 / 性别 / 门派 / 卡 / 武器）、离线化身、没有人物数据回退随机人设
// （docs/combat/在线机器人与离线机器人设计书.md §十二）。
package fssoloworld

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/carddata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/scenedata"
)

// personaFixture 把人物数据文件换成一段 JSON（写到临时目录），用例结束还原。回文件路径。
func personaFixture(t *testing.T, doc string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dummy_players.json")
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := botPersonaFile
	botPersonaFile = func() string { return path }
	t.Cleanup(func() { botPersonaFile = prev })
	return path
}

const personaDoc = `{"dummies":[
 {"name":" 上官凌霄 ","sex":1,"school":"School_Kunlun","level":44,"powerLevel":106,"character":4,"scene":"City01",
  "action":"stand","neiGongBuff":"ng_xt_004","position":{"x":610.41,"y":-94.306,"z":439.66,"orient":0.179},
  "appearance":{"weapon":"Blade_Card_032n_Spe","weaponName":"blade_card_032n_spe","weaponMode":"blade1_1","actionSet":"1h",
   "cloth":"Obj\\Char\\g_festival_1_9a\\g_cloth_1_9","pants":"obj\\char\\g_festival_1_9a\\g_pants_1_9"}},
 {"name":"上官凭澜","sex":0,"school":"school_tangmen","powerLevel":144,"scene":"city01","neiGongBuff":"ng_jh_305","card":922,
  "appearance":{"cloth":"obj\\char\\b_festival_1_83\\b_cloth_1_83","weapon":"bow_card_005","actionSet":"2h"},
  "patrol":[{"x":1,"y":2,"z":3,"orient":0},{"x":4,"y":5,"z":6,"orient":0}]},
 {"name":"无图之人","sex":0,"school":"force_yihua","powerLevel":18,"neiGongBuff":"ng_ts_004","appearance":{}},
 {"sex":0,"scene":"city01"}
]}`

// TestPersonaLoad 目录装载：只收用得到的列、名字 / 代码 / 模型归一（去空白、转小写）、没有名字的
// 不用、按图分池；轮转着挑，一轮之内不重样，图里没有的从全部里挑；坏文件报错；进程级缓存按
// 路径、读到过一次不再读盘。
func TestPersonaLoad(t *testing.T) {
	path := personaFixture(t, personaDoc)
	cat, err := loadPersonaFile(path)
	if err != nil {
		t.Fatalf("装载: %v", err)
	}
	if len(cat.entries) != 4 || len(cat.all) != 3 || len(cat.byScene["city01"]) != 2 {
		t.Fatalf("条数：entries=%d all=%d city01=%d", len(cat.entries), len(cat.all), len(cat.byScene["city01"]))
	}
	e := cat.entries[0]
	if e.Name != "上官凌霄" || e.Sex != 1 || e.School != "school_kunlun" || e.Scene != "city01" || e.PowerLevel != 106 ||
		e.NeiGong != "ng_xt_004" || e.Card != 0 || e.Pos != (personaPos{610.41, -94.306, 439.66, 0.179}) {
		t.Fatalf("首条：got %+v", e)
	}
	if e.Look.Weapon != "blade_card_032n_spe" || e.Look.Cloth != `obj\char\g_festival_1_9a\g_cloth_1_9` ||
		e.Look.Pants != `obj\char\g_festival_1_9a\g_pants_1_9` || e.Look.Hat != "" {
		t.Fatalf("首条外观：got %+v", e.Look)
	}
	if second := cat.entries[1]; second.Card != 922 || second.Look.Weapon != "bow_card_005" { // patrol 等用不到的键跳过
		t.Fatalf("第二条：got %+v", second)
	}
	// 轮转：city01 池里两条，前两次挑到的是这两个，第三次回到第一个。
	first, ok := cat.pick("city01")
	second, ok2 := cat.pick("city01")
	third, _ := cat.pick("city01")
	if !ok || !ok2 || first == second || third != first || cat.entries[first].Scene != "city01" || cat.entries[second].Scene != "city01" {
		t.Fatalf("city01 轮转：%d %d %d", first, second, third)
	}
	// 别的图从全部池里挑：一轮之内三条（含无图之人）都出现。
	seen := map[string]bool{}
	for i := 0; i < len(cat.all); i++ {
		idx, ok := cat.pick("nowhere")
		if !ok {
			t.Fatal("全部池里该挑得到")
		}
		seen[cat.entries[idx].Name] = true
	}
	if len(seen) != 3 {
		t.Fatalf("一轮之内三条都该出现：got %v", seen)
	}
	// 进程级缓存：按路径，读到过一次不再读盘。
	if cached := personaCatalogFor(path); cached == nil || len(cached.all) != 3 {
		t.Fatalf("缓存：got %v", cached)
	}
	_ = os.Remove(path)
	if cached := personaCatalogFor(path); cached == nil || len(cached.all) != 3 {
		t.Fatal("同一路径应吃缓存（文件删了也还在）")
	}
	// 空路径 / 坏文件 / 文件缺席回 nil。
	if personaCatalogFor("") != nil {
		t.Fatal("空路径回 nil")
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	_ = os.WriteFile(bad, []byte("{oops"), 0o644)
	if _, err := loadPersonaFile(bad); err == nil || personaCatalogFor(bad) != nil {
		t.Fatalf("坏文件应报错、回 nil：err=%v", err)
	}
	if _, err := loadPersonaFile(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("文件缺席应报错")
	}
	if personaCatalogFor(filepath.Join(t.TempDir(), "missing.json")) != nil {
		t.Fatal("文件缺席回 nil")
	}
}

// TestPersonaSchoolNg 门派代码落三格（与拜师同口径）；实力→内功层数；性别归一；武器前缀。
func TestPersonaSchoolNg(t *testing.T) {
	var st rolestate.SchoolState
	personaSchool(&st, "school_wudang")
	personaSchool(&st, "newschool_gumu")
	personaSchool(&st, "force_taohua")
	personaSchool(&st, "")
	if st.School != "school_wudang" || st.NewSchool != "newschool_gumu" || st.SchoolMark != 1 || st.Force != "force_taohua" {
		t.Fatalf("门派三格：got %+v", st)
	}
	for _, c := range []struct{ power, low, high, want int }{
		{0, 10, 30, 10}, {80, 10, 30, 20}, {160, 10, 30, 30}, {200, 10, 30, 30}, {-5, 10, 30, 10}, {100, 36, 36, 36}, {44, 10, 49, 20},
	} {
		if got := personaNgLevel(c.power, c.low, c.high); got != c.want {
			t.Fatalf("实力 %d → 层 [%d,%d]：got %d，want %d", c.power, c.low, c.high, got, c.want)
		}
	}
	male, female, other := personaSex(0), personaSex(1), personaSex(7) // 7 只调一次：别的值是随机的
	if male != 1 || female != 2 || (other != 1 && other != 2) {
		t.Fatalf("性别归一：0→%d 1→%d 7→%d", male, female, other)
	}
	if personaWeaponPrefix("Sword_Card_072") != "sword" || personaWeaponPrefix("axe_card_003") != "axe" || personaWeaponPrefix("") != "" {
		t.Fatal("武器前缀")
	}
}

// TestPersonaWeaponsPick 真武器候选的挑选：剔除 NPC 道具武器与动作集不标准的件（表外的兵器
// 种类不限）、每种按等级 / 品质 / ConfigID 升序至多 personaWeaponChoices 件、模型 → ConfigID
// （动作集不标准的也算，NPC 道具不算）。
func TestPersonaWeaponsPick(t *testing.T) {
	mk := func(id string, typ, level int, model, set string) personaWeapon {
		return personaWeapon{ConfigID: id, ItemType: typ, Level: level, Model: model, ActionSet: set}
	}
	var items []personaWeapon
	for i := 10; i >= 1; i-- { // 同级同品质按 ConfigID 升序；十件只留八件
		items = append(items, mk(fmt.Sprintf("sword_%02d", i), 102, 5, fmt.Sprintf("sword_m%02d", i), "2h"))
	}
	items = append(items,
		mk("npcitem202", 102, 0, "npcitem202", "2h"), // NPC 道具武器：两处都不要
		mk("blade_odd", 101, 1, "blade_odd", "4h"),   // 动作集不标准：不进备选，模型表里要有
		mk("blade_ok", 101, 2, "blade_ok", "1h"),     // 标准动作集
		mk("blade_blank", 101, 3, "", ""),            // 没写动作集＝按种类回落，算标准；没模型不进模型表
		mk("bow_x", 118, 1, "bow_x", "9h"),           // 表外兵器种类：动作集不限
		mk("arrow_bad", 99, 1, "arrow_bad", ""),      // 装备段（100–199）之外：两处都不要
	)
	weapons, real := personaWeaponsPick(items)
	if got := weapons[102]; len(got) != personaWeaponChoices || got[0] != "sword_01" || got[7] != "sword_08" {
		t.Fatalf("单剑备选：got %v", got)
	}
	if got := weapons[101]; !slices.Equal(got, []string{"blade_ok", "blade_blank"}) {
		t.Fatalf("单刀备选：got %v", got)
	}
	if got := weapons[118]; !slices.Equal(got, []string{"bow_x"}) {
		t.Fatalf("表外兵器种类：got %v", got)
	}
	if _, ok := weapons[99]; ok {
		t.Fatal("装备段之外的种类不该进备选")
	}
	if _, ok := real["arrow_bad"]; ok {
		t.Fatal("装备段之外的件不该进模型表")
	}
	if _, ok := real["blade_blank"]; ok {
		t.Fatal("没写模型的件不该进模型表")
	}
	if real["blade_odd"] != "blade_odd" || real["blade_ok"] != "blade_ok" || real["bow_x"] != "bow_x" || real["sword_m01"] != "sword_01" {
		t.Fatalf("模型表：got %v", real)
	}
	if _, ok := real["npcitem202"]; ok {
		t.Fatal("NPC 道具武器不进模型表")
	}
	if len(real) != 13 { // 单剑十把＋单刀两把（含动作集不标准的那把）＋弓一把
		t.Fatalf("模型表条数：got %d（%v）", len(real), real)
	}
	// 等级、品质都相同才按 ConfigID：等级 1 的排在等级 0 之后的写法也要按等级来。
	w2, _ := personaWeaponsPick([]personaWeapon{mk("b_hi", 102, 9, "", "2h"), mk("a_lo", 102, 1, "", "2h"), mk("c_mid", 102, 1, "", "2h")})
	if !slices.Equal(w2[102], []string{"a_lo", "c_mid", "b_hi"}) {
		t.Fatalf("按等级再按 ConfigID：got %v", w2[102])
	}
	w3, _ := personaWeaponsPick([]personaWeapon{{ConfigID: "a_hi", ItemType: 102, Level: 1, Color: 5}, {ConfigID: "b_lo", ItemType: 102, Level: 1, Color: 1}, {ConfigID: "c_mid", ItemType: 102, Level: 1, Color: 3}})
	if !slices.Equal(w3[102], []string{"b_lo", "c_mid", "a_hi"}) {
		t.Fatalf("同级按品质：got %v", w3[102])
	}
	empty, emptyReal := personaWeaponsPick(nil)
	if empty == nil || real == nil || len(empty) != 0 || len(emptyReal) != 0 {
		t.Fatal("空候选给空表")
	}
}

// cardWeaponModel 这张卡任一性别的 Weapon 槽模型（小写）；没有给空串。
func cardWeaponModel(cards *carddata.Catalog, id int32) string {
	for _, sex := range []int{carddata.SexMale, carddata.SexFemale} {
		if model := strings.ToLower(cards.Slots(id, sex)["Weapon"]); model != "" {
			return model
		}
	}
	return ""
}

// TestPersonaLooksIndex 反查表：目录缺席是空表；有目录时兵器卡的模型能反查回同模型里卡号最小的
// 那张、前缀对得到兵器种类、每种兵器都配得出真武器（等级不递减、都有外观、至多 personaWeaponChoices 件）。
func TestPersonaLooksIndex(t *testing.T) {
	empty := buildPersonaLooks(nil, nil)
	if empty == nil || len(empty.body) != 0 || len(empty.weapon) != 0 || len(empty.wtype) != 0 || len(empty.weapons) != 0 {
		t.Fatalf("目录缺席应是空表：got %+v", empty)
	}
	s := newNpcTestServer(t)
	cards, equips := s.cardCatalogOf(), s.equipCatalogOf()
	if cards == nil || equips == nil {
		t.Skip("卡 / 装备目录缺席")
	}
	idx := s.personaLooks()
	if idx != s.personaLooks() {
		t.Fatal("反查表该缓存")
	}
	// 第一张带 Weapon 槽的兵器卡（卡号升序）：它的模型反查回来就是它自己。
	var first int32
	var model string
	for _, id := range cards.IDs() {
		card, _ := cards.Get(id)
		if card.ItemType >= 100 && card.ItemType < 200 {
			if m := cardWeaponModel(cards, id); m != "" {
				first, model = id, m
				break
			}
		}
	}
	if first == 0 {
		t.Skip("目录里没有兵器卡")
	}
	card, _ := cards.Get(first)
	if idx.weapon[model] != first || idx.wtype[personaWeaponPrefix(model)] != card.ItemType {
		t.Fatalf("兵器卡 %d 的模型 %s：反查到 %d、种类 %d", first, model, idx.weapon[model], idx.wtype[personaWeaponPrefix(model)])
	}
	weapons := idx.weapons[card.ItemType]
	if len(weapons) == 0 || len(weapons) > personaWeaponChoices {
		t.Fatalf("兵器种类 %d 的真武器：got %v", card.ItemType, weapons)
	}
	prev := -1
	for _, id := range weapons {
		item, ok := equips.Item(id)
		if !ok || item.EquipType != "Weapon" || item.ItemType != int(card.ItemType) || item.Level < prev {
			t.Fatalf("真武器 %s：got %+v（等级该不递减，上一个 %d）", id, item, prev)
		}
		look, ok := equips.LookOf(id, 1)
		if !ok || strings.HasPrefix(strings.ToLower(id), "npc") {
			t.Fatalf("真武器 %s 该有外观、不该是 NPC 道具武器", id)
		}
		if standard := entergen.WeaponActionSetOf(item.ItemType); standard != "" && look.ActionSet != "" && look.ActionSet != standard {
			t.Fatalf("真武器 %s 的动作集 %q 不标准（%s）", id, look.ActionSet, standard)
		}
		prev = item.Level
	}
	// 每一种的真武器备选都只收武器件（衣帽裤鞋虽然同在装备段 100–199 里，不能混进来）。
	for typ, list := range idx.weapons {
		for _, id := range list {
			if item, ok := equips.Item(id); !ok || item.EquipType != "Weapon" || item.ItemType != int(typ) {
				t.Fatalf("兵器种类 %d 的备选 %s 不是这一类的武器件：%+v", typ, id, item)
			}
		}
	}
	// 备选里的件动作集都标准：按种类取一件穿上，外观组里的动作集就是这件（外观数据没有就按种类）的。
	if first := weapons[0]; first != "" {
		var st rolestate.RoleState
		s.botPersonaApply(&botPersona{weapon: first}, &st)
		item, _ := equips.Item(first)
		want := entergen.WeaponActionSetOf(item.ItemType)
		if look, ok := equips.LookOf(first, 1); ok && look.ActionSet != "" {
			want = look.ActionSet
		}
		got := ""
		for _, pr := range entergen.EquipAppearanceProps(&st) {
			if pr.Name == "ActionSet" {
				got = pr.Value.Text
			}
		}
		if got != want {
			t.Fatalf("手持 %s 的动作集：got %q，want %q", first, got, want)
		}
	}
	// 数据里的武器是把真武器（不是卡）时按模型配到同一把、不穿卡；兵器种类照样定得出来——
	// 配得出持械套路的那几类，套路就是持械的（每种兵器看一把）。模型同时是某张兵器卡的
	// （真武器 ssword_wyjt_60701 的模型就是 sword_card_040）走穿卡那一支，不在这里。
	seen, armed := map[int32]bool{}, 0
	for model, id := range idx.real {
		if idx.weapon[model] != 0 {
			continue
		}
		item, _ := equips.Item(id)
		if seen[int32(item.ItemType)] {
			continue
		}
		seen[int32(item.ItemType)] = true
		e := personaEntry{Sex: 0}
		e.Look.Weapon = model
		p := s.botPersonaFrom(&e, idx)
		if p.weapon != id || len(p.cards) != 0 || p.weapon == "" {
			t.Fatalf("真武器模型 %s：got weapon=%q cards=%v，want %s", model, p.weapon, p.cards, id)
		}
		if s.botArmedTaolu(int32(item.ItemType)) == nil {
			continue
		}
		armed++
		name, _ := botWeaponType(int32(item.ItemType))
		if p.profile == nil || p.profile.taolu == nil || len(p.profile.taolu.weapons) == 0 || p.profile.taolu.weapons[0].name != name {
			t.Fatalf("按模型配到的 %s（种类 %d）该配持械套路 %s：got %+v", id, item.ItemType, name, p.profile)
		}
	}
	if armed == 0 {
		t.Fatal("真武器里该有配得出持械套路的兵器种类")
	}
}

// TestBotPersonaFromData 有人物数据时人设取自数据：名字 / 性别 / 门派 / 站位照数据，内功取数据里的
// 运行内功、层数按实力；生成的常驻机器人门派落 NewSchool 格＋标记 1、站位取数据、撞名加序号；
// 读数头带条数。
func TestBotPersonaFromData(t *testing.T) {
	f := botOwnerPrep(t, newCombatFixture(t, 8, nil))
	s := f.s
	sc := farmScene(f)
	farmScenes(t, s, sc)
	personaFixture(t, `{"dummies":[{"name":"人物甲","sex":1,"school":"Newschool_Gumu","powerLevel":120,"neiGongBuff":"ng_wd_001","scene":"`+
		strings.ToUpper(f.scene)+`","position":{"x":100,"y":5,"z":200,"orient":0.5}}]}`)
	p, err := s.botPersonaFor(f.scene)
	if err != nil {
		t.Fatalf("人设: %v", err)
	}
	if !p.fromData || p.name != "人物甲" || p.sex != 2 || p.school != "newschool_gumu" || p.pos == nil || *p.pos != [4]float64{100, 5, 200, 0.5} {
		t.Fatalf("人设：got name=%q sex=%d school=%q pos=%v fromData=%v", p.name, p.sex, p.school, p.pos, p.fromData)
	}
	// 内功：数据里的书（目录里有这一本才认），层按实力 120；目录里没有也该随机一本。
	if p.profile == nil || p.profile.taolu == nil {
		t.Fatalf("人设该带套路内功：got %+v", p.profile)
	}
	if i := slices.IndexFunc(s.botNeiGongBooks(), func(b neigongdata.BookEntry) bool { return b.ConfigID == "ng_wd_001" }); i >= 0 {
		book := s.botNeiGongBooks()[i]
		if p.profile.neigong != "ng_wd_001" || p.profile.ngLevel != personaNgLevel(120, botFarmNgMin, int(book.MaxLevel)) {
			t.Fatalf("内功应取数据里的 ng_wd_001、层按实力：got %+v", p.profile)
		}
	}
	if lines := botLines(gmTaskReply(t, func(nc net.Conn) { s.gmRobotCommand(nc, nil) })); !strings.HasSuffix(lines[0], "；人物 1") {
		t.Fatalf("读数头应带人物数据条数：got %v", lines)
	}
	bot, err := s.botSpawnResident(sc)
	if err != nil {
		t.Fatalf("生成: %v", err)
	}
	school := bot.roleState.School
	if bot.Name != "人物甲" || bot.roleState.Sex != 2 || school.School != "" || school.NewSchool != "newschool_gumu" || school.SchoolMark != 1 ||
		bot.roleState.Position != [4]float64{100, 5, 200, 0.5} {
		t.Fatalf("生成的机器人：name=%q sex=%d school=%+v pos=%v", bot.Name, bot.roleState.Sex, school, bot.roleState.Position)
	}
	// 同一个人再投一只：名字已被占，加序号（botEnter 的撞名规则）。
	again, err := s.botSpawnResident(sc)
	if err != nil || again.Name != "人物甲2" {
		t.Fatalf("撞名应加序号：name=%q err=%v", again.Name, err)
	}
}

// TestBotPersonaDress 外观：人物数据带兵器卡模型与衣模型时穿上对应的卡（收集＋穿戴）、配一件
// 同种类的真武器、套路按兵器种类挑；落到档上后装饰层里武器卡的模型顶在真武器上、身体卡顶在
// 布衣上。目录缺席跳过。
func TestBotPersonaDress(t *testing.T) {
	f := botOwnerPrep(t, newCombatFixture(t, 8, nil))
	s := f.s
	farmScenes(t, s, farmScene(f))
	cards := s.cardCatalogOf()
	if cards == nil || s.equipCatalogOf() == nil || s.botTaoluCatalog() == nil {
		t.Skip("卡 / 装备 / 套路目录缺席")
	}
	idx := s.personaLooks()
	// 从目录里挑（卡号升序里头一张、且反查回来就是它自己的）：带 Weapon 槽的兵器卡（配得出真武器的）、
	// 声明 Cloth 的身体卡——都按男号（人设也是男号）。
	var weaponCard, clothCard int32
	var weaponModel, clothModel string
	for _, id := range cards.IDs() {
		card, _ := cards.Get(id)
		if weaponCard == 0 && card.ItemType >= 100 && card.ItemType < 200 {
			if m := strings.ToLower(cards.Slots(id, carddata.SexMale)["Weapon"]); m != "" && idx.weapon[m] == id && len(idx.weapons[card.ItemType]) > 0 {
				weaponCard, weaponModel = id, m
			}
		}
		if clothCard == 0 {
			if m := strings.ToLower(cards.Slots(id, carddata.SexMale)["Cloth"]); m != "" && idx.body["1|Cloth|"+m] == id {
				clothCard, clothModel = id, m
			}
		}
	}
	if weaponCard == 0 || clothCard == 0 {
		t.Skip("目录里没有兵器卡或身体卡")
	}
	e := personaEntry{Sex: 0, Card: clothCard, PowerLevel: 160}
	e.Look.Weapon, e.Look.Cloth = weaponModel, clothModel
	p := s.botPersonaFrom(&e, idx)
	if !slices.Contains(p.cards, weaponCard) || !slices.Contains(p.cards, clothCard) || p.weapon == "" || !p.fromData {
		t.Fatalf("人设应带兵器卡 %d、身体卡 %d 与真武器：cards=%v weapon=%q", weaponCard, clothCard, p.cards, p.weapon)
	}
	item, ok := s.equipCatalogOf().Item(p.weapon)
	wcard, _ := cards.Get(weaponCard)
	if !ok || int32(item.ItemType) != wcard.ItemType {
		t.Fatalf("真武器该是兵器卡的同种类（%d）：got %+v", wcard.ItemType, item)
	}
	// 套路按兵器种类挑：挑得到时主武器就是这一类，挑不到是徒手预设。
	if p.profile == nil || p.profile.taolu == nil {
		t.Fatalf("人设该带套路：got %+v", p.profile)
	} else if name, _ := botWeaponType(wcard.ItemType); len(p.profile.taolu.weapons) == 0 ||
		(p.profile.taolu.weapons[0].name != name && p.profile.taolu.weapons[0].name != botWeaponUnarmed) {
		t.Fatalf("持械套路该是 %s 或徒手：got %+v", name, p.profile.taolu.weapons)
	}
	// 落档：卡收进收集集（升序）并穿戴；武器槽有那件真武器（行身份齐全）。
	var st rolestate.RoleState
	s.botPersonaApply(&p, &st)
	if !slices.Equal(st.Cards.Collected, []int32{min(weaponCard, clothCard), max(weaponCard, clothCard)}) || len(st.Cards.Equipped) != 2 {
		t.Fatalf("卡：collected=%v equipped=%v", st.Cards.Collected, st.Cards.Equipped)
	}
	if len(st.Equips) != 1 || st.Equips[0].Slot != entergen.EquipSlotWeapon || st.Equips[0].ConfigID != p.weapon ||
		st.Equips[0].ItemType != item.ItemType || st.Equips[0].EquipType != item.EquipType || st.Equips[0].UID == "" || st.Equips[0].Seq != 1 {
		t.Fatalf("真武器行：got %+v", st.Equips)
	}
	// 装饰层（cosmeticLayersOf 读存档）：武器卡的模型顶在真武器上、身体卡顶在布衣上。没穿武器时武器卡不显示。
	layers := cosmeticLayersOf(&st)
	if strings.ToLower(layers.Weapon) != cardWeaponModel(cards, weaponCard) || layers.WeaponMode == "" ||
		strings.ToLower(layers.Cards["Cloth"]) != clothModel {
		t.Fatalf("装饰层：weapon=%q mode=%q cards=%v", layers.Weapon, layers.WeaponMode, layers.Cards)
	}
	unarmed := st
	unarmed.Equips = nil
	if layers := cosmeticLayersOf(&unarmed); layers.Weapon != "" {
		t.Fatalf("没手持武器时武器卡不该显示：got %q", layers.Weapon)
	}
	// 同一张卡在人设里出现两次只穿一次。
	var dup rolestate.RoleState
	s.botPersonaApply(&botPersona{cards: []int32{5, 5, 6}}, &dup)
	if !slices.Equal(dup.Cards.Equipped, []int32{5, 6}) {
		t.Fatalf("重复的卡只穿一次：got %v", dup.Cards.Equipped)
	}
	// 卡号在目录里就穿它，它声明的部位不再按模型另找——哪怕数据里那一部位写的是别的模型。
	if ids := s.personaBodyCards(&e, 1, idx); !slices.Equal(ids, []int32{clothCard}) {
		t.Fatalf("卡号声明了的部位不该再反查：got %v", ids)
	}
	for _, id := range cards.IDs() { // 找另一张衣卡：卡号声明的衣压过数据里写的另一件衣
		if id == clothCard {
			continue
		}
		other := strings.ToLower(cards.Slots(id, carddata.SexMale)["Cloth"])
		if other == "" || other == clothModel {
			continue
		}
		e.Look.Cloth = other
		if ids := s.personaBodyCards(&e, 1, idx); !slices.Equal(ids, []int32{clothCard}) {
			t.Fatalf("卡号声明的衣该压过数据里的另一件衣（%s）：got %v", other, ids)
		}
		e.Look.Cloth = clothModel
		break
	}
	// 帽子另找一张（模型对得上才穿）；徒手的不配武器；模型对不上不穿卡。
	clothSlots := cards.Slots(clothCard, carddata.SexMale)
	if hat := clothSlots["Hat"]; hat != "" {
		e.Look.Hat = strings.ToLower(hat)
		if ids := s.personaBodyCards(&e, 1, idx); !slices.Equal(ids, []int32{clothCard}) {
			t.Fatalf("卡自己声明的帽不该另找：got %v", ids)
		}
	}
	e.Look.Hat = ""
	bare := personaEntry{Sex: 0}
	bare.Look.Cloth = `obj\char\nobody\nobody`
	if q := s.botPersonaFrom(&bare, idx); q.weapon != "" || len(q.cards) != 0 {
		t.Fatalf("徒手且模型对不上：got weapon=%q cards=%v", q.weapon, q.cards)
	}
}

// TestBotShadowPersona 离线机器人的人设同样取自人物数据（名字 / 性别 / 门派）；没有人物数据（空
// 文件 / 坏文件）回退随机人设。
func TestBotShadowPersona(t *testing.T) {
	s := newNpcTestServer(t)
	if s.offlineCatalogOf() == nil {
		t.Skip("离线目录缺席")
	}
	farmScenes(t, s, scenedata.Scene{Resource: "born04", Config: `ini\scene\scene_born04`, Category: scenedata.CategoryBorn})
	personaFixture(t, `{"dummies":[{"name":"离线人物乙","sex":1,"school":"school_emei","scene":"born04","powerLevel":50,"neiGongBuff":""}]}`)
	shadow, err := s.botShadowSpawn(botFarmSceneList[0])
	if err != nil {
		t.Skipf("born04 投不了离线机器人: %v", err)
	}
	if shadow.Name != "离线人物乙" || shadow.roleState.Sex != 2 || shadow.roleState.School.School != "school_emei" {
		t.Fatalf("离线机器人人设：name=%q sex=%d school=%q", shadow.Name, shadow.roleState.Sex, shadow.roleState.School.School)
	}
	s.offlineRetire(shadow)
	personaFixture(t, `{"dummies":[]}`)
	if p, err := s.botPersonaFor("born04"); err != nil || p.fromData || p.name == "" {
		t.Fatalf("没有人物数据应回退随机人设：got %+v err=%v", p, err)
	}
	personaFixture(t, `{oops`)
	if s.botPersonaCatalog() != nil {
		t.Fatal("坏文件应回 nil")
	}
	if q, err := s.botPersonaFor("born04"); err != nil || q.fromData || q.name == "" {
		t.Fatalf("坏文件应回退随机人设：got %+v err=%v", q, err)
	}
}
