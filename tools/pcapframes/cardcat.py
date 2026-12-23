# 风物志卡牌目录（客户端 share/rule/card.ini，节名＝卡号）与抓包里的已获卡牌位图对表。
#
# 用法: python -I cardcat.py <card.ini> [--only]                    打印目录概况
#       python -I cardcat.py <card.ini> <cards.txt> <out.tsv>        该号已获卡牌 → 名称等（取 cards.txt 第一段）
import re
import sys
from collections import Counter

MAIN_TYPE = {}


def load(path):
    cards, cur = {}, None
    for ln in open(path, encoding='gbk', errors='replace'):
        ln = ln.rstrip('\r\n')
        if ln.startswith('[') and ln.endswith(']'):
            cur = cards.setdefault(int(ln[1:-1]), {})
        elif '=' in ln and cur is not None:
            k, _, v = ln.partition('=')
            cur[k.strip()] = v
    return cards


def main():
    a = sys.argv[1:]
    cards = load(a[0])
    if len(a) < 3:
        keys = Counter(k for c in cards.values() for k in c)
        print('卡牌数 %d；字段出现次数：' % len(cards))
        print('  ' + '  '.join('%s=%d' % kv for kv in keys.most_common(60)))
        print('  MainType/SubType 分布：')
        print('  ' + '  '.join('%s/%s=%d' % (k[0], k[1], n) for k, n in sorted(
            Counter((c.get('MainType', ''), c.get('SubType', '')) for c in cards.values()).items())))
        if '--only' not in a:
            return
        for n in sorted(cards):
            c = cards[n]
            print('%5d %-22s item=%-10s type=%s/%s lv=%s skill=%s flag=%s' % (
                n, c.get('Name', ''), c.get('ConfigID', ''), c.get('MainType', ''), c.get('SubType', ''),
                c.get('Level', ''), c.get('MainSkillID', ''), c.get('flag', '')))
        return
    txt = open(a[1], encoding='utf-8').read().split('==================== ')[1]
    own = [int(x) for x in re.search(r'卡号\(行×32\+位\): ([\d ]+)', txt).group(1).split()]
    using = dict(re.findall(r'c0=(?:u:)?(\d+)\s+c1=(?:u:)?(\d)', txt.split('[UseSuitCardsRec]')[0].split('[UseCardRec]')[1]))
    useflag = using
    skilled = re.findall(r'c0=(?:s:)?(\S+)\s+c1=(?:f:)?[\d.]+\s+c2=(?:f:)?[\d.]+\s+c3=(?:u:)?(\d+)',
                         txt.split('[CardSkillRec]')[1].split('\n[')[0])
    with open(a[2], 'w', encoding='utf-8') as w:
        w.write('卡号\t卡名\t物品ConfigID\tMainType\tSubType\tLevel\tMainSkillID\tflag\t在用\t技能位\t其它\n')
        for n in own:
            c = cards.get(n, {})
            extra = ' '.join('%s=%s' % (k, c[k]) for k in c if k not in (
                'ConfigID', 'Name', 'ItemType', 'MainType', 'SubType', 'Level', 'MainSkillID', 'FemaleSkillID',
                'MaleModelData', 'FemaleModelData', 'flag'))
            w.write('%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' % (
                n, c.get('Name', '<目录无此卡>'), c.get('ConfigID', ''), c.get('MainType', ''), c.get('SubType', ''),
                c.get('Level', ''), c.get('MainSkillID', ''), c.get('flag', ''), useflag.get(str(n), ''),
                ','.join(s for s, i in skilled if int(i) == n), extra))
    print('已获卡牌 %d 张（在用 %d）；写入 %s' % (len(own), len(using), a[2]))


if __name__ == '__main__':
    main()
