-----------------------------------------
-- @ 脚本名称: item/box/box_20220401_mpwjb_fc_001.lua
-- @ 脚本功能: 门派武技包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用 / 打开可按照自身门派获得门派武技书 / 需要加入宗派后方可使用 / 装有丰厚道具的礼包
-- 分支（school）：
--   少林 → 武技书·翻天劈地【太祖长拳】(book_wj_combo_CS_sl_djgq02_power)×1; 武技书·进步冲捶【太祖长拳】(book_wj_combo_CS_sl_djgq03_power)×1; 武技书·虚步断肘【太祖长拳】(book_wj_combo_CS_sl_djgq04_power)×1; 武技书·登云【捻花功】(book_wj_combo_CS_slzp_lzs03_power)×1; 武技书·抱虚【捻花功】(book_wj_combo_CS_slzp_lzs05_power)×1; 武技书·擒空【捻花功】(book_wj_combo_CS_slzp_lzs06_power)×1
--   武当 → 武技书·浊泾清渭【清风剑法】(book_wj_combo_CS_wd_qfjf02_power)×1; 武技书·风清弊绝【清风剑法】(book_wj_combo_CS_wd_qfjf04_power)×1; 武技书·激浊扬清【清风剑法】(book_wj_combo_CS_wd_qfjf06_power)×1; 武技书·野马分鬃【太极拳】(book_wj_combo_CS_wdzp_tjq02_power)×1; 武技书·蛟龙出海【太极拳】(book_wj_combo_CS_wdzp_tjq06_power)×1; 武技书·开太极【太极拳】(book_wj_combo_CS_wdzp_tjq08_power)×1
--   峨眉 → 武技书·拨云见日【云霞刺】(book_wj_combo_CS_em_yxc02_power)×1; 武技书·云淡风轻【云霞刺】(book_wj_combo_CS_em_yxc03_power)×1; 武技书·悬丝断脉【云霞刺】(book_wj_combo_CS_em_yxc06_power)×1; 武技书·宛转蛾眉【谪仙剑法】(book_wj_combo_CS_em_ynjf01_power)×1; 武技书·矫若惊龙【谪仙剑法】(book_wj_combo_CS_em_ynjf04_power)×1; 武技书·身轻如燕【谪仙剑法】(book_wj_combo_CS_em_ynjf07_power)×1
--   丐帮 → 武技书·遍地开花【莲花掌】(book_wj_combo_CS_gb_lhz03_power)×1; 武技书·接天碧莲【莲花掌】(book_wj_combo_CS_gb_lhz07_power)×1; 武技书·引莲入水【莲花掌】(book_wj_combo_CS_gb_lhz08_power)×1; 武技书·卖狗悬羊【打狗八绝】(book_wj_combo_CS_gbzp_dgbf02_power)×1; 武技书·犬嘴拔牙【打狗八绝】(book_wj_combo_CS_gbzp_dgbf07_power)×1; 武技书·关门打狗【打狗八绝】(book_wj_combo_CS_gbzp_dgbf08_power)×1
--   唐门 → 武技书·随行【金蛇刺】(book_wj_combo_CS_tm_jsc03_power)×1; 武技书·甩尾【金蛇刺】(book_wj_combo_CS_tm_jsc04_power)×1; 武技书·吞鲸【金蛇刺】(book_wj_combo_CS_tm_jsc06_power)×1; 武技书·无常抖索【阎王帖】(book_wj_combo_CS_tm_ywt03_power)×1; 武技书·煞神当道【阎王帖】(book_wj_combo_CS_tm_ywt04_power)×1; 武技书·孟婆灌汤【阎王帖】(book_wj_combo_CS_tm_ywt05_power)×1; 武技书·冤魂缠足【阎王帖】(book_wj_combo_CS_tm_ywt06_power)×1; 武技书·阎王掷笔【阎王帖】(book_wj_combo_CS_tm_ywt07_power)×1
--   君子堂 → 武技书·落尘啸【落英飞花剑】(book_wj_combo_CS_jz_lyfh04_power)×1; 武技书·落英飞花【落英飞花剑】(book_wj_combo_CS_jz_lyfh05_power)×1; 武技书·风花雪月【落英飞花剑】(book_wj_combo_CS_jz_lyfh07_power)×1; 武技书·玉影风声【洞天箫法】(book_wj_combo_CS_jz_yxjf03_power)×1; 武技书·袅袅余音【洞天箫法】(book_wj_combo_CS_jz_yxjf04_power)×1; 武技书·倒映清波【洞天箫法】(book_wj_combo_CS_jz_yxjf06_power)×1; 武技书·凤凰来仪【洞天箫法】(book_wj_combo_CS_jz_yxjf07_power)×1
--   锦衣卫 → 武技书·斩草除根【血杀刀法】(book_wj_combo_CS_jy_xsd02_power)×1; 武技书·刀光血影【血杀刀法】(book_wj_combo_CS_jy_xsd03_power)×1; 武技书·片甲不留【血杀刀法】(book_wj_combo_CS_jy_xsd07_power)×1
--   极乐谷 → 武技书·力劈华山【追风刀】(book_wj_combo_CS_jl_zfd01_power)×1; 武技书·快刀乱麻【追风刀】(book_wj_combo_CS_jl_zfd02_power)×1; 武技书·剑出封喉【追命十三剑】(book_wj_combo_CS_jl_dmssj01_power)×1; 武技书·退步返燕【追命十三剑】(book_wj_combo_CS_jl_dmssj07_power)×1; 武技书·弑神灭佛【追命十三剑】(book_wj_combo_CS_jl_dmssj09_power)×1
require("item/box/box_runtime")

