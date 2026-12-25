-----------------------------------------
-- @ 脚本名称: item/box/box_shp_20261015f_001.lua
-- @ 脚本功能: 古谱进阶道具奖励包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：古谱进阶道具奖励包 / 打开后可以获得雪莲丹*1，有概率获得不绑定的噬魔散，女儿红，叫花鸡（奇遇），金银花。
-- 分支（随机取一）：
--   随机取一 → 随机取一：噬魔散(Item_qygp_tjq_000)×1; 女儿红(Item_qygp_lzs_000)×1; 叫花鸡（奇遇）(Item_qygp_dgb_000)×1; 金银花(Item_qygp_chz_000)×1
-- 各支都发：雪莲丹(additem_0020)×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "additem_0020", 1 } },
    branches = {
        { when = "else",
          pick = { { "Item_qygp_tjq_000", 1 }, { "Item_qygp_lzs_000", 1 }, { "Item_qygp_dgb_000", 1 }, { "Item_qygp_chz_000", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_shp_20261015f_001", item, target, RULE)
end
