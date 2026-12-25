package fssoloworld

// chahill_test.go 龙门客栈（chahill.go / chahillrecord.go；官服 新号记录7 §7.1）：读条进场 → 就绪簇尾的
// 计数 / 计时行与怪 → 大将计数 → 全灭过层（成绩、星数奖邮件）→ 等到点换层 → 退出帧序 → 超时退出。
// 客户端表与奖励邮件表是现写的小份；怪的模板换成数据根里现成的一只。

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

const (
	chahillTestWusen  = "wusen" // 乌森大将（第 1 层两只）
	chahillTestYanmo  = "yanmo" // 阎魔大将（第 1 层一只）
	chahillTestBoss   = "boss"  // 第 2 层那只（不是大将）
	chahillTestStarXP = "box_chahill_star_prize"
)

var chahillTestNames = map[string]string{
	chahillTestWusen: "乌森大将",
	chahillTestYanmo: "阎魔大将",
	chahillTestBoss:  "别的怪",
}

// withChahill 一个在线玩家 + 一份合成的小数据根：固定 / 周期模式各两层（第 1 层乌森 ×2 + 阎魔，
// 第 2 层一只不是大将的怪）、周期模式星数奖门槛 3 / 6 星。奖励邮件表另给一份。
func withChahill(t *testing.T) *companionFixture {
	t.Helper()
	root := t.TempDir()
	write := func(name, text string) {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	floor := func(x float64, npcs ...string) string {
		rows := []string{fmt.Sprintf("pos=%.1f,4.3,412.4,-2.4", x)}
		parts := make([]string, 0, len(npcs))
		for _, npc := range npcs {
			parts = append(parts, fmt.Sprintf("%s:%.1f,4.3,388.6,0.8", npc, x-20))
		}
		if len(parts) > 0 {
			rows = append(rows, "npc="+strings.Join(parts, "|"))
		}
		return strings.Join(rows, "\n")
	}
	write("share/skyhill/chahill.ini", strings.Join([]string{
		"[config]", "scene=1110", "game_time=10", "star_standard=3-3;6-2;9-1",
		"wait_next_time=30", "delay_exit_time=10",
		"star_prize=5-2262;10-2263", "star_prize1=3-2268;6-2269", "star_prize2=2-2277", "",
	}, "\n"))
	for _, file := range []string{"share/skyhill/chahill_game.ini", "share/skyhill/chahill_game1.ini"} {
		write(file, "[1]\n"+floor(811.3, chahillTestYanmo, chahillTestWusen, chahillTestWusen)+"\n\n[2]\n"+floor(1126.2, chahillTestBoss)+"\n")
	}
	write("share/rule/countlimit.ini", strings.Join([]string{
		"[chahill_count_limit]", "Dest_Title=ui_title_skyhill_level", "Flag=0", "",
		"[chahill_count_limit1]", "Dest_Title=ui_title_skyhill_level", "Flag=0", "",
		"[count_xwzjguj_01]", "Dest_Title=sys_xwzjguj_01", "MaxCount=2", "",
		"[count_xwzjguj_02]", "Dest_Title=sys_xwzjguj_02", "",
	}, "\n"))
	write("text/chineses/stringtalk.idres", "sys_xwzjguj_01=乌森大将\nsys_xwzjguj_02=阎魔大将\n")
	write("postrewardpack.ini", strings.Join([]string{
		"[2262]", "Title=title_post_chahill_game001", "Content=content_chahill_game001", "Pack=box_chahill_fixed,1", "",
		"[2268] // 周期模式第一档", "Title=title_post_chahill_game101", "Content=content_chahill_game101",
		"Pack=" + chahillTestStarXP + ",1", "",
		"[2269]", "Title=title_post_chahill_game102", "Content=content_chahill_game102", "Pack=box_chahill_other,1", "",
		"[2277]", "Title=title_post_chahill_game201", "Content=content_post_chahill_game201", "Pack=box_chahill_other,1", "",
	}, "\n"))

	f := withCompanion(t)
	f.pl.sceneID = 286 // 桃花岛（官服进场前的 LastGenSceneID）
	t.Setenv("NINEYIN_CHAHILL_DIR", root)
	t.Setenv("NINEYIN_POSTREWARD_INI", filepath.Join(root, "postrewardpack.ini"))
	resetChahillData()
	resetPostRewardCatalog()
	t.Cleanup(func() {
		resetChahillData()
		resetPostRewardCatalog()
		drainSceneSwitch(f.pl)
	})
	templates, combat, err := npcfeed.LoadStore(npcfeed.ResolveRoot())
	if err != nil {
		t.Fatalf("装载 NPC 模板: %v", err)
	}
	prevSpawn, prevGap, prevFlow := escortSpawnFromTemplate, sceneSwitchGap, cloneFlowDuration
	escortSpawnFromTemplate = func(configID string, overrides map[string]string, maxHP int32, x, y, z float64) (npcfeed.Spawn, error) {
		spawn, err := npcfeed.SpawnFromTemplate(templates, combat, taskSpawnThugID,
			map[string]string{"Name": chahillTestNames[configID]}, nil, maxHP, float32(x), float32(y), float32(z), 0)
		spawn.ConfigID = configID
		return spawn, err
	}
	sceneSwitchGap, cloneFlowDuration = 5*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { escortSpawnFromTemplate, sceneSwitchGap, cloneFlowDuration = prevSpawn, prevGap, prevFlow })
	if f.s.chahillDataOf() == nil {
		t.Fatal("合成的龙门客栈表没装载上")
	}
	return f
}

