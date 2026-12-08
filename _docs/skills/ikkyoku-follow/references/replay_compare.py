"""`TestFollowReplay` を何本も流した結果を、正解の手順と**局面で**比べてまとめる（2026-12-09）。

    PYTHONIOENCODING=utf-8 python replay_compare.py <正解の手順のファイル> <走らせた出力>...

- 正解の手順のファイル: 平手からの USI を空白区切りで（`IKKYOKU_REPLAY_TRUTH` と同じ書き方）
- 走らせた出力: `TestFollowReplay` の標準出力と標準エラーを書いたファイル（`REPLAY_METRICS` の行を拾う）。
  ファイル名の親ディレクトリ名を「<設定>_<回>」とみなし、同じ設定をまとめる（例: runs/faint025_3/out.txt）

⚠️ **手の文字列ではなく、盤面で比べる。** 撮った盤からは手の順番の入れ替え（行き着く局面が同じ）と、
打ってすぐ取られた歩（持ち駒が 1 枚違うだけ）が見分けられない。正解の手順もたいていは追従が起こしたものなので、
手の文字列で比べると入れ替えのたびに「外れ」に数えてしまう。既定は**盤上の駒と手番だけ**で比べる
（`--hands` を付けると持ち駒も比べる）。

出す数字（設定ごと）:
- 終わりまで: 正解の終わりから 2 手以内の局面まで乗れた回の数（動画が投了の少し前で切れていても数える）
- 正解の局面: 正解の手順に現れる局面のうち、本譜に現れた数（平均）
- 正解に無い局面: 本譜に現れたが正解に無い局面の数（平均）。偽の手順を足すと増える
- 見失い最長: 繋がらない周が続いた最長（`followLostLimit` に届くと「見失っています」が出る）
- 遅れ: 正解の局面が現れた時刻の、最初の設定（ふつうは base）の平均との差（秒）
"""
import collections
import json
import os
import sys

FILES = "987654321"
START = ["lnsgkgsnl", "1r5b1", "ppppppppp", "9", "9", "9", "PPPPPPPPP", "1B5R1", "LNSGKGSNL"]


def positions(moves, hands_too):
    board = {}
    for r, row in enumerate(START):
        c = 0
        for ch in row:
            if ch.isdigit():
                c += int(ch)
            else:
                board[(c, r)] = ch
                c += 1
    hands, turn, out = {}, 0, []

    def sq(s):
        return FILES.index(s[0]), ord(s[1]) - ord("a")

    for mv in moves:
        if mv[1] == "*":
            p = mv[0] if turn == 0 else mv[0].lower()
            hands[p] = hands.get(p, 0) - 1
            if hands[p] <= 0:
                del hands[p]
            board[sq(mv[2:4])] = p
        else:
            frm, to = sq(mv[0:2]), sq(mv[2:4])
            p = board.pop(frm)
            if to in board:
                cap = board[to].lstrip("+")
                cap = cap.upper() if turn == 0 else cap.lower()
                hands[cap] = hands.get(cap, 0) + 1
            board[to] = ("+" + p) if mv.endswith("+") else p
        turn ^= 1
        key = (tuple(sorted(board.items())), turn)
        out.append(key + (tuple(sorted(hands.items())),) if hands_too else key)
    return out


def load(path):
    for line in open(path, encoding="utf-8", errors="replace"):
        if line.startswith("REPLAY_METRICS "):
            return json.loads(line[len("REPLAY_METRICS "):])
    return None


def main(argv):
    hands_too = "--hands" in argv
    args = [a for a in argv if not a.startswith("--")]
    if len(args) < 2:
        sys.exit(__doc__)
    truth = open(args[0], encoding="utf-8").read().split()
    ref = positions(truth, hands_too)
    refset = set(ref)
    by = collections.OrderedDict()
    for path in args[1:]:
        m = load(path)
        if not m:
            print(f"{path}: REPLAY_METRICS がありません", file=sys.stderr)
            continue
        cfg = os.path.basename(os.path.dirname(os.path.abspath(path))).rsplit("_", 1)[0]
        try:
            pos = positions(m["moves"], hands_too)
        except (KeyError, ValueError) as e:
            print(f"{path}: 手順を並べられません: {e}", file=sys.stderr)
            continue
        first = {}
        for p, t in zip(pos, m["at"]):
            first.setdefault(p, t)
        hit = [first.get(p) for p in ref]
        runs = m.get("lostRuns") or []
        by.setdefault(cfg, []).append(dict(
            hit=hit,
            n=sum(h is not None for h in hit),
            last=max([i + 1 for i, h in enumerate(hit) if h is not None], default=0),
            extra=sum(1 for p in pos if p not in refset),
            maxlost=max([r["cycles"] for r in runs], default=0),
            cycles=m.get("cycles", 0),
        ))
    if not by:
        return
    base = next(iter(by.values()))

    def lag(rs):
        d = []
        for r in rs:
            for i, h in enumerate(r["hit"]):
                bs = [b["hit"][i] for b in base if b["hit"][i] is not None]
                if h is not None and bs:
                    d.append(h - sum(bs) / len(bs))
        return sum(d) / max(1, len(d))

    print(f"| 設定 | 回数 | 終わりまで | 正解の局面（/{len(ref)}） | 正解に無い局面 | 見失い最長 | 遅れ | 最後に合った局面（回ごと） |")
    print("|---|---|---|---|---|---|---|---|")
    for cfg, rs in by.items():
        k = len(rs)
        print(f"| {cfg} | {k} | {sum(r['last'] >= len(ref) - 2 for r in rs)}/{k} | {sum(r['n'] for r in rs) / k:.1f} | "
              f"{sum(r['extra'] for r in rs) / k:.1f} | {max(r['maxlost'] for r in rs)} | {lag(rs):+.1f}s | "
              f"{', '.join(str(r['last']) for r in rs)} |")
    runs = collections.Counter()
    for path in args[1:]:
        m = load(path)
        for r in (m or {}).get("lostRuns") or []:
            runs[(r["cycles"], r.get("recovered", False))] += 1
    rec = sorted((c, n) for (c, ok), n in runs.items() if ok)
    print()
    print("見失いの列（繋がらない周が続いた数: 列の数）")
    print("  手が足されて戻った列:", ", ".join(f"{c}周:{n}" for c, n in rec))
    print("  そのほか（変わっていないで数え直した・終わりまで続いた）:",
          ", ".join(f"{c}周:{n}" for c, n in sorted((c, n) for (c, ok), n in runs.items() if not ok)))


if __name__ == "__main__":
    main(sys.argv[1:])
