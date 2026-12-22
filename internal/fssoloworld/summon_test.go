package fssoloworld

// summon_test.go 魅影分身的生成与出招（summon.go）：起手同刻 / 末击那一拍、落点＝目标位姿、
// Level＝主招层数、同场景玩家都收得到建档帧并记进视口簿记、按 AI 表延时出招、逐拍落在目标身上
// （对外的帧里攻方是分身）、到点离场。
// 分身模板仓内 testdata 没有，走 summonStore 换成手搓的行（部署根的装载见 2026-12-19 探针：
// 模板与战斗行 141 都在）。

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// newSummonFixture pvp 夹具（a 打 b、c 旁观）＋手搓的分身模板；三人都算已进场。
func newSummonFixture(t *testing.T) *pvpFixture {
	t.Helper()
	f := newPvpFixture(t)
	prev := summonStore
	summonStore = func(string) (map[string]npcfeed.TemplateRow, map[string]npcfeed.CombatRow, error) {
		templates := map[string]npcfeed.TemplateRow{}
		for _, id := range []string{"NPC_myjf", "NPC_myjf01", "NPC_myjf02", "NPC_myjf04"} {
			templates[id] = npcfeed.TemplateRow{ID: id, Script: "CommonNpc", Attrs: map[string]string{
				"ID": id, "NpcType": "305", "Resource": `npc\worldnpc1183`, "WeaponName": "s_r_225",
				"WeaponMode": "hand1_1", "FightID": "141", "Level": "1", "CantBeAttack": "1", "Force": "1"}}
		}
		combat := map[string]npcfeed.CombatRow{"141": {ID: "141", Attrs: map[string]string{"ID": "141", "Level": "25", "MaxLife": "2043"}}}
		return templates, combat, nil
	}
	t.Cleanup(func() { summonStore = prev })
	// 分身的对象号走官服形态（obj＝场景<<24｜序号、own＝独立序列号，同真机）：夹具场景不在摆放表里，
	// 缺省回落固定段——那边的 own 恰好等于固定段公式的值，「离场帧拿公式 own 冒充」这种错就测不出来。
	npcCatalogMu.Lock()
	npcCatalogCache[f.scene] = &npcCatalog{dir: f.scene, sceneID: 0x0E, ident: npcfeed.NewSceneIdent(0x0E)}
	npcCatalogMu.Unlock()
	t.Cleanup(func() {
		npcCatalogMu.Lock()
		delete(npcCatalogCache, f.scene)
		npcCatalogMu.Unlock()
	})
	for _, pl := range []*Player{f.a, f.b, f.c} {
		pl.npcVisible = map[uint32]bool{}
	}
	// 魅影剑法耗内力、点的是玩家：内力给够、攻方开江湖模式（攻击门，pvp.go）。
	f.setMPBase(f.a, 1000)
	f.setMP(f.a, 900)
	f.jianghu(f.a)
	f.drain()
	return f
}

// summonBuilt 收件人线路上是不是收到了 configID 的分身建档帧（0x28 / 0x46）；是就给出
// 对象号、属主、位姿与帧里的值对。
func summonBuilt(t *testing.T, f *pvpFixture, pl *Player, configID string) (obj, own uint32, pos [4]float32, fields map[string][]byte, ok bool) {
	t.Helper()
	for _, frame := range *f.out[pl] {
		if frame[0] != 0x28 {
			continue
		}
		body := frame[10:]
		count := int(binary.LittleEndian.Uint16(body[60:62]))
		fields, off := map[string][]byte{}, 62
		for i := 0; i < count; i++ {
			entry, hit := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(body[off:])))
			if !hit {
				t.Fatalf("值对 %d 索引不在官方表", i)
			}
			off += 2
			n := 0
			switch entry.Type {
			case clientdata.WireByte:
				n = 1
			case clientdata.WireWord:
				n = 2
			case clientdata.WireInt32, clientdata.WireFloat32:
				n = 4
			case clientdata.WireInt64, clientdata.WireObject:
				n = 8
			case clientdata.WireString, clientdata.WireWideString:
				n = int(binary.LittleEndian.Uint32(body[off:]))
				off += 4
			}
			fields[entry.Name] = body[off : off+n]
			off += n
		}
		id, has := fields["ConfigID"] // 玩家建档帧（0x28 Type=2）没有 ConfigID
		if !has || len(id) == 0 || string(id[:len(id)-1]) != configID {
			continue
		}
		f32 := func(i int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(body[i:])) }
		return binary.LittleEndian.Uint32(body), binary.LittleEndian.Uint32(body[4:]),
			[4]float32{f32(8), f32(12), f32(16), f32(20)}, fields, true
	}
	return 0, 0, [4]float32{}, nil, false
}

// summonGone 收件人线路上有没有这条对象的 0x0E 拆除帧。
func summonGone(f *pvpFixture, pl *Player, obj, own uint32) bool {
	for _, frame := range *f.out[pl] {
		if len(frame) >= 9 && frame[0] == 0x0E && binary.LittleEndian.Uint32(frame[1:]) == obj &&
			binary.LittleEndian.Uint32(frame[5:]) == own {
			return true
		}
	}
	return false
}

// summonLabel 线路文本（pvpFixture.take）里分身对象的名字：夹具不认识的对象按 o:<对象号>/<属主号>。
func summonLabel(obj, own uint32) string { return fmt.Sprintf("o:%d/%d", obj, own) }

// castAt 站在原地出招打 target（不取走任何人的线路帧）。
func (f *pvpFixture) castAt(pl *Player, skill string, target *Player) {
	pos := pl.roleState.Position
	f.s.handleSkillCast(pl, castMessage(skill, float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2),
		pvpKey(target), float32(pos[0]+1), 5, float32(pos[2])))
}

