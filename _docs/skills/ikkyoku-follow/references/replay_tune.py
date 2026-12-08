"""追従の定数を環境変数で差し替えられる、ikkyoku モジュールの写しを作る（2026-12-09）。

定数はコンパイル時の値なので、録画を流す `TestFollowReplay` で振るには写しの側で var に直す。
リポジトリは汚さない（写しは使い捨て）。

    python replay_tune.py <ikkyoku のリポジトリ> <写しを置く空のディレクトリ>
    cd <写し> && GOWORK=off go test -c -o <どこか>/replay.exe ./app

できた replay.exe は `TUNE_<定数名>=<値>` で定数を差し替えて走る（例: TUNE_cellFaint=0.25）。
振れる定数は下の TARGETS。足すときは (ファイル, 名前) を書き足す。⚠️ 名前の行が
`名前 = 値` の 1 行で書かれていること（const ブロックの中でも外でもよい）。
"""
import os
import re
import subprocess
import sys
import tarfile
import io

# (ファイル, 定数名)。値に小数点が無ければ int として差し替える。
TARGETS = {
    "app/followpromo.go": ["promoChangedBelow", "promoSameFrom"],
    "app/followprobe.go": ["followArrivedMinCost"],
    "app/followsession.go": ["followLostLimit"],
    "followcam/celldiff.go": ["cellChanged", "cellFaint"],
    "followcam/record.go": ["followMissMax"],
    "position/connect.go": ["DefaultTolerance", "kindOnlyWeight", "kindTrustMax", "sureCellCost"],
    "position/rank.go": ["DefaultMinMargin"],
}


def export(repo, dst):
    """HEAD を dst に書き出す（_cmd と _docs は要らない）。"""
    data = subprocess.run(["git", "-C", repo, "archive", "HEAD"], check=True, capture_output=True).stdout
    with tarfile.open(fileobj=io.BytesIO(data)) as tf:
        members = [m for m in tf.getmembers() if not m.name.startswith(("_cmd/", "_docs/"))]
        tf.extractall(dst, members=members)


def patch(dst):
    per_pkg = {}
    for rel, names in TARGETS.items():
        path = os.path.join(dst, rel)
        src = open(path, encoding="utf-8").read()
        found = []
        for name in names:
            m = re.search(r"^\s*(?:const\s+)?" + name + r"\s*=\s*([^\s/]+)\s*$", src, re.M)
            if not m:
                sys.exit(f"{rel} に {name} = … の行がありません")
            found.append((name, m.group(1)))
            src = src[: m.start()] + src[m.end():]
        src = src.rstrip() + "\n\nvar (\n" + "".join(f"\t{n} = {v}\n" for n, v in found) + ")\n"
        open(path, "w", encoding="utf-8").write(src)
        per_pkg.setdefault(os.path.dirname(rel), []).extend(found)
    for pkg, found in per_pkg.items():
        d = os.path.join(dst, pkg)
        any_go = next(f for f in sorted(os.listdir(d)) if f.endswith(".go") and not f.endswith("_test.go"))
        name = re.search(r"^package (\w+)", open(os.path.join(d, any_go), encoding="utf-8").read(), re.M).group(1)
        lines = [f"package {name}", "", 'import (\n\t"os"\n\t"strconv"\n)', "", "func init() {"]
        for n, v in found:
            conv = "x" if "." in v else "int(x)"
            lines.append(
                f'\tif s := os.Getenv("TUNE_{n}"); s != "" {{\n'
                f"\t\tx, err := strconv.ParseFloat(s, 64)\n"
                f"\t\tif err != nil {{\n\t\t\tpanic(err)\n\t\t}}\n"
                f"\t\t{n} = {conv}\n\t}}"
            )
        lines.append("}")
        open(os.path.join(d, "zz_tune.go"), "w", encoding="utf-8").write("\n".join(lines) + "\n")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    repo, dst = sys.argv[1], sys.argv[2]
    os.makedirs(dst, exist_ok=True)
    if os.listdir(dst):
        sys.exit(f"{dst} が空ではありません")
    export(repo, dst)
    patch(dst)
    print(f"写しを作りました: {dst}")
