package entergen

// activityframes_test.go 活动帧构造对拍官服抓包（新号记录4＝运镖，遁入永夜抓包
// 按 12174.528 / 12189.786 引；帧号是 S2C 流内的 0 基序号）。TVarList 形的
// 期望串按官服值与 varlist.go 线型手推（勿抄编码器输出），并用
// ParseCustomMessage 解码核对消息号与各值类型（int32/int64/窄串/宽串/对象）；
// 0x24 链接帧按官服原字节逐字节断言。助手名带 activity 前缀自持，不依赖
// 并行改动中的其他测试文件。

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"testing"
)

// activityHex 解官服帧明文。
func activityHex(t *testing.T, s string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// assertActivityFrame 编码结果与官服帧逐字节一致。
func assertActivityFrame(t *testing.T, got []byte, err error, want string, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if expected := activityHex(t, want); !bytes.Equal(got, expected) {
		t.Fatalf("%s 与官服不一致:\n got %x\nwant %s", what, got, want)
	}
}

// TestSingleLimitFramesMatchOfficial 运镖单限窗 m385 开窗两形 + m386 关窗
// （新号记录4 包 13068.148）。倒计时值 = 截止时刻 FILETIME 毫秒
// 13442511882790（tag 3 的 i64），计数值 = 次数 10（tag 2 的 i32）。
func TestSingleLimitFramesMatchOfficial(t *testing.T) {
	// 1e 0500 | 02 385 | 02 kind=1 | 02 组号=9 | 06 "ui_escort_timelimit" | 03 i64。
	frame, err := SingleLimitOpenFrame(1, 9, "ui_escort_timelimit", CustomInt64(13442511882790))
	assertActivityFrame(t, frame, err,
		"1e0500028101000002010000000209000000061400000075695f6573636f72745f74696d656c696d69740003264a25d4390c0000",
		"m385 倒计时形 [1,9,ui_escort_timelimit,13442511882790]")
	message, err := ParseCustomMessage(frame)
	if err != nil || message.Opcode != 0x1E || len(message.Values) != 5 {
		t.Fatalf("m385 倒计时形解码: %v %+v", err, message)
	}
	if v := message.Values[4]; v.Type != 3 || v.Int64 != 13442511882790 {
		t.Fatalf("m385 倒计时值应 i64: %+v", v)
	}

	// 1e 0500 | 02 385 | 02 kind=2 | 02 组号=9 | 06 "escort_count1" | 02 i32=10。
	frame, err = SingleLimitOpenFrame(2, 9, "escort_count1", CustomInt(10))
	assertActivityFrame(t, frame, err,
		"1e0500028101000002020000000209000000060e0000006573636f72745f636f756e743100020a000000",
		"m385 计数形 [2,9,escort_count1,10]")
	message, err = ParseCustomMessage(frame)
	if err != nil || len(message.Values) != 5 {
		t.Fatalf("m385 计数形解码: %v %+v", err, message)
	}
	if id, ok := message.Values[0].ExactInt32(); !ok || id != 385 {
		t.Fatalf("m385 消息号: %+v", message.Values[0])
	}
	if kind, ok := message.Values[1].ExactInt32(); !ok || kind != 2 {
		t.Fatalf("m385 kind: %+v", message.Values[1])
	}
	if group, ok := message.Values[2].ExactInt32(); !ok || group != 9 {
		t.Fatalf("m385 组号: %+v", message.Values[2])
	}
	if key := message.Values[3]; key.Type != 6 || key.Text != "escort_count1" {
		t.Fatalf("m385 键应窄串: %+v", key)
	}
	if v, ok := message.Values[4].ExactInt32(); !ok || v != 10 {
		t.Fatalf("m385 计数值: %+v", message.Values[4])
	}

	// 1e 0400 | 02 386 | 02 kind=1 | 02 组号=9 | 06 "ui_escort_timelimit"。
	frame, err = SingleLimitCloseFrame(1, 9, "ui_escort_timelimit")
	assertActivityFrame(t, frame, err,
		"1e0400028201000002010000000209000000061400000075695f6573636f72745f74696d656c696d697400",
		"m386 [1,9,ui_escort_timelimit]")
	message, err = ParseCustomMessage(frame)
	if err != nil || len(message.Values) != 4 {
		t.Fatalf("m386 解码: %v %+v", err, message)
	}
	if id, ok := message.Values[0].ExactInt32(); !ok || id != 386 {
		t.Fatalf("m386 消息号: %+v", message.Values[0])
	}
	if kind, ok := message.Values[1].ExactInt32(); !ok || kind != 1 {
		t.Fatalf("m386 kind: %+v", message.Values[1])
	}
	if key := message.Values[3]; key.Type != 6 || key.Text != "ui_escort_timelimit" {
		t.Fatalf("m386 键应窄串: %+v", key)
	}

	// 零值 CustomValue（未传值）在编码期报错。
	if _, err = SingleLimitOpenFrame(1, 9, "ui_escort_timelimit", CustomValue{}); err == nil {
		t.Fatal("m385 空值应报错")
	}
}

// TestNpcTalkFrames m43 两形。对象走 object 型（obj u32 | own u32<<32 的
// 8B LE）；NPC 身份取官服引导抓包的 funnpcborn003035（3500004d/00000052）。
func TestNpcTalkFrames(t *testing.T) {
	const obj, own = uint32(0x3500004d), uint32(0x52)

	// 二值形：1e 0300 | 08 obj/own | 06 "escort_start"。
	frame, err := NpcSayFrame(obj, own, "escort_start")
	assertActivityFrame(t, frame, err,
		"1e0300022b000000084d00003552000000060d0000006573636f72745f737461727400",
		"m43 二值形 [funnpcborn003035, escort_start]")
	message, err := ParseCustomMessage(frame)
	if err != nil || len(message.Values) != 3 {
		t.Fatalf("m43 二值形解码: %v %+v", err, message)
	}
	if id, ok := message.Values[0].ExactInt32(); !ok || id != 43 {
		t.Fatalf("m43 消息号: %+v", message.Values[0])
	}
	speaker := message.Values[1]
	if speaker.Type != 8 ||
		binary.LittleEndian.Uint32(speaker.Raw[:4]) != obj ||
		binary.LittleEndian.Uint32(speaker.Raw[4:]) != own {
		t.Fatalf("m43 对象应 obj|own 的 object 型: %+v", speaker)
	}
	if key := message.Values[2]; key.Type != 6 || key.Text != "escort_start" {
		t.Fatalf("m43 文案键应窄串: %+v", key)
	}

	// 六值形：1e 0700 | 08 obj/own | 06 键 | 02 8 | 02 模式 | 06 模板名 | 07 自定名。
	// 官服 78 帧第三值恒 8、模式只见 0 与 2；自定名是宽串（UTF-16 码元）。
	frame, err = NpcTalkFrame(obj, own, "escort_talk", 2, "funnpcborn003035", "镖头")
	assertActivityFrame(t, frame, err,
		"1e0700022b000000084d00003552000000060c0000006573636f72745f74616c6b0002080000000202000000061100000066756e6e7063626f726e303033303335000706000000569534590000",
		"m43 六值形 [对象, escort_talk, 8, 2, funnpcborn003035, 镖头]")
	message, err = ParseCustomMessage(frame)
	if err != nil || len(message.Values) != 7 {
		t.Fatalf("m43 六值形解码: %v %+v", err, message)
	}
	if v := message.Values[3]; v.Type != 2 || v.Int32 != 8 {
		t.Fatalf("m43 第三值恒 8: %+v", v)
	}
	if v, ok := message.Values[4].ExactInt32(); !ok || v != 2 {
		t.Fatalf("m43 模式: %+v", message.Values[4])
	}
	if v := message.Values[5]; v.Type != 6 || v.Text != "funnpcborn003035" {
		t.Fatalf("m43 模板名应窄串: %+v", v)
	}
	if v := message.Values[6]; v.Type != 7 || v.Text != "镖头" {
		t.Fatalf("m43 自定名应宽串: %+v", v)
	}

	// 模式 0 形（官服另一见值）可同构编码。
	if _, err = NpcTalkFrame(obj, own, "escort_talk", 0, "funnpcborn003035", "镖头"); err != nil {
		t.Fatalf("m43 模式 0: %v", err)
	}
}

// TestFleeInNightFrames m659 两形（遁入永夜 12174.528 / 12189.786）。
func TestFleeInNightFrames(t *testing.T) {
	// 九值形：1e 0a00 | 02 659 | 02×9 = [0,20,0,0,0,0,0,1,0]。
	frame, err := FleeInNightStateFrame(20)
	assertActivityFrame(t, frame, err,
		"1e0a000293020000020000000002140000000200000000020000000002000000000200000000020000000002010000000200000000",
		"m659 九值形 [0,20,0,0,0,0,0,1,0]（官服 12174.528）")
	message, err := ParseCustomMessage(frame)
	if err != nil || len(message.Values) != 10 {
		t.Fatalf("m659 九值形解码: %v %+v", err, message)
	}
	if id, ok := message.Values[0].ExactInt32(); !ok || id != 659 {
		t.Fatalf("m659 消息号: %+v", message.Values[0])
	}
	for i, want := range []int32{0, 20, 0, 0, 0, 0, 0, 1, 0} {
		if v, ok := message.Values[i+1].ExactInt32(); !ok || v != want || message.Values[i+1].Type != 2 {
			t.Fatalf("m659 第 %d 值 = %+v, want int32 %d", i+1, message.Values[i+1], want)
		}
	}

	// 单值形：1e 0200 | 02 659 | 02 1。
	frame, err = FleeInNightPingFrame()
	assertActivityFrame(t, frame, err,
		"1e020002930200000201000000",
		"m659 心跳 [1]（官服 12189.786）")
	message, err = ParseCustomMessage(frame)
	if err != nil || len(message.Values) != 2 {
		t.Fatalf("m659 心跳解码: %v %+v", err, message)
	}
	if v, ok := message.Values[1].ExactInt32(); !ok || v != 1 {
		t.Fatalf("m659 心跳值: %+v", message.Values[1])
	}
}

// TestLinkFrame 0x24 链接帧对拍官服运镖起步原字节（新号记录4 包 13083.503）：
// a 段 0e08ca05/0beb2c92、b 段 0e02eb47/0bf03607，尾 16 字节全 0（共 33B）。
func TestLinkFrame(t *testing.T) {
	frame := LinkFrame(0x0e08ca05, 0x0beb2c92, 0x0e02eb47, 0x0bf03607)
	if len(frame) != 33 {
		t.Fatalf("LinkFrame 长度 = %d, want 33", len(frame))
	}
	assertActivityFrame(t, frame, nil,
		"2405ca080e922ceb0b47eb020e0736f00b00000000000000000000000000000000",
		"0x24 链接（13083.503）")
	// 字段位与 UnlinkFrame 同族：obj/own 交错 u32 LE，尾 16 字节全 0。
	if frame[0] != 0x24 ||
		binary.LittleEndian.Uint32(frame[1:]) != 0x0e08ca05 ||
		binary.LittleEndian.Uint32(frame[5:]) != 0x0beb2c92 ||
		binary.LittleEndian.Uint32(frame[9:]) != 0x0e02eb47 ||
		binary.LittleEndian.Uint32(frame[13:]) != 0x0bf03607 {
		t.Fatalf("LinkFrame 身份段: %x", frame[:17])
	}
	if !bytes.Equal(frame[17:], make([]byte, 16)) {
		t.Fatalf("LinkFrame 尾 16 字节应全 0: %x", frame[17:])
	}
}
