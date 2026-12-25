package chahilldata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// writeRoot 建一个只含龙门客栈几张表的数据根（.ini 按真表写成 GBK，文案表按带 BOM 的 UTF-8 写）。
func writeRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		raw := []byte(text)
		if strings.HasSuffix(name, ".idres") {
			raw = append([]byte("\uFEFF"), raw...)
		} else {
			gbk, err := simplifiedchinese.GB18030.NewEncoder().Bytes(raw)
			if err != nil {
				t.Fatal(err)
			}
			raw = gbk
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestLoadRoot(t *testing.T) {
	root := writeRoot(t, map[string]string{
		"share/skyhill/chahill.ini": strings.Join([]string{
			"// 个人挑战赛主配置",
			"[config]",
			"scene=1110",
			"game_time=10",
			"star_standard=3-3;6-2;9-1",
			"wait_next_time=30",
			"delay_exit_time=10",
			"star_prize=5-2262;10-2263;30-2267",
			"star_prize1=6-2268;54-2276",
			"star_prize2=432-2277;864-2278",
			"cycle_star_prize=432-2277;864-2278|432-2279;864-2280",
			"",
			"[round_buff]",
			"game_time=99",
			"",
		}, "\r\n"),
		"share/skyhill/chahill_game.ini": "[1]\npos=1,2,3,0.5\nnpc=A:1,2,3,0|B:4,5,6,1\n",
		// 周期模式：层 2 缺席按空层占位，层号乱序也归位；层号过大（[5000]）的不成层。
		"share/skyhill/chahill_game1.ini": strings.Join([]string{
			"[3]", "pos=30,3,3,0", "npc=C:30,3,3,0",
			"[1]", "pos=10,1,1,0", "npc=Mon_xwzj_special_012:1,1,1,0.8|Mon_xwzj_special_011:1,1,1,0.8|Mon_xwzj_special_011:1,1,1,0.8",
			"", "[nonnumeric]", "pos=0",
			"[5000]", "pos=50,5,5,0", "npc=D:50,5,5,0",
		}, "\n"),
		"share/rule/countlimit.ini": strings.Join([]string{
			"[chahill_count_limit1]", "Dest_Title=ui_title_skyhill_level", "",
			"[count_xwzjguj_01]", "Dest_Title=sys_xwzjguj_01", "MaxCount=2", "",
			"[count_xwzjguj_02]", "Dest_Title=sys_xwzjguj_02", "",
			"[count_xwzjguj_09]", "Dest_Title=sys_xwzjguj_missing", // 文案表里没有：不成行
		}, "\n"),
		"text/chineses/stringtalk.idres": "task_confirm_28=text\nsys_xwzjguj_01=乌森大将\nsys_xwzjguj_02=阎魔大将\n",
	})
	d, err := LoadRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	c := d.Config
	if c.GameTime != 10 || c.WaitNext != 30 || c.DelayExit != 10 ||
		len(c.Stars) != 3 || c.Stars[1] != (StarLine{Seconds: 360, Stars: 2}) {
		t.Fatalf("主配置 = %+v", c)
	}
	if len(c.Prizes[0]) != 3 || c.Prizes[0][0] != (StarPrize{Stars: 5, Mail: 2262}) || len(c.Prizes[1]) != 2 || len(c.Prizes[2]) != 2 {
		t.Fatalf("星数奖 = %+v", c.Prizes)
	}
	// 星级线：3 / 6 / 9 分钟的边界。
	for seconds, want := range map[int]int{180: 3, 181: 2, 360: 2, 361: 1, 540: 1, 541: 0} {
		if got := c.StarsFor(seconds); got != want {
			t.Fatalf("%d 秒得 %d 星，应 %d", seconds, got, want)
		}
	}
	if len(d.Floors[0]) != 1 || d.Floors[0][0].Pos != [4]float64{1, 2, 3, 0.5} || len(d.Floors[0][0].NPCs) != 2 ||
		d.Floors[0][0].NPCs[1] != (Spawn{NPC: "B", X: 4, Y: 5, Z: 6, Orient: 1}) {
		t.Fatalf("固定模式关卡 = %+v", d.Floors[0])
	}
	// 无限模式的表缺席：该模式没有层。
	if len(d.Floors[2]) != 0 {
		t.Fatalf("缺席的关卡表该是空，得 %d 层", len(d.Floors[2]))
	}
	periodic := d.Floors[1]
	if len(periodic) != 3 || len(periodic[1].NPCs) != 0 || len(periodic[0].NPCs) != 3 || periodic[2].Pos[0] != 30 {
		t.Fatalf("周期模式关卡 = %+v", periodic)
	}
	if g, ok := d.Generals["乌森大将"]; !ok || g != (General{Key: "count_xwzjguj_01", Title: "sys_xwzjguj_01"}) {
		t.Fatalf("乌森大将的计数行 = %+v ok=%v", g, ok)
	}
	if _, ok := d.Generals["sys_xwzjguj_missing"]; ok || len(d.Generals) != 2 {
		t.Fatalf("文案表里没有的不成行：%v", d.Generals)
	}
}

// TestLoadRootMissingConfig 主配置读不到才报错；计数表 / 文案表缺席只是没有计数行。
func TestLoadRootMissingConfig(t *testing.T) {
	if _, err := LoadRoot(t.TempDir()); err == nil {
		t.Fatal("主配置缺席该报错")
	}
	root := writeRoot(t, map[string]string{"share/skyhill/chahill.ini": "[config]\nstar_standard=3-3\n"})
	d, err := LoadRoot(root)
	if err != nil || len(d.Generals) != 0 || d.Config.GameTime != 0 {
		t.Fatalf("缺外围表不该报错：err=%v data=%+v", err, d)
	}
	root = writeRoot(t, map[string]string{"share/skyhill/chahill.ini": "[config]\ngame_time=10\n"})
	if _, err := LoadRoot(root); err == nil {
		t.Fatal("没有 star_standard 该报错")
	}
}
