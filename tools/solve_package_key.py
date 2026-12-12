# -*- coding: utf-8 -*-
"""索引加密 .package 的密钥恢复：密钥表里缺某个 ID 时，把那个包的循环 XOR 密钥算出来。

jiuyin-unpack 报「该包使用索引加密格式（密钥 ID 0x…）：请通过 --keys 提供密钥表」时用。
算出来写一个 key_<ID>.txt，把那一行追加进 jiuyin-keys.txt 即可。

不用补丁那套按 zlib 流链取逐条真值的办法：.package 的索引序≠数据序，数据区流与流
之间还有任意大小的间隙，流链对不上。这里只拿记录结构当已知明文：
  扩展字段恒 0 / 偏移高 4 字节恒 0 / 每条名字都以同一前缀开头 / 名尾 NUL / reclen=28+L
流程：自相关定周期 → 列频率极大似然先验 → 前缀锚点投票 → 结构收割 → 全量机械校验
（记录长链闭合到索引区末尾、每条的 zlib 流干净解压且长度吻合），全过才写密钥。

用法:
  python -I -X utf8 tools/solve_package_key.py <package> [--prefix <前缀>] [--model <明文包>...] [--expect <hex>] [--out DIR]

  --prefix <前缀>   包里每个条目路径的固定开头，按包选；缺省 res\\map\\ter\\（只适用于地形包）。
                    值不要加引号（cmd 下末尾的反斜杠会吃掉引号）
  --model <包>...   没加密（头部标志 0）的同类包，当字节分布的统计样本；不给也能算
  --expect <hex>    拿一个密钥表里已有的包做自检：算完和这个密钥比对
  --period N        自己指定循环周期；缺省由自相关自动定
  --out DIR         输出目录；缺省写进系统临时目录下的一个新文件夹，路径会打印出来
需要 numpy。退出码：0 成功，4 机械校验没过。
2026-12-11 验证：当天那批 14 个索引加密的包全部算对，与密钥表里的密钥一致或等价
（地形包用缺省前缀；ini / lua64 / map_ini / map_path / map_tex / share / skin / text 各自换 --prefix）。
"""
import json
import os
import struct
import sys
import tempfile
import time
import zlib
from collections import Counter

try:
    import numpy as np
except ImportError:
    sys.exit("需要 numpy：pip install numpy")

if len(sys.argv) < 2 or sys.argv[1].startswith("-"):
    sys.exit(__doc__)
PATH = sys.argv[1]


def arg(name, default):
    return type(default)(sys.argv[sys.argv.index(name) + 1]) if name in sys.argv else default


def args(name):
    """--model A B C：收下该开关之后、下一个开关之前的全部参数"""
    out, on = [], False
    for a in sys.argv[1:]:
        if a.startswith("--"):
            on = a == name
            continue
        if on:
            out.append(a)
    return out


P_arg = arg("--period", 0)
MAXD = arg("--maxd", 2000)
PREFIX = arg("--prefix", "res\\map\\ter\\").encode("ascii")
if b'"' in PREFIX:
    # cmd 下 "--prefix "res\ini\"" 的末尾 \" 是转义引号，后面的参数会被并进来
    sys.exit('--prefix 的值里混进了引号：别给这个值加引号，或把末尾的反斜杠写成两个')
EXPECT = arg("--expect", "")
MODELS = args("--model")
OUTDIR = arg("--out", "")  # 空＝写进系统临时目录，算出来再建

t00 = time.time()
data = open(PATH, "rb").read()
magic, ver, flag, kid, nent, idx_end, tailb = struct.unpack("<4sHHHIIB", data[:19])
assert magic == b"PCK0" and flag == 4, (magic, flag)
assert len(data) < (1 << 32)
C = np.frombuffer(data[0x13:idx_end], np.uint8)
N = len(C)
PL = len(PREFIX)
print(f"file={PATH}")
print(f"key_id=0x{kid:04X} entries={nent} N={N} idx_end=0x{idx_end:X} size={len(data)} prefix={PREFIX!r}")

# ---- 明文模型分布 ----
if MODELS:
    H = np.zeros(256)
    names_hi = 0
    nmodel = 0
    for mp in MODELS:
        md = open(mp, "rb").read()
        assert md[:6] == b"PCK0\x0f\x00" and md[6:8] == b"\x00\x00", "模型包必须是明文索引(flag=0)"
        m_nent, m_idx_end = struct.unpack("<II", md[10:18])
        H += np.bincount(np.frombuffer(md[0x13:m_idx_end], np.uint8), minlength=256)
        pp = 0x13
        for _ in range(m_nent):
            reclen, _offv = struct.unpack_from("<HQ", md, pp)
            ne = md.index(b"\x00", pp + 27)
            nm = md[pp + 27:ne]
            if any(b >= 0x80 or b < 0x20 for b in nm):
                names_hi += 1
            pp += reclen
        nmodel += m_nent
    model = (H + 1.0) / (H.sum() + 256.0)
    print(f"模型: {nmodel} 条明文记录, 名字含非 ASCII 字节的 {names_hi} 条")
