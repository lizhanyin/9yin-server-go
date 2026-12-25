// pcapframes：pcapng → 全帧解码转储（TSV），供本目录的 Python 脚本做逐帧取证。
//
// 与 tools/pcapevents 的差别：这里把视图族（0x15 建视图 / 0x16 删视图 / 0x17 视图属性 /
// 0x18 加行 / 0x19 删行 / 0x2B 换位）、压缩信封（0x27–0x30，内层自定义消息流 / 0x0D 物化 /
// 0x11 记录行）一并解开；属性表与记录表优先用抓包自己的 S2C 0x09 / 0x0A，没有时用
// -tables 指定的另一份抓包的。成帧与解密用 internal/net（与 pcapdump 同一套）。
//
// 用法：go run ./tools/pcapframes -in a.pcapng -out a.tsv [-tables b.pcapng] [-port 7072]
//
//	python -I tools/pcapframes/export.py <out_dir> <标签=d.tsv> …   （见 export.py 文件头）
//
// 每行：ts \t dir \t idx \t kind \t payload…
//
//	proptable  idx type name             属性表（S2C 0x09）
//	rectable   idx name coltypes         记录 schema（S2C 0x0A），coltypes 逗号分隔
//	custom     msgid values…             自定义消息（C2S 0x0A 信封 / S2C 0x1E / 0x27 内层流）
//	prop       obj own {props}           0x10 单对象属性
//	mprop      k {obj,own,props}…        0x2D 多对象属性
//	view       op vid extra {props}      视图族（extra：cap=N / row=N / swap=a,b；op 带 b 后缀＝压缩族内层）
//	rec        op sub obj own rec name row cells    记录族 0x11/0x12/0x13/0x14
//	objcreate  obj own x y z o {props}   0x0D 物化（明文）与 0x28 内层
//	batch      op len hex                压缩信封解不出内层结构时的明文体（前 512 字节）
//	plain      op len hex                其余帧（前 96 字节）
package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/fssolorobot"
	net "github.com/lizhanyin/9yin-server-go/internal/net"
)

type segRun struct {
	seq  uint32
	abs  uint64
	syn  bool
	port uint16 // 代号（同一客户端端口再见 SYN 另起一代）
	b    []byte
}

type frame struct {
	ts  float64
	dir int
	idx int
	b   []byte
}

type propEntry struct {
	name string
	code byte
}

type recSchema struct {
	name string
	cols []byte
}

var (
	propTable []propEntry
	recTable  []recSchema
)

func main() {
	in := flag.String("in", "", "pcapng")
	out := flag.String("out", "", "tsv")
	tables := flag.String("tables", "", "另一份抓包（取 0x09/0x0A 表）")
	peek := flag.String("peek", "", "调试：op=0xNN:N 打印该 op 前 N 个压缩信封的明文体 hex 后退出")
	port := flag.Int("port", 7072, "服务端口")
	tablesPort := flag.Int("tables-port", 0, "-tables 抓包的服务端口（跨服线没有登录表时借本服线的表；缺省同 -port）")
	flag.Parse()
	if *in == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "need -in and -out")
		os.Exit(2)
	}
	frames := load(*in, *port)
	if len(frames) > 0 {
		t0 = frames[0].ts
	}
	if !grabTables(frames) {
		tp := *tablesPort
		if tp == 0 {
			tp = *port
		}
		if *tables == "" {
			fmt.Fprintln(os.Stderr, "warn: no 0x09/0x0A in capture and no -tables")
		} else if !grabTables(load(*tables, tp)) {
			fmt.Fprintln(os.Stderr, "warn: -tables capture has no 0x09/0x0A either")
		}
	}
	fmt.Fprintf(os.Stderr, "%s: frames=%d props=%d recs=%d\n", *in, len(frames), len(propTable), len(recTable))
	if *peek != "" {
		peekFrames(frames, *peek)
		return
	}
	f, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<22)
	defer w.Flush()
	for i, p := range propTable {
		fmt.Fprintf(w, "0\tS2C\t%d\tproptable\t%d\t%d\t%s\n", i, i, p.code, p.name)
	}
	for i, r := range recTable {
		cs := make([]string, len(r.cols))
		for j, c := range r.cols {
			cs[j] = strconv.Itoa(int(c))
		}
		fmt.Fprintf(w, "0\tS2C\t%d\trectable\t%d\t%s\t%s\n", i, i, r.name, strings.Join(cs, ","))
	}
	for _, fr := range frames {
		emit(w, fr)
	}
	// 借别线的表时看这个数：0 全部恰好耗尽说明表的线型与这条线一致
	fmt.Fprintf(os.Stderr, "0x10 props decoded=%d trailing=%d\n", propDecoded, propTrailing)
}

// ---------- pcapng → 帧 ----------

