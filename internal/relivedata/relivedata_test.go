package relivedata

import (
	"testing"
	"time"
)

// 部署根三张表的片段（share/relive，2026-12-18）：注释行夹在键行之间、值里带逗号与空格。
const sampleRules = `//复活规则的配置文件

//回城复活
[ReturnCityRelive]
//复活生命比例(百分数)
HPRate=100
//复活MP比例(百分数)
MPRate=100
//复活需要的时间(单位s)
NeedTime=0
//有效时间(单位s)，超出此时间后不再允许此种复活方式
ValidTime=
//复活添加的debuff (debuff1,debuff2...)
DebuffID=buf_Relive_Safe,buf_Relive_Liaoshang
NeedItem=
NeedMoney=

//就近复活点复活
[NearRelive]
HPRate=25
MPRate=10
NeedTime=5
DebuffID=buf_Relive_Safe,buf_Relive_Liaoshang

//救治复活
[CureRelive]
HPRate=50
MPRate=30
NeedTime=5
ValidTime=60
DebuffID=

[LocalRelive]
HPRate=50
MPRate=50
DebuffID=buf_Relive_Weakness
`

const samplePoints = `[1]
born04_01=1,874.933,-32.392,746.688,0.335,ui_pos_ReliveCJ100401,HomePointborn04A
born04_02=1,931.811,30.819,922.534,4.885,ui_pos_ReliveCJ100402,HomePointborn04B

[17]
city05_01=17,911.073,31.192,537.350,1.742,ui_pos_ReliveCJ101702,HomePointcity05B
city05_camp=17,10,1,10,0,ui_camp,HomePointX,3
bad=17,1,2
`

const sampleInfo = `//初始复活点
[init]
force=17,911.073,31.192,537.350,1.742,ui_pos_ReliveCJ101702,HomePointcity05B

school=17,2.5,3.5,4.5,1.0,ui_school,HomePointSchool

noschool=17,911.073,31.192,537.350,1.742,ui_pos_ReliveCJ101702,HomePointcity05B
`

func TestParseRules(t *testing.T) {
	c := Parse([]byte(sampleRules), nil, nil)
	if r, ok := c.Rule("CureRelive"); !ok || r.HPRate != 50 || r.MPRate != 30 || r.NeedTime != 5*time.Second || r.ValidTime != 60*time.Second || len(r.DebuffIDs) != 0 {
		t.Fatalf("CureRelive=%+v ok=%v", r, ok)
	}
	if r, _ := c.Rule("NearRelive"); r.HPRate != 25 || r.MPRate != 10 || r.NeedTime != 5*time.Second || r.ValidTime != 0 {
		t.Fatalf("NearRelive=%+v", r)
	}
	if r, _ := c.Rule("ReturnCityRelive"); len(r.DebuffIDs) != 2 || r.DebuffIDs[0] != "buf_Relive_Safe" || r.DebuffIDs[1] != "buf_Relive_Liaoshang" {
		t.Fatalf("ReturnCityRelive=%+v", r)
	}
	// 表里没有的节回落内建（StrongRelive＝HP 100 / MP 100、无 debuff）。
	if r, ok := c.Rule("StrongRelive"); !ok || r.HPRate != 100 || r.MPRate != 100 || len(r.DebuffIDs) != 0 {
		t.Fatalf("内建 StrongRelive=%+v ok=%v", r, ok)
	}
	if _, ok := c.Rule("NoSuchRelive"); ok {
		t.Fatal("不认识的方式不该有规则")
	}
	// nil 目录：只剩内建。
	var none *Catalog
	if r, ok := none.Rule("LocalRelive"); !ok || r.HPRate != 50 || len(r.DebuffIDs) != 1 {
		t.Fatalf("nil 目录 LocalRelive=%+v ok=%v", r, ok)
	}
	if p, ok := none.Init(); !ok || p.Scene != 17 || p.Home != "HomePointcity05B" {
		t.Fatalf("nil 目录初始复活点=%+v ok=%v", p, ok)
	}
	if _, ok := none.Nearest(17, 0, 0); ok {
		t.Fatal("nil 目录不该有复活点")
	}
}

