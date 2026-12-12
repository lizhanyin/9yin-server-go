# -*- coding: utf-8 -*-
"""一键生成客户端全量资源树：解包 待解包\\*.package → Lua 解密＋反编译 → 瘦身 map\\ter。

步骤:
  1. 逐包解包到 <输出>（jiuyin-unpack；索引密钥表、unluac.jar、BatchUnluac.class 都在 exe 同目录自动取）。
     普通包落在 <输出>\\res\\...；lua64 包带 --decompile，落在 <输出>\\lua64\\ 的是反编译源码
     （字节码解密在工具内部完成，不另存）。
  2. 清理 <输出>\\res\\map\\ter（保留规则见 clean_client_ter.py）。map 这一步默认带 --keep-collision：
     zone_*.ground / zone_*.walk 碰撞数据留着；--drop-collision 才连它们一起删，--no-clean 不清理。

用法:
  python -I tools/gen_client_resources.py                       缺省路径跑全套
  python -I tools/gen_client_resources.py --drop-collision      碰撞数据也删
  python -I tools/gen_client_resources.py --no-clean            只解包不清理
  路径都可改: --input <包目录> --output <输出目录> --unpacker <exe> --launcher <exe> --client <客户端目录>

重复跑是覆盖同名文件；新包里已经没有的旧文件会留在输出目录里，要干净重建先删掉旧目录。
有包解不开（新补丁常换索引密钥 ID，密钥表里没有）时不做清理、以非 0 退出，并把工具的报错原样列出。
"""
import argparse
import glob
import os
import re
import subprocess
import sys
import time

DEFAULT_INPUT = r"F:\Game\Online\9yin\九阴资源\待解包"
DEFAULT_OUTPUT = r"F:\Game\Online\9yin\九阴资源\待解包_unpacked"
DEFAULT_CLIENT = r"F:\Game\Online\9yin\9yin"
OWN_DIRS = ("res", "lua64")
LUA_PACKAGES = ("lua", "lua64")
LUA_SIGNATURE = b"\x1bLua"
CLEAN_TOOL = os.path.join(os.path.dirname(os.path.abspath(__file__)), "clean_client_ter.py")

RE_DONE = re.compile(r"完成：(\d+)/(\d+) 成功")
RE_LUA = re.compile(r"其中 Lua 解密 (\d+) 个")


def run(cmd):
    """跑子进程，合并输出；返回 (退出码, 文本)。进度条的 \r 拆成换行、去掉空行。"""
    p = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    text = p.stdout.decode("utf-8", "replace").replace("\r\n", "\n").replace("\r", "\n")
    return p.returncode, "\n".join(ln for ln in text.split("\n") if ln.strip())


def report(pkg, rc, text):
    """打印一个包的结果行；返回 (是否全部成功, 工具报告的 Lua 解密个数或 None)。"""
    name = os.path.basename(pkg)
    m = RE_DONE.search(text)
    lua = RE_LUA.search(text)
    decrypted = int(lua.group(1)) if lua else None
    if rc == 0 and m and m.group(1) == m.group(2):
        extra = f"，Lua 解密 {decrypted:,} 个" if decrypted else ""
        print(f"  {name:26s} {int(m.group(2)):7,} 条  全部成功{extra}")
        return True, decrypted
    print(f"  {name:26s} 失败（成功 {m.group(1) + '/' + m.group(2) if m else '?'}，退出码 {rc}）")
    for ln in text.split("\n"):
        if ln.startswith("错误") or "失败" in ln:
            print(f"      {ln}")
    return False, decrypted


def find_launcher(args, src):
    """Lua 解密密钥的来源 exe；找不到就不传 -l，由解包工具自己探测。"""
    if args.launcher:
        return args.launcher
    client = os.path.abspath(args.client)
    for cand in ("updater_/fxupdate.exe", "updater/fxupdate.exe", "bin64/fxgame.exe"):
        p = os.path.join(client, cand)
        if os.path.isfile(p):
            return p
    p = os.path.join(os.path.dirname(src), "fxgame.exe")
    return p if os.path.isfile(p) else None


def inside(a, b):
    """a 是否在 b 里面（含相等）；不在同一个盘上算不是。"""
    try:
        return os.path.commonpath([a, b]) == b
    except ValueError:  # 不同盘符
        return False


def count_lua(root):
    """返回 (.lua 文件数, 其中仍是字节码的个数)。"""
    total = bytecode = 0
    for dirpath, _, filenames in os.walk(root):
        for fn in filenames:
            if fn.lower().endswith(".lua"):
                total += 1
                with open(os.path.join(dirpath, fn), "rb") as f:
                    bytecode += f.read(len(LUA_SIGNATURE)) == LUA_SIGNATURE
    return total, bytecode


