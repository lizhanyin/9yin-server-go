package fssoloworld

// school_test.go 门派（school.go）：夹具门派表 + 任务目录验证入门（进门派任务完成、
// 脚本 nx_join_school 同路）、拜师接取闸、叛师链尾离开与清理、新门派入门清理、
// C2S 973、gm school；真档看引导表与任务主表对不对得上。

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// schoolFixtureConditions 夹具规则：110 School == school_test；111 School != ”（有门派）。
const schoolFixtureConditions = "[110]\nType=1\nName=School\nPara1===\nmin=school_test\nDesc=desc_condition_110\n" +
	"[111]\nType=1\nName=School\nPara1=!=\nmin=\nDesc=desc_condition_111\n"

// installSchoolFixture 门派夹具：数据根里六张门派表 + 规则树，任务目录换进缓存。
//
//	[school_test]    进入门派任务 9601 / 9602（主表 EnterSchool；9601 的链式后继 9605
//	                 接取条件看 School）；叛师（方式 1）指引链 9621 → 9622 → 9623，方式 2
//	                 （下山）的指引 9641 → 9642；叛出清 9605 / 9611 的完成位、删身份 7、8
//	[school_other]   另一个门派（只有引导行：进门派任务 9603），验「已在别的门派不能再拜」
//	[newschool_test] 关联 school_test；入门删承接表 9631、删完成表 9632
//
// 任务都是绑在 NpcLife 上的一条交互步任务；9643 的接取条件是「有门派」（111）。
func installSchoolFixture(t *testing.T) (*Server, *taskdata.Catalog) {
	t.Helper()
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	root := t.TempDir()
	files := map[string]string{
		"share/task/task/task_school_lead.ini": "// 门派引导任务\r\n[school_test]\r\nEnterTaskList=9601;9602\r\nFirstTask=9605\r\nTaskList=9605,9611\r\nPostID=1929\r\n\r\n[school_other]\r\nEnterTaskList=9603\r\nFirstTask=0\r\n",
		"share/rule/school_leave_guide.ini":    "[school_test]\r\n1=9621\r\n2=9641\r\n",
		"share/task/task/betrayschooltask.ini": "[school_test]\r\nUnCompleteTask=9611;9605\r\n",
		"share/task/task/joinschooltask.ini":   "[newschool_test]\r\nAcceptTask=9631\r\nCompleteTask=9632\r\n",
		"share/rule/new_school.ini":            "[newschool_test]\r\nschool=school_test\r\n",
		"share/task/origin/origin_delete.ini":  "[school_test]\r\nr=7\r\nr=8\r\n",
	}
	for rel, body := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(id, next int) taskdata.Task {
		return lifeTask(id, func(task *taskdata.Task) { task.EnterSchool, task.AutoAcceptID = true, next })
	}
	chain := func(id int, next ...int) taskdata.Task {
		return lifeTask(id, func(task *taskdata.Task) { task.NextTasks = next })
	}
	tasks := map[int]taskdata.Task{
		9601: entry(9601, 9605), 9602: entry(9602, 0), 9603: entry(9603, 0),
		9605: lifeTask(9605, func(task *taskdata.Task) { task.AcceptLimits = []string{"110"} }),
		9611: lifeTask(9611, nil),
		9621: chain(9621, 9622), 9622: chain(9622, 9623), 9623: chain(9623),
		9641: chain(9641, 9642), 9642: chain(9642),
		9643: lifeTask(9643, func(task *taskdata.Task) { task.AcceptLimits = []string{"111"} }),
		9631: lifeTask(9631, nil), 9632: lifeTask(9632, nil), 9633: lifeTask(9633, nil),
		9001: lifeTask(9001, nil), 9002: lifeTask(9002, nil),
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	installGateRules(t, root, schoolFixtureConditions, "")
	resetSchoolCatalog()
	t.Cleanup(resetSchoolCatalog)
	catalog := installGateCatalog(t, tasks, lifeBindings(tasks))
	return s, catalog
}

// schoolProps 捕获帧里玩家对象的 0x10 单属性帧解出来的门派属性（名 → 值串；后帧
// 覆盖前帧）。只收门派七件。
func schoolProps(t *testing.T, frames [][]byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range frames {
		props, ok := decodePropFrame(t, f)
		if !ok {
			continue
		}
		for _, name := range []string{"School", "Force", "NewSchool", "LastSchool", "LeaveSchoolType", "SchoolMark", "SchoolRuleValue"} {
			if value, has := props[name]; has {
				out[name] = value
			}
		}
	}
	return out
}

// schoolFrameProps 0x0D（countAt 61 / bodyAt 63）或旁观者建档帧（70 / 72）的属性区里
// 有没有带门派三件（School / LeaveSchoolType / LastSchool；没带的键不在）。
func schoolFrameProps(t *testing.T, frame []byte, bystander bool) map[string]string {
	t.Helper()
	countAt, bodyAt := 61, 63
	if bystander {
		countAt, bodyAt = 70, 72
	}
	props := decodePropsAt(t, frame, countAt, bodyAt)
	out := map[string]string{}
	for _, name := range []string{"School", "LeaveSchoolType", "LastSchool"} {
		if value, has := props[name]; has {
			out[name] = value
		}
	}
	return out
}

// schoolComplete 各步记满后提交（走完成簇）。
func schoolComplete(s *Server, t *testing.T, pl *Player, id int) {
	t.Helper()
	s.npcTaskLocked(pl, func() { s.npcTaskStepDone(pl, uint32(id), npcTaskStepTail{}) })
	if !s.completeNPCTask(pl, id, npcTaskCompleteTail{}) {
		t.Fatalf("提交 %d 应成功（已接 %v）", id, pl.roleState.TaskAccepted)
	}
}

// schoolPending 条件变更的去抖集里有没有这个来源。
func schoolPending(pl *Player, source string) bool {
	pl.npcMu.Lock()
	defer pl.npcMu.Unlock()
	return pl.condSrcs[source]
}

// completedRowAfter 完成位图（Task_Completed）逐格写帧里 row 这一格第 0 列的终值
// （后帧覆盖前帧；没写过 ok=false）。
func completedRowAfter(frames [][]byte, row int) (uint32, bool) {
	record := clientdata.MustRecordIndexByName("Task_Completed")
	var value uint32
	ok := false
	for _, f := range frames {
		if f[0] != 0x13 || binary.LittleEndian.Uint16(f[10:]) != record || int(binary.LittleEndian.Uint16(f[14:])) != row || f[16] != 0 {
			continue
		}
		value, ok = binary.LittleEndian.Uint32(f[17:]), true
	}
	return value, ok
}

// TestSchoolJoinByEntryTask 进门派任务完成即入门：门派属性置位并推 0x10；入门排在
// 链式接取之前（后继的接取条件看门派）；拜师接取闸随门派关上；取值面、登录数据、
// 档案、条件变更索引同源；重复入门、另拜、不认的代码都不动。
func TestSchoolJoinByEntryTask(t *testing.T) {
	s, catalog := installSchoolFixture(t)
	pl := newTaskTestPlayer(t, 81)
	blankTasks(pl)
	frames := captureFrames(t)
	gate := func(id int) string {
		t.Helper()
		return s.npcTaskGate(pl, catalog, catalogTask(catalog, id))
	}

	// 新号：门派七件都读得到（零值）；进门派任务可接；看门派的条件不满足。
	view := s.condViewOf(pl, nil)
	for name, want := range map[string]string{"School": "", "Force": "", "NewSchool": "", "LastSchool": "",
		"LeaveSchoolType": "0", "SchoolMark": "0", "SchoolRuleValue": "0"} {
		if got, ok := view.Prop(name); !ok || got != want {
			t.Fatalf("新号 %s = %q, %t, want %q", name, got, ok, want)
		}
	}
	if gate(9601) != "" {
		t.Fatalf("新号应能接进门派任务 9601：%s", gate(9601))
	}
	if gate(9605) == "" || gate(9643) == "" {
		t.Fatal("无门派：看门派的条件不该满足")
	}
	// 接了 9601：别的进门派任务不能再接。
	if !s.acceptNPCTask(pl, 9601, "test") {
		t.Fatal("接取 9601 应成功")
	}
	if why := gate(9602); !strings.Contains(why, "正在做进门派任务 9601") {
		t.Fatalf("在做进门派任务时别的进门派任务不该可接：%q", why)
	}
	// 完成 9601 → 入门。链式后继 9605 的接取条件是 School＝school_test：入门排在
	// 链式接取之前，所以它接上了。
	*frames = nil
	schoolComplete(s, t, pl, 9601)
	if st := pl.roleState.School; st.School != "school_test" || st.NewSchool != "" || st.Force != "" || st.LastSchool != "" || st.LeaveSchoolType != 0 {
		t.Fatalf("完成进门派任务后应拜入 school_test：%+v", st)
	}
	if !pl.taskCompletedContains(9601) || !pl.taskAcceptedContains(9605) {
		t.Fatalf("9601 应已交、后继 9605 应接上：已交 %v 已接 %v", pl.roleState.TaskCompleted, pl.roleState.TaskAccepted)
	}
	if got := schoolProps(t, *frames); got["School"] != "school_test" || len(got) != 1 {
		t.Fatalf("入门应只推一帧 School： %v", got)
	}
	// 接取闸随门派关上；看门派的条件成立。
	if why := gate(9602); !strings.Contains(why, "已有门派（school_test）") {
		t.Fatalf("已有门派不该再接进门派任务：%q", why)
	}
	if gate(9605) != "" || gate(9643) != "" {
		t.Fatalf("拜入后看门派的条件应满足：9605 %q；9643 %q", gate(9605), gate(9643))
	}
	if got, _ := s.condViewOf(pl, nil).Prop("School"); got != "school_test" {
		t.Fatalf("取值面 School = %q", got)
	}
	if v, ok := (&playerObject{s: s, pl: pl}).condProp("School"); !ok || v.Text != "school_test" {
		t.Fatalf("脚本 condProp(School) = %+v, %t", v, ok)
	}
	// 条件变更报了门派来源；刷新后清掉。
	if !schoolPending(pl, condSrcProp("School")) {
		t.Fatal("入门应报条件变更（prop:School）")
	}
	s.condRefresh(pl)
	if schoolPending(pl, condSrcProp("School")) {
		t.Fatal("刷新后去抖集应清空")
	}
	// 登录数据读存档：人物数据批带 School；自己的 0x0D、别人的建档帧也带（在门里：
	// 不带离开方式与上一个门派）。档案 0x28 的读数见 entergen 的 TestAvatarFrame。
	vital, err := entergen.PlayerVitalBatchFrame(s.enterContext(pl, false))
	if err != nil {
		t.Fatal(err)
	}
	if got := schoolProps(t, [][]byte{vital}); got["School"] != "school_test" {
		t.Fatalf("登录人物数据批的 School = %q", got["School"])
	}
	bystander, err := entergen.BystanderFrame(s.enterContext(pl, false))
	if err != nil {
		t.Fatal(err)
	}
	for name, frame := range map[string][]byte{"0x0D": frameOf(t, s, pl), "旁观者建档": bystander} {
		if got := schoolFrameProps(t, frame, name == "旁观者建档"); !maps.Equal(got, map[string]string{"School": "school_test"}) {
			t.Errorf("%s 的门派三件 = %v, want 只有 School=school_test", name, got)
		}
	}
	// 重复入门、另拜别的门派 / 新门派、不认的代码：都不动。
	if s.schoolJoin(pl, "school_test", "test") || s.schoolJoin(pl, "SCHOOL_TEST", "test") {
		t.Fatal("已在门里再入门不该有事")
	}
	if s.schoolJoin(pl, "school_other", "test") || s.schoolJoin(pl, "newschool_test", "test") || s.schoolJoin(pl, "marry", "test") {
		t.Fatal("已在 school_test：不该能另拜或不认的代码")
	}
	if pl.roleState.School.School != "school_test" || pl.roleState.School.NewSchool != "" {
		t.Fatalf("被拒的入门不该改档：%+v", pl.roleState.School)
	}
	// 条件号索引：门派来源落在拜师专闸的虚拟条件号上——绑着进门派任务的 NPC 要重判。
	affected := s.condIndexOf(catalog).affected(map[string]bool{condSrcProp("School"): true})
	if !affected[condGateSchool] || !npcTouchedNPC(catalog, "NpcLife", affected) {
		t.Fatalf("门派来源的受影响条件号 = %v（应含拜师专闸）", affected)
	}
}

// TestSchoolBetrayLeave 叛师：指引链的链尾任务完成才离开；叛师按表清完成位、删身份
// （位图行重写）；属性帧、取值面、档案跟着走；离开后能再拜；下山只改属性。
func TestSchoolBetrayLeave(t *testing.T) {
	s, catalog := installSchoolFixture(t)
	pl := newTaskTestPlayer(t, 82)
	blankTasks(pl)
	frames := captureFrames(t)
	// 链尾索引：叛师链 9621 → 9622 → 9623；下山（方式 2）没接，不在索引里。
	tails := s.schoolTailsOf()
	if len(tails) != 1 || tails[9623] != (schoolLeaveTail{"school_test", 1}) {
		t.Fatalf("链尾索引 = %v", tails)
	}
	// 代码大小写不敏感。
	if !s.schoolJoin(pl, "SCHOOL_TEST", "test") || pl.roleState.School.School != "school_test" {
		t.Fatalf("直接入门应成功：%+v", pl.roleState.School)
	}
	pl.roleState.TaskCompleted = []uint32{9611, 9605, 9001}
	pl.roleState.OriginGotten = []int32{7, 9}
	pl.roleState.OriginActivated = []int32{7, 8}
	pl.roleState.OriginPrized = []int32{8}
	pl.roleState.OriginNotified = []int32{7}

	// 链上做完前两条不离开。
	for _, id := range []int{9621, 9622} {
		if !s.acceptNPCTask(pl, id, "test") {
			t.Fatalf("接取 %d 应成功", id)
		}
		schoolComplete(s, t, pl, id)
	}
	if pl.roleState.School.School != "school_test" || pl.roleState.School.LeaveSchoolType != 0 {
		t.Fatalf("链尾之前不该离开：%+v", pl.roleState.School)
	}
	// 链尾 9623 完成：离开。
	if !s.acceptNPCTask(pl, 9623, "test") {
		t.Fatal("接取 9623 应成功")
	}
	*frames = nil
	schoolComplete(s, t, pl, 9623)
	st := pl.roleState.School
	if st.School != "" || st.LastSchool != "school_test" || st.LeaveSchoolType != 1 || st.NewSchool != "" {
		t.Fatalf("链尾完成后应叛出：%+v", st)
	}
	if !slices.Equal([]uint32(pl.roleState.TaskCompleted), []uint32{9001, 9621, 9622, 9623}) {
		t.Fatalf("叛师应清 9605 / 9611 的完成位、留住表外的 9001：%v", pl.roleState.TaskCompleted)
	}
	if len(pl.roleState.OriginGotten) != 1 || pl.roleState.OriginGotten[0] != 9 || len(pl.roleState.OriginActivated) != 0 ||
		len(pl.roleState.OriginPrized) != 0 || len(pl.roleState.OriginNotified) != 0 {
		t.Fatalf("叛师应删身份 7、8、留住 9：gotten=%v activated=%v prized=%v notified=%v",
			pl.roleState.OriginGotten, pl.roleState.OriginActivated, pl.roleState.OriginPrized, pl.roleState.OriginNotified)
	}
	want := map[string]string{"School": "", "LastSchool": "school_test", "LeaveSchoolType": "1"}
	if got := schoolProps(t, *frames); len(got) != len(want) {
		t.Fatalf("离开应推 School / LastSchool / LeaveSchoolType 三帧：%v", got)
	} else {
		for name, value := range want {
			if got[name] != value {
				t.Errorf("属性帧 %s = %q, want %q（%v）", name, got[name], value, got)
			}
		}
	}
	// 完成位图那一格的终值：链上三条（9621–9623）置位、叛师清掉的 9605 / 9611 不在。
	if value, ok := completedRowAfter(*frames, 9621/32); !ok || value != 1<<21|1<<22|1<<23 {
		t.Errorf("完成位图第 %d 格 = %d（%t）, want %d", 9621/32, value, ok, 1<<21|1<<22|1<<23)
	}
	rows := originRowFramesOf(*frames)
	for _, record := range []uint16{entergen.RecordOriginActive, entergen.RecordOriginNotify, entergen.RecordOriginCompleted, entergen.RecordOriginPrized} {
		if rows[record] != 2 {
			t.Errorf("身份位图表 %d 的行重写 = %d, want 2（身份 7、8）：%v", record, rows[record], rows)
		}
	}
	// 离开后：进门派任务又能接；「有门派」的条件不成立；档案带 上一个门派 与 离开方式。
	if why := s.npcTaskGate(pl, catalog, catalogTask(catalog, 9601)); why != "" {
		t.Fatalf("叛出后应能再接进门派任务：%s", why)
	}
	if why := s.npcTaskGate(pl, catalog, catalogTask(catalog, 9643)); why == "" {
		t.Fatal("无门派：「有门派」的条件不该成立")
	}
	// 离开后 School 不带，0x0D / 旁观者建档 / 档案带上一个门派与离开方式。
	bystander, err := entergen.BystanderFrame(s.enterContext(pl, false))
	if err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"LastSchool": "school_test", "LeaveSchoolType": "1"}
	for name, frame := range map[string][]byte{"0x0D": frameOf(t, s, pl), "旁观者建档": bystander} {
		if got := schoolFrameProps(t, frame, name == "旁观者建档"); !maps.Equal(got, want) {
			t.Errorf("%s 的门派三件 = %v, want %v", name, got, want)
		}
	}
	avatar, _ := entergen.AvatarFrame(s.enterContext(pl, false), false)
	if !bytes.Contains(avatar, []byte("school_test\x00")) || bytes.Contains(avatar, []byte("school_junzita\x00")) {
		t.Error("档案 0x28 的 LastSchool 应取存档的 school_test")
	}
	if got := pl.roleState.School.MemberOf(); got != "" {
		t.Fatalf("叛师的人不算本门：MemberOf = %q", got)
	}
	// 再拜师：上一次的离开方式作废。
	if !s.schoolJoin(pl, "school_test", "test") || pl.roleState.School.LeaveSchoolType != 0 {
		t.Fatalf("叛出后应能再拜：%+v", pl.roleState.School)
	}
	// 下山（方式 2，只有 GM 入口）：只改属性——完成位与身份不动；下山的人客户端仍算本门。
	pl.roleState.TaskCompleted = []uint32{9611}
	pl.roleState.OriginGotten = []int32{7}
	if !s.schoolLeave(pl, 2, "test") {
		t.Fatal("下山应成功")
	}
	if st := pl.roleState.School; st.School != "" || st.LastSchool != "school_test" || st.LeaveSchoolType != 2 {
		t.Fatalf("下山：%+v", st)
	}
	if !slices.Equal([]uint32(pl.roleState.TaskCompleted), []uint32{9611}) || !slices.Equal(pl.roleState.OriginGotten, []int32{7}) {
		t.Fatalf("下山不该清完成位与身份：%v %v", pl.roleState.TaskCompleted, pl.roleState.OriginGotten)
	}
	if got := pl.roleState.School.MemberOf(); got != "school_test" {
		t.Fatalf("下山的人应仍算本门：MemberOf = %q", got)
	}
	// 没门派可离。
	if s.schoolLeave(pl, 1, "test") || s.schoolLeave(pl, 9, "test") {
		t.Fatal("没门派 / 方式不对不该离开")
	}
}

