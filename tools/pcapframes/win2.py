# 时间窗取证（降噪）：python -I win2.py <d.tsv> <t0> <t1> [关键词,关键词…]
# 列出窗口内的菜单/任务/系统提示/记录(任务与活跃度)/场景/切图/用包/信件等关键帧；带关键词时只留含关键词的记录行与全部关键消息。
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import pcaplib

ROOT = os.path.dirname(os.path.abspath(__file__))
KEEP_C2S = {31, 991, 168, 1006, 64, 69, 79, 70, 71, 350, 353, 356, 357, 358, 359, 366, 109, 151, 302, 180, 380, 240, 270}
KEEP_S2C = {1, 4, 5, 6, 7, 8, 9, 25, 26, 30, 33, 34, 36, 37, 43, 52, 61, 100, 101, 176, 191, 192, 207, 209, 212, 214,
            217, 240, 250, 251, 252, 254, 273, 305, 306, 383, 405, 472, 476, 508, 513, 521, 529, 551, 557, 580, 613,
            616, 645, 646, 681, 708, 704, 711, 721, 750, 758, 819}
RECS = ('Task_Record', 'Task_Accepted', 'Task_Completed', 'ActivityCompliteRec', 'RecvLetterRec', 'blend_collect_rec',
        'UseCardRec', 'CardSkillRec', 'WeekActivityValue')


def main():
    a = sys.argv[1:]
    d = pcaplib.load(a[0])
    c2s, s2c = pcaplib.load_msg_tables(ROOT)
    t0, t1 = float(a[1]), float(a[2])
    keys = [k for k in (a[3].split(',') if len(a) > 3 else []) if k]
    for ts, dr, idx, sub, kind, f in d.frames:
        if ts < t0 or ts > t1:
            continue
        if kind == 'custom':
            mid = int(f[0])
            if (dr == 'C2S' and mid in KEEP_C2S) or (dr == 'S2C' and mid in KEEP_S2C):
                print('%9.3f %s #%d %s' % (ts, dr, idx, pcaplib.fmt_custom(d, dr, mid, f[1], c2s, s2c)[:260]))
        elif kind == 'rec':
            if len(f) > 5 and f[5] in RECS:
                body = f[7] if len(f) > 7 else (f[1] if f[0] == '0x11b' else '')
                head = f[1] if f[0] == '0x11b' else ' '.join(f[2:7])
                if keys and not any(k in body or k in head for k in keys):
                    continue
                import re
                rows = [(m.start(), m.group(0)) for m in re.finditer(r'r\d+:\{[^{}]*\}', body)]
                show = [m for _, m in rows if not keys or any(k in m for k in keys)]
                for m in (show or [''])[:6]:
                    print('%9.3f %s #%d rec %s %s %s' % (ts, dr, idx, f[0], head[:60], m[:330]))
                if len(show) > 6:
                    print('          … 共 %d 行' % len(show))
        elif kind in ('scene',):
            print('%9.3f %s #%d scene %s %s %s' % (ts, dr, idx, f[0], f[1], d.propstr(f[4])[:200] if len(f) > 4 else ''))
        elif kind == 'plain' and ((dr == 'S2C' and f[0] in ('0x0C', '0x0E', '0x13')) or (dr == 'C2S' and f[0] == '0x07')):
            print('%9.3f %s #%d plain %s %s' % (ts, dr, idx, f[0], f[2][:80]))
        elif kind == 'view' and f[0] in ('0x15', '0x16', '0x19', '0x2B'):
            print('%9.3f %s #%d view %s v=%s %s %s' % (ts, dr, idx, f[0], f[1], f[2], d.propstr(f[3])[:120]))


if __name__ == '__main__':
    main()
