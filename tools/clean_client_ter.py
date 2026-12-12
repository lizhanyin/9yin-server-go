# -*- coding: utf-8 -*-
"""客户端解包树 map\\ter 瘦身：删掉服务端用不到的数据（缺省只预演，--apply 才真删）。

保留规则（缺省一套＝部署到 Res\\map\\map_ter_* 的内容，与旧裁剪树
九阴资源\\resources\\map\\ter 逐文件一致；任意层目录都适用）：
  terrain.ini / area_color.ini / spot_text.ini / *_npc_area.ini
  *.area / *.region                区域位图（fscollide 的 GetMapArea / GetMapRegion）
  <场景>\\map\\**                   combinemap*.ini 等小地图配置
--keep-collision 追加 fscollide 装载 3D 碰撞要读的：
  zone_*.ground / zone_*.walk（含 walk\\ 子目录）/ walkmap.ini
其余全删（.alphamap / .visual / .grass / .dds / .xmod 与渲染类 ini），删空的目录一并清掉。

用法:
  python -I tools/clean_client_ter.py <ter 根目录>                         预演，只打印统计
  python -I tools/clean_client_ter.py <ter 根目录> --apply                 真删
  python -I tools/clean_client_ter.py <ter 根目录> --keep-collision        连碰撞数据一起留
  python -I tools/clean_client_ter.py <ter 根目录> --reference <旧裁剪树>  自检：旧树留下的文件本规则不删
  可选 --manifest <文件>：把被删文件的相对路径写进去（只在 --apply 时写）
"""
import argparse
import os
import stat
import sys
import time
from collections import Counter

NAMED_INI = ("terrain.ini", "area_color.ini", "spot_text.ini")
REPARSE = getattr(stat, "FILE_ATTRIBUTE_REPARSE_POINT", 0x400)

KEEP_AREA = "*.area / *.region"
KEEP_INI = "点名 ini"
KEEP_MAP = "map\\ 子树"
KEEP_COLLIDE = "碰撞数据"


def is_link(st):
    """符号链接 / junction：不跟进、不删"""
    attrs = getattr(st, "st_file_attributes", 0)
    if attrs:
        return bool(attrs & REPARSE)
    return stat.S_ISLNK(st.st_mode)


def keep_reason(rel_parts, collision):
    """返回保留原因；None＝删。rel_parts 是相对 ter 根的路径段，末段是文件名。"""
    name = rel_parts[-1].lower()
    ext = os.path.splitext(name)[1]
    if "map" in rel_parts[1:-1]:  # 场景目录之下名为 map 的子树；首段是场景目录，不算
        return KEEP_MAP
    if ext in (".area", ".region"):
        return KEEP_AREA
    if name in NAMED_INI or name.endswith("_npc_area.ini"):
        return KEEP_INI
    if collision and (name == "walkmap.ini" or (name.startswith("zone_") and ext in (".ground", ".walk"))):
        return KEEP_COLLIDE
    return None


def fs_path(path):
    """超过 MAX_PATH 的路径加 \\\\?\\ 前缀，免得系统没开长路径时删不动。"""
    if os.name == "nt" and len(path) >= 248 and not path.startswith("\\\\?\\"):
        return "\\\\?\\" + path
    return path


class Item:
    __slots__ = ("path", "rel", "size", "reason")

    def __init__(self, path, rel, size, reason):
        self.path, self.rel, self.size, self.reason = path, rel, size, reason


def scan(root, collision):
    """一次目录枚举出保留 / 删除两张清单。返回 (keep, drop, dirs, links)：
    dirs＝全部子目录的 (路径, 相对段)，按路径排序。"""
    keep, drop, dirs, links = [], [], [], 0
    stack = [(root, ())]
    while stack:
        d, parts = stack.pop()
        with os.scandir(d) as it:
            entries = sorted(it, key=lambda e: e.name)
        for e in entries:
            st = e.stat(follow_symlinks=False)  # Windows 下属性来自目录枚举，不另发调用
            if is_link(st):
                links += 1
                continue
            rel_parts = parts + (e.name,)
            if e.is_dir(follow_symlinks=False):
                dirs.append((e.path, rel_parts))
                stack.append((e.path, rel_parts))
                continue
            reason = keep_reason(rel_parts, collision)
            item = Item(e.path, "/".join(rel_parts), st.st_size, reason)
            (keep if reason else drop).append(item)
    dirs.sort()
    return keep, drop, dirs, links


