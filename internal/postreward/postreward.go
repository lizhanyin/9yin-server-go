package postreward

// postreward.go 奖励邮件模板表：share/life/postrewardpack.ini（[id] 节；键至多出现一次）。
//
//	Title=文案键       邮件头（客户端自己翻译，如 title_smzb_prize_013）
//	Content=文案键     邮件正文
//	Pack=id,count;…    奖励包（件数缺省 1）
//
// 用到它的玩法：龙门客栈星数奖、三盟争霸战果、武林争锋胜利奖
// （docs/combat/跨服场景本服化与商城类玩法设计书.md §2.1）。节名后可以带行尾注释
// （「[1] // 徐家庄 - 钓鱼大赛」）。散文件与 rep 层经 internal/mpq/res 路径式读取
// （exchangedata 同款：合法 UTF-8 直通，否则 GB18030 转码）。目录 nil 安全。

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// postRewardFile 奖励邮件表在数据根下的相对路径。
const postRewardFile = "share/life/postrewardpack.ini"

// FilePath 奖励邮件表在数据根下的相对路径（诊断面）。
func FilePath() string { return postRewardFile }

// Pack 一件奖励：Count 件 Item。
type Pack struct {
	Item  string
	Count int32
}

// Entry 一封模板。
type Entry struct {
	ID      int32
	Title   string
	Content string
	Pack    []Pack
}

// Catalog 模板目录（装载一次，进程生命周期只读；nil 安全）。
type Catalog struct {
	byID    map[int32]*Entry
	Root    string // 胜出的数据根 / 显式档路径（诊断面）
	Missing bool   // 表缺席
}

// Load 读显式的一份表（读不到报错）。
func Load(path string) (*Catalog, error) {
	raw, err := res.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("postreward: read %s: %w", path, err)
	}
	c := &Catalog{byID: map[int32]*Entry{}, Root: path}
	c.parse(decode(raw))
	return c, nil
}

// LoadRoot 数据根装载。root 空或表缺席不报错——返回空目录并置 Missing（发奖邮件是
// 表现层功能之上的东西，缺表只是那封邮件发不出，不该挡启动）。
func LoadRoot(root string) *Catalog {
	c := &Catalog{byID: map[int32]*Entry{}, Root: root}
	if strings.TrimSpace(root) == "" {
		c.Missing = true
		return c
	}
	raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(postRewardFile)))
	if err != nil {
		c.Missing = true
		return c
	}
	c.parse(decode(raw))
	return c
}

// decode 合法 UTF-8 直通，否则 GB18030 转码。
func decode(raw []byte) string {
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	return string(raw)
}

// parse 解析模板表（INI 方言；脏值整行跳过，不挡其余节）。
func (c *Catalog) parse(text string) {
	var current *Entry
	for line := range splitLines(text) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			current = nil
			if end := strings.IndexByte(line, ']'); end > 1 {
				if id, err := strconv.ParseInt(strings.TrimSpace(line[1:end]), 10, 32); err == nil {
					if _, dup := c.byID[int32(id)]; !dup { // 同号重复节只认首见（官方 CIniFile 口径）
						current = &Entry{ID: int32(id)}
						c.byID[current.ID] = current
					}
				}
			}
			continue
		}
		if current == nil {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		switch key {
		case "title":
			current.Title = value
		case "content":
			current.Content = value
		case "pack":
			current.Pack = parsePack(value)
		}
	}
}

// parsePack "id,count;id,count" → 奖励包（缺数量的按 1 件；空段跳过）。
func parsePack(value string) []Pack {
	var packs []Pack
	for _, part := range strings.Split(value, ";") {
		id, count, found := strings.Cut(strings.TrimSpace(part), ",")
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		n := int32(1)
		if found {
			if v, err := strconv.ParseInt(strings.TrimSpace(count), 10, 32); err == nil && v > 0 {
				n = int32(v)
			}
		}
		packs = append(packs, Pack{Item: id, Count: n})
	}
	return packs
}

// splitLines 按行迭代（\r\n/\n）。
func splitLines(s string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for len(s) > 0 {
			i := strings.IndexByte(s, '\n')
			var line string
			if i < 0 {
				line, s = s, ""
			} else {
				line, s = s[:i], s[i+1:]
			}
			line = strings.TrimSuffix(line, "\r")
			if !yield(line) {
				return
			}
		}
	}
}

// Lookup 按模板号取节（nil 目录 / 未知号 ok=false）。
func (c *Catalog) Lookup(id int32) (*Entry, bool) {
	if c == nil {
		return nil, false
	}
	e, ok := c.byID[id]
	return e, ok
}

// Len 目录条数。
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.byID)
}
