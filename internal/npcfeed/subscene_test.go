package npcfeed

// subscene_test.go 子场景副本行去重（subscene.go）：规则单测 + 合成数据根走完整
// 目录 + 真实数据根上新手副本每种只留一份（后者要 NINEYIN_DATA_ROOT）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func subRow(file, id, sub string, x string) Placement {
	attrs := map[string]string{"File": file, "id": id, "x": x, "y": "0", "z": "0", "ay": "0"}
	if sub != "" {
		attrs["SubSceneNo"] = sub
	}
	return Placement{ID: id, File: file, Attrs: attrs}
}

func TestDedupeSubSceneRules(t *testing.T) {
	const C = "commonnpc.xml"
	cases := []struct {
		name string
		rows []Placement
		kept []string // 保留行的 id/SubSceneNo（无号＝"-"）
		dups int
	}{
		{"无号行＋带号副本：只留无号那行",
			[]Placement{subRow(C, "ZHAO", "", "1"), subRow(C, "ZHAO", "8000", "1"), subRow(C, "ZHAO", "8001", "1"), subRow(C, "ZHAO", "8002", "1")},
			[]string{"ZHAO/-"}, 3},
		{"全带号：只留第一行",
			[]Placement{subRow(C, "G", "8000", "2"), subRow(C, "G", "8001", "2"), subRow(C, "G", "8002", "2")},
			[]string{"G/8000"}, 2},
		{"不带号的纯重复行（随机刷新点写法）原样保留",
			[]Placement{subRow(C, "D", "", "3"), subRow(C, "D", "", "3"), subRow(C, "D", "", "3")},
			[]string{"D/-", "D/-", "D/-"}, 0},
		{"无号重复＋带号副本：无号的不动，带号的并掉",
			[]Placement{subRow(C, "D", "", "3"), subRow(C, "D", "", "3"), subRow(C, "D", "8000", "3"), subRow(C, "D", "8001", "3")},
			[]string{"D/-", "D/-"}, 2},
		{"同 id 不同坐标各算各的组",
			[]Placement{subRow(C, "ZHAO", "", "1"), subRow(C, "ZHAO", "8000", "1"), subRow(C, "ZHAO", "8000", "2")},
			[]string{"ZHAO/-", "ZHAO/8000"}, 1},
		{"不同文件同属性不算同一组",
			[]Placement{subRow(C, "ZHAO", "", "1"), subRow("funcnpc.xml", "ZHAO", "8000", "1")},
			[]string{"ZHAO/-", "ZHAO/8000"}, 0},
		{"SubSceneNo 带空白也算带号",
			[]Placement{subRow(C, "ZHAO", "", "1"), subRow(C, "ZHAO", " 8000 ", "1")},
			[]string{"ZHAO/-"}, 1},
		{"全带号且值带空白：也只留第一行",
			[]Placement{subRow(C, "G", " 8000 ", "2"), subRow(C, "G", " 8001 ", "2"), subRow(C, "G", "8002", "2")},
			[]string{"G/8000"}, 2},
		{"目录序不变（带号行排在无号行前面，各组仍按原先后）",
			[]Placement{subRow(C, "B", "8000", "5"), subRow(C, "A", "", "4"), subRow(C, "B", "8001", "5")},
			[]string{"B/8000", "A/-"}, 1},
	}
	for _, c := range cases {
		kept, dups := dedupeSubScene(c.rows)
		if dups != c.dups {
			t.Errorf("%s: 并掉 %d，应为 %d", c.name, dups, c.dups)
		}
		if len(kept) != len(c.kept) {
			t.Fatalf("%s: 保留 %d 行，应为 %d", c.name, len(kept), len(c.kept))
		}
		for i, want := range c.kept {
			sub := strings.TrimSpace(kept[i].Attrs["SubSceneNo"])
			if sub == "" {
				sub = "-"
			}
			if got := kept[i].ID + "/" + sub; got != want {
				t.Errorf("%s: 第 %d 行 = %s，应为 %s", c.name, i, got, want)
			}
		}
	}
	if kept, dups := dedupeSubScene(nil); len(kept) != 0 || dups != 0 {
		t.Errorf("空输入：len(kept)=%d dups=%d", len(kept), dups)
	}
}