func load(path string, port int) []frame {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	linkType := -1
	tsres := 6.0
	type key struct {
		cport uint16
		dir   int
	}
	streams := map[key][]segRun{}
	for off := 0; off+12 <= len(data); {
		blkType := binary.LittleEndian.Uint32(data[off:])
		blkLen := int(binary.LittleEndian.Uint32(data[off+4:]))
		if blkLen < 12 || off+blkLen > len(data) {
			break
		}
		body := data[off+8 : off+blkLen-4]
		switch blkType {
		case 0x00000001:
			if len(body) >= 2 {
				linkType = int(binary.LittleEndian.Uint16(body))
			}
			po := 8
			for po+4 <= len(body) {
				code, ln := int(binary.LittleEndian.Uint16(body[po:])), int(binary.LittleEndian.Uint16(body[po+2:]))
				if code == 0 {
					break
				}
				if code == 9 && ln >= 1 {
					if b := body[po+4]; b&0x80 != 0 {
						tsres = math.Pow(2, float64(b&0x7f))
					} else {
						tsres = math.Pow(10, float64(b&0x7f))
					}
				}
				po += 4 + ((ln + 3) & ^3)
			}
		case 0x00000006:
			if len(body) < 20 {
				break
			}
			raw := uint64(binary.LittleEndian.Uint32(body[4:]))<<32 | uint64(binary.LittleEndian.Uint32(body[8:]))
			ts := float64(raw) / tsres
			capLen := int(binary.LittleEndian.Uint32(body[12:]))
			if 20+capLen > len(body) {
				break
			}
			pkt := body[20 : 20+capLen]
			var ip []byte
			switch linkType {
			case 1:
				if len(pkt) >= 14 && binary.BigEndian.Uint16(pkt[12:]) == 0x0800 {
					ip = pkt[14:]
				}
			case 101:
				ip = pkt
			}
			if len(ip) < 20 || ip[0]>>4 != 4 || ip[9] != 6 {
				break
			}
			ihl := int(ip[0]&0xf) * 4
			// 以太网最小帧填充不属于 IP 包：按 IP 总长截断
			if total := int(binary.BigEndian.Uint16(ip[2:])); total >= ihl && total <= len(ip) {
				ip = ip[:total]
			}
			tcp := ip[ihl:]
			if len(tcp) < 20 {
				break
			}
			sp, dp := binary.BigEndian.Uint16(tcp), binary.BigEndian.Uint16(tcp[2:])
			doff := int(tcp[12]>>4) * 4
			if len(tcp) < doff {
				break
			}
			var dir int
			var cport uint16
			switch {
			case int(dp) == port && int(sp) != port:
				dir, cport = 0, sp
			case int(sp) == port && int(dp) != port:
				dir, cport = 1, dp
			default:
				break // 只跳出 switch，循环尾仍推进 off
			}
			payload := append([]byte(nil), tcp[doff:]...)
			streams[key{cport, dir}] = append(streams[key{cport, dir}], segRun{
				seq: binary.BigEndian.Uint32(tcp[4:]), abs: uint64(math.Round(ts * 1e6)),
				syn: tcp[13]&0x02 != 0 && tcp[13]&0x10 == 0, b: payload,
			})
		}
		off += blkLen
	}
	var frames []frame
	keys := make([]key, 0, len(streams))
	for k := range streams {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].cport != keys[j].cport {
			return keys[i].cport < keys[j].cport
		}
		return keys[i].dir < keys[j].dir
	})
	for _, k := range keys {
		segs := streams[k]
		sort.Slice(segs, func(i, j int) bool { return segs[i].abs < segs[j].abs })
		// 每个不带 ACK 的 SYN 起一代（抓包从连接中途开始时，首个 SYN 之前的段算第 0 代）：
		// 同一客户端端口被多次连接复用时，两代的序号空间不能混拼
		gen := 0
		for i := range segs {
			if segs[i].syn {
				gen++
			}
			segs[i].port = uint16(gen)
		}
		for g := 0; g <= gen; g++ {
			var mine []segRun
			for _, s := range segs {
				if s.port == uint16(g) && len(s.b) > 0 {
					mine = append(mine, s)
				}
			}
			frames = append(frames, decode(k.dir, mine)...)
		}
	}
	sort.SliceStable(frames, func(i, j int) bool {
		if frames[i].ts != frames[j].ts {
			return frames[i].ts < frames[j].ts
		}
		return frames[i].dir < frames[j].dir
	})
	for i := range frames {
		frames[i].idx = i
	}
	return frames
}

// reassemble 一条流的段按 seq 拼成字节流（每个字节带绝对时间戳）。同序号重复段
// 先到先得（pcapdump 同款：先到的零让给后到的真数据）；序号空洞填零续解。
func reassemble(segs []segRun) (data []byte, abs []uint64) {
	sort.Slice(segs, func(i, j int) bool { return seqDelta(segs[i].seq, segs[j].seq) < 0 })
	var expect uint32
	first := true
	for _, s := range segs {
		d := s.b
		if first {
			expect, first = s.seq, false
		} else if s.seq != expect {
			if dd := seqDelta(s.seq, expect); dd < 0 {
				skip := int(-dd)
				if skip >= len(d) {
					continue
				}
				d = d[skip:]
			} else {
				// 序号空洞填零续解；空洞过大（两代序号串了）就丢掉后到的这一段
				if dd > 1<<24 {
					expect = s.seq
					data = append(data, d...)
					for range d {
						abs = append(abs, s.abs)
					}
					expect += uint32(len(d))
					continue
				}
				for i := int32(0); i < dd; i++ {
					data = append(data, 0)
					abs = append(abs, s.abs)
				}
				expect = s.seq
			}
		}
		data = append(data, d...)
		for range d {
			abs = append(abs, s.abs)
		}
		expect += uint32(len(d))
	}
	return data, abs
}

