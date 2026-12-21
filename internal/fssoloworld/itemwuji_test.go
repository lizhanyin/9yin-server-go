package fssoloworld

// itemwuji_test.go 武技书（itemwuji.go）：官服样本 1522.2（金蛇刺·随行）的帧序与三条门槛。

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/wujidata"
)

func TestUseItemWuJiBook(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "ini", "Item")
	if _, err := res.Stat(filepath.Join(dir, "path_config.xml")); err != nil {
		t.Skipf("构建产物缺席（go run ./tools/datagen item）: %v", err)
	}
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
	// 武技表用合成的：161 ↔ wuji_CS_tm_jsc03（真技能目录里有这个变体）；默认学会 1 / 2——
	// 学书要把 161 追加在默认清单之后，不能把默认清单挤掉。
	wujidata.Override(wujidata.Parse(
		[]byte("[wuji_wear_type]\n1=1\n[wuji_learn]\n1=wj_a,1,0,0\n2=wj_b,1,0,0\n161=随行,1,0,0\n\n[wuji_default_learn]\nLearn=1,2\n"),
		[]byte(wujiSynthConfig),
		[]byte("[wuji_replace_skill]\n161=CS_tm_jsc03,113900,wuji_CS_tm_jsc03\n")))
	t.Cleanup(wujidata.ResetCache)

	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.School.School = "school_tangmen"
	const book = "book_wj_combo_CS_tm_jsc03_power"
	use := func() [][]byte {
		st.BagItems = []rolestate.BagItem{{Slot: 3, ConfigID: book, ItemType: 33, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1}}
		f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
		if f.busy() {
			f.finish(t)
		}
		return f.take()
	}
	frame := func(id int32, values ...entergen.CustomValue) []byte {
		frame, err := entergen.CustomMessageFrame(id, values...)
		if err != nil {
			t.Fatal(err)
		}
		return frame
	}
	indexOf := func(frames [][]byte, want []byte) int {
		for i, got := range frames {
			if bytes.Equal(got, want) {
				return i
			}
		}
		return -1
	}

	// 相匹配的招式（金蛇刺·随行）没学：m1 wj08，不读条、书留着。
	frames := use()
	if f.busy() || amounts(st)[book] != 1 || indexOf(frames, frame(1, entergen.CustomInt(1), entergen.CustomString("wj08"))) < 0 {
		t.Fatalf("没学随行不该学会武技: busy=%v bag=%v", f.busy(), amounts(st))
	}

	// 学了随行：读条 1500ms → 变体行 wuji_CS_tm_jsc03（上限 5）→ 学会簇 → m435[6,5,1] → m1 wj04 → 扣件。
	base, err := f.s.skillCatalog().Definition("CS_tm_jsc03", 1)
	if err != nil {
		t.Fatal(err)
	}
	st.Skills = append(st.Skills, rolestate.StarterSkill{ConfigID: base.ID, StaticData: base.StaticData, ItemType: base.ItemType,
		Level: 1, MaxLevel: 5, PauseTime: float64(base.PauseTimeMS)})
	frames = use()
	if !st.WuJiLearned(161) || !st.WuJiLearned(1) || !st.WuJiLearned(2) {
		t.Fatalf("应学会武技 161 且保住默认学会 1 / 2: %v", st.WuJi.Learned)
	}
	var variant *rolestate.StarterSkill
	for i := range st.Skills {
		if st.Skills[i].ConfigID == "wuji_CS_tm_jsc03" {
			variant = &st.Skills[i]
		}
	}
	if variant == nil || variant.MaxLevel != wuJiBookCap {
		t.Fatalf("应学会变体 wuji_CS_tm_jsc03（上限 %d）: %+v", wuJiBookCap, st.Skills)
	}
	if got := amounts(st); len(got) != 0 {
		t.Fatalf("武技书应扣件: %v", got)
	}
	bitmap := indexOf(frames, frame(serverWuJiMsg, entergen.CustomInt(wujiMsgLearn), entergen.CustomInt(5), entergen.CustomInt(1)))
	tip := indexOf(frames, frame(1, entergen.CustomInt(1), entergen.CustomString("wj04"), entergen.CustomString("wj_combo_CS_tm_jsc03_power")))
	learned := indexOf(frames, frame(1, entergen.CustomInt(2), entergen.CustomString("9491"), entergen.CustomString("wuji_CS_tm_jsc03")))
	if bitmap < 0 || tip < 0 || learned < 0 || !(learned < bitmap && bitmap < tip) {
		t.Fatalf("帧序应是 学会 9491 → m435[6,5,1] → m1 wj04: learned=%d bitmap=%d tip=%d", learned, bitmap, tip)
	}

	// 武技已学：m1 wj01，书留着。
	frames = use()
	if f.busy() || amounts(st)[book] != 1 || indexOf(frames, frame(1, entergen.CustomInt(1), entergen.CustomString("wj01"))) < 0 {
		t.Fatalf("已学过该武技应回 wj01 且不扣件: busy=%v bag=%v", f.busy(), amounts(st))
	}
}
