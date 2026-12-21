package fssoloworld

// condview_test.go 统一取值面（condview.go）：每种读法对到存档上的哪一块。条件行
// 取自真表 share/rule/condition.ini（Type / Name / Not / Para / min / max 原样，省掉
// 不影响求值的 Desc / TargetType 两列）；声望等级档与剧情表也取真表的节。

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// condRows 统一取值面夹具的条件行。
const condRows = "" +
	"[300]\nType=2\nName=ToolBox\nPara1=jiu_90015\nmin=3\n" +
	"[9503]\nType=2\nName=ToolBox\nPara1=key_qy_suzhou_sz325\nmin=0\nmax=0\n" +
	"[838]\nType=2\nName=EquipBox\nPara1=blade00256\n" +
	"[6200]\nType=3\nName=NeiGongContainer\nPara1=ng_jz_005\nPara2=Level\nmin=3\n" +
	"[690]\nType=3\nName=SkillContainer\nPara1=zs_base01_0h\nPara2=Level\nmin=2\n" +
	"[1088]\nType=3\nName=XueWeiContainer\nPara1=xw_0710\nPara2=Level\nmin=1\n" +
	"[29]\nType=3\nName=JingMaiContainer\nPara1=jm_shoushaoyin\nPara2=Level\nmin=2\n" +
	"[17]\nType=3\nName=QingGongContainer\nPara1=QG_SL_001\nPara2=Level\nmin=1\n" +
	"[9322]\nType=2\nName=BufferContainer\nPara1=buf_Clone002_Dex\nmin=1\n" +
	"[18144]\nType=3\nName=BufferContainer\nPara1=buf_ng_jh_306_db1\nPara2=Level\nmin=1\nmax=1\n" +
	"[3958]\nType=4\nName=job_rec\nPara1=0\nPara2=sh_jq\nmin=0\n" +
	"[731]\nType=5\nName=job_rec\nPara1=2\nPara2=sh_kg\nmin=320\n" +
	"[15350]\nType=5\nName=clone_success_level_rec\nPara1=1\nPara2=ini\\scene\\clone001\nmin=1\n" +
	"[840]\nType=8\nName=Origin_Completed\nPara1=1\nmin=1\n" +
	"[17680]\nType=8\nName=CardRec\nPara1=36\nmin=1\n" +
	"[6907]\nType=8\nName=OpenMapRec\nPara1=1\nmin=1\n" +
	"[101160]\nType=8\nName=Plot_Completed\nPara1=58\nmin=1\n" +
	"[111087]\nType=5\nName=Repute_Record\nPara1=2\nPara2=repute_huashan\nmin=2\n" +
	"[738]\nType=5\nName=Repute_Record\nPara1=1\nPara2=repute_jianghu\nmin=383\n" +
	"[1434]\nType=4\nName=Task_Accepted\nPara1=0\nPara2=51\nmax=-1\n" +
	"[10599]\nType=4\nName=Task_Accepted\nPara1=0\nPara2=1083\nmin=0\n" +
	"[1450]\nType=5\nName=Task_Accepted\nPara1=6\nPara2=10881\nmin=0\nmax=0\n" +
	"[9670]\nType=8\nName=Task_Completed\nPara1=501\nmin=0\n" +
	"[9998]\nType=8\nName=Task_Completed\nPara1=24048\nmin=1\n" +
	"[108630]\nType=19\nName=Func\nPara1=27\nPara2=177\n" +
	"[110814]\nType=21\nName=Time\nPara2=5\nPara3=18\nPara5=5\nPara6=24\n" +
	"[13708]\nType=22\nName=Time\nPara1=22\nPara2=0\nPara3=0\nPara4=8\nPara5=0\nPara6=0\n" +
	"[13704]\nType=23\nName=Time\nPara1=5\nPara2=0\n" +
	"[13787]\nType=23\nName=Time\nPara1=1\nPara2=1\n" +
	"[1410]\nType=1\nName=School\nPara1===\nmin=\n" +
	"[10293]\nType=1\nName=Book\nPara1===\nmin=book1\n" +
	"[736]\nType=1\nName=CapitalType0\nPara1=<>\nmin=200\n" +
	"[681]\nType=1\nName=CapitalType1\nPara1=<>\nmin=100000\n" +
	"[17368]\nType=1\nName=jmActCount\nPara1===\nmin=3\n" +
	"[18474]\nType=1\nName=jmActCount\nPara1=<>\nmin=7\nmax=9\n" +
	"[2999]\nType=1\nName=VipStatus\nPara1===\nmin=1\n" +
	"[2998]\nType=1\nName=VipStatus\nPara1=!=\nmin=0\n"