// TestSchoolTailNeedsCurrentSchool 离开指引链的链尾只对本门弟子生效：接了指引链、做完
// 前两条之后下山（方式 2，只改属性），再做完链尾——不能当成叛师（叛师要清完成位、
// 删身份、离开方式改写成 1）。
func TestSchoolTailNeedsCurrentSchool(t *testing.T) {
	s, catalog := installSchoolFixture(t)
	pl := newTaskTestPlayer(t, 84)
	blankTasks(pl)
	frames := captureFrames(t)
	if !s.schoolJoin(pl, "school_test", "test") {
		t.Fatal("入门应成功")
	}
	pl.roleState.TaskCompleted = []uint32{9611}
	pl.roleState.OriginGotten = []int32{7}
	for _, id := range []int{9621, 9622} {
		if !s.acceptNPCTask(pl, id, "test") {
			t.Fatalf("接取 %d 应成功", id)
		}
		schoolComplete(s, t, pl, id)
	}
	if !s.schoolLeave(pl, 2, "test：下山") {
		t.Fatal("下山应成功")
	}
	if !s.acceptNPCTask(pl, 9623, "test") {
		t.Fatal("接取链尾 9623 应成功")
	}
	*frames = nil
	schoolComplete(s, t, pl, 9623)
	if st := pl.roleState.School; st.School != "" || st.LastSchool != "school_test" || st.LeaveSchoolType != 2 {
		t.Fatalf("下山的人做完链尾不该被当成叛师：%+v", st)
	}
	if !slices.Equal([]uint32(pl.roleState.TaskCompleted), []uint32{9611, 9621, 9622, 9623}) ||
		!slices.Equal(pl.roleState.OriginGotten, []int32{7}) {
		t.Fatalf("不该清完成位与身份：%v %v", pl.roleState.TaskCompleted, pl.roleState.OriginGotten)
	}
	if got := schoolProps(t, *frames); len(got) != 0 {
		t.Fatalf("不该推门派属性帧：%v", got)
	}
	_ = catalog
}