func TestParsePoints(t *testing.T) {
	c := Parse(nil, []byte(samplePoints), []byte(sampleInfo))
	if got := len(c.Points(1)); got != 2 {
		t.Fatalf("场景 1 应有 2 个复活点：%d", got)
	}
	// 势力属地的行与字段不足的坏行都不算。
	if got := len(c.Points(17)); got != 1 {
		t.Fatalf("场景 17 应只有 1 个不分势力的复活点：%d", got)
	}
	// 就近：只比水平距离。
	p, ok := c.Nearest(17, 900, 530)
	if !ok || p.Name != "ui_pos_ReliveCJ101702" || p.X != 911.073 || p.Y != 31.192 || p.Z != 537.350 || p.Orient != 1.742 {
		t.Fatalf("就近复活点=%+v ok=%v", p, ok)
	}
	if p, _ := c.Nearest(1, 880, 740); p.Home != "HomePointborn04A" {
		t.Fatalf("场景 1 就近=%+v", p)
	}
	if p, _ := c.Nearest(1, 1000, 1000); p.Home != "HomePointborn04B" {
		t.Fatalf("场景 1 另一侧就近=%+v", p)
	}
	if _, ok := c.Nearest(99, 0, 0); ok {
		t.Fatal("没有复活点的场景不该就近成功")
	}
	// 初始复活点取 [init] noschool。
	init, ok := c.Init()
	if !ok || init.Scene != 17 || init.X != 911.073 || init.Home != "HomePointcity05B" {
		t.Fatalf("初始复活点=%+v ok=%v", init, ok)
	}
}

func TestLoadMissingRoot(t *testing.T) {
	c := Load("testdata-definitely-missing")
	if len(c.rules) != 0 || len(c.points) != 0 {
		t.Fatalf("缺席的数据根不该装出东西：%+v", c)
	}
	if _, ok := c.Rule("NearRelive"); !ok {
		t.Fatal("表缺席时NearRelive 应回落内建")
	}
	if _, ok := c.Init(); !ok {
		t.Fatal("表缺席时初始复活点应回落内建")
	}
}

// NeedItem 与 NeedMoney 同形（「configid,个数」，多件按 / 分隔，逗号全半角都
// 认；configid 空或个数 ≤0 的条目丢弃，空值＝没有）：官服 relive.ini
// [CloneDieRelive] 的 NeedItem=relive_clone_001,1（九转通冥丸一颗）。
func TestParseRuleNeedItem(t *testing.T) {
	rules := `[CloneDieRelive]
HPRate=50
MPRate=10
NeedTime=5
NeedItem=relive_clone_001,1
NeedMoney=

[Multi]
NeedItem=relive_a,2/relive_b ，3

[Broken]
NeedItem=relive_x/relive_y,0/ ,4/relive_z,abc

[Empty]
NeedItem=
`
	c := Parse([]byte(rules), nil, nil)
	r, ok := c.Rule("CloneDieRelive")
	if !ok || r.HPRate != 50 || r.MPRate != 10 || r.NeedTime != 5*time.Second ||
		len(r.NeedItem) != 1 || r.NeedItem[0].ConfigID != "relive_clone_001" || r.NeedItem[0].Count != 1 {
		t.Fatalf("CloneDieRelive=%+v ok=%v", r, ok)
	}
	if r, _ := c.Rule("Multi"); len(r.NeedItem) != 2 || r.NeedItem[0] != (ItemNeed{ConfigID: "relive_a", Count: 2}) ||
		r.NeedItem[1] != (ItemNeed{ConfigID: "relive_b", Count: 3}) {
		t.Fatalf("Multi=%+v", r)
	}
	if r, _ := c.Rule("Broken"); len(r.NeedItem) != 0 {
		t.Fatalf("解析不出的条目该丢弃：%+v", r)
	}
	if r, _ := c.Rule("Empty"); len(r.NeedItem) != 0 {
		t.Fatalf("空 NeedItem=%+v", r)
	}
	// 表缺席回落内建：CloneDieRelive＝官服数值（50% 血 10% 蓝、读条 5 秒、一颗九转通冥丸）。
	bare := Parse(nil, nil, nil)
	if r, ok := bare.Rule("CloneDieRelive"); !ok || r.HPRate != 50 || r.MPRate != 10 || r.NeedTime != 5*time.Second ||
		len(r.NeedItem) != 1 || r.NeedItem[0] != (ItemNeed{ConfigID: "relive_clone_001", Count: 1}) {
		t.Fatalf("内建 CloneDieRelive=%+v ok=%v", r, ok)
	}
	// 其他方式的内建规则不带道具，别影响 0/1/2/4/7 的现有行为。
	for _, name := range []string{"ReturnCityRelive", "LocalRelive", "NearRelive", "StrongRelive", "CureRelive"} {
		if r, _ := bare.Rule(name); len(r.NeedItem) != 0 {
			t.Fatalf("%s 不该带 NeedItem：%+v", name, r)
		}
	}
}