def empty_dirs(keep, dirs):
    """删完待删文件后不再含任何文件的子目录（保留文件的祖先目录不算）。返回 [(路径, 相对路径)]。"""
    alive = set()
    for it in keep:
        parts = it.rel.split("/")
        for i in range(1, len(parts)):
            alive.add("/".join(parts[:i]))
    return [(p, "/".join(parts)) for p, parts in dirs if "/".join(parts) not in alive]


def mb(n):
    return f"{n / 1e6:,.1f} MB"


def ext_of(rel):
    ext = os.path.splitext(rel)[1].lower()
    return ext if ext else "(无扩展名)"


def looks_like_ter(keep):
    return any(it.reason == KEEP_AREA for it in keep) or any(
        it.rel.lower().endswith("/terrain.ini") or it.rel.lower() == "terrain.ini" for it in keep)


def check_reference(ref_root, drop):
    """自检：旧裁剪树里留下的文件，本规则不能删。返回 (总数, 会被删的相对路径列表)。"""
    drop_set = {it.rel.casefold() for it in drop}
    total, bad = 0, []
    for dirpath, dirnames, filenames in os.walk(ref_root):
        dirnames[:] = [d for d in dirnames if not is_link(os.lstat(os.path.join(dirpath, d)))]
        for fn in filenames:
            rel = os.path.relpath(os.path.join(dirpath, fn), ref_root).replace(os.sep, "/")
            total += 1
            if rel.casefold() in drop_set:
                bad.append(rel)
    return total, sorted(bad)


def apply(drop, doomed, manifest):
    t0 = time.time()
    failed = 0
    for it in drop:
        path = fs_path(it.path)
        try:
            os.remove(path)
        except FileNotFoundError:
            if os.path.lexists(path):  # 没长路径支持时的假「不存在」
                failed += 1
                print(f"  !! 删不掉 {it.rel}")
        except PermissionError:
            try:  # 只读属性：去掉再删
                os.chmod(path, stat.S_IWRITE)
                os.remove(path)
            except OSError as exc:
                failed += 1
                print(f"  !! 删不掉 {it.rel}: {exc}")
        except OSError as exc:
            failed += 1
            print(f"  !! 删不掉 {it.rel}: {exc}")
    removed_dirs = 0
    for d, _ in sorted(doomed, key=lambda x: -x[0].count(os.sep)):  # 深的先；rmdir 只删得动空目录
        try:
            os.rmdir(fs_path(d))
            removed_dirs += 1
        except OSError:
            pass
    if manifest:
        with open(manifest, "w", encoding="utf-8") as f:
            f.write("\n".join(it.rel for it in drop) + "\n")
    print(f"已删 {len(drop) - failed} 个文件、{removed_dirs} 个空目录（{time.time() - t0:.1f}s）")
    return failed


