package fssoloworld

// bufftrigger_ext_test.go 触发引擎的扩展面（bufftrigger_ext.go，v1.8）：条件词、三种作用对象、动作列
// 与七个新事件。夹具同 bufftrigger_test.go（pvpFixture；行都由 withTriggers 现铺）。可观察量：内力
// （MP 列）、身上的状态（Add / Remove / Stacks）、受控在身（Ctrl）。

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// stacksOn 给 pl 身上直接放一个叠层 buff（层数 / 上限；1 分钟）。
func stacksOn(f *pvpFixture, pl *Player, id string, stacks, overlay int) {
	st := &pl.combat
	st.mu.Lock()
	f.s.ensureLiveLocked(st, pl)
	st.live.buffs = append(st.live.buffs, combatBuff{id: id, level: 1, stacks: stacks, overlay: overlay,
		expireAt: combatNow().Add(time.Minute)})
	st.mu.Unlock()
}

// control 给 victim 落一处受控（直接走引擎 applyControl；施放者算 a）。
func (f *pvpFixture) control(victim *Player, kind string, ms int) {
	sink := f.s.sinkFor(victim)
	f.s.applyControl(sink, playerVictim(victim), kind, playerHandle(f.a), f.a.roleState.Position, playerValue(f.a), ms)
	sink.flush()
}

// hasControl victim 身上有没有这一种受控在身（走战斗体读面）。
func (f *pvpFixture) hasControl(victim *Player, kind string) bool {
	c := f.s.combatantOf(playerHandle(victim))
	return c != nil && c.has(kind)
}

// mpReady 把 pl 的内力设成 20（上限 1000），回的内力才看得出变化。
func (f *pvpFixture) mpReady(pl *Player) {
	f.setMPBase(pl, 1000)
	f.setMP(pl, 20)
}

// moveUpload 一条 m15 位移上报的值表（[号, 移动号, 态, x, y, z, tx, tz, 速度, 时钟]）。
func moveUpload(id, state int32, pos [4]float64) []entergen.CustomInboundValue {
	return []entergen.CustomInboundValue{
		{Type: 2, Int32: 15}, {Type: 2, Int32: id}, {Type: 2, Int32: state},
		{Type: 4, Float32: float32(pos[0])}, {Type: 4, Float32: float32(pos[1])}, {Type: 4, Float32: float32(pos[2])},
		{Type: 4, Float32: float32(pos[0] + 1)}, {Type: 4, Float32: float32(pos[2])}, {Type: 4, Float32: 5}, {Type: 2, Int32: 0},
	}
}

// hitCondDelta 攻方挂一行「打中时（Cond）回 7 内力」，a 打 b 一招（两拍），返回 a 的内力变化
// （两拍都成立是 14）。
func hitCondDelta(t *testing.T, cond string, setup, teardown func(f *pvpFixture)) int {
	t.Helper()
	f := newPvpFixture(t)
	withTriggers(t, fmt.Sprintf(`<Property ID="%s" Event="hit" Cond="%s" MP="7"/>`, basicAttack,
		strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(cond)))
	f.jianghu(f.a)
	f.mpReady(f.a)
	if setup != nil {
		setup(f)
	}
	before := f.mp(f.a)
	f.strike()
	if teardown != nil {
		teardown(f)
	}
	return f.mp(f.a) - before
}

