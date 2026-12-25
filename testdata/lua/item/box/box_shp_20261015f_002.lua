-----------------------------------------
-- @ 脚本名称: item/box/box_shp_20261015f_002.lua
-- @ 脚本功能: 生活材料奖励包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：生活材料奖励包 / 打开后可以获得雪莲丹*1，有概率获得不绑定的月华锦，龙骨石，孔雀石，桑木，榆木。
-- 分支（随机取一）：
--   随机取一 → 随机取一：月华锦(buliao_1007)×1; 龙骨石(ore_1007)×1; 孔雀石(ore_1005)×1; 桑木(tre_1005)×1; 榆木(item_2108_dy_01)×1
-- 各支都发：雪莲丹(additem_0020)×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "additem_0020", 1 } },
    branches = {
        { when = "else",
          pick = { { "buliao_1007", 1 }, { "ore_1007", 1 }, { "ore_1005", 1 }, { "tre_1005", 1 }, { "item_2108_dy_01", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_shp_20261015f_002", item, target, RULE)
end
