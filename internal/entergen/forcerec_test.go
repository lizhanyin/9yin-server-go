package entergen

// forcerec_test.go 势力记录 ForceRec（forcerec.go）：表与官服抓包一致（行数、关键行、校验和、
// 势力号不重复）、记录下标 327、单行帧与官服帧逐字节相同、登录挂载序列里出整表。

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// 官服 完整引导-女 S#556 / #557（obj 350000f3 / own 102a）：ForceRec 行 0 / 行 1 的整帧。
const (
	forceRecRow0Official = "11 00 f3 00 00 35 2a 10 00 00 47 01 00 00 01 00 01 00 00 00"
	forceRecRow1Official = "11 00 f3 00 00 35 2a 10 00 00 47 01 01 00 01 00 02 00 01 00"
)

func TestForceRecTableMatchesOfficial(t *testing.T) {
	if len(forceRecPairs) != 320 {
		t.Fatalf("ForceRec 应有 320 行: %d", len(forceRecPairs))
	}
	// 官服分块推的接缝与几行要紧的：行 0 势力 1（迟谷 / 韩枫的 Force）标志 0＝敌对；
	// 行 59→60 是 539 / 540、125 是 1410（官服第二块的开头）、82 是 999（本服带武器又没写
	// Force 的 NPC 用的缺省势力号）。
	want := map[int][2]uint32{
		0: {1, 0}, 1: {2, 1}, 2: {101, 1}, 12: {401, 1}, 16: {91, 0}, 21: {501, 0},
		59: {539, 0}, 60: {540, 0}, 72: {699, 1}, 82: {999, 1}, 125: {1410, 0}, 188: {841, 1}, 189: {842, 1},
	}
	for row, pair := range want {
		if got := forceRecPairs[row]; got != pair {
			t.Errorf("行 %d = %v，官服是 %v", row, got, pair)
		}
	}
	sum, seen := 0, map[uint32]bool{}
	for row, pair := range forceRecPairs {
		if pair[1] > 1 {
			t.Errorf("行 %d 标志 = %d，官服只有 0 / 1", row, pair[1])
		}
		if seen[pair[0]] {
			t.Errorf("势力号 %d 重复（行 %d）", pair[0], row)
		}
		seen[pair[0]] = true
		sum += int(pair[0])*10 + int(pair[1])
	}
	if sum != 2486810 {
		t.Errorf("全表校验和 = %d，官服样本是 2486810", sum)
	}
}

func TestForceRecFrameBytesOfficial(t *testing.T) {
	index := clientdata.MustRecordIndexByName("ForceRec")
	if index != 327 {
		t.Fatalf("ForceRec 记录下标 = %d，官服帧里是 327", index)
	}
	for row, want := range map[uint16][]byte{
		0: forceRecHex(t, forceRecRow0Official), 1: forceRecHex(t, forceRecRow1Official),
	} {
		frame, err := RecordAddRowFrame(0x350000f3, 0x102a, index, row,
			[]RecordCell{RecordInt(forceRecPairs[row][0]), RecordInt(forceRecPairs[row][1])})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(frame, want) {
			t.Errorf("行 %d 帧 = % x，官服 = % x", row, frame, want)
		}
	}

	// 行源出的前两帧与上面逐字节相同（列序、对象号 / 拥有者号、行号都走的是 forceRecRows）。
	ctx := testContext(t)
	ctx.Identity = Identity{ObjectID: 0x350000f3, OwnerID: 0x102a}
	source, err := forceRecRows(ctx, index)
	if err != nil || len(source) != len(forceRecPairs) {
		t.Fatalf("行源应出 %d 帧: %d %v", len(forceRecPairs), len(source), err)
	}
	for row, want := range map[int][]byte{0: forceRecHex(t, forceRecRow0Official), 1: forceRecHex(t, forceRecRow1Official)} {
		if !bytes.Equal(source[row], want) {
			t.Errorf("行源出的行 %d 帧 = % x，官服 = % x", row, source[row], want)
		}
	}

	// 登录挂载序列里出整表：320 帧、帧帧是 ForceRec、行号 0..319 接续、带的是玩家的对象号与拥有者号。
	ctx = testContext(t)
	frames, err := MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[uint16]bool{}
	for _, frame := range frames {
		if len(frame) < 16 || frame[0] != 0x11 || binary.LittleEndian.Uint16(frame[10:]) != index {
			continue
		}
		row := binary.LittleEndian.Uint16(frame[12:])
		if rows[row] || binary.LittleEndian.Uint32(frame[2:]) != ctx.Identity.ObjectID ||
			binary.LittleEndian.Uint32(frame[6:]) != ctx.Identity.OwnerID || binary.LittleEndian.Uint16(frame[14:]) != 1 {
			t.Fatalf("ForceRec 行 %d 重复或不是玩家域单行帧: % x", row, frame)
		}
		rows[row] = true
	}
	if len(rows) != len(forceRecPairs) {
		t.Fatalf("挂载序列里 ForceRec 应有 %d 行，得 %d", len(forceRecPairs), len(rows))
	}
	for row := uint16(0); int(row) < len(forceRecPairs); row++ {
		if !rows[row] {
			t.Fatalf("挂载序列里缺 ForceRec 行 %d", row)
		}
	}
}

// forceRecHex 「11 00 …」形式的帧字节。
func forceRecHex(t *testing.T, text string) []byte {
	t.Helper()
	out, err := hex.DecodeString(strings.ReplaceAll(text, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return out
}