func TestTriggerExtConds(t *testing.T) {
	carrierA := func(f *pvpFixture) { carrierOn(f, f.a, trigCDState, 1) }
	carrierB := func(f *pvpFixture) { carrierOn(f, f.b, trigCDState, 1) }
	oneA := func(f *pvpFixture) { stacksOn(f, f.a, trigFollow, 1, 3) }
	twoA := func(f *pvpFixture) { stacksOn(f, f.a, trigFollow, 2, 3) }
	oneB := func(f *pvpFixture) { stacksOn(f, f.b, trigFollow, 1, 3) }
	twoB := func(f *pvpFixture) { stacksOn(f, f.b, trigFollow, 2, 3) }
	cases := []struct {
		name, cond      string
		setup, teardown func(f *pvpFixture)
		want            int
	}{
		{"身上没有这个状态", "nbuff:buf_absent", nil, nil, 14},
		{"身上有就不成立", "nbuff:" + trigCDState, carrierA, nil, 0},
		{"对方没有", "ntbuff:buf_absent", nil, nil, 14},
		{"对方有就不成立", "ntbuff:" + trigCDState, carrierB, nil, 0},
		{"一层不到两层", "buffn:" + trigFollow + ":2", oneA, nil, 0},
		{"两层够", "buffn:" + trigFollow + ":2", twoA, nil, 14},
		{"对方一层不到", "tbuffn:" + trigFollow + ":2", oneB, nil, 0},
		{"对方两层够", "tbuffn:" + trigFollow + ":2", twoB, nil, 14},
		{"在对方背后", "back", func(f *pvpFixture) { f.b.roleState.Position[3] = math.Pi / 2 }, nil, 14},
		{"正侧 90° 不算背后", "back", nil, nil, 0},
		{"对方定身中", "tctrl:root", func(f *pvpFixture) { f.control(f.b, "root", 10000) }, nil, 14},
		{"对方没受控", "tctrl:root", nil, nil, 0},
		{"对方不可招架", "tnoparry", func(f *pvpFixture) { f.control(f.b, "noparry", 10000) }, nil, 14},
		{"对方只是定身、能招架", "tnoparry", func(f *pvpFixture) { f.control(f.b, "root", 10000) }, nil, 0},
		{"对方是男性", "tmale", nil, nil, 14},
		{"对方是女性", "tmale", func(f *pvpFixture) { f.b.roleState.Sex = 2 }, nil, 0},
		{"打玩家不是 NPC", "npc", nil, nil, 0},
		{"第一击", "firsthit", nil, nil, 7},
		{"最后一击", "lasthit", nil, nil, 7},
		{"禁地里", "clone", func(f *pvpFixture) { f.a.cloneInst = &cloneInstance{} },
			func(f *pvpFixture) { f.a.cloneInst = nil }, 14},
		{"不在禁地", "clone", nil, nil, 0},
	}
	for _, c := range cases {
		if got := hitCondDelta(t, c.cond, c.setup, c.teardown); got != c.want {
			t.Errorf("%s（%s）：内力应 %+d，实得 %+d", c.name, c.cond, c.want, got)
		}
	}

	// 对方血量：hit 事件是掉血之后才判的，边界改在 cast 上验（出手之前、只判一次）；对手方＝出招
	// 选中的玩家（v1.8 之前 cast 只带 NPC）。
	for _, c := range []struct {
		hp   int
		cond string
		want int
	}{{400, "thp<50", 7}, {500, "thp<50", 0}, {600, "thp>50", 7}, {500, "thp>50", 7}} {
		f := newPvpFixture(t)
		withTriggers(t, fmt.Sprintf(`<Property ID="%s" Event="cast" Cond="%s" MP="7"/>`, basicAttack,
			strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(c.cond)))
		f.jianghu(f.a)
		f.mpReady(f.a)
		f.setHP(f.b, c.hp, 1000)
		f.cast(f.a, basicAttack, f.b)
		if got := f.mp(f.a) - 20; got != c.want {
			t.Errorf("对方血 %d/1000、%s：内力应 %+d，实得 %+d", c.hp, c.cond, c.want, got)
		}
	}
	// 出招事件的对手方＝出招时选中的、当前模式打得着的玩家：和平模式下范围技点了人也不带（单体技受理时
	// 就被攻击门拦了）。
	for _, c := range []struct {
		name string
		set  func(f *pvpFixture)
		want bool
	}{{"江湖", func(f *pvpFixture) { f.jianghu(f.a) }, true}, {"和平", func(f *pvpFixture) { f.peace(f.a) }, false}} {
		f := newPvpFixture(t)
		withTriggers(t, `<Property ID="`+areaSkill+`" Event="cast" Target="victim" Add="`+trigFollow+`"/>`)
		c.set(f)
		f.cast(f.a, areaSkill, f.b)
		if got := f.s.buffOn(playerHandle(f.b), trigFollow); got != c.want {
			t.Errorf("%s模式下出招选中 b：对手方该不该带＝%t，实得 b 身上有状态＝%t", c.name, c.want, got)
		}
	}

	// 第一击 / 最后一击只在打到那一下才有：出招事件上不成立。
	for _, cond := range []string{"firsthit", "lasthit"} {
		f := newPvpFixture(t)
		withTriggers(t, fmt.Sprintf(`<Property ID="%s" Event="cast" Cond="%s" MP="7"/>`, basicAttack, cond))
		f.jianghu(f.a)
		f.mpReady(f.a)
		f.cast(f.a, basicAttack, f.b)
		if got := f.mp(f.a); got != 20 {
			t.Errorf("出招事件上 %s 不该成立: %d", cond, got)
		}
	}

	// 打怪那条链：对手方是 NPC。tmale 对 NPC 不成立（性别只跟玩家的建号性别），两拍只该回 npc 那一行的。
	f := newCombatFixture(t, 1, nil)
	withTriggers(t, `
  <Property ID="`+basicAttack+`" Event="hit" Cond="npc" MP="7"/>
  <Property ID="`+basicAttack+`" Event="hit" Cond="tmale" MP="7"/>`)
	f.pl.roleState.MP = 100
	f.s.markPanelSynced(f.pl)
	setMPTo(f.s, f.pl, 20)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(2 * time.Second)
	if got := mpOf(f.s, f.pl); got != 34 {
		t.Fatalf("打中怪两拍：npc 条件应各回 7 内力、tmale 对 NPC 不该再回: %d", got)
	}
}