// writeSubSceneRoot 合成数据根（xml 产物方言）：模板四种 + 一个场景的摆放。
func writeSubSceneRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ini/Npc/NpcConfig/tpl.xml", `<?xml version="1.0" encoding="utf-8"?>
<Root><Object>
  <Property ID="ZHAO" Resource="npc/worldnpc999" script="CommonNpc"/>
  <Property ID="ONLYSUB" Resource="npc/a" script="CommonNpc"/>
  <Property ID="DUP" Resource="npc/b" script="CommonNpc"/>
  <Property ID="MON" Resource="npc/agg" script="AttackNpc" NotPositive="1" FightID="1"/>
</Object></Root>`)
	write("ini/Npc/NpcTemplate.xml", `<Root><Object>
  <Property ID="1" MaxLife="500" Level="5"/>
</Object></Root>`)
	write("ini/Scene/born09_sub/npc_creator.xml", `<Root><Object>
  <Property File="commonnpc.xml" No="A1" id="ZHAO" x="1" y="0" z="1" ay="0"/>
  <Property File="commonnpc.xml" No="A1" id="ZHAO" x="1" y="0" z="1" ay="0" SubSceneNo="8000"/>
  <Property File="commonnpc.xml" No="A1" id="ZHAO" x="1" y="0" z="1" ay="0" SubSceneNo="8001"/>
  <Property File="commonnpc.xml" No="B1" id="ONLYSUB" x="2" y="0" z="2" ay="0" SubSceneNo="8000"/>
  <Property File="commonnpc.xml" No="B1" id="ONLYSUB" x="2" y="0" z="2" ay="0" SubSceneNo="8001"/>
  <Property File="commonnpc.xml" No="C1" id="DUP" x="3" y="0" z="3" ay="0"/>
  <Property File="commonnpc.xml" No="C1" id="DUP" x="3" y="0" z="3" ay="0"/>
  <Property File="commonnpc.xml" No="D1" id="MON" x="4" y="0" z="4" ay="0" SubSceneNo="8000"/>
  <Property File="commonnpc.xml" No="D1" id="MON" x="4" y="0" z="4" ay="0" SubSceneNo="8001"/>
  <Property File="commonnpc.xml" No="D1" id="MON" x="4" y="0" z="4" ay="0"/>
  <Property File="commonnpc.xml" No="E1" id="MON" x="5" y="0" z="5" ay="0" SubSceneNo="8000"/>
  <Property File="commonnpc.xml" No="E1" id="MON" x="5" y="0" z="5" ay="0" SubSceneNo="   "/>
