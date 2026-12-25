package postreward

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTable 建一个只含奖励邮件表的数据根。
func writeTable(t *testing.T, text string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "share", "life"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "share", "life", "postrewardpack.ini"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestLoadRootParsesTable 节名带行尾注释、多件包、缺数量的按 1 件、同号重复节认首见。
func TestLoadRootParsesTable(t *testing.T) {
	root := writeTable(t, strings.Join([]string{
		"// 格式说明",
		"[3] // 徐家庄-火焰的试炼",
		"Title=xjz_sl_success",
		"Content=xjz_sl_jiangli_01",
		"Pack=box_drop_xjz_002,1;zxjl_dianshu_005,2",
		"",
		"[434]//  三盟争霸三档银奖励（第21-100名）",
		"Title=title_smzb_prize_013",
		"Content=content_smzb_prize_013",
		"Pack=box_lzy_smzb_dzjl_yin_b,1",
		"",
		"[434]",
		"Title=dup",
		"",
		"[bad]",
		"Title=x",
	}, "\r\n"))
	c := LoadRoot(root)
	if c.Missing || c.Len() != 2 {
		t.Fatalf("Missing=%v Len=%d（root %s）", c.Missing, c.Len(), c.Root)
	}
	e, ok := c.Lookup(3)
	if !ok || e.Title != "xjz_sl_success" || len(e.Pack) != 2 || e.Pack[1] != (Pack{"zxjl_dianshu_005", 2}) {
		t.Fatalf("[3] = %+v", e)
	}
	if e, ok := c.Lookup(434); !ok || e.Title != "title_smzb_prize_013" || len(e.Pack) != 1 || e.Pack[0].Count != 1 {
		t.Fatalf("[434] = %+v", e)
	}
	if _, ok := c.Lookup(999); ok {
		t.Fatal("没有的号不该查到")
	}
	var nilCatalog *Catalog
	if _, ok := nilCatalog.Lookup(1); ok || nilCatalog.Len() != 0 {
		t.Fatal("nil 目录要安全")
	}
	if c := LoadRoot(filepath.Join(root, "nope")); !c.Missing || c.Len() != 0 {
		t.Fatal("表缺席该是空目录 + Missing")
	}
}
