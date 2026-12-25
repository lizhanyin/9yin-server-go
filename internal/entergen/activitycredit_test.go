package entergen

// activitycredit_test.go 人物数据批里的功绩点 / 周、日活跃度（刺探等奖励写进 rolestate）：
// 零值不带（新号的 0x0D / 0x10 不变），非零带上。

import (
	"bytes"
	"testing"
)

func TestVitalBatchCarriesActivityCredit(t *testing.T) {
	ctx := runningNeiGongContext(t)
	names := []string{"ContributionScore", "WeekActivityValue", "DayActivityValue"}
	frame, err := PlayerVitalBatchFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if bytes.Contains(frame, mustPropBytes(name, Int32Value(0))) {
			t.Fatalf("%s 零值不该进人物数据批", name)
		}
	}
	ctx.State.ContributionScore, ctx.State.WeekActivityValue, ctx.State.DayActivityValue = 2, 275, 95
	frame, err = PlayerVitalBatchFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		name  string
		value int32
	}{{"ContributionScore", 2}, {"WeekActivityValue", 275}, {"DayActivityValue", 95}} {
		if !bytes.Contains(frame, mustPropBytes(want.name, Int32Value(want.value))) {
			t.Fatalf("%s=%d 没进人物数据批", want.name, want.value)
		}
	}
}
