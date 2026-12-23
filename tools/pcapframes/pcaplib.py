# pcapframes TSV 的读取层：属性下标 → 名字、记录号 → 名，按帧迭代。
#
# 行格式见 main.go 文件头。
import os
import re
import sys

# 客户端数据根（含 share/、text/）：NINEYIN_DATA_ROOT，缺省同 tools/boxgen 用的那份客户端树。
DATA_ROOT = os.environ.get('NINEYIN_DATA_ROOT') or r'E:\Game\9yin\9yin_server-go\resources\modern'

VALUE = re.compile(r'^([buiIfdswo]):(.*)$', re.S)


class Dump:
    def __init__(self, path):
        self.props = {}       # idx -> (name, wiretype)
        self.rects = {}       # rec idx -> (name, [coltypes])
        self.rows = []        # (ts, dir, idx, kind, [fields])
        for ln in open(path, encoding='utf-8', errors='replace'):
            p = ln.rstrip('\n').split('\t')
            if len(p) < 5:
                continue
            if p[3] == 'proptable':
                self.props[int(p[4])] = (p[6], int(p[5]))
            elif p[3] == 'rectable':
                self.rects[int(p[4])] = (p[5], [int(x) for x in p[6].split(',')] if p[6] else [])
            else:
                self.rows.append((float(p[0]), p[1], int(p[2]), p[3], p[4:]))
        # 同一压缩信封展开出的多行共用帧号；子行按出现序排
        self._sub = {}
        out = []
        for r in self.rows:
            k = (r[1], r[2])
            self._sub[k] = self._sub.get(k, -1) + 1
            out.append((r[0], r[1], r[2], self._sub[k], r[3], r[4]))
        self.frames = out
        self.by_name = {}
        for i, (name, _) in self.props.items():
            self.by_name.setdefault(name, i)

    def name(self, idx):
        e = self.props.get(idx)
        return e[0] if e else 'idx%d' % idx

    def recname(self, idx):
        e = self.rects.get(idx)
        return e[0] if e else 'rec%d' % idx

    def reccols(self, idx):
        e = self.rects.get(idx)
        return e[1] if e else []

    @staticmethod
    def _tokens(s):
        """'{3=s:box_xx 1913=i:2233}' → 键值对；键不是整数的碎片（宽串里带空格/控制字符）丢弃"""
        for tok in s.strip('{}').split(' '):
            if not tok:
                continue
            k, _, v = tok.partition('=')
            if k.isdigit():
                yield int(k), v

    def propstr(self, s):
        """'{3=s:box_xx 1913=i:2233}' → 'ConfigID=box_xx, ItemType=2233'"""
        out = []
        for k, v in self._tokens(s):
            m = VALUE.match(v)
            out.append('%s=%s' % (self.name(k), m.group(2) if m else v))
        return ', '.join(out)

    def propdict(self, s):
        d = {}
        for k, v in self._tokens(s):
            m = VALUE.match(v)
            d[self.name(k)] = (m.group(2) if m else v)
        return d

    def values(self, s):
        """自定义消息值串 'i:3 s:Shop_x o:aa/bb' → ['3', 'Shop_x', 'aa/bb']（去类型前缀）"""
        out = []
        for tok in s.split(' '):
            if not tok:
                continue
            m = VALUE.match(tok)
            out.append(m.group(2) if m else tok)
        return out


def load(path):
    return Dump(path)


def msgname(d, direction, mid, c2s, s2c):
    tbl = c2s if direction == 'C2S' else s2c
    return tbl.get(mid, '')


def load_msg_tables(root):
    c2s, s2c = {}, {}
    for ln in open(root + '/c2s_define.tsv', encoding='utf-8'):
        p = ln.rstrip('\n').split('\t')
        if len(p) == 2:
            c2s[int(p[1])] = p[0].replace('CLIENT_CUSTOMMSG_', '')
    for ln in open(root + '/s2c_handler.tsv', encoding='utf-8'):
        p = ln.rstrip('\n').split('\t')
        if len(p) >= 2 and p[0].isdigit() and p[1]:
            s2c[int(p[0])] = p[1]
    return c2s, s2c


def fmt_custom(d, direction, mid, body, c2s, s2c):
    nm = msgname(d, direction, mid, c2s, s2c)
    return 'm%d%s %s' % (mid, (' ' + nm) if nm else '', body)