// recast：「再次施展」＝上一招也是这一招（不限时间）。cast 事件在受理之后发，这时上一招已经是这一招的
// 前一招。
func TestTriggerExtRecast(t *testing.T) {
	f := newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" Cond="recast" MP="7"/>`)
	f.jianghu(f.a)
	f.mpReady(f.a)
	f.strike()
	if got := f.mp(f.a); got != 20 {
		t.Fatalf("第一招没有「再次」: %d", got)
	}
	f.strikeAgain()
	if got := f.mp(f.a); got != 27 {
		t.Fatalf("接着再出同一招应触发一次: %d", got)
	}
}

func TestTriggerExtMiss(t *testing.T) {
	f := newPvpFixture(t)
	withTriggers(t, `
  <Property ID="zs_normal_00" Event="miss" MP="7"/>
  <Property ID="zs_normal_00" Event="hit" MP="5"/>`)
	f.jianghu(f.a)
	f.mpReady(f.a)
	roll := combatRoll
	t.Cleanup(func() { combatRoll = roll })
	combatRoll = func() float64 { return 0 } // 闪避
	f.strike()
	if got := f.mp(f.a); got != 20+14 {
		t.Fatalf("两拍都被闪开：miss 各回 7（hit 行不发）: %d", got)
	}
}

