# 邮件（RecvLetterRec，记录号 322）全表：登录整推（0x29 批）与逐格到达（0x13）合成一张表，
# 附件 XML（c7：<Post><Object Config=… Index=…><Properties …/></Object></Post>）解成物品清单。
# python -I mails.py <d.tsv> [--all]
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import pcaplib

CELL = re.compile(r'\s(?=c\d+=)')
VAL = re.compile(r'^(?:[buiIfdswo]):(.*)$', re.S)
OBJ = re.compile(r'<Object Config="([^"]*)" Index="(\d+)">\s*<Properties ([^/]*)/>')


def split_cells(body):
    out = {}
    for tok in CELL.split(' ' + body.strip()):
        m = re.match(r'c(\d+)=(.*)$', tok, re.S)
        if not m:
            continue
        v = VAL.match(m.group(2))
        out[int(m.group(1))] = v.group(1) if v else m.group(2)
    return out


def attachments(xml):
    items = []
    # 转储里换行/制表被转成两个字符的反斜杠序列，先还原成空格再匹配
    xml = xml.replace(chr(92) + 'n', ' ').replace(chr(92) + 't', ' ')
    for cfg, idx, props in OBJ.findall(xml):
        pd = dict(re.findall(r'(\w+)="([^"]*)"', props))
        items.append('%s×%s%s%s' % (cfg, pd.get('Amount', '1'), ('(绑)' if pd.get('BindStatus') == '1' else ''),
                                    ('(限时 %s)' % pd.get('ExpiredTime') if pd.get('ValidTime') == '1' else '')))
    gold = re.search(r'<Post gold="(\d+)" silver="(\d+)" trade="(\d+)"', xml)
    if gold and int(gold.group(1) or 0) + int(gold.group(2) or 0) + int(gold.group(3) or 0):
        items.append('钱:金%s 银%s 商%s' % gold.groups())
    return items


def main():
    a = sys.argv[1:]
    d = pcaplib.load(a[0])
    rows = {}
    first_ts = {}
    for ts, dr, idx, sub, kind, f in d.frames:
        if kind != 'rec':
            continue
        if f[0] == '0x11b' and ' RecvLetterRec ' in f[1]:
            head, _, body = f[1].partition(' r0:')
            for row in ('r0:' + body).split('} '):
                m = re.match(r'r(\d+):\{?(.*)$', row.strip(), re.S)
                if not m:
                    continue
                r = int(m.group(1))
                if r not in rows:
                    rows[r] = split_cells(m.group(2))
                    first_ts[r] = ts
        elif len(f) > 7 and f[5] == 'RecvLetterRec':
            r = int(f[6])
            if f[0] == '0x13':
                rows.setdefault(r, {}).update(split_cells(f[7]))
                first_ts.setdefault(r, ts)
            elif f[0] == '0x11':
                for row in f[7].split('} '):
                    m = re.match(r'r(\d+):\{?(.*)$', row.strip(), re.S)
                    if m and int(m.group(1)) not in rows:
                        rows[int(m.group(1))] = split_cells(m.group(2))
                        first_ts[int(m.group(1))] = ts
            elif f[0] == '0x12':
                rows.pop(r, None)
    show_all = '--all' in a
    for r in sorted(rows):
        c = rows[r]
        att = attachments(c.get(7, ''))
        if not show_all and not att:
            continue
        print('r%-3d %-9s type=%-4s read=%s title=%s | content=%s | sent=%s | id=%s' % (
            r, '%.3f' % first_ts[r], c.get(2, ''), c.get(9, ''), c.get(3, ''), c.get(4, ''), c.get(8, ''), c.get(10, '')))
        for it in att:
            print('        附件 %s' % it)


if __name__ == '__main__':
    main()