// TestSchoolNewSchoolJoinClean 新门派入门：写 NewSchool 与标记 1；按 joinschooltask.ini
// 删承接表（在做的连目标行）、清完成表；表外的不动；新门派弟子不能再拜门派。
func TestSchoolNewSchoolJoinClean(t *testing.T) {
	s, catalog := installSchoolFixture(t)
	pl := newTaskTestPlayer(t, 83)
	blankTasks(pl)
	frames := captureFrames(t)
	if !s.acceptNPCTask(pl, 9631, "test") || !s.acceptNPCTask(pl, 9633, "test") {
		t.Fatal("接取应成功")
	}
	pl.roleState.TaskCompleted = []uint32{9632, 9002}
	if related, ok := s.schoolCatalogOf().RelatedSchool("newschool_test"); !ok || related != "school_test" {
		t.Fatalf("newschool_test 的关联门派 = %q, %t", related, ok)
	}
	*frames = nil
	if !s.schoolJoin(pl, "newschool_test", "test") {
		t.Fatal("拜入新门派应成功")
	}
	if st := pl.roleState.School; st.NewSchool != "newschool_test" || st.SchoolMark != 1 || st.School != "" || st.LeaveSchoolType != 0 {
		t.Fatalf("新门派入门：%+v", st)
	}
	if pl.taskAcceptedContains(9631) || pl.roleState.TaskTrackOf(9631) != nil || !pl.taskAcceptedContains(9633) {
		t.Fatalf("入门清理应删承接表里的 9631（连进度行）、留住 9633：%v", pl.roleState.TaskAccepted)
	}
	if !slices.Equal([]uint32(pl.roleState.TaskCompleted), []uint32{9002}) {
		t.Fatalf("入门清理应清完成表的 9632、留住 9002：%v", pl.roleState.TaskCompleted)
	}
	want := map[string]string{"NewSchool": "newschool_test", "SchoolMark": "1"}
	got := schoolProps(t, *frames)
	if len(got) != len(want) || got["NewSchool"] != want["NewSchool"] || got["SchoolMark"] != want["SchoolMark"] {
		t.Fatalf("新门派入门应推 NewSchool / SchoolMark：%v", got)
	}
	if lines := taskSyncLines(t, *frames); !slices.Contains(lines, "12 DEL Record row=0") || !slices.Contains(lines, "12 DEL Accepted row=0") {
		t.Fatalf("入门清理应删 9631 的目标行与已接行：%q", lines)
	}
	if value, ok := completedRowAfter(*frames, 9632/32); !ok || value != 0 {
		t.Fatalf("完成位图第 %d 格 = %d（%t）, want 0（9632 清掉）", 9632/32, value, ok)
	}
	// 新门派弟子算有门派：不能再接进门派任务、不能另拜。
	if why := s.npcTaskGate(pl, catalog, catalogTask(catalog, 9601)); !strings.Contains(why, "已有门派（newschool_test）") {
		t.Fatalf("新门派弟子不该能接进门派任务：%q", why)
	}
	if s.schoolJoin(pl, "school_test", "test") {
		t.Fatal("新门派弟子不该能另拜门派")
	}
	// 叛出新门派：表里没有它的叛出清理，只改属性。
	if !s.schoolLeave(pl, 1, "test") {
		t.Fatal("叛出新门派应成功")
	}
	if st := pl.roleState.School; st.NewSchool != "" || st.SchoolMark != 0 || st.LastSchool != "newschool_test" || st.LeaveSchoolType != 1 {
		t.Fatalf("叛出新门派：%+v", st)
	}
}

