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
