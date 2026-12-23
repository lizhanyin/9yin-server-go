package fssoloworld

// npcmenunode_test.go 对话树节点菜单的走法：根菜单点节点行 → 节点里开商店 → 店内
// 「返回」重发节点菜单 → 节点「返回」退到根菜单；返回行功能号写成另一个节点号的
// （npc_shop_dy_20216 的 841009891 → 841009890）跳回那个节点。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNPCMenuNodeNavigation(t *testing.T) {
	s := newNpcTestServer(t)
	pl := &Player{Conn1: 23, State: PlOnline}
	dir := t.TempDir()
	fixture := filepath.Join(dir, "shop.ini")
	if err := os.WriteFile(fixture, []byte(strings.Join([]string{
		"[Shop_xm_exchange]", "NameID=丹药杂物", "Type=1", "0=a,1,3,0,0,0,0,9001,0", "",
		"[shop_dazaotai_01]", "NameID=万灵商店", "Type=1", "0=b,1,3,0,0,0,0,9002,0", "",
	}, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_SHOP_INI", fixture)
	resetShopCachesForTest()
	t.Cleanup(resetShopCachesForTest)

	frames := captureFrames(t)
	selectMenu := func(m *npcActiveMenu, funcID int32) [][]byte {
		t.Helper()
		npcMenuMu.Lock()
		npcMenuState[pl.Conn1] = m
		npcMenuMu.Unlock()
		*frames = nil
		if !s.handleNPCMenuSelect(pl, npcObjectRequest{ObjectID: m.objectID, OwnerID: m.ownerID, FuncID: funcID}) {
			t.Fatalf("功能号 %d 未受理", funcID)
		}
		return *frames
	}

	menu := &npcActiveMenu{objectID: 0x0E005270, ownerID: 0x54C8,
		services: npcServicesOf(map[string]string{"ID": "NpcCloneshop_xm"})}

	// 根菜单点节点行 841005905：m616 · m4 · m5 节点标题 · m6 行×N · m6 [2,"ui_return"] · m7。
	node := npcMenuNodes[841005905]
	got := selectMenu(menu, 841005905)
	if len(got) != 5+len(node.rows) || menu.level == nil || menu.level.parent != nil || menu.shop || len(menu.services) != len(node.rows) {
		t.Fatalf("进节点: 帧 %d（要 %d）level=%+v shop=%v services=%d", len(got), 5+len(node.rows), menu.level, menu.shop, len(menu.services))
	}
	if vals, ok := decodeCustomFrame(got[2]); !ok || vals[0].i32 != 5 || vals[1].text != node.title {
		t.Fatalf("节点标题帧 = %+v", vals)
	}

	// 节点里选商店 805000004：m616 · m4 · m6 [2,"ui_return"] · m7 · 0x15 建视图 61 · 0x18 行；层不变。
	got = selectMenu(menu, 805000004)
	if ops := opOf(got); string(ops) != "\x1e\x1e\x1e\x1e\x15\x18" || !menu.shop || menu.level == nil {
		t.Fatalf("节点里开商店: 帧 % x shop=%v level=%+v", ops, menu.shop, menu.level)
	}

	// 店内点「返回」：m616 · 0x16 删视图，然后重发节点菜单。
	got = selectMenu(menu, 2)
	if ops := opOf(got); string(ops[:2]) != "\x1e\x16" || menu.shop || len(got) != 2+5+len(node.rows) {
		t.Fatalf("店内返回: 帧 % x shop=%v", ops, menu.shop)
	}
	if vals, _ := decodeCustomFrame(got[4]); vals[0].i32 != 5 || vals[1].text != node.title || len(menu.services) != len(node.rows) {
		t.Fatalf("店内返回应重发节点菜单: %+v services=%d", vals, len(menu.services))
	}

	// 节点点「返回」退到根菜单（根菜单重发走 refreshNPCTalkMenu：测试里没有场景摆放，零帧）。
	got = selectMenu(menu, 2)
	if menu.level != nil || len(got) != 0 {
		t.Fatalf("节点返回: level=%+v 帧 %d", menu.level, len(got))
	}

	// 跳转式返回：841009890 → 841009891，后者的返回行功能号是 841009890。
	jump := &npcActiveMenu{objectID: 1, ownerID: 2, services: npcServicesOf(map[string]string{"ID": "npc_shop_dy_20216"})}
	selectMenu(jump, 841009890)
	selectMenu(jump, 841009891)
	if jump.level == nil || jump.level.node.title != "title_dy_202106_1" {
		t.Fatalf("应进节点 841009891: %+v", jump.level)
	}
	got = selectMenu(jump, 841009890)
	if jump.level == nil || jump.level.node.title != "title_dy_202106" {
		t.Fatalf("返回行应跳回 841009890: %+v", jump.level)
	}
	if vals, _ := decodeCustomFrame(got[2]); vals[1].text != "title_dy_202106" {
		t.Fatalf("跳回后应重发 841009890 的菜单: %+v", vals)
	}
}