// TestSchoolLeaveGuideMsg 承接离开指引：C2S 973 子命令 2（客户端确认窗）与 gm school
// guide 同一条路，按表承接；不在门派、别的子命令、表里没有的方式都不接。
func TestSchoolLeaveGuideMsg(t *testing.T) {
	s, _ := installSchoolFixture(t)
	pl := newTaskTestPlayer(t, 84)
	blankTasks(pl)
	msg := func(values ...entergen.CustomInboundValue) {
		t.Helper()
		s.handleGuideAddSchool(pl, customMsg(973, values...))
	}
	msg(customInt(2), customInt(1))
	if len(pl.roleState.TaskAccepted) != 0 {
		t.Fatalf("无门派不该承接离开指引：%v", pl.roleState.TaskAccepted)
	}
	if !s.schoolJoin(pl, "school_test", "test") {
		t.Fatal("入门应成功")
	}
	msg(customInt(2), customInt(1))
	if !pl.taskAcceptedContains(9621) {
		t.Fatal("确认叛师应承接指引任务 9621")
	}
	msg(customInt(6))
	msg(customInt(2), customInt(3))
	if !slices.Equal([]uint32(pl.roleState.TaskAccepted), []uint32{9621}) {
		t.Fatalf("别的子命令 / 表里没有的方式不该承接：%v", pl.roleState.TaskAccepted)
	}
	// 表里有的方式都承接得出（方式 2 的指引链只是链尾不触发离开）。
	msg(customInt(2), customInt(2))
	if !slices.Equal([]uint32(pl.roleState.TaskAccepted), []uint32{9621, 9641}) {
		t.Fatalf("方式 2 的指引任务应承接：%v", pl.roleState.TaskAccepted)
	}
}

