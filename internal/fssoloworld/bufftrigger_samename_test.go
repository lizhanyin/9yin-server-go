package fssoloworld

// bufftrigger_samename_test.go 招式的同名状态行（2026-12-18 裁决：增益给自身、负面给目标）在引擎上的
// 形态：命中挂自身、带招架条件挂自身、出招挂自身（玩家对玩家与打怪两条链）；产物里带着这些形态。

import (
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
)

// 同名状态行的形态（2026-12-18 裁决：增益给自身、负面给目标）：命中挂自身、带「未招架」条件挂自身、
// 出招挂自身——玩家对玩家与打怪两条链上都一样。
func TestTriggerSameNameSelfRows(t *testing.T) {
	f := newPvpFixture(t)
	if !f.s.combatLua().skills.BuffExists(trigFollow) {
		t.Skip("夹具树里没有 " + trigFollow)
	}
	// 命中 → 自身：出招的人身上挂上，受击者没有；两拍都命中，同一个状态重挂，身上只有它一个。
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Target="self" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	a, b, _ := f.strike()
	at, bt := strings.Join(a, " | "), strings.Join(b, " | ")
	if got := f.buffsTextOf(f.a); got != trigFollow+",10s" {
		t.Fatalf("增益给自身：出招的人身上应挂上状态: %q", got)
	}
	if got := f.buffsTextOf(f.b); got != "" {
		t.Fatalf("给自身的不该挂到受击者身上: %q", got)
	}
	// m169：挂的人、来源都是出招的人自己（给受击者的那一帧是 b,a）。
	if !strings.Contains(at, "m169(i:0,s:"+trigFollow+",a,a,") {
		t.Fatalf("出招的人线路上应有状态的挂载帧:\n%s", at)
	}
	if strings.Contains(bt, "m169") {
		t.Fatalf("受击者线路上不该有状态的挂载帧:\n%s", bt)
	}
	// 带「未招架」条件挂自身：对方没招架就挂，招架住了不挂。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Target="self" Cond="unparried" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	f.strike()
	if got := f.buffsTextOf(f.a); got != trigFollow+",10s" {
		t.Fatalf("对方没招架：带「未招架」条件的自身状态应挂上: %q", got)
	}
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Target="self" Cond="unparried" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	f.stanceParrying(f.b)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(time.Second)
	if got := f.buffsTextOf(f.a); got != "" {
		t.Fatalf("对方招架住了：带「未招架」条件的自身状态不该挂: %q", got)
	}
	// 出招 → 自身：受理那一拍就挂上（还没打到人），受击者没有。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" Target="self" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	if got := f.buffsTextOf(f.a); got != trigFollow+",10s" {
		t.Fatalf("出招挂自身：受理那一拍就应挂上: %q", got)
	}
	if got := f.buffsTextOf(f.b); got != "" {
		t.Fatalf("出招挂自身的不该挂到对方身上: %q", got)
	}
	// 打怪：打中怪，状态挂在我身上，怪没有。
	c := newCombatFixture(t, 1, nil)
	withTriggers(t, `<Property ID="`+basicAttack+`" Event="hit" Target="self" Add="`+trigFollow+`"/>`)
	c.s.handleSkillCast(c.pl, castMessage(basicAttack, 100, 5, 200, 1.571, c.target(), 101, 5, 200))
	c.take()
	c.pump(2 * time.Second)
	if got := strings.Join(playerBuffs(c), ","); got != trigFollow {
		t.Fatalf("打中怪：状态应挂在我自己身上: %q", got)
	}
	if got := npcBuffsText(c); got != "" {
		t.Fatalf("给自身的不该挂到怪身上: %q", got)
	}
}

// playerBuffs 玩家身上通用 buff 的 ID。
func playerBuffs(f *combatFixture) []string {
	var out []string
	for _, buff := range f.s.buffsOf(playerHandle(f.pl)) {
		out = append(out, buff.id)
	}
	return out
}

