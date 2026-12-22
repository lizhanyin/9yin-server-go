package entergen

import (
	"math"
	"strconv"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestDropHeightAddFoldsIntoDropHeightPub DropHeightAdd 是服务端内部位（官服属性表没有这个名）：
// 包行落得进面板，0x0D 与尾簇里折算成 DropHeightPub＝基值＋加成；尾簇形同官服面板簇尾
// （大号登陆2 #1847..#1853：MoveSpeed → 非零加成位 → DropHeightPub），没有加成零帧。
func TestDropHeightAddFoldsIntoDropHeightPub(t *testing.T) {
	qgPackTree(t, ""+
		"[88021]\nr=,DropHeightAdd,4,0\n"+
		"[88022]\nr=,RunSpeedAdd,0.2,0\n"+
		"[88023]\nr=,SndJumpSpeedAdd,3,0\n"+
		"[88024]\nr=,DropHeightAdd,2,0\n")
	if got := qgSlot([]QingGongPackSource{{ID: "exist", Packs: []string{"88021", "88024"}}}, "DropHeightAdd"); got != 6 {
		t.Fatalf("DropHeightAdd = %v，要 6", got)
	}
	SetQingGongPacks(func(rolestate.RoleState) []QingGongPackSource {
		return []QingGongPackSource{
			{ID: "QG_T_02", Packs: []string{"88022", "88023"}},
			{ID: "exist:buf_DHadd_2rd", Packs: []string{"88021"}},
		}
	})
	ctx := testContext(t)
	for _, prop := range appearanceProps(ctx) {
		if prop.Name == "DropHeightPub" && prop.Value.Float32 != 14 {
			t.Fatalf("0x0D 的 DropHeightPub = %v，要 14", prop.Value.Float32)
		}
	}
	frames, err := MotionTailFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ name, value string }{
		{"MoveSpeed", "4.1"}, {"RunSpeedAdd", "0.2"}, {"SndJumpSpeedAdd", "3"}, {"DropHeightPub", "14"},
	}
	if len(frames) != len(want) {
		t.Fatalf("尾簇 %d 帧，要 %d", len(frames), len(want))
	}
	for i, frame := range frames {
		// [10][x][obj:4][own:4][n:2][propidx:2][f32]
		if frame[0] != 0x10 || decU16(frame, 10) != 1 {
			t.Fatalf("尾簇第 %d 帧应单属性 0x10: %x", i, frame[:12])
		}
		entry, ok := clientdata.PropertyByIndex(int(decU16(frame, 12)))
		if !ok || entry.TypeCode != 5 {
			t.Fatalf("尾簇第 %d 帧属性 idx=%d（在表=%t 线型=%d）", i, decU16(frame, 12), ok, entry.TypeCode)
		}
		got := float64(math.Float32frombits(decU32(frame, 14)))
		if wantValue, _ := strconv.ParseFloat(want[i].value, 64); entry.Name != want[i].name || math.Abs(got-wantValue) > 1e-5 {
			t.Errorf("尾簇第 %d 帧 %s=%v，要 %s=%s", i, entry.Name, got, want[i].name, want[i].value)
		}
	}

	// 没有加成：物理流的基值就是对的，零帧（官服新号只有物理流那一条）。
	SetQingGongPacks(nil)
	if frames, _ = MotionTailFrames(ctx); len(frames) != 0 {
		t.Fatalf("没有加成应零帧: %d", len(frames))
	}
}
