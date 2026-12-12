package schooldata

// schooldata_test.go 六张表的装载：夹具按真表形态写（BOM、CRLF、重复键、三种
// 分隔符、注释），缺席降级、GBK 与缓存各一条。

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	fixtureLead = "//**************************************************************\r\n" +
		"[school_wudang]\r\n// 进入门派任务\r\nEnterTaskList=42;45540;51629\r\n// 门派引导第一个任务\r\nFirstTask=1152\r\n" +
		"TaskList=1152,1141,1651\r\nPostID=1961\r\nSchoolFirstTask=36001\r\n\r\n" +
		"[school_shaolin]\r\nEnterTaskList=41; 45538 ;51630\r\nFirstTask=1151\r\nTaskList=1151, 1140;1661|1294\r\nPostID=1960\r\n"
	fixtureLeave  = "//承接离开门派指引任务的配置文件\r\n[school_shaolin]\r\n1=45501\r\n2=45900\r\n1=49999\r\n\r\n[school_wudang]\r\n2=45906\r\nbad=1\r\n[school_wuxu]\r\n1=45647\r\n"
	fixtureBetray = "//叛师时清除玩家的完成表中相关编号\r\n[school_wudang]\r\nUnCompleteTask=1152;1141;1651\r\nGiveupRound=36;37\r\n\r\n" +
		"[school_shaolin]\r\nUnCompleteTask=1151;1140\r\nUnCompletePlot=70;71\r\n5NeiTask=55050;55051\r\n\r\n[newschool_gumu]\r\nUnCompleteTask=20501\r\n"
	fixtureJoin = "// 入门删除任务\r\n// R1 删承接表\r\n// R2 删完成表\r\n[newschool_damo]\r\nAcceptTask=21261;21262\r\nCompleteTask=21710;21711\r\n\r\n[newschool_gumu]\r\nAcceptTask=20501\r\nCompleteTask=20502\r\n"
	fixtureNew  = "//新门派\r\n[newschool_gumu]\r\nschool=school_wudang\r\n[newschool_damo]\r\nschool = school_shaolin\r\n[newschool_bad]\r\nschool=\r\n"
	fixtureDel  = "\r\n[force_jinzhen]\r\nr=2351\r\nr=2352\r\n\r\n[school_shaolin]\r\nr=3810\r\nr=3809\r\nr=3810\r\nkind=x\r\n[marry]\r\nr=2954\r\n"
)

// fixtureRoot 六张表的夹具数据根；少给的表按缺席处理。
func fixtureRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestLoad(t *testing.T) {
	root := fixtureRoot(t, map[string]string{
		"share/task/task/task_school_lead.ini": string(rune(0xFEFF)) + fixtureLead,
		"share/rule/school_leave_guide.ini":    fixtureLeave,
		"share/task/task/betrayschooltask.ini": fixtureBetray,
		"share/task/task/joinschooltask.ini":   fixtureJoin,
		"share/rule/new_school.ini":            fixtureNew,
		"share/task/origin/origin_delete.ini":  fixtureDel,
	})
	c := Load(root)
	if c.Source() != root || c.Len() != 2 {
		t.Fatalf("来源 %q、引导行 %d, want 根串 / 2", c.Source(), c.Len())
	}
	// 引导行按门派代码升序；分隔符三种都认、空白修掉。
	if got := c.Guides(); !slices.Equal([]string{got[0].School, got[1].School}, []string{"school_shaolin", "school_wudang"}) {
		t.Fatalf("引导行顺序 = %v", got)
	}
	shaolin, ok := c.Guide("School_Shaolin ") // 代码大小写不敏感
	if !ok {
		t.Fatal("school_shaolin 的引导行没读到")
	}
	if !slices.Equal(shaolin.EnterTasks, []int32{41, 45538, 51630}) || !slices.Equal(shaolin.Tasks, []int32{1151, 1140, 1661, 1294}) ||
		shaolin.FirstTask != 1151 || shaolin.PostID != 1960 || shaolin.SchoolFirstTask != 0 {
		t.Fatalf("school_shaolin = %+v", shaolin)
	}
	wudang, _ := c.Guide("school_wudang")
	if wudang.SchoolFirstTask != 36001 || len(wudang.Tasks) != 3 {
		t.Fatalf("school_wudang = %+v", wudang)
	}
	// 进入门派任务 → 门派。
	for task, want := range map[int]string{41: "school_shaolin", 51629: "school_wudang", 45540: "school_wudang"} {
		if got, ok := c.SchoolOfEnterTask(task); !ok || got != want {
			t.Errorf("SchoolOfEnterTask(%d) = %q, %t, want %q", task, got, ok, want)
		}
	}
	if _, ok := c.SchoolOfEnterTask(1151); ok {
		t.Error("引导任务不是进门派任务")
	}
	// 离开指引：按方式号升序；同方式写多行只留第一条；坏行跳过。
	if got := c.LeaveGuides("school_shaolin"); !slices.Equal(got, []LeaveGuide{{1, 45501}, {2, 45900}}) {
		t.Errorf("school_shaolin 的离开指引 = %v", got)
	}
	if got := c.LeaveGuides("school_wudang"); !slices.Equal(got, []LeaveGuide{{2, 45906}}) {
		t.Errorf("school_wudang 的离开指引 = %v", got)
	}
	if task, ok := c.LeaveTask("school_wuxu", 1); !ok || task != 45647 {
		t.Errorf("school_wuxu 方式 1 = %d, %t", task, ok)
	}
	if _, ok := c.LeaveTask("school_shaolin", 3); ok {
		t.Error("没写的方式不该有指引任务")
	}
	// 叛出清理。
	betray, ok := c.Betray("school_shaolin")
	if !ok || !slices.Equal(betray.UnCompleteTasks, []int32{1151, 1140}) || !slices.Equal(betray.UnCompletePlots, []int32{70, 71}) ||
		!slices.Equal(betray.FiveNeiTasks, []int32{55050, 55051}) || len(betray.GiveupRounds) != 0 {
		t.Errorf("school_shaolin 的叛出清理 = %+v, %t", betray, ok)
	}
	if betray, _ := c.Betray("school_wudang"); !slices.Equal(betray.GiveupRounds, []int32{36, 37}) || betray.Group != "school_wudang" {
		t.Errorf("school_wudang 的叛出清理 = %+v", betray)
	}
	if _, ok := c.Betray("school_emei"); ok {
		t.Error("表里没有的分组不该有叛出清理")
	}
	// 入门删除任务。
	join, ok := c.JoinClean("newschool_gumu")
	if !ok || !slices.Equal(join.AcceptTasks, []int32{20501}) || !slices.Equal(join.CompleteTasks, []int32{20502}) {
		t.Errorf("newschool_gumu 的入门清理 = %+v, %t", join, ok)
	}
	if join, _ := c.JoinClean("newschool_damo"); len(join.AcceptTasks) != 2 || len(join.CompleteTasks) != 2 {
		t.Errorf("newschool_damo 的入门清理 = %+v", join)
	}
	if _, ok := c.JoinClean("school_wudang"); ok {
		t.Error("门派没有入门清理")
	}
	// 新门派的关联门派。
	if got, ok := c.RelatedSchool("newschool_damo"); !ok || got != "school_shaolin" {
		t.Errorf("newschool_damo 的关联门派 = %q, %t", got, ok)
	}
	if _, ok := c.RelatedSchool("newschool_bad"); ok {
		t.Error("关联门派空着的不算")
	}
	// 删身份：重复的只留一个、升序。
	if got := c.OriginDeletes("school_shaolin"); !slices.Equal(got, []int32{3809, 3810}) {
		t.Errorf("school_shaolin 删的身份 = %v", got)
	}
	if got := c.OriginDeletes("force_jinzhen"); !slices.Equal(got, []int32{2351, 2352}) {
		t.Errorf("force_jinzhen 删的身份 = %v", got)
	}
	if got := c.OriginDeletes("nobody"); got != nil {
		t.Errorf("表里没有的分组 = %v", got)
	}
	// 认不认：门派表里的门派 / 新门派都认；只在 origin_delete.ini 里出现的分组不认
	// （夹具里的 force_jinzhen、帮会 / 婚姻分组 marry）——那是删身份的分组名，不是
	// 能拜入的代码。
	for _, code := range []string{"school_shaolin", "school_wudang", "school_wuxu", "newschool_gumu", "newschool_damo"} {
		if !c.Known(code) {
			t.Errorf("%s 应认得", code)
		}
	}
	if c.Known("school_emei") || c.Known("marry") || c.Known("force_jinzhen") || c.Known("") {
		t.Error("门派表里没出现的代码不该认")
	}
}

