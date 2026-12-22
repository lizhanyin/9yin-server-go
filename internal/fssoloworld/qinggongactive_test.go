package fssoloworld

// qinggongactive_test.go 2026-12-21 / 12-22 轻功五项裁决的回归：心法按运行内功取舍（门派之间不叠、
// 江湖心法叠加）、基础动作的 ExistBuff 被动、EndBuff 只在服务端算属性、瞬时动作扣点（减消耗）、
// DropHeightAdd 折进 DropHeightPub。官服依据见 qingGongPacksOf / qgAirJumpSignals 的注释。

import (
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// qgActiveOverlay 在 qgHoldTables 上加：凌空踏虚 qinggong_4（Consume 14、ExistBuff=buf_DHadd_2rd
// 掉落高度 +4）、八步登空 QG_JH_04_001 减消耗 7、八步赶蝉 QG_T_005（EndBuff=buf_qg_wd_001
// 奔跑速度 +1.5、神行消耗减 1）、QG_T_006（同属神行，EndBuff=buf_qg_wd_002 奔跑速度 +0.7）。
var qgActiveOverlay = map[string]string{
	"share/skill/qinggong/qgdefine.ini": qgHoldTables["share/skill/qinggong/qgdefine.ini"] +
		"[qinggong_4]\nName=凌空踏虚\nType=4\nUseType=0\nConsume=14\nExistBufID=buf_DHadd_2rd\n",
	"share/skill/qinggong/qgskill.ini": qgHoldTables["share/skill/qinggong/qgskill.ini"] +
		"[QG_T_005]\nscript=QGSkill\nStaticData=8401\nItemType=1005\nQTypeID=5\nName=八步赶蝉\n" +
		"[QG_T_006]\nscript=QGSkill\nStaticData=8402\nItemType=1005\nQTypeID=5\nName=测试乙\n",
	"share/skill/qinggong/qgskillstatic.ini": qgHoldTables["share/skill/qinggong/qgskillstatic.ini"] +
		"[8401]\nMinVarPropNo=840101\nMaxVarPropNo=840101\nQingGongName=qinggong_8\nQingGongType=8\nEndBuff=buf_qg_wd_001\n" +
		"[8402]\nMinVarPropNo=840201\nMaxVarPropNo=840201\nQingGongName=qinggong_8\nQingGongType=8\nEndBuff=buf_qg_wd_002\n",
	"share/skill/qinggong/qgskillprop.ini": strings.Replace(qgHoldTables["share/skill/qinggong/qgskillprop.ini"],
		"[400101]\nLevel=1\n", "[400101]\nLevel=1\nConsumedec=7\n", 1) + "[840101]\nLevel=1\n@BuffModifyPackRec=51\n[840201]\nLevel=1\n",
	"share/skill/qinggong/qgactiverule.ini": "[ng_test]\nr=QG_JH_04_001,QG_T_001,QG_T_002,QG_T_003,QG_T_004,QG_T_005,QG_T_006\n",
	"ini/Skill/Buff_New/Buffer.xml": qgXmlAdd(qgHoldTables["ini/Skill/Buff_New/Buffer.xml"],
		`<Property ID="buf_qg_wd_001" StaticData="94001" EffectRatio="100"/>`+"\n\t"+
			`<Property ID="buf_qg_wd_002" StaticData="94002" EffectRatio="100"/>`),
	"ini/Skill/buff_static.xml": qgXmlAdd(qgHoldTables["ini/Skill/buff_static.xml"],
		`<Property ID="94001" Category="2048" EffectType="1" MinVarPropNo="94001" MaxVarPropNo="94001"/>`+"\n\t"+
			`<Property ID="94002" Category="2048" EffectType="1" MinVarPropNo="94002" MaxVarPropNo="94002"/>`),
	"ini/Skill/Buff_VarProp/Buffer.xml": qgXmlAdd(qgHoldTables["ini/Skill/Buff_VarProp/Buffer.xml"],
		`<Property ID="94001" Level="1"/>`+"\n\t"+`<Property ID="94002" Level="1"/>`),
	"share/skill/buff_new.ini": qgHoldTables["share/skill/buff_new.ini"] +
		"[buf_DHadd_2rd]\nStaticData=93001\nscript=Buffer\nEffectRatio=100\n@PropModifyPackRec=88021\n" +
		"[buf_qg_wd_001]\nStaticData=94001\nscript=Buffer\nEffectRatio=100\n" +
		"[buf_qg_wd_002]\nStaticData=94002\nscript=Buffer\nEffectRatio=100\n",
	"share/skill/buff_static.ini": qgHoldTables["share/skill/buff_static.ini"] +
		"[93001]\nCategory=32\nEffectType=1\nMinVarPropNo=93001\nMaxVarPropNo=93001\n" +
		"[94001]\nCategory=2048\nEffectType=1\nMinVarPropNo=94001\nMaxVarPropNo=94001\n" +
		"[94002]\nCategory=2048\nEffectType=1\nMinVarPropNo=94002\nMaxVarPropNo=94002\n",
	"share/skill/buff_varprop.ini": qgHoldTables["share/skill/buff_varprop.ini"] +
		"[94001]\nLevel=1\n@PropModifyPackRec=88031\n[94002]\nLevel=1\n@PropModifyPackRec=88032\n",
	"share/modifypack/proppack.ini": qgHoldTables["share/modifypack/proppack.ini"] +
		"[88021]\nr=,DropHeightAdd,4,0\n[88031]\nr=,RunSpeedAdd,1.5,0\n[88032]\nr=,RunSpeedAdd,0.7,0\n",
}

// qgXmlAdd 在对象 XML 的 </Object> 前加一行属性。
func qgXmlAdd(xml, property string) string {
	return strings.Replace(xml, "</Object>\n", "\t"+property+"\n</Object>\n", 1)
}

// qgLastProp 帧序里某单属性帧最后一次的值（同一簇多次重推时以最后一次为准）。
func qgLastProp(frames [][]byte, name string) (float64, bool) {
	var got float64
	ok := false
	for _, frame := range frames {
		if len(frame) == 0 || frame[0] != 0x10 {
			continue
		}
		if v, has := decodePropertyFrame(frame, 10)[name]; has {
			got, ok = v, true
		}
	}
	return got, ok
}

// TestQingGongActiveSkillsByNeigong 心法按运行内功取舍（真数据根对表；用户 2026-12-22：门派心法
// 只在本门内功运行时生效、不同门派之间不叠加，不限内功的江湖心法学了就生效、与门派心法叠加）：
// 属性包与减消耗都相加；运行别的内功只剩江湖心法；都没有＝基础。
func TestQingGongActiveSkillsByNeigong(t *testing.T) {
	qgRealRoot(t)
	root := os.Getenv("NINEYIN_QINGGONG_ROOT")
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Fatal(err)
	}
	prevPacks := modifypack.Default()
	t.Cleanup(func() { modifypack.SetDefault(prevPacks) })
	modifypack.SetDefault(packs)
	entergen.SetQingGongPacks(qingGongPacksOf)

	learned := []string{"QG_SL_002", "QG_EM_004", "QG_SL_003", "QG_JH_04_001"} // 跑速 少林 / 峨眉，凌空踏虚 少林 / 江湖
	state := &rolestate.RoleState{QingGongSkills: learned, QingGongLevel: map[string]int32{"QG_JH_04_001": 5}}
	for _, want := range []struct {
		running string
		active  []string
		runAdd  float64 // 面板 RunSpeedAdd
		sndAdd  float64 // 面板 SndJumpSpeedAdd：腾挪术 1 层 1.2 ＋ 八步登空 5 层 3
		dec     int32   // 凌空踏虚的减消耗：腾挪术 1 ＋ 八步登空 5 层 7
	}{
		{"ng_sl_001", []string{"QG_SL_002", "QG_SL_003", "QG_JH_04_001"}, 0.2, 4.2, 8}, // 运行少林：本门两门＋江湖的叠加；峨眉的不叠
		{"NG_EM_001", []string{"QG_EM_004", "QG_JH_04_001"}, 0.2, 3, 7},                // 运行峨眉：青莲步法＋八步登空（凌空踏虚没有本门心法）
		{"ng_jh_201", []string{"QG_JH_04_001"}, 0, 3, 7},                               // 运行江湖：只剩不限内功的；健步功没有江湖心法＝基础
		{"", []string{"QG_JH_04_001"}, 0, 3, 7},                                        // 没运行内功
	} {
		state.CurNeiGong = want.running
		active := qgActiveSkills(state)
		var got []string
		for _, id := range learned {
			if active[id] {
				got = append(got, id)
			}
		}
		if !slices.Equal(got, want.active) {
			t.Fatalf("运行 %q：生效心法 %v，要 %v", want.running, got, want.active)
		}
		sn := entergen.PanelOf(*state, rolestate.NeiGongBook{}).Snapshot()
		if add := sn.Slot("RunSpeedAdd"); add != want.runAdd {
			t.Fatalf("运行 %q：面板 RunSpeedAdd = %v，要 %v", want.running, add, want.runAdd)
		}
		if add := sn.Slot("SndJumpSpeedAdd"); math.Abs(float64(add)-want.sndAdd) > 1e-4 {
			t.Fatalf("运行 %q：面板 SndJumpSpeedAdd = %v，要 %v", want.running, add, want.sndAdd)
		}
		if dec := qgConsumeDec(state, "qinggong_4"); dec != want.dec {
			t.Fatalf("运行 %q：凌空踏虚减消耗 = %d，要 %d", want.running, dec, want.dec)
		}
	}
}