// condReputeLevels 声望等级档（真表 [Level] 前三级与 [repute_huashan] 前三级）。
const condReputeLevels = "[Level]\n1=0\n2=700\n3=5483\n[repute_huashan]\n1=0\n2=4000\n3=10000\n"

// condPlots 剧情表（真表 [58]：关键任务 58515）。
const condPlots = "[58]\nBeginTask=58501\nKeyTaskList=58515\nSubTaskList=58501,58502,58515\n"

// condIDs 夹具里的全部条件号。
var condIDs = strings.Fields(`300 9503 838 6200 690 1088 29 17 9322 18144 3958 731 15350 840 17680 6907 101160 111087 738
1434 10599 1450 9670 9998 108630 110814 13708 13704 13787 1410 10293 736 681 17368 18474 2999 2998`)

func TestCondViewReadings(t *testing.T) {
	s := newNpcTestServer(t)
	root := t.TempDir()
	installGateRules(t, root, condRows, "")
	for name, body := range map[string]string{"share/rule/repute_level.ini": condReputeLevels, "share/task/plot.ini": condPlots} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 活动开关全关；时钟停在周三正午（2026-05-20）。
	savedSwitches := openActivitySwitches()
	setActivitySwitches(nil)
	t.Cleanup(func() { setActivitySwitches(savedSwitches) })
	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.Local)
	clock := combatNow
	combatNow = func() time.Time { return now }
	t.Cleanup(func() { combatNow = clock })
	t.Setenv("NINEYIN_LIVEPOINT_VIP", "false")

	// 10881 有两步杀怪：进度没记满＝进行中；1083 没有步骤数据，接过即可提交。
	tasks := map[int]taskdata.Task{
		9401:  {ID: 9401, Title: "取值面", AcceptMenuKey: "CanAcceptMenu_9401", AcceptLimits: condIDs},
		10881: {ID: 10881, Title: "试炼", Steps: []taskdata.Step{{Subtype: taskdata.StepHunter, Order: 1, MaxNum: 2}}},
	}
	catalog := installGateCatalog(t, tasks, nil)
	plots, err := taskdata.LoadPlots(root)
	if err != nil {
		t.Fatal(err)
	}
	catalog.SetPlots(plots)
	evaluator := s.taskGateEvaluator(catalog)
	pl := newTaskTestPlayer(t, 61)
	blankTasks(pl)
	st := &pl.roleState
	sat := func(id string) bool { return evaluator.Satisfied(s.condViewOf(pl, catalog), id) }
	expect := func(step string, want map[string]bool) {
		t.Helper()
		for id, w := range want {
			if got := sat(id); got != w {
				t.Errorf("%s：Satisfied(%s) = %t, want %t", step, id, got, w)
			}
		}
	}

	// 新号：只满足「没有什么」的那几条；每年 5 月 18~24 日的段此刻成立；没存开图位的
	// 旧档按外服基线位图（前 16 个场景位都开着），地图 1 算已开。
	expect("新号", map[string]bool{
		"300": false, "9503": true, "838": false, "6200": false, "690": false, "1088": false, "29": false, "17": false,
		"9322": false, "18144": false, "3958": false, "731": false, "15350": false, "840": false, "17680": false,
		"6907": true, "101160": false, "111087": false, "738": false, "1434": true, "10599": false, "1450": false,
		"9670": true, "9998": false, "108630": false, "110814": true, "13708": false, "13704": false, "13787": false,
		"1410": true, "10293": false, "736": false, "681": false, "17368": true, "18474": false, "2999": false, "2998": false,
	})

	// 逐块补齐存档。
	st.BagItems = []rolestate.BagItem{{ConfigID: "jiu_90015", Amount: 3}, {ConfigID: "key_qy_suzhou_sz325", Amount: 1}}
	st.Equips = append(st.Equips, rolestate.EquipItem{ConfigID: "blade00256"})
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_jz_005", Level: 3, MaxLevel: 30}}
	st.Skills = append(st.Skills, rolestate.StarterSkill{ConfigID: "zs_base01_0h", Level: 2, MaxLevel: 5})
	st.QingGongSkills = []string{"QG_SL_001"}
	st.QingGongLevel = map[string]int32{"QG_SL_001": 1}
	// 在身状态：在线玩家看战斗在身列表，不看存档行（2026-12-21 起；存档行那一口径见 TestCondViewLiveState）。
	cst := &pl.combat
	cst.mu.Lock()
	s.ensureLiveLocked(cst, pl)
	cst.live.buffs = append(cst.live.buffs, combatBuff{id: "buf_Clone002_Dex", level: 1}, combatBuff{id: "buf_ng_jh_306_db1", level: 1})
	cst.mu.Unlock()
	st.Life.Jobs = []rolestate.LifeJob{{ID: "sh_jq", Level: 1}, {ID: "sh_kg", Level: 1, Exp: 319}}
	st.ClonePassLevels = []rolestate.CloneSuccessLevel{{Config: `ini\scene\clone001`, Levels: [4]int{2, 0, 0, 0}}}
	st.OriginGotten = []int32{1}
	st.Cards.Collected = []int32{36}
	st.OpenMaps = make([]uint32, 24)
	st.TaskCompleted = []uint32{58515}
	st.Reputes = []rolestate.Repute{{Name: "repute_huashan", Count: 3999}, {Name: "repute_jianghu", Count: 383}}
	st.TaskAccepted = []uint32{1083, 10881}
	st.TaskTracks = []rolestate.TaskTrack{{TaskID: 1083}, {TaskID: 10881, Cur: []int{1}}}
	st.Book = "book1"
	st.Gold, st.Money = 200, 100000
	st.JingMaiState.ActLimit = 7
	expect("补齐", map[string]bool{
		"300": true, "9503": false, "838": false, "6200": true, "690": true, "17": true,
		"9322": true, "18144": true, "3958": true, "731": false, "15350": true, "840": true, "17680": true,
		"6907": false, "101160": true, "111087": false, "738": true, "1434": true, "10599": true, "1450": true,
		"9670": true, "9998": false, "108630": false, "1410": true, "10293": true, "736": true, "681": true,
		"17368": false, "18474": true, "2999": false, "2998": false,
	})
	// 经脉三件走经脉系统：穴位打通、经脉 2 层、已开图位。经脉目录缺席的仓内环境跳过前两件。
	st.JingMaiState.XueWei = []string{"xw_0710"}
	st.JingMai = []rolestate.Meridian{{ConfigID: "jm_shoushaoyin", Level: 2}}
	st.OpenMaps[0] = 1 << 1
	if s.jingMaiSystemOf() != nil {
		expect("经脉", map[string]bool{"1088": true, "29": true})
	}
	expect("开图", map[string]bool{"6907": true})

	// 临界值与反向：熟练度 320、声望跨级、buff 层数超出区间、到期的 buff、换了剧本。
	st.Life.Jobs[1].Exp = 320
	st.Reputes[0].Count = 4000
	cst.mu.Lock()
	cst.live.buffs[1].level = 2
	cst.live.buffs = cst.live.buffs[1:] // 到期的 buff 引擎会从在身列表摘掉：这里直接摘
	cst.mu.Unlock()
	st.Book = "book2"
	expect("临界", map[string]bool{"731": true, "111087": true, "18144": false, "9322": false, "10293": false})
	// 进度记满＝可提交（状态 2）：1450 要的是「进行中」，不成立。
	st.TaskTrackOf(10881).Cur = []int{2}
	st.TaskCompleted = append(st.TaskCompleted, 24048, 501)
	expect("状态", map[string]bool{"1450": false, "9998": true, "9670": false, "1434": true})
	// 51 在办：「51 未接」不成立。
	st.TaskAccepted = append(st.TaskAccepted, 51)
	if sat("1434") {
		t.Error("51 在办时「51 未接」应不成立")
	}
	// 活动开关：开了 177 才成立。
	setActivitySwitches([]string{"177"})
	expect("开关", map[string]bool{"108630": true})
	setActivitySwitches(nil)
	expect("开关", map[string]bool{"108630": false})
	// 名俊在期。
	st.VipAddDays(rolestate.VipTypeNormal, 1, now.Unix())
	expect("名俊", map[string]bool{"2999": true, "2998": true})

	// 时间窗随时钟走：周五 23 点在「22 点到 8 点」「周五到周日」里，不在「星期一」里；
	// 下周一 5 月 25 日出了年度段。
	now = time.Date(2026, 5, 22, 23, 0, 0, 0, time.Local)
	expect("周五 23 点", map[string]bool{"13708": true, "13704": true, "13787": false, "110814": true})
	now = time.Date(2026, 5, 25, 12, 0, 0, 0, time.Local)
	expect("周一首午", map[string]bool{"13708": false, "13704": false, "13787": true, "110814": false})

	// 只带存档的取值面（面板行级条件）：属性与记录照常求。
	stateView := s.stateCondView(st)
	if !evaluator.Satisfied(stateView, "738") || evaluator.Satisfied(stateView, "108630") {
		t.Error("只带存档的取值面：声望条件应成立、活动开关（关着）应不成立")
	}
	if v, ok := stateView.Prop("Nope"); ok {
		t.Errorf("认不到的属性应取不到，得到 %q", v)
	}
}

