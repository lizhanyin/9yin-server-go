-----------------------------------------
-- @ 脚本名称: item/box/box_shp_20261015b_010.lua
-- @ 脚本功能: 驻地收益天阊10级奖励（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：帮会驻地奖励 / 根据九阴志有概率获得绝地马哨、玄玉粉、禁地内功残卷、古谱残卷、打造台。
-- 分支（随机取一）：
--   随机取一 → 随机取一：玄玉粉(equip_tihuan_601)×1; 禁地内功残卷(item_ngw_ngcj_tips)×1; 感恩礼袋打造台奖励（打造台）(ganenlidai_box_007)×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "equip_tihuan_601", 1 }, { "item_ngw_ngcj_tips", 1 }, { "ganenlidai_box_007", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_shp_20261015b_010", item, target, RULE)
end