// TestSummonAtCast 01 暗香疏影：起手同刻出分身，落在目标的位置与朝向上，Level＝主招层数
// （不是战斗行的 25）与该层数的出生比值；同场景三个人都收得到；到点 0x0E。
func TestSummonAtCast(t *testing.T) {
	f := newSummonFixture(t)
	f.a.roleState.Skills = []rolestate.StarterSkill{{ConfigID: "CS_jh_myjf01", Level: 8}}
	f.castAt(f.a, "CS_jh_myjf01", f.b)
	obj, own, pos, fields, ok := summonBuilt(t, f, f.a, "NPC_myjf")
	if !ok {
		t.Fatalf("出招人应立刻收到分身建档帧（起手同刻）；线路：%v", f.take(f.a))
	}
	if npcfeed.OwnerIDOf(obj) == own {
		t.Fatal("夹具的对象号还是固定段形态（own＝公式值）——下面的离场断言分不出「拿公式 own 冒充」")
	}
	if bp := f.b.roleState.Position; pos != [4]float32{float32(bp[0]), float32(bp[1]), float32(bp[2]), float32(bp[3])} {
		t.Errorf("落点 = %v, want 目标位姿 %v", pos, bp)
	}
	if len(fields["Level"]) != 1 || fields["Level"][0] != 8 {
		t.Errorf("Level = %x, want 8（主招层数）", fields["Level"])
	}
	for name, want := range map[string]uint32{"HPRatio": 52, "ParryRatio": 59, "HitHPRatio": 52} {
		if got := binary.LittleEndian.Uint32(fields[name]); got != want {
			t.Errorf("%s = %d, want %d（8 层档）", name, got, want)
		}
	}
	if got := binary.LittleEndian.Uint32(fields["MasterObj"]); got != pvpIDA.objectID ||
		binary.LittleEndian.Uint32(fields["MasterObj"][4:]) != pvpIDA.ownerID {
		t.Errorf("MasterObj = %x, want 出招人 %X/%X", fields["MasterObj"], pvpIDA.objectID, pvpIDA.ownerID)
	}
	if got := binary.LittleEndian.Uint32(fields["SummonPlayer"]); got != pvpIDA.objectID {
		t.Errorf("SummonPlayer = %x, want 出招人对象 %X", fields["SummonPlayer"], pvpIDA.objectID)
	}
	// 主人名、头顶名（宽串）与官服建档帧的 Photo（窄串；模板行没带，走覆写）。
	wide := func(s string) []byte {
		var b []byte
		for _, unit := range utf16.Encode([]rune(s)) {
			b = binary.LittleEndian.AppendUint16(b, unit)
		}
		return binary.LittleEndian.AppendUint16(b, 0)
	}
	if string(fields["Master"]) != string(wide("甲乙丙")) || string(fields["Name"]) != string(wide("魅影分身")) {
		t.Errorf("Master / Name = %x / %x, want 甲乙丙 / 魅影分身", fields["Master"], fields["Name"])
	}
	if string(fields["Photo"]) != "icon\\monster\\monster095.png\x00" {
		t.Errorf("Photo = %q, want 官服建档帧的 icon\\monster\\monster095.png", fields["Photo"])
	}
	// 旁观者与被打的人都收得到同一条。
	for _, pl := range []*Player{f.b, f.c} {
		if o, wOwn, _, _, ok := summonBuilt(t, f, pl, "NPC_myjf"); !ok || o != obj || wOwn != own {
			t.Errorf("同场景玩家应收到同一条分身建档帧：ok=%v obj=%X/%X", ok, o, wOwn)
		}
	}
	// 收到建档帧的人记进视口簿记：分身对象上的帧按簿记找人，视口对账也靠登记表的召唤物标记保持它可见
	//（没人钉住的话，半径模式下玩家一移动就被当成「已出圈」摘掉——真机 2026-12-19 分身留成鬼影的根因）。
	for _, pl := range []*Player{f.a, f.b, f.c} {
		pl.npcMu.Lock()
		seen := pl.npcVisible[obj]
		scene := pl.npcScene
		pl.npcMu.Unlock()
		if !seen {
			t.Errorf("收到建档帧的玩家簿记里应有分身 %X", obj)
		}
		if _, live := f.s.dynamic.spawnOf(scene, obj); !live {
			t.Errorf("分身应登记在运行时对象登记表（离场 / 主人离场走 releaseDynamic）：%X", obj)
		}
	}
	// 到点离场：0x0E 发给收到过建档的三个人；不到点不走。中途换了场景的不发——旁观者切走。
	f.drain()
	f.pump(5900 * time.Millisecond)
	if summonGone(f, f.a, obj, own) {
		t.Fatal("在场上限没到就离场了")
	}
	f.c.npcMu.Lock()
	f.c.npcScene = "别的场景"
	f.c.npcMu.Unlock()
	f.pump(200 * time.Millisecond)
	for _, pl := range []*Player{f.a, f.b} {
		if !summonGone(f, pl, obj, own) {
			t.Errorf("收到过建档的玩家应收到分身的 0x0E：%v", f.take(pl))
		}
	}
	if summonGone(f, f.c, obj, own) {
		t.Error("中途换了场景的玩家不该再收到分身的 0x0E")
	}
	// 离场后登记表与簿记里都不剩。
	if live := len(f.s.dynamic.ownedSet(persistKey(f.a.Conn1, f.a.Conn2))); live != 0 {
		t.Errorf("分身离场后不该留在 dynamic 登记表：%d 条", live)
	}
	for _, pl := range []*Player{f.a, f.b} {
		pl.npcMu.Lock()
		seen := pl.npcVisible[obj]
		pl.npcMu.Unlock()
		if seen {
			t.Errorf("分身离场后簿记里不该还有它：%X", obj)
		}
	}
}

// TestSummonAtLastHit 02 敛影逃形：不在起手出，在主招末击那一拍出（本仓招式表产物
// CS_jl_shuangci02 只有 833ms 一拍）。
func TestSummonAtLastHit(t *testing.T) {
	f := newSummonFixture(t)
	f.castAt(f.a, "CS_jh_myjf02", f.b)
	if _, _, _, _, ok := summonBuilt(t, f, f.a, "NPC_myjf02"); ok {
		t.Fatal("02 的分身不该在起手出")
	}
	f.creep(500 * time.Millisecond)
	if _, _, _, _, ok := summonBuilt(t, f, f.a, "NPC_myjf02"); ok {
		t.Fatal("末击那一拍没到不该出")
	}
	f.creep(time.Second)
	if _, _, _, _, ok := summonBuilt(t, f, f.a, "NPC_myjf02"); !ok {
		t.Fatalf("末击那一拍应出分身：%v", f.take(f.a))
	}
	// 分身生成（0.9s）后 1.5s 出招，0.167s 那一拍落在目标身上并带击飞（HitEffect 覆写表的无视招架行）。
	obj, own, _, _, _ := summonBuilt(t, f, f.a, "NPC_myjf02")
	f.drain()
	f.creep(900 * time.Millisecond) // 2.4s
	if skill, _ := summonSkillOf(t, *f.out[f.b], obj, own); skill != "CS_jh_myjf02_npc" {
		t.Fatalf("02 分身应在生成 1.5s 后出招：CurSkillID=%q；b 线路：%v", skill, f.take(f.b))
	}
	before, _, _ := f.hp(f.b)
	f.creep(300 * time.Millisecond) // 2.7s
	if after, _, _ := f.hp(f.b); after >= before {
		t.Errorf("02 分身那一拍应打掉目标的血：%d → %d", before, after)
	}
	launched, fromSummon := false, false
	for _, line := range f.take(f.b) {
		launched = launched || strings.Contains(line, "m24(b,i:56")
		fromSummon = fromSummon || strings.Contains(line, "m24(b,i:78,"+summonLabel(obj, own)+",") // 位移帧的来源位＝分身
	}
	if !launched || !fromSummon {
		t.Error("02 分身那一击应带受控簇（击飞），位移帧的来源位是分身")
	}
	if control := f.s.controlAt("CS_jh_myjf02_npc", 1, hitBeat{1, 1}, nil); control == nil ||
		len(control.effects) == 0 || control.effects[0].Kind != "launch" || !control.effects[0].IgnoreParry {
		t.Errorf("CS_jh_myjf02_npc 的受控行应是击飞、无视招架：%+v", control)
	}
}