// TestGmSchool gm school：读数与拜师 / 离开 / 标记 / 门规值的测试动作。
func TestGmSchool(t *testing.T) {
	s, _ := installSchoolFixture(t)
	pl := newTaskTestPlayer(t, 85)
	blankTasks(pl)
	gm := func(fields ...string) []string {
		t.Helper()
		return botLines(gmTaskReply(t, func(nc net.Conn) { s.gmSchoolCommand(nc, pl, "测试", fields) }))
	}
	has := func(lines []string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, w) }) {
				t.Errorf("应答里没有 %q：\n%s", w, strings.Join(lines, "\n"))
			}
		}
	}
	has(gm("school", "测试"), `School="" NewSchool="" Force="" LastSchool="" 离开方式=在门`, "school_test=[9601 9602]")
	has(gm("school", "测试", "join", "school_test"), "已拜入 school_test")
	if pl.roleState.School.School != "school_test" {
		t.Fatalf("gm school join 应入门：%+v", pl.roleState.School)
	}
	has(gm("school", "测试"), `School="school_test"`, "9601「夹具任务」未接",
		"school_test 离开方式 1（叛师）：指引 9621「夹具任务」未接 → 链尾 9623",
		"school_test 离开方式 2（下山）：指引 9641「夹具任务」未接 → 链尾 9642（本服未接",
		"叛出清理：清完成位 2 个、剧情段 0 个、五内 0 个、放弃环 0 个；删身份 2 个")
	has(gm("school", "测试", "join", "school_other"), "没入")
	has(gm("school", "测试", "mark", "2"), "gm school mark 测试：已置 2")
	has(gm("school", "测试", "rule", "40"), "gm school rule 测试：已置 40")
	view := s.condViewOf(pl, nil)
	if got, _ := view.Prop("SchoolMark"); got != "2" {
		t.Errorf("取值面 SchoolMark = %q", got)
	}
	if got, _ := view.Prop("SchoolRuleValue"); got != "40" {
		t.Errorf("取值面 SchoolRuleValue = %q", got)
	}
	if !schoolPending(pl, condSrcProp("SchoolRuleValue")) {
		t.Error("门规值变了应报条件变更")
	}
	has(gm("school", "测试", "guide"), "离开指引任务已接（叛师）")
	if !pl.taskAcceptedContains(9621) {
		t.Fatal("gm school guide 应承接 9621")
	}
	has(gm("school", "测试", "leave", "2"), "已离开（下山）")
	if st := pl.roleState.School; st.School != "" || st.LastSchool != "school_test" || st.LeaveSchoolType != 2 {
		t.Fatalf("gm school leave 2：%+v", st)
	}
	has(gm("school", "测试", "leave"), "没离开")
}

