# 官服下发的商店商品行（export.py 的 shops.tsv）与客户端 share/trade/shop.ini 对拍。
# 位号口径：表里键是页号（0 起）、第 7 列是页内格（0 起）；官服视图行号 = 页×500 + 页内格 + 1
# （视图头 PageNum=500 即每页格数）。
# 用法: python -I shopcmp.py <shop.ini> <shops.tsv> [out.tsv]
import sys


def load_ini(path):
    out, cur = {}, None
    for ln in open(path, encoding='gbk', errors='replace'):
        s = ln.rstrip('\r\n')
        if s.startswith('[') and s.endswith(']'):
            cur = out.setdefault(s[1:-1], {})
        elif cur is not None and '=' in s:
            k, _, v = s.partition('=')
            cur.setdefault(k, []).append(v)
    return out


def main():
    ini = load_ini(sys.argv[1])
    lines = open(sys.argv[2], encoding='utf-8').read().splitlines()
    col = {k: i for i, k in enumerate(lines[0].split('\t'))}
    srv = {}
    for ln in lines[1:]:
        p = ln.split('\t')
        srv.setdefault(p[col['ShopID']], {})[int(p[col['位号']])] = {
            'cfg': p[col['ConfigID']], 'amount': p[col['Amount']], 'exch': p[col['ExchangeData']],
            'name': p[col['名称']], 'cost': p[col['兑换消耗(exchangeitem.ini)']]}
    out = open(sys.argv[3], 'w', encoding='utf-8', newline='\n') if len(sys.argv) > 3 else None
    if out:
        out.write('ShopID\t差异\t位号(官服)\t官服物品\t名称\t数量\t兑换号\t客户端表位号\t客户端表物品\t客户端表兑换号\n')
    tot = {'同位同物': 0, '同位不同物': 0, '只在官服': 0, '只在客户端表': 0}
    for sid in sorted(srv, key=str.lower):
        sec = ini.get(sid)
        cli = {}
        if sec:
            for k, vals in sec.items():
                if k.isdigit():
                    for v in vals:
                        f = v.split(',')
                        if len(f) >= 9:
                            # 行＝物品,数量,?,?,?,绑定,页内格(0 起),兑换号,?
                            cli[int(k) * 500 + int(f[6]) + 1] = {'cfg': f[0], 'amount': f[1], 'exch': f[7], 'page': k}
        rows = srv[sid]
        cnt = dict.fromkeys(tot, 0)
        for pos in sorted(set(rows) | set(cli)):
            a, b = rows.get(pos), cli.get(pos)
            if a and b and a['cfg'] == b['cfg']:
                kind = '同位同物'
                if a['exch'] != b['exch'] or a['amount'] != b['amount']:
                    kind = '同位不同物(兑换号/数量)'
            elif a and b:
                kind = '同位不同物'
            elif a:
                kind = '只在官服'
            else:
                kind = '只在客户端表'
            key = '同位同物' if kind == '同位同物' else ('只在官服' if kind == '只在官服' else (
                '只在客户端表' if kind == '只在客户端表' else '同位不同物'))
            cnt[key] += 1
            tot[key] += 1
            if out and key != '同位同物':
                out.write('%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' % (
                    sid, kind, pos, a['cfg'] if a else '', a['name'] if a else '', a['amount'] if a else '',
                    a['exch'] if a else '', pos if b else '', b['cfg'] if b else '', b['exch'] if b else ''))
        print('%-30s 官服%3d 表%3d | 同位同物%3d 同位不同物%2d 只在官服%3d 只在表%3d' % (
            sid, len(rows), len(cli), cnt['同位同物'], cnt['同位不同物'], cnt['只在官服'], cnt['只在客户端表']))
    print('合计:', tot)


if __name__ == '__main__':
    main()