// TestSummonTableRest 04 杯弓蛇影 / 08 鬼步斩影：起手同刻各出各的分身（04 的配置号是
// NPC_myjf01、08 是 NPC_myjf04）。
func TestSummonTableRest(t *testing.T) {
	f := newSummonFixture(t)
	f.castAt(f.a, "CS_jh_myjf04", f.b)
	if _, _, _, _, ok := summonBuilt(t, f, f.c, "NPC_myjf01"); !ok {
		t.Fatalf("04 起手同刻应出 NPC_myjf01：%v", f.take(f.c))
	}
	// 同套路公共冷却走完、上一招收完，再出 08。
	_, public := f.coolDowns(t, "CS_jh_myjf08")
	f.pump(public + 4*time.Second)
	f.drain()
	f.setMP(f.a, 900)
	st := &f.a.combat // 08 还耗战意
	st.mu.Lock()
	f.s.ensureLiveLocked(st, f.a)
	st.live.sp = 100
	st.mu.Unlock()
	f.castAt(f.a, "CS_jh_myjf08", f.b)
	if _, _, _, _, ok := summonBuilt(t, f, f.c, "NPC_myjf04"); !ok {
		t.Fatalf("08 起手同刻应出 NPC_myjf04；出招人线路：%v", f.take(f.a))
	}
}

// TestSummonRadius 半径模式（NINEYIN_NPC_RADIUS>0）：建档帧只发给半径内的玩家（a、b 离落点 1 米
// 内，c 在 30 米外）；离场的 0x0E 只发给收到过建档的人——不看此刻离多远（b 走远了照收），
// 没收到过建档的 c 一条都不收。
func TestSummonRadius(t *testing.T) {
	f := newSummonFixture(t)
	t.Setenv("NINEYIN_NPC_RADIUS", "5")
	for _, pl := range []*Player{f.a, f.b, f.c} {
		pl.npcPos = pl.roleState.Position // 进场落位（半径按它算）
	}
	f.castAt(f.a, "CS_jh_myjf01", f.b)
	obj, own, _, _, ok := summonBuilt(t, f, f.b, "NPC_myjf")
	if !ok {
		t.Fatalf("b 离落点 1 米，应收到分身建档帧：%v", f.take(f.b))
	}
	if _, _, _, _, ok := summonBuilt(t, f, f.c, "NPC_myjf"); ok {
		t.Error("c 在 30 米外，不该收到分身建档帧")
	}
	f.drain()
	// b 在分身在场的这几秒里走出半径。
	f.b.npcMu.Lock()
	f.b.npcPos[0] += 40
	f.b.npcMu.Unlock()
	f.pump(6 * time.Second)
	for _, pl := range []*Player{f.a, f.b} {
		if !summonGone(f, pl, obj, own) {
			t.Errorf("收到过分身建档帧的玩家，走远了也应收到它的 0x0E：%v", f.take(pl))
		}
	}
	if summonGone(f, f.c, obj, own) {
		t.Error("c 没收到过建档帧，不该收到分身的 0x0E")
	}
}

// TestSummonRadiusReconcile 真机 2026-12-19「魅影出完招没被移除」的回归：半径模式下（部署根
// env.server 开的是 150）玩家每动一下就跑视口对账。分身在视口簿记里，对账按登记表的召唤物标记对
// 所有人（不只主人）保持它可见——在场上限之内没有任何一条它的 0x0E，到点三个人都收到属主号正确的那一条。
func TestSummonRadiusReconcile(t *testing.T) {
	f := newSummonFixture(t)
	t.Setenv("NINEYIN_NPC_RADIUS", "150")
	for _, pl := range []*Player{f.a, f.b, f.c} {
		pl.npcPos = pl.roleState.Position
	}
	f.castAt(f.a, "CS_jh_myjf01", f.b)
	obj, own, _, _, ok := summonBuilt(t, f, f.a, "NPC_myjf")
	if !ok {
		t.Fatalf("出招人应立刻收到分身建档帧：%v", f.take(f.a))
	}
	f.drain()
	// 出招人与旁观者各动一下（每个位移包都对一遍账）。
	for _, pl := range []*Player{f.a, f.c} {
		f.s.npcReconcile(pl, pl.roleState.Position)
	}
	f.pump(5 * time.Second)
	for _, pl := range []*Player{f.a, f.b, f.c} {
		for _, frame := range *f.out[pl] {
			if len(frame) >= 9 && frame[0] == 0x0E && binary.LittleEndian.Uint32(frame[1:]) == obj {
				t.Errorf("在场上限没到，对账不该动分身：0x0E own=%X", binary.LittleEndian.Uint32(frame[5:]))
			}
		}
	}
	f.pump(time.Second)
	for _, pl := range []*Player{f.a, f.b, f.c} {
		if !summonGone(f, pl, obj, own) {
			t.Errorf("到点应收到分身的 0x0E（own=%X）：%v", own, f.take(pl))
		}
	}
}

// TestSummonTableOnly 只有 01/04/08 在起手、02 在末击召；目标服务端不认得的不出；别的招与
// NINEYIN_SUMMON=off 不出。
func TestSummonTableOnly(t *testing.T) {
	f := newSummonFixture(t)
	// 目标服务端不认得：受理照常（位置回落 m211 自报位），分身不出。先出它——同套路公共冷却。
	unknown := uint64(0x0E0000F0) | uint64(0x10)<<32
	pos := f.a.roleState.Position
	f.s.handleSkillCast(f.a, castMessage("CS_jh_myjf01", float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2),
		&unknown, float32(pos[0]+1), 5, float32(pos[2])))
	if !customWithSubject(t, *f.out[f.a], 20, pvpIDA.objectID, pvpIDA.ownerID) {
		t.Fatalf("打未知目标的 01 应被受理（否则这条反例什么也没证明）：%v", f.take(f.a))
	}
	for _, skill := range []string{"CS_jh_myjf03", "CS_jh_myjf05", basicAttack} {
		f.castAt(f.a, skill, f.b)
	}
	f.pump(2 * time.Second)
	for _, pl := range []*Player{f.a, f.b, f.c} {
		for _, frame := range *f.out[pl] {
			if frame[0] == 0x28 {
				t.Fatalf("不召分身的招（03 / 05 / 普攻）出了 0x28 建档帧：%v", f.take(pl))
			}
		}
	}
	f.drain()
	t.Setenv(summonEnv, "off")
	f.castAt(f.a, "CS_jh_myjf08", f.b)
	for _, frame := range *f.out[f.a] {
		if frame[0] == 0x28 {
			t.Fatal("NINEYIN_SUMMON=off 不该出分身")
		}
	}
}