func decode(dir int, segs []segRun) []frame {
	stream, tsArr := reassemble(segs)
	if len(stream) == 0 {
		return nil
	}
	f, err := net.NewEscapeFramer(&byteReader{b: stream}, net.DefaultMaxFrameSize)
	if err != nil {
		return nil
	}
	cipher := net.NewXorCipher(net.NewKey(net.InitialKeyValue))
	var frames []frame
	pos := 0
	for i := 0; ; i++ {
		wire, err := f.ReadFrame()
		if err != nil {
			break
		}
		wireLen := len(wire) + bytesCount(wire, 0xEE) + 2
		end := min(max(pos+wireLen-1, 0), len(tsArr)-1)
		plain := cipher.Decode(wire)
		if len(plain) > 0 {
			frames = append(frames, frame{ts: float64(tsArr[end]) / 1e6, dir: dir, idx: i, b: plain})
		}
		pos += wireLen
	}
	return frames
}

func seqDelta(a, b uint32) int32 {
	d := int64(a) - int64(b)
	if d > 1<<31 {
		d -= 1 << 32
	}
	if d < -(1 << 31) {
		d += 1 << 32
	}
	return int32(d)
}

func bytesCount(b []byte, v byte) int {
	n := 0
	for _, x := range b {
		if x == v {
			n++
		}
	}
	return n
}

type byteReader struct {
	b   []byte
	off int
}

func (r *byteReader) Write(p []byte) (int, error) { return len(p), nil }
func (r *byteReader) Read(p []byte) (int, error) {
	if r.off >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.off:])
	r.off += n
	return n, nil
}

// ---------- 表 ----------

// grabTables 从帧流里取 S2C 0x09 属性表与 0x0A 记录表（取最后一次完整的）。
func grabTables(frames []frame) bool {
	got := false
	for _, fr := range frames {
		if fr.dir != 1 || len(fr.b) < 3 {
			continue
		}
		switch fr.b[0] {
		case 0x09:
			n := int(binary.LittleEndian.Uint16(fr.b[1:]))
			o, es := 3, []propEntry{}
			for j := 0; j < n && o < len(fr.b); j++ {
				z := o
				for z < len(fr.b) && fr.b[z] != 0 {
					z++
				}
				if z+1 >= len(fr.b) {
					break
				}
				es = append(es, propEntry{string(fr.b[o:z]), fr.b[z+1]})
				o = z + 2
			}
			if len(es) == n && n > 0 {
				propTable = es
				got = true
			}
		case 0x0A:
			n := int(binary.LittleEndian.Uint16(fr.b[1:]))
			o, es := 3, []recSchema{}
			for j := 0; j < n && o < len(fr.b); j++ {
				z := o
				for z < len(fr.b) && fr.b[z] != 0 {
					z++
				}
				if z+3 > len(fr.b) {
					break
				}
				cols := int(binary.LittleEndian.Uint16(fr.b[z+1:]))
				if cols < 0 || z+3+cols > len(fr.b) {
					break
				}
				es = append(es, recSchema{string(fr.b[o:z]), append([]byte(nil), fr.b[z+3:z+3+cols]...)})
				o = z + 3 + cols
			}
			if len(es) == n && n > 0 {
				recTable = es
				got = true
			}
		}
	}
	return got
}

func propCode(idx int) byte {
	if idx >= 0 && idx < len(propTable) {
		return propTable[idx].code
	}
	return 0
}

func recName(idx int) string {
	if idx >= 0 && idx < len(recTable) {
		return recTable[idx].name
	}
	return fmt.Sprintf("rec%d", idx)
}

// ---------- 值 ----------

// val 解一个线型值，返回编码串与宽度；解不出返回 ("?", 0)。
func val(b []byte, o int, t byte) (string, int) {
	if o >= len(b) {
		return "?", 0
	}
	le := binary.LittleEndian
	switch t {
	case 1:
		return fmt.Sprintf("b:%d", b[o]), 1
	case 2:
		if o+2 > len(b) {
			return "?", 0
		}
		return fmt.Sprintf("u:%d", le.Uint16(b[o:])), 2
	case 3:
		if o+4 > len(b) {
			return "?", 0
		}
		return fmt.Sprintf("i:%d", int32(le.Uint32(b[o:]))), 4
	case 4:
		if o+8 > len(b) {
			return "?", 0
		}
		return fmt.Sprintf("I:%d", int64(le.Uint64(b[o:]))), 8
	case 5:
		if o+4 > len(b) {
			return "?", 0
		}
		return fmt.Sprintf("f:%g", math.Float32frombits(le.Uint32(b[o:]))), 4
	case 6:
		if o+8 > len(b) {
			return "?", 0
		}
		return fmt.Sprintf("d:%g", math.Float64frombits(le.Uint64(b[o:]))), 8
	case 7:
		return valText(b, o, false)
	case 8:
		return valText(b, o, true)
	case 9:
		if o+8 > len(b) {
			return "?", 0
		}
		v := le.Uint64(b[o:])
		return fmt.Sprintf("o:%08x/%08x", uint32(v), uint32(v>>32)), 8
	}
	return "?", 0
}

