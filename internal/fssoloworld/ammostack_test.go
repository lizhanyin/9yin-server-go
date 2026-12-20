package fssoloworld

// ammostack_test.go 可堆叠暗器（飞镖）的四个点：整叠穿戴（装备行带 Amount / MaxAmount）、
// 脱下整叠回包并入、出招按消耗包扣件（官服 #5921 的 Amount 帧；打空删行；没镖拒）、
// 登录自愈（旧版留下的同格双行并叠挨开）；加打空自动填充（开关 C2S 272 / S2C 683、
// 按背包格号填第一叠已绑的）。官服帧序见 ammostack.go 文件头。

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

const (
	ammoItem  = "hw_fb_rw_01003" // 引导任务飞镖：ItemType 114、模板 MaxAmount=60（物品目录）
	ammoSkill = "hw_normal_fb"   // 飞镖普攻：消耗包 ConsumeItemCount=1（技能目录）
	ammoMax   = 60
)

// ammoRow 背包装备页（121）的一叠飞镖。
func ammoRow(slot, amount int, uid string) rolestate.BagItem {
	return rolestate.BagItem{Slot: slot, ConfigID: ammoItem, ItemType: 114, EquipType: "ShotWeapon",
		Amount: amount, MaxAmount: ammoMax, ViewID: 2, Seq: int64(slot), UID: uid}
}

// wearAmmo 暗器槽穿一叠飞镖。
func wearAmmo(pl *Player, amount int) {
	pl.roleState.Equips = append(pl.roleState.Equips, rolestate.EquipItem{Slot: entergen.EquipSlotShotWeapon,
		ConfigID: ammoItem, ItemType: 114, EquipType: "ShotWeapon", Seq: 9, UID: "u9", Amount: amount, MaxAmount: ammoMax})
}

// bagTotal 背包里某件的件数合计。
func bagTotal(st *rolestate.RoleState, configID string) int {
	total := 0
	for _, row := range st.BagItems {
		if row.ConfigID == configID {
			total += row.Amount
		}
	}
	return total
}

// bagBrief 背包行的简表（断言失败时看）。
func bagBrief(st *rolestate.RoleState) string {
	parts := []string{}
	for _, row := range st.BagItems {
		parts = append(parts, fmt.Sprintf("%s@%d×%d", row.ConfigID, row.Slot, row.Amount))
	}
	return strings.Join(parts, " ")
}

// bagSlotsUnique 背包里一格只有一行。
func bagSlotsUnique(st *rolestate.RoleState) bool {
	seen := map[[2]int]bool{}
	for _, row := range st.BagItems {
		key := [2]int{row.ViewID, row.Slot}
		if seen[key] || row.Slot < 1 {
			return false
		}
		seen[key] = true
	}
	return true
}

// int32Prop 属性在行帧上的线形字节（idx u16 + i32）。
func int32Prop(name string, value int32) []byte {
	prop := entergen.NamedProperty(name, entergen.Int32Value(value))
	return binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint16(nil, uint16(prop.Index)), uint32(value))
}

func hasFrame(frames [][]byte, want []byte) bool {
	return countFrame(frames, want) > 0
}

// countFrame want 在帧序里出现几次。
func countFrame(frames [][]byte, want []byte) int {
	count := 0
	for _, frame := range frames {
		if bytes.Equal(frame, want) {
			count++
		}
	}
	return count
}