// creep 小步拨到 total：pump 是一下把时钟拨到头的，回调里再排的定时器从拨完的时刻起算——分身的
// 拍是在出招回调里排的，大步拨会让它晚一个窗口。一步 20ms，名义时刻最多晚 20ms。
func (f *pvpFixture) creep(total time.Duration) {
	for passed := time.Duration(0); passed < total; passed += 20 * time.Millisecond {
		f.pump(20 * time.Millisecond)
	}
}

// summonSkillOf 收件人线路上分身对象最近一次 CurSkillID 属性帧（0x10）的值；没有返回 ok=false。
func summonSkillOf(t *testing.T, frames [][]byte, obj, own uint32) (string, bool) {
	t.Helper()
	value, ok := "", false
	for _, frame := range frames {
		if len(frame) < 18 || frame[0] != 0x10 || binary.LittleEndian.Uint32(frame[2:]) != obj ||
			binary.LittleEndian.Uint32(frame[6:]) != own || binary.LittleEndian.Uint16(frame[10:]) != 1 {
			continue
		}
		entry, hit := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(frame[12:])))
		if !hit || entry.Name != "CurSkillID" {
			t.Fatalf("分身对象上应只有 CurSkillID 一条属性：%X", frame)
		}
		n := int(binary.LittleEndian.Uint32(frame[14:]))
		if n < 1 || len(frame) < 18+n {
			t.Fatalf("CurSkillID 串长不对：%X", frame)
		}
		value, ok = string(frame[18:18+n-1]), true // 末尾 NUL
	}
	return value, ok
}

// summonActionOf 收件人线路上分身对象的 m20 出招帧：动作名与目标位（0＝空，官服范围技的形态）。
func summonActionOf(t *testing.T, frames [][]byte, obj, own uint32) (action string, aim uint64, ok bool) {
	t.Helper()
	for _, frame := range frames {
		if len(frame) < 3 || frame[0] != 0x1E {
			continue
		}
		message, err := entergen.ParseCustomMessage(frame)
		if err != nil || len(message.Values) < 4 || message.Values[0].Int32 != 20 {
			continue
		}
		subject, target := message.Values[1], message.Values[3]
		if subject.Type != 8 || binary.LittleEndian.Uint32(subject.Raw[:]) != obj ||
			binary.LittleEndian.Uint32(subject.Raw[4:]) != own {
			continue
		}
		if target.Type == 8 {
			aim = uint64(binary.LittleEndian.Uint32(target.Raw[:])) | uint64(binary.LittleEndian.Uint32(target.Raw[4:]))<<32
		}
		action, ok = message.Values[2].Text, true
	}
	return action, aim, ok
}

// TestSummonStrikes 01 暗香疏影（8 层）的分身出招：生成 1 秒后在分身对象上出招（CurSkillID → m20，
// 动作名＝技能名、范围技目标位为空），之后每秒一拍、共 5 拍打在目标身上；两拍之间不掉血、还在出招
// （CurSkillID 到末击才清）。范围以分身站位为圆心——主人退到 19 米外出招（分身的招半径 8 米，套在
// 主人脚下够不着目标）照样打得到；30 米外的旁观者不挨打。
func TestSummonStrikes(t *testing.T) {
	f := newSummonFixture(t)
	f.a.roleState.Skills = []rolestate.StarterSkill{{ConfigID: "CS_jh_myjf01", Level: 8}}
	f.a.roleState.Position = [4]float64{120, 5, 200, math.Pi / 2} // 离 b 19 米（主招射程 20）
	f.setHP(f.b, 5000, 5000)                                      // 8 层一拍 370 多，1000 血挨不到第 4 拍
	start, _, _ := f.hp(f.b)
	f.castAt(f.a, "CS_jh_myjf01", f.b)
	obj, own, _, _, ok := summonBuilt(t, f, f.b, "NPC_myjf")
	if !ok {
		t.Fatalf("b 应收到分身建档帧：%v", f.take(f.b))
	}
	f.drain()
	f.creep(1300 * time.Millisecond) // 分身 1.0s 起手；主招那一击（1.167s）已落，分身第一拍（1.5s）未到
	if skill, ok := summonSkillOf(t, *f.out[f.b], obj, own); !ok || skill != "CS_jh_myjf01_npc" {
		t.Fatalf("生成 1 秒后分身应在自己对象上出招：CurSkillID=%q ok=%v；b 线路：%v", skill, ok, f.take(f.b))
	}
	if action, aim, ok := summonActionOf(t, *f.out[f.b], obj, own); !ok || action != "CS_jh_myjf01_npc" || aim != 0 {
		t.Fatalf("分身出招应带 m20（动作名＝技能名、目标位为空）：action=%q aim=%X ok=%v", action, aim, ok)
	}
	f.take(f.a) // 主招首击的 CurTargetCount 在此之前；之后主人线路上不该再有技能行
	before, _, _ := f.hp(f.b)
	f.creep(300 * time.Millisecond) // 1.6s：第一拍
	first, _, _ := f.hp(f.b)
	if first >= before {
		t.Fatalf("分身第一拍应打掉目标的血（主人隔着 19 米）：%d → %d", before, first)
	}
	f.creep(800 * time.Millisecond) // 2.4s：两拍之间
	if mid, _, _ := f.hp(f.b); mid != first {
		t.Fatalf("两拍之间不该掉血：%d → %d", first, mid)
	}
	if skill, _ := summonSkillOf(t, *f.out[f.b], obj, own); skill != "CS_jh_myjf01_npc" {
		t.Fatalf("两拍之间分身还在出招，CurSkillID 应还在：%q", skill)
	}
	last := first
	for beat := 2; beat <= 5; beat++ {
		f.creep(time.Second) // 3.4 / 4.4 / 5.4 / 6.4s：各含 2.5 / 3.5 / 4.5 / 5.5s 那一拍
		now, _, _ := f.hp(f.b)
		if now >= last {
			t.Fatalf("第 %d 拍应再掉血：%d → %d", beat, last, now)
		}
		last = now
	}
	if skill, ok := summonSkillOf(t, *f.out[f.b], obj, own); !ok || skill != "" {
		t.Errorf("末击之后应清分身的 CurSkillID：%q ok=%v", skill, ok)
	}
	if hp, _, _ := f.hp(f.c); hp != 1000 {
		t.Errorf("30 米外的旁观者不该挨打：HP=%d", hp)
	}
	// 分身的招不计进主人的技能行（CurTargetCount 只有玩家自己出招的首击才发）。
	for _, line := range f.take(f.a) {
		if strings.Contains(line, "CurTargetCount") {
			t.Errorf("分身的招不该记进主人的技能行：%s", line)
		}
	}
	t.Logf("01 分身：主招打掉 %d，分身第一拍打掉 %d（8 层）", start-before, before-first)
}

