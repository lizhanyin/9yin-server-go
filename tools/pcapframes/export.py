# 三份新号抓包（godump 转储）→ 数据文件（TSV）。
#
# 用法: python -I export.py <out_dir> <标签=d.tsv> [<标签=d2.tsv> …]
#
#   shops.tsv       商店号 → 商品行（各包合并；同一商店取行数最多的一次开窗）
#   shopnpc.tsv     每次开商店：包 / 时间 / 帧号 / NPC 对象号 / NPC 配置号 / NPC 名 / 商店头 / 行数
#   exchanges.tsv   每次商店兑换：m64 要表单 → m557 条件 → m69/m79 → 结果
#   team.tsv        团练 / 单修事件表（视图 49、m991/m192/m472/m168、相关属性、活跃度记录）
#   mails.tsv       邮件（RecvLetterRec）终态 + 附件物品
#   boxes.tsv       礼包盒开包：用的背包格 → 盒子 → 开出的东西
#   blueprints.tsv  风物志图纸集 blend_collect_rec（三包各一列）
#   cards.txt       风物志卡牌相关记录终态（CardRec 位图解码等）
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import mails
import pcaplib
import text as textlib

ROOT = os.path.dirname(os.path.abspath(__file__))
VAL = re.compile(r'^([buiIfdswo]):(.*)$', re.S)
BAG_VIEWS = ('2', '3', '121', '122', '123', '124', '125', '126')
SHOP_HEAD = ('ShopID', 'PageNum', 'PageCount', 'ShopType')
GOODS_COLS = ('Type', 'ConfigID', 'Amount', 'ExchangeData', 'BindStatus', 'ColorLevel', 'ItemType', 'TextureType',
              'ViewID', 'MaxAmount', 'SellCount', 'UniqueID', 'LogicPack', 'SellLimit', 'BuyLimit', 'IsCanConsign',
              'IsMarketItem', 'FuncPack', 'ValidTime', 'SellPrice0', 'SellPrice1', 'SellPrice2')
TEAM_WATCH = (
    'BufferInfo6', 'TeamFacultyState', 'LogicState', 'CantMove', 'CantParry', 'State', 'QteType', 'PoseScore',
    'PoseTime', 'PoseResult', 'QueuePoint', 'MaxQueue', 'Faculty', 'TeamFacultyValue', 'TeamFacultyLast',
    'CurFillValue', 'TotalScore', 'WeekActivityValue', 'WarOrderEp', 'DayActivityValue', 'ActionSpeed',
    'FacultyState', 'FacultyStyle', 'CapitalType1', 'TodayCapitalLeave1', 'ActCostSuiYin')
TEAM_C2S = (991, 168, 1006)
TEAM_S2C = (192, 1, 24, 207, 472, 191)
CARD_KEYS = ('card', 'blend', 'attire', 'suit', 'fashion')
ITEM_DIR = os.path.join(pcaplib.DATA_ROOT, 'share', 'item')
EXCHANGE_ITEM = os.path.join(ITEM_DIR, 'exchangeitem.ini')
LOCAL_BOXES = os.path.join(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))),
                           'testdata', 'ini', 'drop', 'box_contents.xml')
SLOT = {'601': '头部', '602': '衣服', '603': '裤子', '604': '鞋子', '605': '头盔'}


def split_cells(body):
    """'c0=i:4 c1=s:x …' → {列号: 值}（值已去类型前缀）"""
    out = {}
    for tok in re.split(r'\s+(?=c\d+=)', body.strip()):
        m = re.match(r'c(\d+)=(.*)$', tok, re.S)
        if not m:
            continue
        v = VAL.match(m.group(2))
        out[int(m.group(1))] = v.group(2) if v else m.group(2)
    return out


def parse_rows(txt):
    """'r0:{…} r1:{…}' → [(行号, {列号: 值})]"""
    out = []
    for m in re.finditer(r'r(\d+):\{', txt):
        i, depth = m.end(), 1
        while i < len(txt) and depth:
            if txt[i] == '{':
                depth += 1
            elif txt[i] == '}':
                depth -= 1
            i += 1
        out.append((int(m.group(1)), split_cells(txt[m.end():i - 1])))
    return out


