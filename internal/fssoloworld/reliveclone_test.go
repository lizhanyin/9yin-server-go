package fssoloworld

// reliveclone_test.go 禁地本内复活（活动玩法设计书 §6.1；官服 新号记录4 §3.3）：
// 副本实例里点就近疗伤（m290 [2]）改按禁地疗伤（应答 8）原地起、不换场景，
// m154 [本人,8] 之后一条 m187 过场；九转通冥丸（m290 [11]）背包缺药不受理，
// 有药读条 5 秒后起身扣药、多发一条服药提示（在 m154 之前）。夹具沿用
// relive_test.go 的 pvpFixture / useReliveData / reliveMsg。

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/relivedata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// cloneReliveRules 禁地本内复活的两节（官服 relive.ini [CloneDieRelive] §3.5；
// NearRelive 也放进表里——改道丢了的话就会按它的 25% 起身并传去复活点）。
const cloneReliveRules = "[NearRelive]\nHPRate=25\nMPRate=10\nNeedTime=5\n" +
	"[CloneDieRelive]\nHPRate=50\nMPRate=10\nNeedTime=5\nNeedItem=relive_clone_001,1\n"

// pillRow 背包道具页的一叠九转通冥丸。
func pillRow(slot, amount int) rolestate.BagItem {
	return rolestate.BagItem{Slot: slot, ConfigID: "relive_clone_001", ItemType: 9,
		Amount: amount, ViewID: 1, Seq: int64(slot), UID: fmt.Sprintf("u%d", slot)}
}

// riseFrom 起身簇从哪一帧起（读条的那 5 秒里攻方脱战的收尾帧也可能在这条
// 线路上：从起身第一帧 Dead=0 起比，TestReliveNearReviveTravels 同款）。
func riseFrom(got []string) ([]string, int) {
	for i, frame := range got {
		if frame == "b:Dead=0" {
			return got[i:], i
		}
	}
	return nil, -1
}

// TestReliveCloneHealRedirectsNearRequest 副本实例里 m290 [2]：改按 8 处理——
// 读条 5 秒（CloneDieRelive NeedTime）后按它回 50% 血 10% 蓝、应答类型是 8
// （不是请求的原号 2）、m187 过场在起身簇之后；原地起、不换场景（没有 0x1F
// 与切场景帧），副本实例还在。
func TestReliveCloneHealRedirectsNearRequest(t *testing.T) {
	f := newPvpFixture(t)
	useReliveData(t, relivedata.Parse([]byte(cloneReliveRules), nil, nil), "born01", 17)
	f.b.roleState.Resource = "born01"
	f.b.cloneInst = &cloneInstance{} // 人在副本实例里
	f.shock()
	before := f.b.roleState.Position
	f.drain()
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveNear), reliveInt(0)))
	pvpCheck(t, "b", f.take(f.b), "m25(i:5000)") // 读条期间还没起身
	f.pump(4 * time.Second)
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("读条没到不该起身：%d", down)
	}
	f.take(f.b)
	f.pump(time.Second)
	maxMP := playerMaxMP(f.b)
	got := f.take(f.b)
	rise, i := riseFrom(got)
	if i < 0 {
		t.Fatalf("读条到点该起身：%s", strings.Join(got, " | "))
	}
	pvpCheck(t, "b", rise,
		"b:Dead=0", "b:LogicState=0", "b:HitHPRatio=100", "b:HitHP=1000", "b:HPRatio=50", "b:HP=500",
		fmt.Sprintf("b:MPRatio=%d", mpRatio(maxMP*10/100, maxMP)), fmt.Sprintf("b:MP=%d", maxMP*10/100),
		"m1(i:1,s:8603)", "m154(b,i:8)", "m187(b)")
	if got := f.b.roleState.Position; got != before {
		t.Fatalf("禁地疗伤该原地起：%v（要 %v）", got, before)
	}
	if f.b.cloneInst == nil {
		t.Fatal("禁地疗伤不该动副本实例")
	}
	if got := f.joined(f.b) + f.joined(f.c); strings.Contains(got, "loc(") || strings.Contains(got, "op0C") {
		t.Fatalf("本内复活不该换场景：%s", got)
	}
}

