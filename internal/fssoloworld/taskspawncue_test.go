package fssoloworld

// taskspawncue_test.go 到点刷怪的触发器只认 desc 带落点的那一行（taskspawn.go taskSpawnCueTriggers）：
// 1341 的 522 摆了两行非战斗类——圈 museborn_ydtx_2a（desc＝落点）与箭头 museborn_ydtx_2（desc＝
// 任务说明），官服打手是玩家在圈心停住后出在圈里的；真机上停在箭头的圆里也刷了出来。

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// 到点刷怪：圈是触发器、箭头不是；desc 都不带落点的照旧全是触发器。
func TestTaskSpawnCueTriggers(t *testing.T) {
	circle := npcfeed.TaskSpawn{Spawn: npcfeed.Spawn{ConfigID: "museborn_ydtx_2a", X: 172, Y: 6.2, Z: -124}, Radius: 5,
		Desc: `"172.270,6.234,-124.060,-2.093"`}
	arrow := npcfeed.TaskSpawn{Spawn: npcfeed.Spawn{ConfigID: "museborn_ydtx_2", X: 185.952, Y: 5.458, Z: -113.892}, Radius: 5,
		Desc: "1341-猎杀-522"}
	got := taskSpawnCueTriggers([]npcfeed.TaskSpawn{circle, arrow})
	if len(got) != 1 {
		t.Fatalf("只该有圈这一个触发器: %+v", got)
	}
	if c := got[0]; c.x != 172 || c.z != -124 || c.radius != 5 || float32(c.y) != 6.2 {
		t.Fatalf("触发器应是圈那一行: %+v", c)
	}
	// 没有带落点的行：照旧全是触发器（没别的判据）；没给 radius 的按 taskSpawnTriggerRadius。
	bare := arrow
	bare.Radius = 0
	if all := taskSpawnCueTriggers([]npcfeed.TaskSpawn{arrow, bare}); len(all) != 2 || all[1].radius != taskSpawnTriggerRadius {
		t.Fatalf("desc 都不带落点时照旧全是触发器: %+v", all)
	}
	// 一只时离圈心的距离按官服那一记（194.061 秒打手离圈心 0.96 米）；写死数字，别拿变量自证。
	if taskSpawnRing != 1.0 {
		t.Fatalf("一只怪离圈心应站 %.1f 米（官服 0.96），现在是 %g", 1.0, taskSpawnRing)
	}
}

// desc 带落点的判据：「"x,y,z[,朝向]"」才算；任务说明、一串落点加文字、半截坐标都不算。
func TestTaskSpawnDescPoint(t *testing.T) {
	if p := taskSpawnDescPoint(`"172.270,6.234,-124.060,-2.093"`); p == nil || p[0] != 172.27 || p[1] != 6.234 || p[2] != -124.06 || p[3] != -2.093 {
		t.Fatalf("圈那一行的落点应解出来: %+v", p)
	}
	if p := taskSpawnDescPoint(" 103.211,16.068,-121.870 "); p == nil || p[0] != 103.211 || p[3] != 0 {
		t.Fatalf("不带引号、不带朝向的落点也应解出来: %+v", p)
	}
	for _, desc := range []string{"", "1341-猎杀-522", `"迟谷"`, "172.270,6.234", "172.270,6.234,-124.060,-2.093村口,119.733,11.963,-109.410,2.223", "x,y,z"} {
		if p := taskSpawnDescPoint(desc); p != nil {
			t.Errorf("%q 不是落点，却解出了 %+v", desc, p)
		}
	}
}