def prop_changes(d, s):
    return [(k, v) for k, v in d.propdict(s).items() if k in TEAM_WATCH]


class Capture:
    """一份转储：记录终态、玩家对象集合、消息名"""

    def __init__(self, tag, path):
        self.tag = tag
        self.d = pcaplib.load(path)
        self.players = set()
        self.state = {}     # (obj, 记录号) -> {行号: 格}
        self.first = {}     # (obj, 记录号, 行号) -> 首见时间
        self.c2s, self.s2c = pcaplib.load_msg_tables(ROOT)
        for ts, dr, idx, sub, kind, f in self.d.frames:
            if kind == 'scene' and f[0] == '0x0B':
                self.players.add(f[2])
            if kind != 'rec':
                continue
            op = f[0]
            if op in ('0x11', '0x11b'):
                if op == '0x11b':
                    parts = f[1].split(' ', 6)
                    obj, rec, txt = parts[1], int(parts[3]), parts[6] if len(parts) > 6 else ''
                else:
                    obj, rec, txt = f[2], int(f[4]), f[7] if len(f) > 7 else ''
                if rec in (179, 325):
                    self.players.add(obj)
                tab = self.state.setdefault((obj, rec), {})
                for r, cells in parse_rows(txt):
                    tab[r] = cells
                    self.first.setdefault((obj, rec, r), ts)
            elif op == '0x13' and len(f) > 7:
                key = (f[2], int(f[4]))
                self.state.setdefault(key, {}).setdefault(int(f[6]), {}).update(split_cells(f[7]))
                self.first.setdefault(key + (int(f[6]),), ts)
            elif op == '0x12':
                self.state.get((f[2], int(f[4])), {}).pop(int(f[6]), None)

    def rows(self, rec):
        """玩家对象的某张记录终态 ({行号: 格}, {行号: 首见时间})（多个玩家对象依次覆盖）"""
        out, first = {}, {}
        for (obj, r), tab in self.state.items():
            if r == rec and obj in self.players:
                out.update(tab)
                for row in tab:
                    first[row] = self.first.get((obj, rec, row), 0.0)
        return out, first

    def text(self, key):
        hit = textlib.TEXT.get(key)
        return hit[1] if hit else ''


def fmt_custom(cap, dr, mid, body):
    return pcaplib.fmt_custom(cap.d, dr, mid, body, cap.c2s, cap.s2c)


