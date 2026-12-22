package npcfeed

// subscene.go 子场景副本行去重（静态目录 BuildCatalogDirScene 用）。
//
// 摆放里同一条会按 SubSceneNo（子场景实例号）每个实例复制一份、除 SubSceneNo
// 外全同——新手副本 born_single_01 是 8000–8023（每人一个）：funnpcborn003033
// （赵子亟·财宝）24 行全带号，GatherBorn003001（秘籍残本）也是 24 行全带号。
// 静态目录不分玩家、没有子场景，全部物化＝同一点叠出 24 个模型（模型常驻
// 光效叠成刺眼白团，名字与任务标记也叠）。官服每种只建 1 个（初始账号登陆-
// 完整引导-女.pcapng：到财宝点 003033 / 003037 / 003040 / 003044 / 003045 各
// 1 个；本服此前 003033 一个就 24 个）。
//
// 规则只动带 SubSceneNo 的行：同组（除 SubSceneNo 外全同，键同 taskspawn.go 的
// taskRowKey）里有不带号的行就不物化带号的；组里全带号只留第一行。不带
// SubSceneNo 的纯重复行（随机刷新点 creator 档的写法，如 BossBox_hhlw_01 ×15）
// 原样保留。闸门（eligible）对留下的行照常生效——怪物族 / 宝箱带号整组不注册
// 的行为不变；代表行优先取不带号的，闸前并掉带号的不会连带丢掉本该注册的行。

import "strings"

// dedupeSubScene 返回去重后的行（保持文档序）与并掉的副本行数。
func dedupeSubScene(rows []Placement) ([]Placement, int) {
	sub := make([]bool, len(rows)) // 带号行
	keys := make([]string, len(rows))
	first := make(map[string]int, len(rows))  // 组 → 第一条带号行的下标
	plain := make(map[string]bool, len(rows)) // 组 → 有不带号的行
	for i, p := range rows {
		sub[i] = strings.TrimSpace(p.Attrs["SubSceneNo"]) != ""
		keys[i] = taskRowKey(p.Attrs)
		if !sub[i] {
			plain[keys[i]] = true
			continue
		}
		if _, ok := first[keys[i]]; !ok {
			first[keys[i]] = i
		}
	}
	kept := make([]Placement, 0, len(rows))
	dups := 0
	for i, p := range rows {
		if !sub[i] || !plain[keys[i]] && first[keys[i]] == i {
			kept = append(kept, p)
			continue
		}
		dups++
	}
	return kept, dups
}
