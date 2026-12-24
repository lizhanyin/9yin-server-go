package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

// 存储形态 QuickLZ 流（9 字节头、未压缩）。
func qlzStored(raw []byte) []byte {
	src := make([]byte, 9+len(raw))
	src[0] = 0x02
	binary.LittleEndian.PutUint32(src[1:5], uint32(len(src)))
	binary.LittleEndian.PutUint32(src[5:9], uint32(len(raw)))
	copy(src[9:], raw)
	return src
}

// emit 一帧 S2C 信封 [op][QuickLZ 流]，返回输出行。
func emitEnvelope(op byte, body []byte) string {
	var out bytes.Buffer
	w := bufio.NewWriter(&out)
	emit(w, frame{dir: 1, b: append([]byte{op}, qlzStored(body)...)})
	_ = w.Flush()
	return out.String()
}

// 压缩族重映射：0x2A 内层＝视图加行体反复（0x18 去 op）、0x2E＝多对象属性体（0x2D 去 op）；
// 内层解不完整时只落一行 batch，不留半截行；明文 0x2B / 0x2D 不是信封。
func TestEnvelopeRemap(t *testing.T) {
	old := propTable
	propTable = []propEntry{{"ShopID", 3}}
	defer func() { propTable = old }()

	// [vid u16][row u16][n u16]{[idx u16][值]} × 2：位号 1 与 501（官服口径＝页×500+格+1）
	view := make([]byte, 0, 24)
	for _, row := range []uint16{1, 501} {
		view = binary.LittleEndian.AppendUint16(view, 61)
		view = binary.LittleEndian.AppendUint16(view, row)
		view = binary.LittleEndian.AppendUint16(view, 1)
		view = binary.LittleEndian.AppendUint16(view, 0)
		view = binary.LittleEndian.AppendUint32(view, uint32(row))
	}
	want := "0.000\tS2C\t0\tview\t0x18b\t61\trow=1\t{0=i:1}\n" +
		"0.000\tS2C\t0\tview\t0x18b\t61\trow=501\t{0=i:501}\n"
	if got := emitEnvelope(0x2A, view); got != want {
		t.Fatalf("0x2A 输出 =\n%s\n要\n%s", got, want)
	}
	// 第二行不带属性（n=0）：整包不算解开 → 只有一行 batch
	bad := append([]byte(nil), view...)
	binary.LittleEndian.PutUint16(bad[16:], 0)
	if got := emitEnvelope(0x2A, bad); strings.Count(got, "\n") != 1 || !strings.HasPrefix(got, "0.000\tS2C\t0\tbatch\t0x2A\t24\t") {
		t.Fatalf("0x2A 无属性行应只落 batch 行，得 %q", got)
	}

	// [k u16]{[obj u32][own u32][n u16]} × 2
	multi := make([]byte, 0, 26)
	multi = binary.LittleEndian.AppendUint16(multi, 2)
	for _, o := range []uint32{1, 3} {
		multi = binary.LittleEndian.AppendUint32(multi, o)
		multi = binary.LittleEndian.AppendUint32(multi, o+1)
		multi = binary.LittleEndian.AppendUint16(multi, 0)
	}
	want = "0.000\tS2C\t0\tmprop\t2\t00000001,00000002,{} 00000003,00000004,{}\n"
	if got := emitEnvelope(0x2E, multi); got != want {
		t.Fatalf("0x2E 输出 =\n%s\n要\n%s", got, want)
	}
	if got := emitEnvelope(0x2E, multi[:len(multi)-2]); !strings.Contains(got, "\tbatch\t0x2E\t") {
		t.Fatalf("0x2E 体不完整应落 batch 行，得 %q", got)
	}
	if envelopeOps[0x2B] || envelopeOps[0x2D] {
		t.Fatal("明文 0x2B / 0x2D 不该当信封")
	}
}

// 0x13 逐格：每格自带行号（行 u16 + 列 u8 + 值）。新号记录4 的 escort_record 八格更新实测 70 字节，
// 按表头单行号读会把第二格的列号读成行号。
func TestRecordCellUpdate(t *testing.T) {
	old := recTable
	recTable = []recSchema{{"escort_record", []byte{3, 3, 3, 3}}}
	defer func() { recTable = old }()

	cell := func(body []byte, row uint16, col byte, v int32) []byte {
		body = binary.LittleEndian.AppendUint16(body, row)
		return binary.LittleEndian.AppendUint32(append(body, col), uint32(v))
	}
	var head []byte
	head = append(head, 0x13, 0x00)
	head = binary.LittleEndian.AppendUint32(head, 0x0e08ca05)
	head = binary.LittleEndian.AppendUint32(head, 0x0beb2c92)
	head = binary.LittleEndian.AppendUint16(head, 0) // 表

	emitCells := func(count uint16, cells ...[]byte) string {
		var out bytes.Buffer
		w := bufio.NewWriter(&out)
		b := binary.LittleEndian.AppendUint16(head, count)
		for _, c := range cells {
			b = append(b, c...)
		}
		emit(w, frame{dir: 1, b: b})
		_ = w.Flush()
		return out.String()
	}
	mk := func(row uint16, col byte, v int32) []byte {
		return cell(nil, row, col, v)
	}
	got := emitCells(4, mk(0, 0, 10619), mk(0, 1, 432), mk(0, 2, 654), mk(0, 3, 14))
	if want := "0.000\tS2C\t0\trec\t0x13\t0\t0e08ca05\t0beb2c92\t0\tescort_record\t0\tc0=i:10619 c1=i:432 c2=i:654 c3=i:14\t\n"; got != want {
		t.Fatalf("单行四格：%q\n要\n%s", got, want)
	}
	if got := emitCells(2, mk(3, 1, 7), mk(5, 2, 9)); !strings.Contains(got, "\t3\tc1=i:7 r5:c2=i:9\t") {
		t.Fatalf("跨行两格：%q", got)
	}
}