// chahillEntered 进到虚无之境并走完就绪簇（读条 → 建实例 → 进场帧 → 0x09 就绪）。
func chahillEntered(t *testing.T, f *companionFixture, mode int) *chahillRun {
	t.Helper()
	f.s.chahillEnter(f.pl, mode, 1)
	waitCloneEnter(t, f.s, f.pl)
	// waitCloneEnter 在建实例那一刻就返回，切图状态是紧随其后才挂上的：先等它挂上再收尾。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		f.pl.sceneSwitchMu.Lock()
		pending := f.pl.sceneSwitch != nil
		f.pl.sceneSwitchMu.Unlock()
		if pending {
			break
		}
		time.Sleep(time.Millisecond)
	}
	drainSceneSwitch(f.pl)
	f.s.reentryReady(f.pl, &sceneSwitchState{source: "chahill test"})
	run := f.pl.chahill
	if run == nil || run.floor != 1 || !strings.EqualFold(f.pl.roleState.Resource, chahillSceneResource) {
		t.Fatalf("该进到虚无之境第 1 层：%+v resource=%s", run, f.pl.roleState.Resource)
	}
	return run
}

// chahillSig 记录帧的记号（r op/表/行）。
func chahillSig(op byte, name string, row int) string {
	return fmt.Sprintf("r%02X/%d/%d", op, clientdata.MustRecordIndexByName(name), row)
}

// chahillFrame 帧序里记号为 sig 的那一帧。
func chahillFrame(t *testing.T, sent [][]byte, sig string) []byte {
	t.Helper()
	for _, frame := range sent {
		if actSig(frame) == sig {
			return frame
		}
	}
	t.Fatalf("帧序里没有 %s：%s", sig, strings.Join(sigsOf(sent), " | "))
	return nil
}