else:
    model = np.full(256, 0.17 / 256)
    model[0] += 0.20
    for b in range(97, 123):
        model[b] += 0.45 / 26
    for b in range(48, 58):
        model[b] += 0.15 / 10
    model[0x5C] += 0.03
    model[0x5F] += 0.03
    model[0x2E] += 0.02
    for b in range(65, 91):
        model[b] += 0.01 / 26
    model /= model.sum()
LOGM = np.log(model)[np.arange(256)[:, None] ^ np.arange(256)[None, :]]  # [明文, 密钥]

# ---- 自相关定周期 ----
peaks = []
for d in range(1, MAXD + 1):
    peaks.append((int(np.count_nonzero(C[:N - d] == C[d:])), d))
base = float(np.median([m for m, _ in peaks]))
top = sorted(peaks, key=lambda x: -x[0])[:40]
print(f"自相关基线(中位数) {base:.0f}，前 24 个滞后: " + "  ".join(f"{d}:{m}" for m, d in top[:24]))
if P_arg:
    P = P_arg
else:
    mx = top[0][0]
    strong = sorted(d for m, d in peaks if m >= base + 0.5 * (mx - base))
    P = strong[0]
    print(f"强峰滞后（取最小 {P}）: {strong[:40]}")

# ---- 列频率极大似然先验 ----
hist = np.zeros((P, 256))
for col in range(P):
    hist[col] = np.bincount(C[col::P], minlength=256)
Kfreq = (hist @ LOGM).argmax(axis=1).astype(np.int64)
print(f"P={P} 每列样本 {N // P}（{time.time() - t00:.1f}s）")

UNK = -1
Ks = np.full(P, UNK, np.int64)
PAT = np.frombuffer(PREFIX, np.uint8)


def decode():
    key = np.where(Ks != UNK, Ks, Kfreq).astype(np.uint8)
    return np.bitwise_xor(C, np.resize(key, N))


def match_counts(DEC):
    win = np.lib.stride_tricks.sliding_window_view(DEC, PL)
    return (win == PAT).sum(axis=1)


def put(pos, val, cribs):
    cribs[pos % P].append(int(C[pos]) ^ (val & 0xFF))


# ---- 前缀锚点投票 ----
t0 = time.time()
for minmatch in (PL, PL - 1, PL - 2, PL - 3, PL - 4):
    for _ in range(6):
        DEC = decode()
        mc = match_counts(DEC)
        qs = np.nonzero(mc >= minmatch)[0]
        qs = qs[(qs >= 27)]
        exact = int(np.count_nonzero(mc == PL))
        votes = [Counter() for _ in range(P)]
        for q in qs:
            p = int(q) - 27
            for t in range(PL):
                votes[(p + 27 + t) % P][int(C[p + 27 + t]) ^ int(PAT[t])] += 1
            for pos in (p + 6, p + 7, p + 8, p + 9, p + 25, p + 26):
                votes[pos % P][int(C[pos])] += 1
        changed = 0
        for r in range(P):
            v = votes[r]
            if not v:
                continue
            (k1, c1), *rest = v.most_common(2)
            c2 = rest[0][1] if rest else 0
            if c1 >= 2 and c1 >= 3 * c2 and Ks[r] != k1:
                Ks[r] = k1
                changed += 1
        known = int(np.count_nonzero(Ks != UNK))
        print(f"  锚点(≥{minmatch}/{PL}) {len(qs)} 个, 精确 {exact}, 已知位 {known}/{P}, 改动 {changed}")
        if changed == 0 and known == P:
            break
    if int(np.count_nonzero(Ks != UNK)) == P:
        break
print(f"锚点阶段: 已知位 {int(np.count_nonzero(Ks != UNK))}/{P} ({time.time() - t0:.1f}s)")


# ---- 结构收割 ----
def allowed(b):
    return 0x20 <= b < 0x7f


def harvest():
    DEC = decode().tobytes()
    mc = match_counts(np.frombuffer(DEC, np.uint8))
    cribs = [[] for _ in range(P)]
    used = 0
    for q in (int(x) for x in np.nonzero(mc == PL)[0]):
        p = q - 27
        if p < 0:
            continue
        ne = DEC.find(b"\x00", q)
        if ne < 0:
            continue
        L = ne - q
        reclen = 28 + L
        nxt = p + reclen
        if nxt > N:
            continue
        if nxt < N and (nxt + 27 + PL > N or mc[nxt + 27] < PL - 2):
            continue  # 下一条记录的前缀必须（近乎）精确命中
        if not all(allowed(b) for b in DEC[q + PL:ne]):
            continue
        used += 1
        offv, origv, compv = struct.unpack_from("<QII", DEC, p + 2)
        assert offv < len(data) and offv >= idx_end
        put(p, reclen, cribs)
        put(p + 1, reclen >> 8, cribs)
        for t in range(8):
            put(p + 2 + t, offv >> (8 * t), cribs)
        for t in range(4):
            put(p + 10 + t, origv >> (8 * t), cribs)
            put(p + 14 + t, compv >> (8 * t), cribs)
        put(p + 25, 0, cribs)
        put(p + 26, 0, cribs)
        for t in range(L + 1):
            put(q + t, int(DEC[q + t]), cribs)
    changed = conflicts = 0
    for r in range(P):
        v = Counter(cribs[r])
        if not v:
            continue
        (k1, c1), *rest = v.most_common(2)
        c2 = rest[0][1] if rest else 0
        if c2:
            conflicts += c2
        if c1 >= 2 * max(c2, 1) and Ks[r] != k1:
            Ks[r] = k1
            changed += 1
    return used, changed, conflicts