func valText(b []byte, o int, wide bool) (string, int) {
	if o+4 > len(b) {
		return "?", 0
	}
	ln := int(binary.LittleEndian.Uint32(b[o:]))
	if ln < 1 || o+4+ln > len(b) {
		return "?", 0
	}
	enc := b[o+4 : o+4+ln]
	if wide {
		if ln < 2 || ln%2 != 0 {
			return "?", 0
		}
		units := make([]uint16, 0, ln/2-1)
		for p := 0; p+1 < ln-1; p += 2 {
			units = append(units, binary.LittleEndian.Uint16(enc[p:]))
		}
		return "w:" + string(utf16.Decode(units)), 4 + ln
	}
	return "s:" + strings.TrimSuffix(string(enc), "\x00"), 4 + ln
}

// tval 解一个 TVarList 值（自定义消息的 tag 编码，与属性表线型是两套）：
// 2=int32 3=int64 4=f32 5=f64 6=窄串 7=宽串 8=object；解不出返回 ("?", 0)。
func tval(b []byte, o int, tag byte) (string, int) {
	le := binary.LittleEndian
	switch tag {
	case 2:
		if o+4 > len(b) {
			return "?", 0
		}
		return fmt.Sprintf("i:%d", int32(le.Uint32(b[o:]))), 4
	case 3:
		if o+8 > len(b) {
			return "?", 0
		}
		return fmt.Sprintf("I:%d", int64(le.Uint64(b[o:]))), 8
	case 4:
		if o+4 > len(b) {
			return "?", 0
		}
		return fmt.Sprintf("f:%g", math.Float32frombits(le.Uint32(b[o:]))), 4
	case 5:
		if o+8 > len(b) {
			return "?", 0
		}
		return fmt.Sprintf("d:%g", math.Float64frombits(le.Uint64(b[o:]))), 8
	case 6:
		return tvalText(b, o, false)
	case 7:
		return tvalText(b, o, true)
	case 8:
		if o+8 > len(b) {
			return "?", 0
		}
		v := le.Uint64(b[o:])
		return fmt.Sprintf("o:%08x/%08x", uint32(v), uint32(v>>32)), 8
	}
	return "?", 0
}

func tvalText(b []byte, o int, wide bool) (string, int) {
	if o+4 > len(b) {
		return "?", 0
	}
	ln := int(binary.LittleEndian.Uint32(b[o:]))
	if ln < 1 || o+4+ln > len(b) {
		return "?", 0
	}
	enc := b[o+4 : o+4+ln]
	if wide {
		if ln < 2 || ln%2 != 0 {
			return "?", 0
		}
		units := make([]uint16, 0, ln/2)
		for p := 0; p+1 < ln; p += 2 {
			units = append(units, binary.LittleEndian.Uint16(enc[p:]))
		}
		return "w:" + string(utf16.Decode(units[:len(units)-1])), 4 + ln
	}
	return "s:" + strings.TrimSuffix(string(enc), "\x00"), 4 + ln
}

// typed 解 TVarList 值序列 [tag 值]×n，返回编码串数组；任一解不出返回 nil。
func typed(b []byte, o, n int) []string {
	out := make([]string, 0, n)
	for j := 0; j < n; j++ {
		if o >= len(b) {
			return nil
		}
		tag := b[o]
		o++
		s, w := tval(b, o, tag)
		if w == 0 {
			return nil
		}
		o += w
		out = append(out, s)
	}
	return out
}