</Object></Root>`)
	return root
}

// TestSubSceneCatalogSynthetic 目录层面：副本行先并再联查再闸，对象号按并后的
// 目录序续分。MON 是战斗类（带号会被闸）：(4,4) 那组三行里不带号的排在最后，
// 代表行必须取到它——取了带号的就被闸掉；(5,5) 那组第二行的 SubSceneNo 只含
// 空白，去重与闸门（eligible）必须同口径把它当不带号——当成带号并掉，留下
// 的 8000 行又会被闸，这个点的 MON 就没了。
func TestSubSceneCatalogSynthetic(t *testing.T) {
	root := writeSubSceneRoot(t)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	t.Setenv("NINEYIN_DATA_SOURCE", "xml")
	ResetStore()
	t.Cleanup(ResetStore)

	spawns, stats, _, err := BuildCatalogDirScene(root, "born09_sub", 9)
	if err != nil {
		t.Fatalf("BuildCatalogDirScene: %v", err)
	}
	var got []string
	for _, s := range spawns {
		got = append(got, s.ConfigID)
	}
	if want := "ZHAO ONLYSUB DUP DUP MON MON"; strings.Join(got, " ") != want {
		t.Fatalf("目录 = %q，应为 %q", strings.Join(got, " "), want)
	}
	// 摆放 12 行 → 并掉 6（ZHAO 8000 / 8001、ONLYSUB 8001、MON 两组的带号行 8000 / 8001 / 8000）→ 计 6；联查 6、闸拦 0。
	if stats.Placements != 6 || stats.SubSceneDups != 6 || stats.Resolved != 6 || stats.Skipped != 0 {
		t.Fatalf("stats = %+v，应为 摆放 6 并掉 6 联查 6 闸拦 0", stats)
	}
	for i, s := range spawns {
		if want := SceneObjectIDAt(9, 2+5*i); s.ObjectID != want {
			t.Errorf("条 %d (%s) 对象号 = %X，应为 %X（并后的目录序）", i, s.ConfigID, s.ObjectID, want)
		}
	}
	if z := spawns[0]; z.X != 1 || z.Template["Resource"] != "npc/worldnpc999" {
		t.Errorf("ZHAO 应是无号那行，得 x=%v res=%q", z.X, z.Template["Resource"])
	}
	if o := spawns[1]; o.X != 2 {
		t.Errorf("ONLYSUB 应是组内第一行（x=2），得 x=%v", o.X)
	}
	for i, x := range map[int]float32{4: 4, 5: 5} {
		if m := spawns[i]; m.ConfigID != "MON" || m.Script != "AttackNpc" || m.X != x {
			t.Errorf("条 %d 应是闸前并掉带号行后留下的 MON（x=%v），得 %s x=%v", i, x, m.ConfigID, m.X)
		}
	}
}

// TestSubSceneCatalogBornSingle 真实数据根（NINEYIN_DATA_ROOT 指部署 Res 或等价
// 树才跑）：新手副本 born_single_01 的赵子亟·财宝（funnpcborn003033）与秘籍残本
// （GatherBorn003001）各摆了 24 行、全带号 8000–8023，目录里各只有 1 条——官服
// 口径（初始账号登陆-完整引导-女.pcapng 到财宝点每种只建 1 个）。
func TestSubSceneCatalogBornSingle(t *testing.T) {
	root := os.Getenv("NINEYIN_DATA_ROOT")
	if root == "" {
		t.Skip("要 NINEYIN_DATA_ROOT 指向带 born_single_01 摆放的数据根")
	}
	if CanonicalSceneDir(root, "born_single_01") == "" {
		t.Skipf("数据根 %s 里没有 born_single_01 的摆放目录", root)
	}
	ResetStore()
	t.Cleanup(ResetStore)
	spawns, stats, _, err := BuildCatalogDirScene(root, "born_single_01", -1)
	if err != nil {
		t.Fatalf("BuildCatalogDirScene: %v", err)
	}
	count := map[string]int{}
	for _, s := range spawns {
		count[s.ConfigID]++
	}
	for id, want := range map[string]int{
		"funnpcborn003031": 1, "funnpcborn003033": 1, "funnpcborn003035": 1, "funnpcborn003036": 1,
		"funnpcborn003037": 1, "funnpcborn003040": 1, "funnpcborn003044": 1, "funnpcborn003045": 1,
	} {
		if count[id] != want {
			t.Errorf("%s 目录里 %d 条，应为 %d", id, count[id], want)
		}
	}
	if count["GatherBorn003001"] > 1 {
		t.Errorf("GatherBorn003001 目录里 %d 条，应 ≤1", count["GatherBorn003001"])
	}
	// 003033 并掉 23、秘籍残本并掉 23（两组都是 24 行全带号、各留第一行）。
	if stats.SubSceneDups < 46 {
		t.Errorf("并掉的副本行 %d，应 ≥46（003033 的 23 + GatherBorn003001 的 23）", stats.SubSceneDups)
	}
	t.Logf("born_single_01: 摆放 %d 并掉 %d 联查 %d 闸拦 %d → %d 条；003033=%d GatherBorn003001=%d",
		stats.Placements, stats.SubSceneDups, stats.Resolved, stats.Skipped, len(spawns),
		count["funnpcborn003033"], count["GatherBorn003001"])
}