t0 = time.time()
for it in range(30):
    used, changed, conflicts = harvest()
    known = int(np.count_nonzero(Ks != UNK))
    print(f"  收割#{it}: 用上 {used} 条, 已知位 {known}/{P}, 改动 {changed}, 少数票 {conflicts}")
    if changed == 0 and conflicts == 0:
        break
print(f"收割阶段: 已知位 {int(np.count_nonzero(Ks != UNK))}/{P} ({time.time() - t0:.1f}s)")

key = np.array([int(x) if x != UNK else int(Kfreq[i]) for i, x in enumerate(Ks)], np.uint8).tobytes()
kmin = P
for d in range(1, P + 1):
    if P % d == 0 and key[:d] * (P // d) == key:
        kmin = d
        break
key = key[:kmin]
print(f"最小周期 {kmin}  {kid:04x}={key.hex()}")
if EXPECT:
    got = key.hex()
    want = EXPECT.lower()
    # 密钥表里个别条目没折到最小周期（如 c694 存的是两倍长），整数倍重复算等价
    same = want == got or (len(want) % len(got) == 0 and want == got * (len(want) // len(got)))
    print(f"与已知密钥比对: {'一致' if want == got else '等价（表里那条是它的整数倍重复）' if same else '不一致!! ' + want}")


# ---- 全量解密 + 机械校验（含逐条 zlib 校验）----
def zok(offv, compv, origv):
    do = zlib.decompressobj()
    try:
        out = do.decompress(data[offv:offv + compv])
    except zlib.error:
        return False
    return do.eof and not do.unused_data and len(out) == origv


F = np.bitwise_xor(C, np.frombuffer(key * ((N + kmin - 1) // kmin), np.uint8)[:N]).tobytes()
pp = 0
ok = True
entries = []
extc = Counter()
t0 = time.time()
zbad = 0
for k in range(nent):
    if pp + 27 > N:
        print(f"!! 越界 @{k}")
        ok = False
        break
    reclen, offv = struct.unpack_from("<HQ", F, pp)
    origv, compv = struct.unpack_from("<II", F, pp + 10)
    extv = struct.unpack_from("<H", F, pp + 25)[0]
    ne = F.find(b"\x00", pp + 27)
    name = F[pp + 27:ne]
    prob = []
    if extv != 0:
        prob.append(f"ext {extv}")
    extc[extv] += 1
    if pp + reclen != ne + 1:
        prob.append(f"reclen {reclen}!={ne + 1 - pp}")
    if not name.startswith(PREFIX) or any(b < 0x20 or b >= 0x7f for b in name):
        prob.append("名字非法")
    if offv < idx_end or offv + compv > len(data):
        prob.append("越界偏移")
    elif not zok(offv, compv, origv):
        zbad += 1
        prob.append("zlib 校验失败")
    if prob:
        print(f"!! entry#{k} p={pp}: {'; '.join(prob)} name={name[:60]!r}")
        if "名字非法" in prob and k == 0:
            print(f"   名字不是以 --prefix（现在是 {PREFIX.decode('ascii', 'replace')!r}）开头的："
                  f"照上面这个条目名的开头换一个前缀再跑")
        ok = False
        break
    entries.append(name.decode("ascii"))
    pp += reclen
closed = ok and pp == N
print(f"机械校验: {'PASS' if closed else 'FAIL'} (pp={pp}/{N}, {len(entries)} 条, ext={dict(extc)}, zlib 异常 {zbad}) ({time.time() - t0:.1f}s)")
if closed:
    if OUTDIR:
        OUTDIR = os.path.abspath(OUTDIR)
        os.makedirs(OUTDIR, exist_ok=True)
    else:
        OUTDIR = tempfile.mkdtemp(prefix=f"jiuyin_key_{kid:04x}_")
    with open(os.path.join(OUTDIR, f"key_{kid:04x}.txt"), "w", encoding="ascii", newline="\n") as f:
        f.write(f"{kid:04x}={key.hex()}\n")
    with open(os.path.join(OUTDIR, f"names_{kid:04x}.json"), "w", encoding="utf-8") as f:
        json.dump(entries, f, ensure_ascii=False, indent=0)
    print("顶层目录:", Counter(e.split("\\")[3] if e.count("\\") >= 3 else e for e in entries).most_common(12))
    print("扩展名:", Counter(e.rsplit(".", 1)[-1].lower() for e in entries).most_common(12))
    print(f"已写 {OUTDIR}\\key_{kid:04x}.txt（names_{kid:04x}.json 是同目录的全部条目名，排查用）"
          f"  (总耗时 {time.time() - t00:.1f}s)")
else:
    sys.exit(4)