// TestSummonStrikesLayer 分身的伤害跟主招层数走（「魅影伤害随招式功力增加而提升」）：同一招 1 层
// 与 8 层的第一拍伤害不同。
func TestSummonStrikesLayer(t *testing.T) {
	damage := func(level int) int {
		f := newSummonFixture(t)
		f.a.roleState.Skills = []rolestate.StarterSkill{{ConfigID: "CS_jh_myjf01", Level: level}}
		f.castAt(f.a, "CS_jh_myjf01", f.b)
		f.creep(1300 * time.Millisecond) // 主招那一击已落
		before, _, _ := f.hp(f.b)
		f.creep(300 * time.Millisecond) // 分身第一拍
		after, _, _ := f.hp(f.b)
		return before - after
	}
	low, high := damage(1), damage(8)
	t.Logf("01 分身第一拍：1 层 %d，8 层 %d", low, high)
	if low <= 0 || high <= low {
		t.Fatalf("分身伤害应随主招层数提升：1 层 %d，8 层 %d", low, high)
	}
}

// TestSummonStrikesTwoSteps 04 杯弓蛇影的分身是两段：1 秒后出第一段 CS_jh_myjf05_npc（m20 的动作名
// 是 CS_jh_myjf05，与技能名不同），1.033s 处一击（不击倒）；末击后 0.5s 接第二段 CS_jh_myjf04_npc，
// 0.233s 处一击并击倒（HitEffect 覆写表的 3000 行）。旁观者不挨打。
func TestSummonStrikesTwoSteps(t *testing.T) {
	f := newSummonFixture(t)
	f.castAt(f.a, "CS_jh_myjf04", f.b)
	obj, own, _, _, ok := summonBuilt(t, f, f.b, "NPC_myjf01")
	if !ok {
		t.Fatalf("b 应收到分身建档帧：%v", f.take(f.b))
	}
	f.drain()
	f.creep(1100 * time.Millisecond) // 1.0s：第一段起手
	if skill, _ := summonSkillOf(t, *f.out[f.b], obj, own); skill != "CS_jh_myjf05_npc" {
		t.Fatalf("生成 1 秒后应出第一段：CurSkillID=%q；b 线路：%v", skill, f.take(f.b))
	}
	if action, _, ok := summonActionOf(t, *f.out[f.b], obj, own); !ok || action != "CS_jh_myjf05" {
		t.Fatalf("第一段的 m20 动作名应是 CS_jh_myjf05：action=%q ok=%v", action, ok)
	}
	f.creep(1500 * time.Millisecond) // 2.6s：第一段那一击（2.033s）已落、第二段（2.533s）已起手
	if skill, _ := summonSkillOf(t, *f.out[f.b], obj, own); skill != "CS_jh_myjf04_npc" {
		t.Fatalf("第一段末击后 0.5s 应出第二段：CurSkillID=%q", skill)
	}
	for _, line := range f.take(f.b) {
		if strings.Contains(line, "m24(b,i:4,") {
			t.Fatalf("第一段不该击倒：%s", line)
		}
	}
	mid, _, _ := f.hp(f.b)
	f.creep(300 * time.Millisecond) // 2.9s：第二段那一击（2.766s）
	knocked := false
	for _, line := range f.take(f.b) {
		if strings.Contains(line, "m24(b,i:4,"+summonLabel(obj, own)+",i:1,i:3000,") {
			knocked = true
		}
	}
	if after, _, _ := f.hp(f.b); after >= mid {
		t.Errorf("第二段应打掉目标的血：%d → %d", mid, after)
	}
	if !knocked {
		t.Error("第二段应击倒目标（CS_jh_myjf04_npc 击倒 3000：m24 [b,4,分身,1,3000]）")
	}
	if hp, _, _ := f.hp(f.c); hp != 1000 {
		t.Errorf("30 米外的旁观者不该挨打：HP=%d", hp)
	}
}

// TestSummonStrikesSingle 08 鬼步斩影的分身：单体技——0.8s 出招（m20 动作名 qzj_07_1、目标位带主招
// 目标），表里没有它的判定帧，首斩按官服实测的 +0.15s 先于主招自己那一击（1s）落到目标身上；旁观者
// 不挨打（30 米外，不在连锁的换靶范围里）。后续 4 斩见 TestSummonStrikesChain。
func TestSummonStrikesSingle(t *testing.T) {
	f := newSummonFixture(t)
	st := &f.a.combat // 08 还耗战意
	st.mu.Lock()
	f.s.ensureLiveLocked(st, f.a)
	st.live.sp = 100
	st.mu.Unlock()
	f.castAt(f.a, "CS_jh_myjf08", f.b)
	obj, own, _, _, ok := summonBuilt(t, f, f.b, "NPC_myjf04")
	if !ok {
		t.Fatalf("b 应收到分身建档帧：%v", f.take(f.b))
	}
	f.drain()
	f.creep(840 * time.Millisecond) // 0.84s：分身 0.8s 起手，它的那一拍（0.95s）未到
	if skill, _ := summonSkillOf(t, *f.out[f.b], obj, own); skill != "CS_jh_myjf08_npc" {
		t.Fatalf("生成 0.8s 后分身应出招：CurSkillID=%q；b 线路：%v", skill, f.take(f.b))
	}
	action, aim, _ := summonActionOf(t, *f.out[f.b], obj, own)
	if action != "qzj_07_1" || aim != wireKeyOf(f.b) {
		t.Fatalf("08 分身的 m20 应是 qzj_07_1 并带主招目标：action=%q aim=%X want %X", action, aim, wireKeyOf(f.b))
	}
	f.creep(120 * time.Millisecond) // 0.96s：分身那一拍已落，主招那一击（1s）未到
	if hp, _, _ := f.hp(f.b); hp >= 1000 {
		t.Errorf("分身那一拍（0.95s）应先于主招打掉目标的血：HP=%d", hp)
	}
	mine, main := false, false
	for _, line := range f.take(f.b) {
		mine = mine || strings.Contains(line, "s:CS_jh_myjf08_npc,")
		main = main || strings.Contains(line, "s:CS_jh_myjf08,")
	}
	if !mine || main {
		t.Errorf("0.96s 时 b 应只挨了分身的那一拍：分身=%v 主招=%v", mine, main)
	}
	if hp, _, _ := f.hp(f.c); hp != 1000 {
		t.Errorf("08 的分身是单体技，旁观者不该挨打：HP=%d", hp)
	}
}

// summonSP 给主人够用的战意（08 鬼步斩影的主招要 50，缺省 0 时受理不过）。
func summonSP(f *pvpFixture) {
	st := &f.a.combat
	st.mu.Lock()
	f.s.ensureLiveLocked(st, f.a)
	st.live.sp = 100
	st.mu.Unlock()
}