// TestReliveClonePillNeedsItem 九转通冥丸（m290 [11]）：背包缺药不受理（没有
// 读条、没有帧，人还躺着）；有药受理（读条 5 秒）→ 起身时扣药（扣件帧在起身
// 簇之前）、按 CloneDieRelive 回 50% 血 10% 蓝、「疗伤成功」之后多一条服药提
// 示（官服在 m154 之前）、m154 [本人,11] → m187 过场。
func TestReliveClonePillNeedsItem(t *testing.T) {
	f := newPvpFixture(t)
	useReliveData(t, relivedata.Parse([]byte(cloneReliveRules), nil, nil), "", 17)
	f.shock()
	f.drain()
	// 不在副本实例里：8 / 11 是本内复活，在野外发它等于免费的原地疗伤——两个都不受理。
	for _, kind := range []int32{reliveCloneHeal, reliveClonePill} {
		f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(kind), reliveInt(0)))
	}
	if got := f.joined(f.b); got != "" || playerDownState(f.b) != logicDied {
		t.Fatalf("野外不该受理本内复活：%s 倒地 %d", got, playerDownState(f.b))
	}
	f.b.cloneInst = &cloneInstance{} // 人在副本实例里
	// 背包没有九转通冥丸：不受理，只留痕。
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveClonePill), reliveInt(0)))
	if got := f.joined(f.b); got != "" || playerDownState(f.b) != logicDied {
		t.Fatalf("缺药不该受理：%s 倒地 %d", got, playerDownState(f.b))
	}
	// 背包里有一颗：受理（先给读条）。
	f.b.roleState.BagItems = []rolestate.BagItem{pillRow(1, 1)}
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveClonePill), reliveInt(0)))
	pvpCheck(t, "b", f.take(f.b), "m25(i:5000)")
	f.pump(4 * time.Second)
	f.take(f.b)
	f.pump(time.Second)
	maxMP := playerMaxMP(f.b)
	got := f.take(f.b)
	rise, i := riseFrom(got)
	if i < 0 {
		t.Fatalf("读条到点该起身：%s", strings.Join(got, " | "))
	}
	// 扣件的删行对（0x19 + 镜像 0x19）在起身簇之前。
	if i < 2 || got[i-2] != "op19" || got[i-1] != "op19" {
		t.Fatalf("起身扣药该先发删行对（0x19×2）：%s", strings.Join(got, " | "))
	}
	pvpCheck(t, "b", rise,
		"b:Dead=0", "b:LogicState=0", "b:HitHPRatio=100", "b:HitHP=1000", "b:HPRatio=50", "b:HP=500",
		fmt.Sprintf("b:MPRatio=%d", mpRatio(maxMP*10/100, maxMP)), fmt.Sprintf("b:MP=%d", maxMP*10/100),
		"m1(i:1,s:8603)", "m1(i:1,s:ui_clonedie_recovery_1)", "m154(b,i:11)", "m187(b)")
	if got := bagTotal(&f.b.roleState, "relive_clone_001"); got != 0 {
		t.Fatalf("起身后该扣掉那颗九转通冥丸：剩 %d", got)
	}
	// 读条期间药没了：到点扣不到药不起身（人还躺着；读条的这 5 秒里攻方脱战
	// 的对端帧也会在这条线路上，只看有没有起身与扣药的帧）。
	f.shock()
	f.drain()
	f.b.roleState.BagItems = []rolestate.BagItem{pillRow(1, 1)}
	f.s.dispatchCustom(f.b, reliveMsg(reliveInt(290), reliveInt(reliveClonePill), reliveInt(0)))
	pvpCheck(t, "b", f.take(f.b), "m25(i:5000)")
	f.b.roleState.BagItems = nil
	f.pump(5 * time.Second)
	line := f.joined(f.b)
	for _, part := range []string{"b:Dead=0", "op19", "m1(", "m154(b,i:11)", "m187(b)"} {
		if strings.Contains(line, part) {
			t.Fatalf("读条期间药没了不该起身（缺 %q）：%s", part, line)
		}
	}
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("读条期间药没了不该起身：倒地 %d", down)
	}
}
