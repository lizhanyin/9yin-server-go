package qinggong

// set.go 组装入口：qgdefine 动作目录 + QGSkill 三层目录 + 客户端页索引 +
// 大轻功套路映射一次装齐。收录面：
//
//	有页索引（ini/ui/wuxue/qinggong_type.ini）→ RestrictToIndex 按页序只留
//	  索引收录的技能（高阶页 6 项：没有 gj_005 / gj_007、门派前缀整批排除）；
//	无页索引（部署根常态）→ 剔门派前缀（QG_SL_/QG_WD_/…）后只留
//	  QingGongName == qinggong_gaojie 或出现在 qgactiverule.ini 行里的技能，
//	  按文件序。

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// SectPrefixes 门派轻功前缀（页索引缺席时的整批排除面）。
var SectPrefixes = []string{"QG_SL_", "QG_WD_", "QG_EM_", "QG_GB_", "QG_JZ_", "QG_TM_", "QG_JL_", "QG_JY_"}

// Set 一棵数据根的大轻功目录全家。
type Set struct {
	Actions *Catalog      // qgdefine.ini（必需）
	Skills  *SkillCatalog // 三层联查（必需）
	Index   *Index        // 客户端页索引（可 nil＝缺席）
	Rush    *RushTable    // gj_qg_skill.ini（可 nil＝缺席）
	Rule    *ActiveRule   // qgactiverule.ini（文件缺席＝空规则，Loaded 假）
	root    string
}

// LoadAll 组装入口。Actions / Skills 缺席报错；Index / Rush 缺席容忍。
func LoadAll(root string) (*Set, error) {
	actions, err := Load(root)
	if err != nil {
		return nil, err
	}
	skills, err := LoadSkills(root)
	if err != nil {
		return nil, err
	}
	index, err := LoadIndex(root)
	if err != nil {
		return nil, err
	}
	rush, err := LoadRushTable(root)
	if err != nil {
		rush = nil // 缺席容忍：套路映射回落 typ1
	}
	rules, err := loadActiveRules(root)
	if err != nil {
		return nil, err
	}
	if index != nil {
		skills.RestrictToIndex(index)
	} else {
		skills.ExcludePrefixes(SectPrefixes)
		keep := func(skill Skill) bool {
			if skill.QingGongName == HighCategoryID {
				return true
			}
			return rules.Listed(skill.ID)
		}
		skills.filter(keep)
	}
	return &Set{Actions: actions, Skills: skills, Index: index, Rush: rush, Rule: rules, root: root}, nil
}

// Source 数据根。
func (s *Set) Source() string {
	if s == nil {
		return ""
	}
	return s.root
}

// Skill 已学实例的技能行（目录里没有 → ok=false，调用方按旧行形处理）。
func (s *Set) Skill(id string) (Skill, bool) {
	if s == nil {
		return Skill{}, false
	}
	return s.Skills.Lookup(id)
}

// SkillLevelOf 已学实例的当前层（存档没记层的取目录初始层；目录里没有
// 该实例 → 0）。
func (s *Set) SkillLevelOf(id string, saved int32) int32 {
	skill, ok := s.Skill(id)
	if !ok {
		return 0
	}
	return skill.LevelOf(saved)
}

// RushSkillOf 已激活大轻功的冲刺技能名（套路映射缺席回落 typ1）。
func (s *Set) RushSkillOf(active string, seg int) string {
	if s == nil || s.Rush == nil {
		return RushSkillName(seg, 1)
	}
	return s.Rush.RushSkill(active, seg)
}

// TypOf 已激活大轻功的套路号。
func (s *Set) TypOf(id string) (int, bool) {
	if s == nil {
		return 0, false
	}
	return s.Rush.TypOf(id)
}

// ActiveRule qgactiverule.ini：[内功 ConfigID] 节的 r 行＝运行这门内功时生效的轻功心法
// （门派内功的节点本门心法＋江湖五项；江湖 / 世家等其余内功只点江湖五项）。
type ActiveRule struct {
	sections     map[string]map[string]bool // 内功（小写）→ 点名的心法
	listed       map[string]bool            // 任何一节点过
	unrestricted map[string]bool            // 每一节都点的＝不限内功
}

// Loaded 规则表在场。
func (r *ActiveRule) Loaded() bool { return r != nil && len(r.sections) > 0 }

// Supports 运行内功那一节点了这门心法的名（含不限内功的）。
func (r *ActiveRule) Supports(neigong, skill string) bool {
	if r == nil {
		return false
	}
	return r.sections[strings.ToLower(strings.TrimSpace(neigong))][skill]
}

// Unrestricted 不限内功的心法（每一节都点）。
func (r *ActiveRule) Unrestricted(skill string) bool { return r != nil && r.unrestricted[skill] }

// Listed qgactiverule.ini 里出现过（页索引缺席时的收录面）。
func (r *ActiveRule) Listed(skill string) bool { return r != nil && r.listed[skill] }

// loadActiveRules 读 qgactiverule.ini（[ng_*] 节的 r 行：`r=QG_EM_001`）。文件缺席给空规则。
func loadActiveRules(root string) (*ActiveRule, error) {
	rule := &ActiveRule{sections: map[string]map[string]bool{}, listed: map[string]bool{}}
	data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "skill", "qinggong", "qgactiverule.ini"))
	if err != nil {
		return rule, nil
	}
	err = fskit.ParseItems(data, func(section, key, value string) error {
		if !strings.EqualFold(strings.TrimSpace(key), "r") {
			return nil
		}
		name := strings.ToLower(strings.TrimSpace(section))
		if rule.sections[name] == nil {
			rule.sections[name] = map[string]bool{}
		}
		for _, field := range strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\t'
		}) {
			if id := strings.TrimSpace(field); id != "" {
				rule.sections[name][id] = true
				rule.listed[id] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("qinggong: qgactiverule.ini: %w", err)
	}
	for _, skills := range rule.sections { // 不限内功＝每一节都点的
		if rule.unrestricted == nil {
			rule.unrestricted = map[string]bool{}
			for id := range skills {
				rule.unrestricted[id] = true
			}
			continue
		}
		for id := range rule.unrestricted {
			if !skills[id] {
				delete(rule.unrestricted, id)
			}
		}
	}
	return rule, nil
}

// filter 按谓词过滤目录（保持页序 / 文件序）。
func (c *SkillCatalog) filter(keep func(Skill) bool) {
	if c == nil {
		return
	}
	order := make([]string, 0, len(c.order))
	for _, id := range c.order {
		if skill, ok := c.byID[id]; ok && keep(skill) {
			order = append(order, id)
		} else {
			delete(c.byID, id)
		}
	}
	c.order = order
}