// TestQingGongExistBuffAndAirJumpCost 基础动作自带的被动与瞬时动作扣点：学凌空踏虚的同一拍
// DropHeightPub 10→14；腾空态移动号 0x1A02 扣普通池 Consume−减消耗，普通起跳不扣、连报去重、
// 没学不扣（官服 完整引导-女 S#5909 / #5910、428.280 的 QingGongPoint=136）。
func TestQingGongExistBuffAndAirJumpCost(t *testing.T) {
	s, pl, _ := qgHoldFixtureOverlay(t, qgActiveOverlay)
	st, link := &pl.roleState, qgLinkOf(pl)
	s.markPanelSynced(pl)

	b := newFrameBuilder(pl)
	s.applyQingGongLearn(pl, "qinggong_4", b)
	if !qingGongCategoryKnown(st, "qinggong_4") || b.err != nil {
		t.Fatalf("应习得 qinggong_4: 类别=%v err=%v", st.QingGongCategories, b.err)
	}
	qgWantProp(t, b.frames, "DropHeightPub", 14)
	if got := entergen.DropHeightPubOf(currentPanelSnapshot(pl)); got != 14 {
		t.Fatalf("学后 DropHeightPub = %v，要 14", got)
	}

	air := func(moveID uint32) [][]byte {
		return qgCapture(t, pl, func() {
			s.handleMovementUpload(pl, rushAirUpload(moveID, 636.4, 8.7, 615, 637.1, 612.1, 4.1, 6, 9.8))
		})
	}
	qgSetNormalPool(pl, 150)
	frames := air(0x1A02)
	qgWantProp(t, frames, "QingGongPoint", 136) // 150 − 14
	air(0x1702)
	air(0x1A02) // 300ms 内的同号连报
	if got := qgNormalPool(pl); got != 136 {
		t.Fatalf("普通起跳 / 连报不该再扣：轻功值 = %d，要 136", got)
	}

	link.airJumpAt = time.Time{}
	qgSetNormalPool(pl, 150)
	st.QingGongSkills = append(st.QingGongSkills, "QG_JH_04_001")
	frames = air(0x1A02)
	qgWantProp(t, frames, "QingGongPoint", 143) // 150 − (14 − 7)

	link.airJumpAt = time.Time{}
	qgSetNormalPool(pl, 150)
	st.QingGongCategories = []string{"qinggong_8"}
	air(0x1A02)
	if got := qgNormalPool(pl); got != 150 {
		t.Fatalf("没学凌空踏虚不该扣：轻功值 = %d", got)
	}
}