// chahillGrid 0x13 逐格帧的「列:值」串（byte / u16 / i32 列）。
func chahillGrid(t *testing.T, frame []byte) string {
	t.Helper()
	schema, _ := clientdata.RecordSchemaByIndex(int(binary.LittleEndian.Uint16(frame[10:12])))
	b, out := frame[16:], []string{}
	for len(b) > 0 {
		col := int(b[0])
		b = b[1:]
		var text string
		switch schema.ColumnTypes[col] {
		case 1:
			text, b = fmt.Sprint(b[0]), b[1:]
		case 2:
			text, b = fmt.Sprint(binary.LittleEndian.Uint16(b)), b[2:]
		case 3:
			text, b = fmt.Sprint(int32(binary.LittleEndian.Uint32(b))), b[4:]
		default:
			t.Fatalf("列型 %d 没接", schema.ColumnTypes[col])
		}
		out = append(out, fmt.Sprintf("%d:%s", col, text))
	}
	return strings.Join(out, " ")
}

func TestChahillEnterFrames(t *testing.T) {
	f := withChahill(t)
	run := chahillEntered(t, f, 1)
	inst := f.pl.cloneInst
	if inst == nil || len(run.alive) != 3 || len(run.generals) != 3 {
		t.Fatalf("实例与第 1 层的三只怪：instance=%v alive=%v generals=%v", inst != nil, run.alive, run.generals)
	}
	if rows := inst.countRows; len(rows) != 3 || rows[0].Key != "chahill_count_limit1" || rows[0].Cur != 1 ||
		rows[1].Key != "count_xwzjguj_02" || rows[2].Key != "count_xwzjguj_01" {
		t.Fatalf("行簿记（层号行 0、阎魔行 1、乌森行 2）= %+v", rows)
	}
	perRow := map[int]int{}
	for _, row := range run.generals {
		perRow[row]++
	}
	if perRow[1] != 1 || perRow[2] != 2 {
		t.Fatalf("大将行号：一只阎魔进行 1、两只乌森进行 2，得 %v", perRow)
	}
	sent := f.take()
	level, count := chahillSig(0x11, "Count_Limit_Form_Rec", 0), chahillSig(0x11, "Count_Limit_Form_Rec", 2)
	actOrder(t, sent, "m25(3000,flow_prepare,chahill_join_flow)", "m26()", propSig("LastGenSceneID", 286), "m254()", "m251()", "0C",
		count, "m430(4,1)", propSig("InteractStatus", 206), "m368(5,206,1)",
		level, chahillSig(0x11, "Time_Limit_Form_Rec", 0), chahillSig(0x11, "Count_Limit_Form_Rec", 1),
		"m252()", "m250()", "m252()", "m252()", "m252()")
	if got := recordRowCells(t, chahillFrame(t, sent, count)); strings.Join(got, " ") != "count_xwzjguj_01 sys_xwzjguj_01 0 1  1 -1" {
		t.Fatalf("乌森行 = %q（官服 [count_xwzjguj_01, sys_xwzjguj_01, 0, 1, '', 1, -1]）", got)
	}
	if got := recordRowCells(t, chahillFrame(t, sent, level)); strings.Join(got, " ") != "chahill_count_limit1 ui_title_skyhill_level 1 1  0 -1" {
		t.Fatalf("层数行 = %q（官服 [chahill_count_limit1, ui_title_skyhill_level, 1, 1, '', 0, -1]）", got)
	}
	timer := recordRowCells(t, chahillFrame(t, sent, chahillSig(0x11, "Time_Limit_Form_Rec", 0)))
	if timer[0] != "chahill_time_limit1" || timer[1] != "sys_ui_chahill" || timer[2] != "600" || timer[4] != "1" || timer[6] != "1" || timer[7] != "-1" {
		t.Fatalf("计时行 = %q（官服 [chahill_time_limit1, sys_ui_chahill, 600, 截止, 1, '', 1, -1]）", timer)
	}
	// 星数奖的档位行第一次进这种模式时建齐（周期模式两档全未发）。
	if stars := f.pl.roleState.ChaHillStars[1]; len(stars) != 2 || stars[0].Stars != 3 || stars[1].Stars != 6 || stars[0].Claimed {
		t.Fatalf("周期模式的星数奖档 = %+v", stars)
	}
}