func TestLoadMissingAndGBK(t *testing.T) {
	// 空根：空面目录；nil 目录的查询面回落空。
	if c := Load(""); c.Source() != "empty" || c.Len() != 0 || c.Known("school_shaolin") || c.Guides() != nil {
		t.Errorf("空根 = %+v", c)
	}
	var nilCatalog *Catalog
	if _, ok := nilCatalog.Guide("school_shaolin"); ok || nilCatalog.Known("x") || nilCatalog.Source() != "empty" {
		t.Error("nil 目录的查询面应回落空")
	}
	// 只有一张表：其余按缺席，来源仍算这个根。
	root := fixtureRoot(t, map[string]string{"share/task/task/joinschooltask.ini": "[newschool_gumu]\nAcceptTask=20501\n"})
	if c := Load(root); c.Source() == "empty" || c.Len() != 0 || !c.Known("newschool_gumu") {
		t.Errorf("只有一张表 = %q, %d 行", c.Source(), c.Len())
	}
	// GBK 表：不是合法 UTF-8 就按 GB18030 解（中文注释行不影响解析）。
	gbk, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(fixtureLead))
	if err != nil {
		t.Fatal(err)
	}
	gbkRoot := t.TempDir()
	full := filepath.Join(gbkRoot, "share", "task", "task", "task_school_lead.ini")
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, append([]byte{0xEF, 0xBB, 0xBF}, gbk...), 0o644); err != nil {
		t.Fatal(err)
	}
	c := Load(gbkRoot)
	if c.Len() != 2 {
		t.Fatalf("GBK 表没解出来：%d 行", c.Len())
	}
	if got, ok := c.SchoolOfEnterTask(41); !ok || got != "school_shaolin" {
		t.Errorf("GBK 表的进门派任务索引 = %q, %t", got, ok)
	}
	// 缓存：同一根串给同一个目录，ResetCache 后重建。
	ResetCache()
	first := LoadCached(gbkRoot)
	if second := LoadCached(gbkRoot); first != second {
		t.Error("同一根串应命中缓存")
	}
	ResetCache()
	if third := LoadCached(gbkRoot); third == first {
		t.Error("ResetCache 后应重建")
	}
}

func TestLeaveTypeName(t *testing.T) {
	for way, want := range map[int32]string{0: "在门", 1: "叛师", 2: "下山", 3: "易容", 9: "在门"} {
		if got := LeaveTypeName(way); got != want {
			t.Errorf("LeaveTypeName(%d) = %q, want %q", way, got, want)
		}
	}
}