// TestQingGongHoldEndBuff 心法的 EndBuff 只在服务端算属性：按住神行时随疾跑 buff 一起挂（奔跑速度
// +1.5 叠在疾跑 +3 上），不占 BufferInfo 槽、不发 m169；松开一起摘；神行每拍消耗减 1。
func TestQingGongHoldEndBuff(t *testing.T) {
	s, pl, _ := qgHoldFixtureOverlay(t, qgActiveOverlay)
	const end = "buf_qg_wd_001"
	pl.roleState.QingGongSkills = append(pl.roleState.QingGongSkills, "QG_T_005")
	s.markPanelSynced(pl)
	qgSetNormalPool(pl, 150)

	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
	if !s.qgHasBuff(pl, end) || !slices.Equal(qgLinkOf(pl).holdEnd, []string{end}) {
		t.Fatalf("按住应挂 EndBuff: %s", qgFrameOps(frames))
	}
	if got, _ := qgLastProp(frames, "RunSpeedAdd"); got != 4.5 {
		t.Fatalf("RunSpeedAdd = %v，要 4.5（疾跑 3＋八步赶蝉 1.5）", got)
	}
	if got, _ := qgLastProp(frames, "MoveSpeed"); math.Abs(got-8.4) > 1e-4 { // 疾跑 6.9 之后紧接着的一帧
		t.Fatalf("MoveSpeed = %v，要 8.4（3.9＋4.5）", got)
	}
	if qgLinkOf(pl).holdDrain != 6 {
		t.Fatalf("每拍消耗 = %d，要 6（7 减 1）", qgLinkOf(pl).holdDrain)
	}
	if qgBuff169(t, frames, end, false) {
		t.Fatalf("EndBuff 只在服务端，不该发 m169: %s", qgFrameOps(frames))
	}
	for _, buff := range s.buffsOf(playerHandle(pl)) {
		if buff.id == end && (buff.slot != 0 || !buff.hidden) {
			t.Fatalf("EndBuff 不该占槽: slot=%d hidden=%t", buff.slot, buff.hidden)
		}
	}
	for _, props := range qgPropFrames(t, frames) {
		for name, value := range props {
			if strings.HasPrefix(name, "BufferInfo") && strings.Contains(value, "94001") {
				t.Fatalf("EndBuff 不该出槽串: %s=%s", name, value)
			}
		}
	}

	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 0)) })
	if s.qgHasBuff(pl, end) || qgBuff169(t, frames, end, true) {
		t.Fatalf("松开应摘 EndBuff（不发 m169）: %s", qgFrameOps(frames))
	}
	if got, _ := qgLastProp(frames, "MoveSpeed"); math.Abs(got-3.9) > 1e-4 {
		t.Fatalf("松开后 MoveSpeed = %v，要 3.9", got)
	}
}