// 穿：整叠挪到暗器槽，装备行带 Amount / MaxAmount（官服 #5549 / #5550）；换装：旧叠整叠
// 退回源格；脱下：整叠回包，并得进就并；拖到同 ID 行上叠堆。
func TestAmmoStackEquipUnequip(t *testing.T) {
	s := newNpcTestServer(t)
	pl := equipTestPlayer()
	pl.roleState.BagItems = []rolestate.BagItem{ammoRow(1, 60, "u4")}
	var sent [][]byte
	clientSendObserver = func(_ *Player, frame []byte) { sent = append(sent, frame) }
	defer func() { clientSendObserver = nil }()

	s.handleMoveItem(pl, moveMsg(121, 1, 1, entergen.EquipSlotShotWeapon))
	if len(pl.roleState.BagItems) != 0 || len(pl.roleState.Equips) != 1 {
		t.Fatalf("穿飞镖应整叠挪走: bag=%+v equips=%+v", pl.roleState.BagItems, pl.roleState.Equips)
	}
	worn := pl.roleState.Equips[0]
	if worn.Slot != entergen.EquipSlotShotWeapon || worn.Amount != 60 || worn.MaxAmount != ammoMax || worn.UID != "u4" {
		t.Fatalf("装备行应带整叠的件数与叠上限: %+v", worn)
	}
	if !hasFrame(sent, entergen.ViewRemoveFrame(121, 1)) || !hasFrame(sent, entergen.ViewRemoveFrame(1, uint16(entergen.EquipSlotShotWeapon))) {
		t.Fatalf("应删背包源行并清暗器槽")
	}
	row, err := entergen.EquipRowFrame(worn)
	if err != nil {
		t.Fatal(err)
	}
	if !hasFrame(sent, row) || !bytes.Contains(row, int32Prop("Amount", 60)) || !bytes.Contains(row, int32Prop("MaxAmount", ammoMax)) {
		t.Fatalf("装备行帧应带 Amount=60 MaxAmount=60: %x", row)
	}

	// 换装：另一叠穿上，旧的那叠整叠退回源格 2。
	pl.roleState.BagItems = []rolestate.BagItem{ammoRow(2, 20, "u5")}
	s.handleMoveItem(pl, moveMsg(121, 2, 1, entergen.EquipSlotShotWeapon))
	if worn := pl.roleState.Equips[0]; len(pl.roleState.Equips) != 1 || worn.Amount != 20 || worn.UID != "u5" {
		t.Fatalf("换装后槽上应是新叠 20 枚: %+v", pl.roleState.Equips)
	}
	if bag := pl.roleState.BagItems; len(bag) != 1 || bag[0].Amount != 60 || bag[0].Slot != 2 || bag[0].MaxAmount != ammoMax {
		t.Fatalf("旧叠应整叠退回源格: %+v", bag)
	}

	// 脱下：20 那叠回包（60 的行已满，并不进）→ 另起一行；格号不撞。
	s.handleMoveItem(pl, moveMsg(1, entergen.EquipSlotShotWeapon, 121, 0))
	if len(pl.roleState.Equips) != 0 || bagTotal(&pl.roleState, ammoItem) != 80 || !bagSlotsUnique(&pl.roleState) {
		t.Fatalf("脱下应整叠回包: equips=%+v bag=%+v", pl.roleState.Equips, pl.roleState.BagItems)
	}

	// 并叠：15 拖到 45 上 → 一行 60。
	pl.roleState.BagItems = []rolestate.BagItem{ammoRow(1, 45, "a"), ammoRow(2, 15, "b")}
	s.handleMoveItem(pl, moveMsg(121, 2, 121, 1))
	if bag := pl.roleState.BagItems; len(bag) != 1 || bag[0].Amount != 60 || bag[0].Slot != 1 {
		t.Fatalf("两叠应并成一行 60: %+v", bag)
	}
	// 超上限的并不动：50 + 20 → 按挪格处理，目标格非空拒收，两行原样。
	pl.roleState.BagItems = []rolestate.BagItem{ammoRow(1, 50, "a"), ammoRow(2, 20, "b")}
	s.handleMoveItem(pl, moveMsg(121, 2, 121, 1))
	if bag := pl.roleState.BagItems; len(bag) != 2 || bag[0].Amount != 50 || bag[1].Amount != 20 {
		t.Fatalf("并入会超叠上限的不该并: %+v", bag)
	}

	// 已绑的一叠不并进未绑行（绑定位记在行上，并过去就丢了）：脱下的已绑叠另起一行。
	wearAmmo(pl, 30)
	pl.roleState.Equips[0].Bind = 1
	pl.roleState.BagItems = []rolestate.BagItem{ammoRow(1, 30, "a")}
	s.handleMoveItem(pl, moveMsg(1, entergen.EquipSlotShotWeapon, 121, 0))
	if bag := pl.roleState.BagItems; len(bag) != 2 || bag[0].Amount != 30 || bag[0].Bind != 0 ||
		bag[1].Amount != 30 || bag[1].Bind != 1 || bag[1].MaxAmount != ammoMax {
		t.Fatalf("已绑的叠不该并进未绑行: %s %+v", bagBrief(&pl.roleState), bag)
	}
}

// 整理背包：可堆叠暗器的散行也并（此前按「不是装备行」判，镖行永远不并）。
func TestAmmoStackArrangeMerges(t *testing.T) {
	s := newNpcTestServer(t)
	captureFrames(t)
	pl := equipTestPlayer()
	pl.roleState.BagItems = []rolestate.BagItem{ammoRow(1, 45, "a"), ammoRow(2, 15, "b"), ammoRow(3, 20, "c")}
	s.dispatchCustom(pl, arrangeMsg(121, 1, 1024))
	bag := pl.roleState.BagItems
	if len(bag) != 2 || !bagSlotsUnique(&pl.roleState) || bagTotal(&pl.roleState, ammoItem) != 80 ||
		bagRowIndex(&pl.roleState, 2, 1) < 0 || bag[bagRowIndex(&pl.roleState, 2, 1)].Amount != 60 ||
		bagRowIndex(&pl.roleState, 2, 2) < 0 || bag[bagRowIndex(&pl.roleState, 2, 2)].Amount != 20 {
		t.Fatalf("整理应把 45＋15 并成 60、20 压到 2 格: %s", bagBrief(&pl.roleState))
	}
}