# ---------------------------------------------------------------- 商店
def do_shops(cap, sessions, exchanges):
    objs = {}
    lastnpc = None
    lastclick = None   # 最近一次 C2S 0x07 点 NPC/选菜单：(NPC 对象号, 功能号, 菜单文本键)
    menu = {}          # 当前菜单：功能号 → 文本键（m4 清、m6 加）
    menutitle = ''     # 当前菜单标题键（m5）
    cur = None
    pend = None      # 最近一次 m64（等 m557 回条件）
    for ts, dr, idx, sub, kind, f in cap.d.frames:
        if kind == 'objcreate':
            pd = cap.d.propdict(f[-1])
            objs[f[1] if f[0].startswith('h') else f[0]] = (pd.get('ConfigID', ''), pd.get('Name', ''))
        elif kind == 'plain':
            # C2S 0x07：[op][16B 会话][u32 序列号][u32 NPC 对象][u32 NPC 属主][u32 功能号][u16 0]。
            # 服务端开商店前会先把菜单换成「返回」(m4/m6 ui_return/m7)，所以文本键要在点的这一拍取。
            if dr == 'C2S' and f[0] == '0x07' and len(f[2].split(' ')) >= 33:
                b = bytes.fromhex(f[2])
                funcid = int.from_bytes(b[29:33], 'little')
                lastclick = ('%08x' % int.from_bytes(b[21:25], 'little'), funcid, menu.get(str(funcid), ''), menutitle)
        elif kind == 'custom':
            mid = int(f[0])
            vals = cap.d.values(f[1])
            if dr == 'S2C' and mid == 4:
                menu, menutitle = {}, ''
            elif dr == 'S2C' and mid == 5 and vals:
                menutitle = vals[0]
            elif dr == 'S2C' and mid == 6 and len(vals) >= 2:
                menu[vals[0]] = vals[1]
            elif dr == 'S2C' and mid == 7 and vals and '/' in vals[0]:
                lastnpc = vals[0].split('/')[0]
            elif dr == 'C2S' and mid == 64:
                # 商品取当下开着的这一窗的该位号（同一商店各次开窗行布局会变，不能拿行数最多的那次套）
                pend = {'ts': ts, 'idx': idx, 'row': vals[1], 'shop': vals[2], 'page': vals[3], 'req': vals,
                        'cfg': dict(cur['goods']).get(vals[1], {}).get('ConfigID', '') if cur else ''}
            elif dr == 'S2C' and mid == 557 and pend is not None:
                pend['cond'] = vals[5] if len(vals) > 5 else ''
            elif dr == 'C2S' and mid == 69 and pend is not None:
                pend['m69'] = vals
            elif dr == 'C2S' and mid == 79:
                # m79 [ShopID, 页, 页内格+1, 数量, 0]：位号 = 页×500 + 页内格+1；与 m64 的商店、位号
                # 对得上才沿用它的条件串。
                row = str(int(vals[1]) * 500 + int(vals[2]))
                if pend is None or ts - pend['ts'] > 60 or pend['shop'] != vals[0] or pend['row'] != row:
                    pend = {}
                pend.update({'tag': cap.tag, 'ts': ts, 'idx': idx, 'shop': vals[0], 'page': vals[1],
                             'row': row, 'amount': vals[3]})
                exchanges.append(pend)
                pend = None
            elif dr == 'S2C' and mid == 1 and exchanges and ts - exchanges[-1]['ts'] < 3.0 and 'result' not in exchanges[-1]:
                exchanges[-1]['result'] = vals[1] if len(vals) > 1 else ''
        elif kind == 'view':
            op, vid = f[0], f[1]
            if op == '0x15' and vid == '61':
                click = lastclick if lastclick and lastclick[0] == lastnpc else ('', 0, '', '')
                cur = {'ts': ts, 'idx': idx, 'head': cap.d.propdict(f[3]), 'goods': [], 'npc': lastnpc,
                       'objs': objs, 'tag': cap.tag, 'funcid': click[1], 'menu': click[2], 'menutitle': click[3]}
                sessions.append(cur)
            elif op in ('0x18', '0x18b') and vid == '61' and cur is not None:
                cur['goods'].append((f[2].replace('row=', ''), cap.d.propdict(f[3])))
            elif op == '0x17' and vid == '61' and cur is not None:
                cur['head'].update(cap.d.propdict(f[3]))
            elif op == '0x19' and vid == '61' and cur is not None:
                row = f[2].replace('row=', '')
                cur['goods'] = [g for g in cur['goods'] if g[0] != row]
            elif op == '0x16' and vid == '61' and cur is not None:
                cur = None


