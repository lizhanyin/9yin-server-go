package chahilldata

// chahilldata.go 龙门客栈（虚无之境）个人挑战赛的客户端表（设计：
// docs/combat/跨服场景本服化与商城类玩法设计书.md §三）：
//
//	share/skyhill/chahill.ini         [config] 每层限时、星级线、层间等待、失败延迟退出、三种模式的星数奖
//	share/skyhill/chahill_game.ini    固定模式关卡（[层] pos=x,y,z,o + npc=配置号:x,y,z,o|…）
//	share/skyhill/chahill_game1.ini   周期模式关卡（18 层）
//	share/skyhill/chahill_game2.ini   无限模式关卡（18 层）
//	share/rule/countlimit.ini         [count_xwzjguj*] 大将计数行（Dest_Title 是文案键）
//	text/chineses/stringtalk.idres    文案键 → 怪名（sys_xwzjguj_01=乌森大将）
//
// 大将计数行按「怪的显示名 → 文案键 → 节名」对上（官服样本：第 1 层乌森大将 ×2 / 阎魔大将
// ×1 对 count_xwzjguj_01 / _02 两行）。散文件与 rep 层经 internal/mpq/res 路径式读取
// （exchangedata 同款：合法 UTF-8 直通，否则 GB18030 转码）。

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	configFile   = "share/skyhill/chahill.ini"
	generalsFile = "share/rule/countlimit.ini"
	namesFile    = "text/chineses/stringtalk.idres"
	// generalPrefix 大将计数行在 countlimit.ini 里的节名前缀。
	generalPrefix = "count_xwzjguj"
	// maxFloors 层号上限（真表最多 18 层）；超出的节不成层。
	maxFloors = 1000
)

// floorFiles 三种模式的关卡表（下标＝模式：0 固定 / 1 周期 / 2 无限）。
var floorFiles = [3]string{"share/skyhill/chahill_game.ini", "share/skyhill/chahill_game1.ini", "share/skyhill/chahill_game2.ini"}

// StarLine 一条星级线：Seconds 秒内通关得 Stars 星（star_standard=3-3;6-2;9-1）。
type StarLine struct {
	Seconds, Stars int
}

// StarPrize 一档星数奖：累计 Stars 星发 postrewardpack 模板 Mail 号那封信。
type StarPrize struct {
	Stars, Mail int32
}

// Config chahill.ini [config]。
type Config struct {
	GameTime  int            // 每层限时（分钟；官服样本计时行 600 秒）
	Stars     []StarLine     // 星级线，秒上限升序
	WaitNext  int            // 过层后等几秒进下一层
	DelayExit int            // 失败后几秒退出
	Prizes    [3][]StarPrize // 三种模式的星数奖，门槛升序
}

// Spawn 层里的一只怪。
type Spawn struct {
	NPC             string
	X, Y, Z, Orient float64
}

// Floor 一层：落点与怪。
type Floor struct {
	Pos  [4]float64
	NPCs []Spawn
}

// General 一种大将的计数行：countlimit.ini 的节名与文案键。
type General struct {
	Key, Title string
}

// Data 一份装载结果。
type Data struct {
	Config   Config
	Floors   [3][]Floor         // 下标＝模式；层号＝下标＋1
	Generals map[string]General // 怪的显示名 → 计数行
}

// section INI 的一节：节名与 key=value 行（都小写化；注释行与空行跳过；节名后的行尾注释不算）。
type section struct {
	name string
	rows [][2]string
}

// LoadRoot 数据根装载。主配置读不到才报错（这个玩法整个不可用）；关卡表 / 计数表 /
// 文案表缺席只是对应部分为空。
func LoadRoot(root string) (*Data, error) {
	d := &Data{Generals: map[string]General{}}
	raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(configFile)))
	if err != nil {
		return nil, fmt.Errorf("chahilldata: read %s: %w", configFile, err)
	}
	for _, sec := range parseSections(decode(raw)) {
		if sec.name != "config" {
			continue
		}
		for _, row := range sec.rows {
			switch row[0] {
			case "game_time":
				d.Config.GameTime = atoi(row[1])
			case "star_standard":
				d.Config.Stars = parsePairs(row[1], 60)
			case "wait_next_time":
				d.Config.WaitNext = atoi(row[1])
			case "delay_exit_time":
				d.Config.DelayExit = atoi(row[1])
			case "star_prize":
				d.Config.Prizes[0] = parsePrizes(row[1])
			case "star_prize1":
				d.Config.Prizes[1] = parsePrizes(row[1])
			case "star_prize2":
				d.Config.Prizes[2] = parsePrizes(row[1])
			}
		}
	}
	for mode, file := range floorFiles {
		raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil {
			continue
		}
		d.Floors[mode] = parseFloors(decode(raw))
	}
	if d.Config.Stars == nil {
		return nil, fmt.Errorf("chahilldata: %s 没有 star_standard", configFile)
	}
	d.Generals = loadGenerals(root)
	return d, nil
}