// 出招扣件：每次受理从暗器槽那叠扣 1（官服 #5921：Amount 帧在 m20 之前）；打到 0 槽 23 删行，
// 之后的出招不受理；没穿暗器不受理。
func TestAmmoStackCastConsumes(t *testing.T) {
	f := newCombatFixture(t, 16, map[string]string{"MaxLife": "1000"})
	wearAmmo(f.pl, 3)
	cast := func() [][]byte {
		f.s.handleSkillCast(f.pl, castMessage(ammoSkill, 100, 5, 200, 1.571, f.target(), 116, 5, 200))
		return f.take()
	}
	for _, left := range []int{2, 1} {
		frames := cast()
		if !hasFrame(frames, ammoAmountFrame(left)) {
			t.Fatalf("受理簇应发暗器槽的 Amount=%d 帧: %s", left, ammoText(frames))
		}
		at, m20 := strings.Index(ammoText(frames), "Amount="+strconv.Itoa(left)), strings.Index(ammoText(frames), "m20(")
		if at < 0 || m20 < 0 || at > m20 {
			t.Fatalf("Amount 帧应在 m20 之前: %s", ammoText(frames))
		}
		if f.pl.roleState.Equips[0].Amount != left {
			t.Fatalf("一次受理扣 1 枚，应剩 %d: %+v", left, f.pl.roleState.Equips)
		}
		f.pump(2 * time.Second)
	}
	// 最后一枚：不发 Amount 帧，槽 23 删行。
	frames := cast()
	if !hasFrame(frames, entergen.ViewRemoveFrame(1, uint16(entergen.EquipSlotShotWeapon))) || len(f.pl.roleState.Equips) != 0 {
		t.Fatalf("暗器打空应删槽 23 的行: equips=%+v frames=%d", f.pl.roleState.Equips, len(frames))
	}
	if hasFrame(frames, ammoAmountFrame(0)) {
		t.Fatalf("打空的那次不该发 Amount=0 帧")
	}
	f.pump(2 * time.Second)
	// 打空之后再出招：不受理、不掉血（前三镖打掉的照旧）。
	hp := f.hp()
	cast()
	f.pump(2 * time.Second)
	if f.hp() != hp {
		t.Fatalf("暗器打空后不该再打中: HP=%d → %d", hp, f.hp())
	}

	// 没穿暗器：不受理。（夹具的帧捕获是全局的：新夹具放末尾。）
	bare := newCombatFixture(t, 16, map[string]string{"MaxLife": "1000"})
	bare.s.handleSkillCast(bare.pl, castMessage(ammoSkill, 100, 5, 200, 1.571, bare.target(), 116, 5, 200))
	frames = bare.take()
	bare.pump(2 * time.Second)
	if framesContainText(frames, "CurSkillID="+ammoSkill) || bare.hp() != 1000 {
		t.Fatalf("没穿暗器不该受理暗器普攻: HP=%d", bare.hp())
	}
}

// ammoText 下行帧 → 断言面文本（对象号原样）。
func ammoText(frames [][]byte) string {
	return strings.Join(framesText(func(obj, own uint32) string { return fmt.Sprintf("o:%d/%d", obj, own) }, frames), " | ")
}

func framesContainText(frames [][]byte, want string) bool {
	return strings.Contains(ammoText(frames), want)
}

// ammoAmountFrame 暗器槽装备行的 Amount 单属性帧（官服 #5921：0x10 视图 1 槽 23）。
func ammoAmountFrame(amount int) []byte {
	frame, err := entergen.ObjectPropertyFrame(1, uint32(entergen.EquipSlotShotWeapon), 1,
		[]entergen.IndexedProperty{entergen.NamedProperty("Amount", entergen.Int32Value(int32(amount)))})
	if err != nil {
		panic(err)
	}
	return frame
}

// 扣几件、哪种算：消耗包写了件数又没点名物品的招式扣身上那叠；点了名的（火药）、AI 玩家不扣。
func TestAmmoCost(t *testing.T) {
	s := newNpcTestServer(t)
	def, err := s.skillCatalog().Definition(ammoSkill, 1)
	if err != nil || def.Consume.ItemCount != 1 {
		t.Fatalf("技能目录里 %s 的消耗包应写扣 1 件: err=%v consume=%+v", ammoSkill, err, def.Consume)
	}
	named := skilldata.Definition{Consume: skilldata.Consume{ItemID: "huoyao_02001", ItemCount: 1}}
	for _, c := range []struct {
		pl   *Player
		def  skilldata.Definition
		want int
	}{
		{&Player{}, def, 1},
		{&Player{bot: &botState{}}, def, 0}, // AI 玩家不扣
		{&Player{}, named, 0},               // 点名物品的不走这条
		{&Player{}, skilldata.Definition{}, 0},
	} {
		if got := ammoCost(c.pl, c.def); got != c.want {
			t.Errorf("ammoCost(%+v) = %d，应 %d", c.def.Consume, got, c.want)
		}
	}
	// 可堆叠暗器的判据：暗器且叠上限 > 1；行值 > 目录，行上没带 EquipType 的查目录补。
	for _, c := range []struct {
		configID, equipType string
		rowMax, want        int
	}{
		{ammoItem, "ShotWeapon", 0, ammoMax},
		{ammoItem, "", 0, ammoMax},
		{ammoItem, "ShotWeapon", 100000, 100000},
		{ammoItem, "ShotWeapon", 1, ammoMax}, // 行值 1 不是叠上限，查目录
		{"shoes_b0001", "Shoes", 0, 0},
		{"x", "Treasure", 2, 0}, // 宝物有叠上限 2 的也不是暗器（逐件成行，见 stackOrAddBagItem）
		{"x", "Weapon", 5, 0},
		{"no_such_item", "ShotWeapon", 0, 0},
	} {
		if got := s.ammoStackMax(c.configID, c.equipType, c.rowMax); got != c.want {
			t.Errorf("ammoStackMax(%s,%q,%d) = %d，应 %d", c.configID, c.equipType, c.rowMax, got, c.want)
		}
	}
}