// 产物里的同名状态行带着裁决落定的形态（真表）：锋霜影雪——根（唯快不攻，自己的剑意）出招挂自身，
// _01（不攻自溃）命中挂目标；剑律带「未招架」挂自身；霸王临世出招挂自身；判给谁——云愁 / 开锋（「命中
// 敌人时可获得」：敌人是被打的）、玄毒摧木（带代价的自身增益）给自身，截江（「根据自身…添加」）按性质给
// 目标；破防的关着；关着的行都写了原因。
func TestTriggerProductSameNameRows(t *testing.T) {
	cat := fullTriggers(t)
	if _, _, missing := cat.Count(); missing {
		t.Skip("仓内还没有 Buff_Trigger.xml（go run ./tools/datagen bufftrigger）")
	}
	skills := newPvpFixture(t).s.combatLua().skills
	if skills == nil {
		t.Skip("技能构建产物缺席")
	}
	find := func(id, add string) *bufftrigger.Trigger {
		rows := cat.All(id, 1)
		for i := range rows {
			if rows[i].Event != "*" && rows[i].Add == add {
				return &rows[i]
			}
		}
		return nil
	}
	type shape struct{ event, target, cond string }
	// 同一状态可以有几行（出招一行、命中带条件一行），各等级的描述还不同（剑律低层只写了星图）：哪一档有 wanted
	// 这一种开着的形态就算。
	opened := func(id, add string, want shape) bool {
		for level := 1; level <= 12; level++ {
			for _, row := range cat.All(id, level) {
				if row.Event != "*" && row.Add == add && row.Enabled && row.Event == want.event && row.Target == want.target && row.Cond == want.cond && row.Why == "" {
					return true
				}
			}
		}
		return false
	}
	for _, tc := range []struct {
		skill, add string
		want       shape
	}{
		{"CS_jh_hyjf02", "buf_CS_jh_hyjf02", shape{"cast", "self", ""}},
		{"CS_jh_hyjf02", "buf_CS_jh_hyjf02_01", shape{"hit", "victim", ""}},
		{"CS_jh_hyjf03", "buf_CS_jh_hyjf03_01", shape{"hit", "victim", ""}},
		{"CS_jh_tqjf02", "buf_CS_jh_tqjf02_01", shape{"hit", "victim", ""}},
		{"CS_jh_chz07", "buf_CS_jh_chz07_01", shape{"hit", "victim", ""}},
		{"CS_jhgp_wjj02", "buf_CS_jhgp_wjj02", shape{"cast", "self", ""}}, // 剑律出招挂；带「未招架」那一行说的是星图，关着（见下）
		{"CS_jh_lhbwq04", "buf_CS_jh_lhbwq04", shape{"cast", "self", ""}},
		{"CS_jl_zfd04", "buf_CS_jl_zfd04", shape{"hit", "victim", "broke"}}, // 妄图招架之敌：这一招是虚招，举架的人挨它就是破架（v1.11；实招的照旧 parried）
		{"CS_em_lbc03_hide", "buf_CS_em_lbc03_hide", shape{"hit", "self", ""}},
		{"CS_jh_tgf06", "buf_CS_jh_tgf06", shape{"hit", "self", "unparried"}},
		{"CS_jl_shuangci02", "buf_CS_jl_shuangci02", shape{"cast", "self", ""}},
		// 没点名的：全文的对象词与负面 / 增益相反、状态自己写了效果的，照负面 / 增益开着（2026-12-18 对象词的尺子）。
		{"CS_jh_cqgf07", "buf_CS_jh_cqgf07", shape{"hit", "victim", ""}}, // 赤目焚情：「自身获得“狂乱”」是别的效果
		{"CS_jz_yxjf01_hide", "buf_CS_jz_yxjf01_hide", shape{"hit", "self", ""}},
		{"wx_jh_mnq03", "buf_wx_jh_mnq03", shape{"hit", "self", ""}}, // 「同时提高自身闪避10%」
	} {
		if !skills.BuffExists(tc.add) {
			t.Logf("夹具树里没有 %s，这一条不核", tc.add)
			continue
		}
		if row := find(tc.skill, tc.add); row == nil {
			t.Errorf("产物里没有 %s 挂 %s 的行", tc.skill, tc.add)
		} else if !opened(tc.skill, tc.add, tc.want) {
			t.Errorf("%s 挂 %s 应有 %s 挂 %s cond=%q 开着的一行，实得首行 event=%s target=%s cond=%q enabled=%v why=%s", tc.skill, tc.add,
				tc.want.event, tc.want.target, tc.want.cond, row.Event, row.Target, row.Cond, row.Enabled, row.Why)
		}
	}
	// 关着的行都写了原因；同一状态的各行（出招 / 命中带条件）原因可以不同，至少一行是这一个。
	closedWith := func(id, add, why string) {
		rows := cat.All(id, 1)
		found := false
		for _, row := range rows {
			if row.Event == "*" || row.Add != add {
				continue
			}
			if row.Enabled {
				t.Errorf("%s 挂 %s 应关着（%s），实有开着的一行: %+v", id, add, why, row)
				return
			}
			found = found || strings.HasPrefix(row.Why, why)
		}
		if !found {
			t.Errorf("%s 挂 %s 应关着写明「%s」", id, add, why)
		}
	}
	// 「击破 / 破防」＝被招架住的那一击把招架值打到 0（引擎 broke，2026-12-18 加）：带着条件开着；
	// 对方的姿态 / 对方带着的状态 / 仅对玩家 / 自身带着的状态同理。
	for _, tc := range []struct {
		skill, add string
		want       shape
	}{
		{"CS_xd_xdj03", "buf_CS_xd_xdj03", shape{"hit", "self", "broke"}},                           // 血·饮：「击破敌人招架时，自身获得」
		{"CS_xt_yjjx01", "buf_CS_xt_yjjx01", shape{"hit", "victim", "tdown,unparried"}},             // 命中已倒地敌人时
		{"CS_cf_yjqf01_hide", "buf_CS_cf_yjqf01_hide", shape{"hit", "self", "tair,unparried"}},      // 命中空中目标时
		{"CS_sl_lzs05", "buf_CS_sl_lzs05", shape{"hit", "victim", "tbuff:buf_CS_sl_lzs01"}},         // 目标处于「虚」状态
		{"CS_xy_shl04", "buf_CS_xy_shl04", shape{"hit", "victim", "broke,player"}},                  // 「观火」状态仅对玩家有效
		{"CS_jh_hlzmg03", "buf_CS_jh_hlzmg03", shape{"hit", "victim", "buff:buf_CS_jh_hlzmg05_01"}}, // 自身存在「梦寐」状态时
	} {
		if !skills.BuffExists(tc.add) {
			t.Logf("夹具树里没有 %s，这一条不核", tc.add)
			continue
		}
		if !opened(tc.skill, tc.add, tc.want) {
			row := find(tc.skill, tc.add)
			t.Errorf("%s 挂 %s 应有 %s 挂 %s cond=%q 开着的一行，实得首行 %+v", tc.skill, tc.add, tc.want.event, tc.want.target, tc.want.cond, row)
		}
	}

	// 条件系不到这一行的、给谁两可的、条件里的状态没人挂的：照旧关着写明。
	closedWith("CS_jh_ftbz03", "buf_CS_jh_ftbz03", "招式的同名状态：状态名是别的招式的名字") // 千寻云岭：参横易晓是 CS_jh_ftbz02 的（2026-12-22 按名归位；原先关在「招架 / 暴击写的是对目标的效果」）
	closedWith("CS_xt_gqml09", "buf_CS_xt_gqml09", "招式的同名状态：带条件：目标姿态")    // 倒地管的是额外伤害，不管定太平
	closedWith("CS_jh_xfsyt04", "buf_CS_jh_xfsyt04", "招式的同名状态：状态的名字就是控制")
	closedWith("CS_single_yfs", "buf_CS_single_yfs", "招式的同名状态：带条件：限定对象/场合")      // 仅对玩家管的是鼻青脸肿
	closedWith("CS_jh_ncd04", "buf_CS_jh_ncd04", "招式的同名状态：带条件：招架 / 暴击写的是对目标的效果") // 棹青罗是自身那一份
	closedWith("CS_jh_plbz01", "buf_CS_jh_plbz01", "招式的同名状态：带条件：要带着的状态本服没有开着的行挂它")
	// 范围内 / 单个目标：引擎没有这两种挂法，关着写明（给己方的 v1.13 起按队伍挂开了，见下面 v1.13 那一段）。
	closedWith("CS_fire", "buf_CS_fire", "招式的同名状态：给的是范围内")                       // 烟雾范围内的敌人
	closedWith("CS_jh_dl07", "buf_CS_jh_dl07", "招式的同名状态：给的是范围内")                 // 每2秒给处于风区内的敌人
	closedWith("CS_jz_yxjf06", "buf_CS_jz_yxjf06", "招式的同名状态：给的是范围内")             // 琴：箫声屏障范围内的敌人
	closedWith("CS_jh_jgjf05", "buf_CS_jh_jgjf05", "招式的同名状态：给的是范围内")             // 阵法：天盘剑阵
	closedWith("CS_jh_jgmnc05_hide", "buf_CS_jh_jgmnc05_hide", "招式的同名状态：只给一个目标") // 第一个命中的敌方目标
	// 点地技（命中区在选定的那一点）给队友的那一片：引擎只有以自己为圆心的挂法，关着写明（v1.13）。
	for _, tc := range []struct{ skill, add string }{{"CS_jh_zf07", "buf_CS_jh_zf07"}, {"CS_em_pxcyz05_hide", "buf_CS_em_pxcyz05_hide"}} {
		closed, why := true, ""
		for level := 1; level <= 13; level++ {
			for _, row := range cat.All(tc.skill, level) {
				if row.Event == "*" || row.Add != tc.add {
					continue
				}
				closed = closed && !row.Enabled
				if strings.HasPrefix(row.Why, "招式的同名状态：给的是选定点范围内的队友") {
					why = row.Why
				}
			}
		}
		if !closed || why == "" {
			t.Errorf("%s 挂 %s（点地技）应各档都关着、写了队友的那一档写明选定点范围: 关着=%t why=%q", tc.skill, tc.add, closed, why)
		}
	}
	// v1.13（2026-12-20）：给己方的按队伍挂（allies:R 含自己 / mates:R 不含自己）、非伤害技给选中的那一个人（aimed）、
	// 「蓄力招式，」是类型标签、「若 X，则…越高」管的是强多少、「若自身存在 N 层」落 buffn——都开着。
	for _, tc := range []struct {
		skill, add string
		want       shape
	}{
		{"CS_jh_xfz05", "buf_CS_jh_xfz05", shape{"cast", "mates:20", ""}},                          // 天鼓雷音如来印-光环：周围 20 米小队队友（自身不回）
		{"CS_gm_txjj04", "buf_CS_gm_txjj04", shape{"cast", "allies:10", ""}},                       // 千山暮雪：周边队友
		{"wuji_CS_sjy_klbx04", "buf_wuji_CS_sjy_klbx04", shape{"cast", "allies:5", ""}},            // 腾龙翻云：龙啸；别的句子里的「未招架的敌人」不带
		{"CS_sj_syxz06", "buf_CS_sj_syxz06", shape{"cast", "aimed", ""}},                           // 通经活络：为目标（队友或自身）添加（裁决表）
		{"CS_jh_mlyqj05_m", "buf_CS_jh_mlyqj05_m", shape{"cast", "aimed", ""}},                     // 生死相许：为配偶添加护花郎（裁决表）
		{"wx_gb_lhz04", "buf_wx_gb_lhz04", shape{"cast", "self", ""}},                              // 易容：化装成目标对象的样子，状态在自己身上（裁决表）
		{"CS_wd_qfjf02", "buf_wd_qfjf02", shape{"hit", "victim", ""}},                              // 浊泾清渭：「蓄力招式，」是类型标签
		{"CS_jh_lhbwq02", "buf_CS_jh_lhbwq02", shape{"hit", "self", "buffn:buf_CS_jh_lhbwq01:10"}}, // 若自身存在10层扑食
		{"CS_jh_fxjf01", "buf_CS_jh_fxjf01", shape{"hit", "self", "tdown"}},                        // 若击中倒地目标
		{"CS_jh_dldm06", "buf_CS_jh_dldm06", shape{"hit", "victim", "tbuff:buf_CS_jh_dldm05"}},     // 若敌人已经“气血混乱”
	} {
		if !skills.BuffExists(tc.add) {
			t.Logf("夹具树里没有 %s，这一条不核", tc.add)
			continue
		}
		if !opened(tc.skill, tc.add, tc.want) {
			row := find(tc.skill, tc.add)
			t.Errorf("v1.13：%s 挂 %s 应有 %s 挂 %s cond=%q 开着的一行，实得首行 %+v", tc.skill, tc.add, tc.want.event, tc.want.target, tc.want.cond, row)
		}
	}
	// 「与队友一起」「目标与自身互相共鸣」的出两行：挂给选中的那一个人、自己也一份。
	for _, id := range []string{"CS_kl_hqxxp06_hide", "wx_jh_lszf06"} {
		aimed, self := false, false
		for _, row := range cat.All(id, 1) {
			if row.Event == "cast" && row.Enabled {
				aimed = aimed || row.Target == "aimed"
				self = self || row.Target == "self"
			}
		}
		if !aimed || !self {
			t.Errorf("v1.13：%s 应有出招挂给选中的人（aimed）与挂给自己（self）两行: aimed=%v self=%v", id, aimed, self)
		}
	}
	// 「消耗 N 层」系在这一行上的落 Cost；「若目标存在“束风”状态，改为昏迷」——被换掉的这一行要在目标没有束风时才挂。
	if row := find("CS_jh_lldf03_hide", "buf_CS_jh_lldf03_hide"); row == nil || !row.Enabled || row.Cost != "buf_CS_jh_lldf06:1" ||
		row.Cond != "broke,ntbuff:buf_CS_jh_lldf01_hide" || row.Event != "hit" {
		t.Errorf("v1.13：定身应是命中、破防、目标没有束风、带 Cost 山截海断 1 层: %+v", row)
	}
	// 没点名的带着几率开着：几率写在对面那一份小句里的不是挂它的条件（花袭 ←「有30%几率为自身添加“花意”」）。
	closedWith("CS_jh_gxfhj01", "buf_CS_jh_gxfhj01", "招式的同名状态：没点名，招架 / 几率写的是对自身那一份")
	// 截江（「根据自身星图状态层数添加」）：各档都是给目标，没有一档给了自己。
	if skills.BuffExists("buf_CS_jhgp_wjj04") {
		for _, row := range cat.All("CS_jhgp_wjj04", 1) {
			if row.Event != "*" && row.Add == "buf_CS_jhgp_wjj04" && row.Enabled && row.Target != "victim" {
				t.Errorf("截江是负面，应给目标: %+v", row)
			}
		}
	}
}