def write_shops(out, sessions, exchanges, caps, items, exch):
    best = {}
    for s in sessions:
        sid = s['head'].get('ShopID', '?')
        if sid not in best or len(s['goods']) > len(best[sid]['goods']):
            best[sid] = s
    keys = list(GOODS_COLS)
    for s in best.values():
        for _, g in s['goods']:
            for k in g:
                if k not in keys:
                    keys.append(k)
    # 列分两档：核心列恒留；其余列至少 2% 的行有值才留（官服商品行带 70 多个属性，绝大多数恒空）
    total = sum(len(s['goods']) for s in best.values()) or 1
    keys = [k for k in keys if k in GOODS_COLS or sum(1 for s in best.values() for _, g in s['goods'] if g.get(k, ''))
            * 50 >= total]
    with open(os.path.join(out, 'shops.tsv'), 'w', encoding='utf-8', newline='\n') as w:
        w.write('ShopID\t位号\t名称\t兑换消耗(exchangeitem.ini)\t' + '\t'.join(keys) + '\n')
        for sid in sorted(best, key=str.lower):
            for pos, g in best[sid]['goods']:
                w.write('%s\t%s\t%s\t%s\t%s\n' % (
                    sid, pos, item_name(items, g.get('ConfigID', '')), exchange_cost(exch, g.get('ExchangeData', '')),
                    '\t'.join(g.get(k, '') for k in keys)))
    with open(os.path.join(out, 'shopnpc.tsv'), 'w', encoding='utf-8', newline='\n') as w:
        w.write('包\t时间\t帧号\tNPC对象\tNPC配置号\t菜单标题键\t菜单功能号\t菜单文本键\t菜单文本\t'
                + '\t'.join(SHOP_HEAD) + '\t商品行数\n')
        for s in sessions:
            cfg = s['objs'].get(s['npc'], ('', ''))
            cap = caps[s['tag']]
            w.write('%s\t%.3f\t%d\t%s\t%s\t%s\t%d\t%s\t%s\t%s\t%d\n' % (
                s['tag'], s['ts'], s['idx'], s['npc'] or '', cfg[0], s['menutitle'], s['funcid'], s['menu'],
                cap.text(s['menu']).replace('\t', ' '),
                '\t'.join(s['head'].get(k, '') for k in SHOP_HEAD), len(s['goods'])))
    with open(os.path.join(out, 'exchanges.tsv'), 'w', encoding='utf-8', newline='\n') as w:
        w.write('包\t时间\t帧号\tShopID\t页\t位号\t商品\t数量\t兑换条件(m557)\t结果\n')
        for x in exchanges:
            row, res = x.get('row', ''), x.get('result', '')
            cap = caps[x['tag']]
            w.write('%s\t%.3f\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' % (
                x['tag'], x['ts'], x['idx'], x['shop'], x['page'], row, x.get('cfg', ''), x['amount'],
                x.get('cond', x.get('m69', '')), ('%s %s' % (res, cap.text(res))) if res else ''))


# ---------------------------------------------------------------- 团练 / 单修
def do_team(cap, w):
    fr = cap.d.frames
    starts = []
    for ts, dr, idx, sub, kind, f in fr:
        if kind == 'view' and f[0] == '0x15' and f[1] == '49':
            starts.append((ts, '团练'))
        elif kind == 'custom' and dr == 'C2S' and int(f[0]) == 1006:
            starts.append((ts, '单修'))
    # 团练段：0x15 建视图 49 → 0x16 删视图（各外扩 1 秒 / 0.5 秒）
    spans = []
    for t0, name in starts:
        if name != '团练':
            continue
        t1 = t0 + 200.0
        for ts, dr, idx, sub, kind, f in fr:
            if ts > t0 and kind == 'view' and f[0] == '0x16' and f[1] == '49':
                t1 = ts + 0.5
                break
        spans.append((t0 - 1.0, t1, name))
    # 单修段：每条 C2S m1006 后 4 秒；紧接着就开团练的那条（开面板）并入团练段，不单列
    team_starts = [t0 for t0, name in starts if name == '团练']
    for n, (t0, name) in enumerate(starts):
        if name != '单修' or any(t0 <= s0 + 1.0 and t0 + 4.0 >= s0 for s0 in team_starts):
            continue
        spans.append((t0 - 0.2, min(starts[n + 1][0] if n + 1 < len(starts) else t0 + 200.0, t0 + 4.0), name))
    spans.sort()
    merged = []   # 相邻同类段有重叠（连点两次单修）就并成一段，免得同一帧写两遍
    for s0, s1, nm in spans:
        if merged and nm == '单修' and merged[-1][2] == nm and s0 <= merged[-1][1]:
            merged[-1] = (merged[-1][0], max(merged[-1][1], s1), nm)
        else:
            merged.append((s0, s1, nm))
    for t0, t1, name in merged:
        for ts, dr, idx, sub, kind, f in fr:
            if ts < t0 or ts > t1:
                continue
            rel = '%+.2f' % (ts - t0 - (1.0 if name == '团练' else 0.2))
            line = '%s\t%.3f\t%s\t%d\t%s\t' % (cap.tag, ts, rel, idx, name)
            if kind == 'view' and f[1] == '49':
                if f[0] == '0x15':
                    w.write(line + '视图49 建视图 cap=%s %s\n' % (f[2].replace('cap=', ''), cap.d.propstr(f[3])))
                elif f[0] == '0x17':
                    w.write(line + '视图49 属性 %s\n' % cap.d.propstr(f[3]))
                elif f[0] == '0x18':
                    w.write(line + '视图49 加行 %s %s\n' % (f[2], cap.d.propstr(f[3])))
                elif f[0] == '0x16':
                    w.write(line + '视图49 删视图\n')
            elif kind == 'custom':
                mid = int(f[0])
                if (dr == 'C2S' and mid in TEAM_C2S) or (dr == 'S2C' and mid in TEAM_S2C):
                    txt = fmt_custom(cap, dr, mid, f[1])
                    if dr == 'S2C' and mid == 1:
                        vals = cap.d.values(f[1])
                        if len(vals) > 1 and vals[0] in ('1', '2'):
                            txt += '  “%s”' % cap.text(vals[1])
                    w.write(line + '%s %s\n' % (dr, txt))
            elif kind == 'prop' and f[0] in cap.players:
                ch = prop_changes(cap.d, f[2])
                if ch:
                    w.write(line + '属性 %s\n' % ' '.join('%s=%s' % kv for kv in ch))
            elif kind == 'rec' and len(f) > 5 and f[5] == 'ActivityCompliteRec' and f[0] in ('0x11', '0x13'):
                w.write(line + '记录 ActivityCompliteRec %s 行%s %s\n' % (f[0], f[6], f[7] if len(f) > 7 else ''))


