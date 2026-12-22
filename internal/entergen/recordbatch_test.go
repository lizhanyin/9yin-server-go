package entergen

// recordbatch_test.go 0x29 记录批的正文形。官服 完整引导-女（obj 350000f3 / own 102a）
// 的记录批解开后都是「去掉首字节 op 的 0x11 多行帧」：
//
//	#2847  148.161 秒  Task_Accepted 1341 一行
//	  00 f3000035 2a100000 1d00 0000 0100 3d050000 09000000 "Server" …
//	#501   17.663 秒   shortcut_rec 13 行（起始行 0）
//	  00 f3000035 2a100000 5d00 0000 0d00 00000000 05000000 "func" …
//
// 2026-12-22 真机：此前登录段的已接表批手拼成 [12 零][01][00][obj][own][rec u32]
// [行数 u16]，客户端按官服的形解出来是对象 0 / 记录 0 / 0 行——重登后任务栏没有、
// 赵子亟被客户端「1344 未接」的隐藏规则藏掉（抓取 127-0-0-1-52886）。

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// officialAcceptedBatchHead 官服 #2847 已接批的头 15 字节：target 0 / obj / own /
// 记录 29 Task_Accepted / 起始行 0 / 1 行。
const officialAcceptedBatchHead = "00f30000352a1000001d0000000100"

// recordBatchIn 在帧表里找记着 record 的 0x29 批并解开正文（UnwrapLiteral47）；没有返回 nil。
func recordBatchIn(frames [][]byte, record uint16) []byte {
	for _, frame := range frames {
		if len(frame) < 10 || frame[0] != 0x29 || frame[1] != 0x47 {
			continue
		}
		if body := UnwrapLiteral47(frame); len(body) >= 15 && binary.LittleEndian.Uint16(body[9:]) == record {
			return body
		}
	}
	return nil
}

func TestRecordBatch0x29OfficialLayout(t *testing.T) {
	ctx := testContext(t)
	ctx.Identity = officialPlayer
	view := TaskAcceptedView{Tracked: true, Accepted: 1795366318}
	row1340, err := TaskAcceptedRowFrame(officialPlayer.ObjectID, officialPlayer.OwnerID, 0, officialTask1340(), view)
	if err != nil {
		t.Fatal(err)
	}
	rows := [][]RecordCell{TaskAcceptedCells(officialTask1340(), view)}

	// 一行：头 15 字节逐字节＝官服的头，行体＝官服 #1538 的已接行体（单行帧去掉头）。
	body, err := recordBatch0x29Body(ctx, recordTaskAccepted, rows)
	if err != nil {
		t.Fatal(err)
	}
	want := append(mustHex(t, officialAcceptedBatchHead), row1340[16:]...)
	if !bytes.Equal(body, want) {
		t.Fatalf("已接批正文与官服形不一致:\n got %x\nwant %x", body, want)
	}

	// 多行：起始行 0、行数 2；与同组行的 0x11 多行帧只差首字节 op。
	rows = append(rows, TaskAcceptedCells(officialTask1340(), TaskAcceptedView{Status: TaskStatusCanSubmit, Step: 3}))
	multi, err := recordBatch0x29Body(ctx, recordTaskAccepted, rows)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := RecordAddCellsRowsFrame(officialPlayer.ObjectID, officialPlayer.OwnerID, recordTaskAccepted, 0, rows)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(multi, plain[1:]) || binary.LittleEndian.Uint16(multi[11:]) != 0 || binary.LittleEndian.Uint16(multi[13:]) != 2 {
		t.Fatalf("多行批正文异常: %x", multi[:32])
	}

	// 包装帧：[29][47] + 全字面量位流，解开即正文。
	frame, err := recordBatch0x29(ctx, recordTaskAccepted, rows[:1])
	if err != nil {
		t.Fatal(err)
	}
	if frame[0] != 0x29 || frame[1] != 0x47 || int(binary.LittleEndian.Uint32(frame[6:10])) != len(body) {
		t.Fatalf("包装帧头: %x", frame[:10])
	}
	if got := UnwrapLiteral47(frame); !bytes.Equal(got, body) {
		t.Fatalf("包装帧解开与正文不一致: %x", got[:32])
	}

	// CollectSkillRec 同一条路：对象号、记录号、起始行 0、行数 2。
	ctx.State.CollectSkills = []string{"CS_jh_cqgf01", "CS_jh_cqgf06"}
	frame, err = collectSkillBatch(ctx)
	if err != nil || frame == nil {
		t.Fatalf("CollectSkillRec 批: %v", err)
	}
	got := recordBatchIn([][]byte{frame}, clientdata.MustRecordIndexByName("CollectSkillRec"))
	if got == nil || got[0] != 0 || binary.LittleEndian.Uint32(got[1:]) != ctx.Identity.ObjectID ||
		binary.LittleEndian.Uint32(got[5:]) != ctx.Identity.OwnerID ||
		binary.LittleEndian.Uint16(got[11:]) != 0 || binary.LittleEndian.Uint16(got[13:]) != 2 {
		t.Fatalf("CollectSkillRec 批头: %x", got)
	}
}

// TestTaskAcceptedBatchInLoginSequence 登录前段（0x0B 之前的挂载计划）里，在身任务的
// 已接表是一张官服形的 0x29 批：行数＝已接任务数、行体是各任务自己的行（第一行＝
// 已接序第一个任务的任务号）。
func TestTaskAcceptedBatchInLoginSequence(t *testing.T) {
	ctx := testContext(t)
	pre, err := PreReadyFrames(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if recordBatchIn(pre, recordTaskAccepted) != nil {
		t.Fatal("没有在身任务不应有已接批")
	}
	ctx.State.TaskAccepted = []uint32{1344, 1341}
	pre, err = PreReadyFrames(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	body := recordBatchIn(pre, recordTaskAccepted)
	if body == nil {
		t.Fatal("在身两条任务的登录前段里没有已接批")
	}
	if body[0] != 0 || binary.LittleEndian.Uint32(body[1:]) != ctx.Identity.ObjectID ||
		binary.LittleEndian.Uint32(body[5:]) != ctx.Identity.OwnerID ||
		binary.LittleEndian.Uint16(body[11:]) != 0 || binary.LittleEndian.Uint16(body[13:]) != 2 ||
		binary.LittleEndian.Uint32(body[15:]) != 1344 {
		t.Fatalf("登录前段的已接批: %x", body[:24])
	}
}