local RULE = {
    on = "school",
    branches = {
        { when = { prop = "School", eq = "school_shaolin" },
          grants = { { "book_wj_combo_CS_sl_djgq02_power", 1 }, { "book_wj_combo_CS_sl_djgq03_power", 1 }, { "book_wj_combo_CS_sl_djgq04_power", 1 }, { "book_wj_combo_CS_slzp_lzs03_power", 1 }, { "book_wj_combo_CS_slzp_lzs05_power", 1 }, { "book_wj_combo_CS_slzp_lzs06_power", 1 } },
        },
        { when = { prop = "School", eq = "school_wudang" },
          grants = { { "book_wj_combo_CS_wd_qfjf02_power", 1 }, { "book_wj_combo_CS_wd_qfjf04_power", 1 }, { "book_wj_combo_CS_wd_qfjf06_power", 1 }, { "book_wj_combo_CS_wdzp_tjq02_power", 1 }, { "book_wj_combo_CS_wdzp_tjq06_power", 1 }, { "book_wj_combo_CS_wdzp_tjq08_power", 1 } },
        },
        { when = { prop = "School", eq = "school_emei" },
          grants = { { "book_wj_combo_CS_em_yxc02_power", 1 }, { "book_wj_combo_CS_em_yxc03_power", 1 }, { "book_wj_combo_CS_em_yxc06_power", 1 }, { "book_wj_combo_CS_em_ynjf01_power", 1 }, { "book_wj_combo_CS_em_ynjf04_power", 1 }, { "book_wj_combo_CS_em_ynjf07_power", 1 } },
        },
        { when = { prop = "School", eq = "school_gaibang" },
          grants = { { "book_wj_combo_CS_gb_lhz03_power", 1 }, { "book_wj_combo_CS_gb_lhz07_power", 1 }, { "book_wj_combo_CS_gb_lhz08_power", 1 }, { "book_wj_combo_CS_gbzp_dgbf02_power", 1 }, { "book_wj_combo_CS_gbzp_dgbf07_power", 1 }, { "book_wj_combo_CS_gbzp_dgbf08_power", 1 } },
        },
        { when = { prop = "School", eq = "school_tangmen" },
          grants = { { "book_wj_combo_CS_tm_jsc03_power", 1 }, { "book_wj_combo_CS_tm_jsc04_power", 1 }, { "book_wj_combo_CS_tm_jsc06_power", 1 }, { "book_wj_combo_CS_tm_ywt03_power", 1 }, { "book_wj_combo_CS_tm_ywt04_power", 1 }, { "book_wj_combo_CS_tm_ywt05_power", 1 }, { "book_wj_combo_CS_tm_ywt06_power", 1 }, { "book_wj_combo_CS_tm_ywt07_power", 1 } },
        },
        { when = { prop = "School", eq = "school_junzitang" },
          grants = { { "book_wj_combo_CS_jz_lyfh04_power", 1 }, { "book_wj_combo_CS_jz_lyfh05_power", 1 }, { "book_wj_combo_CS_jz_lyfh07_power", 1 }, { "book_wj_combo_CS_jz_yxjf03_power", 1 }, { "book_wj_combo_CS_jz_yxjf04_power", 1 }, { "book_wj_combo_CS_jz_yxjf06_power", 1 }, { "book_wj_combo_CS_jz_yxjf07_power", 1 } },
        },
        { when = { prop = "School", eq = "school_jinyiwei" },
          grants = { { "book_wj_combo_CS_jy_xsd02_power", 1 }, { "book_wj_combo_CS_jy_xsd03_power", 1 }, { "book_wj_combo_CS_jy_xsd07_power", 1 } },
        },
        { when = { prop = "School", eq = "school_jilegu" },
          grants = { { "book_wj_combo_CS_jl_zfd01_power", 1 }, { "book_wj_combo_CS_jl_zfd02_power", 1 }, { "book_wj_combo_CS_jl_dmssj01_power", 1 }, { "book_wj_combo_CS_jl_dmssj07_power", 1 }, { "book_wj_combo_CS_jl_dmssj09_power", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20220401_mpwjb_fc_001", item, target, RULE)
end