// TestSummonStrikesChain 08 的分身是闪击连锁斩（官服包 7 组完整 5 斩：m24 71、间隔 0.34~0.51 秒）：起手后
// 0.15s 第 1 斩，之后每 0.44s 一斩，范围内只有主招目标一个敌人时 5 斩都在他身上、每一斩掉血；每斩受击者侧
// 一条闪击帧——首斩 12 值、动作名空，其后 myjf_08_2..5，起点＝上一斩的受击者；m205 只在首斩发、CurSkillID
// 首斩之后就清（官服 +0.17~0.19s）；每一斩附带 1 秒僵直（仓内订正表 HitEffect_Override.xml 的 08_npc 行）。
func TestSummonStrikesChain(t *testing.T) {
	f := newSummonFixture(t)
	fullHitEffects(t)
	summonSP(f)
	f.setHP(f.b, 5000, 5000)
	f.castAt(f.a, "CS_jh_myjf08", f.b)
	obj, own, _, _, ok := summonBuilt(t, f, f.b, "NPC_myjf04")
	if !ok {
		t.Fatalf("b 应收到分身建档帧：%v", f.take(f.b))
	}
	f.drain()
	label := summonLabel(obj, own)
	flash := func(from, to, action string) string {
		return fmt.Sprintf("m24(%s,i:71,%s,s:,i:1,%s,f:30.000,f:0.000,s:%s", from, to, label, action)
	}
	f.creep(950 * time.Millisecond) // 起手 0.8s，首斩 0.95s
	atFirst := append([][]byte(nil), *f.out[f.b]...)
	first := f.joined(f.b)
	if !strings.Contains(first, flash("b", "b", ",f:0.000,s:)")) {
		t.Fatalf("首斩应带 12 值、动作名空的闪击帧：%s", first)
	}
	if !strings.Contains(first, "m205("+label+",s:CS_jh_myjf08_npc,b)") || !f.hasControl(f.b, "stun") {
		t.Fatalf("首斩应发 m205 并给目标 1 秒僵直：%s", first)
	}
	if skill, ok := summonSkillOf(t, atFirst, obj, own); !ok || skill != "" {
		t.Fatalf("首斩之后分身就该收招（CurSkillID 清空）：CurSkillID=%q", skill)
	}
	last := func() int { hp, _, _ := f.hp(f.b); return hp }
	for k := 2; k <= 5; k++ {
		before := last()
		f.creep(460 * time.Millisecond) // 第 2 斩那一窗里还有主招自己那一击（1s）
		text := f.joined(f.b)
		if !strings.Contains(text, flash("b", "b", "myjf_08_"+fmt.Sprint(k)+")")) {
			t.Fatalf("第 %d 斩应带闪击帧（起点＝上一斩的受击者）：%s", k, text)
		}
		if strings.Contains(text, "m205("+label+",s:CS_jh_myjf08_npc,") {
			t.Fatalf("m205 一次出招只发一次，第 %d 斩不该再发：%s", k, text)
		}
		if last() >= before {
			t.Fatalf("第 %d 斩应掉目标的血：%d → %d", k, before, last())
		}
		t.Logf("08 分身第 %d 斩：目标 HP %d → %d（第 2 斩那一窗里还有主招自己那一击）", k, before, last())
	}
	if n := strings.Count(f.joined(f.a), "m24(b,i:71,"); n != 5 {
		t.Fatalf("看得到分身的主人应收到 5 条闪击帧：%d 条", n)
	}
}

// TestSummonChainNPC 连锁斩打怪（真机多半是打怪）：08 点着怪出招，分身落在怪身上，5 斩逐斩掉怪的血、每斩
// 一条闪击帧（起止都是这只怪）、m205 只有一条；怪的仇恨记主人。
func TestSummonChainNPC(t *testing.T) {
	f := newSummonFixture(t)
	summonSP(f)
	// b 就站在怪的落点旁边：不挪走的话他在换靶范围（12 米）里，后几斩会在怪和他之间随机——这里只验打怪。
	for _, pl := range []*Player{f.b, f.c} {
		pl.roleState.Position = [4]float64{130, 5, 200, 0}
	}
	monster := spawnCombatMonster(f.s, f.scene, 0x0E000101, 101.5, 5, 200, "5000")
	hpOf := func() int {
		monster.mu.Lock()
		defer monster.mu.Unlock()
		return monster.hp
	}
	key := fighterKey(monster)
	pos := f.a.roleState.Position
	f.s.handleSkillCast(f.a, castMessage("CS_jh_myjf08", float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2),
		&key, 101.5, 5, 200))
	obj, own, _, _, ok := summonBuilt(t, f, f.a, "NPC_myjf04")
	if !ok {
		t.Fatalf("点着怪出招也应出分身（落在怪身上）：%v", f.take(f.a))
	}
	f.drain()
	label := summonLabel(obj, own)
	for k := 1; k <= 5; k++ {
		before := hpOf()
		if k == 1 {
			f.creep(950 * time.Millisecond) // 起手 0.8s，首斩 0.95s
		} else {
			f.creep(460 * time.Millisecond)
		}
		if after := hpOf(); after >= before {
			t.Fatalf("第 %d 斩应掉怪的血：%d → %d", k, before, after)
		}
		t.Logf("08 分身打怪第 %d 斩：怪 HP %d → %d", k, before, hpOf())
	}
	text := f.joined(f.a)
	if n := strings.Count(text, "m24(npc,i:71,npc,s:,i:1,"); n != 5 {
		t.Fatalf("5 斩每斩一条闪击帧（起止都是这只怪）：%d 条：%s", n, text)
	}
	if n := strings.Count(text, "m205("+label+",s:CS_jh_myjf08_npc,"); n != 1 {
		t.Fatalf("m205 一次出招只发一次：分身技能的 m205 应只有一条，实得 %d：%s", n, text)
	}
	if monster.target != persistKey(f.a.Conn1, f.a.Conn2) {
		t.Fatalf("怪该记恨主人（分身不可被攻击）")
	}
}

// TestSummonChainStops 连锁的后几斩在分身周围（08_npc 的射程 12 米、圆心＝分身站位）可打的目标里换：主招目标
// 不在了就换到旁边的敌人（闪击帧的起点还是上一斩的受击者）；一个人都没有就停——「最多斩击 5 次」。
func TestSummonChainStops(t *testing.T) {
	chain := func(second bool) (slashes, fromB, onC, cHP int) {
		f := newSummonFixture(t)
		summonSP(f)
		f.setHP(f.b, 5000, 5000)
		if second {
			// 离分身 11.9 米（在射程里）、离主人 12.9 米（在射程外）——圆心取错就够不着；主人开着江湖模式。
			f.c.roleState.Position = [4]float64{112.9, 5, 200, 0}
		}
		f.castAt(f.a, "CS_jh_myjf08", f.b)
		f.drain()
		f.creep(950 * time.Millisecond) // 首斩落在主招目标身上
		f.b.State = PlOffline           // 目标下线：后几斩换靶
		f.creep(2 * time.Second)
		text := f.joined(f.a)
		cHP, _, _ = f.hp(f.c)
		return strings.Count(text, "i:71,"), strings.Count(text, "m24(b,i:71,"), strings.Count(text, ",i:71,c,"), cHP
	}
	if slashes, fromB, onC, cHP := chain(false); slashes != 1 || fromB != 1 || onC != 0 || cHP != 1000 {
		t.Fatalf("范围内没有别的敌人：连锁应止于首斩（闪击帧 %d 条、从 b 起的 %d 条、落在 c 身上的 %d 条、c 的血 %d）",
			slashes, fromB, onC, cHP)
	}
	// 5 条：首斩 b→b、第 2 斩 b→c（起点＝上一斩的受击者）、其后 c→c 三条。
	if slashes, fromB, onC, cHP := chain(true); slashes != 5 || fromB != 2 || onC != 4 || cHP >= 1000 {
		t.Fatalf("旁边还有敌人：后 4 斩换到他身上（闪击帧 %d 条、从 b 起的 %d 条、落在 c 身上的 %d 条、c 的血 %d）",
			slashes, fromB, onC, cHP)
	}
}

