package npcfeed

// taskspawn_test.go 任务触发摆放装载（taskspawn.go）：合成根上的去重 / 展开 /
// 白名单，与新手副本 born_single_01 的真表锚点。

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// 合成根另加一个场景：同一行两个子场景实例（去重）、一条模板缺席、一条非白名单档。
func writeTaskSpawnScene(t *testing.T, root string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash("ini/Scene/born09_task/npc_creator.xml"))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`<Root><Object>
  <Property File="attacknpc_creator.xml" No="T1:1:1" CreatorNo="T1" Random="1" x="50" y="3" z="50" ay="1.5" radius="5.0" WakeupRange="40.0" ChaseRange="50.0" TaskSubId="518" TaskSubType="1" SubSceneNo="8000" id="AGG" amount="1" refreshtime="10000"/>
  <Property File="attacknpc_creator.xml" No="T1:1:1" CreatorNo="T1" Random="1" x="50" y="3" z="50" ay="1.5" radius="5.0" WakeupRange="40.0" ChaseRange="50.0" TaskSubId="518" TaskSubType="1" SubSceneNo="8001" id="AGG" amount="1" refreshtime="10000"/>
  <Property File="attacknpc_creator.xml" No="T1:1:1" CreatorNo="T1" Random="1" x="50" y="3" z="50" ay="1.5" radius="5.0" WakeupRange="40.0" ChaseRange="50.0" TaskSubId="518" TaskSubType="1" SubSceneNo="8023" id="AGG" amount="1" refreshtime="10000"/>
  <Property File="attacknpc_creator.xml" No="T2:1" CreatorNo="T2" Random="1" x="60" y="3" z="60" radius="8" WakeupRange="5.0" TaskSubId="519" TaskSubType="1" SubSceneNo="8000" id="PASSIVE" amount="3" refreshtime="30000"/>
  <Property File="attacknpc_creator.xml" No="T3:1" CreatorNo="T3" Random="1" x="70" y="3" z="70" TaskSubId="520" TaskSubType="1" id="NOPE" amount="1"/>
  <Property File="attacknpc_creator.xml" No="T4:1" CreatorNo="T4" Random="1" x="80" y="3" z="80" id="AGG" amount="1"/>
  <Property File="taskgathernpc_creator.xml" No="T5:1" CreatorNo="T5" Random="1" x="90" y="3" z="90" TaskSubId="1" TaskSubType="2" id="AGG" amount="1"/>
  <Property File="attacknpc_creator.xml" No="T6:1" CreatorNo="T6" Random="1" TaskSubId="521" TaskSubType="1" id="AGG" amount="1"/>
  <Property File="commonnpc.xml" No="S1" id="SHOP" x="0" y="0" z="0" ay="0" SubSceneNo="8000"/>
</Object></Root>`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadTaskSpawnsSynthetic(t *testing.T) {
	root := writeMonsterRoot(t)
	writeTaskSpawnScene(t, root)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	t.Setenv("NINEYIN_DATA_SOURCE", "xml")
	ResetStore()
	t.Cleanup(ResetStore)

	// 目录名大小写不敏感。
	spawns, samples, err := LoadTaskSpawns(root, "Born09_Task")
	if err != nil {
		t.Fatalf("LoadTaskSpawns: %v", err)
	}
	// 518：三个子场景实例的同一行 → 一条（已摆点，amount 不展开）；519：无摆点行
	// amount=3 → 三条；模板缺席（NOPE）/ 非白名单档（taskgathernpc）/ 没给 TaskSubId
	// （T4）/ 没坐标（T6）/ 没绑步骤的静态行都不收。
	if len(spawns) != 4 {
		t.Fatalf("装载 = %d 条，应为 4（518×1 + 519×3）: %+v", len(spawns), spawns)
	}
	if len(samples) != 1 || samples[0] != "attacknpc_creator.xml:NOPE 模板缺席" {
		t.Errorf("模板缺席样本 = %q", samples)
	}
	boss := spawns[0]
	if boss.StepID != 518 || boss.StepType != 1 || boss.ConfigID != "AGG" || !boss.Monster ||
		boss.X != 50 || boss.Y != 3 || boss.Z != 50 || boss.Orient != 1.5 ||
		boss.Radius != 5 || boss.Wake != 40 || boss.Chase != 50 || boss.Refresh != 10*time.Second {
		t.Errorf("518 的步骤怪异常: %+v", boss)
	}
	if boss.ObjectID != 0 || boss.OwnerID != 0 {
		t.Errorf("对象号不该在这里分配: %X/%X", boss.ObjectID, boss.OwnerID)
	}
	if boss.Script != "AttackNpc" || boss.Combat == nil || boss.Combat.Int("MaxLife") != 500 {
		t.Errorf("模板 / 战斗行联查异常: %+v", boss)
	}
	for i, s := range spawns[1:] {
		if s.StepID != 519 || s.ConfigID != "PASSIVE" || s.Radius != 8 || s.Refresh != 30*time.Second {
			t.Errorf("519 第 %d 条异常: %+v", i, s)
		}
		if math.Hypot(float64(s.X)-60, float64(s.Z)-60) > 8 {
			t.Errorf("519 第 %d 条落在 radius 圆外: (%v, %v)", i, s.X, s.Z)
		}
	}
	// 落点确定性：再装一次逐条相同。
	again, _, err := LoadTaskSpawns(root, "born09_task")
	if err != nil || len(again) != len(spawns) {
		t.Fatalf("二次装载: %v n=%d", err, len(again))
	}
	for i := range spawns {
		if spawns[i].X != again[i].X || spawns[i].Z != again[i].Z || spawns[i].Orient != again[i].Orient {
			t.Errorf("第 %d 条两次装载落点不同: (%v,%v,%v) vs (%v,%v,%v)", i,
				spawns[i].X, spawns[i].Z, spawns[i].Orient, again[i].X, again[i].Z, again[i].Orient)
		}
	}
	// 静态目录不受影响：任务触发行照旧被闸在静态目录外（已摆点的在闸门处拦、
	// 无摆点的在展开前丢），没绑步骤的刷新器 T4 照常进目录。
	if static, stats, _, err := BuildCatalogDirScene(root, "born09_task", 9); err != nil {
		t.Fatalf("BuildCatalogDirScene: %v", err)
	} else if len(static) != 2 || stats.Resolved != 2 || static[0].ConfigID != "SHOP" || static[1].ConfigID != "AGG" {
		t.Errorf("静态目录应只有 SHOP 与没绑步骤的 AGG: %+v stats=%+v", static, stats)
	}
	// 既有合成场景（monster_test）：born09_test 的任务触发刷新器 C2 → 两只；born09_guide 一只。
	if c2, _, err := LoadTaskSpawns(root, "born09_test"); err != nil || len(c2) != 2 || c2[0].StepID != 519 {
		t.Errorf("born09_test: %v %+v", err, c2)
	}
	if g, _, err := LoadTaskSpawns(root, "born09_guide"); err != nil || len(g) != 1 || g[0].StepID != 523 {
		t.Errorf("born09_guide: %v %+v", err, g)
	}
	// 产物缺席 / 目录不存在报错，不静默成空。
	if _, _, err := LoadTaskSpawns(root, "born09_nope"); err == nil {
		t.Error("目录不存在应报错")
	}
	if err := os.Remove(filepath.Join(root, filepath.FromSlash("ini/Scene/born09_guide/npc_creator.xml"))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadTaskSpawns(root, "born09_guide"); err == nil {
		t.Error("产物缺席应报错")
	}
}

// TestLoadTaskSpawnsBornSingle01 新手副本真表锚点（部署数据根与仓内同一份产物）：
// 引导链各杀怪步的步骤怪与区域触发器、子场景 24 个实例去重成一条、对象号不分配。
func TestLoadTaskSpawnsBornSingle01(t *testing.T) {
	root := testRoot(t)
	spawns, samples, err := LoadTaskSpawns(root, "born_single_01")
	if err != nil {
		t.Fatalf("LoadTaskSpawns: %v", err)
	}
	if len(samples) > 0 {
		t.Logf("模板缺席样本: %q", samples)
	}
	byStep := map[int][]TaskSpawn{}
	for _, ts := range spawns {
		byStep[ts.StepID] = append(byStep[ts.StepID], ts)
		if ts.ObjectID != 0 {
			t.Errorf("%s 对象号不该在这里分配: %X", ts.ConfigID, ts.ObjectID)
		}
		if ts.StepType != TaskSubTypeHunter {
			continue // 只核杀怪步（576 是交互步的护院）
		}
		if !ts.Monster || ts.Template["Resource"] == "" {
			t.Errorf("步骤 %d 的 %s 没联查上模板 / 不是怪物族行: %+v", ts.StepID, ts.ConfigID, ts)
		}
	}
	// 1341：518＝头目迟谷摆在湖滩（24 个子场景实例去重成一条）＋触发器；522 只有两个
	// 区域触发器（无血条的 CommonNpc），打手本身不在摆放表里。
	find := func(step int, configID string) *TaskSpawn {
		for i := range byStep[step] {
			if byStep[step][i].ConfigID == configID {
				return &byStep[step][i]
			}
		}
		return nil
	}
	if len(byStep[518]) != 2 || len(byStep[522]) != 2 {
		t.Fatalf("步骤 518 / 522 = %d / %d 条，应为 2 / 2: %+v / %+v", len(byStep[518]), len(byStep[522]), byStep[518], byStep[522])
	}
	chigu := find(518, "bossborn003001")
	if chigu == nil || chigu.X != 155.131 || chigu.Y != 5.749 || chigu.Z != -100.876 ||
		chigu.Wake != 40 || chigu.Chase != 50 || chigu.Refresh != 10*time.Second || !IsCombatScript(chigu.Script) {
		t.Errorf("迟谷摆放异常: %+v", chigu)
	}
	trigger := find(518, "museborn_ydtx_3")
	if trigger == nil || trigger.Radius != 10 {
		t.Errorf("518 触发器异常: %+v", trigger)
	}
	// 追踪文案 hunterinfo_522 的超链接指向 172,6,-124——触发器 2a 就摆在那里（半径 5）。
	anchor := find(522, "museborn_ydtx_2a")
	if anchor == nil || anchor.X != 172.0 || anchor.Y != 6.2 || anchor.Z != -124.0 || anchor.Radius != 5 {
		t.Errorf("522 刷怪锚点异常: %+v", anchor)
	}
	// 触发器行出自怪物族摆放档（Monster 打标），但模板是无血条的 CommonNpc：
	// 玩法面按「模板是不是战斗类」把它和步骤怪分开。
	for _, step := range []int{518, 522} {
		for i := range byStep[step] {
			ts := &byStep[step][i]
			if IsCombatScript(ts.Script) {
				continue
			}
			if !ts.Monster || ts.Script != "CommonNpc" {
				t.Errorf("步骤 %d 的触发器行应是怪物族档里的非战斗类模板: %+v", step, *ts)
			}
		}
	}
	// 其余引导杀怪步：1343 的 519（护院三条）/ 520（韩枫＋触发器）、1346 的 521（杀手八条＋崔仁兴）、
	// 1349 的 534（木桩）。
	counts := map[int]map[string]int{}
	for step, list := range byStep {
		if counts[step] == nil {
			counts[step] = map[string]int{}
		}
		for _, ts := range list {
			counts[step][ts.ConfigID]++
		}
	}
	if counts[519]["Npcborn003005"] != 3 || counts[519]["bossborn003002"] != 0 {
		t.Errorf("步骤 519 异常: %v", counts[519])
	}
	if counts[520]["bossborn003002"] != 1 || counts[520]["museborn_ydtx_9"] != 1 {
		t.Errorf("步骤 520 异常: %v", counts[520])
	}
	if counts[521]["Npcborn003024"] != 8 || counts[521]["bossborn003003"] != 1 {
		t.Errorf("步骤 521 异常: %v", counts[521])
	}
	if counts[534]["funnpcborn003043"] != 1 {
		t.Errorf("步骤 534 异常: %v", counts[534])
	}
	// 523「燃烧的房子」是摆出来的（猎杀目标写的是 cantsuccess，玩法面不拿它当怪）。
	if counts[523]["Npcborn003101"] != 1 {
		t.Errorf("步骤 523 异常: %v", counts[523])
	}
	// 全表没有重复的子场景副本：同一（步骤、模板、落点）至多一条。
	seen := map[string]bool{}
	for _, ts := range spawns {
		key := strconv.Itoa(ts.StepID) + "\x00" + ts.ConfigID + "\x00" + formatCoord(float64(ts.X)) +
			"\x00" + formatCoord(float64(ts.Z)) + "\x00" + formatCoord(float64(ts.Orient))
		if seen[key] {
			t.Errorf("子场景副本没去重: %+v", ts)
		}
		seen[key] = true
	}
}