def show_tree(out):
    """按顶层目录统计产物。"""
    rows = {}
    for dirpath, _, filenames in os.walk(out):
        for fn in filenames:
            fp = os.path.join(dirpath, fn)
            rel = os.path.relpath(fp, out).split(os.sep)
            key = os.sep.join(rel[:2]) if rel[0] == "res" else rel[0]
            row = rows.setdefault(key, [0, 0])
            row[0] += 1
            row[1] += os.path.getsize(fp)
    total_n = total_b = 0
    print(f"产物 {out}")
    for key in sorted(rows):
        n, b = rows[key]
        total_n += n
        total_b += b
        print(f"  {key:16s} {n:7,} 个  {b / 1e6:9,.1f} MB")
    print(f"  {'合计':16s} {total_n:7,} 个  {total_b / 1e6:9,.1f} MB")


def main():
    ap = argparse.ArgumentParser(description="一键生成客户端全量资源树（解包 → Lua 解密＋反编译 → 瘦身 map\\ter）")
    ap.add_argument("--input", default=DEFAULT_INPUT, help="放 *.package 的目录")
    ap.add_argument("--output", default=DEFAULT_OUTPUT, help="输出目录")
    ap.add_argument("--unpacker", help="jiuyin-unpack.exe（缺省取包目录的上一级）")
    ap.add_argument("--launcher", help="Lua 解密密钥来源 exe（缺省在 --client 下自动找）")
    ap.add_argument("--client", default=DEFAULT_CLIENT, help="客户端安装目录（找 fxupdate.exe / fxgame.exe 用）")
    ap.add_argument("--drop-collision", action="store_true", help="map\\ter 连 .ground / .walk 碰撞数据一起删")
    ap.add_argument("--no-clean", action="store_true", help="只解包，不清理 map\\ter")
    ap.add_argument("--force", action="store_true", help="输出目录非空且不像本脚本的产物时也照写")
    args = ap.parse_args()

    t0 = time.time()
    src = os.path.abspath(args.input)
    out = os.path.abspath(args.output)
    if not os.path.isdir(src):
        sys.exit(f"不是目录: {src}")
    packages = sorted(glob.glob(os.path.join(src, "*.package")))
    if not packages:
        sys.exit(f"目录里没有 .package: {src}")
    if inside(out, src) or inside(src, out):
        sys.exit("输出目录和包目录不能互相包含")
    unpacker = os.path.abspath(args.unpacker or os.path.join(os.path.dirname(src), "jiuyin-unpack.exe"))
    if not os.path.isfile(unpacker):
        sys.exit(f"找不到解包工具: {unpacker}")
    launcher = find_launcher(args, src)

    if os.path.isdir(out) and os.listdir(out):
        if not any(os.path.exists(os.path.join(out, d)) for d in OWN_DIRS) and not args.force:
            sys.exit(f"输出目录非空，且没有 {' / '.join(OWN_DIRS)}，不像本脚本的产物；"
                     f"确认没写错路径就加 --force: {out}")
        print("输出目录已有内容：同名文件覆盖，新包里已经没有的旧文件会留着；要干净重建先删掉旧目录。")
    os.makedirs(out, exist_ok=True)
    print(f"包目录 {src}（{len(packages)} 个）")
    print(f"解包工具 {unpacker}")
    print(f"密钥来源 {launcher or '（没找到，交给解包工具自己探测）'}")

    ok = True
    lua_dirs = []
    print(f"\n[1/2] 解包 → {out}")
    for pkg in packages:
        base = os.path.splitext(os.path.basename(pkg))[0]
        cmd = [unpacker, pkg, "-o", out]
        if launcher:
            cmd += ["-l", launcher]
        if base in LUA_PACKAGES:
            cmd.append("--decompile")
            lua_dirs.append(os.path.join(out, base))
        rc, text = run(cmd)
        good, decrypted = report(pkg, rc, text)
        ok = ok and good
        if base in LUA_PACKAGES and decrypted is not None:
            total, bytecode = count_lua(os.path.join(out, base))
            good = total == decrypted and bytecode == 0
            print(f"  {base:26s} 源码目录里 .lua {total:,} 个，其中字节码 {bytecode:,} 个"
                  f"{'，与工具报告的解密个数一致' if good else '  !! 与工具报告的解密个数对不上'}")
            ok = ok and good

    ter = os.path.join(out, "res", "map", "ter")
    print("\n[2/2] 清理 map\\ter")
    if args.no_clean:
        print("  跳过（--no-clean）")
    elif not ok:
        print("  有包没解开或 Lua 产物不对，不清理——解决后重跑")
    elif not os.path.isdir(ter):
        print(f"  输出里没有 {ter}，不用清理")
    else:
        cmd = [sys.executable, "-I", "-X", "utf8", CLEAN_TOOL, ter, "--apply"]
        if not args.drop_collision:
            cmd.append("--keep-collision")
        print("  " + ("连碰撞数据一起删（--drop-collision）" if args.drop_collision
                      else "默认保留碰撞数据（--keep-collision）"))
        rc, text = run(cmd)
        print(text)
        ok = ok and rc == 0

    print()
    show_tree(out)
    print(f"\n{'全部完成' if ok else '有失败，见上'}（总耗时 {time.time() - t0:.0f}s）")
    sys.exit(0 if ok else 1)


if __name__ == "__main__":
    main()