// TestSchoolRealData 真档对账（数字进文档）：引导表的进门派任务与任务主表的
// EnterSchool=1 两边对得上；叛师指引链都走得到链尾；带接取文案的任务里，接取条件
// 要某个门派身份的按门派代码分各有多少条。
func TestSchoolRealData(t *testing.T) {
	s := newNpcTestServer(t)
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		t.Skip("任务目录缺席")
	}
	sc := s.schoolCatalogOf()
	if sc.Len() == 0 {
		t.Skip("门派表缺席")
	}
	evaluator := s.taskGateEvaluator(catalog)
	var listed, unflagged, flagged, unlisted int
	for _, g := range sc.Guides() {
		for _, id := range g.EnterTasks {
			listed++
			if task, ok := catalog.TaskByID(int(id)); !ok || !task.EnterSchool {
				unflagged++
				t.Logf("引导表 %s 的进门派任务 %d 在任务主表里没有 EnterSchool=1", g.School, id)
			}
		}
	}
	catalog.EachTask(func(task taskdata.Task) bool {
		if !task.EnterSchool {
			return true
		}
		flagged++
		if _, ok := sc.SchoolOfEnterTask(task.ID); !ok {
			unlisted++
		}
		return true
	})
	tails := s.schoolTailsOf()
	var chains []string
	for _, g := range sc.Guides() {
		for _, guide := range sc.LeaveGuides(g.School) {
			tail, ok := schoolChainTail(catalog, int(guide.Task))
			state := "走不到链尾"
			if ok {
				state = "链尾在，本服未接这种离开方式"
				if t, wired := tails[tail]; wired && t.way == guide.Way && t.school == g.School {
					state = "已接"
				}
			}
			chains = append(chains, fmt.Sprintf("%s 方式 %d 指引 %d → 链尾 %d（%s）", g.School, guide.Way, guide.Task, tail, state))
		}
	}
	byCode := map[string]int{}
	catalog.EachTask(func(task taskdata.Task) bool {
		if task.AcceptMenuKey == "" {
			return true
		}
		seen := map[string]bool{}
		for _, id := range task.AcceptLimits {
			for _, leafID := range evaluator.Leaves(id) {
				leaf, ok := evaluator.Leaf(leafID)
				if !ok || leaf.Type != "1" || leaf.Name != "School" && leaf.Name != "NewSchool" && leaf.Name != "Force" ||
					leaf.Para[0] != "==" || leaf.Min == "" || seen[leaf.Min] {
					continue
				}
				seen[leaf.Min] = true
				byCode[leaf.Min]++
			}
		}
		return true
	})
	codes := make([]string, 0, len(byCode))
	for code := range byCode {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	var counts []string
	for _, code := range codes {
		counts = append(counts, code+"="+strconv.Itoa(byCode[code]))
	}
	t.Logf("门派 %d 个：引导表列的进门派任务 %d 条（主表没标 EnterSchool 的 %d 条）；主表 EnterSchool=1 的 %d 条（引导表没列的 %d 条）",
		sc.Len(), listed, unflagged, flagged, unlisted)
	t.Logf("离开指引链：%s", strings.Join(chains, "；"))
	t.Logf("带接取文案、接取条件要某门派 / 新门派 / 势力身份的任务：%s", strings.Join(counts, " "))
	if listed == 0 || unflagged != 0 || flagged == 0 || unlisted != 0 {
		t.Fatalf("引导表与任务主表对不上：listed=%d unflagged=%d flagged=%d unlisted=%d", listed, unflagged, flagged, unlisted)
	}
	if len(tails) == 0 {
		t.Fatal("叛师指引链一条都没走到链尾")
	}
}