func TestTriggerExtFinish(t *testing.T) {
	f := newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="finish" MP="7"/>`)
	f.jianghu(f.a)
	f.mpReady(f.a)
	f.strike()
	f.pump(3 * time.Second)
	if got := f.mp(f.a); got != 27 {
		t.Fatalf("自然收招应触发一次: %d", got)
	}
}

// break 落在被打断的人身上（招式自己的行＋身上内功的行），带被打断的那一招；击晕不位移：knock 不发；
// 被打断的招不算收招：finish 不发。
func TestTriggerExtBreak(t *testing.T) {
	f := newPvpFixture(t)
	withTriggers(t, `
  <Property ID="zs_normal_00" Event="break" MP="7"/>
  <Property ID="zs_normal_00" Event="knock" MP="9"/>
  <Property ID="zs_normal_00" Event="finish" MP="11"/>
  <Property ID="buf_ng_test" Event="break" MP="13"/>`)
	f.jianghu(f.b)
	neigongOn(f.b, "buf_ng_test", 1)
	f.mpReady(f.b)
	f.cast(f.b, basicAttack, f.a) // b 出招到一半
	f.control(f.b, "stun", 500)
	f.drain()
	f.pump(3 * time.Second)
	if got := f.mp(f.b); got != 20+7+13 {
		t.Fatalf("被打断：break 两行各回一次，knock / finish 不发: %d", got)
	}
}

// knock：被击退 / 击倒都发；原地受控（击晕）不发。事件落在受击者身上。人没在出招，击晕也不发 break。
func TestTriggerExtKnock(t *testing.T) {
	for _, c := range []struct {
		kind string
		want int
	}{
		{"push", 29}, {"knockdown", 29}, {"stun", 20},
	} {
		f := newPvpFixture(t)
		withTriggers(t, `
  <Property ID="buf_ng_test" Event="knock" MP="9"/>
  <Property ID="buf_ng_test" Event="break" MP="5"/>`)
		neigongOn(f.b, "buf_ng_test", 1)
		f.mpReady(f.b)
		f.control(f.b, c.kind, 300)
		f.drain()
		f.pump(time.Second)
		if got := f.mp(f.b); got != c.want {
			t.Errorf("%s：knock 行的内力应 %d，实得 %d", c.kind, c.want, got)
		}
	}
}

// qinggong：离地那一刻一次（起跳 / 轻功起飞），连着的腾空上报不再发；落地后再起跳又一次。
func TestTriggerExtQingGong(t *testing.T) {
	f := newPvpFixture(t)
	withTriggers(t, `<Property ID="buf_ng_test" Event="qinggong" MP="7"/>`)
	neigongOn(f.a, "buf_ng_test", 1)
	f.mpReady(f.a)
	pos := f.a.roleState.Position
	f.s.notePlayerMove(f.a, moveUpload(1, moveStateTakeoff, pos), pos)
	f.s.notePlayerMove(f.a, moveUpload(2, moveStateAir, pos), pos)
	if got := f.mp(f.a); got != 27 {
		t.Fatalf("离地那一刻应只发一次: %d", got)
	}
	f.s.notePlayerStop(f.a, pos)
	f.s.notePlayerMove(f.a, moveUpload(3, moveStateTakeoff, pos), pos)
	if got := f.mp(f.a); got != 34 {
		t.Fatalf("落地后再起跳应再发一次: %d", got)
	}
}

// expire：载体自然到期才发（被摘的不算），行挂在到期的那个状态上，Target=caster 是施加它的人。
// stack：层数真涨了才发，叠满后只刷新到期的不发。
func TestTriggerExtExpireAndStack(t *testing.T) {
	f := newPvpFixture(t)
	withTriggers(t, `
  <Property ID="`+trigFollow+`" Event="expire" MP="7"/>
  <Property ID="`+trigFollow+`" Event="expire" Target="caster" Add="`+trigCDState+`"/>
  <Property ID="`+trigFollow+`" Event="stack" Cond="buffn:`+trigFollow+`:3" MP="9"/>`)
	f.jianghu(f.a)
	f.mpReady(f.a)
	a, b := playerHandle(f.a), playerHandle(f.b)
	sink := f.s.sinkFor(f.a)
	mount := func() {
		f.s.grantFollowUpBuffFor(sink, a, trigFollow, 1, b, 1000, 3)
		sink.flush()
	}
	mount()
	f.pump(500 * time.Millisecond)
	if got := f.mp(f.a); got != 20 {
		t.Fatalf("到期之前不发: %d", got)
	}
	f.pump(600 * time.Millisecond)
	if got := f.mp(f.a); got != 27 {
		t.Fatalf("自然到期应触发: %d", got)
	}
	if !f.s.buffOn(b, trigCDState) {
		t.Fatalf("expire 行 Target=caster：应挂在施加者 b 身上，b 身上是 %q", f.buffsTextOf(f.b))
	}
	// 被摘的不算到期。
	f.setMP(f.a, 20)
	mount()
	f.s.takeBuff(sink, a, trigFollow)
	sink.flush()
	f.pump(1500 * time.Millisecond)
	if got := f.mp(f.a); got != 20 {
		t.Fatalf("被摘掉的不发 expire: %d", got)
	}
	// stack：1 → 2（未到 3 层）、→ 3（到 3 层，触发）、→ 3（叠满只刷新，不发）。
	f.setMP(f.a, 20)
	mount()
	if got := f.mp(f.a); got != 20 {
		t.Fatalf("首挂不算叠层: %d", got)
	}
	mount()
	if got := f.mp(f.a); got != 20 {
		t.Fatalf("叠到 2 层、不到 3 层: %d", got)
	}
	mount()
	if got := f.mp(f.a); got != 29 {
		t.Fatalf("叠到 3 层应触发: %d", got)
	}
	mount()
	if got := f.mp(f.a); got != 29 {
		t.Fatalf("叠满后只刷新到期，不算叠层: %d", got)
	}
	if got := f.buffsTextOf(f.a); !strings.Contains(got, trigFollow+",1s×3/3") {
		t.Fatalf("应是 3/3 层: %q", got)
	}
}

// 嵌在触发的动作里的事件（行挂的 buff 当场叠层）排到这一轮发完了再发。
func TestTriggerExtStackQueuedInsideTrigger(t *testing.T) {
	f := newPvpFixture(t)
	withTriggers(t, `
  <Property ID="zs_normal_00" Event="cast" Add="`+trigFollow+`" Overlay="3"/>
  <Property ID="zs_normal_00" Event="cast" Cond="buff:`+trigFollow+`" Add="`+trigFollow+`" Overlay="3"/>
  <Property ID="`+trigFollow+`" Event="stack" MP="7"/>`)
	f.jianghu(f.a)
	f.mpReady(f.a)
	f.cast(f.a, basicAttack, f.b)
	if got := f.mp(f.a); got != 27 {
		t.Fatalf("触发的动作里叠的那一层：排到后面发，应 +7: %d", got)
	}
	if got := f.buffsTextOf(f.a); !strings.Contains(got, trigFollow+",10s×2/3") {
		t.Fatalf("应是 2/3 层: %q", got)
	}
}

func TestTriggerExtTargets(t *testing.T) {
	// enemies:R：自己 R 米内的敌对目标（过得了攻击门的玩家＋打得着的 NPC）各一份。
	f := newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Target="enemies:5" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	f.strike()
	if !f.s.buffOn(playerHandle(f.b), trigFollow) {
		t.Fatalf("1 米内的 b 应挂上: %q", f.buffsTextOf(f.b))
	}
	if f.s.buffOn(playerHandle(f.c), trigFollow) {
		t.Fatalf("30 米外的 c 不该挂: %q", f.buffsTextOf(f.c))
	}
	f.c.roleState.Position = [4]float64{106, 5, 200, 0}
	f.strikeAgain()
	if f.s.buffOn(playerHandle(f.c), trigFollow) {
		t.Fatalf("6 米外的 c 不该挂（半径 5）: %q", f.buffsTextOf(f.c))
	}
	f.c.roleState.Position = [4]float64{103, 5, 200, 0}
	f.strikeAgain()
	if !f.s.buffOn(playerHandle(f.c), trigFollow) {
		t.Fatalf("走进 5 米的 c 应挂上: %q", f.buffsTextOf(f.c))
	}
	// 没过攻击门的不是敌对目标：和平模式打不了人。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Target="enemies:5" Add="`+trigFollow+`"/>`)
	f.peace(f.a)
	f.strike()
	if f.s.buffOn(playerHandle(f.b), trigFollow) {
		t.Fatalf("和平模式下没有敌对目标: %q", f.buffsTextOf(f.b))
	}
	// NPC 也算。
	cf := newCombatFixture(t, 1, nil)
	withTriggers(t, `<Property ID="`+basicAttack+`" Event="cast" Target="enemies:5" Add="`+trigFollow+`"/>`)
	cf.s.handleSkillCast(cf.pl, castMessage(basicAttack, 100, 5, 200, 1.571, cf.target(), 101, 5, 200))
	cf.take()
	if got := npcBuffsText(cf); !strings.Contains(got, trigFollow) {
		t.Fatalf("1 米内的怪应挂上: %q", got)
	}

	// allies:R：R 米内的队友，含自己；不是队友的不算。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" Target="allies:40" Add="`+trigFollow+`"/>`)
	team := &gameTeam{members: []*Player{f.a, f.c}}
	f.a.team, f.c.team = team, team
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	if !f.s.buffOn(playerHandle(f.a), trigFollow) || !f.s.buffOn(playerHandle(f.c), trigFollow) {
		t.Fatalf("队友各一份（含自己）: a=%q c=%q", f.buffsTextOf(f.a), f.buffsTextOf(f.c))
	}
	if f.s.buffOn(playerHandle(f.b), trigFollow) {
		t.Fatalf("不是队友的不给: %q", f.buffsTextOf(f.b))
	}
	// 各一份、自己只算一次（叠层的挂两份就是 2 层）。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" Target="allies:40" Add="`+trigFollow+`" Overlay="3"/>`)
	team = &gameTeam{members: []*Player{f.a, f.c}}
	f.a.team, f.c.team = team, team
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	if a, c := f.buffsTextOf(f.a), f.buffsTextOf(f.c); !strings.Contains(a, "×1/3") || !strings.Contains(c, "×1/3") {
		t.Fatalf("队友各一份、自己只算一次: a=%q c=%q", a, c)
	}
	// 队友在别的场景里、坐标重叠也不算（同 skillPlayerTargets：要同一个场景）；自己照挂。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" Target="allies:40" Add="`+trigFollow+`"/>`)
	team = &gameTeam{members: []*Player{f.a, f.c}}
	f.a.team, f.c.team = team, team
	f.c.npcMu.Lock()
	f.c.npcScene += "-elsewhere"
	f.c.npcMu.Unlock()
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	if f.s.buffOn(playerHandle(f.c), trigFollow) || !f.s.buffOn(playerHandle(f.a), trigFollow) {
		t.Fatalf("别的场景里的队友不算，自己照挂: a=%q c=%q", f.buffsTextOf(f.a), f.buffsTextOf(f.c))
	}
}