// TestQingGongHoldEndBuffStacked 门派心法与江湖心法的 EndBuff 叠加（用户 2026-12-22「其它的也叠加」）：
// 同一动作两门生效心法各带一张 EndBuff 就挂两张、速度相加，松开一起摘。
func TestQingGongHoldEndBuffStacked(t *testing.T) {
	s, pl, _ := qgHoldFixtureOverlay(t, qgActiveOverlay)
	pl.roleState.QingGongSkills = append(pl.roleState.QingGongSkills, "QG_T_005", "QG_T_006")
	s.markPanelSynced(pl)
	qgSetNormalPool(pl, 150)

	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
	if want := []string{"buf_qg_wd_001", "buf_qg_wd_002"}; !slices.Equal(qgLinkOf(pl).holdEnd, want) ||
		!s.qgHasBuff(pl, want[0]) || !s.qgHasBuff(pl, want[1]) {
		t.Fatalf("按住应挂两张 EndBuff: %v %s", qgLinkOf(pl).holdEnd, qgFrameOps(frames))
	}
	if got, _ := qgLastProp(frames, "RunSpeedAdd"); math.Abs(got-5.2) > 1e-4 {
		t.Fatalf("RunSpeedAdd = %v，要 5.2（疾跑 3＋1.5＋0.7）", got)
	}

	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 0)) })
	if s.qgHasBuff(pl, "buf_qg_wd_001") || s.qgHasBuff(pl, "buf_qg_wd_002") || len(qgLinkOf(pl).holdEnd) != 0 {
		t.Fatalf("松开应摘两张 EndBuff: %s", qgFrameOps(frames))
	}
	if got, _ := qgLastProp(frames, "MoveSpeed"); math.Abs(got-3.9) > 1e-4 {
		t.Fatalf("松开后 MoveSpeed = %v，要 3.9", got)
	}
}

// TestQingGongPropsSince 生效心法换掉之后，不在可推面的心法速度位补推（换运行内功的 215 流程
// 调它）：踏波速度 0.5 → 0 有一帧；没变化零帧。
func TestQingGongPropsSince(t *testing.T) {
	s, pl, _ := qgHoldFixture(t)
	st := &pl.roleState
	st.QingGongSkills = append(st.QingGongSkills, "QG_T_002")
	st.QingGongLevel = map[string]int32{"QG_T_002": 2} // 2 层：SndJumpSpeedAdd 1.5 ＋ DriftSpeedAdd 0.5（不在可推面）
	s.markPanelSynced(pl)
	before := pl.panelSynced
	st.QingGongSkills = st.QingGongSkills[:len(st.QingGongSkills)-1]
	frames := qgCapture(t, pl, func() {
		s.sendFrames(pl, append(s.panelDeltaFrames(pl, false), s.pushQingGongPropsSince(pl, before)...))
	})
	qgWantProp(t, frames, "DriftSpeedAdd", 0)
	if got := s.pushQingGongPropsSince(pl, pl.panelSynced); len(got) != 0 {
		t.Fatalf("没变化应零帧: %d", len(got))
	}
}