// 登录自愈：旧版留下的同格双行（58 一叠＋十二行 1 枚都在 1 格）并叠到上限、多出来的挨开，
// 件数一件不少；单行 / 没有可并的不动。
func TestAmmoStackLoginRepair(t *testing.T) {
	s := newNpcTestServer(t)
	pl := equipTestPlayer()
	rows := []rolestate.BagItem{ammoRow(1, 58, "a")}
	for i := 0; i < 12; i++ {
		rows = append(rows, rolestate.BagItem{Slot: 1, ConfigID: ammoItem, ItemType: 114, EquipType: "ShotWeapon", Amount: 1,
			ViewID: 2, Seq: int64(10 + i), UID: "s" + strconv.Itoa(i)}) // 旧版退件落回源格的散行：没记叠上限
	}
	rows = append(rows, ammoRow(2, 1, "z"),
		rolestate.BagItem{Slot: 5, ConfigID: "shoes_b0001", ItemType: 143, EquipType: "Shoes", ViewID: 2, Seq: 99})
	pl.roleState.BagItems = rows
	s.ammoStackLoginRepair(pl)
	bag := pl.roleState.BagItems
	if bagTotal(&pl.roleState, ammoItem) != 71 || !bagSlotsUnique(&pl.roleState) {
		t.Fatalf("并叠后件数应还是 71、一格一行: %s", bagBrief(&pl.roleState))
	}
	// 58＋两行 1 并成 60；余下十行 1 枚（含 slot 2 那行）并成一行 11：暗器两行＋鞋，没有 0 件的废行。
	if i := bagRowIndex(&pl.roleState, 2, 1); i < 0 || bag[i].Amount != ammoMax || bag[i].MaxAmount != ammoMax {
		t.Fatalf("源格那一行应并到叠上限 60: %s", bagBrief(&pl.roleState))
	}
	if i := bagRowIndex(&pl.roleState, 2, 2); i < 0 || bag[i].Amount != 11 || bag[i].MaxAmount != ammoMax || len(bag) != 3 {
		t.Fatalf("散行应接着并成 11 枚一行: %d 行 %s", len(bag), bagBrief(&pl.roleState))
	}
	if i := bagRowIndex(&pl.roleState, 2, 5); i < 0 || bag[i].ConfigID != "shoes_b0001" {
		t.Fatalf("别的行不该动: %s", bagBrief(&pl.roleState))
	}

	// 只有一行可堆叠暗器：不动。
	pl = equipTestPlayer()
	pl.roleState.BagItems = append(pl.roleState.BagItems, ammoRow(4, 7, "a"))
	s.ammoStackLoginRepair(pl)
	if bag := pl.roleState.BagItems; len(bag) != 4 || bag[3].Amount != 7 || bag[3].Slot != 4 {
		t.Fatalf("单行不该动: %s", bagBrief(&pl.roleState))
	}
}

// customizingField 官服形的 107 配置串（134 格，每格 = 配置值 + 1）：其余格都是 1，第 field 格写 value。
func customizingField(field int, value byte) string {
	raw := make([]byte, 134)
	for i := range raw {
		raw[i] = 1
	}
	raw[field] = value
	return string(raw)
}

