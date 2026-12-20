#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""事件触发表（Buff_Trigger.xml）里关着的行 → 「没做与待裁决」清单（Markdown）。

按关行原因分节，每节按来源分表：
  内功的行    | 内功名 | buff名称(id) | 描述 |
  招式的行    | 套路 | 招式 | buff(id) | 描述 |
  两边都归不上的（批注图解 / 药品 / 阵法 / 装备 / 副本 / 怪物…）
             | 来源 | buff名称(id) | 描述 |
名字取官方文本表（string_buff_desc / string_skill_desc）；内功名、套路名取 extract_skill_text.py 生成的
参考册（docs/reference/武学与内功机制）。同一行在几档上文本相同的合成一行，描述前带〔N–M 档〕。

用法：
  python tools/skilltext/bufftrigger_pending_doc.py [--client <客户端资源根>]
      [--product <Buff_Trigger.xml>] [--reference <参考册目录>] [--out <输出 md>]
"""
import argparse
import glob
import html
import io
import os
import re
import sys
from collections import OrderedDict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from idres import load_idres, clean  # noqa: E402

REPO = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", ".."))
DEFAULT_CLIENT = r"F:\Game\Online\9yin\九阴资源\resources"
DEFAULT_OUT = os.path.join(REPO, "docs", "combat", "内功与招式事件触发_没做与待裁决清单.md")

# 关行原因的头一段 → 第三节的类（按这个次序列）。
CATEGORIES = [
    ("几率没给数值", "几率没给数值（极低概率那一档没配 / 几处写的数不一样）"),
    ("几率档配置表里没有这一档", "几率档配置表里没有这一档（极低概率）"),
    ("吸收伤害（盾）", "盾（吸收伤害）"),
    ("挂哪个状态定不了", "挂哪个状态定不了"),
    ("带条件：", "表达不了的条件"),
    ("效果定不了", "效果定不了"),
    ("清除 / 解除状态", "清除状态"),
    ("计次", "计次（「N次后」）"),
    ("说的是目标", "说的是目标（身上状态）的行为"),
    ("带消耗", "带消耗（扣血 / 耗内力 / 扣层数）"),
    ("直接控制", "直接控制（没点名的状态可挂）"),
    ("反弹 / 反击", "反弹 / 反击伤害"),
    ("周期效果", "周期效果（由状态带）"),
    ("「一段时间里没再", "延时条件（「一段时间里没再…才触发」）"),
    ("给对手方回复", "给对手方回复"),
    ("按倍数", "按倍数 / 按伤害比例的回复"),
    ("状态没有时长", "挂不上的状态（没有时长、也不叠层）"),
]
UNRESOLVED = "点名的状态对不上（族里重名 / 全表重名 / 只有载体自己）"

# 「其他来源」按 ID 前缀分组；只给查得实的写中文，其余照前缀原样列。
FAMILY = {"pz": "图解 / 批注", "yp": "药品", "zhenfa": "阵法", "eqp": "装备", "ng": "内功（没归到具体内功）",
          "npc": "NPC", "boss": "Boss", "test": "测试", "task": "任务", "item": "物品", "itm": "物品"}

PROP = re.compile(r"<Property ([^>]*)/>")
ATTR = re.compile(r'(\w+)="([^"]*)"')

# 第一节：招式的同名状态行还关着的，按原因（Why 冒号后的那一段）怎么开。
SAME_FIX = {
    "不用开——落在自己身上那一拍由引擎挂同名 buff": "引擎在判定帧挂（selfland.go，官服帧序 3036.350）；触发表再出一次是重复挂（2026-12-19 审查撤回了生成器「出招即挂自身」那一批行）",
    "不对号——同名 buff 不是招式直接给的那一个": "引擎的自身落点也不挂它（`skilldata` 的跳过表，2026-12-19 把 459 招按状态说明逐招核过）：是给敌人的负面（冤魂缠足、箫史乘龙(神速)、势如破竹、武技潜踪蹑迹）、是标记 / 场（落疏雨的根是「最近一次施展过的招式为【】」60 秒标记，敬思的根是 10 秒的场）、是有条件才给的（武技镇魔）——要开得换成描述里的那一个状态（落疏雨 `_01`、敬思 `_1`），给敌人的等引擎有按范围挂的通路",
    "非伤害技，没有命中事件可挂": "不在「落在自己身上」那一类的非伤害技：无条件的自身增益已按「出招即挂自身」开了（2026-12-19）；还关着的这一行是负面状态或带条件的增益——逐行读清给谁后在订正表同键写一行",
    "非伤害技要选目标": "v1.13（2026-12-20）逐行读过 5 招进了生成器的裁决表（aimRuling：通经活络 / 护花郎给选中的那一个人 aimed，易容 / 饮恨吞声 / 兼济天下 11–12 档给自己）；其余的逐行读清状态是给选中的那个人还是给自己，裁进裁决表或在这里同键写一行",
    "非伤害技没名没说明": "招式描述没点到它、状态自己也没说明、也没写多久——等有凭据（官服帧 / 状态号对清）再开",
    "不是玩家武学": "阵法 / 副本 / NPC 的技能族，逐个核了对象再放开",
    "族里的后续状态，描述里没点名、也没写它的效果——是哪一招、哪一拍挂的说不准": "描述点了名、或写了它效果的已开；其余等弄清是哪一拍挂的",
    "后续状态与根同名同性质、或与别的成员描述相同——同一个状态的分档 / 分段，不是另一种效果": "不用开——招式挂的是根那一档",
    "描述写了几率没给数值": "v1.13 起按 Buff_Trigger_Chance.xml 的档取（有概率 10 / 大概率 50 / 极大概率 70，用户 2026-12-20 定的起步值）——这类行已开；官服数值查到后改配置表那一行、重跑生成器",
    "描述写了几率没给数值（极低概率——几率档配置表里没有这一档）": "「极低概率」没有起步值：往 Buff_Trigger_Chance.xml 加一行 `<Property Grade=\"极低概率\" Chance=\"…\"/>` 重跑生成器就开（数值要用户定）",
    "破防": "引擎已能判破防（`broke`；2026-12-20 用户裁决：破防＝虚招破招架——虚招命中举架的人，那一击不按招架算、伤害照实际算，之后不能格挡；技能描述里的「破防成功」都指它）——「击破 / 打破招架、破防成功」写法的、虚招里光写「击破」的、虚招里「妄图招架之敌」的都开了；实招里光写「击破」而说的不是招架的还要人读一句；命中控制层同样写法的 117 行另见那一层（受控行还没有可判的条件列）",
    "要带着的状态本服没有开着的行挂它——条件永远不成立": "先把挂这个状态的那一拍找出来做上（本服现在没有一行挂它）——挂它的行开了，下次生成本行跟着开",
    "状态的名字就是控制 / 负面": "要人裁给谁：招式把名字就是控制的状态写给自己——是笔误（该给目标）还是真给自己；裁好在订正表同键写行",
    "几处几率写的数不一样": "等官服数值",
    "招式描述缺席，条件没法核": "文本表里补了描述再重跑生成器",
    "全文只写了给对方，状态又是自身、自己又没写效果——给谁两可": "状态自己只写了名字（一弹指顷、破军这类），招式描述的对象词与它的负面 / 增益相反——要人裁",
    "全文只写了给自身，状态又是对方、自己又没写效果——给谁两可": "状态自己只写了名字，招式描述的对象词与它的负面 / 增益相反——要人裁",
    "没点名，招架 / 几率写的是对对方那一份的——这一份带不带没写": "没点名的状态带着招架 / 几率开着，条件全写在对目标那一份的小句里——要人裁这一份带不带",
    "没点名，招架 / 几率写的是对自身那一份的——这一份带不带没写": "没点名的状态带着招架 / 几率开着，条件全写在给自身那一份的小句里——要人裁这一份带不带",
    "给的是己方": "v1.13 起开了（allies:R / mates:R / aimed，设计书 §十七）；还留着的看具体原因",
    "给的是周围的队友——范围写不出多少米（描述没写、招式形状也不是圆）": "描述补上半径、或裁决一个缺省半径后在订正表同键写一行（Target=\"allies:R\"）",
    "给的是选定点范围内的队友——引擎只有以自己为圆心的挂法": "等引擎有以选定点为圆心的挂法（点地技：命中区在选定的那一点）",
    "给的是范围内 / 阵法 / 琴影响的敌对目标，不是被这一击打到的——引擎没有按范围挂的通路":
        "等引擎有按范围挂的通路（出招时给烟雾 / 屏障 / 风区 / 陷阱 / 阵里的敌对目标各挂一份）；阵的载体要不要先挂在出招人身上，待裁决",
    "只给一个目标": "等引擎有只挑一个目标的挂法（第一个命中 / 进入的）",
}
HEADING = re.compile(r"^### (.+?) `([^`]+)`")
SKILL_HEADING = re.compile(r"^#### \d+ (.+?) `([^`]+)`")
OVERVIEW_ROW = re.compile(r"^\|\s*\d+\s*\|\s*.+?\|\s*`([^`]+)`")
STATE_ROW = re.compile(r"`((?:mind_)?buf_[^`]+)`")
SKILL_STATE = re.compile(r"^(buf|buff)_CS_")


def category(why):
    """关行原因 → (节, 第三节的类名)。头一段之外是附带原因，渲染时另起。"""
    head = why.split("；")[0].strip()
    if head.startswith("招式的同名状态"):
        return "same", ""
    if head.startswith(("附加伤害", "直接造成伤害", "伤害计算行")):
        return "dmg", ""
    for prefix, label in CATEGORIES:
        if head.startswith(prefix):
            return "other", label
    if re.search(r"重名|对不上|在族里对上几个|只对上载体自己", head):
        return "other", UNRESOLVED
    return "other", head


def family_of(carrier):
    """→ (前缀段, ID 里连 buf_ / buff_ 的前缀写法)。"""
    m = re.match(r"^(?:mind_)?((?:buf|buff)_)?([A-Za-z0-9]+)", carrier)
    if not m:
        return carrier.split("_")[0], carrier.split("_")[0] + "_"
    return m.group(2), (m.group(1) or "") + m.group(2) + "_"


def level_label(levels):
    """几档合成的一行：〔1–3 档〕；全等级行不标。"""
    if not levels or levels == [0]:
        return ""
    runs, start, prev = [], levels[0], levels[0]
    for n in levels[1:]:
        if n != prev + 1:
            runs.append((start, prev))
            start = n
        prev = n
    runs.append((start, prev))
    return "〔%s 档〕" % "、".join(str(a) if a == b else "%d–%d" % (a, b) for a, b in runs)


def one_line(s):
    """多行文本 → 表格单元格里的一行。"""
    return re.sub(r"\s*\n\s*", "／", s).replace("|", "\\|").strip()


def side_notes(why, section):
    """头一段之外、又不属于本节原因的段落（「带条件：…」「几率没给数值」这类附带原因）。"""
    keep = [p.strip() for p in why.split("；")[1:] if p.strip() and not (
        section == "dmg" and p.strip().startswith(("附加伤害", "直接造成伤害")))]
    return "（另：%s）" % "；".join(keep) if keep else ""


def read_rows(path, closed=True):
    """产物里的行（等级标记不算）。closed：只取关着的；否则全取（开着、带 Calc 的伤害动作行另成一表）。"""
    rows = []
    with io.open(path, encoding="utf-8") as f:
        # 整篇找：行可以折行写（订正表里的行属性多）；注释里的示例不算。
        text = re.sub(r"<!--.*?-->", "", f.read(), flags=re.S)
    for m in PROP.finditer(text):
        r = OrderedDict((k, html.unescape(v)) for k, v in ATTR.findall(m.group(1)))
        if r.get("Event") == "*" or closed and r.get("Enabled") == "1":
            continue
        rows.append(r)
    return rows


EVENT_CN = {"cast": "出招", "hit": "命中", "behit": "被打中", "parry": "招架住", "dodge": "闪避开"}
TARGET_CN = {"self": "挂自身", "victim": "挂对方", "attacker": "挂攻击者"}


def target_cn(target):
    """订正表里 Target 的中文：v1.8 / v1.13 的带半径的几种（allies:20 → 挂周围队友 20 米）。"""
    if target in TARGET_CN:
        return TARGET_CN[target]
    for prefix, cn in (("allies:", "挂周围队友（含自己）"), ("mates:", "挂队友（不含自己）"), ("enemies:", "挂范围内敌人")):
        if target.startswith(prefix):
            return cn + " " + target[len(prefix):] + " 米"
    return {"aimed": "挂选中的那一个人", "caster": "挂施加者"}.get(target, target)


def read_ruled(path):
    """订正表（Buff_Trigger_Override.xml）里的行：[(载体, 状态, 一句说明)]。读不到算空。"""
    if not os.path.exists(path):
        return []
    out = []
    for r in read_rows(path, closed=False):
        if (r.get("Enabled") or "1") == "0":  # 没写＝开（装载同此）
            note = "关：" + r.get("Why", "")
        else:
            note = "%s%s%s%s" % (EVENT_CN.get(r.get("Event"), r.get("Event")), target_cn(r.get("Target", "self")),
                                 "，条件 " + r["Cond"] if r.get("Cond") else "",
                                 "，叠层上限 " + r["Overlay"] if r.get("Overlay") else "")
        out.append((r["ID"], r.get("Add", ""), note))
    return out


def read_reference(refdir):
    """参考册 → 内功归属、套路归属。内功册：`###` 标题是内功名，节里表格行出现的状态键都归它；
    武学册：`###` 标题是套路名（带代码），总览行 / `####` 小节是招式键。"""
    owner, neigong_anchor, skill_taolu, taolu_code = {}, {}, {}, {}
    for path in sorted(glob.glob(os.path.join(refdir, "内功-*.md"))):
        name = None
        for line in io.open(path, encoding="utf-8"):
            if line.startswith("### "):
                m = HEADING.match(line)
                name = m.group(1).strip() if m else None
                if m:
                    neigong_anchor.setdefault(m.group(2).strip(), name)
                continue
            if name and line.startswith("|"):  # 这个内功节里表格行提到的状态键都归它
                for m in STATE_ROW.finditer(line):
                    owner.setdefault(m.group(1), name)
    for path in sorted(glob.glob(os.path.join(refdir, "武学-*.md"))):
        taolu = code = None
        for line in io.open(path, encoding="utf-8"):
            if line.startswith("### "):
                m = HEADING.match(line)
                taolu, code = (m.group(1).strip(), m.group(2).strip()) if m else (None, None)
                if m:
                    taolu_code.setdefault(code, taolu)
                continue
            m = SKILL_HEADING.match(line) or OVERVIEW_ROW.match(line)
            if m and taolu:  # 两组正则的末组都是招式键
                skill_taolu.setdefault(m.groups()[-1].strip(), (taolu, code))
    return owner, neigong_anchor, skill_taolu, taolu_code


def neigong_of(carrier, owner, neigong_anchor):
    """状态键 → 内功名：节里归到的内功优先；再按前缀找内功锚点（buf_ng_wd_003_1 → ng_wd_003）。"""
    base = carrier[5:] if carrier.startswith("mind_") else carrier
    if owner.get(carrier):
        return owner[carrier]
    if owner.get(base):
        return owner[base]
    parts = base.split("_")
    for n in range(len(parts), 0, -1):
        cands = ["_".join(parts[:n])]
        if parts[0] == "buf":
            cands.append("ng_" + "_".join(parts[1:n]))
        for cand in cands:
            if cand in neigong_anchor:
                return neigong_anchor[cand]
    return None


class Names(object):
    """官方文本表：状态名、招式名、逐级 / 逐层描述（只留用得上的键）。"""

    def __init__(self, client, buff_ids, skill_ids):
        self.buff_name, self.skill_name, self.buff_desc, self.skill_desc = {}, {}, {}, {}
        self._read(os.path.join(client, "text", "chineses", "string_buff_desc.idres"),
                   buff_ids, self.buff_name, self.buff_desc)
        self._read(os.path.join(client, "text", "chineses", "string_skill_desc.idres"),
                   skill_ids, self.skill_name, self.skill_desc)

    def _read(self, path, wanted, names, descs):
        table = load_idres(path)[0]
        for key, value in table.items():
            if key.startswith("desc_"):
                parts = key[5:].split("_")
                for n in range(len(parts) - 1, 0, -1):  # 最长的 wanted ID 当前缀
                    cand, tail = "_".join(parts[:n]), parts[n:]
                    if cand in wanted and tail[0].isdigit() and all(t == "0" for t in tail[1:]):
                        text = value
                        for _ in range(3):  # 值是另一个键名（「desc_xxx_1」）＝指到那条描述
                            if text == key or not text.startswith("desc_") or text not in table:
                                break
                            text = table[text]
                        if int(tail[0]) > 0 and text != key and not text.startswith("desc_"):
                            descs.setdefault(cand, OrderedDict())[int(tail[0])] = text
                        break
            elif key in wanted and value != key and "<" not in value:
                names[key] = value

    def buff(self, buff_id):
        return self.buff_name.get(buff_id) or self.buff_name.get(buff_id[5:] if buff_id.startswith("mind_") else "")

    def skill(self, skill):
        """招式名；变体键（_sky / _hide / _npc…）自己没名字的，用本招的名字。"""
        name = self.skill_name.get(skill)
        if not name:
            base = re.sub(r"(?:_sky|_hide|_npc|_[mf])+$", "", skill)
            name = self.skill_name.get(base) if base != skill else None
        return name

    @staticmethod
    def merged(descs, name):
        """逐级 / 逐层描述 → 一格文本：相邻档文本相同合成一段、段前带〔N–M 档〕；全相同不带档。"""
        if not descs:
            return ""
        groups = []  # [[档…, 文本]]
        for level in sorted(descs):
            lines = [l for l in clean(descs[level]).split("\n") if l.strip()]
            rest = lines[1:] if lines and lines[0].replace("*", "").strip() == (name or "").strip() else lines
            text = "／".join(rest or lines)  # 第一行就是它自己的名字（客户端拿它当标题）的去掉；只剩名字的照留
            if groups and groups[-1][1] == text:
                groups[-1][0].append(level)
            else:
                groups.append([[level], text])
        if len(groups) == 1:
            return groups[0][1]
        return "　".join(level_label(g[0]) + g[1] for g in groups)


def taolu_of(skill, skill_taolu, taolu_code):
    """招式 → (套路名, 代码)。不在武学册总览里的（空中版 / 变招 / NPC 版，fuli_CS_… 这类借内层代码的）
    从右往左去一段或去序号，直到对上一个套路代码。"""
    if skill in skill_taolu:
        return skill_taolu[skill]
    m = re.search(r"CS_[A-Za-z0-9]+(?:_[A-Za-z0-9]+)*", skill)
    if not m:
        return None
    parts = m.group(0).split("_")[1:]
    while parts:
        code = "CS_" + "_".join(parts)
        if code in taolu_code:
            return taolu_code[code], code
        last = re.sub(r"\d+$", "", parts[-1])
        parts = parts[:-1] + [last] if last and last != parts[-1] else parts[:-1]
    return None


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--client", default=DEFAULT_CLIENT, help="客户端资源根（含 text/chineses）")
    ap.add_argument("--product", default=os.path.join(REPO, "testdata", "ini", "Skill", "Buff_Trigger.xml"))
    ap.add_argument("--reference", default=os.path.join(REPO, "docs", "reference", "武学与内功机制"))
    ap.add_argument("--out", default=DEFAULT_OUT)
    opt = ap.parse_args()

    rows = read_rows(opt.product)
    ruled = read_ruled(os.path.join(os.path.dirname(opt.product), "Buff_Trigger_Override.xml"))  # [(载体, 状态, 说明)]
    ruled_of = {}  # (招式, 状态) → 各行的说明（同一对可以关一行、开一行）
    for cid, add, note in ruled:
        ruled_of.setdefault((cid, add), []).append(note)
    wired = [r for r in read_rows(opt.product, False) if r.get("Enabled") == "1" and r.get("Calc")]
    owner, neigong_anchor, skill_taolu, taolu_code = read_reference(opt.reference)

    def skill_key(cid, source):
        """招式行的招式键：载体是招式（配置行）或招式的状态（buf_CS_… / buff_CS_…）。"""
        if source.startswith("config"):
            return cid
        return cid[cid.index("_CS_") + 1:] if SKILL_STATE.match(cid) else None

    buff_ids = set(r["ID"] for r in rows) | set(r["Add"] for r in rows if r.get("Add")) | set(a for _, a, _ in ruled)
    skill_ids = set(k for k in (skill_key(r["ID"], r.get("Source", "")) for r in rows) if k) | set(
        c for c, _, _ in ruled if not SKILL_STATE.match(c))
    names = Names(opt.client, buff_ids, skill_ids)

    # 合成：除等级外全同的几行并成一行。
    merged, index = [], {}
    for r, live in [(r, False) for r in rows] + [(r, True) for r in wired]:
        key = tuple((k, v) for k, v in r.items() if k != "Level") + (live,)
        if key in index:
            merged[index[key]]["levels"].append(int(r.get("Level") or 0))
        else:
            index[key] = len(merged)
            merged.append({"r": r, "levels": [int(r.get("Level") or 0)], "live": live})

    tables = OrderedDict()  # (节, 类, 表) → [(排序键, 渲染行)]
    counts = {}  # (节, 类, 表) → 产物行数
    for item in merged:
        r, levels = item["r"], sorted(item["levels"])
        cid, source, why = r["ID"], r.get("Source", ""), r.get("Why", "")
        section, label = ("dmg", "wired") if item["live"] else category(why)
        tag, side = level_label(levels), side_notes(why, section)
        calc = "［伤害计算行 %s］" % r["Calc"] if r.get("Calc") else ""
        skill = skill_key(cid, source)
        if skill is not None:
            taolu = taolu_of(skill, skill_taolu, taolu_code)
            sname = names.skill(skill)
            buff_id = r.get("Add", "") if source.startswith("config") else cid
            if source.startswith("config"):  # 同名状态行：判给谁、关着的原因 ＋ 状态自己的描述 ＋ 招式的逐层描述
                desc = "判给%s。%s　状态：%s　招式：%s" % (
                    "目标" if r.get("Target") == "victim" else "自身",
                    re.sub(r"（[^（）]{16,}）", "", why) if why else "",
                    names.merged(names.buff_desc.get(buff_id), names.buff(buff_id)) or "（文本表里没有）",
                    names.merged(names.skill_desc.get(skill), sname) or "（文本表里没有）")
                if (skill, buff_id) in ruled_of:  # 订正表里有同（招式, 状态）的行：以它为准
                    desc = "【订正表：%s】%s" % ("；".join(ruled_of[(skill, buff_id)]), desc)
            else:
                desc = tag + clean(r.get("Clause", "")) + calc + side
            table = "套路在册的招式" if taolu else "没归套路的技能"
            sort = taolu + (skill,) if taolu else (skill,)
            line = ["%s(%s)" % taolu if taolu else "（没归套路）",
                    "%s(%s)" % (sname, skill) if sname else skill,
                    "%s(%s)" % (names.buff(buff_id) or "—", buff_id), one_line(desc)]
        else:
            desc = tag + clean(r.get("Clause", "")) + calc + side
            ng = neigong_of(cid, owner, neigong_anchor)
            if ng:
                table, sort = "neigong", (ng, cid)
                line = [ng, "%s(%s)" % (names.buff(cid) or "—", cid), one_line(desc)]
            else:
                fam, prefix = family_of(cid)
                label2 = FAMILY.get(fam, fam)
                table, sort = "other", (label2.lower(), fam, cid)
                line = ["%s（`%s`）" % (label2, prefix),
                        "%s(%s)" % (names.buff(cid) or "—", cid), one_line(desc)]
        key = (section, label, table)
        tables.setdefault(key, []).append((sort, line))
        counts[key] = counts.get(key, 0) + len(levels)

    for key in tables:
        tables[key].sort(key=lambda sl: sl[0])

    # ---- 成文 ----
    out = []
    w = out.append
    w("# 内功与招式事件触发：没做的与待裁决的清单")
    w("")
    w("> 由 `tools/skilltext/bufftrigger_pending_doc.py` 从 `testdata/ini/Skill/Buff_Trigger.xml` 自动生成，**请勿手改**；"
      "产物变了就重跑（`python tools/skilltext/bufftrigger_pending_doc.py`）。机制与改法见同目录的设计书 "
      "`内功与招式事件触发建模.md`，逐层描述原文见 `docs/reference/武学与内功机制`。")
    w("> ")
    w("> 标题里的行数是产物里关着的行（等级标记不算），共 **%d 行**；表里同一行在几档上文本相同的合成一行，"
      "描述前的〔1–3 档〕是它在哪几档上。" % len(rows))
    w("> ")
    w("> | 来源 | 列 |")
    w("> |---|---|")
    w("> | 内功的行 | 内功名 ｜ buff名称(id) ｜ 描述 |")
    w("> | 招式的行 | 套路 ｜ 招式 ｜ buff(id) ｜ 描述 |")
    w("> | 两边都归不上的（批注图解 / 药品 / 阵法 / 装备 / 副本 / 怪物…） | 来源 ｜ buff名称(id) ｜ 描述 |")
    w("")

    def table(title, header, key):
        lines = tables.get(key, [])
        if not lines:
            return
        w("**%s（%d 行）**" % (title, counts[key]))
        w("")
        w("| " + " | ".join(header) + " |")
        w("|" + "|".join("---" for _ in header) + "|")
        for _, line in lines:
            w("| " + " | ".join(line) + " |")
        w("")

    NG, SK, OT = ["内功名", "buff名称(id)", "描述"], ["套路", "招式", "buff(id)", "描述"], ["来源", "buff名称(id)", "描述"]
    by_label = {}
    for (s, l, _), c in counts.items():
        if s == "other":
            by_label[l] = by_label.get(l, 0) + c
    order = sorted(by_label, key=lambda l: -by_label[l])
    n_same = counts.get(("same", "", "套路在册的招式"), 0) + counts.get(("same", "", "没归套路的技能"), 0)
    # 同名状态行关着的原因（去掉括号里的原文）→ 行数，按行数降序。
    same_why = {}
    for item in merged:
        if not item["live"] and category(item["r"].get("Why", ""))[0] == "same":
            key = re.sub(r"（.*", "", item["r"].get("Why", "")).strip()
            same_why[key] = same_why.get(key, 0) + len(item["levels"])
    same_whys = sorted(same_why.items(), key=lambda kv: -kv[1])
    n_wired = sum(c for (s, l, _), c in counts.items() if s == "dmg" and l == "wired")
    n_dmg = sum(c for (s, l, _), c in counts.items() if s == "dmg" and l != "wired")

    w("## 目录")
    w("")
    w("- [一、招式的同名状态行里还关着的（%d 行）](#same)——裁决（增益给自身、负面给目标）已落地，剩下的是条件表达不了 / 非伤害技 / 非玩家武学 / 后续状态没点名" % n_same)
    w("- [二、附加 / 直接伤害：已接上伤害计算行开着 %d 行，对不上关着 %d 行](#dmg)" % (n_wired, n_dmg))
    w("- [三、没做 / 没验证：其余关着的行（%d 行，按原因）](#rest)" % sum(by_label.values()))
    for i, label in enumerate(order, 1):
        w("  - [3.%d %s（%d 行）](#c3-%d)" % (i, label, by_label[label], i))
    w("- [四、没验证 / 风险](#risk)")
    w("")
    w('<a id="same"></a>')
    w("")
    w("## 一、招式的同名状态行里还关着的（%d 行）——裁决已落地，按原因" % n_same)
    w("")
    w("招式有同名的状态 `buf_<招式>`、伤害计算行里没点名它的行。**2026-12-18 已裁决落地**（`tools/datagen/bufftrigger` 的 "
      "`sameNameRow`，规则与依据见设计书的「招式的同名状态」一节）：**增益给自身、负面给目标**。")
    w("")
    w("- 负面＝状态带 `IsDamage`（客户端状态栏分增益 / 负面用的就是它），或状态自己的描述写着对持有者有害的"
      "（IsDamage 没标的封招、定身、减速这类不少）；其余算增益。")
    w("- **给谁按描述里的对象词**（同日补充的尺子）：给自身 / 使自身 / 自身 / 给自己 / 以自己为目标 → 自身；给目标 / 为目标 / "
      "目标 / 给其 / 给敌方 → 目标。点名的看名字所在的那一小句；没点名的，全文的对象词与负面 / 增益相反时，状态自己写了效果的"
      "照负面 / 增益（对面的对象词是别的效果），只写了名字的没法判（两可）。")
    w("- **敌方分三种**（同日补充）：技能＝被这一招打到 / 影响到的每个目标（范围技也是逐个目标，按命中事件逐个挂）；"
      "阵法 / 琴＝影响范围内的敌对目标；「敌方单个」＝只给一个目标。**己方**（队伍 / 同阵营多人，含自己）**v1.13 起开了**："
      "周围的队友＝出招给 R 米内的队友各一份（`allies:R` 含自己、写着「自身不回」的 `mates:R`，半径取描述里的「N 米」、没写取招式形状）、"
      "对队友使用的单体技给选中的那一个人（`aimed`）。还关着的是点地技那一片（命中区在选定的那一点，引擎只有以自己为圆心的）、"
      "半径写不出的、范围内的敌对目标、「敌方单个」。")
    w("- 只开玩家武学（`CS_` / `wx_` / `wuji_` 族）；描述里引擎有的条件照落——未招架 / 被招架 / 暴击 / 击破招架"
      "（招架值被打空的那一击）/ 对方空中、倒地、带着某状态 / 仅对玩家 → `Cond`，「N%几率」→ `Chance`；增益写「使用 / 施展 / 出招」"
      "又没提命中的挂出招（`cast`）。非伤害技（2026-12-19）：不带目标出招时落在自己身上的那一类，引擎在判定帧已经挂了"
      "同名 buff（`selfland.go`），触发表不用开；不在那一类的，不要选目标、无条件的自身增益出招即挂自身，状态自己没说明的"
      "要招式描述给凭据（点了名、或写了时长且与状态表对得上）。")
    w("")
    w("开着的行不在这份清单里。还关着的按原因（产物 `Why` 列，下表；每行的原因也抄在描述前头，「判给目标 / 自身」是"
      "按状态的负面 / 增益判的对象）：")
    w("")
    w("| 原因 | 行数 | 怎么开 |")
    w("|---|---|---|")
    for why, count in same_whys:
        fix = SAME_FIX.get(why.split("：")[-1]) or (
            "引擎有对应条件的照落（未招架 / 被招架 / 暴击 / 击破招架、对方空中 / 倒地 / 带着的状态 / 仅对玩家、数值几率）；这种条件引擎还没有" if "带条件" in why else "看设计书")
        w("| %s | %d | %s |" % (why, count, fix))
    w("")
    w("个别行要改判的，在 `Buff_Trigger_Override.xml` 同键写一行（给目标＝`Target=\"victim\"`、给自己出招时挂＝"
      "`Event=\"cast\" Target=\"self\"`；要关的带 `Why`）。")
    w("")
    ruled_skills = sorted(r for r in ruled if not SKILL_STATE.match(r[0]))
    if ruled_skills:  # 载体是状态的订正行不属第一节
        w("**已在订正表里裁决的行（%d 行）**——下表里同一招、同一状态的行，描述前带【订正表：…】，以订正表为准：" % len(ruled_skills))
        w("")
        w("| 招式 | 状态 | 订正表 |")
        w("|---|---|---|")
        for cid, add, note in ruled_skills:
            w("| %s(%s) | %s(%s) | %s |" % (names.skill(cid) or "—", cid, names.buff(add) or "—", add, one_line(note)))
    w("")
    table("套路在册的招式", SK, ("same", "", "套路在册的招式"))
    table("没归套路的技能（NPC / 副本 / 活动等）", SK, ("same", "", "没归套路的技能"))

    w('<a id="dmg"></a>')
    w("")
    w("## 二、附加 / 直接伤害：已接上伤害计算行开着 %d 行，对不上关着 %d 行" % (n_wired, n_dmg))
    w("")
    w("描述是「事件一发生，就对对手方造成一次伤害」的行，引擎已有这类动作：行上 `Calc`＝伤害计算行"
      "（`Skill_DamageCalculate` 的行号，公式号、伤害系、实参都在那一行）、`Lua`＝`bufftrigger/extra_damage.lua`——"
      "引擎按那一行走招式命中的同一条结算（`Skill_Formula` 的公式 × 公式引擎）算出伤害，传给脚本的 `on_trigger`，"
      "脚本 `nx_damage` 打给对手方。")
    w("")
    w("开着的是伤害计算行的设计注释点得名、并且对得上的：注释里有载体的 ID / 显示名，写了等级的等于载体等级，"
      "描述里的伤害系 / 点数 / 百分比跟那一行对得上（`tools/datagen/bufftrigger` 的 damageCalc）。")
    w("")
    table("已接上·内功", NG, ("dmg", "wired", "neigong"))
    table("已接上·招式", SK, ("dmg", "wired", "套路在册的招式"))
    table("已接上·招式（没归套路的技能）", SK, ("dmg", "wired", "没归套路的技能"))
    table("已接上·其他来源", OT, ("dmg", "wired", "other"))
    w("还关着的是真伤害动作、但对不上伤害计算行的：官服的链（EventProcess → 伤害计算行号）拿不到，"
      "只有带设计注释的伤害计算行能找；几条候选分不出哪条的、只有显示名对上而描述里没有可核的数的，都不取。"
      "裁定了在 `Buff_Trigger_Override.xml` 同键写一行、带 `Calc`（`Lua` 照写 `bufftrigger/extra_damage.lua`）。"
      "「点的是族里上一级的状态」是防重复——由上一级接，两个都接、同时在身会打两份。"
      "不是伤害动作的（受到伤害增减、持续伤害、一段时间里才生效、下一击、出招时附加、落在自己或一片范围…）"
      "已改判到第三节各自的原因下；关着的行里已经对上伤害计算行的，描述末尾标着行号。")
    w("")
    table("对不上·内功", NG, ("dmg", "", "neigong"))
    table("对不上·招式", SK, ("dmg", "", "套路在册的招式"))
    table("对不上·招式（没归套路的技能）", SK, ("dmg", "", "没归套路的技能"))
    table("对不上·其他来源", OT, ("dmg", "", "other"))

    w('<a id="rest"></a>')
    w("")
    w("## 三、没做 / 没验证：其余关着的行（按原因）")
    w("")
    w("只写几率词的行 v1.13 起按 `Buff_Trigger_Chance.xml` 的档取百分比生成（有概率 10 / 大概率 50 / 极大概率 70；「极低概率」那一档"
      "没有起步值，配置里不写就关着）；其余是引擎没有对应的动作或条件（行全关着、原因写在产物 `Why` 列；"
      "一行还有别的原因的写在描述末尾「另：」）。")
    w("")
    for i, label in enumerate(order, 1):
        w('<a id="c3-%d"></a>' % i)
        w("")
        w("### 3.%d %s（%d 行）" % (i, label, by_label[label]))
        w("")
        table("内功", NG, ("other", label, "neigong"))
        table("招式", SK, ("other", label, "套路在册的招式"))
        table("招式（没归套路的技能）", SK, ("other", label, "没归套路的技能"))
        table("其他来源", OT, ("other", label, "other"))
    w('<a id="risk"></a>')
    w("")
    w("## 四、没验证 / 风险")
    w("")
    w("- 产物是按描述文本重建的，没有官服帧可对拍；真机表现按设计书 §十 逐条看。")
    w("- 挂上去的状态自己的效果（盾、真气护体替血）不在这一层——行只管「事件 → 挂状态 / 回复 / 冷却」。")
    w("- 官服规则没有对拍来源：几率、条件是否与官服一致，逐条要等数值或帧样本。")
    w("- 伤害动作的数值走本服的公式引擎（与招式命中同一条结算），没有官服帧可对拍；附加伤害自己再掷一遍"
      "命中 / 暴击 / 招架（公式引擎的结算管线），官服是不是单独掷点没有样本。")

    with io.open(opt.out, "w", encoding="utf-8", newline="\n") as f:
        f.write("\n".join(out) + "\n")
    sys.stdout.write("rows %d -> lines %d in %d tables; written OK\n" % (
        len(rows), sum(len(v) for v in tables.values()), len(tables)))


if __name__ == "__main__":
    main()
