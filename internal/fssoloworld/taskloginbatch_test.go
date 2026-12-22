package fssoloworld

// taskloginbatch_test.go 重登时在身任务的已接表：登录前段（0x0B 之前）的 Task_Accepted 批
// 要是官服形——去掉首字节 op 的 0x11 多行帧（entergen recordBatch0x29Body）。2026-12-22
// 真机「第二阶段过了退出重进，任务栏没有、赵子亟没有渲染」：批的头写成了客户端解不出的形，
// 客户端一条已接行都没有——追踪栏空，003033 被客户端「1344 未接」的隐藏规则藏掉。

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestTaskAcceptedLoginBatchOfficialLayout(t *testing.T) {
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState.TaskAccepted = []uint32{1344}
	pl.roleState.TaskTracks = []rolestate.TaskTrack{{TaskID: 1344, Tracked: true, Step: 3, Time: 1797873000}}
	pre, err := entergen.PreReadyFrames(s.enterContext(pl, false), time.Now())
	if err != nil {
		t.Fatal(err)
	}

	// 登录前段里记着 Task_Accepted 的 0x29 批（客户端的解法：解 LZ 再读 15 字节头）。
	// 前段里还有别的 0x29 帧（真压缩的），按头里的对象号 / 记录号认这一张。
	accepted := clientdata.MustRecordIndexByName("Task_Accepted")
	id := pl.entergenIdentity()
	var body []byte
	for _, frame := range pre {
		if len(frame) < 10 || frame[0] != 0x29 || frame[1] != 0x47 {
			continue
		}
		got := entergen.UnwrapLiteral47(frame)
		if len(got) >= 15 && got[0] == 0 && binary.LittleEndian.Uint32(got[1:]) == id.ObjectID &&
			binary.LittleEndian.Uint32(got[5:]) == id.OwnerID && binary.LittleEndian.Uint16(got[9:]) == accepted {
			body = got
		}
	}
	if body == nil {
		t.Fatal("在身任务的登录前段里没有 Task_Accepted 批")
	}
	if body[0] != 0 || binary.LittleEndian.Uint32(body[1:]) != id.ObjectID || binary.LittleEndian.Uint32(body[5:]) != id.OwnerID ||
		binary.LittleEndian.Uint16(body[11:]) != 0 || binary.LittleEndian.Uint16(body[13:]) != 1 {
		t.Fatalf("已接批头（应是 [0][obj][own][记录][起始行 0][1 行]）: %x", body[:15])
	}

	// 行里前九列：任务号 / 线 / "Server" / 场景 / 交任务 NPC / 标题 / 状态 / 追踪 / 步序。
	at := 15
	u32 := func() uint32 {
		v := binary.LittleEndian.Uint32(body[at:])
		at += 4
		return v
	}
	str := func() string {
		n := int(u32())
		text := string(body[at : at+n-1])
		at += n // 长度含结尾的 NUL
		return text
	}
	task, line, server := u32(), u32(), str()
	u32()
	str()
	str()
	status, track, step := u32(), u32(), u32()
	if task != 1344 || line == 0 || server != "Server" || status != 0 || track != 1 || step != 3 {
		t.Fatalf("已接行: 任务 %d 线 %d %q 状态 %d 追踪 %d 步 %d", task, line, server, status, track, step)
	}
}