// TestSummonStrikesStacks 疏影只由分身的命中叠（仓内订正表 Buff_Trigger_Override.xml：CS_jh_myjf01_npc 的
// hit 行；主招 CS_jh_myjf01 的那一行被同一张表关掉——2026-12-20 用户裁决「主招的要去掉」）。夹具缺省把
// 触发表换成空目录，这里换回仓内完整的：主招那一击之后目标身上没有「疏影」，分身第一拍之后一层。
func TestSummonStrikesStacks(t *testing.T) {
	f := newSummonFixture(t)
	fullTriggers(t)
	f.setHP(f.b, 5000, 5000)
	f.castAt(f.a, "CS_jh_myjf01", f.b)
	f.creep(1300 * time.Millisecond) // 主招那一击（1.167s）已落，分身第一拍（1.5s）未到
	before := f.buffsTextOf(f.b)
	f.creep(300 * time.Millisecond) // 分身第一拍
	after := f.buffsTextOf(f.b)
	t.Logf("疏影：主招之后 %q，分身第一拍之后 %q", before, after)
	if before != "" {
		t.Fatalf("主招自己那一击不该叠「疏影」：%q", before)
	}
	if !strings.Contains(after, "buf_CS_jh_myjf01_02") {
		t.Fatalf("分身第一拍后目标身上应有「疏影」：%q", after)
	}
}

// TestSummonStrikesNPC 分身的范围技也打怪：怪站在分身旁边、离主人 19 米，分身第一拍打掉它的血
// （索敌圆心＝分身站位，对怪也一样）。对外的帧里攻方是分身（m205 / m18 的来源位）；怪的仇恨与
// 击杀归属记主人（分身不可被攻击）。
func TestSummonStrikesNPC(t *testing.T) {
	f := newSummonFixture(t)
	monster := spawnCombatMonster(f.s, f.scene, 0x0E000101, 101.5, 5, 200, "400")
	hpOf := func() int {
		monster.mu.Lock()
		defer monster.mu.Unlock()
		return monster.hp
	}
	f.a.roleState.Position = [4]float64{120, 5, 200, math.Pi / 2} // 离 b（分身落点）19 米
	f.castAt(f.a, "CS_jh_myjf01", f.b)
	obj, own, _, _, ok := summonBuilt(t, f, f.a, "NPC_myjf")
	if !ok {
		t.Fatalf("a 应收到分身建档帧：%v", f.take(f.a))
	}
	f.creep(1300 * time.Millisecond) // 主招那一击（1.167s）已落，分身第一拍（1.5s）未到
	before := hpOf()
	f.take(f.a)
	f.creep(300 * time.Millisecond) // 分身第一拍
	if after := hpOf(); after >= before {
		t.Fatalf("分身第一拍应打掉分身旁边的怪：%d → %d", before, after)
	}
	t.Logf("01 分身：怪 400 → 主招之后 %d → 第一拍之后 %d", before, hpOf())
	me := summonLabel(obj, own)
	mine := strings.Join(f.take(f.a), " | ")
	for _, want := range []string{"m205(" + me + ",s:CS_jh_myjf01_npc,", ",npc)", "m18(npc,s:hurt_half,i:0," + me + ")"} {
		if !strings.Contains(mine, want) {
			t.Errorf("分身打怪的帧攻方应是分身，缺 %s：%s", want, mine)
		}
	}
	if strings.Contains(mine, "m205(a,s:CS_jh_myjf01_npc") {
		t.Errorf("分身打怪的 m205 攻方不该是主人：%s", mine)
	}
	master := persistKey(f.a.Conn1, f.a.Conn2)
	monster.mu.Lock()
	target, hurtBy := monster.target, monster.hurtBy[master]
	monster.mu.Unlock()
	if target != master || !hurtBy {
		t.Errorf("怪该记恨主人（分身不可被攻击）：target=%d hurtBy=%v", target, hurtBy)
	}
}

// TestSummonAttacker 分身自己当攻方（官服同）：每一击对外的帧里攻方是分身——m205 [分身, 招, 受击者]、
// 受击动作 m18 的来源位；主人、受击者、看得见分身的旁观者都收得到 m205。结算还是主人的：主人照记
// 连击与战意（他自己对象上的帧），受击者的还击关系记的是主人。
func TestSummonAttacker(t *testing.T) {
	f := newSummonFixture(t)
	f.setHP(f.b, 5000, 5000)
	f.castAt(f.a, "CS_jh_myjf01", f.b)
	obj, own, _, _, ok := summonBuilt(t, f, f.b, "NPC_myjf")
	if !ok {
		t.Fatalf("b 应收到分身建档帧：%v", f.take(f.b))
	}
	f.drain()
	f.creep(1300 * time.Millisecond) // 主招那一击已落，分身第一拍（1.5s）未到
	f.drain()
	f.creep(300 * time.Millisecond) // 分身第一拍
	me := summonLabel(obj, own)
	hit := "m205(" + me + ",s:CS_jh_myjf01_npc,b)"
	for name, pl := range map[string]*Player{"a": f.a, "b": f.b, "c": f.c} {
		joined := strings.Join(f.take(pl), " | ")
		if !strings.Contains(joined, hit) {
			t.Errorf("%s 应收到攻方是分身的 m205：%s", name, joined)
		}
		if strings.Contains(joined, "m205(a,s:CS_jh_myjf01_npc") {
			t.Errorf("%s：分身那一击的 m205 攻方不该是主人：%s", name, joined)
		}
		if name != "b" && !strings.Contains(joined, "m18(b,s:hurt_half,i:0,"+me+")") {
			t.Errorf("%s：受击动作 m18 的来源位应是分身：%s", name, joined)
		}
		if name == "a" && (!strings.Contains(joined, "m24(a,i:10,i:") || !strings.Contains(joined, "a:FP=")) {
			t.Errorf("a：分身的命中照记主人的连击与战意：%s", joined)
		}
		if name == "b" && !strings.Contains(joined, "b:rec114[0.1]=T") {
			t.Errorf("b：受击者的还击关系记的是主人：%s", joined)
		}
	}
}

