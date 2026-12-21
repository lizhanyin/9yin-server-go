package config

import (
	"os"
	"testing"
)

// TestParseObjectLenient 黑金客户端的宽松写法：引号里没转义的 < > &（rule/condition*.xml）。
func TestParseObjectLenient(t *testing.T) {
	raw := []byte("<Object>\r\n" +
		`  <Property ID = "4" Type = "1" Name = "HPRatio" Para1 = "<>" min = "0" max = "100" Desc = "hpratio<100% &lt; A&amp;copyB" />` + "\n" +
		"  <!-- <Property ID = \"9\" /> 注释里的示例不算 -->\n" +
		"</Object>\n")
	if _, err := ParseObject(raw); err == nil {
		t.Fatal("标准解析不该收下没转义的 <>")
	}
	doc, err := ParseObjectLenient(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Rows) != 1 {
		t.Fatalf("行数 %d：%v", len(doc.Rows), doc.Rows)
	}
	// 五个预定义实体照常还原（只还原一层：&amp;copyB 是 &copyB，不是 ©B）；裸写的 < 原样收。
	if row := doc.Rows[0]; row["ID"] != "4" || row["Para1"] != "<>" || row["Desc"] != "hpratio<100% < A&copyB" || row["max"] != "100" {
		t.Fatalf("读错：%v", row)
	}
	if _, err := ParseObjectLenient([]byte(`<Object><Property ID="8" Para1='==' min="1"/></Object>`)); err == nil {
		t.Fatal("值不用双引号要报错")
	}
	if _, err := ParseObjectLenient([]byte(`<Object><Property ID="8" Para1="==/></Object>`)); err == nil {
		t.Fatal("引号没闭合要报错")
	}

	// 官服原档：标准解析读不动，宽松读得全（本服加的 900001 也在里面）。
	path := "../../testdata/ini/rule/condition.xml"
	if _, err := LoadObjectFile(path); err == nil {
		t.Fatalf("%s 不是合法 XML，标准解析不该过得去", path)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err = ParseObjectLenient(raw)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	byID := map[string]Row{}
	for _, row := range doc.Rows {
		byID[row["ID"]] = row
	}
	if len(doc.Rows) < 134 || byID["2"]["Para1"] != "<>" || byID["2"]["Desc"] != "desc_condition_2" || byID["900001"]["Para1"] != "==" {
		t.Fatalf("%s 读错：%d 行，2 号 %v，900001 号 %v", path, len(doc.Rows), byID["2"], byID["900001"])
	}
	// 公式表只剩注释：空表读得动。
	if doc, err := LoadObjectFile("../../testdata/ini/rule/condition_formula.xml"); err != nil || len(doc.Rows) != 0 {
		t.Fatalf("condition_formula.xml：%d 行，%v", len(doc.Rows), err)
	}
}

// TestParseObjectLenientTruncated 宽松只松引号里的字符：写断的文件照样报错（rule 包拿它当解不动）。
func TestParseObjectLenientTruncated(t *testing.T) {
	for _, raw := range []string{
		`<Object><Property ID="A" Value="1">`,  // 行没写完
		`<Object><Property ID="A" Value="1"/>`, // 行写完、根没闭合
		"<Object>\r\n",                         // 只有根的开头
	} {
		if _, err := ParseObjectLenient([]byte(raw)); err == nil {
			t.Fatalf("写断的文件 %q 要报错", raw)
		}
	}
	if doc, err := ParseObjectLenient([]byte("<Object>\r\n</Object>")); err != nil || len(doc.Rows) != 0 {
		t.Fatalf("空表：%d 行，%v", len(doc.Rows), err)
	}
}
