package fssoloworld

// damagereport_test.go 伤害统计回传（活动玩法设计书 §6.4；官服 新号记录4 §3.2
// clone062）：C2S m156 [a, b]（两个 int32）→ 0x11 damage_statistics_rec（记录
// 53，2 × int32 列）行0 [a, b] 推回本人；畸形值只留痕不发帧。

import (
	"testing"
)

// TestDamageReportEchoesRow 帧字节：11 00 [obj=1 own=1] [rec=0x35] [row=0]
// [rows=1] [155442] [279653]——值原样落格（负数按 int32 的补码走）。
func TestDamageReportEchoesRow(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)
	s.handleDamageReport(pl, customMsg(156, customInt(155442), customInt(279653)))
	wantHexList(t, *frames, []string{"11000100000001000000350000000100325f020065440400"})
	// 负数：int32 原样（uint32 载体）。
	*frames = nil
	s.handleDamageReport(pl, customMsg(156, customInt(-1), customInt(279653)))
	wantHexList(t, *frames, []string{"11000100000001000000350000000100ffffffff65440400"})
	// 缺值 / 不是整数：只留痕，不发帧。
	*frames = nil
	s.handleDamageReport(pl, customMsg(156, customInt(1)))                    // 只有一个值
	s.handleDamageReport(pl, customMsg(156, customDouble(1.5), customInt(2))) // 带小数
	s.handleDamageReport(pl, customMsg(156, customStr("x"), customInt(2)))    // 串
	if len(*frames) != 0 {
		t.Fatalf("畸形值不该发帧：%x", *frames)
	}
}
