package fssoloworld

// cardhair_test.go 风物志「与服饰分开的头发」＝图纸（cardhair.go）：卡 → 图纸的四条线（精确 /
// 变体 / 点名 / 礼盒张数）、按卡名补（没配头的卡）、两个入包漏斗跟着发、开礼盒的三条路按礼盒
// 说明的张数发、GM 回执（gm card give / gm item / gm card hair）、真实数据根核对与礼盒对账
// （NINEYIN_CARD_ROOT）。夹具在卡牌夹具树（writeCardTree：卡 40 男女各带头、卡 9 男装自带
// Hat）上补图纸：卡 40 只有精确那张；卡 44「测试变体卡」四条线都有。

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/attire"
	"github.com/lizhanyin/9yin-server-go/internal/carddata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/itembox"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 夹具图纸（tool_item.ini 的 Tab_ 节）与卡牌道具。
const (
	cardHairMaleBP   = "Tab_b_helmet0040"
	cardHairFemaleBP = "Tab_g_helmet0040"
	cardHairCardItem = "card_item_10040"
	cardHairCard44   = "card_item_10044"
	cardHairCard45   = "card_item_10045"
	cardHairCard48   = "card_item_10048"

	// 卡 44 要跟的图纸（整单、ConfigID 升序）：男＝精确、变体、三张点名（一张说明不带引号）；
	// 女＝精确、两张点名。
	cardHair44Male   = "Tab_b_head_044,Tab_b_head_044_1,Tab_b_head_044m,Tab_b_head_044n,Tab_b_head_044u"
	cardHair44Female = "Tab_g_head_044,Tab_g_head_044n,Tab_g_head_044u"
	// 卡 48「测试变体卡（30天）」没配头：按卡名补——卡名去掉时限尾巴＝测试变体卡，点名点到的
	// 同性别图纸都算（别的卡的头也算：自己没有精确那张）。
	cardHair48Male   = "Tab_b_head_044_1b,Tab_b_head_044c,Tab_b_head_044m,Tab_b_head_044n,Tab_b_head_044u"
	cardHair48Female = "Tab_g_head_044c,Tab_g_head_044n,Tab_g_head_044u"
)