// 自动填充的开关：C2S 272 [272, 0|1] 存档、零应答（官服 完整引导-女 #1174 发的是 double 1）；畸形不改；
// 两处落点——开关字段与 107 配置串 [33]（#1175 的上传与上一份只差这一格 1→2；大号登陆 683 推 1、
// 串 [33] = 2）：272 两处都写，上传落库时字段跟着串走，读开关是两处任一为开（老存档只有串）。
// S2C 683 带现值；它在登录段的位置见 entergen TestCustomizingLeadsEntry。
func TestAmmoAutoFillSetting(t *testing.T) {
	s := newNpcTestServer(t)
	frames := captureFrames(t)
	pl := equipTestPlayer()
	saves := 0
	prevSave := roleSaveObserver
	roleSaveObserver = func([]byte) { saves++ }
	t.Cleanup(func() { roleSaveObserver = prevSave })
	pushValue := func() int32 {
		t.Helper()
		frame, err := entergen.ShotWeaponAutoFillFrame(pl.roleState)
		if err != nil {
			t.Fatal(err)
		}
		msg, err := entergen.ParseCustomMessage(frame)
		if err != nil || msg.Values[0].Int32 != 683 {
			t.Fatalf("683 帧形不对: err=%v values=%+v", err, msg.Values)
		}
		return msg.Values[1].Int32
	}

	// 老存档：字段加上之前就勾过框——串 [33] = 2、开关字段还是关。读开关按开算，683 推 1。
	pl.roleState.Customizing = rolestate.BinaryString(customizingField(33, 2))
	if !entergen.ShotWeaponAutoFillOn(pl.roleState) || pl.roleState.AutoEquipShotWeapon || pushValue() != 1 {
		t.Fatalf("老存档该按串 [33] 算开: on=%t field=%t push=%d", entergen.ShotWeaponAutoFillOn(pl.roleState),
			pl.roleState.AutoEquipShotWeapon, pushValue())
	}
	// 272 [0]：字段关，串的 [33] 回写成 1（下次进场的 705 不把勾选框带回去），其余格不动。
	s.dispatchCustom(pl, customMsg(272, customInt(0)))
	if entergen.ShotWeaponAutoFillOn(pl.roleState) || pl.roleState.Customizing[33] != 1 ||
		pl.roleState.Customizing != rolestate.BinaryString(customizingField(33, 1)) || pushValue() != 0 {
		t.Fatalf("272 [0] 应关开关并回写串 [33]: on=%t [33]=%d push=%d", entergen.ShotWeaponAutoFillOn(pl.roleState),
			pl.roleState.Customizing[33], pushValue())
	}
	if saves != 1 {
		t.Fatalf("272 受理应落档一次: %d", saves)
	}
	// 272 [1]（官服线型是 double）：字段开，串 [33] = 2。
	s.dispatchCustom(pl, customMsg(272, customDouble(1)))
	if !pl.roleState.AutoEquipShotWeapon || pl.roleState.Customizing[33] != 2 || pushValue() != 1 {
		t.Fatalf("272 [1]（double 线型）应开开关并回写串 [33]: field=%t [33]=%d push=%d",
			pl.roleState.AutoEquipShotWeapon, pl.roleState.Customizing[33], pushValue())
	}
	raw, err := rolestate.MarshalRoleState(pl.roleState)
	if err != nil {
		t.Fatal(err)
	}
	if back, err := rolestate.UnmarshalRoleState(raw); err != nil || !back.AutoEquipShotWeapon || back.Customizing[33] != 2 {
		t.Fatalf("开关与串应随存档走: err=%v field=%t [33]=%d", err, back.AutoEquipShotWeapon, back.Customizing[33])
	}
	// 畸形：缺参 / 非整型 / 小数——不改、不落档、串不动。
	before := pl.roleState.Customizing
	s.dispatchCustom(pl, customMsg(272))
	s.dispatchCustom(pl, customMsg(272, customStr("1")))
	s.dispatchCustom(pl, customMsg(272, customDouble(0.5)))
	if !pl.roleState.AutoEquipShotWeapon || pl.roleState.Customizing != before || saves != 2 {
		t.Fatalf("畸形 272 不该改开关 / 串，也不该落档: field=%t saves=%d", pl.roleState.AutoEquipShotWeapon, saves)
	}
	if len(*frames) != 0 {
		t.Fatalf("272 须零应答（官服口径），实发 %d 帧", len(*frames))
	}

	// 串没到 [33]（空档 / 在它之前截断）：272 只记字段，串不动。
	pl.roleState.Customizing = rolestate.BinaryString(customizingField(33, 2)[:33])
	s.dispatchCustom(pl, customMsg(272, customInt(0)))
	if entergen.ShotWeaponAutoFillOn(pl.roleState) || len(pl.roleState.Customizing) != 33 {
		t.Fatalf("截断的串上 272 [0] 只该关字段: on=%t len=%d", entergen.ShotWeaponAutoFillOn(pl.roleState), len(pl.roleState.Customizing))
	}
	s.dispatchCustom(pl, customMsg(272, customInt(1)))
	if !entergen.ShotWeaponAutoFillOn(pl.roleState) || len(pl.roleState.Customizing) != 33 {
		t.Fatalf("截断的串上 272 [1] 只该开字段: on=%t len=%d", entergen.ShotWeaponAutoFillOn(pl.roleState), len(pl.roleState.Customizing))
	}
	// 串在 [33] 处截断（那格是 0）：272 只记字段，串不动。
	pl.roleState.Customizing = rolestate.BinaryString(customizingField(33, 0))
	s.dispatchCustom(pl, customMsg(272, customInt(0)))
	if entergen.ShotWeaponAutoFillOn(pl.roleState) || pl.roleState.Customizing[33] != 0 {
		t.Fatalf("[33] 是截断位的串不该被回写: on=%t [33]=%d", entergen.ShotWeaponAutoFillOn(pl.roleState), pl.roleState.Customizing[33])
	}

	// 107 配置串上传落库：字段跟着串走（字段与串不一致时以刚落库的串为准）。
	pl.entryReady = true
	s.handleCustomizingUpload(pl, customMsg(107, customStr(customizingField(33, 1))))
	if entergen.ShotWeaponAutoFillOn(pl.roleState) || pl.roleState.AutoEquipShotWeapon {
		t.Fatalf("串 [33] = 1（没勾）应关自动填充: field=%t", pl.roleState.AutoEquipShotWeapon)
	}
	s.handleCustomizingUpload(pl, customMsg(107, customStr(customizingField(33, 2))))
	if !pl.roleState.AutoEquipShotWeapon || pushValue() != 1 {
		t.Fatalf("串 [33] = 2（勾了）应开自动填充: field=%t push=%d", pl.roleState.AutoEquipShotWeapon, pushValue())
	}
	// 登录期转储不落库的，也不同步字段。
	pl.entryReady = false
	s.handleCustomizingUpload(pl, customMsg(107, customStr(customizingField(33, 1))))
	if !entergen.ShotWeaponAutoFillOn(pl.roleState) {
		t.Fatal("登录期转储（不落库）不该动开关")
	}
	// 串在 [33] 前截断：没开。
	pl.entryReady = true
	s.handleCustomizingUpload(pl, customMsg(107, customStr(customizingField(33, 2)[:33])))
	if entergen.ShotWeaponAutoFillOn(pl.roleState) {
		t.Fatal("串截断在 [33] 前应按没开")
	}
}