// TestSummonMasterLeaves 主人离场 / 下线（releasePlayerDummies）：分身随他名下的对象一并注销——别人也
// 看得见它，0x0E 照发；在途的招不再出、各拍不落（就算主人几秒后回到同一场景），到点不再注销一次。
func TestSummonMasterLeaves(t *testing.T) {
	f := newSummonFixture(t)
	f.setHP(f.b, 5000, 5000)
	f.castAt(f.a, "CS_jh_myjf01", f.b)
	obj, own, _, _, ok := summonBuilt(t, f, f.b, "NPC_myjf")
	if !ok {
		t.Fatalf("b 应收到分身建档帧：%v", f.take(f.b))
	}
	f.drain()
	f.creep(1300 * time.Millisecond) // 分身 1.0s 已起手；主招那一击已落，分身第一拍（1.5s）未到
	hp0, _, _ := f.hp(f.b)
	f.s.releasePlayerDummies(f.a)
	for _, pl := range []*Player{f.a, f.b, f.c} {
		if !summonGone(f, pl, obj, own) {
			t.Errorf("主人离场，看得见分身的人都应收到它的 0x0E：%v", f.take(pl))
		}
	}
	f.drain()
	f.creep(5 * time.Second)
	if hp, _, _ := f.hp(f.b); hp != hp0 {
		t.Errorf("分身随主人注销后不该再挨打：%d → %d", hp0, hp)
	}
	for _, pl := range []*Player{f.a, f.b, f.c} {
		for _, line := range f.take(pl) {
			if strings.Contains(line, summonLabel(obj, own)) {
				t.Errorf("分身注销后不该再有它的帧：%s", line)
			}
		}
	}
	if f.s.releaseDynamic(obj, true) {
		t.Error("分身已随主人注销，到点不该再注销一次")
	}
}

// TestSummonMasterOffline 主人下了线：在途的各拍不落；分身到点照常离场（别人看得见它）。
func TestSummonMasterOffline(t *testing.T) {
	f := newSummonFixture(t)
	f.setHP(f.b, 5000, 5000)
	f.castAt(f.a, "CS_jh_myjf01", f.b)
	obj, own, _, _, ok := summonBuilt(t, f, f.b, "NPC_myjf")
	if !ok {
		t.Fatalf("b 应收到分身建档帧：%v", f.take(f.b))
	}
	f.drain()
	f.creep(1300 * time.Millisecond) // 主招那一击已落，分身第一拍（1.5s）未到
	hp0, _, _ := f.hp(f.b)
	f.a.State = PlOffline
	f.creep(5 * time.Second)
	if hp, _, _ := f.hp(f.b); hp != hp0 {
		t.Errorf("主人下线后分身不该再挨拍打人：%d → %d", hp0, hp)
	}
	if !summonGone(f, f.b, obj, own) {
		t.Errorf("分身到点应离场：%v", f.take(f.b))
	}
}

// TestSummonMainClean 主招自己那一击不带分身的那些效果（2026-12-20 用户裁决「主招的要去掉」；08 的「1 秒僵直」
// 2026-12-21 同口径）：仓内完整的命中控制表与触发表里，CS_jh_myjf01 / CS_jh_myjf02 / CS_jh_myjf08 没有受控行、
// 01 没有叠疏影的行、08 不挂「僵直」buff；分身的 _npc 招有。夹具缺省只装手维护的受控表、触发表是空目录，
// 这里都换成完整的。
func TestSummonMainClean(t *testing.T) {
	f := newSummonFixture(t)
	fullHitEffects(t)
	fullTriggers(t)
	for _, skill := range []string{"CS_jh_myjf01", "CS_jh_myjf02", "CS_jh_myjf08"} {
		if control := f.s.controlAt(skill, 1, hitBeat{1, 1}, nil); control != nil {
			t.Errorf("主招 %s 自己那一击不该带受控：%+v", skill, control)
		}
	}
	if rows := f.s.triggers().For("CS_jh_myjf01", 1, bufftrigger.EventHit); len(rows) != 0 {
		t.Errorf("主招 CS_jh_myjf01 自己那一击不该叠疏影：%+v", rows)
	}
	if rows := f.s.triggers().For("CS_jh_myjf08", 1, bufftrigger.EventHit); len(rows) != 0 {
		t.Errorf("主招 CS_jh_myjf08 自己那一击不该挂「僵直」buff：%+v", rows)
	}
	for skill, kind := range map[string]string{"CS_jh_myjf02_npc": "launch", "CS_jh_myjf04_npc": "knockdown",
		"CS_jh_myjf08_npc": "stun"} {
		control := f.s.controlAt(skill, 1, hitBeat{1, 1}, nil)
		if control == nil || len(control.effects) == 0 || control.effects[0].Kind != kind {
			t.Errorf("分身的 %s 应带%s：%+v", skill, kind, control)
		}
	}
	// 08：每一斩 1 秒僵直，载体是这一族自带的 buf_CS_jh_myjf08（生命期 1000）。
	if control := f.s.controlAt("CS_jh_myjf08_npc", 1, hitBeat{1, 5}, nil); control == nil || len(control.effects) == 0 ||
		control.effects[0].DurMS != 1000 || control.effects[0].Buff != "buf_CS_jh_myjf08" {
		t.Errorf("分身的 CS_jh_myjf08_npc 每一斩应带 1 秒僵直（载体 buf_CS_jh_myjf08）：%+v", control)
	}
	if rows := f.s.triggers().For("CS_jh_myjf01_npc", 1, bufftrigger.EventHit); len(rows) != 1 || rows[0].Add != "buf_CS_jh_myjf01_02" {
		t.Errorf("分身的 CS_jh_myjf01_npc 每次命中应叠疏影：%+v", rows)
	}
}

// TestSummonNotTargetable 分身登记在主人名下，会出现在主人范围技的索敌范围里（本人生成的运行时对象）；
// 模板是 CommonNpc（非战斗类）、CantBeAttack=1——索敌按不可攻击滤掉，主人的招打不到自己的分身。
func TestSummonNotTargetable(t *testing.T) {
	f := newSummonFixture(t)
	f.castAt(f.a, "CS_jh_myjf01", f.b)
	obj, _, pos, _, ok := summonBuilt(t, f, f.a, "NPC_myjf")
	if !ok {
		t.Fatalf("a 应收到分身建档帧：%v", f.take(f.a))
	}
	def, err := f.s.combatLua().skills.Definition("CS_jh_myjf01_npc", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range f.s.skillTargetsLimit(f.a, def, skillCast{}, -1,
		[4]float64{float64(pos[0]), float64(pos[1]), float64(pos[2]), float64(pos[3])}) {
		if target.spawn.ObjectID == obj {
			t.Fatalf("主人的范围技不该索到自己的分身 %X", obj)
		}
	}
}