// writeCardHairTree 卡牌夹具树＋图纸：
//   - 卡 40 的头男女各一张图纸；女头同模型另有一张带 `_b` 的（取 ConfigID 最小的）；
//     干扰项：衣位图纸撞上男头的模型、男图纸的外观包里女模型＝女头、外观包不在表里的图纸；
//   - 卡 43：头表配了头，图纸目录里没有对得上的；
//   - 卡 44「测试变体卡」：头 obj\char\<b|g>_card\head44。男号＝精确（Tab_b_head_044）＋变体
//     （同目录只差 _1 的 Tab_b_head_044_1；同模型另有一张 _1b，只取小号）＋点名（说明里写了
//     「购买风物志“测试变体卡”」的 Tab_b_head_044n，与放在 desc2.idres 里的 Tab_b_head_044m；说明
//     不带引号的 Tab_b_head_044u）；干扰项：同目录不同主干（044x）、别的目录同主干（Tab_b_head_094_1）、
//     与精确同模型（044_9）、衣位图纸撞上变体模型（Tab_b_cloth_044v，只认帽位）、说明点了名但
//     不是帽位（Tab_b_cloth_044n）、点名里的女图纸、说明不带「购买」的（044r「易色为蓝后可在神秘
//     裁缝处领取」、不带引号的 044w、不带「购买」的 044z「激活风物志“测试变体卡”即可获得」）、
//     模型是别的卡的头（044c 是卡 46 的头）、变体的绑定版也点了名
//     （044_1b）。女号＝精确＋两张点名，男图纸都不算；
//   - 卡 45「测试无头卡」：没配头，说明里点了它的 Tab_b_head_045n——按卡名补；Tab_b_head_045t 是
//     「配套头饰」（与 045n 同模型的绑定版），只在礼盒写的张数不够时补；
//   - 卡 46「测试原版卡」：头 head46 ＝ Tab_b_head_044c 的模型（044c 的说明点的是「测试变体卡」，
//     号又比 Tab_b_head_046 小——它仍是卡 46 的精确那张，不跟到卡 44 上）；卡 47「测试原版卡乙」
//     是女号侧的同款（头 head47 ＝ Tab_g_head_044c 的模型）；
//   - 卡 48「测试变体卡（30天）」：没配头，卡牌道具名「测试变体卡(限时）」（括号中英混写）——
//     按去掉时限尾巴的卡名补；
//   - 卡 49「测试限时卡（1天）」：卡名点了它两张图纸（Tab_b/g_head_049、Tab_b_head_049b）；道具名却是
//     「测试无头卡（1天）」——卡名先认，不多拿测试无头卡的；礼盒 box_test_049 只点卡名；
//   - 卡 50「测试只有卡名」：卡名没被点到，靠道具名「测试靠道具名（7天）」找到 Tab_b_head_050、
//     Tab_b_head_050b；礼盒 box_test_050 只点道具名；
//   - 卡 51「测试靠第二道具」：卡名与主道具名都没被点到，第二个道具叫「测试靠道具名（30天）」——
//     发进包的是哪个道具，就按哪个道具的名找；
//   - 礼盒 box_test_*：说明写法各一种（标签、句里列两张卡、张数在 _1 那行、*N 写法、没写张数、
//     点的是别的卡、女号多得一涨），见 desc.idres。
//
// 页码是给用例分页用的：卡牌道具落第 3 页、卡 40 的女头图纸第 1 页、男图纸与卡 44 的图纸第 2 页
// （方便试「图纸页满、卡照发」）。2076 的男模型写成正斜杠＋大写：模型对要归一。
func writeCardHairTree(t *testing.T) string {
	t.Helper()
	root := writeCardTree(t)
	section := func(lines ...string) string { return strings.Join(append(lines, ""), "\n") }
	writeMore := func(rel, extra string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		old, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, withTail(string(old), extra), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeNew := func(rel, content string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	boxItem := func(id, name string) string {
		return section("["+id+"]", "ItemType=2102", "script=BoxItem", "Name="+name, "ViewID=1", "MaxAmount=1")
	}
	writeMore("share/item/tool_item.ini", strings.Join([]string{
		section("["+cardHairCardItem+"]", "ItemType=88", "CardID=40", "Name=测试整套卡", "ViewID=3", "MaxAmount=30"),
		section("[card_item_10043]", "ItemType=88", "CardID=43", "Name=对不上图纸的卡"),
		section("["+cardHairMaleBP+"]", "ItemType=601", "ArtPack=2076", "Name=测试头图纸（男）", "ViewID=2", "MaxAmount=30"),
		section("["+cardHairFemaleBP+"]", "ItemType=601", "ArtPack=2077", "Name=测试头图纸（女）", "ViewID=1", "MaxAmount=30"),
		section("[Tab_g_helmet0040_b]", "ItemType=601", "ArtPack=2077", "Name=测试头图纸·绑定（女）", "ViewID=1", "MaxAmount=30"),
		section("[Tab_b_cloth_decoy]", "ItemType=602", "ArtPack=2076", "Name=撞模型的衣图纸", "ViewID=1"),
		section("[Tab_b_helmet_decoy]", "ItemType=601", "ArtPack=2078", "Name=只带女模型的男图纸", "ViewID=1"),
		section("[Tab_b_helmet_nopack]", "ItemType=601", "ArtPack=9998", "Name=没有外观包的图纸", "ViewID=1"),
		section("["+cardHairCard44+"]", "ItemType=88", "CardID=44", "Name=测试变体卡", "ViewID=3", "MaxAmount=30"),
		section("["+cardHairCard45+"]", "ItemType=88", "CardID=45", "Name=测试无头卡", "ViewID=3", "MaxAmount=30"),
		section("[Tab_b_head_044]", "ItemType=601", "ArtPack=2081", "Name=测试变体头图纸（男）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_044_1]", "ItemType=601", "ArtPack=2082", "Name=测试变体头图纸·变体", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_044_1b]", "ItemType=601", "ArtPack=2082", "Name=测试变体头图纸·变体（大号）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_044_9]", "ItemType=601", "ArtPack=2081", "Name=与精确同模型的另一张", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_044x]", "ItemType=601", "ArtPack=2083", "Name=同目录不同主干", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_094_1]", "ItemType=601", "ArtPack=2089", "Name=别的目录同主干", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_044m]", "ItemType=601", "ArtPack=2090", "Name=点名图纸·desc2（男）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_044n]", "ItemType=601", "ArtPack=2084", "Name=点名图纸（男）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_044u]", "ItemType=601", "ArtPack=2095", "Name=点名图纸·没引号（男）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_044w]", "ItemType=601", "ArtPack=2100", "Name=易色后才领的·没引号", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_044z]", "ItemType=601", "ArtPack=2103", "Name=激活后才给的", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_cloth_044n]", "ItemType=602", "ArtPack=2087", "Name=点了名的衣位图纸", "ViewID=1"),
		section("[Tab_g_head_044]", "ItemType=601", "ArtPack=2085", "Name=测试变体头图纸（女）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_g_head_044n]", "ItemType=601", "ArtPack=2086", "Name=点名图纸（女）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_g_head_044u]", "ItemType=601", "ArtPack=2096", "Name=点名图纸·没引号（女）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_045n]", "ItemType=601", "ArtPack=2088", "Name=点名了没配头的卡", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_045t]", "ItemType=601", "ArtPack=2088", "Name=配套头饰（男）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_046]", "ItemType=601", "ArtPack=2092", "Name=测试原版卡的头", "ViewID=2", "MaxAmount=30"),
		section("[Tab_g_head_044c]", "ItemType=601", "ArtPack=2093", "Name=别的卡的女头", "ViewID=2", "MaxAmount=30"),
		section("[Tab_g_head_047]", "ItemType=601", "ArtPack=2093", "Name=测试原版卡乙的头", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_cloth_044v]", "ItemType=602", "ArtPack=2094", "Name=撞变体模型的衣位图纸", "ViewID=1"),
		section("[Tab_b_head_044c]", "ItemType=601", "ArtPack=2092", "Name=别的卡的头", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_044r]", "ItemType=601", "ArtPack=2091", "Name=易色后才领的", "ViewID=2", "MaxAmount=30"),
		section("["+cardHairCard48+"]", "ItemType=88", "CardID=48", "Name=测试变体卡(限时）", "ViewID=3", "MaxAmount=30"),
		section("[card_item_10049]", "ItemType=88", "CardID=49", "Name=测试无头卡（1天）", "ViewID=3", "MaxAmount=30"),
		section("[card_item_10050]", "ItemType=88", "CardID=50", "Name=测试靠道具名（7天）", "ViewID=3", "MaxAmount=30"),
		section("[card_item_10051]", "ItemType=88", "CardID=51", "Name=测试没被点名的主道具", "ViewID=3", "MaxAmount=30"),
		section("[card_item_10052]", "ItemType=88", "CardID=51", "Name=测试靠道具名（30天）", "ViewID=3", "MaxAmount=30"),
		section("[Tab_b_head_049]", "ItemType=601", "ArtPack=2097", "Name=限时卡的图纸（男）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_049b]", "ItemType=601", "ArtPack=2101", "Name=限时卡的图纸乙（男）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_g_head_049]", "ItemType=601", "ArtPack=2098", "Name=限时卡的图纸（女）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_050]", "ItemType=601", "ArtPack=2099", "Name=靠道具名的图纸（男）", "ViewID=2", "MaxAmount=30"),
		section("[Tab_b_head_050b]", "ItemType=601", "ArtPack=2102", "Name=靠道具名的图纸乙（男）", "ViewID=2", "MaxAmount=30"),
		boxItem("box_test_044a", "测试礼盒甲"), boxItem("box_test_044b", "测试礼盒乙"), boxItem("box_test_044c", "测试礼盒丙"),
		boxItem("box_test_list", "测试礼盒·两张卡"), boxItem("box_test_045x", "测试礼盒·两张图纸"),
	}, "\n"))
	writeMore("share/item/itemartstatic.ini", strings.Join([]string{
		section("[2076]", "MaleModel=OBJ/Char/b_card/head40", "FemaleModel=obj\\char\\g_card\\decoy"),
		section("[2077]", "MaleModel=obj\\char\\b_card\\decoy", "FemaleModel="+cardTestGHead40),
		section("[2078]", "FemaleModel="+cardTestGHead40),
		section("[2081]", "MaleModel=obj\\char\\b_card\\head44"),
		section("[2082]", "MaleModel=obj\\char\\b_card\\head44_1"),
		section("[2083]", "MaleModel=obj\\char\\b_card\\head44x"),
		section("[2084]", "MaleModel=obj\\char\\b_named\\other44"),
		section("[2085]", "FemaleModel=obj\\char\\g_card\\head44"),
		section("[2086]", "FemaleModel=obj\\char\\g_named\\other44"),
		section("[2087]", "MaleModel=obj\\char\\b_named\\cloth44"),
		section("[2088]", "MaleModel=obj\\char\\b_named\\other45"),
		section("[2089]", "MaleModel=obj\\char\\b_other\\head44_1"),
		section("[2090]", "MaleModel=obj\\char\\b_named\\other44b"),
		section("[2091]", "MaleModel=obj\\char\\b_recolor\\head44"),
		section("[2092]", "MaleModel=obj\\char\\b_card\\head46"),
		section("[2093]", "FemaleModel=obj\\char\\g_card\\head47"),
		section("[2094]", "MaleModel=obj\\char\\b_card\\head44_2"),
		section("[2095]", "MaleModel=obj\\char\\b_named\\u44"),
		section("[2096]", "FemaleModel=obj\\char\\g_named\\u44"),
		section("[2097]", "MaleModel=obj\\char\\b_named\\timed49"),
		section("[2098]", "FemaleModel=obj\\char\\g_named\\timed49"),
		section("[2099]", "MaleModel=obj\\char\\b_named\\itemname50"),
		section("[2100]", "MaleModel=obj\\char\\b_recolor\\w44"),
		section("[2101]", "MaleModel=obj\\char\\b_named\\timed49b"),
		section("[2102]", "MaleModel=obj\\char\\b_named\\itemname50b"),
		section("[2103]", "MaleModel=obj\\char\\b_named\\activate44"),
	}, "\n"))
	writeMore("share/rule/card.ini", strings.Join([]string{
		section("[43]", "ItemType=180", "MainType=2", "SubType=1", "Name=对不上图纸的卡",
			"MaleModelData=Cloth,obj\\char\\b_card\\cloth43", "FemaleModelData=Cloth,obj\\char\\g_card\\cloth43"),
		section("[44]", "ItemType=180", "MainType=2", "SubType=1", "Name=测试变体卡",
			"MaleModelData=Cloth,obj\\char\\b_card\\cloth44", "FemaleModelData=Cloth,obj\\char\\g_card\\cloth44"),
		section("[45]", "ItemType=180", "MainType=2", "SubType=1", "Name=测试无头卡",
			"MaleModelData=Cloth,obj\\char\\b_card\\cloth45", "FemaleModelData=Cloth,obj\\char\\g_card\\cloth45"),
		section("[46]", "ItemType=180", "MainType=2", "SubType=1", "Name=测试原版卡",
			"MaleModelData=Cloth,obj\\char\\b_card\\cloth46"),
		section("[47]", "ItemType=180", "MainType=2", "SubType=1", "Name=测试原版卡乙",
			"FemaleModelData=Cloth,obj\\char\\g_card\\cloth47"),
		section("[48]", "ItemType=180", "MainType=2", "SubType=1", "Name=测试变体卡（30天）",
			"MaleModelData=Cloth,obj\\char\\b_card\\cloth48", "FemaleModelData=Cloth,obj\\char\\g_card\\cloth48"),
		section("[49]", "ItemType=180", "MainType=2", "SubType=1", "Name=测试限时卡（1天）",
			"MaleModelData=Cloth,obj\\char\\b_card\\cloth49", "FemaleModelData=Cloth,obj\\char\\g_card\\cloth49"),
		section("[50]", "ItemType=180", "MainType=2", "SubType=1", "Name=测试只有卡名",
			"MaleModelData=Cloth,obj\\char\\b_card\\cloth50"),
		section("[51]", "ItemType=180", "MainType=2", "SubType=1", "Name=测试靠第二道具",
			"MaleModelData=Cloth,obj\\char\\b_card\\cloth51"),
	}, "\n"))
	writeMore("ini/ui/attire/card_head.ini", strings.Join([]string{
		section("[43]", "MaleModelData=Hat,obj\\char\\b_card\\head43", "FemaleModelData=Hat,obj\\char\\g_card\\head43"),
		section("[44]", "MaleModelData=Hat,obj\\char\\b_card\\head44", "FemaleModelData=Hat,obj\\char\\g_card\\head44"),
		section("[46]", "MaleModelData=Hat,obj\\char\\b_card\\head46"),
		section("[47]", "FemaleModelData=Hat,obj\\char\\g_card\\head47"),
	}, "\n"))
	// 说明（text/chineses/desc*.idres：键不分大小写、CRLF）：图纸说明点名的那几张与礼盒说明。
	writeNew("text/chineses/desc.idres", strings.Join([]string{
		"Desc_Tab_b_head_044n_0=购买风物志“测试变体卡”即可获得，参照此图纸可改变江湖装的风格。",
		`desc_tab_g_head_044n_0=购买风物志"测试变体卡"即可获得`,
		"desc_tab_b_head_044u_0=购买风物志测试变体卡可获得此图纸，参照此图纸可改变江湖装的风格。",
		`desc_tab_g_head_044u_0=购买风物志"测试变体卡"可获得此图纸`,
		"desc_tab_b_head_044w_0=风物志测试变体卡易色为蓝后可在神秘裁缝处领取，参照此图纸可改变江湖装的风格。",
		"desc_tab_b_head_044z_0=激活风物志“测试变体卡”即可获得，参照此图纸可改变江湖装的风格。",
		"desc_tab_b_cloth_044n_0=购买风物志“测试变体卡”即可获得",
		"desc_tab_b_head_045n_0=购买风物志“测试无头卡”即可获得",
		"desc_tab_b_head_045t_0=风物志“测试无头卡”配套头饰，参照此图纸可改变江湖装的风格。",
		"desc_tab_b_head_049_0=购买风物志测试限时卡可获得此图纸",
		"desc_tab_b_head_049b_0=购买风物志“测试限时卡”可获得此图纸",
		`desc_tab_g_head_049_0=购买风物志"测试限时卡"即可获得`,
		`desc_tab_b_head_050_0=购买风物志"测试靠道具名"即可获得`,
		"desc_tab_b_head_050b_0=购买风物志测试靠道具名即可获得",
		"desc_tab_b_head_044_1_0=参照此图纸可改变江湖装的风格。",
		"desc_tab_b_head_044r_0=风物志“测试变体卡”易色为蓝后可在神秘裁缝处领取，工艺略为精良。",
		"desc_tab_b_head_044c_0=购买风物志“测试变体卡”即可获得",
		"desc_tab_b_head_044_1b_0=购买风物志“测试变体卡”即可获得",
		"desc_tab_b_head_044_9_0=风物志“测试变体卡”配套头饰，工艺略为精良。",
		"desc_tab_g_head_044c_0=购买风物志“测试变体卡”即可获得",
		// 礼盒说明
		`desc_box_test_044a=右键点击打开可获得风物志<font color="#FFB428">“测试变体卡”</font>1张及对应性别的换装图纸2张。`,
		"desc_box_test_044b=右键点击打开可获得衣服类风物志“测试变体卡”绑定卡牌1张、对应性别的无限次使用换装图纸1张。",
		"desc_box_test_044c=装有丰厚道具的礼包",
		"desc_box_test_044c_1=右键点击打开可获得风物志“测试变体卡”1张及对应性别的无限次使用换装图纸1张。",
		"desc_box_test_list=右键点击打开可获得风物志“霜雪骓”1张、“测试变体卡”1张及对应性别的无限次使用换装图纸1张。",
		"desc_box_test_048s=精致的宝盒，内含测试变体卡（30天）风物志*1及对应性别的换装图纸*2。",
		"desc_box_test_other=右键点击打开可获得风物志“测试原版卡”1张及对应性别的无限次使用换装图纸1张。",
		"desc_box_test_nocount=右键点击打开可获得风物志“测试变体卡”1张及对应性别的无限次使用换装图纸。",
		"desc_box_test_045=右键点击打开可获得风物志“测试无头卡”1张及对应性别的无限次使用换装图纸1张。",
		"desc_box_test_045x=右键点击打开可获得风物志“测试无头卡”1张及对应性别的换装图纸2张。",
		"desc_box_test_045y=右键点击打开可获得风物志“测试无头卡”1张及对应性别的换装图纸3张。",
		"desc_box_test_049=右键点击打开可获得风物志“测试限时卡”1张及对应性别的换装图纸1张。",
		"desc_box_test_050=右键点击打开可获得衣服类风物志“测试靠道具名”卡牌1张及对应性别的换装图纸1张。",
		"desc_box_test_044f=右键点击打开可获得衣服类风物志“测试变体卡”卡牌1张及对应性别的无限次使用换装图纸1张。(女性玩家可额外多获得1张换装图纸)",
		"desc_box_test_after=右键点击打开可获得风物志“测试变体卡”1张及对应性别的无限次使用换装图纸1张，风物志“测试无头卡”1张和玫瑰花礼包。",
		"Desc_Box_Test_Upper_1=右键点击打开可获得风物志“测试变体卡”1张及对应性别的无限次使用换装图纸1张。",
	}, "\r\n")+"\r\n")
	writeNew("text/chineses/desc2.idres", "desc_tab_b_head_044m_0=购买风物志“测试变体卡”可获得此图纸\r\n")
	return root
}

