package entergen

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestMountPlanShape 钉死挂载计划（golden 0x14 帧提取＋后补的 ActiveQGSkillRec /
// NewRideRec / blend_collect_suit / 战绩两表 / job_rec / SecondWearWuJiRec /
// TaskTimeLimitRec）：56 项、4 全局 + 52 玩家域、顺序首尾锚、全部记录名在当前
// 方言表可解析。clone_rec_save 不挂载（官服进本全量记录不含 147，只在存档点推行
// ——暮色抓包 §五）。
func TestMountPlanShape(t *testing.T) {
	if len(MountPlan) != 56 {
		t.Fatalf("挂载计划 56 项（golden 48 ＋ ActiveQGSkillRec ＋ NewRideRec ＋ blend_collect_suit ＋ 战绩 148/149 ＋ job_rec ＋ SecondWearWuJiRec ＋ TaskTimeLimitRec），得 %d", len(MountPlan))
	}
	global, player := 0, 0
	for _, spec := range MountPlan {
		switch spec.Sub {
		case 2:
			global++
		case 0:
			player++
		default:
			t.Fatalf("sub 域值非法 %d（%s）", spec.Sub, spec.Name)
		}
		clientdata.MustRecordIndexByName(spec.Name) // 缺名 panic
	}
	if global != 4 || player != 52 {
		t.Fatalf("sub 分布 4 全局 + 52 玩家，得 %d/%d", global, player)
	}
	anchors := []struct {
		idx  int
		name string
	}{
		{0, "WeatherRec"}, {1, "Time_Limit_Form_Rec"}, {2, "scene_stall_rec"}, {3, "prep_show_npc_rec"},
		{4, "TiGuanRec"}, {5, "Task_Accepted"}, {7, "Task_Completed"},
		// ActiveQGSkillRec 紧跟 QingGongRec、在 data_record 之前（官服大号 #427..#431）。
		{25, "QingGongRec"}, {26, "ActiveQGSkillRec"}, {27, "data_record"},
		// blend_collect_suit 紧跟兵录（官服首登记录行 17.713：178 → 180 → 41）。
		{36, "binglu_rank_rec"}, {37, "blend_collect_suit"},
		{49, "OffLineJob_Log"}, {51, "clone_challenge_success_rec"}, {52, "clone_success_level_rec"}, {53, "job_rec"},
		{54, "SecondWearWuJiRec"},
		// 任务时限表按尾项追加（官服登录样本里没有在做限时任务的号，位置无据）。
		{55, "TaskTimeLimitRec"},
	}
	for _, a := range anchors {
		if MountPlan[a.idx].Name != a.name {
			t.Fatalf("顺序锚 #%d = %s，应 %s", a.idx, MountPlan[a.idx].Name, a.name)
		}
	}
}

// TestMountSequenceFrames 行推序列（2026-11-22 晚定案：0x14 挂载帧不发
// ——aow/golden 方言遗物，2433 fork 官服对拍零 0x14）。白板建号无任务门/
// 轻功——零行推；有门档（授予链落档形态）带 Task_Completed 位图行、
// Task_Accepted 0x29 批量、QingGongRec 18 行。
func TestMountSequenceFrames(t *testing.T) {
	ctx := testContext(t)
	frames, err := MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mounts, bitmapRows, qgRows, accepted29 := countMountShapes(t, frames)
	if mounts != 0 {
		t.Fatalf("0x14 挂载帧应为 0（fork 方言不发），得 %d", mounts)
	}
	if accepted29 {
		t.Fatal("白板建号无任务门不应有 Task_Accepted 0x29 批量")
	}
	if bitmapRows != 0 || qgRows != 0 {
		t.Fatalf("白板建号零行推，得 位图 %d / 轻功 %d", bitmapRows, qgRows)
	}

	// 有门档：OpenGate 49634 → 位图 final row 1551 → 1552 行（含全零行）。
	ctx.State.TaskAccepted = []uint32{1340}
	ctx.State.TaskCompleted = []uint32{49634, 1346}
	for i := 1; i <= 17; i++ {
		ctx.State.QingGongCategories = append(ctx.State.QingGongCategories, fmt.Sprintf("qinggong_%d", i))
	}
	ctx.State.QingGongCategories = append(ctx.State.QingGongCategories, "qinggong_gaojie")
	frames, err = MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mounts, bitmapRows, qgRows, accepted29 = countMountShapes(t, frames)
	if mounts != 0 {
		t.Fatalf("0x14 挂载帧应为 0（fork 方言不发），得 %d", mounts)
	}
	if !accepted29 {
		t.Fatal("Task_Accepted 0x29 批量缺席")
	}
	if qgRows != 18 {
		t.Fatalf("QingGongRec 18 行，得 %d", qgRows)
	}
	if bitmapRows != 1552 {
		t.Fatalf("位图 0x11 行 1552（final-row 前全零行），得 %d", bitmapRows)
	}
}