// loadGenerals 大将计数行：countlimit.ini 的 count_xwzjguj* 节 → 文案键 → stringtalk 里的怪名。
func loadGenerals(root string) map[string]General {
	names := map[string]string{} // 文案键 → 怪名
	if raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(namesFile))); err == nil {
		for key, value := range kvLines(decode(raw)) {
			if strings.HasPrefix(key, "sys_xwzjguj") {
				names[key] = value
			}
		}
	}
	generals := map[string]General{}
	raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(generalsFile)))
	if err != nil {
		return generals
	}
	for _, sec := range parseSections(decode(raw)) {
		if !strings.HasPrefix(sec.name, generalPrefix) {
			continue
		}
		for _, row := range sec.rows {
			if row[0] == "dest_title" && names[row[1]] != "" {
				generals[names[row[1]]] = General{Key: sec.name, Title: row[1]}
			}
		}
	}
	return generals
}

// StarsFor 这一层用了 seconds 秒得几星（过线递减；三条线都过了 0 星）。
func (c *Config) StarsFor(seconds int) int {
	for _, line := range c.Stars {
		if seconds <= line.Seconds {
			return line.Stars
		}
	}
	return 0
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

// parseSections INI 方言：[节] 与 key=value（值不改大小写）。不在任何节里的行丢弃。
func parseSections(text string) []section {
	var out []section
	current := -1
	for line := range splitLines(text) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if end := strings.IndexByte(line, ']'); end > 1 {
				out = append(out, section{name: strings.ToLower(strings.TrimSpace(line[1:end]))})
				current = len(out) - 1
				continue
			}
			current = -1
			continue
		}
		if current < 0 {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		out[current].rows = append(out[current].rows, [2]string{strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)})
	}
	return out
}

// kvLines 「键=值」行表（stringtalk.idres 方言：没有节；文件头的 BOM 一并削掉）。
func kvLines(text string) func(func(string, string) bool) {
	return func(yield func(string, string) bool) {
		for line := range splitLines(strings.TrimPrefix(text, "\uFEFF")) {
			key, value, found := strings.Cut(line, "=")
			if found && !yield(strings.TrimSpace(key), strings.TrimSpace(value)) {
				return
			}
		}
	}
}

// parsePairs "3-3;6-2;9-1" → 星级线（前项 ×scale 秒 → 后项星）。
func parsePairs(value string, scale int) []StarLine {
	var lines []StarLine
	for _, part := range strings.Split(value, ";") {
		a, b, found := strings.Cut(strings.TrimSpace(part), "-")
		if !found {
			continue
		}
		lines = append(lines, StarLine{Seconds: atoi(a) * scale, Stars: atoi(b)})
	}
	return lines
}

// parsePrizes "5-2262;10-2263;…" → 星数奖（门槛星数 - 模板号）。
func parsePrizes(value string) []StarPrize {
	var prizes []StarPrize
	for _, part := range strings.Split(value, ";") {
		a, b, found := strings.Cut(strings.TrimSpace(part), "-")
		if !found {
			continue
		}
		prizes = append(prizes, StarPrize{Stars: int32(atoi(a)), Mail: int32(atoi(b))})
	}
	return prizes
}

// parseFloors 关卡表：[层号] pos= 与 npc=（按层号升序；缺的层按空层占位；层号过大的不成层——按层号补位，
// 一个坏层号就能吃掉几 GB 内存）。
func parseFloors(text string) []Floor {
	var floors []Floor
	for _, sec := range parseSections(text) {
		level, err := strconv.Atoi(sec.name)
		if err != nil || level < 1 || level > maxFloors {
			continue
		}
		for len(floors) < level {
			floors = append(floors, Floor{})
		}
		floor := &floors[level-1]
		for _, row := range sec.rows {
			switch row[0] {
			case "pos":
				floor.Pos = parseXYZO(row[1])
			case "npc":
				for _, part := range strings.Split(row[1], "|") {
					id, coords, found := strings.Cut(strings.TrimSpace(part), ":")
					if !found || id == "" {
						continue
					}
					p := parseXYZO(coords)
					floor.NPCs = append(floor.NPCs, Spawn{NPC: id, X: p[0], Y: p[1], Z: p[2], Orient: p[3]})
				}
			}
		}
	}
	return floors
}

// parseXYZO "x,y,z,o" → 四元（坏段按 0）。
func parseXYZO(value string) [4]float64 {
	var out [4]float64
	for i, part := range strings.SplitN(value, ",", 4) {
		if i >= 4 {
			break
		}
		out[i], _ = strconv.ParseFloat(strings.TrimSpace(part), 64)
	}
	return out
}

// atoi 十进制整数（非法按 0）。
func atoi(value string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(value))
	return n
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