// 打空自动填充：开了开关，打空的那一下按背包格号取第一叠已绑的穿上——未绑的叠、空叠、别的已绑装备都跳过。
// 帧是槽 23 删行之后接一次穿戴，接着出招从新叠上扣；开关没开、包里只有未绑的叠 → 不填，走打空那组；
// 老存档（开关字段还没有、配置串 [33] 已带勾）照填。
func TestAmmoAutoFillOnDepletion(t *testing.T) {
	f := newCombatFixture(t, 16, map[string]string{"MaxLife": "1000"})
	wearAmmo(f.pl, 1)
	f.pl.roleState.AutoEquipShotWeapon = true
	// 1 格未绑 50；5 格已绑 30；4 格已绑 20；3 格已绑的空叠；2 格已绑的鞋（格号比暗器叠都小，不算）。
	f.pl.roleState.BagItems = []rolestate.BagItem{ammoRow(1, 50, "a"), ammoRow(5, 30, "b"), ammoRow(4, 20, "c"), ammoRow(3, 0, "e"),
		{Slot: 2, ConfigID: "shoes_b0001", ItemType: 143, EquipType: "Shoes", Amount: 1, ViewID: 2, Seq: 2, UID: "s2"}}
	for i := 1; i < len(f.pl.roleState.BagItems); i++ {
		f.pl.roleState.BagItems[i].Bind = 1
	}
	cast := func() [][]byte {
		f.s.handleSkillCast(f.pl, castMessage(ammoSkill, 100, 5, 200, 1.571, f.target(), 116, 5, 200))
		return f.take()
	}
	gone := entergen.ViewRemoveFrame(1, uint16(entergen.EquipSlotShotWeapon))
	frames := cast()
	equips := f.pl.roleState.Equips
	if len(equips) != 1 || equips[0].Slot != entergen.EquipSlotShotWeapon || equips[0].Amount != 20 || equips[0].UID != "c" {
		t.Fatalf("应填格号最小的已绑叠（4 格那叠 20 枚）: %+v", equips)
	}
	if bag := f.pl.roleState.BagItems; len(bag) != 4 || bagTotal(&f.pl.roleState, ammoItem) != 80 ||
		bagRowIndex(&f.pl.roleState, 2, 2) < 0 || bagRowIndex(&f.pl.roleState, 2, 3) < 0 || !bagSlotsUnique(&f.pl.roleState) {
		t.Fatalf("未绑的 50、鞋、空叠、5 格的 30 该原样留着: %s", bagBrief(&f.pl.roleState))
	}
	row, err := entergen.EquipRowFrame(equips[0])
	if err != nil {
		t.Fatal(err)
	}
	removed := false
	for _, frame := range entergen.BagRowRemoveFrames(121, 4) {
		removed = removed || hasFrame(frames, frame)
	}
	// 槽 23 只删一次（删行在前、装备行在后）：填上了就不再补打空那组的删行。
	atRow, atGone := indexOfFrame(frames, row), indexOfFrame(frames, gone)
	if atRow < 0 || atGone < 0 || atGone > atRow || countFrame(frames, gone) != 1 || !removed {
		t.Fatalf("帧应是槽 23 删行 → 背包 4 格删行 → 新叠的装备行: gone=%d row=%d removed=%t", atGone, atRow, removed)
	}
	// 填上的叠接着出招照常扣。
	f.pump(2 * time.Second)
	frames = cast()
	if !hasFrame(frames, ammoAmountFrame(19)) || len(f.pl.roleState.Equips) != 1 || f.pl.roleState.Equips[0].Amount != 19 {
		t.Fatalf("填上的叠出招应扣到 19: equips=%+v frames=%s", f.pl.roleState.Equips, ammoText(frames))
	}
	f.pump(2 * time.Second)

	// 开关没开：包里有已绑的叠（5 格那叠 30）也不填。
	f.pl.roleState.AutoEquipShotWeapon = false
	f.pl.roleState.Equips = nil
	wearAmmo(f.pl, 1)
	cast()
	f.pump(2 * time.Second)
	if len(f.pl.roleState.Equips) != 0 || bagTotal(&f.pl.roleState, ammoItem) != 80 {
		t.Fatalf("开关没开不该填: equips=%+v bag=%s", f.pl.roleState.Equips, bagBrief(&f.pl.roleState))
	}

	// 老存档：开关字段还是关，但配置串 [33] 已带勾（字段加上之前勾的）——照填（5 格那叠 30）。
	f.pl.roleState.Customizing = rolestate.BinaryString(customizingField(33, 2))
	f.pl.roleState.Equips = nil
	wearAmmo(f.pl, 1)
	cast()
	f.pump(2 * time.Second)
	if equips := f.pl.roleState.Equips; len(equips) != 1 || equips[0].Amount != 30 || equips[0].UID != "b" ||
		f.pl.roleState.AutoEquipShotWeapon {
		t.Fatalf("老存档该按串 [33] 算开、填 5 格那叠: equips=%+v field=%t", equips, f.pl.roleState.AutoEquipShotWeapon)
	}

	// 开关开着、包里只有未绑的叠：不填，走打空那组。（夹具的帧捕获是全局的：新夹具放末尾。）
	only := newCombatFixture(t, 16, map[string]string{"MaxLife": "1000"})
	wearAmmo(only.pl, 1)
	only.pl.roleState.AutoEquipShotWeapon = true
	only.pl.roleState.BagItems = []rolestate.BagItem{ammoRow(1, 50, "a")}
	only.s.handleSkillCast(only.pl, castMessage(ammoSkill, 100, 5, 200, 1.571, only.target(), 116, 5, 200))
	frames = only.take()
	only.pump(2 * time.Second)
	if len(only.pl.roleState.Equips) != 0 || bagTotal(&only.pl.roleState, ammoItem) != 50 {
		t.Fatalf("未绑的叠不该被自动填充: equips=%+v bag=%s", only.pl.roleState.Equips, bagBrief(&only.pl.roleState))
	}
	if !hasFrame(frames, gone) {
		t.Fatalf("不填时应发槽 23 删行: %s", ammoText(frames))
	}

	// 穿不上的按没填处理：已绑的叠挂在背包页不认识的行上（ViewID 9），moveEquip 拒收——
	// 槽 23 删行照发，包里那行不动。
	stray := ammoRow(1, 20, "s")
	stray.Bind, stray.ViewID = 1, 9
	only.pl.roleState.BagItems = []rolestate.BagItem{stray}
	only.pl.roleState.Equips = nil
	wearAmmo(only.pl, 1)
	only.s.handleSkillCast(only.pl, castMessage(ammoSkill, 100, 5, 200, 1.571, only.target(), 116, 5, 200))
	frames = only.take()
	only.pump(2 * time.Second)
	if len(only.pl.roleState.Equips) != 0 || len(only.pl.roleState.BagItems) != 1 || !hasFrame(frames, gone) {
		t.Fatalf("穿不上的叠不该算填上: equips=%+v bag=%s frames=%s", only.pl.roleState.Equips, bagBrief(&only.pl.roleState), ammoText(frames))
	}
}

