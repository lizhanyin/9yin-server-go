package npcfeed

// levelstats_test.go 战斗行的等级对齐（levelstats.go）：众数锚点、打平 / 分散的等级
// 按上下锚点插值、精英档不参与；AtLevel 只换数值列；真档锚点（新手副本引导怪在官服
// 抓包里的血量）。

import (
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func levelStatsRow(id, level, intensity, life, mana, dodge, damage, damageRand string) CombatRow {
	return CombatRow{ID: id, Attrs: map[string]string{
		"ID": id, "Level": level, "Intensity": intensity, "MaxLife": life, "MaxMana": mana, "Dodge": dodge,
		"MeleeWeaponDamageBase": damage, "MeleeWeaponDamageRand": damageRand, "AIType": id,
	}}
}

func TestLevelStatsSynthetic(t *testing.T) {
	combat := map[string]CombatRow{}
	add := func(rows ...CombatRow) {
		for _, row := range rows {
			combat[row.ID] = row
		}
	}
	// 1 级 / 5 级：三行同值，是锚点。
	add(levelStatsRow("a", "1", "3", "51", "45", "1", "18", "8"), levelStatsRow("b", "1", "3", "51", "45", "1", "18", "8"),
		levelStatsRow("c", "1", "3", "51", "45", "1", "18", "8"))
	add(levelStatsRow("p", "5", "3", "84", "76", "7", "20", "10"), levelStatsRow("q", "5", "3", "84", "76", "7", "20", "10"),
		levelStatsRow("r", "5", "3", "84", "76", "7", "20", "10"))
	// 2 级：两族各两行（蓝上限 0 / 51 打平），外加一个手调行与一行精英档。
	add(levelStatsRow("d", "2", "3", "58", "0", "2", "18", "9"), levelStatsRow("e", "2", "3", "58", "0", "2", "18", "9"),
		levelStatsRow("f", "2", "3", "58", "51", "3", "19", "9"), levelStatsRow("g", "2", "3", "58", "51", "3", "19", "9"),
		levelStatsRow("h", "2", "3", "58", "51", "3", "30", "15"), levelStatsRow("x", "2", "4", "999", "999", "99", "99", "99"))
	stats := levelStatsOf(combat)
	want := LevelStats{
		1: {"MaxLife": "51", "MaxMana": "45", "Dodge": "1", "MeleeWeaponDamageBase": "18", "MeleeWeaponDamageRand": "8"},
		2: {"MaxLife": "58", "MaxMana": "51", "Dodge": "3", "MeleeWeaponDamageBase": "18", "MeleeWeaponDamageRand": "9"},
		5: {"MaxLife": "84", "MaxMana": "76", "Dodge": "7", "MeleeWeaponDamageBase": "20", "MeleeWeaponDamageRand": "10"},
	}
	for level, columns := range want {
		for col, value := range columns {
			if got := stats[level][col]; got != value {
				t.Errorf("等级 %d %s = %q, want %q（整级 %+v）", level, col, got, value, stats[level])
			}
		}
	}
	if stats[4] != nil {
		t.Errorf("表里没有的等级不该有标准值: %+v", stats[4])
	}

	boss := CombatRow{ID: "280", Attrs: map[string]string{
		"ID": "280", "Level": "61", "_EquipLevel": "61", "Intensity": "6", "MaxLife": "38056", "MaxMana": "59566", "Dodge": "236",
		"MeleeWeaponDamageBase": "1055", "MeleeWeaponDamageRand": "527", "RangeWeaponDamageBase": "1319", "AIType": "280",
	}}
	// 行自己的等级 / 没有标准值的等级：原样。
	if got := stats.AtLevel(boss, 61); !reflect.DeepEqual(got, boss) {
		t.Errorf("行自己的等级不该改: %+v", got.Attrs)
	}
	if got := stats.AtLevel(boss, 9); !reflect.DeepEqual(got, boss) {
		t.Errorf("没有标准值的等级不该改: %+v", got.Attrs)
	}
	// 换到 2 级：数值列换成标准值，等级一并改写；AI、强度档不动；原行不动。
	got := stats.AtLevel(boss, 2)
	for col, want := range map[string]string{
		"Level": "2", "_EquipLevel": "2", "MaxLife": "58", "MaxMana": "51", "Dodge": "3",
		"MeleeWeaponDamageBase": "18", "MeleeWeaponDamageRand": "9", "RangeWeaponDamageBase": "1319", "Intensity": "6", "AIType": "280",
	} {
		if got.Attrs[col] != want {
			t.Errorf("2 级 %s = %q, want %q", col, got.Attrs[col], want)
		}
	}
	if got.ID != "280" || boss.Attrs["MaxLife"] != "38056" || boss.Attrs["Level"] != "61" {
		t.Errorf("换级不该改原行: got.ID=%q boss=%+v", got.ID, boss.Attrs)
	}
	// 数值列已经等于标准值的行：不白拷一份。
	plain := CombatRow{ID: "b", Attrs: map[string]string{"Level": "2", "MaxLife": "58", "Dodge": "3"}}
	if got := stats.AtLevel(plain, 2); !reflect.DeepEqual(got, plain) {
		t.Errorf("数值已是标准值的行不该改: %+v", got.Attrs)
	}
}

// 真档：新手副本引导怪的 FightID 都是 280（61 级的尉迟九骏），官服抓包里它们是
// 各自等级的标准强度——打手 / 护院 1 级约 51 血、迟谷 9 级约 126、韩枫 11 级 198。
func TestLevelStatsGuideMonsters(t *testing.T) {
	root := testRoot(t)
	stats, err := LoadLevelStats(root)
	if err != nil {
		t.Fatalf("LoadLevelStats: %v", err)
	}
	if again, _ := LoadLevelStats(root); len(again) != len(stats) {
		t.Errorf("二次装载应命中缓存")
	}
	templates, combat, err := LoadStore(root)
	if err != nil {
		t.Fatalf("LoadStore: %v", err)
	}
	boss, ok := combat["280"]
	if !ok || boss.Int("MaxLife") != 38056 || boss.Int("Level") != 61 {
		t.Fatalf("战斗行 280 应是 61 级尉迟九骏: %+v", boss.Attrs)
	}
	for _, c := range []struct {
		level  int
		life   string
		mana   string
		dodge  string
		damage string
		what   string
	}{
		{1, "51", "45", "1", "18", "打手 / 护院"},
		{9, "126", "114", "17", "22", "迟谷"},
		{11, "198", "178", "23", "23", "韩枫（两族打平的一级，按上下锚点插值）"},
	} {
		got := stats.AtLevel(boss, c.level)
		for col, want := range map[string]string{"Level": strconv.Itoa(c.level), "MaxLife": c.life, "MaxMana": c.mana, "Dodge": c.dodge,
			"MeleeWeaponDamageBase": c.damage, "AIType": "280", "Intensity": "6"} {
			if got.Attrs[col] != want {
				t.Errorf("%s（%d 级）%s = %q, want %q", c.what, c.level, col, got.Attrs[col], want)
			}
		}
	}
	// 引导链上别的怪按各自的模板行等级对齐：护院 1 级、韩枫 11 级、杀手 20 级（FightID 22
	// 是 6 级行）、崔仁兴 28 级（FightID 51 是 1 级行）。
	for _, c := range []struct {
		configID, level, life string
	}{
		{"NpcBorn003011", "1", "51"}, {"Npcborn003005", "1", "51"}, {"bossborn003002", "11", "198"},
		{"Npcborn003024", "20", "875"}, {"bossborn003003", "28", "1334"},
	} {
		spawn, err := SpawnFromTemplate(templates, combat, c.configID, nil, nil, 0, 0, 0, 0, 0)
		if err != nil || spawn.Combat == nil {
			t.Fatalf("%s: %v", c.configID, err)
		}
		level, _ := strconv.Atoi(spawn.Template["Level"])
		got := stats.AtLevel(*spawn.Combat, level)
		if strconv.Itoa(level) != c.level || got.Attrs["MaxLife"] != c.life {
			t.Errorf("%s 模板行 %d 级 → 血 %s, want %s 级 %s 血", c.configID, level, got.Attrs["MaxLife"], c.level, c.life)
		}
	}
}

// 数据根以首载为准（与 LoadStore 同锚）：换了个数据根再来要，报错而不是给上一份的。
func TestLevelStatsRootAnchored(t *testing.T) {
	root := testRoot(t)
	if _, err := LoadLevelStats(root); err != nil {
		t.Fatalf("LoadLevelStats: %v", err)
	}
	if _, err := LoadLevelStats(filepath.Join(root, "elsewhere")); err == nil || !strings.Contains(err.Error(), "已锚定") {
		t.Errorf("换数据根应报错: %v", err)
	}
	if _, err := LoadLevelStats(""); err == nil {
		t.Error("数据根缺席应报错")
	}
}
