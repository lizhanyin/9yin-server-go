package homedata

import (
	"os"
	"path/filepath"
	"testing"
)

// 两张表的方言：落点四件 / 管家 / 建筑行 + 建筑模板与选项；out_door_max_level 不是坐标。
func TestLoadLayoutsAndBuildings(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "share", "Home")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("homebaseconf.ini", "//102:草屋\n[105]\nstyle=4\nout_door_max_level=3\nout_door_O=-1.570\nout_door_X=-2945.781\nout_door_Y=38.192\nout_door_Z=-6337.355\n"+
		"home_order_npc=npc_HomeOrder_01,-3080.358,27.000,-6378.613,1.005\n"+
		"building5=HotSpring,-2985.510,29.242,-6364.325,0.361,9828\nbuilding4=home_depot,-2892.479,39.344,-6340.534,1.539,0\n")
	write("homebuilding.ini", "[HotSpring]\n// 户外小温泉\nnpc = home_out_xwq_01\nselect = ui_StartInter,ui_HotSpring\n\n[home_depot]\nnpc = home_bag_001\nselect = ui_select1\n")

	c := Load(root)
	lay, ok := c.Layout(105)
	if !ok {
		t.Fatal("layout 105 missing")
	}
	if lay.Style != 4 {
		t.Fatalf("style = %d, want 4", lay.Style)
	}
	if want := [4]float64{-2945.781, 38.192, -6337.355, -1.570}; lay.Door != want {
		t.Fatalf("door = %v, want %v", lay.Door, want)
	}
	if lay.Order.NPC != "npc_HomeOrder_01" || lay.Order.X != -3080.358 {
		t.Fatalf("order npc = %+v", lay.Order)
	}
	spring := lay.Buildings["HotSpring"]
	if spring.NPC != "home_out_xwq_01" || spring.Z != -6364.325 || spring.Orient != 0.361 {
		t.Fatalf("HotSpring = %+v", spring)
	}
	if len(spring.Select) != 2 || spring.Select[0] != "ui_StartInter" || spring.Select[1] != "ui_HotSpring" {
		t.Fatalf("HotSpring select = %v", spring.Select)
	}
	if lay.Buildings["home_depot"].NPC != "home_bag_001" {
		t.Fatalf("home_depot = %+v", lay.Buildings["home_depot"])
	}
	if _, ok := c.Layout(102); ok {
		t.Fatal("layout 102 should be absent")
	}
}

// 清单：面板家园 + 样本家园，UID 可查、主人名可查，缺省耐久补齐。
func TestHomesLookup(t *testing.T) {
	c := Load(t.TempDir())
	home, ok := c.Find(sampleHome.UID)
	if !ok || home.Name != "丐帮百兽庄" || home.OwnerName != "徐丿辰旭" || home.SignID != 142 {
		t.Fatalf("sample home = %+v ok=%v", home, ok)
	}
	if len(c.Homes()) != len(panelHomes)+1 {
		t.Fatalf("homes = %d, want %d", len(c.Homes()), len(panelHomes)+1)
	}
	if owners := c.ByOwner("徐丿辰旭"); len(owners) != 1 {
		t.Fatalf("by owner = %d", len(owners))
	}
	if c.ByOwner("") != nil {
		t.Fatal("empty owner name must match nothing")
	}
	for _, h := range c.Homes() {
		if h.UID == "" || h.MaxStay == 0 {
			t.Fatalf("home %+v lacks uid / max stay", h)
		}
	}
	var nilCat *Catalog
	if _, ok := nilCat.Find(sampleHome.UID); ok {
		t.Fatal("nil catalog must not find homes")
	}
}
