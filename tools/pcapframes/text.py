# 客户端文本表查询：text/chineses/*.idres 与 text/*.idres（UTF-8 key=value）合成字典。
# 用法: python -I text.py <key或id> [...]      逐个查，打印「文件: 值」
#       from textlib import TEXT             取字典 {key: (file, value)}
import glob
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import pcaplib

TEXTROOT = os.path.join(pcaplib.DATA_ROOT, 'text')
TEXT = {}


def _load():
    if TEXT:
        return
    for path in glob.glob(os.path.join(TEXTROOT, '**', '*.idres'), recursive=True):
        name = os.path.basename(path)
        try:
            for ln in open(path, encoding='utf-8-sig', errors='replace'):
                ln = ln.rstrip('\r\n')
                k, sep, v = ln.partition('=')
                if sep and k not in TEXT:
                    TEXT[k] = (name, v)
        except OSError:
            continue


if __name__ == '__main__':
    _load()
    for q in sys.argv[1:]:
        hit = TEXT.get(q)
        if hit:
            print('%s [%s]: %s' % (q, hit[0], hit[1][:300]))
        else:
            print('%s: <无>' % q)