// 打空那一招的命中照受理时的暗器伤害结算：行在受理时就删了，面板上随后没有暗器（或换成自动填充的
// 新叠），可公式读的 Min/MaxShotDamage 得是扔出去那一枚的——记在战斗会话态上、按施放序号认。
func TestAmmoLastDartKeepsShotDamage(t *testing.T) {
	f := newCombatFixture(t, 16, map[string]string{"MaxLife": "1000"})
	// 装备的直列属性靠进程级取值面进面板（生产：内功目录装载时登记）。测试里进程第一次算面板才顺手
	// 登记、那一次的结果是白板，别的用例的清理又会撤销它——先空算一次把登记触发掉，再给测试暗器登记
	// 一份（7 / 9），用完按真目录恢复。
	f.s.playerPanel(f.pl)
	entergen.SetEquipItems(func(configID string) (entergen.EquipItemAttrs, bool) {
		if configID != ammoItem {
			return entergen.EquipItemAttrs{}, false
		}
		return entergen.EquipItemAttrs{Direct: map[string]float64{"MinShotDamage": 7, "MaxShotDamage": 9}}, true
	})
	t.Cleanup(func() { registerAttrSources(f.s, neiGongCatalogLoaded()) })
	wearAmmo(f.pl, 1)
	f.pl.panel = nil // 直接改的装备表：面板缓存要作废（线上走 moveEquip 会作废）
	worn := playerCombatProps(f.pl, f.s)
	if worn["MinShotDamage"] != 7 || worn["MaxShotDamage"] != 9 {
		t.Fatalf("穿着测试暗器，面板 Min/MaxShotDamage 应是 7/9: %v/%v", worn["MinShotDamage"], worn["MaxShotDamage"])
	}
	f.s.handleSkillCast(f.pl, castMessage(ammoSkill, 100, 5, 200, 1.571, f.target(), 116, 5, 200))
	f.take()
	if len(f.pl.roleState.Equips) != 0 {
		t.Fatalf("最后一枚应打空删行: %+v", f.pl.roleState.Equips)
	}
	// 线上：面板缓存由随后的脱下 / 换装那一组帧作废，命中在之后才掷。
	f.pl.panel = nil
	if got := playerCombatProps(f.pl, f.s); got["MinShotDamage"] != worn["MinShotDamage"] || got["MaxShotDamage"] != worn["MaxShotDamage"] {
		t.Fatalf("打空那一招的命中应照受理时的暗器伤害结算: 得 %v/%v，应 %v/%v",
			got["MinShotDamage"], got["MaxShotDamage"], worn["MinShotDamage"], worn["MaxShotDamage"])
	}
	// 下一次施放（施放序号变了）不再沿用：面板上没有暗器就是没有。
	f.pl.combat.mu.Lock()
	f.pl.combat.castSeq++
	f.pl.combat.mu.Unlock()
	f.pl.panel = nil
	if got := playerCombatProps(f.pl, f.s)["MaxShotDamage"]; got != 0 {
		t.Fatalf("下一招不该沿用打空那叠的暗器伤害: %v", got)
	}
	f.pump(2 * time.Second)
}