# ---------------------------------------------------------------- 邮件
def do_mails(cap, rows_all):
    rows, first = cap.rows(322)
    for r, c in sorted(rows.items()):
        rows_all.append((cap.tag, first.get(r, 0.0), r, c, mails.attachments(c.get(7, ''))))


# ---------------------------------------------------------------- 礼包盒 / 附件领取
def do_boxes(cap, rows_all, claims):
    bag = {}           # (视图号, 格) → 物品
    lastuse = None
    cur = None
    for ts, dr, idx, sub, kind, f in cap.d.frames:
        if kind == 'custom':
            if dr == 'C2S' and int(f[0]) == 31:
                lastuse = (ts, idx, cap.d.values(f[1]))
            elif dr == 'C2S' and int(f[0]) == 359:
                # 取附件：之后 5 秒内视图 36 新增的行就是这封信给的东西
                v = cap.d.values(f[1])
                claims.append({'tag': cap.tag, 'ts': ts, 'idx': idx, 'lid': v[0] if v else '', 'rows': []})
            continue
        if kind != 'view':
            continue
        op, vid, slot = f[0], f[1], f[2].replace('row=', '')
        if op in ('0x18', '0x18b') and vid in BAG_VIEWS:
            bag[(vid, slot)] = cap.d.propdict(f[3]).get('ConfigID', '')
        elif op == '0x19' and vid in BAG_VIEWS:
            bag.pop((vid, slot), None)
        elif op in ('0x18', '0x18b') and vid == '36' and claims and claims[-1]['tag'] == cap.tag \
                and ts - claims[-1]['ts'] < 5.0:
            pd = cap.d.propdict(f[3])
            claims[-1]['rows'].append((pd.get('ConfigID'), pd.get('Amount', '1'), pd.get('BindStatus') == '1'))
        elif op == '0x15' and vid == '80':
            cur = {'ts': ts, 'idx': idx, 'rows': []}
        elif op in ('0x18', '0x18b') and vid == '80' and cur is not None:
            pd = cap.d.propdict(f[3])
            cur['rows'].append((pd.get('ConfigID'), pd.get('Amount', '1'), pd.get('BindStatus') == '1'))
        elif op == '0x16' and vid == '80' and cur is not None:
            note, src = '', '?'
            if lastuse and 0 <= cur['ts'] - lastuse[0] < 60:
                v = lastuse[2]
                note = 'm31 [%s]' % ', '.join(v)
                if len(v) > 2:
                    # 背包格号就是视图 2（主背包）的行号；121–126 是材料/装备等分页，同号不同物
                    src = bag.get(('2', v[1])) or ' | '.join('%s@视图%s' % (cfg, k[0]) for k, cfg in bag.items()
                                                              if k[1] == v[1]) or '?'
            rows_all.append((cap.tag, cur['ts'], cur['idx'], note, src, cur['rows']))
            cur = None