// props 解 {下标 u16, 值}×n，返回 "{i:t:v …}" 与消耗字节；解不出返回 ("", 0)。
func props(b []byte, o, n int) (string, int) {
	start := o
	var sb strings.Builder
	sb.WriteByte('{')
	for j := 0; j < n; j++ {
		if o+2 > len(b) {
			return "", 0
		}
		idx := int(binary.LittleEndian.Uint16(b[o:]))
		o += 2
		s, w := val(b, o, propCode(idx))
		if w == 0 {
			return "", 0
		}
		o += w
		if j > 0 {
			sb.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%d=%s", idx, s)
	}
	sb.WriteByte('}')
	return sb.String(), o - start
}

// ---------- 输出 ----------

type emitter struct {
	w  *bufio.Writer
	fr frame
}

var t0 float64 // 首帧绝对秒：输出一律用相对秒

var propDecoded, propTrailing int // 0x10 解出的帧数 / 其中属性串没有恰好耗尽帧体的帧数

func (e *emitter) line(kind string, a ...any) {
	d := "C2S"
	if e.fr.dir == 1 {
		d = "S2C"
	}
	fmt.Fprintf(e.w, "%.3f\t%s\t%d\t%s", e.fr.ts-t0, d, e.fr.idx, kind)
	for _, v := range a {
		s := fmt.Sprint(v)
		s = strings.NewReplacer("\t", "\\t", "\n", "\\n", "\r", "\\r").Replace(s)
		fmt.Fprintf(e.w, "\t%s", s)
	}
	fmt.Fprintln(e.w)
}

func hexHead(b []byte, n int) string {
	var sb strings.Builder
	for i, x := range b {
		if i >= n {
			break
		}
		if i > 0 {
			sb.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%02x", x)
	}
	return sb.String()
}

func (e *emitter) plain() {
	e.line("plain", fmt.Sprintf("0x%02X", e.fr.b[0]), len(e.fr.b), hexHead(e.fr.b, 96))
}

func emit(w *bufio.Writer, fr frame) {
	e := &emitter{w: w, fr: fr}
	b := fr.b
	if len(b) == 0 {
		return
	}
	op := b[0]
	// 压缩信封：[op][QuickLZ flags 字节][流]。flags 低两位同 QuickLZ（bit0 压缩、bit1 九字节头），
	// 高位是模式号（0x46 明文 / 0x47 压缩），解压器不看。重映射对只有 {0x27,0x28,0x29,0x2A,
	// 0x2C,0x2E,0x30}；0x2B（换位）/ 0x2D（多对象属性）是明文 op，不能拿来试解压。
	if envelopeOps[op] && len(b) >= 10 && b[1]&3 != 0 {
		if body := unwrapEnvelope(b); body != nil {
			// 内层解到一半失败时不能留下半截行：先写进暂存，整包解开才落盘
			var tmp bytes.Buffer
			te := bufio.NewWriter(&tmp)
			if emitBatch(&emitter{w: te, fr: fr}, op, body) {
				_ = te.Flush()
				_, _ = w.WriteString(tmp.String())
				return
			}
			e.line("batch", fmt.Sprintf("0x%02X", op), len(body), hexHead(body, 512))
			return
		}
	}
	switch op {
	case 0x09:
		if fr.dir == 1 {
			e.plain() // 表已在文件头输出
			return
		}
	case 0x10:
		if fr.dir == 1 && len(b) >= 12 {
			if ps, wd := props(b, 12, int(binary.LittleEndian.Uint16(b[10:]))); wd > 0 {
				propDecoded++
				if 12+wd != len(b) {
					propTrailing++
				}
				e.line("prop", fmt.Sprintf("%08x", binary.LittleEndian.Uint32(b[2:])), fmt.Sprintf("%08x", binary.LittleEndian.Uint32(b[6:])), ps)
				return
			}
		}
	case 0x2D:
		if fr.dir == 1 && len(b) >= 3 {
			k := int(binary.LittleEndian.Uint16(b[1:]))
			o := 3
			parts := make([]string, 0, k)
			for j := 0; j < k; j++ {
				if o+10 > len(b) {
					parts = nil
					break
				}
				obj := binary.LittleEndian.Uint32(b[o:])
				own := binary.LittleEndian.Uint32(b[o+4:])
				n := int(binary.LittleEndian.Uint16(b[o+8:]))
				ps, wd := props(b, o+10, n)
				if wd == 0 && n > 0 {
					parts = nil
					break
				}
				o += 10 + wd
				parts = append(parts, fmt.Sprintf("{%08x,%08x,%s}", obj, own, ps))
			}
			if parts != nil {
				e.line("mprop", k, strings.Join(parts, " "))
				return
			}
		}
	case 0x15:
		if len(b) >= 7 {
			vid, cap := binary.LittleEndian.Uint16(b[1:]), binary.LittleEndian.Uint16(b[3:])
			ps, _ := props(b, 7, int(binary.LittleEndian.Uint16(b[5:])))
			e.line("view", "0x15", vid, fmt.Sprintf("cap=%d", cap), ps)
			return
		}
	case 0x16:
		if len(b) >= 3 {
			e.line("view", "0x16", binary.LittleEndian.Uint16(b[1:]), "", "{}")
			return
		}
	case 0x17:
		if len(b) >= 5 {
			vid := binary.LittleEndian.Uint16(b[1:])
			ps, _ := props(b, 5, int(binary.LittleEndian.Uint16(b[3:])))
			e.line("view", "0x17", vid, "", ps)
			return
		}
	case 0x18:
		if fr.dir == 1 && len(b) >= 7 {
			vid, row := binary.LittleEndian.Uint16(b[1:]), binary.LittleEndian.Uint16(b[3:])
			ps, _ := props(b, 7, int(binary.LittleEndian.Uint16(b[5:])))
			e.line("view", "0x18", vid, fmt.Sprintf("row=%d", row), ps)
			return
		}
	case 0x19:
		if len(b) >= 5 {
			e.line("view", "0x19", binary.LittleEndian.Uint16(b[1:]), fmt.Sprintf("row=%d", binary.LittleEndian.Uint16(b[3:])), "{}")
			return
		}
	case 0x2B:
		if len(b) >= 7 {
			e.line("view", "0x2B", binary.LittleEndian.Uint16(b[1:]),
				fmt.Sprintf("swap=%d,%d", binary.LittleEndian.Uint16(b[3:]), binary.LittleEndian.Uint16(b[5:])), "{}")
			return
		}
	case 0x0B:
		// 建场景对象：[场景对象号 u32][玩家新对象号 u32][玩家属主号 u32][n u16][属性]（官服 clonetl003 实测）
		if fr.dir == 1 && len(b) >= 15 {
			n := int(binary.LittleEndian.Uint16(b[13:]))
			ps, wd := props(b, 15, n)
			if wd > 0 || n == 0 {
				e.line("scene", "0x0B", fmt.Sprintf("%08x", binary.LittleEndian.Uint32(b[1:])),
					fmt.Sprintf("%08x", binary.LittleEndian.Uint32(b[5:])), fmt.Sprintf("%08x", binary.LittleEndian.Uint32(b[9:])), ps)
				return
			}
		}
	case 0x0F:
		// 场景对象属性：[n u16][属性]
		if fr.dir == 1 && len(b) >= 3 {
			ps, wd := props(b, 3, int(binary.LittleEndian.Uint16(b[1:])))
			if wd > 0 {
				e.line("scene", "0x0F", ps)
				return
			}
		}
	case 0x0D:
		if fr.dir == 1 {
			if s, ok := objCreate(b[1:]); ok && s.consume == len(b)-1 {
				e.line("objcreate", s.obj, s.own, s.pos, s.ps)
				return
			}
		}
	case 0x1E:
		if fr.dir == 1 {
			if vs := typed(b, 3, int(binary.LittleEndian.Uint16(b[1:]))); vs != nil && len(vs) >= 1 && strings.HasPrefix(vs[0], "i:") {
				id, _ := strconv.Atoi(vs[0][2:])
				e.line("custom", id, strings.Join(vs[1:], " "))
				return
			}
		}
	case 0x0A:
		if fr.dir == 1 {
			e.plain() // 记录 schema 表
			return
		}
		if len(b) >= 24 {
			if vs := typed(b, 23, int(binary.LittleEndian.Uint16(b[21:]))); vs != nil && len(vs) >= 1 && strings.HasPrefix(vs[0], "i:") {
				id, _ := strconv.Atoi(vs[0][2:])
				e.line("custom", id, strings.Join(vs[1:], " "))
				return
			}
		}
	}
	if fr.dir == 1 {
		if emitRecord(e) {
			return
		}
	}
	e.plain()
}

type objCreateRes struct {
	obj, own string
	pos, ps  string
	consume  int
}

// unwrapEnvelope 解 [op][QuickLZ 流] 的明文体（压缩与原样存储两种都走 QLZDecompress）；
// 不是信封或解压失败返回 nil。明文体上限 16 MiB。
func unwrapEnvelope(b []byte) []byte {
	if len(b) < 10 {
		return nil
	}
	d, err := fssolorobot.QLZSizeDecompressed(b[1:])
	if err != nil || d < 0 || d > 1<<24 {
		return nil
	}
	body := make([]byte, d)
	n, err := fssolorobot.QLZDecompress(b[1:], body)
	if err != nil || n != d {
		return nil
	}
	return body
}

// objCreate 解 0x0D / 0x28 物化体（去 op 字节）。头长按候选逐个试：玩家 0x0D 是
// [obj][own][x y z orient][保留 36][n u16]＝62；0x28 建档帧是 [obj][own][12×f32 变换块]
// [flags u32][n u16]＝62（npcfeed/frame.go）；官服旁观者建档帧实测头长 78（变换块后多
// 16 字节）。哪种头长能让属性串恰好解到 stop 之前就用哪种。
func objCreateHeads() []int { return []int{62, 78, 46} }

func objCreateAt(b []byte, head int) (objCreateRes, bool) {
	if len(b) < head {
		return objCreateRes{}, false
	}
	n := int(binary.LittleEndian.Uint16(b[head-2:]))
	ps, wd := props(b, head, n)
	if wd == 0 && n > 0 {
		return objCreateRes{}, false
	}
	f := func(o int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(b[o:])) }
	return objCreateRes{
		obj: fmt.Sprintf("%08x", binary.LittleEndian.Uint32(b)), own: fmt.Sprintf("%08x", binary.LittleEndian.Uint32(b[4:])),
		pos: fmt.Sprintf("%g %g %g %g", f(8), f(12), f(16), f(20)), ps: ps, consume: head + wd,
	}, true
}

// objCreate 单体：任一候选头长解出即返回。
func objCreate(b []byte) (objCreateRes, bool) {
	for _, head := range objCreateHeads() {
		if r, ok := objCreateAt(b, head); ok {
			return r, true
		}
	}
	return objCreateRes{}, false
}

// objCreateBatch 整份压缩信封体是若干物化体连排：固定一种头长把整份解到最后一字节才算。
// 前面已解出的行不在这里输出——返回头长与各行，调用方再打。
func objCreateBatch(body []byte) (int, []objCreateRes, bool) {
	for _, head := range objCreateHeads() {
		o := 0
		var out []objCreateRes
		ok := true
		for o < len(body) {
			r, good := objCreateAt(body[o:], head)
			if !good || r.consume == 0 {
				ok = false
				break
			}
			out = append(out, r)
			o += r.consume
		}
		if ok && len(out) > 0 {
			return head, out, true
		}
	}
	return 0, nil, false
}

// emitRecord 记录族明文帧：0x11 加行 / 0x12 删行 / 0x13 逐格 / 0x14 挂载。
func emitRecord(e *emitter) bool {
	b := e.fr.b
	if len(b) < 12 {
		return false
	}
	op, sub := b[0], b[1]
	obj, own := fmt.Sprintf("%08x", binary.LittleEndian.Uint32(b[2:])), fmt.Sprintf("%08x", binary.LittleEndian.Uint32(b[6:]))
	rec := int(binary.LittleEndian.Uint16(b[10:]))
	name := recName(rec)
	switch op {
	case 0x11:
		if len(b) < 16 {
			return false
		}
		row, rows := int(binary.LittleEndian.Uint16(b[12:])), int(binary.LittleEndian.Uint16(b[14:]))
		o := 16
		var sb strings.Builder
		for r := 0; r < rows; r++ {
			fmt.Fprintf(&sb, "r%d:{", row+r)
			if rec < len(recTable) {
				for c, ct := range recTable[rec].cols {
					s, w := val(b, o, ct)
					if w == 0 {
						return false
					}
					o += w
					if c > 0 {
						sb.WriteByte(' ')
					}
					fmt.Fprintf(&sb, "c%d=%s", c, s)
				}
			}
			sb.WriteString("} ")
		}
		e.line("rec", "0x11", sub, obj, own, rec, name, row, strings.TrimSpace(sb.String()), hexTail(b, o))
		return true
	case 0x12:
		e.line("rec", "0x12", sub, obj, own, rec, name, binary.LittleEndian.Uint16(b[12:]))
		return true
	case 0x13:
		// 每格自带行号（行 u16 + 列 u8 + 值）：新号记录4 的 escort_record 八格更新 = 14 + 8×7 字节，
		// 按表头单行号读会把第二格的列号读成行号。
		if len(b) < 14 {
			return false
		}
		count := int(binary.LittleEndian.Uint16(b[12:]))
		row := -1
		o := 14
		var sb strings.Builder
		for i := 0; i < count; i++ {
			if o+3 > len(b) {
				return false
			}
			r, col := int(binary.LittleEndian.Uint16(b[o:])), int(b[o+2])
			o += 3
			ct := byte(0)
			if rec < len(recTable) && col < len(recTable[rec].cols) {
				ct = recTable[rec].cols[col]
			}
			s, w := val(b, o, ct)
			if w == 0 {
				return false
			}
			o += w
			if i > 0 {
				sb.WriteByte(' ')
			}
			if row < 0 {
				row = r
			} else if r != row {
				fmt.Fprintf(&sb, "r%d:", r)
			}
			fmt.Fprintf(&sb, "c%d=%s", col, s)
		}
		e.line("rec", "0x13", sub, obj, own, rec, name, row, sb.String(), hexTail(b, o))
		return true
	case 0x14:
		e.line("rec", "0x14", sub, obj, own, rec, name)
		return true
	}
	return false
}

// hexTail 行体解完后若还有剩余字节，附上 hex（schema 列数与官服不一致时取证用）。
func hexTail(b []byte, o int) string {
	if o >= len(b) {
		return ""
	}
	return "tail:" + hexHead(b[o:], 128)
}

// recordBody 解 0x11 / 0x12 去 op 字节的记录体，返回编码串与消耗字节；解不出返回 ("", 0)。
func recordBody(kind byte, b []byte, o int) (string, int) {
	start := o
	if o+15 > len(b) {
		return "", 0
	}
	sub := b[o]
	obj, own := binary.LittleEndian.Uint32(b[o+1:]), binary.LittleEndian.Uint32(b[o+5:])
	rec := int(binary.LittleEndian.Uint16(b[o+9:]))
	row := int(binary.LittleEndian.Uint16(b[o+11:]))
	o += 13
	if kind == 0x12 {
		return fmt.Sprintf("%d %08x %08x %d %s %d", sub, obj, own, rec, recName(rec), row), o - start
	}
	rows := int(binary.LittleEndian.Uint16(b[o:]))
	o += 2
	if rec >= len(recTable) || rows > 4096 {
		return "", 0 // schema 未知时列宽无从得知，后面全会错位
	}
	var sb strings.Builder
	for r := 0; r < rows; r++ {
		fmt.Fprintf(&sb, "r%d:{", row+r)
		for c, ct := range recTable[rec].cols {
			s, w := val(b, o, ct)
			if w == 0 {
				return "", 0
			}
			o += w
			if c > 0 {
				sb.WriteByte(' ')
			}
			fmt.Fprintf(&sb, "c%d=%s", c, s)
		}
		sb.WriteString("} ")
	}
	return fmt.Sprintf("%d %08x %08x %d %s %d %s", sub, obj, own, rec, recName(rec), row, strings.TrimSpace(sb.String())), o - start
}

// emitBatch 压缩信封内层：按 op 试解已知布局，整份消耗完才算成功。
//
// 压缩族是 op 重映射（docs/spec/opcodes.md、魅影分身定版「压缩族还原」一行）：
//
//	0x27→0x1E 自定义消息流：[u16 n][tag 值]×n 反复
//	0x28→0x0D 物化体反复（头长见 objCreateHeads）
//	0x29→0x11 记录加行体反复；0x30→0x12 记录删行体反复
//	0x2A→0x18 视图加行体反复
//	0x2E→0x2D 多对象属性体；0x2C→0x21 位置批不解，留 batch 行
//
// 0x2B / 0x2D 不在重映射对里（明文换位 / 多对象属性）。
var envelopeOps = [256]bool{0x27: true, 0x28: true, 0x29: true, 0x2A: true, 0x2C: true, 0x2E: true, 0x30: true}

func emitBatch(e *emitter, op byte, body []byte) bool {
	switch op {
	case 0x27:
		o, cnt := 0, 0
		for o < len(body) {
			if o+2 > len(body) {
				return false
			}
			n := int(binary.LittleEndian.Uint16(body[o:]))
			vs := typed(body, o+2, n)
			if vs == nil || len(vs) < 1 || !strings.HasPrefix(vs[0], "i:") {
				return false
			}
			// 消耗宽度＝解出的值各自回算：重扫一遍拿宽度
			w := scanTyped(body, o+2, n)
			if w == 0 {
				return false
			}
			id, _ := strconv.Atoi(vs[0][2:])
			e.line("custom", id, strings.Join(vs[1:], " "))
			o += 2 + w
			cnt++
		}
		return cnt > 0
	case 0x28:
		head, rows, ok := objCreateBatch(body)
		if !ok {
			return false
		}
		for _, r := range rows {
			e.line("objcreate", fmt.Sprintf("h%d", head), r.obj, r.own, r.pos, r.ps)
		}
		return true
	case 0x29, 0x30:
		// 0x29→0x11 记录加行体反复；0x30→0x12 记录删行体反复
		kind := byte(0x11)
		if op == 0x30 {
			kind = 0x12
		}
		o, cnt := 0, 0
		for o < len(body) {
			s, w := recordBody(kind, body, o)
			if w == 0 {
				return false
			}
			e.line("rec", fmt.Sprintf("0x%02X", kind)+"b", s)
			o += w
			cnt++
		}
		return cnt > 0
	case 0x2A:
		// 视图加行体反复（0x18 去 op）：[vid u16][row u16][n u16]{属性}，行必须带属性
		o, cnt := 0, 0
		for o < len(body) {
			if o+6 > len(body) {
				return false
			}
			vid, row, n := binary.LittleEndian.Uint16(body[o:]), binary.LittleEndian.Uint16(body[o+2:]), int(binary.LittleEndian.Uint16(body[o+4:]))
			ps, wd := props(body, o+6, n)
			if n == 0 || wd == 0 {
				return false
			}
			e.line("view", "0x18b", vid, fmt.Sprintf("row=%d", row), ps)
			o += 6 + wd
			cnt++
		}
		return cnt > 0
	case 0x2E:
		// 多对象属性体（0x2D 去 op）：[k u16]{[obj u32][own u32][n u16]{属性}}，须恰好消耗完
		if len(body) < 2 {
			return false
		}
		k := int(binary.LittleEndian.Uint16(body))
		o := 2
		parts := make([]string, 0, k)
		for j := 0; j < k; j++ {
			if o+10 > len(body) {
				return false
			}
			n := int(binary.LittleEndian.Uint16(body[o+8:]))
			ps, wd := props(body, o+10, n)
			if (n > 0 && wd == 0) || o+10+wd > len(body) {
				return false
			}
			parts = append(parts, fmt.Sprintf("%s,%s,%s", fmt.Sprintf("%08x", binary.LittleEndian.Uint32(body[o:])),
				fmt.Sprintf("%08x", binary.LittleEndian.Uint32(body[o+4:])), ps))
			o += 10 + wd
		}
		if o != len(body) {
			return false
		}
		e.line("mprop", k, strings.Join(parts, " "))
		return true
	}
	return false
}

// scanTyped 值序列消耗的字节数（解不出返回 0）。
func scanTyped(b []byte, o, n int) int {
	start := o
	for j := 0; j < n; j++ {
		if o >= len(b) {
			return 0
		}
		t := b[o]
		o++
		_, w := tval(b, o, t)
		if w == 0 {
			return 0
		}
		o += w
	}
	return o - start
}

// peekFrames 调试：打印某 op 前 N 个压缩信封的明文体 hex。
func peekFrames(frames []frame, spec string) {
	var want byte
	n := 4
	if _, err := fmt.Sscanf(spec, "0x%x:%d", &want, &n); err != nil {
		if _, err := fmt.Sscanf(spec, "0x%x", &want); err != nil {
			fmt.Fprintln(os.Stderr, "bad -peek, want 0xNN:N")
			os.Exit(2)
		}
	}
	c := 0
	for _, fr := range frames {
		if len(fr.b) >= 2 && fr.b[0] == want {
			body := fr.b[1:]
			if p := unwrapEnvelope(fr.b); p != nil {
				body = p
			}
			fmt.Printf("#%d t=%.3f dir=%d wirelen=%d plainlen=%d\n%s\n", fr.idx, fr.ts, fr.dir, len(fr.b), len(body), hexHead(body, 400))
			c++
			if c >= n {
				break
			}
		}
	}
}