// 脱下时拖到同种暗器的那一行上＝并入那一行（目标格非空不算）——并的是点中的那一行，不是排在前面的同种行；
// 叠不完、或已绑的不能并进未绑行，按自动落位走；拖到别的物品的行上照旧拒收。
func TestAmmoUnequipOntoStack(t *testing.T) {
	s := newNpcTestServer(t)
	pl := equipTestPlayer()
	drop := func(dst int32) {
		t.Helper()
		s.handleMoveItem(pl, moveMsg(1, entergen.EquipSlotShotWeapon, 121, dst))
	}

	// 整叠叠得下：点中的 3 格那行 40 + 20 = 60，排在前面的 5 格那行不动，推的是 3 格那一行的帧。
	wearAmmo(pl, 20)
	pl.roleState.BagItems = []rolestate.BagItem{ammoRow(5, 20, "b"), ammoRow(3, 40, "a")}
	var sent [][]byte
	clientSendObserver = func(_ *Player, frame []byte) { sent = append(sent, frame) }
	defer func() { clientSendObserver = nil }()
	drop(3)
	bag := pl.roleState.BagItems
	if len(pl.roleState.Equips) != 0 || len(bag) != 2 || bag[0].Amount != 20 || bag[0].Slot != 5 || bag[1].Amount != ammoMax || bag[1].Slot != 3 {
		t.Fatalf("拖到 3 格那叠上应把它并成 60、5 格那行不动: equips=%+v bag=%s", pl.roleState.Equips, bagBrief(&pl.roleState))
	}
	if push, err := entergen.BagItemPushFrames(bag[1]); err != nil || !hasFrame(sent, push[0]) {
		t.Fatalf("应推 3 格那一行的帧: err=%v", err)
	}

	// 目标行已满（60）：按自动落位——并入别的未满行（20 + 30 = 50）。
	wearAmmo(pl, 30)
	pl.roleState.BagItems = []rolestate.BagItem{ammoRow(3, 60, "a"), ammoRow(5, 20, "b")}
	drop(3)
	if bag = pl.roleState.BagItems; len(pl.roleState.Equips) != 0 || len(bag) != 2 || bag[0].Amount != 60 || bag[1].Amount != 50 || bag[1].Slot != 5 {
		t.Fatalf("目标行叠不完应按自动落位并入未满行: equips=%+v bag=%s", pl.roleState.Equips, bagBrief(&pl.roleState))
	}

	// 已绑的那叠叠得下也不并进未绑行：按自动落位另起一行，绑定位还在。
	wearAmmo(pl, 20)
	pl.roleState.Equips[0].Bind = 1
	pl.roleState.BagItems = []rolestate.BagItem{ammoRow(3, 40, "a")}
	drop(3)
	if bag = pl.roleState.BagItems; len(bag) != 2 || bag[0].Amount != 40 || bag[0].Bind != 0 || bag[1].Amount != 20 || bag[1].Bind != 1 {
		t.Fatalf("已绑的叠不该并进未绑行: %s %+v", bagBrief(&pl.roleState), bag)
	}

	// 拖到别的物品的行上：照旧拒收（目标格非空），身上的还在。
	wearAmmo(pl, 20)
	pl.roleState.BagItems = []rolestate.BagItem{{Slot: 2, ConfigID: "shoes_b0001", ItemType: 143, EquipType: "Shoes", Amount: 1, ViewID: 2, Seq: 2}}
	drop(2)
	if len(pl.roleState.Equips) != 1 || len(pl.roleState.BagItems) != 1 || pl.roleState.BagItems[0].ConfigID != "shoes_b0001" {
		t.Fatalf("拖到别的物品的行上应拒收: equips=%+v bag=%s", pl.roleState.Equips, bagBrief(&pl.roleState))
	}
}