// cardHairItemXML 把夹具 share/item/tool_item.ini 的节原样转成构建产物（path_config.xml＋
// ItemUse.xml）：物品目录换成产物来源才有模板行（Definition）——开礼盒那条路要按箱子号取物品行。
// 返回产物目录。
func cardHairItemXML(t *testing.T, root string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "share", "item", "tool_item.ini"))
	if err != nil {
		t.Fatal(err)
	}
	var rows strings.Builder
	id, attrs := "", []string{}
	flush := func() {
		if id == "" {
			return
		}
		rows.WriteString(`<Property ID="` + id + `"`)
		for _, attr := range attrs {
			rows.WriteString(" " + attr)
		}
		rows.WriteString("/>")
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//"):
		case strings.HasPrefix(line, "["):
			flush()
			id, attrs = strings.Trim(line, "[]"), nil
		case id != "" && strings.Contains(line, "="):
			key, value, _ := strings.Cut(line, "=")
			attrs = append(attrs, strings.TrimSpace(key)+`="`+html.EscapeString(strings.TrimSpace(value))+`"`)
		}
	}
	flush()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("path_config.xml", `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`)
	write("ItemUse.xml", `<Object>`+rows.String()+`</Object>`)
	return dir
}

// withTail 旧内容（保证以换行结尾）后面接一段。
func withTail(old, extra string) []byte {
	if old != "" && !strings.HasSuffix(old, "\n") {
		old += "\n"
	}
	return []byte(old + extra + "\n")
}

// cardHairFixture 同 cardFixture（四套目录与装饰层取面都已登记），数据根换成带图纸的树；
// 图纸要进物品目录才发得出去——钉死目录取夹具的 share/item（否则先命中仓库 testdata 的
// 构建产物，合成件全被过滤）。男号，背包空；GM 命令按账号 cardhair 找得到。
func cardHairFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	root := writeCardHairTree(t)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	t.Setenv("NINEYIN_ITEM_DIR", filepath.Join(root, "share", "item"))
	t.Setenv("NINEYIN_BOX_OPEN", "")
	resetNpcCatalog(t) // 换了数据根：进程级场景目录缓存独占一份、收尾复原（否则夹具根下建的空目录会带到后面的用例里，npc.go npcCatalogCache）
	resetItemCatalog()
	t.Cleanup(resetItemCatalog)
	resetEquipCatalog()
	resetAttireCatalog()
	resetCardCatalog()
	cardResetSkillCatalog()
	t.Cleanup(func() {
		resetEquipCatalog()
		resetAttireCatalog()
		resetCardCatalog()
		cardResetSkillCatalog()
		entergen.SetSkillRowSource(nil)
		entergen.SetNormalAttackRowSource(nil)
	})
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "cardhair")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.posSaveAt = time.Now().Add(time.Hour)
	pl.roleState.Sex = 1
	s.registerAttire()
	s.registerEquipPanel()
	s.registerCosmetic()
	return s, pl
}

// framesEndWith frames 的结尾是不是 tail（逐帧相等）。
func framesEndWith(frames, tail [][]byte) bool {
	if len(tail) > len(frames) {
		return false
	}
	at := len(frames) - len(tail)
	for i, f := range tail {
		if string(frames[at+i]) != string(f) {
			return false
		}
	}
	return true
}

// cardHairSameFrames 两组帧逐帧相等。
func cardHairSameFrames(a, b [][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if string(a[i]) != string(b[i]) {
			return false
		}
	}
	return true
}

// rowFrames 一行的入包帧。
func rowFrames(t *testing.T, row *rolestate.BagItem) [][]byte {
	t.Helper()
	if row == nil {
		t.Fatal("背包里没有这一行")
	}
	frames, err := entergen.BagItemPushFrames(*row)
	if err != nil {
		t.Fatal(err)
	}
	return frames
}

// bagAmountOf 背包里某 configID 的总件数。
func bagAmountOf(st *rolestate.RoleState, configID string) int {
	total := 0
	for i := range st.BagItems {
		if st.BagItems[i].ConfigID == configID {
			total += st.BagItems[i].Amount
		}
	}
	return total
}

// fillBagPage 把某一页的空格全占掉（已有行的格不动）。
func fillBagPage(st *rolestate.RoleState, page int) {
	for slot := 1; slot <= 90; slot++ {
		if bagRowIndex(st, page, slot) >= 0 {
			continue
		}
		st.BagItems = append(st.BagItems, rolestate.BagItem{
			ViewID: page, Slot: slot, ConfigID: "filler", ItemType: 32, Seq: int64(9000 + page*100 + slot), Amount: 1,
		})
	}
}

// freeOneSlot 释放某一页里占位的一格（fillBagPage 占的最后一格）。
func freeOneSlot(t *testing.T, st *rolestate.RoleState, page int) {
	t.Helper()
	for i := len(st.BagItems) - 1; i >= 0; i-- {
		if row := st.BagItems[i]; row.ViewID == page && row.ConfigID == "filler" {
			st.BagItems = append(st.BagItems[:i], st.BagItems[i+1:]...)
			return
		}
	}
	t.Fatalf("第 %d 页没有占位行", page)
}

// blueprintIDsFrom 卡 cardID 在 sex 下、卡牌道具 item 出自礼盒 box 时要跟的图纸 ConfigID（逗号
// 连接）；顺带核对手里的每张都是本性别的帽位图纸、没有重复。
func blueprintIDsFrom(t *testing.T, s *Server, card int32, sex int, item, box string) string {
	t.Helper()
	var ids []string
	for _, bp := range s.cardHairBlueprints(card, sex, item, box) {
		if bp.Slot != attire.SlotHat || bp.Sex != carddata.Sex(sex) {
			t.Errorf("卡 %d 性别 %d 跟着 %s（slot=%q sex=%d），应是这个性别的帽位图纸", card, sex, bp.ConfigID, bp.Slot, bp.Sex)
		}
		if strings.Join(ids, ",") != "" && ids[len(ids)-1] == bp.ConfigID {
			t.Errorf("卡 %d 性别 %d 的图纸重复：%s", card, sex, bp.ConfigID)
		}
		ids = append(ids, bp.ConfigID)
	}
	return strings.Join(ids, ",")
}

// blueprintIDs 卡 cardID 在 sex 下要跟的图纸整单（逗号连接；第一张是精确那张，其余升序）。
func blueprintIDs(t *testing.T, s *Server, card int32, sex int) string {
	t.Helper()
	ids := blueprintIDsFrom(t, s, card, sex, "", "")
	if parts := strings.Split(ids, ","); len(parts) > 2 && !sort.StringsAreSorted(parts[1:]) {
		t.Errorf("卡 %d 性别 %d 的图纸第一张之后没按 ConfigID 升序：%v", card, sex, parts)
	}
	return ids
}