// TestMountTaskTimeLimitRows 任务时限表的登录重放（挂载计划尾项 TaskTimeLimitRec）：
// 存档里记了到期时刻的在做任务一行一条，按接起时刻升序、同刻按任务号——与运行期
// 加行同一个序（官服引导抓包 1343 接取 #4435：[任务号, 1, 0, 0, 接起, 到期]）。
// 不限时的不出行。
func TestMountTaskTimeLimitRows(t *testing.T) {
	ctx := testContext(t)
	ctx.State.TaskTracks = []rolestate.TaskTrack{
		{TaskID: 1346, Time: 1795366938, Deadline: 1795367838},
		{TaskID: 1343, Time: 1795366594, Deadline: 1795367194},
		{TaskID: 100, Time: 1795366938, Deadline: 1795367838}, // 与 1346 同刻：任务号小的在前
		{TaskID: 200, Time: 1795366500},                       // 不限时
	}
	frames, err := MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	record := clientdata.MustRecordIndexByName("TaskTimeLimitRec")
	var got []string
	for _, f := range frames {
		if f[0] != 0x11 || f[1] != 0 || binary.LittleEndian.Uint16(f[10:]) != record {
			continue
		}
		cells := make([]any, 6)
		cells[0] = int(int32(binary.LittleEndian.Uint32(f[16:])))
		cells[1] = int(int32(binary.LittleEndian.Uint32(f[20:])))
		cells[2] = int(int32(binary.LittleEndian.Uint32(f[24:])))
		cells[3] = int(int32(binary.LittleEndian.Uint32(f[28:])))
		cells[4] = int64(binary.LittleEndian.Uint64(f[32:]))
		cells[5] = int64(binary.LittleEndian.Uint64(f[40:]))
		got = append(got, fmt.Sprintf("row=%d %v", binary.LittleEndian.Uint16(f[12:]), cells))
	}
	want := []string{
		"row=0 [1343 1 0 0 1795366594 1795367194]",
		"row=1 [100 1 0 0 1795366938 1795367838]",
		"row=2 [1346 1 0 0 1795366938 1795367838]",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("时限表重放 =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// countMountShapes 行推族形状计数：0x14 挂载帧、Task_Completed 位图 0x11
// 行、QingGongRec 0x11 行数（整块是一张多行帧，按头里的行数计）、Task_Accepted
// 0x29 批量。
func countMountShapes(t *testing.T, frames [][]byte) (mounts, bitmapRows, qgRows int, accepted29 bool) {
	t.Helper()
	for _, f := range frames {
		switch f[0] {
		case 0x14:
			mounts++
		case 0x11:
			if f[1] != 0 {
				break
			}
			switch rec := binary.LittleEndian.Uint16(f[10:]); rec {
			case clientdata.MustRecordIndexByName("Task_Completed"):
				bitmapRows++
			case clientdata.MustRecordIndexByName("QingGongRec"):
				qgRows += int(binary.LittleEndian.Uint16(f[14:16]))
			}
		case 0x29:
			accepted29 = true
		}
	}
	return mounts, bitmapRows, qgRows, accepted29
}

// mountName 从 0x14 帧反查记录名（测试用）。
func mountName(f []byte) string {
	idx := binary.LittleEndian.Uint16(f[10:])
	schema, _ := clientdata.RecordSchemaByIndex(int(idx))
	return schema.Name
}

// countFollowingRows 从 from 起数连续同记录 0x11 行数。
func countFollowingRows(frames [][]byte, from int) int {
	n := 0
	for i := from; i < len(frames) && frames[i][0] == 0x11; i++ {
		n++
	}
	return n
}
