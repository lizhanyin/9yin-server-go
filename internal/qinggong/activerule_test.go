package qinggong

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// activerule_test.go qgactiverule.ini → 运行内功的生效心法规则（ActiveRule）与技能行的 EndBuff。

func TestActiveRule(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "share", "skill", "qinggong", "qgactiverule.ini")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[ng_sl_001]\nr=QG_SL_002\nr=QG_JH_04_001\n\n[NG_JH_201]\nr=QG_JH_04_001\nr=QG_JH_03_001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rule, err := loadActiveRules(root)
	if err != nil || !rule.Loaded() {
		t.Fatalf("装载: %v loaded=%t", err, rule.Loaded())
	}
	for _, c := range []struct {
		neigong, skill string
		supports       bool
		unrestricted   bool
	}{
		{"NG_SL_001", "QG_SL_002", true, false}, // 节名不分大小写；只在一节＝门派心法
		{"ng_sl_001", "QG_JH_04_001", true, true},
		{"ng_jh_201", "QG_SL_002", false, false},
		{"ng_jh_201", "QG_JH_03_001", true, false},
		{"ng_wd_001", "QG_JH_04_001", false, true}, // 没有这一节：不点名，但仍是不限内功的
	} {
		if rule.Supports(c.neigong, c.skill) != c.supports || rule.Unrestricted(c.skill) != c.unrestricted {
			t.Errorf("(%s, %s): supports=%t unrestricted=%t，要 %t / %t", c.neigong, c.skill,
				rule.Supports(c.neigong, c.skill), rule.Unrestricted(c.skill), c.supports, c.unrestricted)
		}
	}
	if !rule.Listed("QG_SL_002") || rule.Listed("QG_EM_001") {
		t.Error("Listed 应是任何一节点过的")
	}
	// 文件缺席：空规则；nil 规则同样安全。
	empty, err := loadActiveRules(t.TempDir())
	if err != nil || empty.Loaded() || empty.Supports("ng_sl_001", "QG_SL_002") || empty.Listed("QG_SL_002") || empty.Unrestricted("x") {
		t.Errorf("空规则: %v loaded=%t", err, empty.Loaded())
	}
	var missing *ActiveRule
	if missing.Loaded() || missing.Supports("x", "y") || missing.Unrestricted("y") || missing.Listed("y") {
		t.Error("nil 规则应全假")
	}
}

func TestLoadAllEndBuff(t *testing.T) {
	root := writeTree(t, false)
	// 样例静态表没有 EndBuff：给 [4001] 补一行再装（树里的文件是 GB18030）。
	path := filepath.Join(root, "share", "skill", "qinggong", "qgskillstatic.ini")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(text, []byte("QingGongType=4")) {
		t.Fatal("样例静态表应有 [4001] QingGongType=4")
	}
	text = bytes.Replace(text, []byte("QingGongType=4"), []byte("QingGongType=4\nEndBuff=buf_qg_wd_001"), 1)
	encoded, err := simplifiedchinese.GB18030.NewEncoder().Bytes(text)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	set, err := LoadAll(root)
	if err != nil {
		t.Fatal(err)
	}
	if skill, ok := set.Skill("QG_JH_04_001"); !ok || skill.EndBuff != "buf_qg_wd_001" {
		t.Errorf("QG_JH_04_001.EndBuff = %q（在目录=%t），要 buf_qg_wd_001", skill.EndBuff, ok)
	}
	if skill, _ := set.Skill("QG_JH_gjskill_001"); skill.EndBuff != "" {
		t.Errorf("没写 EndBuff 的应是空串，得 %q", skill.EndBuff)
	}
	if !set.Rule.Loaded() || !set.Rule.Supports("NG_SHAOLIN", "QG_JH_04_001") || !set.Rule.Unrestricted("QG_JH_04_001") {
		t.Errorf("LoadAll 应带出规则: %+v", set.Rule)
	}
}