def fmt_items(rows):
    return ', '.join('%s×%s%s' % (c, a, '(绑)' if b else '') for c, a, b in rows)


def norm_items(rows):
    """去绑定标记、同物合并：'a×2(绑), a×1, b×1' → 'a×3, b×1'（同物多行在官服是两格）"""
    sum_ = {}
    for c, a, b in rows:
        try:
            sum_[c] = sum_.get(c, 0) + int(a)
        except ValueError:
            sum_[c] = sum_.get(c, 0) + 1
    return ', '.join('%s×%d' % kv for kv in sum_.items())


def norm_local(s):
    sum_ = {}
    for tok in s.split(', '):
        c, _, a = tok.partition('×')
        if c:
            try:
                sum_[c] = sum_.get(c, 0) + int(a)
            except ValueError:
                sum_[c] = sum_.get(c, 0) + 1
    return ', '.join('%s×%d' % kv for kv in sum_.items())


def write_boxes(out, rows_all, claims, items, local_boxes):
    with open(os.path.join(out, 'boxes.tsv'), 'w', encoding='utf-8', newline='\n') as w:
        w.write('包\t时间\t帧号\t用包请求\t盒子(开包前主背包该格物品)\t盒子名\t开出的东西\t开出的物品名\n')
        for tag, ts, idx, note, src, rows in rows_all:
            w.write('%s\t%.3f\t%d\t%s\t%s\t%s\t%s\t%s\n' % (
                tag, ts, idx, note, src, item_name(items, src), fmt_items(rows),
                ', '.join(item_name(items, c) for c, _, _ in rows)))
    agg = {}
    for tag, ts, idx, note, src, rows in rows_all:
        if src == '?' or '@' in src:
            continue
        a = agg.setdefault(src, {'n': 0, 'sets': []})
        a['n'] += 1
        if rows not in a['sets']:
            a['sets'].append(rows)
    with open(os.path.join(out, 'boxcontents.tsv'), 'w', encoding='utf-8', newline='\n') as w:
        w.write('盒子\t盒子名\tDropID(客户端物品表)\t官服开包次数\t官服开出内容(按次去重)\t本服 box_contents.xml 现状\t结论\n')
        for box in sorted(agg, key=str.lower):
            a, it = agg[box], items.get(box, {})
            mine = local_boxes.get(box, '')
            sets_n = [norm_items(rs) for rs in a['sets']]
            mine_n = norm_local(mine) if mine else ''
            if not mine:
                verdict = '本服无此盒'
            elif all(s == mine_n for s in sets_n):
                verdict = '一致'
            elif mine_n in sets_n:
                verdict = '官服另有出法（随机）'
            elif len(set(sets_n)) > 1:
                verdict = '官服随机出物'
            else:
                verdict = '不一致'
            w.write('%s\t%s\t%s\t%d\t%s\t%s\t%s\n' % (box, item_name(items, box), it.get('DropID', ''), a['n'],
                                                    ' ; '.join(fmt_items(rs) for rs in a['sets']), mine or '-', verdict))
    with open(os.path.join(out, 'claims.tsv'), 'w', encoding='utf-8', newline='\n') as w:
        w.write('包\t时间\t帧号\t信件ID\t领取到的附件\t附件物品名\n')
        for c in claims:
            w.write('%s\t%.3f\t%d\t%s\t%s\t%s\n' % (
                c['tag'], c['ts'], c['idx'], c['lid'], fmt_items(c['rows']) if c['rows'] else '(空)',
                ', '.join(item_name(items, r[0]) for r in c['rows'])))