// 订正表（Buff_Trigger_Override.xml）里 2026-12-18 按裁决写的行：装载后就是这些形态（产物＋订正表）；被顶替的
// 产物行不再生效——一弹指顷不挂对方、风起云歌第三段不挂僵直。
func TestTriggerOverrideRulings(t *testing.T) {
	cat := fullTriggers(t)
	if _, _, missing := cat.Count(); missing {
		t.Skip("仓内还没有 Buff_Trigger.xml（go run ./tools/datagen bufftrigger）")
	}
	skills := newPvpFixture(t).s.combatLua().skills
	if skills == nil {
		t.Skip("技能构建产物缺席")
	}
	// 哪一档里有这一种开着的行（载体逐级落行的，订正行每一档各一行）。剑指苍龙 / 轻弄梅雪 / 水月镜花的出招霸体 2026-12-22 起由产物出
	// （cast-armor，订正表里的手写行删了），形态一样——不看来源。
	manual := func(id, add string) (event, target, cond string, ok bool) {
		for level := 1; level <= 19; level++ {
			for _, row := range cat.All(id, level) {
				if row.Event != "*" && row.Add == add && row.Enabled {
					return row.Event, row.Target, row.Cond, true
				}
			}
		}
		return
	}
	for _, tc := range []struct {
		skill, add, event, target, cond string
	}{
		{"CS_jh_chz03", "buf_CS_jh_chz03", "cast", "self", ""},                 // 一弹指顷：出招人自己的状态
		{"CS_jh_yfjb04_1", "buf_CS_jh_yfjb04_2", "hit", "victim", "unparried"}, // 风起云歌第二段：未招架目标僵直
		{"CS_jh_qxj07", "buf_CS_jh_qxj06_1", "hit", "self", "unparried"},       // 破军：武曲给自身
		{"CS_single_wh3", "buf_CS_single_wh3", "hit", "victim", ""},            // 沙海之鸣：给被打到的目标
		{"CS_jh_jsjf05", "buf_CS_jh_jsjf05_02", "cast", "self", ""},            // 出招过程的霸体
		{"CS_jh_qzjf03", "buf_CS_jh_qzjf03_01", "cast", "self", ""},
		{"CS_wh_hyj02", "buf_CS_wh_hyj02_01", "cast", "self", ""},
		// 第二批（同日下午）：出招载体的根状态挂自身。
		{"CS_jh_jysg09", "buf_CS_jh_jysg09", "cast", "self", ""}, // 大哉乾元：滞空 10 秒的根
		{"CS_jh_yfjb04", "buf_CS_jh_yfjb04", "hit", "self", ""},  // 风起云歌：命中后可再施展的自身标记
		{"CS_jh_yfjb04_1", "buf_CS_jh_yfjb04_1", "hit", "self", ""},
		{"CS_th_bhcs04", "buf_CS_th_bhcs04", "cast", "self", ""},                        // 箫：音律商
		{"CS_xt_gqml03", "buf_CS_xt_gqml03", "cast", "self", "buff:buf_CS_xt_gqml08_1"}, // 不可打断：带志斗战条件（志斗战是 _1）
		{"CS_3times", "buf_CS_3times", "cast", "self", ""},                              // 剩余次数：自身的计数
	} {
		if !skills.BuffExists(tc.add) {
			t.Errorf("%s：订正表挂的状态在 buff 目录里没有", tc.add)
			continue
		}
		event, target, cond, ok := manual(tc.skill, tc.add)
		if !ok || event != tc.event || target != tc.target || cond != tc.cond {
			t.Errorf("%s 挂 %s 应有订正行 %s 挂 %s cond=%q，实得 event=%s target=%s cond=%q（有=%v）", tc.skill, tc.add,
				tc.event, tc.target, tc.cond, event, target, cond, ok)
		}
	}
	// 武曲可多层：订正行用 Overlay 覆写叠加上限（逐级行的 OverlayCount 是 0）。
	for _, row := range cat.All("CS_jh_qxj07", 1) {
		if row.Event != "*" && row.Add == "buf_CS_jh_qxj06_1" && row.Enabled && row.Overlay != 49 {
			t.Errorf("破军挂武曲应 Overlay=49，实得 %d: %+v", row.Overlay, row)
		}
	}
	// 星落调息是自身的调息计时：产物行记的「给目标」由订正表改成关着写明原因。
	found := false
	for _, row := range cat.All("wuji_CS_xmg_xtxjf01", 1) {
		if row.Event == "*" || row.Add != "buf_wuji_CS_xmg_xtxjf01" {
			continue
		}
		if row.Enabled || !strings.Contains(row.Why, "给自身的调息计时") {
			t.Errorf("星落调息应关着写明是自身的调息计时: %+v", row)
		}
		found = true
	}
	if !found {
		t.Errorf("星落调息应有行")
	}
	// 被顶替的：各等级都没有开着挂对方的一行。
	for _, tc := range [][2]string{{"CS_jh_chz03", "buf_CS_jh_chz03"}, {"CS_jh_yfjb04_2", "buf_CS_jh_yfjb04_2"}} {
		for level := 1; level <= 19; level++ {
			for _, row := range cat.All(tc[0], level) {
				if row.Event != "*" && row.Add == tc[1] && row.Target == "victim" && row.Enabled {
					t.Errorf("%s 的 %s 挂对方应由订正表关掉，%d 档还开着: %+v", tc[0], tc[1], level, row)
				}
			}
		}
	}
	// 同日审查按属性包 / 文本表关掉的四行（原因见各行 Why）：各等级都没有开着的一行。
	for _, tc := range [][2]string{
		{"CS_single_hqes", "buf_CS_single_hqes"}, // 脚下那道黄泉是傀儡对象的：挂出招人身上＝15 秒免受控、不能被锁定
		{"CS_dh_txxhjp02", "buf_CS_dh_txxhjp02"}, // 没有名字、没有属性包：只有图标
		{"CS_dh_txxhjp04", "buf_CS_dh_txxhjp04"}, // 没有属性包：只有图标
		{"CS_xt_yjjx06", "buf_CS_xt_yjjx06"},     // 拆斧标记：解除形态摘不掉
	} {
		why := false
		for level := 1; level <= 19; level++ {
			for _, row := range cat.All(tc[0], level) {
				if row.Event == "*" || row.Add != tc[1] || row.Source != "manual" {
					continue
				}
				if row.Enabled {
					t.Errorf("%s 挂 %s 应由订正表关掉，%d 档还开着: %+v", tc[0], tc[1], level, row)
				}
				why = why || strings.Contains(row.Why, "审查 2026-12-18")
			}
		}
		if !why {
			t.Errorf("%s 挂 %s 应关着写明审查原因", tc[0], tc[1])
		}
	}
	// 带状态条件的订正行：条件里的状态得有开着的行会挂。志斗战是 buf_CS_xt_gqml08_1（内功招架成功挂它）；
	// buf_CS_xt_gqml08 是内功常驻 buff 的号、身上没有，写成它这一行永不触发。
	added := map[string]bool{}
	cat.Each(func(r bufftrigger.Trigger) bool {
		added[r.Add] = added[r.Add] || (r.Enabled && r.Add != "" && r.Event != "*")
		return true
	})
	for _, row := range cat.All("CS_xt_gqml03", 1) {
		if row.Event == "*" || row.Add != "buf_CS_xt_gqml03" || !row.Enabled {
			continue
		}
		for _, cond := range row.CondList() {
			if id, ok := strings.CutPrefix(cond, bufftrigger.CondBuff); ok && !added[id] {
				t.Errorf("武雄怒挂不可打断的条件 %q：没有任何开着的行会挂这个状态", cond)
			}
		}
	}
}