func TestTriggerExtActions(t *testing.T) {
	// Remove：摘对手方 / 自己身上的；carrier＝载体自己（一次性）。
	f := newPvpFixture(t)
	withTriggers(t, `
  <Property ID="zs_normal_00" Event="hit" Remove="`+trigCDState+`"/>
  <Property ID="`+trigCDState+`" Event="behit" Remove="carrier" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	carrierOn(f, f.a, trigCDState, 1)
	carrierOn(f, f.b, trigCDState, 1)
	f.strike()
	if f.s.buffOn(playerHandle(f.a), trigCDState) || f.s.buffOn(playerHandle(f.b), trigCDState) {
		t.Fatalf("两边身上的状态都该摘掉: a=%q b=%q", f.buffsTextOf(f.a), f.buffsTextOf(f.b))
	}
	if !f.s.buffOn(playerHandle(f.b), trigFollow) {
		t.Fatalf("同一行的 Add 照挂: %q", f.buffsTextOf(f.b))
	}

	// carrier＝载体自己，不看 Target（行是给对方挂东西的，摘的还是自己身上的载体）。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="`+trigCDState+`" Event="hit" Target="victim" Remove="carrier"/>`)
	f.jianghu(f.a)
	carrierOn(f, f.a, trigCDState, 1)
	carrierOn(f, f.b, trigCDState, 1)
	f.strike()
	if f.s.buffOn(playerHandle(f.a), trigCDState) || !f.s.buffOn(playerHandle(f.b), trigCDState) {
		t.Fatalf("摘的应是出招的人身上的载体: a=%q b=%q", f.buffsTextOf(f.a), f.buffsTextOf(f.b))
	}

	// Cost：不够这一行不触发（不扣到负）；够就先扣再做。
	cost := func(cost string, setup func(f *pvpFixture), wantMP, wantHP int, wantBuff bool) {
		f := newPvpFixture(t)
		withTriggers(t, fmt.Sprintf(`<Property ID="zs_normal_00" Event="hit" Cost="%s" Target="victim" Add="`+trigFollow+`"/>`, cost))
		f.jianghu(f.a)
		f.mpReady(f.a)
		if setup != nil {
			setup(f)
		}
		f.strike()
		hp, _, _ := f.hp(f.a)
		if f.mp(f.a) != wantMP || hp != wantHP || f.s.buffOn(playerHandle(f.b), trigFollow) != wantBuff {
			t.Errorf("Cost=%s：内力 %d（应 %d）、血 %d（应 %d）、对方身上 %t（应 %t）", cost, f.mp(f.a), wantMP, hp, wantHP,
				f.s.buffOn(playerHandle(f.b), trigFollow), wantBuff)
		}
	}
	cost("mp:20", func(f *pvpFixture) { f.setMP(f.a, 10) }, 10, 1000, false)
	cost("mp:20", nil, 0, 1000, true) // 两拍各扣 20
	cost("mp:20", func(f *pvpFixture) { f.setMP(f.a, 30) }, 10, 1000, true)
	cost("hp:100", func(f *pvpFixture) { f.setHP(f.a, 150, 1000) }, 20, 50, true)   // 第二拍扣了就没了：不发
	cost("hp:100", func(f *pvpFixture) { f.setHP(f.a, 100, 1000) }, 20, 100, false) // 扣血至少留 1 点
	cost(trigFollow+":2", func(f *pvpFixture) { stacksOn(f, f.a, trigFollow, 1, 3) }, 20, 1000, false)
	cost(trigFollow+":2", func(f *pvpFixture) { stacksOn(f, f.a, trigFollow, 3, 3) }, 20, 1000, true)
	cost(trigFollow+":all", func(f *pvpFixture) { stacksOn(f, f.a, trigFollow, 3, 3) }, 20, 1000, true)
	// 层数的消耗：3 层扣 2 剩 1；all 扣光、状态摘掉。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Cost="`+trigFollow+`:2" MP="1"/>`)
	f.jianghu(f.a)
	f.mpReady(f.a)
	stacksOn(f, f.a, trigFollow, 3, 3)
	f.strike()
	if got := f.buffsTextOf(f.a); !strings.Contains(got, "×1/3") {
		t.Fatalf("3 层扣 2 应剩 1 层: %q", got)
	}
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Cost="`+trigFollow+`:all" MP="1"/>`)
	f.jianghu(f.a)
	f.mpReady(f.a)
	stacksOn(f, f.a, trigFollow, 3, 3)
	f.strike()
	if f.s.buffOn(playerHandle(f.a), trigFollow) {
		t.Fatalf("all 应把状态扣光摘掉: %q", f.buffsTextOf(f.a))
	}

	// DelayMS：触发那一刻定，动作到点才做。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" DelayMS="600" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	if f.s.buffOn(playerHandle(f.a), trigFollow) {
		t.Fatalf("延时的行不该当场做: %q", f.buffsTextOf(f.a))
	}
	f.pump(600 * time.Millisecond)
	if !f.s.buffOn(playerHandle(f.a), trigFollow) {
		t.Fatalf("到点应做: %q", f.buffsTextOf(f.a))
	}
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" DelayMS="600" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	f.a.State = PlOffline
	f.pump(600 * time.Millisecond)
	if f.s.buffOn(playerHandle(f.a), trigFollow) {
		t.Fatalf("到点时人已离场就不做: %q", f.buffsTextOf(f.a))
	}
	f.a.State = PlOnline

	// Stacks：起始层数（数字 / like:另一个状态），上限照 Overlay。
	f = newPvpFixture(t)
	withTriggers(t, `
  <Property ID="zs_normal_00" Event="cast" Add="`+trigFollow+`" Overlay="3" Stacks="2"/>`)
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	if got := f.buffsTextOf(f.a); !strings.Contains(got, trigFollow+",10s×2/3") {
		t.Fatalf("起始 2 层: %q", got)
	}
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" Add="`+trigFollow+`" Overlay="3" Stacks="like:`+trigCDState+`"/>`)
	f.jianghu(f.a)
	stacksOn(f, f.a, trigCDState, 5, 5)
	f.cast(f.a, basicAttack, f.b)
	if got := f.buffsTextOf(f.a); !strings.Contains(got, trigFollow+",10s×3/3") {
		t.Fatalf("层数同另一个状态（5），上限 3: %q", got)
	}

	// Ctrl：按种类给对手方落一处受控（走命中受控的同一条路）；帧进本汇，排在本拍的命中帧之后。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Target="victim" Ctrl="root:800"/>`)
	f.jianghu(f.a)
	_, b, _ := f.strike()
	if !f.hasControl(f.b, "root") || f.hasControl(f.a, "root") {
		t.Fatalf("Ctrl 应落在对手方身上: b=%+v", f.s.combatantOf(playerHandle(f.b)))
	}
	hit, ctrl := -1, -1
	for i, l := range b {
		if hit < 0 && strings.HasPrefix(l, "m24(b,i:17,") {
			hit = i
		}
		if ctrl < 0 && strings.Contains(l, "b:CantMove=1") {
			ctrl = i
		}
	}
	if hit < 0 || ctrl < 0 || hit > ctrl {
		t.Fatalf("命中帧应排在受控帧之前: hit=%d ctrl=%d\n%s", hit, ctrl, strings.Join(b, "\n"))
	}

	// 没有落点的行不算触发（不扣消耗、不计数、不起冷却）：没选目标的出招，对手类的行没有落点；招式载体没有
	// 施加者，caster 的行也没有——带消耗的不扣。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="CS_wd_tjj03" Event="cast" Target="victim" Cost="`+trigCDState+`:1"/>`)
	stacksOn(f, f.a, trigCDState, 3, 5)
	f.jianghu(f.a)
	f.castSelf(f.a, sanHuan)
	if got := f.s.stacksOf(playerHandle(f.a), trigCDState); got != 3 {
		t.Fatalf("没选目标的出招：对手类的行没有落点，不算触发，层数不该扣: %d", got)
	}
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" Target="caster" Cost="`+trigCDState+`:1"/>`)
	stacksOn(f, f.a, trigCDState, 3, 5)
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	if got := f.s.stacksOf(playerHandle(f.a), trigCDState); got != 3 {
		t.Fatalf("招式载体没有施加者：caster 的行没有落点，层数不该扣: %d", got)
	}
	// 非伤害技的同名增益「出招即挂自身」的引擎能力：以自己为目标的招式、行挂自身——没有对手方也挂得上。
	// （产物里不给「落在自己身上那一拍引擎已挂」的那一类出这种行，见 TestTriggerNoCastRowForSelfLand。）
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="`+sanHuan+`" Event="cast" Target="self" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	f.castSelf(f.a, sanHuan)
	if !f.s.buffOn(playerHandle(f.a), trigFollow) {
		t.Fatalf("非伤害技出招即挂自身的状态应在出招时挂上: %+v", f.s.combatantOf(playerHandle(f.a)))
	}

	// 冷却 / 计次按整行记：同事件同对象、只差动作列的另一行（只写 Ctrl 的）不拖累回内力的那一行——
	// 回内力的那一行自己的 60 秒冷却只在第一拍发一次。
	f = newPvpFixture(t)
	withTriggers(t, `
  <Property ID="zs_normal_00" Event="hit" Ctrl="root:300" CDMS="60000"/>
  <Property ID="zs_normal_00" Event="hit" MP="7" CDMS="60000"/>`)
	f.jianghu(f.a)
	f.mpReady(f.a)
	f.strike()
	if got := f.mp(f.a); got != 27 {
		t.Fatalf("另一行的冷却不该挡住这一行（自己的冷却：第一拍回 7）: %d", got)
	}
}