def load_local_boxes(path):
    """本服 testdata/ini/drop/box_contents.xml → {盒号: '物品×数量, …'}"""
    import xml.etree.ElementTree as ET
    out = {}
    try:
        root = ET.parse(path).getroot()
    except (OSError, ET.ParseError):
        return out
    for box in root.iter('Box'):
        out.setdefault(box.get('id'), ', '.join(
            '%s×%s' % (it.get('item'), it.get('min')) for it in box.iter('Item')))
    return out


def item_name(items, cfg):
    name = items.get(cfg, {}).get('Name', '')
    if name and not name.isascii():
        return name
    return textlib.TEXT.get(name or cfg, ('', ''))[1]


# ---------------------------------------------------------------- 风物志
def do_cards(cap, w, bp):
    for rec, (name, cols) in sorted(cap.d.rects.items(), key=lambda kv: kv[1][0]):
        if not any(k in name.lower() for k in CARD_KEYS):
            continue
        rows, first = cap.rows(rec)
        w.write('\n[%s] 记录号 %d 列型 %s 行数 %d\n' % (name, rec, cols, len(rows)))
        if name == 'CardRec':
            ids = []
            for r in sorted(rows):
                try:
                    bits = int(rows[r].get(0, '0')) & 0xFFFFFFFF
                except ValueError:
                    bits = 0
                ids += [r * 32 + b for b in range(32) if bits >> b & 1]
            w.write('  位图行: ' + ', '.join('%d=%s' % (r, rows[r].get(0, '')) for r in sorted(rows)) + '\n')
            w.write('  卡号(行×32+位): ' + ' '.join(str(i) for i in ids) + '\n')
        elif name == 'blend_collect_rec':
            for r in sorted(rows):
                c = rows[r]
                bp.setdefault(c.get(0, ''), {})[cap.tag] = (c.get(1, ''), c.get(2, ''), c.get(3, ''))
            w.write('  %d 行，见 blueprints.tsv\n' % len(rows))
        else:
            for r in sorted(rows):
                c = rows[r]
                w.write('  r%-3d %s  (首见 %.3f)\n' % (
                    r, '  '.join('c%d=%s' % (k, c[k].replace('\t', ' ')) for k in sorted(c)), first.get(r, 0.0)))


def load_items():
    """客户端 share/item/*.ini 全部物品节：ConfigID → {字段: 值}（Name 可能是中文也可能是文本键）"""
    import glob
    out = {}
    for path in sorted(glob.glob(os.path.join(ITEM_DIR, '*.ini'))):
        cur = None
        try:
            for ln in open(path, encoding='gbk', errors='replace'):
                s = ln.rstrip('\r\n')
                if s.startswith('[') and s.endswith(']'):
                    cur = out.setdefault(s[1:-1], {})
                elif cur is not None and '=' in s:
                    k, _, v = s.partition('=')
                    cur.setdefault(k.strip(), v)
        except OSError:
            continue
    return out


def load_exchange():
    """客户端 share/item/exchangeitem.ini：兑换号 → {消耗物品串, 条件号串}（商店行的 ExchangeData 指这里）"""
    out, cur = {}, None
    try:
        for ln in open(EXCHANGE_ITEM, encoding='gbk', errors='replace'):
            s = ln.rstrip('\r\n')
            if s.startswith('[') and s.endswith(']'):
                cur = out.setdefault(s[1:-1].strip(), {})
            elif cur is not None and '=' in s:
                k, _, v = s.partition('=')
                cur.setdefault(k.strip(), v)
    except OSError:
        pass
    return out


def exchange_cost(exch, sid):
    e = exch.get(sid) if sid.isdigit() else None
    if not e:
        return ''
    return ' ; '.join('%s=%s' % (k, e[k]) for k in ('Item', 'Prop', 'Condition2', 'Condition', 'ConditionType', 'BindStatus')
                      if e.get(k))


