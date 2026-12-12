// fscollide-probe：官方碰撞数据探针（独立测试工具，不进 go test 套件）。
//
// 单图模式（默认）：
//
//	go run ./cmd/fscollide-probe -map <地图目录>
//
// 抽样模式：每个类别挑 walk 文件最多（最复杂）的一张装载，-all 逐张全装：
//
//	go run ./cmd/fscollide-probe -sample <根目录> [-all]
//
// 根目录有两种形态，按子目录自带 terrain.ini 与否自动识别：
//   - 地图直接在根下（部署根 Res\map\ter，与客户端 res\map\ter 同构）：类别＝
//     目录名的字母前缀（city / school / adv / clone…）；
//   - 类别/<地图> 两层：类别即一级目录。
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	fscollide "github.com/lizhanyin/9yin-server-go/internal/fscollide"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func main() {
	root := flag.String("map", `..\..\testdata\map\ter\battle_gmp`, "单图模式：地图目录")
	sample := flag.String("sample", "", "抽样模式：根目录（地图直接在根下，或 类别/<地图> 两层）")
	all := flag.Bool("all", false, "抽样模式下逐张全装（缺省每个类别挑一张）")
	flag.Parse()

	if *sample != "" {
		sampleProbe(*sample, *all)
		return
	}
	singleProbe(*root)
}

// singleProbe 单图：装载 + 包络采样统计 + 数据带抽查。
func singleProbe(mapDir string) {
	s, err := fscollide.LoadScene3D(mapDir)
	if err != nil {
		fmt.Println("装载失败:", err)
		os.Exit(1)
	}
	nz := 0
	for _, z := range s.Zones {
		if z != nil {
			nz++
		}
	}
	fmt.Printf("zones=%d mapLeft=%.1f mapTop=%.1f sizeX=%.1f sizeZ=%.1f zoneWorld=%.1f cell=%.3f\n",
		nz, s.GetMapLeft(), s.GetMapTop(), s.GetMapSizeX(), s.GetMapSizeZ(), s.ZoneWorld, s.CellSize)
	walkable, blocked := 0, 0
	for x := s.GetMapLeft(); x < s.GetMapLeft()+s.GetMapSizeX(); x += 8 {
		for z := s.GetMapTop(); z < s.GetMapTop()+s.GetMapSizeZ(); z += 8 {
			if s.GetWalkEnable(x, z) {
				walkable++
			} else {
				blocked++
			}
		}
	}
	fmt.Printf("包络采样: 可行走 %d / 阻挡 %d\n", walkable, blocked)
	var sx, sz float32
	found := false
	for x := s.GetMapLeft(); x < s.GetMapLeft()+s.GetMapSizeX() && !found; x += 4 {
		for z := s.GetMapTop(); z < s.GetMapTop()+s.GetMapSizeZ(); z += 4 {
			if s.GetWalkEnable(x, z) {
				sx, sz, found = x, z, true
				break
			}
		}
	}
	if found {
		sy := s.GetWalkHeight(sx, sz)
		r := s.TraceLineWalk(1.0, sx, sy, sz, sx+2, sy, sz+2)
		fmt.Printf("TraceLineWalk(%.1f,%.1f)->(%.1f,%.1f) ok=%v 落点=(%.1f,%.1f,%.1f)\n",
			sx, sz, sx+2, sz+2, r.OK, r.X, r.Y, r.Z)
	}
}

// sampleProbe 抽样：按类别归拢根下的地图——子目录自带 terrain.ini 的是地图，类别取
// 目录名的字母前缀；不自带的是类别目录（类别/<地图> 两层形态），其下的地图目录
// 归入该类别。每个类别挑 walk 文件最多（最复杂）的一张装载，all 为真时逐张全装。
func sampleProbe(root string, all bool) {
	entries, err := res.ReadDir(root)
	if err != nil {
		fmt.Println("读目录失败:", err)
		os.Exit(1)
	}
	var order []string
	groups := map[string][]string{}
	add := func(cat, dir string) {
		if _, ok := groups[cat]; !ok {
			order = append(order, cat)
		}
		groups[cat] = append(groups[cat], dir)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if isMap(dir) {
			add(categoryOf(e.Name()), dir)
			continue
		}
		subs, _ := res.ReadDir(dir)
		for _, m := range subs {
			if !m.IsDir() {
				continue
			}
			if sub := filepath.Join(dir, m.Name()); isMap(sub) {
				add(e.Name(), sub)
			}
		}
	}
	loaded, failed, zones := 0, 0, 0
	for _, cat := range order {
		dirs := groups[cat]
		if !all && len(dirs) > 1 {
			if best := mostWalk(dirs); best != "" {
				dirs = []string{best}
			}
		}
		for _, dir := range dirs {
			nz, err := loadZones(dir)
			if err != nil {
				failed++
				fmt.Printf("[FAIL] %-16s %s: %v\n", cat, filepath.Base(dir), err)
				continue
			}
			loaded++
			zones += nz
			fmt.Printf("[OK]   %-16s 样本 %-16s zones=%d\n", cat, filepath.Base(dir), nz)
		}
	}
	fmt.Printf("抽样装载 %d 张 / 失败 %d / zones 合计 %d\n", loaded, failed, zones)
	if loaded+failed == 0 {
		fmt.Println("根目录下没有地图（地图目录须自带 terrain.ini）")
	}
	if failed > 0 || loaded+failed == 0 {
		os.Exit(1)
	}
}

// isMap 报告目录自带 terrain.ini。
func isMap(dir string) bool {
	_, err := res.Stat(filepath.Join(dir, "terrain.ini"))
	return err == nil
}

// categoryOf 取目录名的字母前缀（小写）作类别：city01 / city02 → city；
// 没有字母前缀时用原名。
func categoryOf(name string) string {
	i := 0
	for i < len(name) {
		if c := name[i] | 0x20; c < 'a' || c > 'z' {
			break
		}
		i++
	}
	if i == 0 {
		return name
	}
	return strings.ToLower(name[:i])
}

// mostWalk 挑 walk 子目录文件最多的一张；并列取靠前者。
func mostWalk(dirs []string) string {
	best, bestN := "", -1
	for _, dir := range dirs {
		n := 0
		if ws, err := res.ReadDir(filepath.Join(dir, "walk")); err == nil {
			n = len(ws)
		}
		if n > bestN {
			best, bestN = dir, n
		}
	}
	return best
}

// loadZones 装载一张地图，数出非空 zone。
func loadZones(mapDir string) (int, error) {
	s, err := fscollide.LoadScene3D(mapDir)
	if err != nil {
		return 0, err
	}
	nz := 0
	for _, z := range s.Zones {
		if z != nil {
			nz++
		}
	}
	return nz, nil
}