// TestCardHairBlueprints 卡 → 图纸（用户 2026-12-11 裁决「都发」「按卡名补」）：精确（头表里单配的
// 头 ＝ 图纸外观包里同性别的模型）＋变体（同目录只差「_数字」）＋说明点名（「购买风物志卡名…获得」，
// 引号可有可无；有精确那张时，模型是别的卡的头的不算；同一个模型只留小号），第一张是精确那张、
// 其余 ConfigID 升序；没有精确那张的卡按卡名补（卡名去掉时限尾巴；卡名没被点到才认道具名）。
// 只认本性别、帽位；说明不带「购买」的不算。
func TestCardHairBlueprints(t *testing.T) {
	s, _ := cardHairFixture(t)
	for _, tc := range []struct {
		card int32
		sex  int
		want string
		why  string
	}{
		{40, carddata.SexMale, cardHairMaleBP, "只有精确那张（外观包里写的是正斜杠＋大写）"},
		{40, carddata.SexFemale, cardHairFemaleBP, "女头对女图纸；同模型的 _b 版不取"},
		{44, carddata.SexMale, cardHair44Male, "精确＋变体＋三张点名；同模型 / 不同主干 / 别的目录 / 非帽位 / 不带「购买」/ 别卡的头都不算"},
		{44, carddata.SexFemale, cardHair44Female, "只发本性别：男图纸、点名里的男图纸都不算"},
		{45, carddata.SexMale, "Tab_b_head_045n", "没配头的卡按卡名补；「配套头饰」不随整单发"},
		{45, carddata.SexFemale, "", "没配头的卡女号没有点了名的女图纸"},
		{48, carddata.SexMale, cardHair48Male, "限时卡：卡名去掉「（30天）」按卡名补，别的卡的头也算（自己没有精确那张）"},
		{48, carddata.SexFemale, cardHair48Female, "限时卡女号"},
		{49, carddata.SexMale, "Tab_b_head_049,Tab_b_head_049b", "卡名与道具名指向两套衣服：卡名先认，不多拿道具名那套"},
		{49, carddata.SexFemale, "Tab_g_head_049", "同上，女号"},
		{50, carddata.SexMale, "Tab_b_head_050,Tab_b_head_050b", "卡名没被点到：靠道具名（去掉「（7天）」）"},
		{51, carddata.SexMale, "", "卡 51：卡名与主道具名都没被点到"},
		{50, carddata.SexFemale, "", "卡 50 没有女图纸"},
		{9, carddata.SexMale, "", "男装卡 9 自带 Hat，说明也没点它的名"},
		{9, carddata.SexFemale, "", "卡 9 女装没配头，说明也没点它的名"},
		{41, carddata.SexMale, "", "帽卡没有单配的头，也没被点名"},
		{6, carddata.SexMale, "", "武器卡没有头"},
		{43, carddata.SexFemale, "", "头表配了头，但图纸目录里没有同模型的"},
		{99999, carddata.SexMale, "", "目录外的卡"},
		{46, carddata.SexMale, "Tab_b_head_044c", "别的卡的头：卡 46 自己的精确那张（不因说明点了「测试变体卡」跟到卡 44 上）"},
		{46, carddata.SexFemale, "", "卡 46 女号没配头"},
		{47, carddata.SexFemale, "Tab_g_head_044c", "别的卡的女头：按性别各算各的（卡 47 自己的精确那张）"},
		{47, carddata.SexMale, "", "卡 47 男号没配头"},
		{44, 7, cardHair44Male, "性别不是女一律按男"},
	} {
		if got := blueprintIDs(t, s, tc.card, tc.sex); got != tc.want {
			t.Errorf("卡 %d 性别 %d 的图纸=%q，要 %q（%s）", tc.card, tc.sex, got, tc.want, tc.why)
		}
	}
	// 发进包的道具也参与取名（卡 45 的道具名＝卡名；卡 48 的道具名「测试变体卡(限时）」去掉尾巴
	// 也是测试变体卡）：结果与只按卡名一样。
	for _, item := range []string{cardHairCard44, cardHairCard45, cardHairCard48, "card_item_10049", "card_item_10050"} {
		card, _ := s.cardCatalogOf().CardOfItem(item)
		if got, want := blueprintIDsFrom(t, s, card, carddata.SexMale, item, ""), blueprintIDs(t, s, card, carddata.SexMale); got != want {
			t.Errorf("按道具 %s 取名的图纸=%q，与整单 %q 不同", item, got, want)
		}
	}
	// 卡 51：卡名与主道具的名都没被点到，只有第二个道具的名被点到——发进包的是哪个道具就按哪个找。
	if got := blueprintIDsFrom(t, s, 51, carddata.SexMale, "card_item_10052", ""); got != "Tab_b_head_050,Tab_b_head_050b" {
		t.Errorf("卡 51 按第二个道具取名（去掉「（30天）」）的图纸=%q", got)
	}
	// 模型对的纯函数：目录缺 / 候选空 / 外观包缺，都给没有；男头不借外观包里的女模型。
	none := func(int) (equipdata.Look, bool) { return equipdata.Look{}, false }
	femaleOnly := func(int) (equipdata.Look, bool) { return equipdata.Look{FemaleModel: cardTestHead40}, true }
	for _, tc := range []struct {
		why    string
		cards  *carddata.Catalog
		prints []attire.Blueprint
		lookOf func(int) (equipdata.Look, bool)
	}{
		{"卡牌目录缺", nil, s.attireCatalogOf().ForSex(carddata.SexMale), none},
		{"图纸目录空", s.cardCatalogOf(), nil, none},
		{"外观包不在表里", s.cardCatalogOf(), s.attireCatalogOf().ForSex(carddata.SexMale), none},
		{"只有女模型", s.cardCatalogOf(), []attire.Blueprint{{ConfigID: "x", Sex: attire.SexMale, Slot: attire.SlotHat, ArtPack: 1}}, femaleOnly},
	} {
		if bp, ok := cardHairMatch(tc.cards, tc.prints, tc.lookOf, 40, carddata.SexMale); ok {
			t.Errorf("%s：不该对出图纸，得到 %s", tc.why, bp.ConfigID)
		}
	}
	// 精确那张只认帽位：全量目录里有撞上头模型的衣位图纸（Tab_b_cloth_decoy，号还更小）也不取。
	if bp, ok := cardHairMatch(s.cardCatalogOf(), s.attireCatalogOf().ForSex(carddata.SexMale), s.equipCatalogOf().Look, 40, carddata.SexMale); !ok || bp.ConfigID != cardHairMaleBP {
		t.Errorf("模型对应只认帽位图纸：得到 %s ok=%t", bp.ConfigID, ok)
	}
	// 同模型多张取 ConfigID 最小的（不按传入顺序）。
	two := []attire.Blueprint{
		{ConfigID: "Tab_b_helmet0040_b", Sex: attire.SexMale, Slot: attire.SlotHat, ArtPack: 2076},
		{ConfigID: cardHairMaleBP, Sex: attire.SexMale, Slot: attire.SlotHat, ArtPack: 2076},
	}
	if bp, ok := cardHairMatch(s.cardCatalogOf(), two, s.equipCatalogOf().Look, 40, carddata.SexMale); !ok || bp.ConfigID != cardHairMaleBP {
		t.Fatalf("同模型应取 ConfigID 最小的：%s ok=%t", bp.ConfigID, ok)
	}
	// 说明点名只认风物志名（三张字表都读；引号里外两种写法；不带「购买」的 044r / 044w 不在内；
	// 点了名的衣位图纸 Tab_b_cloth_044n 不在内）；「配套头饰」另记一张表。
	links := s.cardHairLinks()
	for name, want := range map[string]string{
		"测试变体卡":  "Tab_b_head_044_1b,Tab_b_head_044c,Tab_b_head_044m,Tab_b_head_044n,Tab_b_head_044u,Tab_g_head_044c,Tab_g_head_044n,Tab_g_head_044u",
		"测试无头卡":  "Tab_b_head_045n",
		"测试限时卡":  "Tab_b_head_049,Tab_b_head_049b,Tab_g_head_049",
		"测试靠道具名": "Tab_b_head_050,Tab_b_head_050b",
	} {
		var ids []string
		for id := range links.named[name] {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		if got := strings.Join(ids, ","); got != want {
			t.Errorf("点名 %q 的图纸=%q，要 %q", name, got, want)
		}
	}
	// 不带「购买」的不算：易色后领的 044r / 044w、044z「激活风物志“X”即可获得」都不在点名表里。
	if links.named["测试变体卡"]["Tab_b_head_044z"] || links.named["测试变体卡"]["Tab_b_head_044r"] {
		t.Errorf("不带「购买」的说明不该点名：%v", links.named["测试变体卡"])
	}
	// 「可获得」的「可」不进卡名（不带引号的写法）。
	if len(links.named["测试变体卡可"]) > 0 || len(links.named["测试限时卡可"]) > 0 {
		t.Errorf("不带引号的点名把「可」吞进了卡名：%v %v", links.named["测试变体卡可"], links.named["测试限时卡可"])
	}
	if got := links.twinsOf([]string{"测试变体卡", "测试无头卡"}); len(got) != 2 || !got["Tab_b_head_044_9"] || !got["Tab_b_head_045t"] {
		t.Errorf("「配套头饰」=%v，要 Tab_b_head_044_9 与 Tab_b_head_045t", got)
	}
	// 字表没了（图纸目录重装就重算）：点名 / 礼盒张数那两路没了，精确与变体照旧。
	for _, name := range []string{"desc.idres", "desc2.idres"} {
		if err := os.Remove(filepath.Join(s.attireCatalogOf().Source(), "text", "chineses", name)); err != nil {
			t.Fatal(err)
		}
	}
	resetAttireCatalog()
	s.registerAttire()
	if got := blueprintIDs(t, s, 44, carddata.SexMale); got != "Tab_b_head_044,Tab_b_head_044_1" {
		t.Errorf("没有字表时卡 44 男号的图纸=%q", got)
	}
	if got := blueprintIDs(t, s, 45, carddata.SexMale); got != "" {
		t.Errorf("没有字表时卡 45 不该有图纸，得到 %q", got)
	}
	if got := blueprintIDsFrom(t, s, 44, carddata.SexMale, cardHairCard44, "box_test_044b"); got != "Tab_b_head_044,Tab_b_head_044_1" {
		t.Errorf("没有字表时礼盒张数不生效，卡 44 在 box_test_044b 里=%q", got)
	}
}

// TestCardHairBoxCount 礼盒说明的读法与张数：十来种写法各记对各的张数；张数只对句里点到名的
// 卡生效；女号加「额外多获得」的；箱子号与说明键不分大小写、逐行找。
func TestCardHairBoxCount(t *testing.T) {
	// 纯解析：一句里「名字 × 张数（＋女号多得）」，没点名的记整句（bare）。
	for _, tc := range []struct{ text, want string }{
		{`右键点击打开可获得风物志<font color="#FFB428">“甲”</font>1张及对应性别的换装图纸2张。`, "甲×2"},
		{`右键点击打开可获得衣服类风物志“甲”绑定卡牌1张、对应性别的无限次使用换装图纸1张。`, "甲×1"},
		{`右键点击打开可获得风物志“乙”1张、“甲”1张及对应性别的无限次使用换装图纸1张。`, "乙×1 甲×1"},
		{`右键点击打开可获得衣服类风物志“甲”卡牌1张、对应性别的无限次使用换装图纸2张、风物志卡牌“丙”1张和宠物“白雕”1只。`, "甲×2 丙×2 白雕×2"},
		{`精致的宝盒，内含甲风物志*1及对应性别的换装图纸*2。`, "bare×2"},
		{`右键点击打开可获得风物志“甲”1张及对应性别的无限次使用换装图纸。`, ""},
		{`右键点击打开可获得风物志“甲”1张及对应性别的无限次使用换装图纸1张，风物志“乙”1张和玫瑰花礼包。`, "甲×1"},
		{`右键点击打开可获得衣服类风物志“甲”卡牌1张及对应性别的无限次使用换装图纸1张。(女性玩家可额外多获得1张换装图纸)`, "甲×1+1"},
		{`右键点击打开可获得风物志“甲”1张及对应性别的无限次使用换装图纸1张，并且还能额外获得换色道具“染色剂”一个。`, "甲×1"},
		{"", ""},
	} {
		var got []string
		for _, line := range cardHairBoxLinesOf(tc.text) {
			name, extra := line.name, ""
			if name == "" {
				name = "bare"
			}
			if line.extra > 0 {
				extra = fmt.Sprintf("+%d", line.extra)
			}
			got = append(got, fmt.Sprintf("%s×%d%s", name, line.count, extra))
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("礼盒说明 %q 读成 %q，要 %q", tc.text, strings.Join(got, " "), tc.want)
		}
	}
	s, _ := cardHairFixture(t)
	links := s.cardHairLinks()
	for _, tc := range []struct {
		box   string
		names []string
		sex   int
		want  int
		why   string
	}{
		{"box_test_044a", []string{"测试变体卡"}, carddata.SexMale, 2, "标签不影响"},
		{"box_test_044b", []string{"测试变体卡"}, carddata.SexMale, 1, "「衣服类风物志“X”卡牌1张、…换装图纸1张」"},
		{"box_test_044c", []string{"测试变体卡"}, carddata.SexMale, 1, "张数写在 desc_<箱号>_1 那行（第一行是「装有丰厚道具的礼包」）"},
		{"box_test_list", []string{"测试变体卡"}, carddata.SexMale, 1, "句里列了两张卡，第二个名字前面没有「风物志」"},
		{"box_test_list", []string{"霜雪骓"}, carddata.SexMale, 1, "句里第一个名字"},
		{"box_test_048s", []string{"测试变体卡（30天）", "测试变体卡"}, carddata.SexMale, 2, "卡名写在「风物志」前面、*N 写法：按 substring 认"},
		{"box_test_048s", []string{"别的卡"}, carddata.SexMale, 0, "整句里没有这张卡的名"},
		{"box_test_other", []string{"测试变体卡"}, carddata.SexMale, 0, "礼盒点的是别的卡"},
		{"box_test_nocount", []string{"测试变体卡"}, carddata.SexMale, 0, "没写张数"},
		{"box_test_after", []string{"测试变体卡"}, carddata.SexMale, 1, "名字在写了张数的那句里"},
		{"box_test_after", []string{"测试无头卡"}, carddata.SexMale, 0, "名字在别的句里（那句没写张数）"},
		{"box_test_044f", []string{"测试变体卡"}, carddata.SexMale, 1, "女号多得的男号不加"},
		{"box_test_044f", []string{"测试变体卡"}, carddata.SexFemale, 2, "「女性玩家可额外多获得1张」"},
		{"box_test_upper", []string{"测试变体卡"}, carddata.SexMale, 1, "说明键大写混写、在 _1 那行"},
		{"box_test_049", []string{"测试限时卡（1天）", "测试限时卡"}, carddata.SexMale, 1, "只点卡名组的礼盒"},
		{"box_test_050", []string{"测试只有卡名", "测试靠道具名（7天）", "测试靠道具名"}, carddata.SexMale, 1, "只点道具名组的礼盒"},
		{"box_test_049", []string{"测试只有卡名", "测试靠道具名"}, carddata.SexMale, 0, "别的卡的名字"},
		{"BOX_TEST_044B", []string{"测试变体卡"}, carddata.SexMale, 1, "箱子号不分大小写"},
		{"box_test_none", []string{"测试变体卡"}, carddata.SexMale, 0, "说明里没有这个礼盒"},
		{"", []string{"测试变体卡"}, carddata.SexMale, 0, "不是开礼盒得的"},
		{"box_test_044b", nil, carddata.SexMale, 0, "没有名字"},
	} {
		if got := links.boxCount(tc.box, tc.names, tc.sex); got != tc.want {
			t.Errorf("礼盒 %q 名字 %v 性别 %d 的张数=%d，要 %d（%s）", tc.box, tc.names, tc.sex, got, tc.want, tc.why)
		}
	}
}

// TestCardHairBoxGrant 卡牌道具出自礼盒时图纸按礼盒说明的张数发（用户 2026-12-11 裁决「一张就
// 一张」）：多于 N 张只发前 N 张（精确那张在前）；不足 N 张用「配套头饰」补，补不出就算了；
// 不是开礼盒得的发整单。
func TestCardHairBoxGrant(t *testing.T) {
	s, pl := cardHairFixture(t)
	st := &pl.roleState
	noSink := func(rolestate.BagItem, string) {}
	amounts := func(ids ...string) []int {
		got := make([]int, len(ids))
		for i, id := range ids {
			got[i] = bagAmountOf(st, id)
		}
		return got
	}
	// 男号发卡 44（整单五张：Tab_b_head_044,044_1,044m,044n,044u）。
	male44 := strings.Split(cardHair44Male, ",")
	for _, tc := range []struct{ box, want string }{
		{"box_test_044a", "Tab_b_head_044,Tab_b_head_044_1"},
		{"box_test_044b", "Tab_b_head_044"},
		{"box_test_044c", "Tab_b_head_044"},
		{"box_test_list", "Tab_b_head_044"},
		{"BOX_TEST_044B", "Tab_b_head_044"},
		{"box_test_044f", "Tab_b_head_044"},
		{"box_test_after", "Tab_b_head_044"},
		{"", cardHair44Male},
		{"box_test_other", cardHair44Male},
		{"box_test_nocount", cardHair44Male},
		{"box_test_unknown", cardHair44Male},
	} {
		st.BagItems = nil
		if !s.grantItemUnitsFrom(pl, cardHairCard44, 1, "test", noSink, tc.box) {
			t.Fatalf("礼盒 %q：卡牌道具应照发", tc.box)
		}
		var got []string
		for _, id := range male44 {
			if bagAmountOf(st, id) > 0 {
				got = append(got, id)
			}
		}
		if got := strings.Join(got, ","); got != tc.want {
			t.Errorf("卡 44 出自礼盒 %q 发的图纸=%q，要 %q", tc.box, got, tc.want)
		}
		if bagAmountOf(st, cardHairCard44) != 1 {
			t.Errorf("礼盒 %q：卡牌道具件数=%d，应 1", tc.box, bagAmountOf(st, cardHairCard44))
		}
	}
	// 数量同卡：开礼盒一次发 2 张卡，图纸各 2。
	st.BagItems = nil
	if !s.grantItemUnitsFrom(pl, cardHairCard44, 2, "test", noSink, "box_test_044a") {
		t.Fatal("发 2 张卡")
	}
	if got := amounts(male44[0], male44[1], male44[2]); fmt.Sprint(got) != "[2 2 0]" {
		t.Fatalf("开礼盒一次发 2 张卡：图纸件数=%v，要 [2 2 0]", got)
	}
	// 没配头的卡 45（按卡名补一张 045n；045t 是它的「配套头饰」）。
	for _, tc := range []struct{ box, want string }{
		{"box_test_045", "Tab_b_head_045n"},
		{"box_test_045x", "Tab_b_head_045n,Tab_b_head_045t"},
		{"box_test_045y", "Tab_b_head_045n,Tab_b_head_045t"}, // 写 3 张，只有一张配套头饰可补
		{"", "Tab_b_head_045n"},
	} {
		st.BagItems = nil
		if !s.grantItemUnitsFrom(pl, cardHairCard45, 1, "test", noSink, tc.box) {
			t.Fatalf("礼盒 %q：卡 45 的卡牌道具应照发", tc.box)
		}
		if got := fmt.Sprint(amounts("Tab_b_head_045n", "Tab_b_head_045t")); got != map[string]string{"Tab_b_head_045n": "[1 0]", "Tab_b_head_045n,Tab_b_head_045t": "[1 1]"}[tc.want] {
			t.Errorf("卡 45 出自礼盒 %q：045n/045t 件数=%s，要 %s", tc.box, got, tc.want)
		}
	}
	// 卡 48（限时版，整单五张）在写 *2 的礼盒里只发前两张。
	st.BagItems = nil
	if !s.grantItemUnitsFrom(pl, cardHairCard48, 1, "test", noSink, "box_test_048s") {
		t.Fatal("发卡 48")
	}
	if got := blueprintIDsFrom(t, s, 48, carddata.SexMale, cardHairCard48, "box_test_048s"); got != "Tab_b_head_044_1b,Tab_b_head_044c" {
		t.Errorf("卡 48 在 box_test_048s 里的图纸=%q", got)
	}
	if got := amounts("Tab_b_head_044_1b", "Tab_b_head_044c", "Tab_b_head_044m"); fmt.Sprint(got) != "[1 1 0]" {
		t.Errorf("卡 48 在 box_test_048s 里的图纸件数=%v，要 [1 1 0]", got)
	}
	// 礼盒点的是卡名组还是道具名组都认：卡 49（卡名两张）在只点卡名的礼盒里一张，卡 50（道具名两张）
	// 在只点道具名的礼盒里一张；卡 51 的第二个道具同卡 50。
	for _, tc := range []struct{ card, box, want string }{
		{"card_item_10049", "box_test_049", "[1 0 0 0]"},
		{"card_item_10049", "", "[1 1 0 0]"},
		{"card_item_10050", "box_test_050", "[0 0 1 0]"},
		{"card_item_10050", "", "[0 0 1 1]"},
		{"card_item_10052", "box_test_050", "[0 0 1 0]"},
		{"card_item_10052", "", "[0 0 1 1]"},
	} {
		st.BagItems = nil
		if !s.grantItemUnitsFrom(pl, tc.card, 1, "test", noSink, tc.box) {
			t.Fatalf("礼盒 %q：卡牌道具 %s 应照发", tc.box, tc.card)
		}
		// 件数依次是 049 / 049b / 050 / 050b。
		if got := fmt.Sprint(amounts("Tab_b_head_049", "Tab_b_head_049b", "Tab_b_head_050", "Tab_b_head_050b")); got != tc.want {
			t.Errorf("%s 出自礼盒 %q：049 / 049b / 050 / 050b 件数=%s，要 %s", tc.card, tc.box, got, tc.want)
		}
	}
	// 女号多得的：女号在 box_test_044f 里两张，男号一张。
	for sex, want := range map[int]string{carddata.SexFemale: "Tab_g_head_044,Tab_g_head_044n", carddata.SexMale: "Tab_b_head_044"} {
		st.BagItems, st.Sex = nil, sex
		if !s.grantItemUnitsFrom(pl, cardHairCard44, 1, "test", noSink, "box_test_044f") {
			t.Fatal("发卡 44")
		}
		var got []string
		for _, id := range strings.Split(blueprintIDs(t, s, 44, sex), ",") {
			if bagAmountOf(st, id) > 0 {
				got = append(got, id)
			}
		}
		if strings.Join(got, ",") != want {
			t.Errorf("性别 %d 在 box_test_044f 里的图纸=%q，要 %q", sex, strings.Join(got, ","), want)
		}
	}
}

// TestCardHairBoxPaths 开礼盒的三条路都把礼盒号带到发图纸那一步：整单直接入包（NINEYIN_BOX_OPEN=direct）、
// 两段式逐格拾取、关箱结算——礼盒说明写几张发几张；不走礼盒的入包（商店 / 任务奖励）照旧整单。
func TestCardHairBoxPaths(t *testing.T) {
	s, pl := cardHairFixture(t)
	st := &pl.roleState
	// 物品目录换成构建产物来源（夹具 ini 原样转的）：开礼盒那条路要按箱子号取物品行（模板行）。
	t.Setenv("NINEYIN_ITEM_XML", cardHairItemXML(t, s.attireCatalogOf().Source()))
	resetItemCatalog()
	withBoxTable(t, `<ItemBoxes>
	  <Box id="box_test_044a"><Item id="`+cardHairCard44+`" amount="1"/></Box>
	  <Box id="box_test_044b"><Item id="`+cardHairCard44+`" amount="1"/></Box>
	  <Box id="box_test_045x"><Item id="`+cardHairCard45+`" amount="1"/></Box>
	</ItemBoxes>`)
	// 背包放一件箱（第 1 页，格＝序号）。
	seedBox := func(configID string, seq int64) rolestate.BagItem {
		st.BagItems = append(st.BagItems, rolestate.BagItem{
			ViewID: 1, Slot: int(seq), ConfigID: configID, ItemType: 2102, Amount: 1, MaxAmount: 1, Seq: seq,
		})
		return st.BagItems[len(st.BagItems)-1]
	}
	bps := func(ids ...string) string {
		var got []string
		for _, id := range ids {
			if bagAmountOf(st, id) > 0 {
				got = append(got, fmt.Sprintf("%s×%d", id, bagAmountOf(st, id)))
			}
		}
		return strings.Join(got, ",")
	}
	male44 := strings.Split(cardHair44Male, ",")

	// 整单直接入包：箱子自身的行 → applyItemUse → applyBoxGrants 带箱子号。
	t.Setenv("NINEYIN_BOX_OPEN", "direct")
	st.BagItems = nil
	box := seedBox("box_test_044a", 1)
	def, ok := s.itemCatalogOf().Definition("box_test_044a")
	if !ok {
		t.Fatal("物品目录里应有 box_test_044a")
	}
	plan, ok := planBoxItems(s, pl, def)
	if !ok || len(plan.grants) != 1 {
		t.Fatalf("整单直接入包的清单应有一行卡牌道具：ok=%t grants=%+v boxRows=%+v", ok, plan.grants, plan.boxRows)
	}
	s.applyItemUse(pl, box, def, &plan, newFrameBuilder(pl))
	if got := bps(male44...); got != "Tab_b_head_044×1,Tab_b_head_044_1×1" {
		t.Fatalf("整单直接入包（礼盒写 2 张）图纸=%s", got)
	}

	// 两段式：读条结束出箱（视图 80 的行）→ 逐格拾取 → 拾空扣箱。
	t.Setenv("NINEYIN_BOX_OPEN", "")
	st.BagItems = nil
	box = seedBox("box_test_044b", 2)
	def, ok = s.itemCatalogOf().Definition("box_test_044b")
	if !ok {
		t.Fatal("物品目录里应有 box_test_044b")
	}
	if plan, ok = planBoxItems(s, pl, def); !ok || len(plan.boxRows) != 1 {
		t.Fatalf("两段式的清单应有一行卡牌道具：ok=%t boxRows=%+v", ok, plan.boxRows)
	}
	loot := s.newItemBoxSession(pl, box, 1, plan.boxRows)
	cardCapture(t, pl, func() {
		s.itemBoxOpenFrames(pl, loot)
		s.attachItemBox(pl, loot)
	})
	if pl.openLoot != loot || len(loot.slots) != 1 {
		t.Fatalf("开箱后箱应挂在玩家身上、视图里 1 格：openLoot=%p slots=%d", pl.openLoot, len(loot.slots))
	}
	cardCapture(t, pl, func() { s.pickItemBox(pl, loot, 1) })
	if got := bps(male44...); got != "Tab_b_head_044×1" {
		t.Fatalf("逐格拾取（礼盒写 1 张）图纸=%s", got)
	}
	if bagAmountOf(st, cardHairCard44) != 1 || bagAmountOf(st, "box_test_044b") != 0 || pl.openLoot != nil {
		t.Fatalf("拾空后：卡牌道具 %d 件、箱 %d 件、箱应撤（openLoot=%p）", bagAmountOf(st, cardHairCard44), bagAmountOf(st, "box_test_044b"), pl.openLoot)
	}

	// 关箱留箱、重开再拾：箱子不扣、没拾的行记回箱子行；重开只列剩行，拾取时礼盒号照带
	//（礼盒写 2 张、只有一张可点名的，用配套头饰补）。
	st.BagItems = nil
	box = seedBox("box_test_045x", 3)
	loot = s.newItemBoxSession(pl, box, 1, []itembox.Grant{{Item: cardHairCard45, Amount: 1}})
	cardCapture(t, pl, func() {
		s.itemBoxOpenFrames(pl, loot)
		s.attachItemBox(pl, loot)
		s.closeItemBox(pl, false)
	})
	if got := bps("Tab_b_head_045n", "Tab_b_head_045t"); got != "" || bagAmountOf(st, "box_test_045x") != 1 || pl.openLoot != nil {
		t.Fatalf("关箱后箱不该扣、不该发图纸（图纸=%s）、箱应撤（openLoot=%p）", got, pl.openLoot)
	}
	if box = st.BagItems[bagRowBySeq(st, 3)]; len(box.BoxRows) != 1 || box.BoxRows[0].ConfigID != cardHairCard45 {
		t.Fatalf("没拾的卡牌道具应记回箱子行: %+v", box.BoxRows)
	}
	loot = s.newItemBoxSession(pl, box, 1, nil) // 重开：行从箱子行上取
	cardCapture(t, pl, func() {
		s.itemBoxOpenFrames(pl, loot)
		s.attachItemBox(pl, loot)
		s.pickItemBox(pl, loot, 1)
	})
	if got := bps("Tab_b_head_045n", "Tab_b_head_045t"); got != "Tab_b_head_045n×1,Tab_b_head_045t×1" {
		t.Fatalf("重开拾取（礼盒写 2 张、只有一张可点名的，用配套头饰补）图纸=%s", got)
	}
	if bagAmountOf(st, "box_test_045x") != 0 || pl.openLoot != nil {
		t.Fatalf("拾空后箱应扣、应撤：箱 %d 件 openLoot=%p", bagAmountOf(st, "box_test_045x"), pl.openLoot)
	}

	// 不走礼盒的入包照旧整单。
	st.BagItems = nil
	if !s.grantItemUnits(pl, cardHairCard44, 1, "test", func(rolestate.BagItem, string) {}) {
		t.Fatal("商店 / 任务奖励发卡 44")
	}
	if got := bps(male44...); got != "Tab_b_head_044×1,Tab_b_head_044_1×1,Tab_b_head_044m×1,Tab_b_head_044n×1,Tab_b_head_044u×1" {
		t.Fatalf("不走礼盒的入包应发整单，得到 %s", got)
	}
}

// TestCardHairGrantedWithCardItem 服饰卡牌道具进背包，跟着把它要跟的图纸发进背包：两个入包
// 漏斗（grantBagItem——GM 发放 / 邮件附件；grantItemUnits——商店 / 任务奖励 / 不带礼盒的入包）
// 都发整单；只发这个号性别的；数量同卡；帧里带图纸行。头发和服饰在一起的卡、没被点到名的卡
// 不触发；直接发图纸不再滚雪球；图纸页满时卡照发，放得下的那张照发、其余只留痕。
func TestCardHairGrantedWithCardItem(t *testing.T) {
	s, pl := cardHairFixture(t)
	st := &pl.roleState
	male44 := strings.Split(cardHair44Male, ",")
	female44 := strings.Split(cardHair44Female, ",")
	noSink := func(rolestate.BagItem, string) {}
	amounts := func(ids ...string) []int {
		got := make([]int, len(ids))
		for i, id := range ids {
			got[i] = bagAmountOf(st, id)
		}
		return got
	}
	// 男号、图纸页（第 2 页）满：卡照发，一张图纸都发不出。
	fillBagPage(st, 2)
	if !s.grantItemUnits(pl, cardHairCard44, 1, "test", noSink) {
		t.Fatal("图纸页满：卡牌道具应照发")
	}
	if got := amounts(male44...); fmt.Sprint(got) != "[0 0 0 0 0]" {
		t.Fatalf("图纸页满：男图纸件数=%v，应全是 0", got)
	}
	st.BagItems = nil
	st.Sex = 2
	// grantBagItem：卡牌道具与每张图纸各一行；入包帧＝卡牌道具行帧＋图纸行帧（按 ConfigID 升序）。
	item, push, err := s.grantBagItem(pl, cardHairCard44, 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := rowFrames(t, &item)
	for _, id := range female44 {
		row := treasureRowOf(pl, id)
		if row == nil || row.Amount != 1 || row.ViewID != 2 || row.ItemType != 601 {
			t.Fatalf("女号发卡 44 应跟着发 %s：row=%+v", id, row)
		}
		want = append(want, rowFrames(t, row)...)
	}
	if !cardHairSameFrames(push, want) {
		t.Fatalf("入包帧应＝卡牌道具行帧＋三张图纸行帧：共 %d 帧 / 应 %d 帧", len(push), len(want))
	}
	if got := amounts(male44...); fmt.Sprint(got) != "[0 0 0 0 0]" {
		t.Fatalf("只发本性别：男图纸件数=%v", got)
	}
	if !cardCollected(st, 44) {
		t.Fatal("卡牌道具持有即解锁照常")
	}
	// 这条漏斗的数量也同卡：一次发 2 张卡，图纸各 +2（叠进同一行）。
	if _, _, err = s.grantBagItem(pl, cardHairCard44, 2, 3); err != nil {
		t.Fatal(err)
	}
	if got := amounts(cardHairCard44, female44[0], female44[1], female44[2]); fmt.Sprint(got) != "[3 3 3 3]" {
		t.Fatalf("一次发 2 张卡：卡 / 图纸件数=%v，应各 3", got)
	}
	// grantItemUnits：数量同卡；叠进已有的那一行（卡牌道具上面是分两行发的，这里叠第一行）；
	// 每条变化的行都交给 sink（图纸行在最后、按序）。
	cardHad := treasureRowOf(pl, cardHairCard44).Amount
	var got []rolestate.BagItem
	if !s.grantItemUnits(pl, cardHairCard44, 2, "test", func(item rolestate.BagItem, _ string) { got = append(got, item) }) {
		t.Fatal("grantItemUnits 发卡牌道具失败")
	}
	if len(got) != 4 {
		t.Fatalf("sink 应收到卡牌道具行＋三张图纸行共 4 条：%+v", got)
	}
	if got[0].ConfigID != cardHairCard44 || got[0].Amount != cardHad+2 {
		t.Fatalf("sink 第 0 条=%+v，要 %s ×%d", got[0], cardHairCard44, cardHad+2)
	}
	for i, id := range female44 {
		if got[i+1].ConfigID != id || got[i+1].Amount != 5 {
			t.Fatalf("sink 第 %d 条=%+v，要 %s ×5", i+1, got[i+1], id)
		}
	}
	// 图纸自己不是卡牌道具：直接发图纸只多这一件，不再滚雪球。
	before := len(st.BagItems)
	if _, _, err = s.grantBagItem(pl, female44[2], 1, 2); err != nil {
		t.Fatal(err)
	}
	if got := amounts(female44[2]); got[0] != 6 || len(st.BagItems) != before+1 {
		t.Fatalf("直接发图纸只该多 1 件（新开一行）：图纸 %d 件 / 行 %d→%d", got[0], before, len(st.BagItems))
	}
	// 头发和服饰在一起的卡（卡 9）、没有头的卡（剑卡 5）、女号没有女图纸的卡 45：不带图纸。
	for _, item := range []string{"card_item_10009", "card_item_10005", "card_item_10045"} {
		if !s.grantItemUnits(pl, item, 1, "test", noSink) {
			t.Fatalf("grantItemUnits 发 %s 失败", item)
		}
	}
	if got := amounts(female44[0], female44[1], female44[2], "Tab_b_head_045n", "Tab_b_head_045t"); fmt.Sprint(got) != "[5 5 6 0 0]" {
		t.Fatalf("卡 9 / 卡 5 / 卡 45（女号）不该带图纸：女图纸三张 / 点名的图纸 / 配套头饰件数=%v", got)
	}
	// 男号：五张都发在第 2 页；第 2 页只剩一格时——先发的那张（精确那张）开新行，其余放不下
	// 只留痕，卡照发。
	st.Sex = 1
	fillBagPage(st, 2)
	freeOneSlot(t, st, 2)
	if !s.grantItemUnits(pl, cardHairCard44, 1, "test", noSink) {
		t.Fatal("男号、图纸页只剩一格：卡牌道具应照发")
	}
	if got := amounts(male44...); fmt.Sprint(got) != "[1 0 0 0 0]" {
		t.Fatalf("图纸页只剩一格：男图纸件数=%v，应只有先发的那张 1 件", got)
	}
}

// TestGmCardHair GM 控制台：gm card give / gm item 的回执带跟着发的图纸（几张都发、各报各的）；
// gm card hair 只发图纸；回执里的「页.格」是这次变多的那一行；没有分开的头也没被点到名 / 对不上
// 图纸 / 目录外 / 卡号非法 / 图纸页满都有说明。
func TestGmCardHair(t *testing.T) {
	s, pl := cardHairFixture(t)
	st := &pl.roleState
	st.Sex = 2
	// 第 1 页第 1 格先占掉：图纸落在 1.2，回执里的「页.格」才分得开页与格。
	st.BagItems = []rolestate.BagItem{{ViewID: 1, Slot: 1, ConfigID: "filler", ItemType: 32, Seq: 9001, Amount: 1}}
	nc := &attireGMConn{}
	gm := func(want string, fields ...string) {
		t.Helper()
		nc.Reset()
		s.gmCard(pl, nc, fields)
		if out := nc.String(); out != want {
			t.Fatalf("%v 回执=%q\nwant %q", fields, out, want)
		}
	}
	const (
		card40Hair = "头发图纸 Tab_g_helmet0040（测试头图纸（女））→ 背包 1.2 ×1"
		card44Hair = "头发图纸 Tab_g_head_044（测试变体头图纸（女））→ 背包 2.1 ×1、" +
			"Tab_g_head_044n（点名图纸（女））→ 背包 2.2 ×1、Tab_g_head_044u（点名图纸·没引号（女））→ 背包 2.3 ×1"
		full = "入包失败（背包满 / 物品目录缺这一行）"
	)
	gm(">gm card give: card_item_10040（卡 40）→ 背包 3.1；"+card40Hair+"\r", "card", "who", "give", "40")
	// 再发：卡牌道具新开一行，图纸叠进同一行（回执报这次发进去的件数）；图纸行帧也真发到了线上。
	frames := cardCapture(t, pl, func() {
		gm(">gm card give: card_item_10040（卡 40）→ 背包 3.2；"+card40Hair+"\r", "card", "who", "give", "40")
	})
	want := rowFrames(t, treasureRowOf(pl, cardHairFemaleBP))
	if bagAmountOf(st, cardHairFemaleBP) != 2 || !framesEndWith(frames, want) {
		t.Fatalf("第二次 give：图纸 %d 件（应 2）、线上 %d 帧（结尾应是图纸行帧 %d 帧）",
			bagAmountOf(st, cardHairFemaleBP), len(frames), len(want))
	}
	gm(">gm card hair: 卡 40的"+card40Hair+"\r", "card", "who", "hair", "40")
	// 四条线都有的卡 44：三张图纸各报各的。
	// （卡牌道具都落第 3 页：卡 40 的两行占了 3.1 / 3.2，卡 44 的落 3.3。）
	gm(">gm card give: card_item_10044（卡 44）→ 背包 3.3；"+card44Hair+"\r", "card", "who", "give", "44")
	gm(">gm card hair: 卡 44（测试变体卡）的"+card44Hair+"\r", "card", "who", "hair", "44")
	// gm item（echo 的 GM 通道，按账号找人）：卡牌道具回执同样带图纸；不是带图纸的卡牌道具就不带。
	if out := botGM(t, s, "item", "cardhair", cardHairCard44); out != ">gm item cardhair: card_item_10044 x1 → view 3 slot 4 (0x19+0x18, saved)；"+card44Hair+"\r>end\r" {
		t.Fatalf("gm item 回执=%q", out)
	}
	if out := botGM(t, s, "item", "cardhair", cardHairCard45); out != ">gm item cardhair: card_item_10045 x1 → view 3 slot 5 (0x19+0x18, saved)\r>end\r" {
		t.Fatalf("gm item 发女号的卡 45（没有女图纸）的回执=%q", out)
	}
	// 同一图纸有两行时，回执报的是这次变多的那一行，不是最后一行（第 2 行叠满）。
	row := treasureRowOf(pl, cardHairFemaleBP)
	st.BagItems = append(st.BagItems, rolestate.BagItem{
		ViewID: 1, Slot: 3, ConfigID: cardHairFemaleBP, ItemType: 601, Seq: 9103, Amount: row.MaxAmount, MaxAmount: row.MaxAmount,
	})
	gm(">gm card hair: 卡 40的"+card40Hair+"\r", "card", "who", "hair", "40")
	// 图纸页（第 2 页）满、那一行也叠满：hair 说明放不下；give 卡照发（卡牌道具落第 3 页）、回执说明
	// 三张都没发进去；只有一张叠得下时那一张照发。
	for _, id := range strings.Split(cardHair44Female, ",") {
		treasureRowOf(pl, id).Amount = treasureRowOf(pl, id).MaxAmount
	}
	fillBagPage(st, 2)
	gm(">gm card hair: 卡 44（测试变体卡）的头发图纸 Tab_g_head_044 "+full+"、Tab_g_head_044n "+full+"、Tab_g_head_044u "+full+"\r", "card", "who", "hair", "44")
	cards := bagAmountOf(st, cardHairCard44)
	gm(">gm card give: card_item_10044（卡 44）→ 背包 3.6；头发图纸 Tab_g_head_044 "+full+"、Tab_g_head_044n "+full+"、Tab_g_head_044u "+full+"\r", "card", "who", "give", "44")
	if bagAmountOf(st, cardHairCard44) != cards+1 {
		t.Fatalf("图纸页满：卡牌道具应照发，%d→%d", cards, bagAmountOf(st, cardHairCard44))
	}
	treasureRowOf(pl, "Tab_g_head_044n").Amount--
	gm(">gm card hair: 卡 44（测试变体卡）的头发图纸 Tab_g_head_044 "+full+"、Tab_g_head_044n（点名图纸（女））→ 背包 2.2 ×1、Tab_g_head_044u "+full+"\r", "card", "who", "hair", "44")
	for _, tc := range [][3]string{
		{"9", "", "没有单独的头发，图纸说明里也没有点名它的头发图纸"},
		{"5", "", "没有单独的头发，图纸说明里也没有点名它的头发图纸"},
		{"45", "", "卡 45（测试无头卡）没有单独的头发，图纸说明里也没有点名它的头发图纸"},
		{"43", "", "的头 obj\\char\\g_card\\head43 在图纸目录里没有对上的图纸"},
		{"99999", "", "卡 99999 不在目录"},
		{"abc", "", "卡号 \"abc\" 非法"},
	} {
		nc.Reset()
		s.gmCard(pl, nc, []string{"card", "who", "hair", tc[0]})
		if out := nc.String(); !strings.HasPrefix(out, ">gm card hair: ") || !strings.Contains(out, tc[2]) {
			t.Errorf("hair %s 回执=%q，要含 %q", tc[0], out, tc[2])
		}
	}
	// 头发和服饰在一起的卡（卡 9）：回执不提图纸。
	nc.Reset()
	s.gmCard(pl, nc, []string{"card", "who", "give", "9"})
	if out := nc.String(); !strings.HasPrefix(out, ">gm card give: card_item_10009（卡 9）→ 背包 ") || strings.Contains(out, "头发图纸") {
		t.Fatalf("give 卡 9 的回执=%q", out)
	}
	gm(">usage: gm card <who> hair <卡号>\r", "card", "who", "hair")
	nc.Reset()
	s.gmCard(pl, nc, []string{"card", "who"})
	if out := nc.String(); !strings.Contains(out, "give <卡号> | hair <卡号> | push") {
		t.Fatalf("总用法=%q", out)
	}
}

// TestGmCardHairByName 按卡名补的卡在 GM 这边的回执（男号）：没配头的卡 45、限时卡 48 各报各的；
// 卡名与道具名指向两套衣服的卡 49 只报卡名那套；靠道具名的卡 50。
func TestGmCardHairByName(t *testing.T) {
	s, pl := cardHairFixture(t)
	nc := &attireGMConn{}
	gm := func(want string, fields ...string) {
		t.Helper()
		nc.Reset()
		s.gmCard(pl, nc, fields)
		if out := nc.String(); out != want {
			t.Fatalf("%v 回执=%q\nwant %q", fields, out, want)
		}
	}
	const (
		hair45 = "头发图纸 Tab_b_head_045n（点名了没配头的卡）→ 背包 2.1 ×1"
		hair48 = "头发图纸 Tab_b_head_044_1b（测试变体头图纸·变体（大号））→ 背包 2.2 ×1、" +
			"Tab_b_head_044c（别的卡的头）→ 背包 2.3 ×1、Tab_b_head_044m（点名图纸·desc2（男））→ 背包 2.4 ×1、" +
			"Tab_b_head_044n（点名图纸（男））→ 背包 2.5 ×1、Tab_b_head_044u（点名图纸·没引号（男））→ 背包 2.6 ×1"
	)
	gm(">gm card hair: 卡 45（测试无头卡）的"+hair45+"\r", "card", "who", "hair", "45")
	gm(">gm card hair: 卡 48（测试变体卡（30天））的"+hair48+"\r", "card", "who", "hair", "48")
	gm(">gm card hair: 卡 49（测试限时卡（1天））的头发图纸 Tab_b_head_049（限时卡的图纸（男））→ 背包 2.7 ×1、"+
		"Tab_b_head_049b（限时卡的图纸乙（男））→ 背包 2.8 ×1\r", "card", "who", "hair", "49")
	gm(">gm card hair: 卡 50（测试只有卡名）的头发图纸 Tab_b_head_050（靠道具名的图纸（男））→ 背包 2.9 ×1、"+
		"Tab_b_head_050b（靠道具名的图纸乙（男））→ 背包 2.10 ×1\r", "card", "who", "hair", "50")
	// give：卡牌道具落第 3 页；图纸叠进上面几行，各 +1。
	gm(">gm card give: "+cardHairCard48+"（卡 48）→ 背包 3.1；"+hair48+"\r", "card", "who", "give", "48")
	if out := botGM(t, s, "item", "cardhair", "card_item_10049"); out != ">gm item cardhair: card_item_10049 x1 → view 3 slot 2 (0x19+0x18, saved)；头发图纸 Tab_b_head_049（限时卡的图纸（男））→ 背包 2.7 ×1、Tab_b_head_049b（限时卡的图纸乙（男））→ 背包 2.8 ×1\r>end\r" {
		t.Fatalf("gm item 发卡 49 的回执=%q", out)
	}
	if got := bagAmountOf(&pl.roleState, "Tab_b_head_045n"); got != 1 {
		t.Fatalf("卡 49 的道具名叫「测试无头卡（1天）」，不该多发卡 45 的图纸：045n 件数=%d", got)
	}
}

var cardHairBoxTail = regexp.MustCompile(`_\d+$`)

// TestCardHairRealRoot 真实数据根核对与礼盒对账（NINEYIN_CARD_ROOT＝客户端树或部署 Res，箱表取
// 仓库 testdata/ini/Item/item_boxes.xml）：
//   - 头表里带头的卡，两个性别都对得上帽位图纸、第一张是精确那张；有精确那张而多张的只有礼盒写
//     2 张的断夜捻金服 [181]、湛影瑶光衫 [360] 与女号多一张的赤情魔焰衫 [433]；
//   - 没配头的卡按卡名补（限时版 / 易色版 / 道具名与卡名不同的）；
//   - 礼盒说明写了张数的箱子逐格核：发的张数＝礼盒写的，不多不少。
func TestCardHairRealRoot(t *testing.T) {
	root := os.Getenv("NINEYIN_CARD_ROOT")
	if root == "" {
		t.Skip("NINEYIN_CARD_ROOT 未设（客户端 resources 或部署 Res 根）")
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	t.Setenv("NINEYIN_ITEM_DIR", filepath.Join(root, "share", "item"))
	resetNpcCatalog(t) // 换了数据根：进程级场景目录缓存独占一份、收尾复原（否则夹具根下建的空目录会带到后面的用例里，npc.go npcCatalogCache）
	resetEquipCatalog()
	resetAttireCatalog()
	resetCardCatalog()
	resetItemCatalog()
	t.Cleanup(func() { resetEquipCatalog(); resetAttireCatalog(); resetCardCatalog(); resetItemCatalog() })
	s := &Server{opt: Options{Logf: func(string, ...any) {}}}
	cards := s.cardCatalogOf()
	if cards == nil || s.attireCatalogOf() == nil || s.itemCatalogOf() == nil {
		t.Fatalf("卡牌 / 图纸 / 物品目录应从 %s 装载", root)
	}
	start := time.Now()
	s.cardHairLinks()
	scan := time.Since(start)
	sexName := func(sex int) string { return map[bool]string{true: "男", false: "女"}[sex == carddata.SexMale] }
	cells, withHair, dist := 0, 0, map[int]int{}
	var multiExact, multiAll []string
	for _, id := range cards.IDs() {
		has := false
		for _, sex := range []int{carddata.SexMale, carddata.SexFemale} {
			head := cards.Head(id, sex)
			if head == "" {
				continue
			}
			cells, has = cells+1, true
			bps := s.cardHairBlueprints(id, sex, "", "")
			if len(bps) == 0 {
				t.Errorf("卡 %d 性别 %d 的头 %s 没有对上的图纸", id, sex, head)
				continue
			}
			dist[len(bps)]++
			if len(bps) > 1 {
				multiExact = append(multiExact, fmt.Sprintf("%d/%s×%d", id, sexName(sex), len(bps)))
			}
			// 第一张＝精确那张：头表的模型 ＝ 图纸这个性别自己的模型。
			look, ok := s.equipCatalogOf().Look(bps[0].ArtPack)
			if !ok || cardHairLookModel(look, sex) != cardHairModel(head) {
				t.Errorf("卡 %d 性别 %d 的第一张 %s 不是精确那张（头 %s）", id, sex, bps[0].ConfigID, head)
			}
		}
		if has {
			withHair++
		}
		if _, hasItem := cards.ItemOfCard(id); hasItem {
			for _, sex := range []int{carddata.SexMale, carddata.SexFemale} {
				if bps := s.cardHairBlueprints(id, sex, "", ""); len(bps) > 1 {
					multiAll = append(multiAll, fmt.Sprintf("%d/%s×%d", id, sexName(sex), len(bps)))
				}
			}
		}
	}
	if cells < 300 || withHair < 150 {
		t.Fatalf("单配了头的卡 %d 张 / 格 %d，太少（客户端树是 159 / 318）", withHair, cells)
	}
	if got := strings.Join(multiExact, ","); got != "125/男×2,125/女×2,181/男×2,181/女×2,360/男×2,360/女×2,433/女×2" {
		t.Errorf("有精确那张而多张的格=%s，要只有蛟鳞衣 / 断夜捻金服 / 湛影瑶光衫男女、赤情魔焰衫女号", got)
	}
	if got := strings.Join(multiAll, ","); got != "125/男×2,125/女×2,181/男×2,181/女×2,360/男×2,360/女×2,433/女×2,"+
		"451/男×2,451/女×2,565/男×2,565/女×2,1086/男×2,1086/女×2,1096/男×2,1096/女×2,1106/男×2,1106/女×2" {
		t.Errorf("有卡牌道具的卡里多张的格=%s", got)
	}
	if dist[1] != 315 || dist[2] != 7 || len(dist) != 2 {
		t.Errorf("头表里带头的格的张数分布=%v（客户端树 / 部署 Res 都是 1 张 315 格、2 张 7 格）", dist)
	}
	distAll := map[int]int{}
	for _, id := range cards.IDs() {
		for _, sex := range []int{carddata.SexMale, carddata.SexFemale} {
			if bps := s.cardHairBlueprints(id, sex, "", ""); len(bps) > 0 {
				distAll[len(bps)]++
			}
		}
	}
	if distAll[1] != 501 || distAll[2] != 33 || len(distAll) != 2 {
		t.Errorf("有图纸的格（含按卡名补的）的张数分布=%v（客户端树 / 部署 Res 都是 1 张 501 格、2 张 33 格）", distAll)
	}
	for _, tc := range []struct {
		card int32
		sex  int
		want string
		why  string
	}{
		{148, carddata.SexMale, "Tab_b_head_076_b", "只有精确那张"},
		{148, carddata.SexFemale, "Tab_g_head_076_b", "女号"},
		// 礼盒写「换装图纸 2 张」的三张：蛟鳞衣＝精确＋点名，断夜捻金服＝精确＋变体，
		// 湛影瑶光衫＝精确＋点名（说明不带引号）。
		{125, carddata.SexMale, "Tab_b_head_073,Tab_b_head_190_b", "蛟鳞衣"},
		{125, carddata.SexFemale, "Tab_g_head_073,Tab_g_head_190_b", "蛟鳞衣女号"},
		{181, carddata.SexMale, "Tab_b_head_081_b,Tab_b_head_083_b", "断夜捻金服"},
		{181, carddata.SexFemale, "Tab_g_head_081_b,Tab_g_head_083_b", "断夜捻金服女号"},
		{360, carddata.SexMale, "Tab_b_head_139_b,Tab_b_head_142_b", "湛影瑶光衫（card.ini 名「惊鸿」）"},
		// 赤情魔焰衫：礼盒写「女性玩家可额外多获得1张」——女号两张、男号一张。
		{433, carddata.SexFemale, "Tab_g_head_179_b,Tab_g_head_179a_b", "赤情魔焰衫女号"},
		{433, carddata.SexMale, "Tab_b_head_179_b", "赤情魔焰衫男号"},
		{135, carddata.SexMale, "Tab_b_head_074", "蝶恋衣：配套头饰不随整单发"},
		// 与原版同名的易色版卡（379–382 苏幕玦 / 200 逐月销金袍 / 246 紫凤衫）：说明点了名的图纸
		// 是原版的头，不多发；易色版自己的头是「易色后找神秘裁缝领」的那张，也不带「购买」。
		{179, carddata.SexMale, "Tab_b_head_080_b", "苏幕玦"},
		{379, carddata.SexMale, "Tab_b_head_153_b", "苏幕玦易色版"},
		{197, carddata.SexMale, "Tab_b_head_085_b", "逐月销金袍"},
		{200, carddata.SexMale, "Tab_b_head_086_b", "逐月销金袍易色版（道具名「碧蝉衫」）"},
		{246, carddata.SexMale, "Tab_b_head_094_b", "紫凤衫易色版（道具名「中秋衣服」）"},
		// 按卡名补（没配头）。
		{205, carddata.SexMale, "Tab_b_head_088_b", "银狐裘：头发和服饰在一起，礼盒也写 1 张图纸"},
		{451, carddata.SexMale, "Tab_b_head_073,Tab_b_head_190_b", "蛟鳞衣(限时）"},
		{565, carddata.SexFemale, "Tab_g_head_073,Tab_g_head_190_b", "蛟鳞衣（30天）"},
		{460, carddata.SexMale, "Tab_b_head_084_b", "虎头帽（30天）：靠道具名「虎头衣（30天）」"},
		{727, carddata.SexMale, "Tab_b_head_174_b", "纱披风：靠道具名「蓝雪雅仙」"},
		{916, carddata.SexFemale, "Tab_g_head_078_b", "鬼翼纱（30天）"},
		{922, carddata.SexMale, "Tab_b_head_193_b", "绛云金绫裳（1天）：道具名写串成「鬼翼纱（1天）」，卡名先认"},
		{923, carddata.SexFemale, "Tab_g_head_239_b", "春融漫红（1天）"},
		{925, carddata.SexMale, "Tab_b_head_196_b", "清秋望月裳（1天）"},
	} {
		if got := blueprintIDs(t, s, tc.card, tc.sex); got != tc.want {
			t.Errorf("样例 卡 %d 性别 %d（%s）＝%q，要 %q", tc.card, tc.sex, tc.why, got, tc.want)
		}
	}
	t.Logf("单配了头的卡 %d 张 / 格 %d，全对上帽位图纸；张数分布 %v；说明字表扫描 %s", withHair, cells, dist, scan.Round(time.Millisecond))

	// 礼盒对账。
	boxesPath := filepath.Join("..", "..", "testdata", "ini", "Item", "item_boxes.xml")
	if _, err := os.Stat(boxesPath); err != nil {
		t.Skipf("仓库里没有礼盒箱表 %s，礼盒对账跳过: %v", boxesPath, err)
	}
	t.Setenv("NINEYIN_ITEM_BOXES", boxesPath)
	table, err := itemBoxTable()
	if err != nil || table == nil {
		t.Fatalf("礼盒箱表: %v", err)
	}
	links := s.cardHairLinks()
	keys := make([]string, 0, len(links.boxes))
	for key := range links.boxes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	checked, truncated := 0, []string{}
	for _, key := range keys {
		body := strings.TrimPrefix(key, "desc_")
		bid := ""
		for _, cand := range []string{body, cardHairBoxTail.ReplaceAllString(body, "")} {
			if table.Contents(cand) != nil {
				bid = cand
				break
			}
		}
		for _, reward := range table.Contents(bid) {
			cardID, ok := cards.CardOfItem(reward.Item)
			if !ok {
				continue
			}
			card, _ := cards.Get(cardID)
			for _, sex := range []int{carddata.SexMale, carddata.SexFemale} {
				full := s.cardHairBlueprints(cardID, sex, reward.Item, "")
				if len(full) == 0 {
					continue // 这张卡没有图纸（坐骑 / 兵器 / 饰品卡）：礼盒那句点的不是它
				}
				names := slices.Concat(s.cardHairNameGroups(card, reward.Item)...)
				n := links.boxCount(bid, names, sex)
				got := s.cardHairBlueprints(cardID, sex, reward.Item, bid)
				if n == 0 {
					if len(full) > 1 {
						t.Errorf("礼盒 %s 里有 %s（卡 %d），说明写了张数却没点到这张卡的名——整单 %d 张会多发", bid, reward.Item, cardID, len(full))
					}
					continue
				}
				checked++
				if len(got) != n {
					t.Errorf("礼盒 %s｜%s（卡 %d %s）%s：礼盒写 %d 张，发 %d 张（整单 %d 张）", bid, reward.Item, cardID, card.Name, sexName(sex), n, len(got), len(full))
				}
				if len(full) > len(got) {
					truncated = append(truncated, fmt.Sprintf("%s/%d/%s", bid, cardID, sexName(sex)))
				}
			}
		}
	}
	if len(truncated) != 6 {
		t.Errorf("按礼盒张数截掉的（箱 / 卡 / 性别）=%v，要蛟鳞衣 [125] 的三个 1 张礼盒男女各一", truncated)
	}
	for _, tc := range []struct {
		box  string
		card int32
		sex  int
		want string
	}{
		{"box_card_004", 125, carddata.SexMale, "Tab_b_head_073,Tab_b_head_190_b"},
		{"box_card_070", 125, carddata.SexMale, "Tab_b_head_073"},
		{"box_card_143", 125, carddata.SexFemale, "Tab_g_head_073"},
		{"box_20210709_fwz_fc_001", 125, carddata.SexMale, "Tab_b_head_073"},
		{"box_card_013", 181, carddata.SexFemale, "Tab_g_head_081_b,Tab_g_head_083_b"},
		{"box_card_170", 360, carddata.SexMale, "Tab_b_head_139_b,Tab_b_head_142_b"},
		{"box_card_256", 433, carddata.SexFemale, "Tab_g_head_179_b,Tab_g_head_179a_b"},
		{"box_card_256", 433, carddata.SexMale, "Tab_b_head_179_b"},
		{"box_card_4005", 135, carddata.SexMale, "Tab_b_head_074,Tab_b_head_074_b"},
		{"box_card_144", 135, carddata.SexMale, "Tab_b_head_074"},
		{"box_card_034", 205, carddata.SexFemale, "Tab_g_head_088_b"},
	} {
		item, _ := cards.ItemOfCard(tc.card)
		if got := blueprintIDsFrom(t, s, tc.card, tc.sex, item, tc.box); got != tc.want {
			t.Errorf("礼盒样例 %s｜卡 %d %s＝%q，要 %q", tc.box, tc.card, sexName(tc.sex), got, tc.want)
		}
	}
	if checked != 298 {
		t.Errorf("礼盒对账核了 %d 格（箱表里带卡牌道具、卡有图纸、礼盒说明点到了名的），两棵树都是 298", checked)
	}
	t.Logf("礼盒对账：%d 格，发的张数都＝礼盒写的；截断 %v", checked, truncated)
}
