package npcfeed

// taskspawn.go 任务触发摆放（官服「任务触发生成」）：摆放行带 TaskSubId 的那条。
// 静态目录把它们闸在外面（join.eligible：不常驻）；这里另行装载，玩法面
// （fssoloworld/taskspawn.go）按玩家的任务步骤现生成——只有做这一步的玩家
// 看得见，步骤过了就撤。
//
// 数据在服务端 XML 产物 ini/Scene/<场景>/npc_creator.xml。客户端 share 摆放树
// 没有 TaskSubId 这一列（部署数据根全树 0 行）——它是服务端专有列，所以这里
// 不看 NINEYIN_DATA_SOURCE，两条来源下都读产物：
//
//	<Property File="attacknpc_creator.xml" x="155.131" y="5.749" z="-100.876"
//	          radius="10.0" WakeupRange="40.0" ChaseRange="50.0"
//	          TaskSubId="518" TaskSubType="1" SubSceneNo="8000"
//	          id="bossborn003001" ay="2.147" amount="1" refreshtime="10000" Random="1" …/>
//
//	TaskSubId    步骤域行号：杀怪步＝HuntList 行 ID（引导链 1341 的 518＝迟谷、
//	             522＝打手；1343 的 519 / 520、1346 的 521、1349 的 534 同理）
//	TaskSubType  步骤子类型，与任务步骤子类型同一套号（1 杀怪 / 2 采集 / 3 交互…）
//	SubSceneNo   子场景实例号：新手副本 born_single_01 是 8000–8023（每人一个），
//	             同一行每个实例一份——装载时按「除 SubSceneNo 外全同」去重
//
// 部署数据根全树 75 个场景 16,546 行（杀怪 11,172 / 采集 4,857 / 交互 366 /
// 护送 87…）。只收白名单类别（pushableFiles）里坐标合法的行；无摆点行按
// amount 展开（expandRandom），模板联查与静态目录同走 spawnOf。对象号不在
// 这里分配——运行时生成时现取。

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// TaskSubTypeHunter 杀怪子类型（TaskSubType）。
const TaskSubTypeHunter = 1

// TaskSpawn 一条任务触发摆放：Spawn 的对象号未定（零值）。
type TaskSpawn struct {
	Spawn
	StepID   int     // TaskSubId
	StepType int     // TaskSubType（0＝没写）
	Radius   float32 // 刷新器 radius（米）；0＝没给
	Desc     string  // 摆放行的 desc（设计师备注；到点刷怪那一行写着落点坐标，见 fssoloworld/taskspawn.go taskSpawnDescPoint）
}

// LoadTaskSpawns 场景的任务触发摆放（文件序）与未装载样本（模板缺席的行，
// ≤12 条——不废整张表，只是这些行不刷）。dir=摆放目录名（大小写不敏感，归一
// 到实际目录名）。产物缺席 / 解析失败报错——调用方留痕、这个场景不刷任务怪。
func LoadTaskSpawns(root, dir string) (spawns []TaskSpawn, samples []string, err error) {
	if root == "" {
		return nil, nil, fmt.Errorf("npcfeed: 数据根缺席")
	}
	if canonical := CanonicalSceneDir(root, dir); canonical != "" {
		dir = canonical
	} else {
		return nil, nil, fmt.Errorf("npcfeed: 摆放目录 %s 不存在", dir)
	}
	path := filepath.Join(root, "ini", "Scene", filepath.FromSlash(dir), "npc_creator.xml")
	rows, err := parsePropRowsFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("npcfeed: 读任务摆放 %s: %w", path, err)
	}
	templates, combat, err := LoadStore(root)
	if err != nil {
		return nil, nil, err
	}
	seen := make(map[string]bool)
	for _, row := range rows {
		if strings.TrimSpace(row["TaskSubId"]) == "" || !pushableFiles[row["File"]] {
			continue
		}
		stepID := intOf(row["TaskSubId"])
		if stepID <= 0 {
			continue
		}
		x, xerr := parseCoord(row["x"])
		y, yerr := parseCoord(row["y"])
		z, zerr := parseCoord(row["z"])
		if xerr != nil || yerr != nil || zerr != nil {
			continue // 坐标缺席的行
		}
		key := taskRowKey(row)
		if seen[key] {
			continue // 另一个子场景实例的同一条
		}
		seen[key] = true
		ay, _ := parseCoord(row["ay"])
		p := Placement{ID: row["id"], File: row["File"], X: x, Y: y, Z: z, AY: ay, Attrs: row}
		radius, _ := parseCoord(row["radius"])
		for _, inst := range expandRandom(p) {
			spawn, ok := spawnOf(inst, templates, combat)
			if !ok {
				if len(samples) < 12 {
					samples = append(samples, fmt.Sprintf("%s:%s 模板缺席", inst.File, inst.ID))
				}
				continue
			}
			spawn.TaskStep, spawn.TaskStepType = stepID, intOf(row["TaskSubType"])
			spawns = append(spawns, TaskSpawn{Spawn: spawn, StepID: stepID, StepType: spawn.TaskStepType, Radius: float32(radius), Desc: row["desc"]})
		}
	}
	return spawns, samples, nil
}

// taskRowKey 去重键：除 SubSceneNo 外的全部属性（属性名排序）。
func taskRowKey(row map[string]string) string {
	names := make([]string, 0, len(row))
	for name := range row {
		if name != "SubSceneNo" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		b.WriteString(name)
		b.WriteByte('=')
		b.WriteString(row[name])
		b.WriteByte('\n')
	}
	return b.String()
}
