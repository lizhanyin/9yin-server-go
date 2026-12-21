package fssoloworld

// itemwuji.go 武技书（script WuJiItem：book_wj_combo_<招式>_power，「武技书·X【武学名】」）：
// 右键学会这一招的武技变体 wuji_<招式>（技能目录里的替换技能），武技记进已学集合。
//
// 官服样本（资料\初始账号登陆-任务-入门.pcapng 8032 线 1522.2，金蛇刺·随行——开了门派武技包
// 之后连用三本）：读条 1500ms（功能包 118）→ m26 → State="" → 行解锁 →
//
//	View40 追加行 wuji_CS_tm_jsc03 → HasLearnExtSkill=1 → MaxLevel → CanUse=1 →
//	m141[技,"Skill"] → m1[2,9491,技] → 九阴志来历行 → m98 860 →
//	m435[6, 行, 位图]（只推武技号所在的那一行）→ m1[1,"wj04",招式键] → 扣件。
//
// 行到 m98 860 是学书的通用学会簇（itemuse.go applyItemUse），这里只补武技那两帧与存档。
// 样本里 MaxLevel 先 20 后落 5、变体行没穿着也推了 CanUse=1——本服按存档值只推 5，
// CanUse 等穿上武技再推（skillrows.go 既有口径）。
//
// 门槛：物品行 UseCondition（28594＝唐门弟子 / 下山 / 易容…）照 itemUseGate；相匹配的招式
// 没学 → wj08；这个武技已学 → wj01（两条是客户端文案，样本里没出现过拒收）。

import (
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const (
	wuJiBookPrefix  = "book_wj_combo_"
	wuJiBookSuffix  = "_power"
	wuJiBookCap     = 5 // 武技书的生效上限（样本 MaxLevel 末值）
	tipsWuJiLearned = "wj04"
	tipsWuJiKnown   = "wj01"
	tipsWuJiNoSkill = "wj08"
)

// planWuJiBookUse 武技书：学会招式的武技变体。招式＝物品号去掉 book_wj_combo_ 与 _power
// （大小写照物品号，与技能目录同形）；目录里没有这个变体时这本不受理。
func planWuJiBookUse(s *Server, pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	if pass, desc := s.itemUseGate(pl, def); !pass {
		return itemUsePlan{deny: desc}, false
	}
	catalog := s.skillCatalog()
	key := strings.TrimSuffix(def.ID(), wuJiBookSuffix)
	if catalog == nil || len(key) <= len(wuJiBookPrefix) || !strings.EqualFold(key[:len(wuJiBookPrefix)], wuJiBookPrefix) {
		return itemUsePlan{}, false
	}
	move := key[len(wuJiBookPrefix):]
	base, err := catalog.Definition(move, 1)
	if err != nil {
		return itemUsePlan{}, false
	}
	variant, err := catalog.Definition("wuji_"+move, 1)
	if err != nil {
		return itemUsePlan{}, false
	}
	if skillIndexOf(&pl.roleState, base.ID) < 0 {
		return itemUsePlan{deny: tipsWuJiNoSkill}, false
	}
	if id, ok := s.wujiCatalog().WuJiOfVariant(variant.ID); ok && pl.roleState.WuJiLearned(id) {
		return itemUsePlan{deny: tipsWuJiKnown}, false
	}
	return itemUsePlan{
		learn: []rolestate.StarterSkill{{
			ConfigID: variant.ID, StaticData: variant.StaticData, ItemType: variant.ItemType,
			Level: 1, MaxLevel: wuJiBookCap, PauseTime: float64(variant.PauseTimeMS),
		}},
		wuji: strings.TrimPrefix(def.ID(), "book_"), // wj_combo_<招式>_power
	}, true
}

// applyWuJiBookLearned 武技书落定的尾段：武技记进已学集合（先落默认学会清单——
// wujiEnsureLearned 只在集合为空时补，先追加就把默认清单挤掉了）→ HasLearnExtSkill →
// 435/6 这一行 → m1 wj04。
func (s *Server) applyWuJiBookLearned(pl *Player, variant, key string, b *frameBuilder) {
	st := &pl.roleState
	c := s.wujiCatalog()
	s.wujiEnsureLearned(st, c)
	b.prop("HasLearnExtSkill", entergen.ByteValue(1))
	id, ok := c.WuJiOfVariant(variant)
	if !ok {
		s.trace("item use: 武技书 %s 的变体 %s 不在武技表里，只学技能行 client=%d", key, variant, pl.Conn1)
		return
	}
	st.WuJi.Learned = append(st.WuJi.Learned, id)
	row, bits := (id-1)/32, int32(0)
	for _, learned := range st.WuJi.Learned {
		if (learned-1)/32 == row {
			bits |= 1 << uint((learned-1)%32)
		}
	}
	b.custom(serverWuJiMsg, entergen.CustomInt(wujiMsgLearn), entergen.CustomInt(row), entergen.CustomInt(bits))
	b.custom(1, entergen.CustomInt(1), entergen.CustomString(tipsWuJiLearned), entergen.CustomString(key))
}
