package config

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// Row 是 Object/Property XML 中一行 <Property> 的原始属性集（GBK 已转 UTF-8）。
// 值保留字符串原样，类型化取值走辅助方法，未配置的键返回默认值。
type Row map[string]string

// Str 取字符串值，缺省返回 def。
func (r Row) Str(key, def string) string {
	if v, ok := r[key]; ok && v != "" {
		return v
	}
	return def
}

// Int 取整数值（十进制），缺失或非法返回 def。
func (r Row) Int(key string, def int) int {
	v, ok := r[key]
	if !ok {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return n
}

// Bool 取布尔值：原版写法 "1"/"0"，兼容 "true"/"false"。
func (r Row) Bool(key string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(r.Str(key, ""))) {
	case "1", "true":
		return true
	case "0", "false":
		return false
	}
	return def
}

// CSV 取逗号分隔列表，过滤空段（原版存在 "A,,B" 写法）。
func (r Row) CSV(key string) []string {
	v, ok := r[key]
	if !ok {
		return nil
	}
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ObjectDoc 是一个 Object/Property XML 文件的解析结果：若干行。
type ObjectDoc struct {
	Rows []Row
}

var (
	commentOpen  = []byte("<!--")
	commentClose = []byte("-->")
)

// toUTF8 编码自适应：合法 UTF-8 直通，否则 GBK 转码
// （testdata 快照为 UTF-8，NINEYIN_DATA 直读原版为 GBK）。
func toUTF8(raw []byte) ([]byte, error) {
	if utf8.Valid(raw) {
		return raw, nil
	}
	return simplifiedchinese.GBK.NewDecoder().Bytes(raw)
}

// LoadObjectFile 加载通用 Object/Property XML（UTF-8 或 GBK 自适应）。
// 该格式覆盖原版绝大部分数值表与注册表（scenes.xml、ini\**\*.xml）。
func LoadObjectFile(path string) (*ObjectDoc, error) {
	raw, err := res.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, err := ParseObject(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return doc, nil
}

// ParseObject 解析 Object/Property XML 的字节（UTF-8 或 GBK 自适应）：字节已经在手、
// 不想再读一遍文件的调用方用（internal/rule）。
func ParseObject(raw []byte) (*ObjectDoc, error) {
	utf8, err := toUTF8(raw)
	if err != nil {
		return nil, fmt.Errorf("GBK 转码失败: %w", err)
	}
	clean := stripComments(utf8)

	var xo struct {
		// 根元素即 <Object>，字段路径相对根：直接取子元素 <Property>。
		Property []struct {
			Attrs []xml.Attr `xml:",any,attr"`
		} `xml:"Property"`
	}
	dec := xml.NewDecoder(bytes.NewReader(clean))
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) { return input, nil }
	if err := dec.Decode(&xo); err != nil {
		return nil, err
	}

	doc := &ObjectDoc{Rows: make([]Row, 0, len(xo.Property))}
	for _, p := range xo.Property {
		row := Row{}
		for _, a := range p.Attrs {
			row[a.Name.Local] = a.Value
		}
		doc.Rows = append(doc.Rows, row)
	}
	return doc, nil
}

// ParseObjectLenient 同 ParseObject，按黑金客户端的宽松写法读：引号里可以出现没转义的
// < > &（ini/rule/condition.xml 的 Para1="<>"、公式里裸写的 &10123）。只认 <Property … /> 行，
// 别的元素跳过；属性没写成 名字="值"、引号没闭合才报错。标准写法走 ParseObject，这里是
// 它读不动时的回落（internal/rule）和官服原档 condition*.xml 的读法（internal/condrule）。
func ParseObjectLenient(raw []byte) (*ObjectDoc, error) {
	text, err := toUTF8(raw)
	if err != nil {
		return nil, fmt.Errorf("GBK 转码失败: %w", err)
	}
	s := stripComments(text)
	doc := &ObjectDoc{}
	for {
		i := bytes.Index(s, propertyOpen)
		if i < 0 {
			break
		}
		rest := s[i+len(propertyOpen):]
		if len(rest) > 0 && !lenientSpace(rest[0]) && rest[0] != '/' && rest[0] != '>' { // <PropertyX 不是它
			s = rest
			continue
		}
		row, tail, err := lenientRow(rest)
		if err != nil {
			return nil, err
		}
		if len(row) > 0 {
			doc.Rows = append(doc.Rows, row)
		}
		s = tail
	}
	if !bytes.Contains(text, objectClose) { // 宽松只松引号里的字符：写断的文件照样报错
		return nil, errors.New("文件没写完：缺 </Object>")
	}
	return doc, nil
}

var (
	propertyOpen = []byte("<Property")
	objectClose  = []byte("</Object>")
	// xmlEntities XML 的五个预定义实体。不用 html.UnescapeString：它连不带分号的 HTML 名字
	// （`&copy`）也还原；数值实体这里不还原（官服原档没用过）。
	xmlEntities = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&amp;", "&")
)

func lenientSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\r' || b == '\n' }

// lenientRow <Property 之后到行尾（/> 或 >）的属性：名字 = "值"。值里的 < > & 原样收（五个
// 预定义实体照常还原）；空白只在名字、等号、引号之间跳，引号里的不动。
func lenientRow(s []byte) (Row, []byte, error) {
	skip := func() {
		for len(s) > 0 && lenientSpace(s[0]) {
			s = s[1:]
		}
	}
	row := Row{}
	for {
		skip()
		switch {
		case len(s) == 0:
			return nil, nil, errors.New("Property 行没写完")
		case s[0] == '>':
			return row, s[1:], nil
		case s[0] == '/' && len(s) > 1 && s[1] == '>':
			return row, s[2:], nil
		}
		n := 0
		for n < len(s) && s[n] != '=' && !lenientSpace(s[n]) {
			n++
		}
		name := string(s[:n])
		s = s[n:]
		skip()
		if name == "" || len(s) == 0 || s[0] != '=' {
			return nil, nil, fmt.Errorf("Property 的属性 %q 要写成 名字=\"值\"", name)
		}
		s = s[1:]
		skip()
		if len(s) == 0 || s[0] != '"' {
			return nil, nil, fmt.Errorf("Property 的属性 %s 的值要用双引号", name)
		}
		s = s[1:]
		end := bytes.IndexByte(s, '"')
		if end < 0 {
			return nil, nil, fmt.Errorf("Property 的属性 %s 的引号没闭合", name)
		}
		row[name] = xmlEntities.Replace(string(s[:end]))
		s = s[end+1:]
	}
}

func stripComments(b []byte) []byte {
	var out []byte
	for {
		i := bytes.Index(b, commentOpen)
		if i < 0 {
			break
		}
		j := bytes.Index(b[i:], commentClose)
		if j < 0 {
			b = nil
			break
		}
		out = append(out, b[:i]...)
		b = b[i+j+len(commentClose):]
	}
	return append(out, b...)
}
