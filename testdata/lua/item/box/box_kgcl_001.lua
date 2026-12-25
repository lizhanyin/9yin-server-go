-----------------------------------------
-- @ 脚本名称: item/box/box_kgcl_001.lua
-- @ 脚本功能: 开光材料礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开可获得开光材料。 / 江湖名俊玩家可开出非绑定道具 / 右击使用
-- 分支（随机取一）：
--   随机取一 → 随机取一：杀生石(ronghe_50002)×1; 一元石(ronghe_20002)×1; 雪蕴绸(ronghe_30002)×1; 施毒石(ronghe_50003)×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "ronghe_50002", 1 }, { "ronghe_20002", 1 }, { "ronghe_30002", 1 }, { "ronghe_50003", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_kgcl_001", item, target, RULE)
end