// TestReputeLevelRow 第三格写等级：登记了等级表后声望行累加按数值算等级——新加行的
// 第三格是等级，已有行跨级时连同第三格一起写（官服 #1720：江湖声望 700 第三格 2）。
func TestReputeLevelRow(t *testing.T) {
	s := newNpcTestServer(t)
	root := t.TempDir()
	installGateRules(t, root, "", "")
	if err := os.MkdirAll(filepath.Join(root, "share", "rule"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "[Level]\n1=0\n2=700\n3=5483\n"
	if err := os.WriteFile(filepath.Join(root, "share", "rule", "repute_level.ini"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	table := s.reputeTable()
	if table == nil || table.Level("repute_jianghu", 699) != 1 || table.Level("repute_jianghu", 700) != 2 {
		t.Fatalf("声望等级表 = %v", table)
	}
	var st rolestate.RoleState
	_, total, added, ops, err := st.ReputeAdd("repute_jianghu", 300, 1)
	if err != nil || !added || total != 300 || st.Reputes[0].Flag != 1 || len(ops) != 1 {
		t.Fatalf("新加行：%v added=%t total=%d 行=%+v 操作 %d 条", err, added, total, st.Reputes, len(ops))
	}
	// 累加到 700：跨到 2 级，数值格与等级格一起写（一条操作两格）。
	_, total, added, ops, err = st.ReputeAdd("repute_jianghu", 400, 1)
	if err != nil || added || total != 700 || st.Reputes[0].Flag != 2 {
		t.Fatalf("跨级：%v total=%d 行=%+v", err, total, st.Reputes)
	}
	if len(ops) != 1 || len(ops[0].Cols) != 2 || ops[0].Cols[0] != 1 || ops[0].Cols[1] != 2 {
		t.Fatalf("跨级应写数值、等级两格，操作 = %+v", ops)
	}
	// 没跨级只写数值格。
	_, total, _, ops, err = st.ReputeAdd("repute_jianghu", 1, 1)
	if err != nil || total != 701 || len(ops) != 1 || len(ops[0].Cols) != 1 {
		t.Fatalf("没跨级：%v total=%d 操作 = %+v", err, total, ops)
	}
	// 登录行帧的第三格是等级；登录对齐把旧档的标志口径改成等级。
	pl := newTaskTestPlayer(t, 62)
	pl.roleState.Reputes = []rolestate.Repute{{Name: "repute_jianghu", Count: 5483, Flag: 2}}
	s.reputeLevelLogin(pl)
	if pl.roleState.Reputes[0].Flag != 3 {
		t.Fatalf("登录对齐后第三格 = %d, want 3", pl.roleState.Reputes[0].Flag)
	}
}

// TestCondViewLiveState 状态类属性与在身状态（2026-12-21）：在线玩家看实时值与战斗在身列表，不读
// 存档行；只有存档的取值面看存档行、答不出实时值。
func TestCondViewLiveState(t *testing.T) {
	s := newNpcTestServer(t)
	pl := newTaskTestPlayer(t, 61)
	v := s.condViewOf(pl, nil)
	want := func(name, value string) {
		t.Helper()
		if got, ok := v.Prop(name); !ok || got != value {
			t.Errorf("%s = %q, %t（应 %s）", name, got, ok, value)
		}
	}
	want("InParry", "0")
	pl.parrying = true
	want("InParry", "1")
	pl.parrying = false

	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	st.live.hp, st.live.maxHP, st.mp = 150, 600, 30
	maxMP := playerMaxMP(pl)
	st.mu.Unlock()
	want("HP", "150")
	want("HPRatio", "25")
	want("MP", "30")
	want("MPRatio", strconv.Itoa(int(mpRatio(30, maxMP))))

	want("WeaponType", "0")
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: entergen.EquipSlotWeapon, ConfigID: "blade_test", ItemType: 110}}
	want("WeaponType", "110")

	// 在身状态：战斗列表里有、存档行里没有 → 认；存档行里有、战斗列表里没有 → 不认。
	st.mu.Lock()
	st.live.buffs = append(st.live.buffs, combatBuff{id: "buf_live_test", level: 3})
	st.mu.Unlock()
	pl.roleState.Buffs = []rolestate.ActiveBuff{{ConfigID: "buf_saved_only", Level: 1}}
	if n, ok := v.Container("BufferContainer", "buf_live_test", ""); !ok || n != 1 {
		t.Errorf("在身状态 buf_live_test = %d, %t（应 1）", n, ok)
	}
	if n, ok := v.Container("BufferContainer", "buf_live_test", "Level"); !ok || n != 3 {
		t.Errorf("在身状态 buf_live_test 的档 = %d, %t（应 3）", n, ok)
	}
	if n, _ := v.Container("BufferContainer", "buf_saved_only", ""); n != 0 {
		t.Errorf("只在存档行里的 buf_saved_only = %d（在线玩家应按战斗在身列表算 0）", n)
	}

	// 只有存档的取值面：看存档行，答不出实时值。
	saved := s.stateCondView(&pl.roleState)
	if n, _ := saved.Container("BufferContainer", "buf_saved_only", ""); n != 1 {
		t.Errorf("存档取值面 buf_saved_only = %d（应 1）", n)
	}
	if n, _ := saved.Container("BufferContainer", "buf_live_test", ""); n != 0 {
		t.Errorf("存档取值面 buf_live_test = %d（应 0）", n)
	}
	for _, name := range []string{"InParry", "HP", "HPRatio", "MP", "MPRatio"} {
		if got, ok := saved.Prop(name); ok {
			t.Errorf("存档取值面不该答得出 %s，得到 %q", name, got)
		}
	}
	if got, ok := saved.Prop("WeaponType"); !ok || got != "110" {
		t.Errorf("存档取值面 WeaponType = %q, %t（应 110）", got, ok)
	}
}