// Arg：给兜底脚本的自由串，on_trigger 的第 10 个参数。
func TestTriggerExtArg(t *testing.T) {
	luaFixture(t, map[string]string{"bufftrigger/t1.lua": `function on_trigger(self, carrier, event, other, skill, dealt, parried, damage, damageType, arg)
	nx_custom(self, 777, nx_string("arg:" .. arg))
end
`})
	f := newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" Lua="bufftrigger/t1.lua" Arg="zs:cast:1"/>`)
	f.jianghu(f.a)
	a := f.cast(f.a, basicAttack, f.b) // cast 的帧在受理簇里就发完了
	if got := strings.Join(a, " | "); !strings.Contains(got, "m777(s:arg:zs:cast:1") {
		t.Fatalf("脚本应拿到 Arg:\n%s", got)
	}
}

// TestTriggerRuleRef c: / tc: 按条件号引用规则表（v1.14）：看自己 / 看对方、对方是 NPC，公式跟着能用；
// 求不了的号不成立。条件表现铺（INI 写法；ini/rule 下 XML 的补充见 internal/condrule 的测试）。
func TestTriggerRuleRef(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"share/rule/condition.ini": "[900001]\nType=2\nName=BufferContainer\nPara1=" + trigFollow + "\nmin=1\n" +
			"[900002]\nType=1\nName=HPRatio\nPara1=<>\nmin=50\n" +
			"[900003]\nType=8\nName=Origin_Completed\nPara1=7\nmin=1\n",
		"share/rule/condition_formula.ini": "[900010]\nFormula=900001|900003\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e, err := condrule.Load(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 求值器直接放进这台服的缓存（正路要数据根里有 share/rule/condition*.ini，夹具里没有）。
	useRules := func(s *Server) {
		s.trigger.mu.Lock()
		s.trigger.eval, s.trigger.evalTried = e, true
		s.trigger.mu.Unlock()
	}

	onA := func(f *pvpFixture) { carrierOn(f, f.a, trigFollow, 1) }
	onB := func(f *pvpFixture) { carrierOn(f, f.b, trigFollow, 1) }
	fullB := func(f *pvpFixture) { f.setHP(f.b, 1000, 1000) }
	lowB := func(f *pvpFixture) { f.setHP(f.b, 30, 100) }
	savedA := func(f *pvpFixture) {
		f.a.roleState.Buffs = []rolestate.ActiveBuff{{ConfigID: trigFollow, Level: 1}} // 只在存档行里：不算
	}
	for _, tc := range []struct {
		cond  string
		setup func(*pvpFixture)
		want  int
	}{
		{"c:900001", onA, 14},
		{"c:900001", savedA, 0},
		{"c:900001", nil, 0},
		{"tc:900001", onB, 14},
		{"tc:900001", onA, 0},
		{"tc:900002", fullB, 14},
		{"tc:900002", lowB, 0},
		{"c:900003", nil, 0},
		{"c:900010", onA, 14},
		{"c:900010", nil, 0},
		{"c:999999", nil, 0},
		{"unparried,c:900001", onA, 14},
	} {
		setup := func(f *pvpFixture) {
			useRules(f.s)
			if tc.setup != nil {
				tc.setup(f)
			}
		}
		if got := hitCondDelta(t, tc.cond, setup, nil); got != tc.want {
			t.Errorf("Cond=%q：内力变化 %d（应 %d）", tc.cond, got, tc.want)
		}
	}

	// 对方是 NPC：tc: 看它的在身状态（战斗在身列表）与血量；身份这类对 NPC 取不到，不成立。
	cf := newCombatFixture(t, 1, nil)
	useRules(cf.s)
	npc := triggerEvent{other: npcHandle(cf.monster)}
	npcOK := func(cond string) bool { return cf.s.triggerCondOK(cf.pl, bufftrigger.Trigger{Cond: cond}, npc) }
	if npcOK("tc:900001") || npcOK("c:900003") {
		t.Fatal("怪身上没有 trigFollow、身份位图对 NPC 取不到：都不该成立")
	}
	if !npcOK("tc:900002") {
		t.Fatal("怪满血：tc:900002 应成立")
	}
	cf.monster.mu.Lock()
	cf.monster.buffs = append(cf.monster.buffs, combatBuff{id: trigFollow, level: 2})
	cf.monster.hp = cf.monster.maxHPLocked() / 10
	cf.monster.mu.Unlock()
	if !npcOK("tc:900001") {
		t.Fatal("怪身上有 trigFollow：tc:900001 应成立")
	}
	if npcOK("tc:900002") {
		t.Fatal("怪剩一成血：tc:900002 不该成立")
	}

	// 只有 c: / tc: 算条件号：别的词、别的带参数的条件不算；去重、按表序。
	cat := withTriggers(t, `
  <Property ID="a" Event="hit" Cond="unparried,c:900001" MP="7"/>
  <Property ID="b" Event="hit" Cond="buff:buf_x,tc:900001,c:900010" MP="7"/>`)
	if got := triggerRuleIDs(cat); !reflect.DeepEqual(got, []string{"900001", "900010"}) {
		t.Fatalf("triggerRuleIDs = %v", got)
	}
}