def main():
    ap = argparse.ArgumentParser(description="清理客户端解包树 map\\ter 下服务端用不到的数据")
    ap.add_argument("root", help="map\\ter 根目录")
    ap.add_argument("--apply", action="store_true", help="真删（缺省只预演）")
    ap.add_argument("--keep-collision", action="store_true", help="追加保留 zone_*.ground / zone_*.walk / walkmap.ini")
    ap.add_argument("--reference", metavar="DIR", help="旧裁剪树：自检它留下的文件本规则不删，有冲突就不删")
    ap.add_argument("--manifest", metavar="FILE", help="把被删文件的相对路径写进该文件")
    args = ap.parse_args()

    root = os.path.abspath(args.root)
    if not os.path.isdir(root):
        sys.exit(f"不是目录: {root}")
    if is_link(os.lstat(root)):
        sys.exit(f"根目录是链接/junction，不动: {root}")

    t0 = time.time()
    keep, drop, dirs, links = scan(root, args.keep_collision)
    if not keep or not looks_like_ter(keep):
        sys.exit(f"不像 map\\ter 目录（没找到 *.area / *.region / terrain.ini）: {root}")
    doomed = empty_dirs(keep, dirs)
    scenes = {p[0] for _, p in dirs if len(p) == 1}
    rule = "缺省（部署集）＋碰撞数据" if args.keep_collision else "缺省（部署集）"

    print(f"ter 根: {root}")
    print(f"规则: {rule}；场景目录 {len(scenes)} 个；文件 {len(keep) + len(drop):,} 个"
          + (f"；跳过链接/junction {links} 个" if links else ""))
    print(f"保留 {len(keep):,} 个  {mb(sum(i.size for i in keep))}")
    for reason, n in sorted(Counter(i.reason for i in keep).items()):
        print(f"  {reason:22s} {n:7,} 个  {mb(sum(i.size for i in keep if i.reason == reason))}")
    print(f"删除 {len(drop):,} 个  {mb(sum(i.size for i in drop))}")
    by_ext = Counter()
    size_ext = Counter()
    for i in drop:
        by_ext[ext_of(i.rel)] += 1
        size_ext[ext_of(i.rel)] += i.size
    for ext, n in sorted(by_ext.items(), key=lambda kv: -size_ext[kv[0]]):
        print(f"  {ext:16s} {n:7,} 个  {mb(size_ext[ext])}")
    gone_scenes = sorted(rel for _, rel in doomed if "/" not in rel)
    by_name = Counter(rel.rsplit("/", 1)[-1] for _, rel in doomed)
    print(f"删空后清掉的目录 {len(doomed):,} 个"
          + ("，按名字: " + "  ".join(f"{k}:{v}" for k, v in by_name.most_common(12)) if doomed else ""))
    if gone_scenes:
        print(f"  !! 其中整个消失的场景目录 {len(gone_scenes)} 个: " + "  ".join(gone_scenes[:20]))
    dropped_ini = Counter(i.rel.rsplit("/", 1)[-1].lower() for i in drop if i.rel.lower().endswith(".ini"))
    if dropped_ini:
        print("被删的 ini 名（前 15）: " + "  ".join(f"{k}:{v}" for k, v in dropped_ini.most_common(15)))

    if args.reference:
        ref = os.path.abspath(args.reference)
        if not os.path.isdir(ref):
            sys.exit(f"--reference 不是目录: {ref}")
        total, bad = check_reference(ref, drop)
        print(f"自检（参考树 {ref}）: {total:,} 个文件，本规则会删其中 {len(bad)} 个")
        for rel in bad[:20]:
            print(f"  !! {rel}")
        if bad:
            sys.exit("自检未过：规则会删掉参考树保留的文件，已中止" + ("（没有删任何文件）" if args.apply else ""))

    if not args.apply:
        print("预演结束，没有删任何文件；确认后加 --apply 执行。")
        return
    failed = apply(drop, doomed, args.manifest)
    left, left_drop, _, _ = scan(root, args.keep_collision)  # 重新枚举复核，同样不跟进链接
    expect = len(keep)
    if failed or len(left) != expect or left_drop:
        sys.exit(f"!! 复核不符：剩 {len(left) + len(left_drop):,} 个文件，预期 {expect:,}"
                 f"（该删没删掉 {len(left_drop):,} 个，删失败 {failed} 个）")
    if args.manifest:
        print(f"被删清单已写 {args.manifest}")
    print(f"复核通过：剩 {len(left):,} 个文件（总耗时 {time.time() - t0:.1f}s）")


if __name__ == "__main__":
    main()