def main():
    out, specs = sys.argv[1], sys.argv[2:]
    os.makedirs(out, exist_ok=True)
    textlib._load()
    items = load_items()
    exch = load_exchange()
    local_boxes = load_local_boxes(LOCAL_BOXES)
    caps = {}
    for s in specs:
        c = Capture(*s.split('=', 1))
        caps[c.tag] = c
    sessions, exchanges, mail_rows, box_rows, bp, claims = [], [], [], [], {}, []
    with open(os.path.join(out, 'team.tsv'), 'w', encoding='utf-8', newline='\n') as w:
        w.write('包\t时间\t相对\t帧号\t类型\t事件\n')
        for cap in caps.values():
            do_shops(cap, sessions, exchanges)
            do_team(cap, w)
            do_mails(cap, mail_rows)
            do_boxes(cap, box_rows, claims)
    write_shops(out, sessions, exchanges, caps, items, exch)
    write_mails(out, mail_rows, caps)
    write_boxes(out, box_rows, claims, items, local_boxes)
    with open(os.path.join(out, 'cards.txt'), 'w', encoding='utf-8', newline='\n') as w:
        for cap in caps.values():
            w.write('=' * 20 + ' ' + cap.tag + ' ' + '=' * 20 + '\n')
            do_cards(cap, w, bp)
    tags = list(caps)
    cap0 = caps[tags[0]]
    with open(os.path.join(out, 'blueprints.tsv'), 'w', encoding='utf-8', newline='\n') as w:
        w.write('图纸ConfigID\t名称\t部位(ItemType)\t品阶\t' + '\t'.join('%s(拥有/已用/启用)' % t for t in tags)
                + '\t拥有数最大\n')
        for k in sorted(bp):
            mx = max([int(v[0]) for v in bp[k].values() if v[0].isdigit()] or [0])
            it = items.get(k, {})
            w.write('%s\t%s\t%s\t%s\t%s\t%d\n' % (
                k, cap0.text(k).replace('\t', ' '), SLOT.get(it.get('ItemType', ''), it.get('ItemType', '?')),
                it.get('ColorLevel', ''), '\t'.join('/'.join(bp[k][t]) if t in bp[k] else '' for t in tags), mx))
    print('shops=%d sessions=%d exchanges=%d mails=%d(去重 %d) boxes=%d blueprints=%d claims=%d' % (
        len({s['head'].get('ShopID') for s in sessions}), len(sessions), len(exchanges), len(mail_rows),
        len({m[3].get(10, '') for m in mail_rows}), len(box_rows), len(bp), len(claims)))


def write_mails(out, mail_rows, caps):
    """三包是同一个号连着玩的，按信件 ID 合并：取最早一次出现的附件、末次的已读状态"""
    import time
    merged = {}
    for tag, ts, r, c, att in mail_rows:
        m = merged.setdefault(c.get(10, ''), {'tags': [], 'read': '', 'att': [], 'type': '', 'title': '', 'content': '',
                                               'sent': '0'})
        if tag not in m['tags']:
            m['tags'].append(tag)
        m['read'] = c.get(9, '')
        if att and not m['att']:
            m['att'] = att
        m['type'], m['title'], m['content'], m['sent'] = c.get(2, ''), c.get(3, ''), c.get(4, ''), c.get(8, '0')
    with open(os.path.join(out, 'mails.tsv'), 'w', encoding='utf-8', newline='\n') as w:
        w.write('发送时间\t类型\t末次已读\t标题键\t标题\t正文键\t附件物品\t信件ID\t见于\n')
        for lid, m in sorted(merged.items(), key=lambda kv: int(kv[1]['sent'] or 0)):
            try:
                sent = time.strftime('%Y-%m-%d %H:%M:%S', time.localtime(int(m['sent'])))
            except (ValueError, OverflowError):
                sent = m['sent']
            cap = caps[m['tags'][0]]
            w.write('%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' % (
                sent, m['type'], m['read'], m['title'], cap.text(m['title']).replace('\t', ' '), m['content'],
                ' ; '.join(m['att']), lid, '+'.join(m['tags'])))


if __name__ == '__main__':
    main()