// 状态只有 1 档、载体 3 档：按最高档挂——层超出去属性包按（buff, 层）取不到等级层那一份，只剩图标
// （同名状态大多只有一档，招式有十几层）。
func TestTriggerAddBuffClampsLevel(t *testing.T) {
	const one = "buf_CS_jhgp_wjj02" // 剑律：逐级行只有 1 档
	f := newPvpFixture(t)
	if !f.s.combatLua().skills.BuffExists(one) {
		t.Skip("夹具树里没有 " + one)
	}
	if top := f.s.combatLua().skills.BuffTopLevel(one); top != 1 {
		t.Fatalf("剑律应只有 1 档: %d", top)
	}
	withTriggers(t, `<Property ID="buf_carrier" Event="hit" Target="self" Add="`+one+`"/>`)
	f.jianghu(f.a)
	carrierOn(f, f.a, "buf_carrier", 3)
	f.strike()
	if got := buffLevelOf(f, f.a, one); got != 1 {
		t.Fatalf("载体 3 档、状态只有 1 档：应按 1 档挂，实得 %d", got)
	}
}

// 状态名是别的招式的名字（2026-12-22，生成器 giver.go 的 otherOwners / displacedStates）：状态按号挂在敛影逃形
// （buf_CS_jh_myjf02）名下却叫「魅影幢幢」——敛影逃形不挂它，魅影幢幢（CS_jh_myjf07）命中给自身挂；同类的几招都关着、
// 原因写着是哪一招的；名字是本招的名字、挂在别的招式号下的，描述点名或写了效果的补进来开着。
func TestTriggerProductStateNamedAfterOtherSkill(t *testing.T) {
	cat := fullTriggers(t)
	if _, _, missing := cat.Count(); missing {
		t.Skip("仓内还没有 Buff_Trigger.xml（go run ./tools/datagen bufftrigger）")
	}
	otherSkill := "状态名是别的招式的名字"
	for _, tc := range []struct{ skill, add string }{
		{"CS_jh_myjf02", "buf_CS_jh_myjf02"},   // 敛影逃形 ← 魅影幢幢
		{"CS_jy_yzq02", "buf_CS_jy_yzq02"},     // 鹰扬万里 ← 大鹏展翼
		{"CS_kl_syl02", "buf_CS_kl_syl02"},     // 洒洒灵空 ← 朝云暮雨
		{"CS_kl_syl03", "buf_CS_kl_syl03"},     // 鱼戏冷泉 ← 朝云暮雨
		{"CS_xy_shl01_1", "buf_CS_xy_shl01_1"}, // 石火电光 ← 刀山火海
	} {
		for level := 1; level <= 12; level++ {
			for _, row := range cat.All(tc.skill, level) {
				if row.Event == "*" || row.Add != tc.add {
					continue
				}
				if row.Enabled || !strings.Contains(row.Why, otherSkill) {
					t.Errorf("%s 的 %s 应关着、原因写明是别的招式的: %+v", tc.skill, tc.add, row)
				}
			}
		}
	}
	for _, tc := range []struct{ skill, add, event, target string }{
		{"CS_jh_myjf07", "buf_CS_jh_myjf02", "hit", "self"},        // 魅影幢幢：并为自身添加“魅影幢幢”
		{"CS_jh_ftbz02", "buf_CS_jh_ftbz03", "cast", "self"},       // 参横易晓：写了效果（【封天掌】招式伤害提高30%）
		{"CS_jh_jhsyd02", "buf_CS_jh_jhsyd04_01", "hit", "victim"}, // 听竹问心：命中未招架的敌人内功防御降低15%
		{"wx_wd_tymz03", "buf_wx_wd_tymz01_05", "hit", "self"},     // 天王托塔：自身增益挂在饿虎扑食的号下
	} {
		found := false
		for level := 1; level <= 12 && !found; level++ {
			for _, row := range cat.All(tc.skill, level) {
				if row.Event == tc.event && row.Add == tc.add && row.Enabled && row.Target == tc.target && row.Why == "" {
					found = true
					break
				}
			}
		}
		if !found {
			t.Errorf("%s 应有 %s → %s 挂 %s 的开着行", tc.skill, tc.event, tc.target, tc.add)
		}
	}
	// 天王托塔的减速：生成器那一行带着「存在怒海奔潮」的条件，订正表顶成无条件的。
	var slow *bufftrigger.Trigger
	for _, row := range cat.All("wx_wd_tymz03", 1) {
		if row.Event == "hit" && row.Add == "buf_wx_wd_tymz03" {
			slow = &row
		}
	}
	if slow == nil || !slow.Enabled || slow.Cond != "" || slow.Target != "victim" || !slow.FromOverride() {
		t.Fatalf("天王托塔的减速应由订正表顶成无条件的: %+v", slow)
	}
}
